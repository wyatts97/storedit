package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"storedit/internal/clip"
	"storedit/internal/meta"
	"storedit/internal/scan"
	"storedit/internal/store"
	"storedit/internal/thumb"
)

// conversion is what the queue is told to make. Photos and videos have their
// own wishes, so that a mixed selection can be converted in one go.
type conversion struct {
	Video *clip.Want `json:"video,omitempty"`
	Photo *clip.Want `json:"photo,omitempty"`
	Album string     `json:"album,omitempty"` // where copies go as well
	Owner int64      `json:"owner,omitempty"` // who makes the album, if it is new
}

func (c conversion) check(ready bool) error {
	if c.Video == nil && c.Photo == nil {
		return problem("Choose what to make.")
	}
	if c.Video != nil {
		if !ready {
			return problem("Videos cannot be converted, because ffmpeg is not installed on the server.")
		}
		if err := c.Video.Check(); err != nil {
			return problem(err.Error())
		}
	}
	if c.Photo != nil && (thumb.PhotoExt(*c.Photo) == "" || c.Photo.Format == "webp" && !ready) {
		return problem("Choose a format and size from the list.")
	}
	return nil
}

func (s *Server) convert(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64
		conversion
	}
	if !read(w, r, &in) {
		return
	}
	if err := in.check(s.Clips.Ready()); err != nil {
		refuse(w, err)
		return
	}
	in.Owner = who(r).ID
	body, _ := json.Marshal(in.conversion)
	res, err := s.Store.W.ExecContext(context.WithoutCancel(r.Context()), `INSERT INTO jobs (kind, file, body, name)
		SELECT 'convert', f.id, ?, coalesce(nullif(f.label, ''), f.name) FROM json_each(?) j JOIN files f ON f.id = j.value
		WHERE f.gone = 0 AND (f.kind = 1 AND ? OR f.kind = 2 AND ?)`, body, pack(s.only(r, in.IDs, true)), in.Photo != nil, in.Video != nil)
	if err != nil {
		fail(w, err)
		return
	}
	s.ring()
	n, _ := res.RowsAffected()
	reply(w, map[string]any{"jobs": n})
}

func (s *Server) convertOne(ctx context.Context, i Item, in conversion, tmp func(ext string) string, done func(float64)) error {
	want := in.Photo
	if i.Kind == meta.Video {
		want = in.Video
	}
	if want == nil {
		return nil
	}
	var id int64
	if i.Kind == meta.Photo {
		b, pw, ph, err := s.Thumbs.Convert(ctx, s.source(i), *want)
		if err != nil {
			return err
		}
		if ext := thumb.PhotoExt(*want); i.Edit == 0 && int64(len(b)) >= i.Size && typeOf(ext) == i.Type {
			return clip.Already("This photo is small enough already. A copy would not be smaller.")
		}
		if id, err = s.keepBytes(ctx, b, "Converted", converted(i.Name, *want, thumb.PhotoExt(*want)), meta.Info{Width: pw, Height: ph, Orientation: 1}, i.ID, i.Taken); err != nil {
			return err
		}
	} else {
		out := tmp(want.Ext())
		defer os.Remove(out)
		if err := s.Clips.Convert(ctx, s.current(i), out, *want, done); err != nil {
			return err
		}
		c, err := s.Clips.Probe(ctx, out)
		if err != nil {
			return err
		}
		info := meta.Info{Width: c.W, Height: c.H, Duration: time.Duration(c.Length * float64(time.Second))}
		if id, err = s.keepMade(context.WithoutCancel(ctx), out, "Converted", converted(i.Name, *want, want.Ext()), info, i.ID, i.Taken); err != nil {
			return err
		}
	}
	if in.Album == "" || i.locked > 0 {
		return nil
	}
	_, err := s.Store.W.ExecContext(context.WithoutCancel(ctx), `INSERT INTO albums (name, owner, created) VALUES (?, ?, unixepoch()) ON CONFLICT (name) DO NOTHING`, in.Album, in.Owner)
	if err == nil {
		_, err = s.Store.W.ExecContext(context.WithoutCancel(ctx), `INSERT OR IGNORE INTO album_files (album, file) SELECT id, ? FROM albums WHERE name = ?`, id, in.Album)
	}
	return err
}

