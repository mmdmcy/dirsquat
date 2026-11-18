package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// Status says how a scan is going.
type Status string

const (
	Running   Status = "running"
	Finished  Status = "finished"
	Cancelled Status = "cancelled"
	Failed    Status = "failed"
)

// Progress is what the UI shows while a scan runs.
type Progress struct {
	Status    Status
	Files     uint64
	Dirs      uint64
	Bytes     uint64
	Errors    uint64
	ElapsedMS uint64
	Error     string
}

// Options tune a scan.
type Options struct {
	// CrossDevices follows folders on other filesystems (mount points).
	CrossDevices bool
	// Workers is the number of goroutines; 0 means the CPU count, clamped to 2..32.
	Workers int
}

// Scan is a running or finished scan. Every method is safe to call while it runs.
type Scan struct {
	mu   sync.Mutex // guards tree
	tree *Tree

	seenMu sync.Mutex
	seen   map[[2]uint64]struct{} // (device, inode) of files with more than one link

	files, dirs, bytes, errs atomic.Uint64
	cancel                   atomic.Bool
	finished                 atomic.Bool
	failMu                   sync.Mutex
	failMsg                  string

	rootDev      uint64
	hasRootDev   bool
	crossDevices bool
	started      time.Time
	elapsed      atomic.Int64 // set when the scan stops, in ms
	done         chan struct{}

	// The work queue: folders still to read, and how many are queued or in hand.
	qmu         sync.Mutex
	qcond       *sync.Cond
	queue       []workItem
	outstanding int
}

type workItem struct {
	path   string
	parent NodeID
}

// Start begins a scan of root in the background. The path is made absolute
// and its symbolic links resolved first; a path that does not exist is an error.
func Start(root string, opt Options) (*Scan, error) {
	if abs, err := filepath.Abs(root); err == nil {
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			root = real
		}
	}
	if _, err := os.Stat(root); err != nil {
		return nil, fmt.Errorf("path not found: %s", root)
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	s := &Scan{
		tree:         NewTree(root),
		seen:         map[[2]uint64]struct{}{},
		crossDevices: opt.CrossDevices,
		started:      time.Now(),
		done:         make(chan struct{}),
		outstanding:  1,
		queue:        []workItem{{path: root, parent: 0}},
	}
	s.rootDev, s.hasRootDev = deviceID(info)
	s.dirs.Store(1) // the root
	s.qcond = sync.NewCond(&s.qmu)

	workers := opt.Workers
	if workers <= 0 {
		workers = min(max(runtime.NumCPU(), 2), 32)
	}
	go s.run(workers)
	return s, nil
}

func (s *Scan) run(workers int) {
	var wg sync.WaitGroup
	for range workers {
		wg.Go(s.worker)
	}
	wg.Wait()
	s.mu.Lock()
	s.tree.RecomputeSizes()
	s.bytes.Store(s.tree.Nodes[0].Size)
	s.mu.Unlock()
	s.elapsed.Store(time.Since(s.started).Milliseconds())
	s.finished.Store(true)
	close(s.done)
}

func (s *Scan) worker() {
	defer func() {
		if r := recover(); r != nil {
			s.failMu.Lock()
			s.failMsg = fmt.Sprint("scanner panicked: ", r)
			s.failMu.Unlock()
			s.Cancel()
		}
	}()
	for {
		s.qmu.Lock()
		for len(s.queue) == 0 && s.outstanding > 0 && !s.cancel.Load() {
			s.qcond.Wait()
		}
		if s.cancel.Load() || s.outstanding == 0 {
			s.queue = nil
			s.qmu.Unlock()
			s.qcond.Broadcast()
			return
		}
		item := s.queue[0] // first in, first out, as the original's channel
		s.queue = s.queue[1:]
		s.qmu.Unlock()

		subdirs := s.readDir(item)

		s.qmu.Lock()
		if !s.cancel.Load() {
			s.queue = append(s.queue, subdirs...)
			s.outstanding += len(subdirs)
		}
		s.outstanding--
		s.qmu.Unlock()
		s.qcond.Broadcast()
	}
}

type entry struct {
	name  string
	size  uint64
	isDir bool
	path  string
}

