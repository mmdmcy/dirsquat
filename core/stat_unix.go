//go:build unix

package core

import (
	"os"
	"syscall"
)

// deviceID is the filesystem a path lives on, to stop at mount points.
func deviceID(info os.FileInfo) (uint64, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true
}

// inodeKey identifies a file with more than one hard link, so its bytes count once.
func inodeKey(info os.FileInfo) ([2]uint64, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || uint64(st.Nlink) <= 1 {
		return [2]uint64{}, false
	}
	return [2]uint64{uint64(st.Dev), uint64(st.Ino)}, true
}
