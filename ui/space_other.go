//go:build !linux && !darwin && !windows

package ui

// diskSpace is not known on this system; the free-space line is left out.
func diskSpace(string) (avail, total uint64, ok bool) { return 0, 0, false }
