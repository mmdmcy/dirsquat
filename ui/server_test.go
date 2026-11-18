package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mmdmcy/dirsquat/core"
)

const port = 43210

func newServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	s, err := New(port)
	if err != nil {
		t.Fatal(err)
	}
	s.reveal = func(string) error { return nil }
	return s, s.Handler()
}

// do sends one request; with auth it carries the session cookie.
func do(h http.Handler, s *Server, method, target, host, origin, body string, auth bool) *httptest.ResponseRecorder {
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	r.Host = host
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if auth {
		r.AddCookie(&http.Cookie{Name: s.cookieName(), Value: s.token})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const good = "127.0.0.1:43210"

func noCORS(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	for k := range w.Header() {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("CORS header sent: %s", k)
		}
	}
}

func TestRefusals(t *testing.T) {
	s, h := newServer(t)
	cases := []struct {
		name, method, target, host, origin string
		auth                               bool
		want                               int
	}{
		{"no token", "GET", "/api/state", good, "", false, 403},
		{"no token, page", "GET", "/", good, "", false, 403},
		{"wrong token in URL", "GET", "/?token=00", good, "", false, 403},
		{"wrong cookie", "GET", "/api/state", good, "", false, 403},
		{"foreign host", "GET", "/api/state", "evil.example:43210", "", true, 403},
		{"rebinding host, other port", "GET", "/api/state", "127.0.0.1:80", "", true, 403},
		{"host without port", "GET", "/api/state", "localhost", "", true, 403},
		{"foreign origin", "GET", "/api/state", good, "http://evil.example", true, 403},
		{"foreign origin, POST", "POST", "/api/quit", good, "https://evil.example", true, 403},
		{"null origin", "POST", "/api/scan", good, "null", true, 403},
		{"same host, other port origin", "GET", "/api/state", good, "http://127.0.0.1:1", true, 403},
		{"token right, host wrong", "GET", "/?token=" + s.token, "evil.example", "", false, 403},
		{"allowed", "GET", "/api/state", good, "", true, 200},
		{"allowed via localhost", "GET", "/api/state", "localhost:43210", "http://localhost:43210", true, 200},
		{"allowed with own origin", "POST", "/api/ping", good, "http://127.0.0.1:43210", true, 204},
	}
	for _, c := range cases {
		r := do(h, s, c.method, c.target, c.host, c.origin, "", c.auth)
		if c.name == "wrong cookie" {
			req := httptest.NewRequest("GET", c.target, nil)
			req.Host = c.host
			req.AddCookie(&http.Cookie{Name: s.cookieName(), Value: strings.Repeat("0", 64)})
			r = httptest.NewRecorder()
			h.ServeHTTP(r, req)
		}
		if r.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, r.Code, c.want)
		}
		noCORS(t, r)
	}
	select {
	case <-s.Quit():
		t.Error("a refused quit ended the server")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestTokenHandshake(t *testing.T) {
	s, h := newServer(t)
	w := do(h, s, "GET", "/?token="+s.token, good, "", "", false)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("handshake: %d to %q", w.Code, w.Header().Get("Location"))
	}
	ck := w.Result().Cookies()
	if len(ck) != 1 || ck[0].Value != s.token || !ck[0].HttpOnly || ck[0].SameSite != http.SameSiteStrictMode || ck[0].Path != "/" {
		t.Fatalf("cookie %+v", ck)
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Error("no content security policy")
	}
	page := do(h, s, "GET", "/", good, "", "", true)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "<canvas") {
		t.Fatalf("page: %d", page.Code)
	}
	for _, f := range []string{"/app.js", "/style.css"} {
		if r := do(h, s, "GET", f, good, "", "", true); r.Code != 200 {
			t.Errorf("%s: %d", f, r.Code)
		}
	}
	if len(s.token) != 64 {
		t.Errorf("token of %d characters", len(s.token))
	}
	other, _ := New(port)
	if other.token == s.token {
		t.Error("two servers share a token")
	}
}

