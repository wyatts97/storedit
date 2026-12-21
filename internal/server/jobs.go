package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"storedit/internal/clip"
	"storedit/internal/edit"
	"storedit/internal/meta"
)

// Videos, and converted photos, are made one at a time. The queue is a table, so what was waiting or
// half done when the server stopped is made after it starts again.

type job struct {
	ID       int64   `json:"id"`
	Kind     string  `json:"kind"` // edit, copy, join, convert, compress, share, standin or studio
	File     int64   `json:"file"`
	Edit     int64   `json:"edit"`
	Body     string  `json:"-"`
	Name     string  `json:"name"`
	Error    string  `json:"error,omitempty"`
	Progress float64 `json:"progress"` // 0 to 1, or -1 while waiting
	low      int     // below 0 goes first; 1 was asked for by a rule
}

const jobs = `SELECT id, kind, file, edit, body, name, error, low FROM jobs`

func scanJob(rows *sql.Rows) (j job, err error) {
	err = rows.Scan(&j.ID, &j.Kind, &j.File, &j.Edit, &j.Body, &j.Name, &j.Error, &j.low)
	return
}

// worker is what the queue is doing now.
type worker struct {
	mu       sync.Mutex
	id       int64 // 0 when resting
	progress float64
	made     int // since the start; tells pages to look again
	paused   bool
	stop     context.CancelFunc
	wake     chan struct{}
	once     sync.Once
}

func (q *worker) bell() chan struct{} {
	q.once.Do(func() { q.wake = make(chan struct{}, 1) })
	return q.wake
}

func (s *Server) queue(ctx context.Context, kind string, file, edit int64, body, name string) (id int64, err error) {
	if name == "" {
		if err := s.Store.R.QueryRowContext(ctx, `SELECT coalesce(nullif(label, ''), name) FROM files WHERE id = ?`, file).Scan(&name); err != nil {
			return 0, err
		}
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if kind == "edit" { // only the newest edit of a file is worth making
			if _, err := tx.Exec(`DELETE FROM jobs WHERE kind = 'edit' AND file = ? AND edit <> ?`, file, edit); err != nil {
				return err
			}
			err := tx.QueryRow(`UPDATE jobs SET error = '' WHERE kind = 'edit' AND edit = ? RETURNING id`, edit).Scan(&id)
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		return tx.QueryRow(`INSERT INTO jobs (kind, file, edit, body, name) VALUES (?,?,?,?,?) RETURNING id`, kind, file, edit, body, name).Scan(&id)
	})
	s.dropStopped(ctx)
	s.ring()
	return id, err
}

// ring has the queue look again, at once.
func (s *Server) ring() {
	select {
	case s.work.bell() <- struct{}{}:
	default:
	}
}

// dropStopped stops the running job if it was taken off the queue.
func (s *Server) dropStopped(ctx context.Context) {
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	if s.work.id == 0 {
		return
	}
	var n int
	if err := s.Store.W.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE id = ?`, s.work.id).Scan(&n); err == nil && n == 0 {
		s.work.stop()
	}
}

// Work makes videos until ctx ends.
func (s *Server) Work(ctx context.Context) {
	s.pause(s.paused(ctx))
	for ctx.Err() == nil {
		err := errors.Join(s.applyRules(ctx), s.lightCopies(ctx))
		var l []job
		if err == nil && !s.work.held() {
			l, err = collect(ctx, s.Store.W, scanJob, jobs+` WHERE error = '' ORDER BY low, id LIMIT 1`)
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("queue: %v", err)
		}
		if len(l) == 0 {
			select {
			case <-s.work.bell():
			case <-time.After(time.Minute):
			case <-ctx.Done():
			}
			continue
		}
		j, start := l[0], time.Now()
		run, stop := context.WithCancel(ctx)
		s.work.mu.Lock()
		s.work.id, s.work.progress, s.work.stop = j.ID, 0, stop
		s.work.mu.Unlock()
		s.dropStopped(ctx) // it may have been taken off in the meantime
		err = s.perform(run, j)
		if err != nil { // whatever stops Storedit can stop ffmpeg a moment sooner, and that is no failure
			select {
			case <-run.Done():
			case <-time.After(300 * time.Millisecond):
			}
		}
		stopped := run.Err() != nil
		stop()
		if a := clip.Already(""); j.low > 0 && errors.As(err, &a) {
			err = nil // a rule does not complain that there is nothing to do
		}
		switch {
		case stopped: // taken off the queue, or shutting down and staying on it
		case err != nil:
			log.Printf("making %s: %v", j.Name, err)
			s.Store.W.ExecContext(ctx, `UPDATE jobs SET error = ? WHERE id = ?`, plain(err), j.ID)
		default:
			log.Printf("made %s in %v", j.Name, time.Since(start).Round(100*time.Millisecond))
			s.Store.W.ExecContext(ctx, `DELETE FROM jobs WHERE id = ?`, j.ID)
			s.learn(ctx)
		}
		s.work.mu.Lock()
		s.work.id = 0
		s.work.made++
		s.work.mu.Unlock()
	}
}

func plain(err error) string {
	var m clip.Message
	var a clip.Already
	switch {
	case errors.As(err, &a):
		return string(a)
	case errors.As(err, &m):
		return string(m)
	case full(err), strings.Contains(err.Error(), "No space left"):
		return "The server's disk is full."
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, os.ErrNotExist):
		return "The file is no longer there."
	}
	return unmade
}

const unmade = "This could not be made. The server log has the details."

func (s *Server) findItem(ctx context.Context, id int64) (Item, error) {
	l, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.id = ?`, id)
	if err == nil && len(l) == 0 { // a project may know it from before it was compressed
		l, err = collect(ctx, s.Store.R, scanItem, items+` WHERE f.id = (SELECT file FROM replaced WHERE was = ?)`, id)
	}
	if err == nil && len(l) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		return Item{}, err
	}
	return l[0], nil
}

