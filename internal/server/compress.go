package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"storedit/internal/clip"
	"storedit/internal/meta"
	"storedit/internal/store"
)

// Compressing makes files smaller with no difference to be seen, and lets the
// smaller file take the place of the original. The original waits in the trash.
// Nothing here runs by itself: a person picks the files.
//
//	GET /api/compress/{id}  ->  {name, size, after, seconds, quality, picture} or {name, size, why}
//	POST /api/compress {files: [{id, quality}]}  ->  {jobs}

// waits is how long an original stays in the trash.
const waits = 30 * 24 * time.Hour

type compression struct {
	Quality int `json:"quality"` // one of clip.Qualities; photos lose nothing, so theirs is 0
}

// compresses says why a file is left alone, or "".
func (s *Server) compresses(i Item) string {
	switch {
	case i.Root == store.Media && !s.Live:
		return "It is in your media folder, which is never changed in sandboxed mode."
	case i.Edit > 0:
		return "It is edited. Go back to the original first."
	case !s.Clips.Ready():
		return "The server needs ffmpeg for this."
	case i.Kind == meta.Photo && !strings.EqualFold(path.Ext(i.disk), ".png"):
		return "Only PNG photos can get smaller without losing quality."
	case i.Kind != meta.Photo && i.Kind != meta.Video:
		return "Only photos and videos can be compressed."
	}
	return ""
}

// untouched says whether a file is in the library and on disk as the index has it.
func (s *Server) untouched(ctx context.Context, i Item) error {
	var n int
	if err := s.Store.R.QueryRowContext(ctx, `SELECT count(*) FROM files f WHERE f.id = ? AND f.edit = 0 AND f.size = ? AND f.mtime = ? AND `+shown, i.ID, i.Size, i.MTime).Scan(&n); err != nil {
		return err
	}
	fi, err := os.Stat(s.path(i))
	if err != nil {
		return err
	}
	if n == 0 || fi.Size() != i.Size || fi.ModTime().UnixNano() != i.MTime {
		return clip.Message("The file changed in the meantime, so it was left as it is.")
	}
	return nil
}

// tryCompress finds out what compressing one file would save. It works only
// while someone waits for the answer, and leaves nothing behind.
func (s *Server) tryCompress(w http.ResponseWriter, r *http.Request) {
	i, err := s.findItem(r.Context(), number(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	var out struct {
		Name    string  `json:"name"`
		Size    int64   `json:"size"`
		After   int64   `json:"after,omitempty"`
		Seconds float64 `json:"seconds,omitempty"`
		Quality int     `json:"quality,omitempty"`
		Picture []byte  `json:"picture,omitempty"` // JPEG, the left half before and the right half after
		Why     string  `json:"why,omitempty"`
	}
	out.Name, out.Size = i.Name, i.Size
	if out.Why = s.compresses(i); out.Why != "" {
		reply(w, out)
		return
	}
	s.trying.Lock()
	defer s.trying.Unlock()
	if err = r.Context().Err(); err == nil {
		err = s.untouched(r.Context(), i)
	}
	if err == nil && i.Kind == meta.Photo {
		var b []byte
		start := time.Now()
		if b, err = s.Thumbs.Lossless(r.Context(), s.path(i)); err == nil {
			out.After, out.Seconds = int64(len(b)), time.Since(start).Seconds()
			if float64(out.After) > clip.Smaller*float64(i.Size) {
				err = clip.Already("It would hardly get smaller.")
			}
		}
	} else if err == nil {
		partial := filepath.Join(s.Uploads, ".partial")
		old, _ := filepath.Glob(filepath.Join(partial, "try-*")) // from a server that was stopped
		for _, p := range old {
			os.RemoveAll(p)
		}
		var dir string
		if err = os.MkdirAll(partial, 0o755); err == nil {
			dir, err = os.MkdirTemp(partial, "try-*")
		}
		if err == nil {
			defer os.RemoveAll(dir)
			var x clip.Trial
			if x, err = s.Clips.Try(r.Context(), s.path(i), dir); err == nil {
				out.After, out.Seconds, out.Quality, out.Picture = x.Size, x.Seconds, x.Quality, x.Picture
			}
		}
	}
	if r.Context().Err() != nil {
		return
	}
	if err != nil {
		var a clip.Already
		if !errors.As(err, &a) {
			log.Printf("trying to compress %s: %v", i.Name, err)
		}
		out.After = 0
		if out.Why = plain(err); out.Why == unmade {
			out.Why = "It could not be read. The server log has the details."
		}
	}
	reply(w, out)
}

func (s *Server) compress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Files []struct {
			ID int64
			compression
		}
	}
	if !read(w, r, &in) {
		return
	}
	ctx, n := context.WithoutCancel(r.Context()), 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, f := range in.Files {
			if f.Quality != 0 && !slices.Contains(clip.Qualities, f.Quality) {
				return problem("Choose a quality from the list.")
			}
			body, _ := json.Marshal(f.compression)
			res, err := tx.ExecContext(ctx, `INSERT INTO jobs (kind, file, body, name) SELECT 'compress', f.id, ?, coalesce(nullif(f.label, ''), f.name) FROM files f
				WHERE f.id = ? AND `+shown+` AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.kind = 'compress' AND j.file = f.id AND j.error = '')`, string(body), f.ID)
			if err != nil {
				return err
			}
			k, _ := res.RowsAffected()
			n += int(k)
		}
		return nil
	})
	if p := problem(""); errors.As(err, &p) {
		refuse(w, err)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.ring()
	reply(w, map[string]any{"jobs": n})
}

