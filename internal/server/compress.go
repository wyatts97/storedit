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
	"storedit/internal/scan"
	"storedit/internal/store"
	"storedit/internal/thumb"
)

// Compressing makes files smaller, with settings the person picks. The new file
// takes the place of the original, which waits in the trash, or is kept beside
// it. Nothing here runs by itself.
//
//	POST /api/compress/{id} {video, photo, keep}  ->  {name, size, after, seconds, like, lost, picture} or {name, size, why}
//	POST /api/compress {ids, video, photo, keep}  ->  {jobs, left: [{name, why}]}

// waits is how long an original stays in the trash.
const waits = 30 * 24 * time.Hour

type compression struct {
	Video *clip.Settings `json:"video,omitempty"`
	Photo *thumb.Press   `json:"photo,omitempty"`
	Keep  bool           `json:"keep,omitempty"` // the original stays
}

func (in compression) check() error {
	if in.Video == nil && in.Photo == nil {
		return problem("Choose what to make.")
	}
	var err error
	if in.Video != nil {
		err = in.Video.Check()
	}
	if err == nil && in.Photo != nil {
		err = in.Photo.Check()
	}
	if err != nil {
		return problem(err.Error())
	}
	return nil
}

// compresses says why a file is left alone, or "".
func (s *Server) compresses(i Item, in compression) string {
	switch {
	case !s.Clips.Ready():
		return "The server needs ffmpeg for this."
	case i.Kind == meta.Photo && in.Photo == nil, i.Kind == meta.Video && in.Video == nil, i.Kind != meta.Photo && i.Kind != meta.Video:
		return "Choose settings for this kind of file."
	case in.Keep:
		return ""
	case i.locked > 0:
		return "In a private or locked album. Choose Keep both, or put it back in the library first."
	case i.Root == store.Media && !s.Live:
		return "In your media folder, which is read-only in sandboxed mode. Choose Keep both."
	case i.Edit > 0:
		return edited(i)
	}
	return ""
}

func edited(i Item) string {
	if i.Kind == meta.Video {
		return "Edited here. Finalize the edit in its details first, or choose Keep both."
	}
	return "Edited here. Choose Keep both, or go back to the original first."
}

// here finds files in the library or a private or locked album.
const here = `(` + shown + ` OR f.locked > 0 AND f.gone = 0 AND f.trashed = 0 AND f.kind < 3)`