// converted names a copy after what was asked for.
func converted(name string, w clip.Want, ext string) string {
	name = cleanName(name)
	switch {
	case w.Format == "sdr":
		return renamed(name, "SDR", ext)
	case w.Fit >= 1e6:
		return renamed(name, fmt.Sprintf("%d MB", w.Fit/1e6), ext)
	case w.Fit > 0:
		return renamed(name, fmt.Sprintf("%d KB", w.Fit/1000), ext)
	case w.Side > 0 && meta.KindOf(name) == meta.Video:
		return renamed(name, fmt.Sprintf("%dp", w.Side), ext)
	case w.Side > 0:
		return renamed(name, fmt.Sprintf("%d px", w.Side), ext)
	case !strings.EqualFold(path.Ext(name), ext):
		return strings.TrimSuffix(name, path.Ext(name)) + ext
	}
	return renamed(name, "smaller", ext)
}

// Pausing

func (w *worker) held() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.paused
}

func (s *Server) paused(ctx context.Context) bool {
	var v string
	s.Store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = 'paused'`).Scan(&v)
	return v == "1"
}

func (s *Server) pause(on bool) {
	s.work.mu.Lock()
	s.work.paused = on
	s.work.mu.Unlock()
	s.work.settle()
}

// setPause stops the queue where it is, or lets it go on. It stays that way
// after a restart.
func (s *Server) setPause(w http.ResponseWriter, r *http.Request) {
	var in struct{ Paused bool }
	if !read(w, r, &in) {
		return
	}
	v := "0"
	if in.Paused {
		v = "1"
	}
	if _, err := s.Store.W.ExecContext(r.Context(), `INSERT INTO settings (name, value) VALUES ('paused', ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value`, v); err != nil {
		fail(w, err)
		return
	}
	s.pause(in.Paused)
	s.ring()
	w.WriteHeader(http.StatusNoContent)
}

// dropJobs empties the queue.
func (s *Server) dropJobs(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithoutCancel(r.Context())
	err := s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM edits WHERE ext = '' AND w = 0 AND id IN (SELECT edit FROM jobs WHERE kind = 'edit')`)
		if err == nil {
			_, err = tx.Exec(`DELETE FROM jobs`)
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

// Rules: every file of a kind above some size gets a copy made by itself.

type rule struct {
	ID    int64           `json:"id"`
	Kind  meta.Kind       `json:"kind"`
	Over  int64           `json:"over"` // bytes
	Make  json.RawMessage `json:"make"`
	since int64
}

func scanRule(rows *sql.Rows) (x rule, err error) {
	var b string
	err = rows.Scan(&x.ID, &x.Kind, &x.Over, &b, &x.since)
	x.Make = json.RawMessage(b)
	return
}

const rules = `SELECT id, kind, over, body, since FROM rules ORDER BY id`

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	list(w, r, s.Store.R, scanRule, rules)
}

func (s *Server) addRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Over     int64
		Existing bool // files that are here already too
		conversion
	}
	if !read(w, r, &in) {
		return
	}
	err := in.check(s.Clips.Ready())
	if err == nil && (in.Video == nil) == (in.Photo == nil) {
		err = problem("A rule is about photos or about videos.")
	}
	if err == nil && (in.Over < 0 || in.Over > 1e15) {
		err = problem("Choose a size.")
	}
	if err == nil && in.Album != "" {
		in.Album, err = label(in.Album)
	}
	if err != nil {
		refuse(w, err)
		return
	}
	kind := meta.Video
	if in.Photo != nil {
		kind = meta.Photo
	}
	body, _ := json.Marshal(in.conversion)
	s.exec(w, r, `INSERT INTO rules (kind, over, body, since) SELECT ?, ?, ?, CASE WHEN ? THEN 0 ELSE coalesce((SELECT seq FROM sqlite_sequence WHERE name = 'files'), 0) END`,
		int64(kind), in.Over, body, in.Existing)
	if _, err := s.applyRules(context.WithoutCancel(r.Context())); err != nil { // now, so that the page sees it
		log.Printf("rules: %v", err)
	}
	s.ring()
}

