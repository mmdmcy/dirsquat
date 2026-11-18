// Package ui serves dirsquat's interface as a page on 127.0.0.1: the scan
// state, the treemap rectangles, the folder picker and reveal.
package ui

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mmdmcy/dirsquat/core"
)

//go:embed web
var webFS embed.FS

// How long the server waits for the page before it ends by itself. The page
// pings every 10 s; a hidden tab may be held to one timer a minute.
const (
	idleTimeout = 3 * time.Minute
	byeGrace    = 15 * time.Second
	snapshotGap = 100 * time.Millisecond
)

// Server is one dirsquat session: the token, the scan and the page's state.
type Server struct {
	token  string
	port   int
	quit   chan struct{}
	once   sync.Once
	reveal func(string) error

	mu       sync.Mutex
	scan     *core.Scan
	snap     *core.Tree
	snapAt   time.Time
	snapDone bool // the snapshot taken after the scan ended
	reported bool // the ending's message is set
	message  string
	free     *[2]uint64
	legend   []legendItem
	lastSeen time.Time
	byeAt    time.Time
}

// New makes a server for a listener on 127.0.0.1:port.
func New(port int) (*Server, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return &Server{
		token:   hex.EncodeToString(b),
		port:    port,
		quit:    make(chan struct{}),
		reveal:  revealInFileManager,
		message: "Pick a folder and click Scan.",
	}, nil
}

// URL is the address that opens the page; it carries the token once.
func (s *Server) URL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/?token=%s", s.port, s.token)
}

// Quit is closed when the page asks to quit or has gone away.
func (s *Server) Quit() <-chan struct{} { return s.quit }

// Stop ends the session.
func (s *Server) Stop() { s.once.Do(func() { close(s.quit) }) }

// OpenBrowser opens url in the system's default browser.
func OpenBrowser(url string) error { return openURL(url) }

// Run serves on ln until Quit, then cancels any scan.
func (s *Server) Run(ln net.Listener) error {
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go s.watchIdle()
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-s.quit:
	}
	s.mu.Lock()
	if s.scan != nil {
		s.scan.Cancel()
	}
	s.mu.Unlock()
	return srv.Close()
}

// watchIdle ends the session once the page has gone: a goodbye from the page
// with no request after it, or no request at all for idleTimeout. Before the
// first request it waits for ever (with --no-browser the page may come late).
func (s *Server) watchIdle() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.quit:
			return
		case now := <-t.C:
			s.mu.Lock()
			seen, bye := s.lastSeen, s.byeAt
			s.mu.Unlock()
			if seen.IsZero() {
				continue
			}
			if (!bye.IsZero() && now.Sub(bye) > byeGrace) || now.Sub(seen) > idleTimeout {
				s.Stop()
				return
			}
		}
	}
}

// Handler is the whole HTTP surface, behind the checks in guard.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(web)
	mux.Handle("GET /", files)
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/dirs", s.handleDirs)
	mux.HandleFunc("POST /api/scan", s.handleScan)
	mux.HandleFunc("POST /api/cancel", s.handleCancel)
	mux.HandleFunc("POST /api/reveal", s.handleReveal)
	mux.HandleFunc("POST /api/ping", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /api/bye", s.handleBye)
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		go func() { time.Sleep(100 * time.Millisecond); s.Stop() }()
	})
	return s.guard(mux)
}

func (s *Server) cookieName() string { return "dirsquat_" + strconv.Itoa(s.port) }

// guard refuses, in order: a Host other than 127.0.0.1:PORT or
// localhost:PORT (DNS rebinding), an Origin other than this page's
// (cross-site requests), and a request without the token. The token comes in
// the URL once and is then kept in an HttpOnly, SameSite=Strict cookie. No
// CORS header is ever sent.
func (s *Server) guard(next http.Handler) http.Handler {
	p := strconv.Itoa(s.port)
	hosts := map[string]bool{"127.0.0.1:" + p: true, "localhost:" + p: true}
	origins := map[string]bool{"http://127.0.0.1:" + p: true, "http://localhost:" + p: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if !hosts[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !origins[o] {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if q := r.URL.Query().Get("token"); q != "" {
			if !s.tokenOK(q) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: s.token, Path: "/",
				HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie(s.cookieName())
		if err != nil || !s.tokenOK(c.Value) {
			http.Error(w, "forbidden: open dirsquat from the address it printed", http.StatusForbidden)
			return
		}
		s.mu.Lock()
		s.lastSeen = time.Now()
		if r.URL.Path != "/api/bye" {
			s.byeAt = time.Time{}
		}
		s.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) tokenOK(v string) bool {
	return subtle.ConstantTimeCompare([]byte(v), []byte(s.token)) == 1
}

func (s *Server) handleBye(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.byeAt = time.Now()
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(v)
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	var req struct{ Path string }
	if err := readJSON(r, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	path := strings.TrimSpace(req.Path)
	s.mu.Lock()
	defer s.mu.Unlock()
	if path == "" {
		s.message = "Enter a path to scan."
		writeJSON(w, map[string]string{"message": s.message})
		return
	}
	if s.scan != nil {
		s.scan.Cancel()
	}
	scan, err := core.Start(path, core.Options{})
	if err != nil {
		s.message = "Failed to start scan: " + err.Error()
		writeJSON(w, map[string]string{"message": s.message})
		return
	}
	s.free = nil
	if a, t, ok := diskSpace(path); ok {
		s.free = &[2]uint64{a, t}
	}
	s.scan, s.snap, s.snapDone, s.reported, s.legend = scan, nil, false, false, nil
	s.message = "Scanning " + path + "…"
	writeJSON(w, map[string]any{"message": s.message, "started": true})
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.scan != nil {
		s.scan.Cancel()
		s.message = "Cancelling…"
	}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReveal(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID core.NodeID }
	if err := readJSON(r, &req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	snap := s.snap
	s.mu.Unlock()
	var msg string
	switch {
	case snap == nil:
		msg = "Nothing to reveal — scan first."
	case int(req.ID) >= len(snap.Nodes):
		http.Error(w, "unknown node", http.StatusBadRequest)
		return
	default:
		path := snap.PathOf(req.ID)
		if err := s.reveal(path); err != nil {
			msg = "Reveal failed: " + err.Error()
		} else {
			msg = "Opened " + path
		}
	}
	s.mu.Lock()
	s.message = msg
	s.mu.Unlock()
	writeJSON(w, map[string]string{"message": msg})
}

// refresh takes a new snapshot at most every 100 ms while scanning, and once
// more when the scan has ended, judged by the same progress p the page gets.
// It sets the ending's message.
func (s *Server) refresh(p core.Progress) {
	finished := p.Status != core.Running
	if s.snapDone || (!finished && time.Since(s.snapAt) < snapshotGap && s.snap != nil) {
		return
	}
	s.snap = s.scan.Snapshot()
	s.snapAt = time.Now()
	s.snapDone = finished
	s.legend = buildLegend(s.snap)
	if finished && !s.reported {
		s.reported = true
		switch p.Status {
		case core.Finished:
			s.message = fmt.Sprintf("Done — %d files, %s in %s", p.Files, core.FormatBytes(p.Bytes), core.FormatDuration(p.ElapsedMS))
		case core.Cancelled:
			s.message = "Scan cancelled."
		case core.Failed:
			msg := p.Error
			if msg == "" {
				msg = "unknown error"
			}
			s.message = "Scan failed: " + msg
		}
	}
}

type legendItem struct {
	Name     string `json:"name"`
	Color    string `json:"color"`
	SizeText string `json:"sizeText"`
	size     uint64
}

// buildLegend is the twelve extensions with the most bytes.
func buildLegend(t *core.Tree) []legendItem {
	sums := map[string]uint64{}
	for i := range t.Nodes {
		n := &t.Nodes[i]
		if n.IsDir || n.Size == 0 {
			continue
		}
		sums[n.Ext] += n.Size
	}
	items := make([]legendItem, 0, len(sums))
	for ext, size := range sums {
		name := "(no ext)"
		if ext != "" {
			name = "." + ext
		}
		items = append(items, legendItem{Name: name, Color: colorForExtension(ext).css(), SizeText: core.FormatBytes(size), size: size})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].size != items[j].size {
			return items[i].size > items[j].size
		}
		return items[i].Name < items[j].Name
	})
	if len(items) > 12 {
		items = items[:12]
	}
	return items
}

type crumb struct {
	ID   core.NodeID `json:"id"`
	Name string      `json:"name"`
}

type child struct {
	ID       core.NodeID `json:"id"`
	Name     string      `json:"name"`
	Size     uint64      `json:"size"`
	SizeText string      `json:"sizeText"`
	Pct      string      `json:"pct"`
	Dir      bool        `json:"dir"`
	Zoomable bool        `json:"zoomable"`
	Color    string      `json:"color"`
}

type treeView struct {
	RootPath string       `json:"rootPath"`
	Sep      string       `json:"sep"`
	Zoom     core.NodeID  `json:"zoom"`
	ZoomPath string       `json:"zoomPath"`
	Parent   *core.NodeID `json:"parent"`
	Crumbs   []crumb      `json:"crumbs"`
	Children []child      `json:"children"`
	Rects    [][5]float32 `json:"rects"`
	Legend   []legendItem `json:"legend"`
	Nodes    int          `json:"nodes"`
}

type stateView struct {
	Status      core.Status `json:"status"`
	Files       uint64      `json:"files"`
	Dirs        uint64      `json:"dirs"`
	Errors      uint64      `json:"errors"`
	BytesText   string      `json:"bytesText"`
	ElapsedText string      `json:"elapsedText"`
	Message     string      `json:"message"`
	Free        string      `json:"free,omitempty"`
	StartPath   string      `json:"startPath"`
	Tree        *treeView   `json:"tree"`
}

// handleState returns the progress and, once there is a tree, the view of the
// zoomed folder: breadcrumbs, its children by size, and the treemap
// rectangles laid out for a canvas of w by h (2 px of padding, as before).
func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	zoom64, _ := strconv.ParseUint(q.Get("zoom"), 10, 32)
	cw, _ := strconv.ParseFloat(q.Get("w"), 32)
	ch, _ := strconv.ParseFloat(q.Get("h"), 32)

	s.mu.Lock()
	st := stateView{Status: core.Finished, StartPath: defaultStartPath()}
	if s.scan != nil {
		p := s.scan.Progress()
		s.refresh(p)
		st.Status, st.Files, st.Dirs, st.Errors = p.Status, p.Files, p.Dirs, p.Errors
		st.BytesText, st.ElapsedText = core.FormatBytes(p.Bytes), core.FormatDuration(p.ElapsedMS)
	}
	st.Message = s.message
	if s.free != nil {
		st.Free = fmt.Sprintf("Disk free %s / %s", core.FormatBytes(s.free[0]), core.FormatBytes(s.free[1]))
	}
	snap, legend := s.snap, s.legend
	s.mu.Unlock()

	if snap != nil {
		st.Tree = view(snap, core.NodeID(zoom64), float32(cw), float32(ch))
		st.Tree.Legend = legend
	}
	writeJSON(w, st)
}

func view(t *core.Tree, zoom core.NodeID, cw, ch float32) *treeView {
	if int(zoom) >= len(t.Nodes) {
		zoom = t.Root
	}
	v := &treeView{RootPath: t.RootPath, Sep: string(filepath.Separator), Zoom: zoom, ZoomPath: t.PathOf(zoom), Nodes: len(t.Nodes)}
	if n := t.Get(zoom); n.HasParent {
		p := n.Parent
		v.Parent = &p
	}
	for _, id := range t.Breadcrumbs(zoom) {
		name := t.Get(id).Name
		if id == t.Root {
			name = t.RootPath
		}
		v.Crumbs = append(v.Crumbs, crumb{id, name})
	}
	total := max(t.Get(zoom).Size, 1)
	for _, id := range t.ChildrenBySize(zoom) {
		n := t.Get(id)
		c := colorForExtension(n.Ext)
		if n.IsDir {
			c = dirColor
		}
		v.Children = append(v.Children, child{
			ID: id, Name: n.Name, Size: n.Size, SizeText: core.FormatBytes(n.Size),
			Pct: strconv.FormatFloat(float64(n.Size)/float64(total)*100, 'f', 1, 64),
			Dir: n.IsDir, Zoomable: n.IsDir && len(n.Children) > 0, Color: c.css(),
		})
	}
	const pad = 2
	for _, r := range core.Layout(t, zoom, pad, pad, cw-pad*2, ch-pad*2) {
		v.Rects = append(v.Rects, [5]float32{float32(r.Node), r.X, r.Y, r.W, r.H})
	}
	return v
}

func defaultStartPath() string {
	for _, k := range []string{"HOME", "USERPROFILE"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return "."
}

// handleDirs lists the folders in one folder for the picker, with the places
// to jump to: home, and on Windows every drive.
func (s *Server) handleDirs(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		path = defaultStartPath()
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	out := struct {
		Path   string   `json:"path"`
		Parent string   `json:"parent,omitempty"`
		Dirs   []string `json:"dirs"`
		Places []crumbP `json:"places"`
		Error  string   `json:"error,omitempty"`
	}{Path: path, Dirs: []string{}, Places: places()}
	if parent := filepath.Dir(path); parent != path {
		out.Parent = parent
	}
	entries, err := os.ReadDir(path)
	if err != nil && len(entries) == 0 {
		out.Error = err.Error()
		var pe *fs.PathError
		if errors.As(err, &pe) {
			out.Error = pe.Err.Error()
		}
	}
	for _, e := range entries {
		if e.IsDir() {
			out.Dirs = append(out.Dirs, e.Name())
		}
	}
	writeJSON(w, out)
}

type crumbP struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func places() []crumbP {
	p := []crumbP{{"Home", defaultStartPath()}}
	if runtime.GOOS == "windows" {
		for d := 'A'; d <= 'Z'; d++ {
			root := string(d) + `:\`
			if _, err := os.Stat(root); err == nil {
				p = append(p, crumbP{string(d) + ":", root})
			}
		}
	} else {
		p = append(p, crumbP{"/", "/"})
	}
	return p
}