// untouched says whether a file is in the library and on disk as the index has it.
func (s *Server) untouched(ctx context.Context, i Item) error {
	var n int
	if err := s.Store.R.QueryRowContext(ctx, `SELECT count(*) FROM files f WHERE f.id = ? AND f.edit = ? AND f.size = ? AND f.mtime = ? AND f.locked = ? AND `+here, i.ID, i.Edit, i.Size, i.MTime, i.locked).Scan(&n); err != nil {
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
	var in compression
	if !read(w, r, &in) {
		return
	}
	if err := in.check(); err != nil {
		refuse(w, err)
		return
	}
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	var out struct {
		Name    string   `json:"name"`
		Size    int64    `json:"size"`
		After   int64    `json:"after,omitempty"`
		Seconds float64  `json:"seconds,omitempty"`
		Like    float64  `json:"like,omitempty"` // 1 is the same
		Lost    []string `json:"lost,omitempty"` // what it would not have any more
		Why     string   `json:"why,omitempty"`
	}
	out.Name, out.Size = i.Name, s.sizeOf(i)
	if out.Why = s.compresses(i, in); out.Why != "" {
		reply(w, out)
		return
	}
	s.trying.Lock()
	defer s.trying.Unlock()
	if err = r.Context().Err(); err == nil {
		err = s.untouched(r.Context(), i)
	}
	if err == nil && i.Kind == meta.Photo {
		var p thumb.Pressed
		start := time.Now()
		if p, err = s.Thumbs.Press(r.Context(), s.source(i), *in.Photo); err == nil {
			out.After, out.Seconds, out.Lost = int64(len(p.Bytes)), time.Since(start).Seconds(), p.Lost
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
			if x, err = s.Clips.Try(r.Context(), s.current(i), dir, *in.Video); err == nil {
				out.After, out.Seconds, out.Like, out.Lost = x.Size, x.Seconds, x.Like, x.Lost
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
		IDs []int64
		compression
	}
	if !read(w, r, &in) {
		return
	}
	if err := in.check(); err != nil {
		refuse(w, err)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	l, err := collect(ctx, s.Store.R, scanItem, items+` JOIN json_each(?) j ON j.value = f.id WHERE `+here+` ORDER BY j.key`, pack(s.only(r, in.IDs, true)))
	if err != nil {
		fail(w, err)
		return
	}
	type leave struct {
		Name string `json:"name"`
		Why  string `json:"why"`
	}
	left, ids := []leave{}, []int64{}
	for _, i := range l {
		if why := s.compresses(i, in.compression); why != "" {
			left = append(left, leave{i.Name, why})
		} else {
			ids = append(ids, i.ID)
		}
	}
	body, _ := json.Marshal(in.compression)
	res, err := s.Store.W.ExecContext(ctx, `INSERT INTO jobs (kind, file, body, name) SELECT 'compress', f.id, ?, coalesce(nullif(f.label, ''), f.name) FROM json_each(?) j JOIN files f ON f.id = j.value
		WHERE NOT EXISTS (SELECT 1 FROM jobs x WHERE x.kind = 'compress' AND x.file = f.id AND x.error = '') ORDER BY j.key`, string(body), pack(ids))
	if err != nil {
		fail(w, err)
		return
	}
	s.ring()
	n, _ := res.RowsAffected()
	reply(w, map[string]any{"jobs": n, "left": left})
}

// compressOne makes the new file. It takes the place of the original only when
// it is whole and smaller. One that may not be whole is kept beside it, to be looked at.
func (s *Server) compressOne(ctx context.Context, i Item, in compression, tmp func(ext string) string, done func(float64)) error {
	if why := s.compresses(i, in); why != "" {
		return clip.Message(why)
	}
	if err := s.untouched(ctx, i); err != nil {
		return err
	}
	if err := s.inStep(ctx, i); err != nil {
		return err
	}
	info, out := meta.Info{Orientation: 1}, ""
	var doubt clip.Doubt
	defer func() { os.Remove(out) }()
	if i.Kind == meta.Photo {
		p, err := s.Thumbs.Press(ctx, s.source(i), *in.Photo)
		if err != nil {
			return err
		}
		out, info.Width, info.Height = tmp(p.Ext), p.W, p.H
		if err := os.WriteFile(out, p.Bytes, 0o644); err != nil {
			return err
		}
	} else {
		out = tmp(in.Video.Ext(s.current(i)))
		if err := s.Clips.Shrink(ctx, s.current(i), out, *in.Video, done); err != nil && !errors.As(err, &doubt) {
			return err
		}
		c, err := s.Clips.Probe(ctx, out)
		if err != nil {
			return err
		}
		info.Width, info.Height, info.Duration = c.W, c.H, time.Duration(c.Length*float64(time.Second))
	}
	ext := filepath.Ext(out)
	if in.Keep || doubt.Why != "" {
		id, err := s.keepMade(context.WithoutCancel(ctx), out, "Converted", renamed(cleanName(i.Name), "compressed", ext), info, i.ID, i.Taken)
		if err == nil {
			_, err = s.Store.W.ExecContext(context.WithoutCancel(ctx), `UPDATE files SET made = ? WHERE id = ?`, madeSmall, id)
		}
		if err == nil && doubt.Why != "" {
			log.Printf("compressing %s: %v", i.Name, doubt)
			return clip.Message(doubt.Why + " It is in Converted, so you can check it. The original stayed.")
		}
		return err
	}
	fi, err := os.Stat(out)
	if err != nil {
		return err
	}
	if float64(fi.Size()) > 0.98*float64(i.Size) {
		return clip.Already("It came out no smaller, so the original was kept. Try a lower quality.")
	}
	key, err := sample(s.path(i), i.Size)
	if err != nil {
		return err
	}
	if err := s.untouched(ctx, i); err != nil { // it can take an hour to get here
		return err
	}
	_, err = s.replace(context.WithoutCancel(ctx), i, out, ext, info, key, madeSmall)
	return err
}

// replace puts a finished file in the folder of the original, gives it all the
// original had, and moves the original to the trash. done is what was done to it.
func (s *Server) replace(ctx context.Context, i Item, tmp, ext string, info meta.Info, key string, done int) (int64, error) {
	base := s.Uploads
	if i.Root == store.Media {
		base = s.Root
	}
	named := func(n string) string { return strings.TrimSuffix(n, path.Ext(n)) + ext }
	info.Taken = time.Unix(i.Taken, 0).UTC()
	at := s.Store.Moment(info.Taken)
	os.Chtimes(tmp, at, at)
	id, err := s.keepIn(ctx, base, i.Root, tmp, i.Dir, named(i.disk), info)
	if err != nil {
		return 0, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		// The original still has its name on disk, so the new file may have another one there.
		for _, q := range []struct {
			q    string
			args []any
		}{
			{`UPDATE files SET source = ?1, label = CASE WHEN name = ?2 THEN '' ELSE ?2 END, made = (SELECT made FROM files WHERE id = ?1) | ?4,
				own = (SELECT own FROM files WHERE id = ?1) WHERE id = ?3`, []any{i.ID, named(i.Name), id, done}},
			{`INSERT OR IGNORE INTO rule_files (rule, file) SELECT rule, ? FROM rule_files WHERE file = ?`, []any{id, i.ID}},
			{`UPDATE imported SET file = ? WHERE file = ?`, []any{id, i.ID}},
			// An edit that waited for this is made from the new file.
			{`UPDATE edits SET file = ?1 WHERE id IN (SELECT edit FROM jobs WHERE kind = 'edit' AND error = '' AND file = ?2)`, []any{id, i.ID}},
			{`UPDATE jobs SET file = ?1 WHERE kind = 'edit' AND error = '' AND file = ?2`, []any{id, i.ID}},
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
	s.changed()
	return id, err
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
		n, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.id = (SELECT file FROM replaced WHERE was = ?) AND `+here, i.ID)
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
			err = scan.Free(ctx, s.Store, i.Root, i.Dir, name)
		}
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
func (s *Server) compressedFrom(ctx context.Context, sizes map[int64]bool, user int64, have map[string]int64) error {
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
	}, `SELECT r.file, r.size, r.sample FROM replaced r JOIN files f ON f.id = r.file WHERE f.gone = 0 AND f.locked IN (0, ?) AND r.size IN (SELECT value FROM json_each(?))`, user, pack(list))
	for _, o := range l {
		have[fmt.Sprintf("%d %s", o.size, o.sample)] = o.file
	}
	return err
}
