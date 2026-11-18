package ui

import "syscall"

// diskSpace is the space available to this user and the filesystem's total,
// in bytes, as statvfs counts them (fragment size times blocks).
func diskSpace(path string) (avail, total uint64, ok bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0, 0, false
	}
	bs := uint64(st.Frsize)
	if bs == 0 {
		bs = uint64(st.Bsize)
	}
	return uint64(st.Bavail) * bs, uint64(st.Blocks) * bs, true
}
