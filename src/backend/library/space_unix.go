//go:build linux || darwin || freebsd || netbsd || openbsd

package library

import (
	"os"
	"syscall"
)

// FreeSpace returns the bytes available to the current user on the volume
// holding dir.
func FreeSpace(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, &os.PathError{Op: "statfs", Path: dir, Err: err}
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// SameVolume reports whether two existing paths are on the same device, so a
// rename between them cannot fail with a cross-device error. It returns true
// when either path cannot be inspected (the move itself then reports it).
func SameVolume(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	if err1 != nil || err2 != nil {
		return true
	}
	da, ok1 := sa.Sys().(*syscall.Stat_t)
	db, ok2 := sb.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 {
		return true
	}
	return da.Dev == db.Dev
}