// compressOne makes the smaller file and puts it in place of the original, but
// only once it is known to be as good and clearly smaller.
func (s *Server) compressOne(ctx context.Context, i Item, in compression, tmp func(ext string) string, done func(float64)) error {
	if why := s.compresses(i); why != "" {
		return clip.Message(why)
	}
	if err := s.untouched(ctx, i); err != nil {
		return err
	}
	ext, info := ".webp", meta.Info{Width: i.W, Height: i.H, Orientation: 1}
	if i.Kind == meta.Video {
		ext = clip.ShrinkExt(i.disk)
	}
	out := tmp(ext)
	defer os.Remove(out)
	if i.Kind == meta.Photo {
		b, err := s.Thumbs.Lossless(ctx, s.path(i))
		if err == nil && float64(len(b)) > clip.Smaller*float64(i.Size) {
			err = clip.Already("It would hardly get smaller, so it was left as it is.")
		}
		if err == nil {
			err = os.WriteFile(out, b, 0o644)
		}
		if err != nil {
			return err
		}
	} else {
		if !slices.Contains(clip.Qualities, in.Quality) {
			return clip.Message("Choose a quality from the list.")
		}
		if err := s.Clips.Shrink(ctx, s.path(i), out, in.Quality, done); err != nil {
			return err
		}
		c, err := s.Clips.Probe(ctx, out)
		if err != nil {
			return err
		}
		info.Width, info.Height, info.Duration = c.W, c.H, time.Duration(c.Length*float64(time.Second))
	}
	key, err := sample(s.path(i), i.Size)
	if err != nil {
		return err
	}
	if err := s.untouched(ctx, i); err != nil { // it can take an hour to get here
		return err
	}
	return s.replace(context.WithoutCancel(ctx), i, out, ext, info, key)
}

