package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"storedit/internal/meta"
)

// Live and motion photos. Android phones put the video in the photo. iPhones put it in a file
// beside it, as does the import from Immich, which hides that file. Nothing about this is kept in
// the index: it is looked up when someone opens the photo.

// motion is the video of a photo: a file, or a part of one.
type motion struct {
	path, kind string
	at, size   int64
	key        string // changes with the video, for the name of its lighter copy
}

var errStill = errors.New("this photo does not move")

func (s *Server) moves(ctx context.Context, i Item) (bool, error) {
	_, err := s.motionOf(ctx, i)
	if errors.Is(err, errStill) {
		return false, nil
	}
	return err == nil, err
}

// motionOf finds the video of a photo. An edited photo is another picture than the video shows,
// so it has none.
func (s *Server) motionOf(ctx context.Context, i Item) (motion, error) {
	if i.Kind != meta.Photo || i.Edit > 0 {
		return motion{}, errStill
	}
	p := s.path(i)
	f, err := os.Open(p)
	if err != nil {
		return motion{}, errStill // the rest of the facts do without it too
	}
	defer f.Close()
	if at, n := meta.Motion(f, i.Size, i.disk); n > 0 {
		return motion{p, "video/mp4", at, n, fmt.Sprintf("%d-%x", i.ID, i.MTime)}, nil
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return motion{}, errStill
	}
	in, _ := meta.Read(f, i.Size, i.disk)

	// Either of the two may have got a number, if its name was taken.
	stem := strings.TrimSuffix(i.disk, path.Ext(i.disk))
	name := numbered.ReplaceAllString(stem, "")
	where, args := `f.locked = 0 AND f.root = ? AND f.dir = ?`, []any{i.Root, i.Dir}
	if i.locked > 0 { // each locked file has a folder of its own, so this asks where they came from
		where, args = `f.locked = ? AND f.private = ? AND f.back <> '' AND f.back = (SELECT back FROM files WHERE id = ?)`, []any{i.locked, i.private, i.ID}
	}
	type beside struct {
		id     int64
		hidden bool
	}
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (x beside, err error) {
		err = rows.Scan(&x.id, &x.hidden)
		return
	}, `SELECT f.id, f.hidden & 1 FROM files f WHERE `+where+` AND f.name > ? AND f.name < ? AND f.kind = 2 AND f.gone = 0 AND f.trashed = 0
		AND (f.hidden & 1 = 0 OR f.id IN (SELECT file FROM imported)) ORDER BY f.id LIMIT 20`, append(args, name+" ", name+"/")...) // which holds "name (2).MOV" and "name.MOV"
	if err != nil {
		return motion{}, err
	}
	var guess *motion
	for _, x := range l {
		v, err := s.findItem(ctx, x.id)
		if err != nil {
			return motion{}, err
		}
		id, ok := liveOf(s.path(v), v)
		if !ok {
			continue
		}
		m := motion{s.path(v), v.Type, 0, v.Size, fmt.Sprintf("%d-%x", v.ID, v.MTime)}
		if id != "" && id == in.Live {
			return m, nil
		}
		// Immich said that these belong together, but not every phone writes an identifier.
		if x.hidden && (id == "" || in.Live == "") && strings.TrimSuffix(v.disk, path.Ext(v.disk)) == stem && guess == nil {
			guess = &m
		}
	}
	if guess != nil {
		return *guess, nil
	}
	return motion{}, errStill
}

var numbered = regexp.MustCompile(` \(\d+\)$`)

// liveOf is the identifier in a video, and whether there is a file.
func liveOf(p string, i Item) (string, bool) {
	f, err := os.Open(p)
	if err != nil {
		return "", false
	}
	defer f.Close()
	in, _ := meta.Read(f, i.Size, i.disk)
	return in.Live, true
}

// motion plays it. With light it is made into something every browser can play.
func (s *Server) motion(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	var m motion
	if err == nil {
		m, err = s.motionOf(r.Context(), i)
	}
	if errors.Is(err, errStill) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err == nil && r.URL.Query().Has("light") {
		if !s.Clips.Ready() {
			refuse(w, problem("The server needs ffmpeg to play this here."))
			return
		}
		m, err = s.lightMotion(r.Context(), m)
	}
	if err != nil {
		if r.Context().Err() == nil {
			fail(w, err)
		}
		return
	}
	f, err := os.Open(m.path)
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", m.kind)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("ETag", `"`+m.key+`"`)
	cached(w, "private, no-cache")
	http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(f, m.at, m.size))
}

// lightMotion makes the lighter copy, or finds the one made before.
func (s *Server) lightMotion(ctx context.Context, m motion) (motion, error) {
	dir := filepath.Join(s.Uploads, ".studio")
	to := filepath.Join(dir, "motion-"+m.key+".mp4")
	s.motions.Lock() // one at a time: they take a second or two
	defer s.motions.Unlock()
	if err := ctx.Err(); err != nil { // moved on while waiting
		return m, err
	}
	if !there(to) {
		partial := filepath.Join(s.Uploads, ".partial")
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.MkdirAll(partial, 0o755)); err != nil {
			return m, err
		}
		tmp, err := os.MkdirTemp(partial, "motion-")
		if err != nil {
			return m, err
		}
		defer os.RemoveAll(tmp)
		from := m.path
		if m.at > 0 {
			from = filepath.Join(tmp, "in.mp4")
			if err := cut(m, from); err != nil {
				return m, err
			}
		}
		out := filepath.Join(tmp, "out.mp4")
		if err := s.Clips.Standin(ctx, from, out, func(float64) {}); err != nil {
			return m, err
		}
		if err := os.Rename(out, to); err != nil {
			return m, err
		}
	}
	os.Chtimes(to, time.Time{}, time.Now()) // still in use, so tidyStudio keeps it
	fi, err := os.Stat(to)
	if err != nil {
		return m, err
	}
	return motion{to, "video/mp4", 0, fi.Size(), m.key + "-light"}, nil
}

// cut copies the video out of a photo.
func cut(m motion, to string) error {
	f, err := os.Open(m.path)
	if err != nil {
		return err
	}
	defer f.Close()
	t, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(t, io.NewSectionReader(f, m.at, m.size))
	return errors.Join(err, t.Close())
}
