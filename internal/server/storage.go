package server

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"storedit/internal/store"
)

// disk is the disk a folder is on. Its total leaves out what the system keeps for itself.
type disk struct {
	id          string
	free, total uint64
}

// Disk is what the page shows of one disk.
type Disk struct {
	Used  int64  `json:"used"` // by the library and Storedit's own files
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
	Media bool   `json:"media"` // the media folder is on it
	id    string
}

// holding is a folder with what Storedit has in it.
type holding struct {
	dir   string
	used  int64
	media bool
}

// disks adds up the places that are on the same disk, in the order they come in.
func disks(places []holding, look func(string) (disk, error)) ([]Disk, error) {
	out := []Disk{}
next:
	for _, p := range places {
		d, err := look(p.dir)
		if err != nil {
			return nil, err
		}
		for n := range out {
			if out[n].id == d.id {
				out[n].Used += p.used
				out[n].Media = out[n].Media || p.media
				continue next
			}
		}
		out = append(out, Disk{Used: p.used, Free: d.free, Total: d.total, Media: p.media, id: d.id})
	}
	return out, nil
}

// diskOf finds the disk of a folder, which may not have been made yet.
func diskOf(dir string) (disk, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return disk{}, err
	}
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			return lookAtDisk(dir)
		}
		dir = filepath.Dir(dir)
	}
}

// freeSpace says how many bytes can still be written in the folder.
func freeSpace(dir string) (uint64, error) {
	d, err := diskOf(dir)
	return d.free, err
}

// working remembers the size of thumbnails, edited videos and other files Storedit made
// for itself. They are not in the index, and there can be too many to count each time.
type working struct {
	mu              sync.Mutex
	at              time.Time
	uploads, thumbs int64
}

const recount = 10 * time.Minute

func (s *Server) workingSize() (uploads, thumbs int64) {
	c := &s.working
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() || time.Since(c.at) > recount {
		c.uploads, c.thumbs = 0, sizeOf(s.Thumbs.Dir)
		list, _ := os.ReadDir(s.Uploads)
		for _, f := range list { // the other folders there hold files of the library
			if f.IsDir() && strings.HasPrefix(f.Name(), ".") {
				c.uploads += sizeOf(filepath.Join(s.Uploads, f.Name()))
			}
		}
		c.at = time.Now()
	}
	return c.uploads, c.thumbs
}

func sizeOf(dir string) (n int64) {
	filepath.WalkDir(dir, func(_ string, f fs.DirEntry, err error) error {
		if err != nil {
			return nil // removed meanwhile, or never made
		}
		if f.Type().IsRegular() {
			if i, err := f.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

// places lists where Storedit keeps things. The folder for new files comes first.
func (s *Server) places(ctx context.Context) ([]holding, error) {
	var media, uploaded, index int64
	err := s.Store.R.QueryRowContext(ctx, `SELECT coalesce(sum(size) FILTER (WHERE root = ?), 0), coalesce(sum(size) FILTER (WHERE root = ?), 0),
		(SELECT page_count * page_size FROM pragma_page_count, pragma_page_size) FROM files WHERE gone = 0`, store.Media, store.Uploads).Scan(&media, &uploaded, &index)
	if err != nil {
		return nil, err
	}
	uploads, thumbs := s.workingSize()
	return []holding{{dir: s.homeDir(ctx)}, {s.Root, media, true}, {dir: s.Uploads, used: uploaded + uploads}, {dir: s.Thumbs.Dir, used: thumbs + index}}, nil
}

// storage says how much room there is on each disk, and how much of it Storedit uses.
func (s *Server) storage(w http.ResponseWriter, r *http.Request) {
	l, err := s.places(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	out, err := disks(l, diskOf)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, out)
}
