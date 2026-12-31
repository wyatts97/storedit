package server

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"storedit/internal/meta"
)

// Automatic tags are worked out from what the index knows about a file, each
// time they are asked for. None is stored as a tag, so they cannot be out of
// date, and turning them off leaves nothing behind.
var automatic = []string{"8K", "4K", "1440p", "1080p", "720p", "HDR", "Edited", "Finalized", "Compressed"}

const ( // places in automatic; the ones before are sizes
	tagHDR = iota + 5
	tagEdited
	tagFinalized
	tagCompressed
)

// What was done to make a file, as bits in files.made.
const (
	madeFinal = 1 << iota
	madeSmall
	madeEdit // saved as a copy
)

// sizeTag is the largest size a video fills in one direction, so that wide and
// square ones count too, or -1. Where a video has a usual shape it agrees with
// shape in facts.ts.
func sizeTag(w, h int) int {
	for n, short := range []int{4320, 2160, 1440, 1080, 720} {
		if min(w, h) >= short || max(w, h) >= short*16/9 {
			return n
		}
	}
	return -1
}

// tagged is a file with its automatic tags, one bit for each.
type tagged struct {
	id      int64
	tags    int
	trashed bool
}

// everyAutomatic is kept: working it out takes a moment in a large library.
func (s *Server) everyAutomatic(ctx context.Context) ([]tagged, error) {
	return s.allTags.get(ctx, s.Store, func(ctx context.Context) ([]tagged, error) {
		return s.automatics(ctx, `f.gone = 0 AND f.kind < 3 AND f.hidden = 0`)
	})
}

// automatics gives the files that have automatic tags, by id, or none when they are off.
func (s *Server) automatics(ctx context.Context, where string, args ...any) ([]tagged, error) {
	if !s.automaticOn(ctx) {
		return nil, nil
	}
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (t tagged, err error) {
		var kind meta.Kind
		var w, h, edit, made int
		var hdr bool
		err = rows.Scan(&t.id, &kind, &w, &h, &edit, &made, &hdr, &t.trashed)
		if n := sizeTag(w, h); kind == meta.Video && n >= 0 {
			t.tags |= 1 << n
		}
		if hdr {
			t.tags |= 1 << tagHDR
		}
		if edit > 0 || made&madeEdit > 0 {
			t.tags |= 1 << tagEdited
		}
		if made&madeFinal > 0 {
			t.tags |= 1 << tagFinalized
		}
		if made&madeSmall > 0 {
			t.tags |= 1 << tagCompressed
		}
		return
	}, `SELECT f.id, f.kind, coalesce(e.w, f.w), coalesce(e.h, f.h), f.edit, f.made, f.hdr = 1 AND `+read1+`, f.trashed > 0 FROM files f LEFT JOIN edits e ON e.id = f.edit WHERE `+where+` ORDER BY f.id`, args...)
	return slices.DeleteFunc(l, func(t tagged) bool { return t.tags == 0 }), err
}

// read1 says that files.hdr is about what is shown now. It is stamp, in SQL.
const read1 = `f.hdrat = f.mtime / 1000000000 % 100000 + f.edit * 100000`

