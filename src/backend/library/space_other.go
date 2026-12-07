//go:build !(linux || darwin || freebsd || netbsd || openbsd || windows)

package library

import "errors"

// FreeSpace is not available on this platform.
func FreeSpace(dir string) (uint64, error) {
	return 0, errors.New("free space is not available on this platform")
}

// SameVolume cannot be determined on this platform; it reports true.
func SameVolume(a, b string) bool { return true }
