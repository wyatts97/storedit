package server

import (
	"os"
	"syscall"
)

// sparse lets a file be long without taking room on the disk.
func sparse(f *os.File) {
	var n uint32
	syscall.DeviceIoControl(syscall.Handle(f.Fd()), 0x900c4, nil, 0, nil, 0, &n, nil) // FSCTL_SET_SPARSE
}
