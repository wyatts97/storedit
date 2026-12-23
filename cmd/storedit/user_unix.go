//go:build unix

package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// become gives up root for good. A container starts as root, so that it can make
// the data folder that user's own and join the group that owns the graphics
// card, whose number is different on every computer.
func become(who, backup string, folders ...string) error {
	if who == "" || os.Getuid() != 0 {
		return nil
	}
	a, b, both := strings.Cut(who, ":")
	uid, err := strconv.Atoi(a)
	gid := uid
	if err == nil && both {
		gid, err = strconv.Atoi(b)
	}
	if err != nil || uid < 0 || gid < 0 {
		return fmt.Errorf("the user must be given as numbers, such as 1000:1000, not %q", who)
	}
	if uid == 0 {
		return nil
	}
	for _, f := range folders {
		if f == "" {
			continue
		}
		if err := os.MkdirAll(f, 0o700); err != nil {
			return err
		}
		if s, ok := stat(f); ok && int(s.Uid) == uid {
			continue
		}
		filepath.WalkDir(f, func(p string, _ fs.DirEntry, err error) error {
			if err == nil {
				os.Lchown(p, uid, gid) // what cannot be changed shows when it is written to
			}
			return nil
		})
	}
	// A new disk belongs to root. Only its top folder changes hands, as the rest may be someone
	// else's, and it is not made if it is missing: then the disk is not connected.
	if backup != "" {
		if s, ok := stat(backup); ok && s.Uid == 0 {
			os.Lchown(backup, uid, gid)
		}
	}
	groups := []int{gid}
	cards, _ := filepath.Glob("/dev/dri/renderD*")
	for _, c := range cards {
		if s, ok := stat(c); ok && s.Gid != 0 {
			groups = append(groups, int(s.Gid))
		}
	}
	if err := syscall.Setgroups(groups); err != nil {
		return err
	}
	if err := syscall.Setgid(gid); err != nil {
		return err
	}
	return syscall.Setuid(uid)
}

func stat(p string) (*syscall.Stat_t, bool) {
	fi, err := os.Stat(p)
	if err != nil {
		return nil, false
	}
	s, ok := fi.Sys().(*syscall.Stat_t)
	return s, ok
}