// removeRule also takes what it asked for and has not been made yet off the queue.
func (s *Server) removeRule(w http.ResponseWriter, r *http.Request) {
	id := number(r, "id")
	ctx := context.WithoutCancel(r.Context())
	err := s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM jobs WHERE low = 1 AND file IN (SELECT file FROM rule_files WHERE rule = ?) AND body = (SELECT body FROM rules WHERE id = ?)`, id, id)
		if err == nil {
			_, err = tx.Exec(`DELETE FROM rules WHERE id = ?`, id)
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

// applyRules queues what the rules ask for. A file that changed moments ago may
// still be on its way into the folder, so it waits. again is how long, or 0.
func (s *Server) applyRules(ctx context.Context) (again time.Duration, err error) {
	l, err := collect(ctx, s.Store.R, scanRule, rules)
	if err != nil {
		return 0, err
	}
	const settled = 2 * time.Minute
	now := time.Now()
	fits := `f.kind = ? AND f.size > ? AND f.id > ? AND f.source = 0
		AND f.gone = 0 AND f.trashed = 0 AND f.hidden = 0 AND NOT (f.root = ? AND f.dir IN ('Edited', 'Converted', 'Studio'))
		AND NOT EXISTS (SELECT 1 FROM rule_files x WHERE x.rule = ? AND x.file = f.id)`
	for _, x := range l {
		err := s.tx(ctx, func(tx *sql.Tx) error {
			var files string
			var next int64
			err := tx.QueryRow(`SELECT coalesce(json_group_array(f.id) FILTER (WHERE f.mtime < ?), '[]'), coalesce(min(f.mtime) FILTER (WHERE f.mtime BETWEEN ? AND ?), 0) FROM files f WHERE `+fits,
				now.Add(-settled).UnixNano(), now.Add(-settled).UnixNano(), now.UnixNano(), int64(x.Kind), x.Over, x.since, store.Uploads, x.ID).Scan(&files, &next)
			if next > 0 {
				if wait := time.Unix(0, next).Add(settled + time.Second).Sub(now); again == 0 || wait < again {
					again = wait
				}
			}
			if err != nil || files == "[]" {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO rule_files (rule, file) SELECT ?, value FROM json_each(?)`, x.ID, files); err != nil {
				return err
			}
			_, err = tx.Exec(`INSERT INTO jobs (kind, file, body, name, low) SELECT 'convert', f.id, ?, coalesce(nullif(f.label, ''), f.name), 1
				FROM json_each(?) j JOIN files f ON f.id = j.value ORDER BY f.taken DESC`, string(x.Make), files)
			return err
		})
		if err != nil {
			return 0, err
		}
	}
	return again, nil
}

// renameFile gives a file another name. One in Storedit's own folder is renamed
// on disk by an admin. One in the owner's media folder is only called something else
// here, and so is any file that someone else renames.
func (s *Server) renameFile(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !read(w, r, &in) {
		return
	}
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	ext := path.Ext(i.disk)
	name := strings.Join(strings.FieldsFunc(in.Name, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }), " ")
	if e := path.Ext(name); strings.EqualFold(e, ext) { // the kind of file does not change with its name
		name = strings.TrimSpace(strings.TrimSuffix(name, e))
	}
	if name == "" || utf8.RuneCountInString(name) > 150 || strings.ContainsAny(name, `/\`) {
		refuse(w, problem(`Enter a name of up to 150 characters, without / or \.`))
		return
	}
	name += ext
	disk, shown := i.disk, name
	ctx := context.WithoutCancel(r.Context())
	// Files in the media folder are renamed on disk only in live mode. While a scan
	// runs it would take the file for another one, so then only the shown name changes.
	if who(r).Admin && (i.Root == store.Uploads || s.Live) && s.scanMu.TryLock() {
		defer s.scanMu.Unlock()
		if disk, err = s.renameOnDisk(i, cleanName(name)); err != nil {
			refuse(w, problem("The file cannot be renamed while it is in use. Try again in a moment."))
			return
		}
		if err := scan.Free(ctx, s.Store, i.Root, i.Dir, disk); err != nil {
			log.Printf("renaming %s: %v", i.disk, err)
		}
	}
	if shown == disk {
		shown = ""
	}
	if _, err := s.Store.W.ExecContext(ctx, `UPDATE files SET name = ?, label = ? WHERE id = ?`, disk, shown, i.ID); err != nil {
		if disk != i.disk { // the index still has the old name
			os.Rename(filepath.Join(filepath.Dir(s.path(i)), disk), s.path(i))
		}
		fail(w, err)
		return
	}
	reply(w, map[string]any{"name": name})
}

func (s *Server) renameOnDisk(i Item, name string) (string, error) {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" || strings.HasPrefix(stem, ".") { // nothing a file system takes is left of it
		return i.disk, nil
	}
	folder := filepath.Dir(s.path(i))
	for n := 1; n < 1000; n++ {
		try := name
		if n > 1 {
			try = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		if strings.EqualFold(try, i.disk) {
			return i.disk, nil
		}
		to := filepath.Join(folder, try)
		c, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		c.Close()
		if err := os.Rename(s.path(i), to); err != nil {
			os.Remove(to)
			return "", err
		}
		return try, nil
	}
	return "", errors.New("too many files share that name")
}
