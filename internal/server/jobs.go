package server

import (
	"cmp"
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
	"slices"
	"strings"
	"sync"
	"time"

	"storedit/internal/clip"
	"storedit/internal/edit"
	"storedit/internal/meta"
)

// Videos, and converted photos, are made in two lanes. What someone is likely to be waiting for goes
// in the quick one, and what can take hours in the big one. Each makes one at a time, and a big job
// is frozen while a quick one runs. The queue is a table, so what was waiting or half done when the
// server stopped is made after it starts again.

type job struct {
	ID       int64   `json:"id"`
	Kind     string  `json:"kind"` // edit, copy, join, convert, compress, share, standin or studio
	File     int64   `json:"file"`
	Edit     int64   `json:"edit"`
	Body     string  `json:"-"`
	Name     string  `json:"name"`
	Error    string  `json:"error,omitempty"`
	Progress float64 `json:"progress"`       // 0 to 1, or -1 while waiting
	Held     string  `json:"held,omitempty"` // quick: frozen while a quick job runs; same: waits until its own video is compressed
	low      int     // below 0 goes first; 1 was asked for by a rule
	quick    bool
	disk     string // the file's name
	locked   int64  // whose locked or private album the file is in, or 0
	private  int64  // which private album
	recipe   string // of an edit
}

// swift tells the quick jobs from the big ones.
const swift = `(j.kind IN ('edit', 'copy', 'join', 'share', 'standin') OR j.kind = 'convert' AND j.low <= 0 AND f.kind = 1)`

const jobs = `SELECT j.id, j.kind, j.file, j.edit, j.body, j.name, j.error, j.low, ` + swift + `, f.name, f.locked, f.private, CASE j.kind WHEN 'copy' THEN j.body ELSE coalesce(e.body, '') END
	FROM jobs j JOIN files f ON f.id = j.file LEFT JOIN edits e ON e.id = j.edit AND j.kind = 'edit'`

func scanJob(rows *sql.Rows) (j job, err error) {
	err = rows.Scan(&j.ID, &j.Kind, &j.File, &j.Edit, &j.Body, &j.Name, &j.Error, &j.low, &j.quick, &j.disk, &j.locked, &j.private, &j.recipe)
	return
}

// rank puts edits that only copy the video, which takes seconds, before those that encode it.
func (j job) rank() int {
	if j.recipe != "" {
		if r, err := edit.Read([]byte(j.recipe)); err == nil && clip.Copies(r, j.disk) {
			return 0
		}
	}
	return 1
}

// worker is what the queue is doing now.
type worker struct {
	mu         sync.Mutex
	quick, big lane
	made       int // since the start; tells pages to look again
	paused     bool
	wake       chan struct{}
	once       sync.Once
}

