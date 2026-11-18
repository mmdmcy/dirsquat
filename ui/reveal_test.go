//go:build unix && !darwin

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stub puts a stand-in program on PATH that writes its arguments to a file.
func stub(t *testing.T, dir, name, log string) {
	t.Helper()
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func waitFile(t *testing.T, p string) []string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		}
	}
	t.Fatalf("%s was not written", p)
	return nil
}

// The commands are those of the original reveal.rs: first the freedesktop
// FileManager1 call through dbus-send, then (no dbus-send) the folder through
// xdg-open.
func TestRevealCommands(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "my folder", "file one.txt")
	os.MkdirAll(filepath.Dir(target), 0o755)
	os.WriteFile(target, []byte("x"), 0o644)

	bin := filepath.Join(work, "bin")
	os.Mkdir(bin, 0o755)
	dbusLog, xdgLog := filepath.Join(work, "dbus.log"), filepath.Join(work, "xdg.log")
	stub(t, bin, "dbus-send", dbusLog)
	stub(t, bin, "xdg-open", xdgLog)
	t.Setenv("PATH", bin)

	if err := revealInFileManager(target); err != nil {
		t.Fatal(err)
	}
	got := waitFile(t, dbusLog)
	want := []string{"--session", "--dest=org.freedesktop.FileManager1", "--type=method_call",
		"/org/freedesktop/FileManager1", "org.freedesktop.FileManager1.ShowItems",
		"array:string:file://" + strings.ReplaceAll(target, " ", "%20"), "string:"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("dbus-send %q\nwant      %q", got, want)
	}

	os.Remove(filepath.Join(bin, "dbus-send"))
	if err := revealInFileManager(target); err != nil {
		t.Fatal(err)
	}
	if got := waitFile(t, xdgLog); len(got) != 1 || got[0] != filepath.Dir(target) {
		t.Errorf("xdg-open %q, want the folder %q", got, filepath.Dir(target))
	}
	os.Remove(xdgLog)
	if err := revealInFileManager(filepath.Dir(target)); err != nil {
		t.Fatal(err)
	}
	if got := waitFile(t, xdgLog); len(got) != 1 || got[0] != filepath.Dir(target) {
		t.Errorf("xdg-open %q for a folder, want the folder itself", got)
	}

	if err := revealInFileManager(filepath.Join(work, "missing")); err == nil || !strings.Contains(err.Error(), "path does not exist") {
		t.Errorf("missing path: %v", err)
	}
}
