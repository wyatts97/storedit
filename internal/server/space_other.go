//go:build !windows

package server

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// lookAtDisk measures the disk a folder is on. The part only root may fill is left out.
func lookAtDisk(dir string) (disk, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return disk{}, err
	}
	var at unix.Stat_t
	if err := unix.Stat(dir, &at); err != nil {
		return disk{}, err
	}
	block, free := uint64(st.Bsize), uint64(st.Bavail)
	return disk{id: fmt.Sprint(at.Dev), free: free * block, total: (uint64(st.Blocks) - uint64(st.Bfree) + free) * block}, nil
}