func TestScanThroughAPI(t *testing.T) {
	s, h := newServer(t)
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "sub", "a.go"), make([]byte, 3000), 0o644)
	os.WriteFile(filepath.Join(root, "b.txt"), make([]byte, 1000), 0o644)
	os.WriteFile(filepath.Join(root, "noext"), make([]byte, 10), 0o644)

	body, _ := json.Marshal(map[string]string{"path": root})
	w := do(h, s, "POST", "/api/scan", good, "http://127.0.0.1:43210", string(body), true)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Scanning") {
		t.Fatalf("scan: %d %s", w.Code, w.Body)
	}
	var st stateView
	for deadline := time.Now().Add(10 * time.Second); ; {
		w = do(h, s, "GET", "/api/state?zoom=0&w=800&h=600", good, "", "", true)
		st = stateView{}
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if st.Status != core.Running || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Status != core.Finished || st.Tree == nil || st.Files != 3 {
		t.Fatalf("state %+v", st)
	}
	if !strings.HasPrefix(st.Message, "Done — 3 files, 3.92 KB in ") {
		t.Errorf("message %q", st.Message)
	}
	tv := st.Tree
	if len(tv.Children) != 3 || tv.Children[0].Name != "sub" || !tv.Children[0].Zoomable || tv.Children[0].Color != "#465a78" {
		t.Errorf("children %+v", tv.Children)
	}
	if tv.Children[0].Pct != "74.8" {
		t.Errorf("pct %q", tv.Children[0].Pct)
	}
	if len(tv.Rects) != 3 || tv.Rects[0][1] != 2 || tv.Rects[0][2] != 2 {
		t.Errorf("rects %v (2 px padding)", tv.Rects)
	}
	if len(tv.Legend) != 3 || tv.Legend[0].Name != ".go" || tv.Legend[2].Name != "(no ext)" || tv.Legend[2].Color != "#788ca0" {
		t.Errorf("legend %+v", tv.Legend)
	}

	// Zoom into sub: breadcrumbs, a parent for right-click.
	sub := tv.Children[0].ID
	w = do(h, s, "GET", "/api/state?zoom="+itoa(int(sub))+"&w=400&h=300", good, "", "", true)
	st = stateView{}
	json.Unmarshal(w.Body.Bytes(), &st)
	if st.Tree.Zoom != sub || len(st.Tree.Crumbs) != 2 || st.Tree.Crumbs[0].Name != st.Tree.RootPath || st.Tree.Parent == nil || *st.Tree.Parent != 0 {
		t.Errorf("zoomed %+v", st.Tree)
	}
	// An ID that does not exist falls back to the root.
	w = do(h, s, "GET", "/api/state?zoom=99999&w=400&h=300", good, "", "", true)
	st = stateView{}
	json.Unmarshal(w.Body.Bytes(), &st)
	if st.Tree.Zoom != 0 {
		t.Errorf("unknown zoom kept: %d", st.Tree.Zoom)
	}

	var revealed string
	s.reveal = func(p string) error { revealed = p; return nil }
	w = do(h, s, "POST", "/api/reveal", good, "", `{"id":`+itoa(int(sub))+`}`, true)
	if revealed != filepath.Join(st.Tree.RootPath, "sub") || !strings.Contains(w.Body.String(), "Opened ") {
		t.Errorf("reveal %q: %s", revealed, w.Body)
	}
	if w = do(h, s, "POST", "/api/reveal", good, "", `{"id":99999}`, true); w.Code != 400 {
		t.Errorf("reveal of an unknown node: %d", w.Code)
	}

	w = do(h, s, "POST", "/api/scan", good, "", `{"path":"  "}`, true)
	if !strings.Contains(w.Body.String(), "Enter a path to scan.") {
		t.Errorf("empty path: %s", w.Body)
	}
	w = do(h, s, "POST", "/api/scan", good, "", `{"path":"/does/not/exist/x"}`, true)
	if !strings.Contains(w.Body.String(), "Failed to start scan: path not found") {
		t.Errorf("missing path: %s", w.Body)
	}
}

func TestPickerAndQuit(t *testing.T) {
	s, h := newServer(t)
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "one"), 0o755)
	os.MkdirAll(filepath.Join(root, "two"), 0o755)
	os.WriteFile(filepath.Join(root, "file"), nil, 0o644)
	w := do(h, s, "GET", "/api/dirs?path="+root, good, "", "", true)
	var d struct {
		Path, Parent, Error string
		Dirs                []string
		Places              []crumbP
	}
	json.Unmarshal(w.Body.Bytes(), &d)
	if d.Path != root || d.Parent != filepath.Dir(root) || len(d.Dirs) != 2 || len(d.Places) < 1 || d.Places[0].Name != "Home" {
		t.Errorf("dirs %+v", d)
	}
	w = do(h, s, "GET", "/api/dirs?path="+filepath.Join(root, "nope"), good, "", "", true)
	json.Unmarshal(w.Body.Bytes(), &d)
	if d.Error == "" {
		t.Error("no error for a missing folder")
	}

	do(h, s, "POST", "/api/quit", good, "", "{}", true)
	select {
	case <-s.Quit():
	case <-time.After(2 * time.Second):
		t.Error("quit did not end the server")
	}
}

func TestByeEnds(t *testing.T) {
	s, h := newServer(t)
	do(h, s, "POST", "/api/bye", good, "", "", true)
	s.mu.Lock()
	s.byeAt = time.Now().Add(-byeGrace - time.Second)
	s.mu.Unlock()
	go s.watchIdle()
	select {
	case <-s.Quit():
	case <-time.After(3 * time.Second):
		t.Error("the goodbye did not end the server")
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
