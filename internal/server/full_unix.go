//go:build unix

package server

import (
	"errors"
	"syscall"
)

// full says whether a write failed because the disk has no room left.
func full(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }
