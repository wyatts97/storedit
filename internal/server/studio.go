package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"storedit/internal/clip"
	"storedit/internal/meta"
	"storedit/internal/scan"
)

// The studio edits several files on one timeline, and designs put photos, text
// and shapes together in one picture. A project is only a list of what goes
// where, kept in the database; files are never changed.

var projectID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type project struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Updated int64  `json:"updated"`
	Kind    string `json:"kind"` // video or design
	Mine    bool   `json:"mine"` // whether this person can delete it
}

// Kinds of project, as kept in the column studio. 0 was OpenReel's, which nothing opens any more.
var kinds = map[string]int{"video": 1, "design": 2}

func kindName(n int) string {
	if n == 2 {
		return "design"
	}
	return "video"
}

func (s *Server) projects(w http.ResponseWriter, r *http.Request) {
	u := who(r)
	list(w, r, s.Store.R, func(rows *sql.Rows) (x project, err error) {
		var k int
		err = rows.Scan(&x.ID, &x.Name, &x.Updated, &k, &x.Mine)
		x.Kind = kindName(k)
		return x, err
	}, `SELECT id, name, updated, studio, ? OR owner = ? FROM projects WHERE studio > 0 ORDER BY updated DESC`, u.Admin, u.ID)
}

func (s *Server) project(w http.ResponseWriter, r *http.Request) {
	var b []byte
	var name string
	var rev, owner int64
	var kind int
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT body, name, rev, studio, owner FROM projects WHERE id = ? AND studio > 0`, r.PathValue("id")).Scan(&b, &name, &rev, &kind, &owner); err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.FormValue("with") == "name" {
		reply(w, map[string]any{"name": name, "rev": rev, "kind": kindName(kind), "mine": who(r).Admin || owner == who(r).ID, "body": json.RawMessage(b)})
		return
	}
	w.Write(b)
}

// saveProject keeps a project. The page says which save it started from in rev,
// and is refused if there has been another one since. A project keeps its kind.
func (s *Server) saveProject(w http.ResponseWriter, r *http.Request) {
	id, q := r.PathValue("id"), r.URL.Query()
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil || !projectID.MatchString(id) || !json.Valid(b) {
		http.Error(w, "expected a project as JSON, up to 64 MB", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(q.Get("name"))
	if name == "" {
		name = "Untitled"
	}
	from, _ := strconv.ParseInt(q.Get("rev"), 10, 64)
	kind := kinds[q.Get("kind")]
	if kind == 0 {
		kind = kinds["video"]
	}
	var rev int64
	err = s.Store.W.QueryRowContext(context.WithoutCancel(r.Context()), `INSERT INTO projects (id, name, body, updated, studio, rev, owner) VALUES (?1,?2,?3,?4,?6,1,?7)
		ON CONFLICT (id) DO UPDATE SET name=excluded.name, body=excluded.body, updated=excluded.updated, rev=rev+1
		WHERE studio = ?6 AND rev = ?5 RETURNING rev`, id, name, b, time.Now().Unix(), from, kind, who(r).ID).Scan(&rev)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "This project was changed in another window. Open it again to go on from there.", http.StatusConflict)
	case err != nil:
		fail(w, err)
	default:
		reply(w, map[string]any{"rev": rev})
	}
}

func (s *Server) removeProject(w http.ResponseWriter, r *http.Request) {
	if s.made(w, r, "projects") {
		s.exec(w, r, `DELETE FROM projects WHERE id = ?`, r.PathValue("id"))
	}
}

// medium is a file as the studio needs it.
type medium struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Kind     meta.Kind `json:"kind"`
	W        int       `json:"w"`
	H        int       `json:"h"`
	Seconds  float64   `json:"seconds"`
	V        int64     `json:"v"`       // changes with what is shown
	Making   bool      `json:"making"`  // a lighter copy is on its way
	Standin  bool      `json:"standin"` // and is there
	Missing  bool      `json:"missing,omitempty"`
	Edited   bool      `json:"edited,omitempty"`
	Uploaded bool      `json:"uploaded"`
}

// sounds lists the music and other sounds, newest first.
func (s *Server) sounds(w http.ResponseWriter, r *http.Request) {
	l, err := collect(r.Context(), s.Store.R, scanItem, items+` WHERE f.kind = 3 AND f.gone = 0 AND f.trashed = 0 ORDER BY f.taken DESC, f.id DESC LIMIT 5000`)
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]medium, len(l))
	for n, i := range l {
		out[n] = medium{ID: i.ID, Name: i.Name, Kind: i.Kind, Seconds: float64(i.Dur) / 1000, Uploaded: i.Root == 1}
	}
	reply(w, out)
}

// studioMedia tells the studio about the files it is going to use, and has
// lighter copies made of those that a browser would have trouble with.
func (s *Server) studioMedia(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var ids []int64
	for _, x := range strings.Split(r.FormValue("ids"), ",") {
		if id, err := strconv.ParseInt(x, 10, 64); err == nil && len(ids) < 500 {
			ids = append(ids, id)
		}
	}
	out := make([]medium, 0, len(ids))
	for _, id := range ids {
		i, err := s.findItem(ctx, id)
		if err != nil || i.locked > 0 || !there(s.current(i)) {
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				fail(w, err)
				return
			}
			out = append(out, medium{ID: id, Missing: true})
			continue
		}
		m := medium{ID: id, Name: i.Name, Kind: i.Kind, W: i.W, H: i.H, Seconds: float64(i.Dur) / 1000, V: stamp(i.MTime, i.Edit), Edited: i.Edit > 0, Uploaded: i.Root == 1}
		if i.Kind != meta.Photo && s.Clips.Ready() {
			if err := s.measure(ctx, i, &m); err != nil {
				log.Printf("studio: %s: %v", i.Name, err)
				m.Missing = true
			}
		}
		out = append(out, m)
	}
	reply(w, out)
}

// measure fills in what the index could not read by itself, and sees to it that
// there is a copy to work with.
func (s *Server) measure(ctx context.Context, i Item, m *medium) error {
	if i.Kind == meta.Sound {
		if m.Seconds > 0 {
			return nil
		}
		l, err := s.Clips.Length(ctx, s.path(i))
		if err != nil {
			return err
		}
		m.Seconds = l
		_, err = s.Store.W.ExecContext(ctx, `UPDATE files SET dur = ? WHERE id = ?`, int64(math.Round(l*1000)), i.ID)
		return err
	}
	if p := s.standinPath(i); there(p) {
		os.Chtimes(p, time.Time{}, time.Now()) // still in use, so it is kept
		m.Standin = true
		if m.W > 0 && m.Seconds > 0 {
			return nil
		}
	}
	c, err := s.Clips.Probe(ctx, s.current(i))
	if err != nil {
		return err
	}
	m.W, m.H, m.Seconds = c.W, c.H, c.Length
	if m.Standin || !c.Heavy() {
		return nil
	}
	m.Making = true
	res, err := s.Store.W.ExecContext(ctx, `INSERT INTO jobs (kind, file, body, name, low) SELECT 'standin', ?1, '{}', ?2, -2
		WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE kind = 'standin' AND file = ?1 AND body = '{}')`, i.ID, i.Name)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			s.ring()
		}
	}
	return err
}

// ofOriginal is the body of a standin job for the file as it was before its edits.
const ofOriginal = `{"original":true}`

// lighter tells about the lighter copy of a video as it was before its edits, for
// an editor whose browser cannot show the file itself. A POST asks for one.
func (s *Server) lighter(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if i.Kind != meta.Video || !s.Clips.Ready() {
		refuse(w, problem("There is no lighter copy of this file."))
		return
	}
	i.Edit = 0
	var is struct {
		Ready  bool   `json:"ready"`
		Making bool   `json:"making"`
		Error  string `json:"error"`
	}
	if p := s.standinPath(i); there(p) {
		os.Chtimes(p, time.Time{}, time.Now()) // still in use, so it is kept
		is.Ready = true
		reply(w, is)
		return
	}
	if r.Method == http.MethodPost {
		if err := s.tx(r.Context(), func(tx *sql.Tx) error {
			if _, err := tx.Exec(`DELETE FROM jobs WHERE kind = 'standin' AND file = ? AND body = ? AND error <> ''`, i.ID, ofOriginal); err != nil {
				return err
			}
			_, err := tx.Exec(`INSERT INTO jobs (kind, file, body, name, low) SELECT 'standin', ?1, ?2, ?3, -2
				WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE kind = 'standin' AND file = ?1 AND body = ?2)`, i.ID, ofOriginal, i.Name)
			return err
		}); err != nil {
			fail(w, err)
			return
		}
		s.ring()
	}
	err = s.Store.W.QueryRowContext(r.Context(), `SELECT error = '', error FROM jobs WHERE kind = 'standin' AND file = ? AND body = ?`, i.ID, ofOriginal).Scan(&is.Making, &is.Error)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		fail(w, err)
		return
	}
	reply(w, is)
}

func there(p string) bool { _, err := os.Stat(p); return err == nil }

func place(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.Rename(from, to)
}

func (s *Server) standinPath(i Item) string {
	return filepath.Join(s.Uploads, ".studio", fmt.Sprintf("%d-%d-%x.mp4", i.ID, i.Edit, i.MTime))
}

// studioFile plays the lighter copy of a video if there is one.
func (s *Server) studioFile(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	switch p := s.standinPath(i); {
	case i.Kind == meta.Video && there(p):
		s.send(w, r, p, "", "video/mp4")
	case i.Kind == meta.Photo && i.Type == "image/png" && i.Edit == 0: // may be see-through
		s.file(w, r)
	case i.Kind == meta.Photo:
		s.preview(w, r)
	default:
		s.file(w, r)
	}
}

// wave is the shape of the sound of a file, to draw on the timeline.
func (s *Server) wave(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if i.Kind == meta.Photo || !s.Clips.Ready() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	p := strings.TrimSuffix(s.standinPath(i), ".mp4") + ".wave"
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		s.waves.Lock() // one at a time, as a project can ask for many at once
		b, err = s.Clips.Wave(r.Context(), s.current(i))
		s.waves.Unlock()
		if r.Context().Err() != nil {
			return
		}
		if err != nil { // such as a video without sound
			b, err = []byte{}, nil
		}
		if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
			if t := p + strconv.FormatInt(time.Now().UnixNano(), 36); os.WriteFile(t, b, 0o644) == nil {
				os.Rename(t, p)
			}
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	cached(w, "private, max-age=86400")
	w.Write(b)
}

// tidyStudio deletes what no one has worked with for a month. It is made again when needed.
func (s *Server) tidyStudio() {
	dir := filepath.Join(s.Uploads, ".studio")
	l, _ := os.ReadDir(dir)
	for _, f := range l {
		if fi, err := f.Info(); err == nil && time.Since(fi.ModTime()) > 30*24*time.Hour {
			os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}

// made is a finished video that was asked for: the project as it was then, and
// the pictures of its words by clip.
type made struct {
	Project *clip.Timeline    `json:"project"`
	Words   map[string]string `json:"words"`
	Codec   string            `json:"codec"`
}

// makeProject has a project made into a video for the library. The browser draws
// the words, so that they look the same as in the studio.
func (s *Server) makeProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string
		Project clip.Timeline
		Words   map[string][]byte // PNG
		Side    int
		Codec   string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<20)).Decode(&in); err != nil {
		http.Error(w, "The project could not be read.", http.StatusBadRequest)
		return
	}
	p := &in.Project
	err := p.Check()
	switch {
	case err != nil:
		err = problem(err.Error())
	case !s.Clips.Ready():
		err = problem("The server needs ffmpeg to make videos.")
	case in.Side != 0 && (in.Side < 240 || in.Side > 2160), in.Codec != "" && in.Codec != "h264" && in.Codec != "hevc":
		err = problem("Choose a size and format from the list.")
	}
	if err != nil {
		refuse(w, err)
		return
	}
	p.Resize(in.Side)
	first, words := int64(0), map[string]string{}
	for _, t := range p.Tracks {
		for _, c := range t.Clips {
			if c.Kind != "text" {
				if first == 0 {
					first = c.File
				}
				if i, err := s.findItem(r.Context(), c.File); err != nil || i.locked > 0 || !there(s.current(i)) {
					refuse(w, problem("A file on the timeline is no longer in the library. Remove it or put another one in its place."))
					return
				}
				continue
			}
			b := in.Words[c.ID]
			if k, err := png.DecodeConfig(bytes.NewReader(b)); err != nil || k.Width > 16000 || k.Height > 16000 {
				http.Error(w, "The words on the timeline could not be read.", http.StatusBadRequest)
				return
			}
			name := fmt.Sprintf("words-%x.png", sha256.Sum256(b))
			to := filepath.Join(s.Uploads, ".studio", name)
			if os.Chtimes(to, time.Time{}, time.Now()) != nil {
				err := os.MkdirAll(filepath.Dir(to), 0o755)
				if err == nil {
					err = os.WriteFile(to, b, 0o644)
				}
				if err != nil {
					fail(w, err)
					return
				}
			}
			words[c.ID] = name
		}
	}
	if first == 0 {
		refuse(w, problem("Add a video, photo or sound from your library first."))
		return
	}
	body, _ := json.Marshal(made{p, words, in.Codec})
	name := cleanName(in.Name + ".mp4")
	if name == ".mp4" {
		name = "Untitled.mp4"
	}
	id, err := s.queue(context.WithoutCancel(r.Context()), "studio", first, 0, string(body), name)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"job": id})
}

func (s *Server) performProject(ctx context.Context, j job, tmp func(string) string, done func(float64)) error {
	var in made
	if err := json.Unmarshal([]byte(j.Body), &in); err != nil {
		return err
	}
	p := in.Project
	if err := p.Check(); err != nil {
		return err
	}
	for _, t := range p.Tracks {
		for n := range t.Clips {
			c := &t.Clips[n]
			if c.Kind == "text" {
				c.Path = filepath.Join(s.Uploads, ".studio", filepath.Base(in.Words[c.ID]))
				continue
			}
			i, err := s.findItem(ctx, c.File)
			if err != nil {
				return err
			}
			if i.locked > 0 {
				return clip.Message("A file on the timeline is no longer in the library.")
			}
			c.Path = s.current(i)
			if c.Kind == "photo" && (i.Edit > 0 || i.Orient > 1 || meta.Foreign(c.Path)) {
				if c.Path, err = s.Thumbs.Get(ctx, s.source(i).Full()); err != nil {
					return err
				}
			}
		}
	}
	out := tmp(".mp4")
	defer os.Remove(out)
	codec := in.Codec
	if codec == "" {
		codec = "h264"
	}
	if err := s.Clips.Timeline(ctx, p, out, clip.Spec{Codec: codec, Level: clip.High}, done); err != nil {
		return err
	}
	return s.keepVideo(ctx, out, "Studio", j.Name, Item{Taken: s.Store.Wall(time.Now()).Unix()})
}

// savePicture keeps a finished design, which the browser draws at full size.
func (s *Server) savePicture(w http.ResponseWriter, r *http.Request) {
	name := cleanName(r.URL.Query().Get("name"))
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".png", ".webp":
	default:
		http.Error(w, "A design is saved as JPEG, PNG or WebP.", http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(filepath.Join(s.Uploads, ".partial"), 0o755); err != nil {
		fail(w, err)
		return
	}
	tmp, err := os.CreateTemp(filepath.Join(s.Uploads, ".partial"), "design-*")
	if err != nil {
		fail(w, err)
		return
	}
	defer os.Remove(tmp.Name())
	n, cerr := io.Copy(tmp, http.MaxBytesReader(w, r.Body, 512<<20))
	if err := errors.Join(cerr, tmp.Close()); err != nil {
		http.Error(w, "The picture did not arrive whole. It can be up to 512 MB.", http.StatusBadRequest)
		return
	}
	info, err := scan.Info(tmp.Name(), name, n)
	if err != nil || info.Width == 0 {
		http.Error(w, "That is not a picture Storedit can read.", http.StatusBadRequest)
		return
	}
	id, err := s.keep(context.WithoutCancel(r.Context()), tmp.Name(), "Designs", name, info)
	if err == nil {
		err = s.Store.R.QueryRowContext(r.Context(), `SELECT name FROM files WHERE id = ?`, id).Scan(&name)
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"name": name, "file": id})
}
