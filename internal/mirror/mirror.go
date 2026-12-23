// Package mirror keeps a second copy of folders somewhere else: on another disk (disk.go) or in
// a cloud that speaks S3 (s3.go). Files are copied as they are, under the same names, so getting
// them back needs no Storedit. It never deletes anything there.
package mirror

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Copy is a file that is there already.
type Copy struct {
	Size int64
	Time time.Time // of the file on a disk, and of the upload in a cloud
}

// Target is where the copies go. Names have slashes and no first one.
type Target interface {
	List(ctx context.Context, each func(name string, c Copy)) error
	// Put writes a file in one piece: until all of it is there, the copy from before stays.
	// sent is told about progress, and gets less than 0 for what has to be sent again.
	Put(ctx context.Context, name string, f *os.File, size int64, at time.Time, again bool, sent func(int64)) error
	// Room fails if this many bytes surely do not fit.
	Room(need int64) error
}

// Tree is a folder to copy, with all that is in it.
type Tree struct {
	From string
	As   string // the folder it becomes
	// Take leaves out a file or folder. Without it, all but names with a dot in front are taken.
	Take func(rel string) bool
	// Quiet says that the name of a file is not for everyone who sees what went wrong.
	Quiet func(rel string) bool
}

// File is a single file to copy.
type File struct {
	Path, Name string
	Size       int64
	Time       time.Time
	quiet      bool
}

// Stop is a reason to give up on all files, and not only on one. It is meant to be read by people.
type Stop string

func (s Stop) Error() string { return string(s) }

// Trouble is what went wrong with one file, for people.
type Trouble string

func (t Trouble) Error() string { return string(t) }

// Down says that nobody answered, also not after trying again for a while.
type Down string

func (d Down) Error() string { return string(d) }

type Progress struct {
	Step              string
	Done, Total       int
	Bytes, TotalBytes int64
	Files             int // what there is to keep, copied before or not
	FilesBytes        int64
	Copied            int
	CopiedBytes       int64
	Failed            int
	Failures          []string // the first few
}

const (
	named    = 20 // failures that are told by name
	inARow   = 3  // files that find nobody there before it gives up
	tolerant = 2 * time.Second
)

// Run copies what is new or changed. report is called often, from one goroutine at a time.
func Run(ctx context.Context, first []File, trees []Tree, to Target, report func(Progress)) (Progress, error) {
	p := Progress{Step: "Comparing", Failures: []string{}}
	report(p)
	have := map[string]Copy{}
	if err := to.List(ctx, func(name string, c Copy) { have[name] = c }); err != nil {
		return p, err
	}
	failed := func(name string, err error) {
		p.Failed++
		if len(p.Failures) < named {
			p.Failures = append(p.Failures, name+": "+plain(err))
		}
	}
	var todo []File
	now := time.Now()
	look := func(f File) {
		p.Files++
		p.FilesBytes += f.Size
		c, ok := have[f.Name]
		// A date in the future says nothing about when a file was changed.
		if ok && c.Size == f.Size && (!f.Time.After(c.Time.Add(tolerant)) || f.Time.After(now)) {
			return
		}
		todo = append(todo, f)
		p.TotalBytes += f.Size
	}
	for _, f := range first {
		look(f)
	}
	for _, t := range trees {
		if err := walk(ctx, t, look, failed); err != nil {
			return p, err
		}
	}
	p.Total = len(todo)
	if err := to.Room(p.TotalBytes); err != nil {
		return p, err
	}
	p.Step = "Copying"
	report(p)
	row := 0
	for _, f := range todo {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		at := p.Bytes
		_, again := have[f.Name]
		size, err := copyOne(ctx, f, to, again, func(n int64) { p.Bytes += n; report(p) })
		var stop Stop
		var down Down
		switch {
		case ctx.Err() != nil:
			return p, ctx.Err()
		case errors.As(err, &stop):
			return p, err
		case errors.Is(err, fs.ErrNotExist): // deleted or moved since
			p.Files--
			p.FilesBytes -= f.Size
		case err != nil:
			name := f.Name
			if f.quiet {
				name = "A locked file"
			}
			failed(name, err)
			if errors.As(err, &down) {
				if row++; row == inARow {
					return p, Stop(down)
				}
			}
		default:
			row = 0
			p.Copied++
			p.CopiedBytes += size
		}
		p.Bytes = at + f.Size
		p.Done++
		report(p)
	}
	return p, nil
}

func plain(err error) string {
	var t Trouble
	var d Down
	switch {
	case errors.As(err, &t):
		return string(t)
	case errors.As(err, &d):
		return string(d)
	case errors.Is(err, fs.ErrPermission):
		return "Storedit is not allowed to read it"
	}
	var p *fs.PathError
	if errors.As(err, &p) { // without the path, which may be one of a locked file
		return p.Err.Error()
	}
	return err.Error()
}

func copyOne(ctx context.Context, f File, to Target, again bool, sent func(int64)) (int64, error) {
	r, err := os.Open(f.Path)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	was, err := r.Stat()
	if err != nil {
		return 0, err
	}
	if err := to.Put(ctx, f.Name, r, was.Size(), was.ModTime(), again, sent); err != nil {
		return 0, err
	}
	// Changed meanwhile, the copy can be half of each. The next time it is newer than the copy.
	if is, err := os.Stat(f.Path); err == nil && (is.Size() != was.Size() || !is.ModTime().Equal(was.ModTime())) {
		return 0, Trouble("it changed while it was copied. The next backup copies it again")
	}
	return was.Size(), nil
}

// walk finds the files of a tree. A folder that cannot be read is a failure of its own.
func walk(ctx context.Context, t Tree, each func(File), failed func(string, error)) error {
	return filepath.WalkDir(t.From, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, bad := filepath.Rel(t.From, p)
		if bad != nil {
			return bad
		}
		rel = filepath.ToSlash(rel)
		quiet := t.Quiet != nil && rel != "." && t.Quiet(rel)
		if err != nil {
			if rel != "." && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			name := strings.TrimSuffix(t.As+"/"+rel, "/.")
			if quiet {
				name = "A locked file"
			}
			failed(name, err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if rel == "." {
			return nil
		}
		take := !strings.HasPrefix(d.Name(), ".")
		if t.Take != nil {
			take = t.Take(rel)
		}
		if d.IsDir() {
			if !take {
				return fs.SkipDir
			}
			return nil
		}
		if !take || !d.Type().IsRegular() {
			return nil
		}
		i, err := d.Info()
		if err != nil {
			return nil // just deleted
		}
		each(File{Path: p, Name: t.As + "/" + rel, Size: i.Size(), Time: i.ModTime(), quiet: quiet})
		return nil
	})
}
