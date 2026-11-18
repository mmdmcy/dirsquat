package ui

import "syscall"

// diskSpace is the space available to this user and the filesystem's total, in bytes.
func diskSpace(path string) (avail, total uint64, ok bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0, 0, false
	}
	return uint64(st.Bavail) * uint64(st.Bsize), uint64(st.Blocks) * uint64(st.Bsize), true
}
