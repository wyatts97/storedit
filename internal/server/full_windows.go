package server

import (
	"errors"
	"syscall"
)

// full says whether a write failed because the disk has no room left.
func full(err error) bool {
	return errors.Is(err, syscall.Errno(112)) || errors.Is(err, syscall.Errno(39)) // ERROR_DISK_FULL, ERROR_HANDLE_DISK_FULL
}
