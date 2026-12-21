package server

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// lookAtDisk measures the disk a folder is on.
func lookAtDisk(dir string) (disk, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return disk{}, err
	}
	d := disk{id: strings.ToUpper(filepath.VolumeName(dir))}
	err = windows.GetDiskFreeSpaceEx(p, &d.free, &d.total, nil)
	return d, err
}