// replace puts a finished file in the folder of the original, gives it all the
// original had, and moves the original to the trash.
func (s *Server) replace(ctx context.Context, i Item, tmp, ext string, info meta.Info, key string) error {
	base := s.Uploads
	if i.Root == store.Media {
		base = s.Root
	}
	named := func(n string) string { return strings.TrimSuffix(n, path.Ext(n)) + ext }
	info.Taken = time.Unix(i.Taken, 0).UTC()
	os.Chtimes(tmp, info.Taken, info.Taken)
	id, err := s.keepIn(ctx, base, i.Root, tmp, i.Dir, named(i.disk), info)
	if err != nil {
		return err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		// The original still has its name on disk, so the new file may have another one there.
		for _, q := range []struct {
			q    string
			args []any
		}{
			{`UPDATE files SET source = ?1, label = CASE WHEN name = ?2 THEN '' ELSE ?2 END WHERE id = ?3`, []any{i.ID, named(i.Name), id}},
			{`INSERT OR IGNORE INTO rule_files (rule, file) SELECT rule, ? FROM rule_files WHERE file = ?`, []any{id, i.ID}},
			{`UPDATE imported SET file = ? WHERE file = ?`, []any{id, i.ID}},
			{`UPDATE replaced SET file = ? WHERE file = ?`, []any{id, i.ID}},
			{`INSERT OR REPLACE INTO replaced (was, file, size, sample) VALUES (?, ?, ?, ?)`, []any{i.ID, id, i.Size, key}},
		} {
			if _, err := tx.ExecContext(ctx, q.q, q.args...); err != nil {
				return err
			}
		}
		if err := takeOver(ctx, tx, id, pack([]int64{i.ID})); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE files SET until = ? WHERE id = ?`, time.Now().Add(waits).Unix(), i.ID)
		return err
	})
	s.stale.Store(true)
	return err
}

// expire deletes originals that waited long enough, as long as the file that
// took their place is there, whole, and in the library.
func (s *Server) expire(ctx context.Context) {
	l, err := collect(ctx, s.Store.R, scanPlace, `SELECT id, root, dir, name FROM files WHERE trashed > 0 AND gone = 0 AND until > 0 AND until <= ?`, time.Now().Unix())
	if err != nil {
		log.Printf("compressed originals: %v", err)
		return
	}
	var due, stay []Item
	for _, i := range l {
		if i.Root == store.Media && !s.Live {
			continue
		}
		n, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.id = (SELECT file FROM replaced WHERE was = ?) AND `+shown, i.ID)
		if err != nil || len(n) == 0 {
			continue
		}
		if fi, err := os.Stat(s.path(n[0])); err == nil && fi.Size() == n[0].Size {
			due, stay = append(due, i), append(stay, n[0])
		}
	}
	if len(due) == 0 {
		return
	}
	done, _, err := s.eraseAll(ctx, due)
	if err != nil {
		log.Printf("compressed originals: %v", err)
		return
	}
	for n, i := range stay { // the name is free now
		if !slices.Contains(done, due[n].ID) || i.Name == i.disk || cleanName(i.Name) != i.Name {
			continue
		}
		name, err := s.renameOnDisk(i, i.Name)
		if err == nil {
			_, err = s.Store.W.ExecContext(ctx, `UPDATE files SET name = ?1, label = CASE WHEN label = ?1 THEN '' ELSE label END WHERE id = ?2`, name, i.ID)
		}
		if err != nil {
			log.Printf("renaming %s: %v", i.disk, err)
		}
	}
	log.Printf("deleted %d originals of compressed files, 30 days after they were replaced", len(done))
}

// compressedFrom adds the originals that were compressed to those a phone need
// not send again.
func (s *Server) compressedFrom(ctx context.Context, sizes map[int64]bool, have map[string]int64) error {
	list := make([]int64, 0, len(sizes))
	for n := range sizes {
		list = append(list, n)
	}
	type original struct {
		file, size int64
		sample     string
	}
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (o original, err error) {
		err = rows.Scan(&o.file, &o.size, &o.sample)
		return
	}, `SELECT r.file, r.size, r.sample FROM replaced r JOIN files f ON f.id = r.file WHERE f.gone = 0 AND r.size IN (SELECT value FROM json_each(?))`, pack(list))
	for _, o := range l {
		have[fmt.Sprintf("%d %s", o.size, o.sample)] = o.file
	}
	return err
}
