package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scanAll(t *testing.T, root string) (*Scan, *Tree) {
	t.Helper()
	s, err := Start(root, Options{Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("scan did not end")
	}
	return s, s.Snapshot()
}

func find(t *testing.T, tr *Tree, rel string) *Node {
	t.Helper()
	id := tr.Root
next:
	for _, part := range strings.Split(rel, "/") {
		for _, c := range tr.Get(id).Children {
			if tr.Get(c).Name == part {
				id = c
				continue next
			}
		}
		return nil
	}
	return tr.Get(id)
}

func TestScanRules(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "a/b/c/deep.bin"), 1000)
	write(t, filepath.Join(root, "a/one.TXT"), 5)
	write(t, filepath.Join(root, "empty-file"), 0)
	os.Mkdir(filepath.Join(root, "empty-dir"), 0o755)
	write(t, filepath.Join(root, "linked/target.dat"), 300)
	unix := runtime.GOOS != "windows"
	if unix {
		must(t, os.Symlink(filepath.Join(root, "a/one.TXT"), filepath.Join(root, "link-to-file")))
		must(t, os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "link-to-dir")))
		must(t, os.Symlink("loop2", filepath.Join(root, "loop1")))
		must(t, os.Symlink("loop1", filepath.Join(root, "loop2")))
		must(t, os.Symlink(".", filepath.Join(root, "a/self")))
		must(t, os.Link(filepath.Join(root, "linked/target.dat"), filepath.Join(root, "a/hardlink.dat")))
		must(t, mkfifo(filepath.Join(root, "fifo")))
		write(t, filepath.Join(root, "locked/hidden.bin"), 777)
		must(t, os.Chmod(filepath.Join(root, "locked"), 0))
		t.Cleanup(func() { os.Chmod(filepath.Join(root, "locked"), 0o755) })
		write(t, filepath.Join(root, "bad\xffname"), 50)
	}

	s, tr := scanAll(t, root)
	p := s.Progress()
	if p.Status != Finished {
		t.Fatalf("status %s", p.Status)
	}
	// Files: deep.bin, one.TXT, empty-file, target.dat (+ hardlink.dat on Unix).
	// root, a, a/b, a/b/c, empty-dir, linked: 6 folders (+ locked on Unix)
	wantFiles, wantBytes, wantDirs, wantErrs := uint64(4), uint64(1305), uint64(6), uint64(0)
	if unix {
		wantFiles = 5    // the hard link is a file of its own ...
		wantBytes = 1305 // ... whose bytes count once
		wantDirs = 7     // locked is listed, empty
		wantErrs = 2     // locked cannot be read; the non-UTF-8 name is skipped
		if os.Geteuid() == 0 {
			wantErrs = 1 // root reads the locked folder anyway
			wantFiles++
			wantBytes += 777
		}
	}
	if p.Files != wantFiles || p.Bytes != wantBytes || p.Dirs != wantDirs || p.Errors != wantErrs {
		t.Errorf("progress files %d bytes %d dirs %d errors %d; want %d %d %d %d",
			p.Files, p.Bytes, p.Dirs, p.Errors, wantFiles, wantBytes, wantDirs, wantErrs)
	}
	if tr.Get(0).Size != wantBytes {
		t.Errorf("root size %d, want %d", tr.Get(0).Size, wantBytes)
	}
	for _, name := range []string{"link-to-file", "link-to-dir", "loop1", "loop2", "a/self", "fifo"} {
		if find(t, tr, name) != nil {
			t.Errorf("%s is in the tree; links and pipes are skipped", name)
		}
	}
	if n := find(t, tr, "a/one.TXT"); n == nil || n.Ext != "txt" || n.Size != 5 {
		t.Errorf("a/one.TXT = %+v", n)
	}
	if n := find(t, tr, "empty-file"); n == nil || n.Size != 0 || n.IsDir {
		t.Errorf("empty-file = %+v", n)
	}
	if n := find(t, tr, "empty-dir"); n == nil || !n.IsDir || len(n.Children) != 0 {
		t.Errorf("empty-dir = %+v", n)
	}
	if n := find(t, tr, "a/b"); n == nil || n.Size != 1000 {
		t.Errorf("a/b = %+v", n)
	}
	if unix {
		h1, h2 := find(t, tr, "linked/target.dat"), find(t, tr, "a/hardlink.dat")
		if h1 == nil || h2 == nil || h1.Size+h2.Size != 300 || (h1.Size != 0 && h2.Size != 0) {
			t.Errorf("hard links counted %v and %v, want 300 once", h1, h2)
		}
		if n := find(t, tr, "locked"); n == nil || !n.IsDir {
			t.Errorf("locked = %+v", n)
		}
	}
	deep := tr.Root
	for _, part := range []string{"a", "b", "c", "deep.bin"} {
		for _, c := range tr.Get(deep).Children {
			if tr.Get(c).Name == part {
				deep = c
			}
		}
	}
	if got := tr.PathOf(deep); got != filepath.Join(tr.RootPath, "a", "b", "c", "deep.bin") {
		t.Errorf("PathOf = %q", got)
	}
}

func TestScanRootResolvesLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need extra rights on Windows")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "real/f.txt"), 10)
	must(t, os.Symlink(filepath.Join(dir, "real"), filepath.Join(dir, "via")))
	s, tr := scanAll(t, filepath.Join(dir, "via"))
	if p := s.Progress(); p.Files != 1 || p.Bytes != 10 {
		t.Errorf("through a linked root: %+v", p)
	}
	if !strings.HasSuffix(tr.RootPath, "real") || tr.Get(0).Name != "real" {
		t.Errorf("root %q named %q, want the resolved path", tr.RootPath, tr.Get(0).Name)
	}
}

func TestScanErrors(t *testing.T) {
	if _, err := Start(filepath.Join(t.TempDir(), "nope"), Options{}); err == nil || !strings.Contains(err.Error(), "path not found") {
		t.Errorf("missing path: %v", err)
	}
	f := filepath.Join(t.TempDir(), "file.txt")
	write(t, f, 3)
	s, tr := scanAll(t, f)
	if p := s.Progress(); p.Errors != 1 || p.Files != 0 || p.Dirs != 1 || len(tr.Nodes) != 1 {
		t.Errorf("a file as root: %+v, %d nodes", p, len(tr.Nodes))
	}
}

func TestScanCancel(t *testing.T) {
	root := t.TempDir()
	for i := range 200 {
		write(t, filepath.Join(root, "d"+itoa(i), "sub", "f.txt"), 1)
	}
	s, err := Start(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel()
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not stop the scan")
	}
	if st := s.Progress().Status; st != Cancelled {
		t.Errorf("status %s, want cancelled", st)
	}
}

func TestSnapshotWhileRunning(t *testing.T) {
	root := t.TempDir()
	for i := range 300 {
		write(t, filepath.Join(root, "d"+itoa(i%17), "e"+itoa(i%5), "f"+itoa(i)), i)
	}
	s, err := Start(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Snapshots taken during the scan are consistent trees (run with -race).
	for !s.Finished() {
		tr := s.Snapshot()
		var sum uint64
		for _, c := range tr.Get(0).Children {
			sum += tr.Get(c).Size
		}
		if sum != tr.Get(0).Size {
			t.Fatalf("snapshot root %d, children %d", tr.Get(0).Size, sum)
		}
	}
	tr := s.Snapshot()
	if want := uint64(299 * 300 / 2); tr.Get(0).Size != want || s.Progress().Bytes != want {
		t.Errorf("total %d, want %d", tr.Get(0).Size, want)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestElapsedStopsWithTheScan(t *testing.T) {
	s, _ := scanAll(t, t.TempDir())
	a := s.Progress().ElapsedMS
	time.Sleep(30 * time.Millisecond)
	if b := s.Progress().ElapsedMS; a != b {
		t.Errorf("elapsed went on after the scan: %d then %d", a, b)
	}
}