// readDir lists one folder, adds its entries to the tree and returns the
// sub-folders to queue. The rules follow the original scanner exactly:
//   - a folder that cannot be opened counts one error and stays empty;
//   - a name that is not valid UTF-8 counts one error and is skipped;
//   - symbolic links are never followed nor counted;
//   - a folder on another device (a mount point) is skipped unless CrossDevices;
//   - a regular file counts its logical length; a file with more than one hard
//     link counts once per (device, inode), the later links count 0 bytes;
//   - anything else (sockets, pipes, device nodes) is skipped.
func (s *Scan) readDir(item workItem) []workItem {
	f, err := os.Open(item.path)
	if err != nil {
		s.errs.Add(1)
		return nil
	}
	// Directory order, unsorted, as the original read it: equal-sized
	// children keep the same order in the treemap.
	des, err := f.ReadDir(-1)
	f.Close()
	if err != nil && len(des) == 0 {
		// Opened but not listable, such as a file given as the root. Errors
		// after some entries were read are dropped, as the original did.
		s.errs.Add(1)
		return nil
	}

	entries := make([]entry, 0, len(des))
	for _, de := range des {
		if s.cancel.Load() {
			return nil
		}
		name := de.Name()
		if !utf8.ValidString(name) {
			s.errs.Add(1)
			continue
		}
		if name == "." || name == ".." {
			continue
		}
		if de.Type()&os.ModeSymlink != 0 {
			continue
		}
		p := filepath.Join(item.path, name)
		info, err := os.Lstat(p)
		if err != nil {
			s.errs.Add(1)
			continue
		}
		switch {
		case info.IsDir():
			if !s.crossDevices && s.hasRootDev {
				if dev, ok := deviceID(info); ok && dev != s.rootDev {
					continue
				}
			}
			entries = append(entries, entry{name: name, isDir: true, path: p})
		case info.Mode().IsRegular():
			size := uint64(info.Size())
			if key, ok := inodeKey(info); ok {
				s.seenMu.Lock()
				if _, dup := s.seen[key]; dup {
					size = 0
				} else {
					s.seen[key] = struct{}{}
				}
				s.seenMu.Unlock()
			}
			entries = append(entries, entry{name: name, size: size})
		}
	}

	var subdirs []workItem
	s.mu.Lock()
	for _, e := range entries {
		if e.isDir {
			id := s.tree.AddChild(item.parent, e.name, 0, true, "")
			s.dirs.Add(1)
			subdirs = append(subdirs, workItem{path: e.path, parent: id})
		} else {
			s.tree.AddChild(item.parent, e.name, e.size, false, ExtensionOf(e.name))
			s.files.Add(1)
			s.bytes.Add(e.size)
		}
	}
	s.mu.Unlock()
	return subdirs
}

// Cancel stops the scan; what was read so far stays in the tree.
func (s *Scan) Cancel() {
	s.cancel.Store(true)
	s.qmu.Lock()
	s.qcond.Broadcast()
	s.qmu.Unlock()
}

// Done is closed when the scan has stopped, finished or cancelled.
func (s *Scan) Done() <-chan struct{} { return s.done }

// Finished says whether the scan has stopped.
func (s *Scan) Finished() bool { return s.finished.Load() }

// Wait blocks until the scan has stopped.
func (s *Scan) Wait() { <-s.done }

// Progress reads the live counters.
func (s *Scan) Progress() Progress {
	s.failMu.Lock()
	failMsg := s.failMsg
	s.failMu.Unlock()
	finished := s.finished.Load()
	elapsed := time.Since(s.started).Milliseconds()
	if finished {
		elapsed = s.elapsed.Load() // the time the scan took, not since
	}
	st := Running
	switch {
	case finished && failMsg != "":
		st = Failed
	case finished && s.cancel.Load():
		st = Cancelled
	case finished:
		st = Finished
	}
	return Progress{
		Status:    st,
		Files:     s.files.Load(),
		Dirs:      s.dirs.Load(),
		Bytes:     s.bytes.Load(),
		Errors:    s.errs.Load(),
		ElapsedMS: uint64(elapsed),
		Error:     failMsg,
	}
}

// Snapshot copies the tree as read so far, with folder sizes summed.
func (s *Scan) Snapshot() *Tree {
	s.mu.Lock()
	t := s.tree.clone()
	s.mu.Unlock()
	t.RecomputeSizes()
	return t
}
