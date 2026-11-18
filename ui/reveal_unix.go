//go:build unix && !darwin

package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func reveal(path string) error {
	// Ask the running file manager (Nautilus, Dolphin, Nemo, ...) to show the
	// item selected. Like the original, a dbus-send that starts counts as done.
	if start("dbus-send", "--session", "--dest=org.freedesktop.FileManager1", "--type=method_call",
		"/org/freedesktop/FileManager1", "org.freedesktop.FileManager1.ShowItems",
		"array:string:"+fileURI(path), "string:") == nil {
		return nil
	}
	// Fallback: open the folder (the path itself if a folder, else its parent).
	folder := path
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		if parent := filepath.Dir(path); parent != "" {
			folder = parent
		}
	}
	return openWithLauncher(folder)
}

// openWithLauncher tries the desktop launchers in the order the Rust `open`
// crate did; the first that starts decides the result by its exit status.
func openWithLauncher(target string) error {
	safe := target
	if strings.HasPrefix(safe, "-") {
		safe = "./" + safe
	}
	launchers := [][]string{
		{"xdg-open", safe},
		{"gio", "open", safe},
		{"gnome-open", safe},
		{"kde-open", "--", target},
	}
	var lastErr error
	for _, l := range launchers {
		err := exec.Command(l[0], l[1:]...).Run()
		var exitErr *exec.ExitError
		switch {
		case err == nil:
			return nil
		case errors.As(err, &exitErr):
			return fmt.Errorf("%s: %v", l[0], err)
		}
		lastErr = err
	}
	return lastErr
}

// fileURI is the path as a file:// URI with spaces encoded, as the original
// wrote it for the FileManager1 call.
func fileURI(path string) string {
	abs := path
	if a, err := filepath.Abs(path); err == nil {
		abs = a
		if real, err := filepath.EvalSymlinks(a); err == nil {
			abs = real
		}
	}
	return "file://" + strings.ReplaceAll(abs, " ", "%20")
}

// openURL opens the page in the default browser. It starts xdg-open and does
// not wait: some launchers stay until the browser closes.
func openURL(url string) error { return start("xdg-open", url) }