type lane struct {
	id       int64 // 0 when resting
	progress float64
	stop     context.CancelFunc
	mark     string // what its unfinished files are called
	replaces int64  // the file it will take the place of
	brake    *clip.Brake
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

// dropStopped stops the running jobs that were taken off the queue.
func (s *Server) dropStopped(ctx context.Context) {
	s.work.mu.Lock()
	defer s.work.mu.Unlock()
	for _, l := range []*lane{&s.work.quick, &s.work.big} {
		var n int
		if l.id == 0 {
			continue
		}
		if err := s.Store.W.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE id = ?`, l.id).Scan(&n); err == nil && n == 0 {
			l.stop()
		}
	}
}

// Work makes videos until ctx ends.
func (s *Server) Work(ctx context.Context) {
	var running sync.WaitGroup
	defer running.Wait()
	q := &s.work
	q.mu.Lock()
	q.quick.brake, q.big.brake = &clip.Brake{}, s.Clips.Brake
	q.mu.Unlock()
	s.pause(s.paused(ctx))
	for ctx.Err() == nil {
		again, err := s.applyRules(ctx)
		err = errors.Join(err, s.lightCopies(ctx))
		if err == nil && !q.held() {
			err = s.next(ctx, &q.quick, &running)
			q.settle() // before a big one starts or goes on
			if err == nil {
				err = s.next(ctx, &q.big, &running)
			}
		}
		q.settle() // whatever went wrong, nothing stays frozen for a quick job that ended
		if err != nil && ctx.Err() == nil {
			log.Printf("queue: %v", err)
			again = time.Minute
		}
		var later <-chan time.Time // never, unless something needs it: whatever changes rings the bell
		if again > 0 {
			later = time.After(again)
		}
		select {
		case <-q.bell():
		case <-later:
		case <-ctx.Done():
		}
	}
}

// settle freezes the big job while a quick one runs, and everything while the queue is paused.
func (q *worker) settle() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.quick.brake.Set(q.paused)
	q.big.brake.Set(q.paused || q.quick.id != 0)
}

// next starts the job whose turn it is, if the lane is free. Only Work calls it.
func (s *Server) next(ctx context.Context, on *lane, running *sync.WaitGroup) error {
	q := &s.work
	q.mu.Lock()
	quick, taken, replaces := on == &q.quick, on.id != 0 || on == &q.big && q.quick.id != 0, q.big.replaces
	q.mu.Unlock()
	if taken {
		return nil
	}
	order := `j.kind <> 'studio', j.low, j.id LIMIT 1`
	if quick {
		order = `j.kind NOT IN ('edit', 'copy'), j.low, j.id LIMIT 100`
	}
	l, err := collect(ctx, s.Store.W, scanJob, jobs+` WHERE j.error = '' AND `+swift+` = ? AND NOT (j.kind = 'edit' AND j.file = ?) ORDER BY `+order, quick, replaces)
	if err != nil || len(l) == 0 {
		return err
	}
	j := slices.MinFunc(l, func(a, b job) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(a.low, b.low), cmp.Compare(a.ID, b.ID))
	})
	run, stop := context.WithCancel(ctx)
	q.mu.Lock()
	on.id, on.progress, on.stop, on.replaces = j.ID, 0, stop, 0
	on.mark = fmt.Sprintf("job-%d-%x", j.ID, time.Now().UnixNano())
	if j.Kind == "compress" {
		var in compression
		if json.Unmarshal([]byte(j.Body), &in) == nil && !in.Keep {
			on.replaces = j.File
		}
	}
	q.mu.Unlock()
	s.dropStopped(ctx) // it may have been taken off in the meantime
	running.Add(1)
	go func() {
		defer running.Done()
		defer s.ring()
		s.carryOut(ctx, run, stop, j, on)
	}()
	return nil
}

// carryOut makes one job and takes it off the queue.
func (s *Server) carryOut(ctx, run context.Context, stop context.CancelFunc, j job, on *lane) {
	start := time.Now()
	err := s.perform(run, j, on)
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
	on.id, on.replaces, on.mark = 0, 0, ""
	s.work.made++
	s.work.mu.Unlock()
	if j.locked > 0 { // it may have waited for this to move
		s.going.Go(func() { s.settle(ctx) })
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

func (s *Server) perform(ctx context.Context, j job, on *lane) error {
	done := func(p float64) {
		s.work.mu.Lock()
		on.progress = p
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
	// has a file of its own, and what earlier ones left is cleared away. The other
	// lane may be halfway through a file, which has to stay.
	old, _ := filepath.Glob(filepath.Join(partial, "job-*"))
	s.work.mu.Lock()
	mark, marks := on.mark, []string{s.work.quick.mark, s.work.big.mark}
	s.work.mu.Unlock()
	for _, p := range old {
		if !slices.ContainsFunc(marks, func(m string) bool { return m != "" && strings.HasPrefix(filepath.Base(p), m) }) {
			os.RemoveAll(p) // some are folders
		}
	}
	tmp := func(ext string) string { return filepath.Join(partial, mark+ext) }
	clips := s.Clips
	if j.quick {
		clips.Brake = on.brake // frozen by itself
	}
	switch j.Kind {
	case "join":
		var ids []int64
		if err := json.Unmarshal([]byte(j.Body), &ids); err != nil {
			return err
		}
		l := make([]clip.Clip, len(ids))
		for n, id := range ids {
			x, err := s.findItem(ctx, id)
			if err == nil && x.locked > 0 { // then so is what comes out
				i = x
			}
			if err == nil {
				l[n], err = s.Clips.Probe(ctx, s.current(x))
			}
			if err != nil {
				return err
			}
		}
		out := tmp(clip.JoinExt(l))
		defer os.Remove(out)
		if err := clips.Join(ctx, l, out, done); err != nil {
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
		if err := clips.Light(ctx, s.current(i), out, done); err != nil {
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
				s.changed(i.ID)
			}
		}
		return os.Rename(out, to)

	case "studio":
		return s.performProject(ctx, j, tmp, done)

	case "standin":
		if j.Body == ofOriginal {
			i.Edit = 0
		}
		if there(s.standinPath(i)) { // asked for twice
			return nil
		}
		out := tmp(".mp4")
		defer os.Remove(out)
		if err := clips.Standin(ctx, s.current(i), out, done); err != nil {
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
		if err := clips.Edit(ctx, s.path(i), out, r, done); err != nil {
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
	if err := clips.Edit(ctx, s.path(i), out, r, done); err != nil {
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
	if err := s.tx(ctx, func(tx *sql.Tx) error { // what is shown must have its size on record
		if _, err := tx.Exec(`UPDATE edits SET w = ?, h = ?, dur = ?, ext = ? WHERE id = ?`, c.W, c.H, int64(math.Round(c.Length*1000)), ext, j.Edit); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE files SET edit = ? WHERE id = ?`, j.Edit, j.File)
		return err
	}); err != nil {
		return err
	}
	s.changed(j.File)
	return nil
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
	// Those being made, then what failed, then what is next. Hundreds may be waiting.
	q := &s.work
	q.mu.Lock()
	quick, big := q.quick.id, q.big.id
	q.mu.Unlock()
	l, err := collect(r.Context(), s.Store.R, scanJob, jobs+` ORDER BY j.id NOT IN (?, ?), j.error = '', NOT `+swift+`, j.kind <> 'studio', j.low, j.id LIMIT 20`, quick, big)
	var total int
	if err == nil {
		err = s.Store.R.QueryRowContext(r.Context(), `SELECT count(*) FROM jobs WHERE error = ''`).Scan(&total)
	}
	if err != nil {
		fail(w, err)
		return
	}
	open := s.isOpen(r, false)
	q.mu.Lock()
	for n := range l {
		j := &l[n]
		if j.locked > 0 && (j.locked != who(r).ID || j.private == 0 && !open) {
			j.Name, j.File, j.Edit = "A locked file", 0, 0
		}
		j.Progress = -1
		switch {
		case j.ID == q.quick.id:
			j.Progress = q.quick.progress
		case j.ID == q.big.id:
			j.Progress = q.big.progress
			if q.quick.id != 0 {
				j.Held = "quick"
			}
		case j.Kind == "edit" && j.Error == "" && j.File == q.big.replaces:
			j.Held = "same"
		}
	}
	made, paused := q.made, q.paused
	q.mu.Unlock()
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
	var n, places int // all from the library, or all from the same album apart from it
	in.IDs = s.only(r, in.IDs, true)
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT count(*), count(DISTINCT f.locked || ' ' || f.private) FROM json_each(?) j JOIN files f ON f.id = j.value WHERE f.kind = 2 AND f.gone = 0`, pack(in.IDs)).Scan(&n, &places); err != nil {
		fail(w, err)
		return
	}
	if n != len(in.IDs) || n < 2 || places > 1 {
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