func (s *Server) perform(ctx context.Context, j job) error {
	done := func(p float64) {
		s.work.mu.Lock()
		s.work.progress = p
		s.work.mu.Unlock()
	}
	i, err := s.findItem(ctx, j.File)
	if err != nil {
		return err
	}
	partial := filepath.Join(s.Uploads, ".partial")
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return err
	}
	// When Storedit is killed, the ffmpeg it started goes on writing. So every try
	// has a file of its own, and what earlier ones left is cleared away.
	old, _ := filepath.Glob(filepath.Join(partial, "job-*"))
	for _, p := range old {
		os.RemoveAll(p) // some are folders
	}
	try := time.Now().UnixNano()
	tmp := func(ext string) string {
		return filepath.Join(partial, fmt.Sprintf("job-%d-%x%s", j.ID, try, ext))
	}
	switch j.Kind {
	case "join":
		var ids []int64
		if err := json.Unmarshal([]byte(j.Body), &ids); err != nil {
			return err
		}
		l := make([]clip.Clip, len(ids))
		for n, id := range ids {
			i, err := s.findItem(ctx, id)
			if err == nil {
				l[n], err = s.Clips.Probe(ctx, s.current(i))
			}
			if err != nil {
				return err
			}
		}
		out := tmp(clip.JoinExt(l))
		defer os.Remove(out)
		if err := s.Clips.Join(ctx, l, out, done); err != nil {
			return err
		}
		return s.keepVideo(ctx, out, "Edited", renamed(cleanName(i.Name), "joined", filepath.Ext(out)), i)

	case "convert":
		var in conversion
		if err := json.Unmarshal([]byte(j.Body), &in); err != nil {
			return err
		}
		return s.convertOne(ctx, i, in, tmp, done)

	case "compress":
		var in compression
		if err := json.Unmarshal([]byte(j.Body), &in); err != nil {
			return err
		}
		return s.compressOne(ctx, i, in, tmp, done)

	case "share":
		out, to := tmp(".mp4"), s.lightPath(i)
		defer os.Remove(out)
		if err := s.Clips.Light(ctx, s.current(i), out, done); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if i.W == 0 && i.Edit == 0 { // a kind of video whose size the index cannot read by itself
			if c, err := s.Clips.Probe(ctx, s.path(i)); err == nil {
				if _, err := s.Store.W.ExecContext(ctx, `UPDATE files SET w = ?, h = ?, orient = 1, dur = ? WHERE id = ?`, c.W, c.H, int64(math.Round(c.Length*1000)), i.ID); err != nil {
					return err
				}
				s.stale.Store(true)
			}
		}
		return os.Rename(out, to)

	case "studio":
		return s.performProject(ctx, j, tmp, done)

	case "standin":
		if there(s.standinPath(i)) { // asked for twice
			return nil
		}
		out := tmp(".mp4")
		defer os.Remove(out)
		if err := s.Clips.Standin(ctx, s.current(i), out, done); err != nil {
			return err
		}
		return place(out, s.standinPath(i))

	case "copy":
		r, err := edit.Read([]byte(j.Body))
		if err != nil {
			return err
		}
		out := tmp(clip.Ext(r, s.path(i)))
		defer os.Remove(out)
		if err := s.Clips.Edit(ctx, s.path(i), out, r, done); err != nil {
			return err
		}
		return s.keepVideo(ctx, out, "Edited", renamed(cleanName(i.Name), "edited", filepath.Ext(out)), i)
	}

	var body string
	if err := s.Store.W.QueryRowContext(ctx, `SELECT body FROM edits WHERE id = ?`, j.Edit).Scan(&body); err != nil {
		return err
	}
	r, err := edit.Read([]byte(body))
	if err != nil {
		return err
	}
	ext := clip.Ext(r, s.path(i))
	out, to := tmp(ext), s.editedPath(j.File, j.Edit, ext)
	defer os.Remove(out)
	if err := s.Clips.Edit(ctx, s.path(i), out, r, done); err != nil {
		return err
	}
	c, err := s.Clips.Probe(ctx, out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := os.Rename(out, to); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error { // what is shown must have its size on record
		if _, err := tx.Exec(`UPDATE edits SET w = ?, h = ?, dur = ?, ext = ? WHERE id = ?`, c.W, c.H, int64(math.Round(c.Length*1000)), ext, j.Edit); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE files SET edit = ? WHERE id = ?`, j.Edit, j.File)
		s.stale.Store(true)
		return err
	})
}

func (s *Server) keepVideo(ctx context.Context, tmp, dir, name string, from Item) error {
	c, err := s.Clips.Probe(ctx, tmp)
	if err != nil {
		return err
	}
	_, err = s.keepMade(context.WithoutCancel(ctx), tmp, dir, name, meta.Info{Width: c.W, Height: c.H, Duration: time.Duration(c.Length * float64(time.Second))}, from.ID, from.Taken)
	return err
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	// The one being made, then what failed, then what is next. Hundreds may be waiting.
	s.work.mu.Lock()
	now := s.work.id
	s.work.mu.Unlock()
	l, err := collect(r.Context(), s.Store.R, scanJob, jobs+` ORDER BY id <> ?, error = '', low, id LIMIT 20`, now)
	var total int
	if err == nil {
		err = s.Store.R.QueryRowContext(r.Context(), `SELECT count(*) FROM jobs WHERE error = ''`).Scan(&total)
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.work.mu.Lock()
	for n := range l {
		l[n].Progress = -1
		if l[n].ID == s.work.id {
			l[n].Progress = s.work.progress
		}
	}
	made, paused := s.work.made, s.work.paused
	s.work.mu.Unlock()
	reply(w, map[string]any{"jobs": l, "waiting": total, "paused": paused, "made": made})
}

// dropJob cancels a job, or clears away one that failed. An edit that was never
// made leaves the history as well.
func (s *Server) dropJob(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithoutCancel(r.Context())
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var edit int64
		err := tx.QueryRow(`DELETE FROM jobs WHERE id = ? RETURNING edit`, number(r, "id")).Scan(&edit)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // just finished
		}
		if err == nil {
			_, err = tx.Exec(`DELETE FROM edits WHERE id = ? AND ext = '' AND w = 0`, edit)
		}
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.dropStopped(ctx)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	var in struct{ IDs []int64 }
	if !read(w, r, &in) {
		return
	}
	if len(in.IDs) < 2 || len(in.IDs) > edit.MaxParts || !s.Clips.Ready() {
		refuse(w, problem(fmt.Sprintf("Choose between 2 and %d videos to join.", edit.MaxParts)))
		return
	}
	var n int
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT count(*) FROM json_each(?) j JOIN files f ON f.id = j.value WHERE f.kind = 2 AND f.gone = 0`, pack(in.IDs)).Scan(&n); err != nil {
		fail(w, err)
		return
	}
	if n != len(in.IDs) {
		refuse(w, problem("Only videos can be joined."))
		return
	}
	id, err := s.queue(context.WithoutCancel(r.Context()), "join", in.IDs[0], 0, pack(in.IDs), "")
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"job": id})
}
