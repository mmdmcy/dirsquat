package ui

import "path/filepath"

func reveal(path string) error {
	full := path
	if abs, err := filepath.Abs(path); err == nil {
		full = abs
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			full = real
		}
	}
	return start("explorer", "/select,"+full)
}

func openURL(url string) error {
	return start("rundll32", "url.dll,FileProtocolHandler", url)
}
