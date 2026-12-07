//go:build windows

package library

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var procGetDiskFreeSpaceExW = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

// FreeSpace returns the bytes available to the current user on the volume
// holding dir.
func FreeSpace(dir string) (uint64, error) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var avail, total, free uint64
	r, _, callErr := procGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free)))
	if r == 0 {
		return 0, &os.PathError{Op: "GetDiskFreeSpaceEx", Path: dir, Err: callErr}
	}
	return avail, nil
}

// SameVolume compares drive letters / UNC shares. Mounted folders inside a
// drive are not detected; the move then fails cleanly with an error.
func SameVolume(a, b string) bool {
	va := filepath.VolumeName(absOrSelf(a))
	vb := filepath.VolumeName(absOrSelf(b))
	return strings.EqualFold(va, vb)
}

func absOrSelf(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
