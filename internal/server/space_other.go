//go:build !windows

package server

import "golang.org/x/sys/unix"

// freeSpace says how many bytes can still be written in the folder.
func freeSpace(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}
