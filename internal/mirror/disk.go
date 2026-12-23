package mirror

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Disk keeps the copies in a folder. A mark in it says that this is the disk someone chose. When
// the disk is not connected its folder can still be there, empty and on another disk, which must
// not be filled instead.
type Disk struct {
	Dir  string
	Free func(dir string) (uint64, error) // bytes
	Full func(error) bool                 // whether a write failed for want of room
}

const (
	mark    = ".storedit-backup"
	halfway = ".storedit-partial"
	spare   = 64 << 20
)

const about = "Storedit keeps a second copy of your library in this folder. This file tells it that this is the right disk, so leave it here.\n"

var ErrAway = Stop("The backup disk is not connected. Connect it and restart Storedit. If this is a new disk, turn it off and on in Settings.")

// Mark makes the folder the one to back up to.
func (d Disk) Mark() error {
	if i, err := os.Stat(d.Dir); err != nil || !i.IsDir() {
		return Stop("There is no backup folder. Is the disk connected?")
	}
	if err := os.WriteFile(filepath.Join(d.Dir, mark), []byte(about), 0o644); err != nil {
		return Stop("Storedit cannot write to the backup folder. Check who owns it.")
	}
	return nil
}

func (d Disk) Marked() bool {
	_, err := os.Stat(filepath.Join(d.Dir, mark))
	return err == nil
}

func (d Disk) List(ctx context.Context, each func(string, Copy)) error {
	if !d.Marked() {
		return ErrAway
	}
	os.Remove(filepath.Join(d.Dir, halfway)) // from one that was cut short
	return filepath.WalkDir(d.Dir, func(p string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && d.Marked() {
				return nil
			}
			if e != nil && filepath.Dir(p) == d.Dir && ours[e.Name()] == "" { // such as lost+found
				return fs.SkipDir
			}
			return Stop("The backup disk cannot be read: " + plain(err))
		}
		rel, err := filepath.Rel(d.Dir, p)
		if err != nil {
			return err
		}
		if e.IsDir() {
			if filepath.Dir(p) == d.Dir && rel != "." && ours[e.Name()] == "" { // what else is on the disk
				return fs.SkipDir
			}
			return nil
		}
		if i, err := e.Info(); err == nil && i.Mode().IsRegular() {
			each(filepath.ToSlash(rel), Copy{i.Size(), i.ModTime()})
		}
		return nil
	})
}

// The folders in a backup.
const (
	Media    = "media"
	Uploads  = "uploads"
	Database = "database"
)

var ours = map[string]string{Media: Media, Uploads: Uploads, Database: Database}

func (d Disk) Room(need int64) error {
	free, err := d.Free(d.Dir)
	if err != nil {
		return Stop("The backup disk cannot be read: " + plain(err))
	}
	if uint64(need)+spare > free && need > 0 {
		return Stop(fmt.Sprintf("The backup disk is too full: this needs %s, and %s is free.", gb(need), gb(int64(free))))
	}
	return nil
}

func gb(n int64) string {
	if n < 1e9 {
		return fmt.Sprintf("%.0f MB", max(1, float64(n)/1e6))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

func (d Disk) Put(ctx context.Context, name string, f *os.File, size int64, at time.Time, again bool, sent func(int64)) error {
	if !d.Marked() { // looked at for every file, so that nothing lands beside a disk that was taken out
		return ErrAway
	}
	to, tmp := filepath.Join(d.Dir, filepath.FromSlash(name)), filepath.Join(d.Dir, halfway)
	if _, err := os.Lstat(to); err == nil && !again {
		return Trouble("this disk takes it for another file, as only capitals or accents in the names differ")
	}
	mode := fs.FileMode(0o644)
	if strings.HasPrefix(name, Database+"/") || strings.HasPrefix(name, Uploads+"/.locked/") {
		mode = 0o600
	}
	err := d.write(ctx, tmp, to, mode, f, size, at, sent)
	if err == nil {
		return nil
	}
	os.Remove(tmp)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case !d.Marked():
		return ErrAway
	case d.Full(err):
		return Stop("The backup disk is full.")
	}
	var p *fs.PathError
	var l *os.LinkError
	if errors.As(err, &p) && strings.HasPrefix(p.Path, d.Dir) || errors.As(err, &l) {
		if errors.Is(err, fs.ErrPermission) {
			return Trouble("Storedit is not allowed to write it to the backup disk")
		}
		return Trouble("it cannot be written to the backup disk, which may not take its name")
	}
	return err
}

func (d Disk) write(ctx context.Context, tmp, to string, mode fs.FileMode, f *os.File, size int64, at time.Time, sent func(int64)) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	w, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	n, err := io.CopyBuffer(onlyWriter{w}, &meter{r: f, ctx: ctx, sent: sent}, make([]byte, 256<<10))
	if err == nil && n != size {
		err = Trouble("it changed while it was copied. The next backup copies it again")
	}
	if err == nil {
		err = w.Sync() // or a power cut could leave a file that only looks whole
	}
	if err = errors.Join(err, w.Close()); err != nil {
		return err
	}
	os.Chtimes(tmp, at, at)
	return os.Rename(tmp, to)
}

type onlyWriter struct{ io.Writer }

// meter tells how much of a file was read, and stops when ctx ends.
type meter struct {
	r    io.Reader
	ctx  context.Context
	sent func(int64)
}

func (m *meter) Read(b []byte) (int, error) {
	if err := m.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := m.r.Read(b)
	m.sent(int64(n))
	return n, err
}