func (s *Server) automaticOn(ctx context.Context) bool {
	var v string
	s.Store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = 'automatic'`).Scan(&v)
	return v == "on"
}

func (s *Server) listAutomatic(w http.ResponseWriter, r *http.Request) {
	l, err := s.everyAutomatic(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	tags, count := []group{}, make([]int, len(automatic))
	for _, t := range l {
		for n := range automatic {
			if !t.trashed {
				count[n] += t.tags >> n & 1
			}
		}
	}
	for n, name := range automatic {
		g := group{Name: name, Count: count[n]}
		if g.Count > 0 {
			tags = append(tags, g)
		}
	}
	reply(w, map[string]any{"on": s.automaticOn(r.Context()), "left": s.learning.togo(), "tags": tags})
}

func (s *Server) automaticFiles(w http.ResponseWriter, r *http.Request) {
	l, err := s.withAutomatic(r.Context(), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, l)
}

// withAutomatic lists the files that have the automatic tag of this name.
func (s *Server) withAutomatic(ctx context.Context, name string) ([]int64, error) {
	ids := []int64{}
	n := slices.IndexFunc(automatic, func(a string) bool { return strings.EqualFold(a, name) })
	if n < 0 {
		return ids, nil
	}
	l, err := s.everyAutomatic(ctx)
	for _, t := range l {
		if t.tags>>n&1 == 1 && !t.trashed {
			ids = append(ids, t.id)
		}
	}
	return ids, err
}

func (s *Server) setAutomatic(w http.ResponseWriter, r *http.Request) {
	var in struct{ On bool }
	if !read(w, r, &in) {
		return
	}
	if _, err := s.Store.W.ExecContext(r.Context(), `INSERT INTO settings (name, value) VALUES ('automatic', ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value`,
		map[bool]string{true: "on", false: "off"}[in.On]); err != nil {
		fail(w, err)
		return
	}
	s.learn(s.life()) // goes on after this request
	w.WriteHeader(http.StatusNoContent)
}

// learning is the reading of what the index cannot tell by itself.
type learning struct {
	mu             sync.Mutex
	running, again bool
	left           int
}

func (l *learning) togo() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.running {
		return 0
	}
	return max(1, l.left)
}

// learn finds out which videos are HDR, in the background. It is called when
// videos may have been added or changed, and does nothing while automatic tags are off.
func (s *Server) learn(ctx context.Context) {
	l := &s.learning
	if !s.Clips.Ready() || !s.automaticOn(ctx) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running {
		l.again = true
		return
	}
	l.running = true
	s.going.Go(func() {
		for {
			if err := s.readHDR(ctx); err != nil && ctx.Err() == nil {
				log.Printf("automatic tags: %v", err)
			}
			l.mu.Lock()
			if !l.again || ctx.Err() != nil {
				l.running, l.again, l.left = false, false, 0
				l.mu.Unlock()
				return
			}
			l.again = false
			l.mu.Unlock()
		}
	})
}

func (s *Server) readHDR(ctx context.Context) error {
	ids, err := collect(ctx, s.Store.R, one[int64], `SELECT f.id FROM files f WHERE f.kind = 2 AND f.gone = 0 AND f.hidden = 0 AND NOT (`+read1+`) ORDER BY f.taken DESC`)
	if err != nil || len(ids) == 0 {
		return err
	}
	start, total := time.Now(), 0
	type answer struct {
		ok   bool
		hdr  bool
		w, h int
		dur  int64
	}
	for part := range slices.Chunk(ids, 100) {
		if !s.automaticOn(ctx) { // turned off in the meantime
			return ctx.Err()
		}
		s.learning.mu.Lock()
		s.learning.left = len(ids) - total
		s.learning.mu.Unlock()
		todo, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.id IN (SELECT value FROM json_each(?))`, pack(part))
		if err != nil {
			return err
		}
		found := make([]answer, len(todo))
		var wg sync.WaitGroup
		slots := make(chan struct{}, max(1, runtime.NumCPU()/4)) // leave most for people
		for n, i := range todo {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				if ctx.Err() != nil {
					return
				}
				p := s.current(i)
				c, err := s.Clips.Probe(ctx, p)
				if err != nil {
					// One that cannot be read is not tried again until it changes. One that
					// is not there, such as on a drive that is unplugged, is.
					_, gone := os.Stat(p)
					found[n].ok = gone == nil && !errors.Is(err, fs.ErrNotExist)
					return
				}
				found[n] = answer{true, c.HDR, c.W, c.H, int64(math.Round(c.Length * 1000))}
			})
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return err
		}
		var sized []int64
		if err := s.tx(ctx, func(tx *sql.Tx) error {
			for n, i := range todo {
				f := found[n]
				if !f.ok {
					continue
				}
				if _, err := tx.ExecContext(ctx, `UPDATE files SET hdr = ?, hdrat = ? WHERE id = ? AND mtime = ? AND edit = ?`, f.hdr, stamp(i.MTime, i.Edit), i.ID, i.MTime, i.Edit); err != nil {
					return err
				}
				if i.W == 0 && i.Edit == 0 && f.w > 0 { // a kind of video whose size the index cannot read by itself
					if _, err := tx.ExecContext(ctx, `UPDATE files SET w = ?, h = ?, orient = 1, dur = ? WHERE id = ?`, f.w, f.h, f.dur, i.ID); err != nil {
						return err
					}
					sized = append(sized, i.ID)
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if len(sized) > 0 {
			s.changed(sized...)
		}
		total += len(part)
	}
	if total > 20 {
		log.Printf("read %d videos for automatic tags in %v", total, time.Since(start).Round(time.Second))
	}
	return nil
}
