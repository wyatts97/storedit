package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"storedit/internal/clip"
	"storedit/internal/edit"
	"storedit/internal/meta"
	"storedit/internal/store"
	"storedit/internal/thumb"
)

// Every saved edit stays in the edits table, and files.edit says which one is
// shown: 0 is the original. Going back or forward only changes that number.
//
// Edited photos are drawn from the original whenever they are needed. Edited
// videos are files of their own, in the .edited folder inside uploads, made by
// the queue in jobs.go. A lost one is made again from its edit.

var editable = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".heic": true, ".heif": true, ".hif": true}

func (s *Server) canEdit(i Item) bool {
	if i.Kind == meta.Video {
		return s.Clips.Ready()
	}
	return (editable[strings.ToLower(filepath.Ext(i.Name))] || meta.IsRAW(i.Name)) && i.W > 0 && i.H > 0
}

func (s *Server) editedPath(file, edit int64, ext string) string {
	return filepath.Join(s.Uploads, ".edited", fmt.Sprintf("%d-%d%s", file, edit, ext))
}

// current is the file that holds what is shown, except for an edited photo,
// which has to be drawn.
func (s *Server) current(i Item) string {
	if i.Edit > 0 && i.Kind == meta.Video {
		return s.editedPath(i.ID, i.Edit, i.ext)
	}
	return s.path(i)
}

// recipeFor reads an edit and drops what does not apply to this kind of file.
func (s *Server) recipeFor(i Item, b []byte) (edit.Recipe, error) {
	r, err := edit.Read(b)
	if err != nil {
		return r, problem(err.Error())
	}
	if !s.canEdit(i) {
		return r, problem("This kind of file cannot be edited.")
	}
	if i.Kind == meta.Video {
		r.Tilt, r.Exact = 0, r.Exact && len(r.Parts) > 0
		return r, nil
	}
	r.Parts, r.Mute, r.Speed, r.Exact = nil, false, 0, false
	return r, nil
}

// asked loads the file in the address and the edit that was sent.
func (s *Server) asked(w http.ResponseWriter, r *http.Request) (i Item, e edit.Recipe, ok bool) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "That is too much to read.", http.StatusBadRequest)
		return i, e, false
	}
	if i, err = s.load(w, r); err != nil {
		fail(w, err)
		return i, e, false
	}
	if e, err = s.recipeFor(i, b); err != nil {
		refuse(w, err)
		return i, e, false
	}
	return i, e, true
}

const insertEdit = `INSERT INTO edits (file, body, by, made) VALUES (?,?,?,unixepoch()) RETURNING id`

// saveEdit keeps an edit and shows it. A video is shown once it has been made.
func (s *Server) saveEdit(w http.ResponseWriter, r *http.Request) {
	i, e, ok := s.asked(w, r)
	if !ok {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	if e.Empty() || e.String() == i.body {
		to := i.Edit
		if e.Empty() {
			to = 0
		}
		if err := s.show(ctx, []choice{{i.ID, to}}); err != nil {
			fail(w, err)
			return
		}
		reply(w, map[string]any{"edit": to})
		return
	}
	var id int64
	if err := s.Store.W.QueryRowContext(ctx, insertEdit, i.ID, e.String(), who(r).Name).Scan(&id); err != nil {
		fail(w, err)
		return
	}
	if i.Kind == meta.Video {
		job, err := s.queue(ctx, "edit", i.ID, id, "{}", i.Name)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, map[string]any{"edit": id, "job": job})
		return
	}
	// Making the small picture first shows that this photo can be edited at all.
	i.Edit, i.body = id, e.String()
	if _, err := s.Thumbs.Get(ctx, s.source(i)); err != nil {
		s.Store.W.ExecContext(ctx, `DELETE FROM edits WHERE id = ?`, id)
		refuse(w, problem("This photo could not be changed: "+err.Error()))
		return
	}
	ew, eh := e.Size(i.W, i.H)
	_, err := s.Store.W.ExecContext(ctx, `UPDATE edits SET w = ?, h = ? WHERE id = ?`, ew, eh, id)
	if err == nil {
		err = s.show(ctx, []choice{{i.ID, id}})
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"edit": id})
}

type choice struct {
	File int64 `json:"file"`
	Edit int64 `json:"edit"`
}

// show makes these the versions people see. A video whose file is no longer
// there is made again first.
func (s *Server) show(ctx context.Context, l []choice) error {
	var again []choice
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, c := range l {
			if _, err := tx.Exec(`DELETE FROM jobs WHERE kind = 'edit' AND file = ? AND edit <> ?`, c.File, c.Edit); err != nil {
				return err
			}
			if c.Edit > 0 {
				var kind meta.Kind
				var ext string
				err := tx.QueryRow(`SELECT f.kind, e.ext FROM edits e JOIN files f ON f.id = e.file WHERE e.id = ? AND e.file = ?`, c.Edit, c.File).Scan(&kind, &ext)
				if err != nil {
					return err
				}
				if kind == meta.Video {
					if _, err := os.Stat(s.editedPath(c.File, c.Edit, ext)); ext == "" || err != nil {
						again = append(again, c)
						continue
					}
				}
			}
			if _, err := tx.Exec(`UPDATE files SET edit = ? WHERE id = ?`, c.Edit, c.File); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	ids := make([]int64, len(l))
	for n, c := range l {
		ids[n] = c.File
	}
	s.changed(ids...)
	s.dropStopped(ctx)
	s.learn(ctx)
	for _, c := range again {
		if _, err := s.queue(ctx, "edit", c.File, c.Edit, "{}", ""); err != nil {
			return err
		}
	}
	return nil
}

// inStep makes sure that the sound of an edited video belongs to its picture,
// before the original goes. If not, the edit is made again.
func (s *Server) inStep(ctx context.Context, i Item) error {
	if i.Kind != meta.Video || i.Edit == 0 {
		return nil
	}
	r, err := edit.Read([]byte(i.body))
	if err != nil {
		return err
	}
	if err = s.Clips.InStep(ctx, s.path(i), s.current(i), r); !errors.Is(err, clip.Slipped) {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	var id int64 // a new version, as browsers may have kept the file of this one
	if err := s.Store.W.QueryRowContext(ctx, `INSERT INTO edits (file, body, by, made) SELECT file, body, by, unixepoch() FROM edits WHERE id = ? RETURNING id`, i.Edit).Scan(&id); err != nil {
		return err
	}
	if _, err := s.queue(ctx, "edit", i.ID, id, "{}", i.Name); err != nil {
		return err
	}
	return clip.Message("The sound of this edit was out of step with its picture, so Storedit is making the edit again. Try again when that is done.")
}

// finalize makes the edited video the only file. It takes the place of the
// original, which goes to the trash without its edits.
func (s *Server) finalize(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	s.finishing.Lock()
	defer s.finishing.Unlock()
	ctx := context.WithoutCancel(r.Context())
	id, err := s.finalizeOne(ctx, i)
	if err != nil {
		log.Printf("finalizing %s: %v", i.Name, err)
		if why := plain(err); why != unmade {
			err = problem(why)
		}
		refuse(w, err)
		return
	}
	reply(w, map[string]any{"file": id})
}

func (s *Server) finalizeOne(ctx context.Context, i Item) (int64, error) {
	var busy int
	if err := s.Store.R.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE file = ? AND error = ''`, i.ID).Scan(&busy); err != nil {
		return 0, err
	}
	switch {
	case i.locked > 0:
		return 0, clip.Message("Put this video back in the library first.")
	case i.Kind != meta.Video || i.Edit == 0:
		return 0, clip.Message("Only an edited video can be finalized.")
	case i.Root == store.Media && !s.Live:
		return 0, clip.Message("This video is in your media folder, which is read-only in sandboxed mode.")
	case busy > 0:
		return 0, clip.Message("Storedit is still making something from this video. Try again when that is done.")
	}
	if err := s.untouched(ctx, i); err != nil {
		return 0, err
	}
	made := s.current(i)
	c, err := s.Clips.Probe(ctx, made) // it has to be there, and whole enough to read
	if err != nil {
		return 0, err
	}
	if err := s.inStep(ctx, i); err != nil {
		return 0, err
	}
	key, err := sample(s.path(i), i.Size)
	if err != nil {
		return 0, err
	}
	id, err := s.replace(ctx, i, made, i.ext, meta.Info{Orientation: 1, Width: c.W, Height: c.H, Duration: time.Duration(c.Length * float64(time.Second))}, key, madeFinal)
	if err != nil {
		return 0, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE files SET edit = 0 WHERE id = ?`, i.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM edits WHERE file = ?`, i.ID)
		return err
	})
	if err == nil {
		s.dropEdited([]int64{i.ID}) // the other versions
		s.learn(ctx)
	}
	s.changed()
	return id, err
}

// sizeOf is how large the file that is shown is.
func (s *Server) sizeOf(i Item) int64 {
	if i.Edit > 0 && i.Kind == meta.Video {
		if fi, err := os.Stat(s.current(i)); err == nil {
			return fi.Size()
		}
	}
	return i.Size
}

// chooseEdits goes back or forward: to the original, or to any other edit.
func (s *Server) chooseEdits(w http.ResponseWriter, r *http.Request) {
	var in struct{ Set []choice }
	if !read(w, r, &in) {
		return
	}
	ids := make([]int64, len(in.Set))
	for n, c := range in.Set {
		ids[n] = c.File
	}
	if len(s.only(r, ids, true)) < len(ids) {
		fail(w, sql.ErrNoRows)
		return
	}
	if err := s.show(context.WithoutCancel(r.Context()), in.Set); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pasteEdits gives many photos the light and colour of one edit. Each keeps its
// own crop. The answer says what was shown before, for undoing it.
func (s *Server) pasteEdits(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs  []int64
		Look json.RawMessage
	}
	if !read(w, r, &in) {
		return
	}
	look, err := edit.Read(in.Look)
	if err != nil {
		refuse(w, problem(err.Error()))
		return
	}
	ctx := context.WithoutCancel(r.Context())
	l, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.kind = 1 AND f.gone = 0 AND f.id IN (SELECT value FROM json_each(?))`, pack(s.only(r, in.IDs, true)))
	if err != nil {
		fail(w, err)
		return
	}
	before := []choice{}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, i := range l {
			if !s.canEdit(i) {
				continue
			}
			e, id := s.recipe(i).WithLook(look), int64(0)
			if e.String() == i.body || e.Empty() && i.Edit == 0 {
				continue
			}
			if !e.Empty() {
				if err := tx.QueryRow(insertEdit, i.ID, e.String(), who(r).Name).Scan(&id); err != nil {
					return err
				}
				ew, eh := e.Size(i.W, i.H)
				if _, err := tx.Exec(`UPDATE edits SET w = ?, h = ? WHERE id = ?`, ew, eh, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(`UPDATE files SET edit = ? WHERE id = ?`, id, i.ID); err != nil {
				return err
			}
			before = append(before, choice{i.ID, i.Edit})
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.changed()
	reply(w, map[string]any{"before": before})
}

// turnFiles turns many photos and videos by quarter turns clockwise, on top of their
// other edits. Videos are made by the queue. The answer says what was shown before, for
// undoing it, and how many videos have to be made.
func (s *Server) turnFiles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs  []int64
		Turn int
	}
	if !read(w, r, &in) {
		return
	}
	if in.Turn < 1 || in.Turn > 3 {
		refuse(w, problem("Files turn by one, two or three quarters."))
		return
	}
	s.turning.Lock() // two quick turns add up
	defer s.turning.Unlock()
	ctx := context.WithoutCancel(r.Context())
	l, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.kind IN (1, 2) AND f.gone = 0 AND f.id IN (SELECT value FROM json_each(?))`, pack(s.only(r, in.IDs, true)))
	if err != nil {
		fail(w, err)
		return
	}
	before, videos := []choice{}, []choice{}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, i := range l {
			if !s.canEdit(i) {
				continue
			}
			e := s.recipe(i)
			if i.Kind == meta.Video { // the last edit may still be waiting to be made
				var body string
				err := tx.QueryRow(`SELECT e.body FROM jobs j JOIN edits e ON e.id = j.edit WHERE j.kind = 'edit' AND j.file = ? AND j.error = '' ORDER BY j.id DESC`, i.ID).Scan(&body)
				if err == nil {
					e = edit.Recipe{}
					err = json.Unmarshal([]byte(body), &e)
				}
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
			}
			e = e.Turned(in.Turn)
			id := int64(0)
			if !e.Empty() {
				if err := tx.QueryRow(insertEdit, i.ID, e.String(), who(r).Name).Scan(&id); err != nil {
					return err
				}
			}
			before = append(before, choice{i.ID, i.Edit})
			if i.Kind == meta.Video {
				videos = append(videos, choice{i.ID, id})
				continue
			}
			if id > 0 {
				ew, eh := e.Size(i.W, i.H)
				if _, err := tx.Exec(`UPDATE edits SET w = ?, h = ? WHERE id = ?`, ew, eh, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(`UPDATE files SET edit = ? WHERE id = ?`, id, i.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil { // this also puts the videos in the queue
		err = s.show(ctx, videos)
	}
	if err != nil {
		fail(w, err)
		return
	}
	making := 0
	for _, v := range videos {
		if v.Edit > 0 {
			making++
		}
	}
	reply(w, map[string]any{"before": before, "making": making})
}

// recipe is the edit that is shown.
func (s *Server) recipe(i Item) (r edit.Recipe) {
	if i.Edit > 0 {
		json.Unmarshal([]byte(i.body), &r) // checked before it was stored
	}
	return r
}

func renamed(name, word, ext string) string {
	return strings.TrimSuffix(name, filepath.Ext(name)) + " " + word + ext
}

// saveCopy makes a new file with the edit in it. The one it came from stays as it is.
func (s *Server) saveCopy(w http.ResponseWriter, r *http.Request) {
	i, e, ok := s.asked(w, r)
	if !ok {
		return
	}
	if i.Kind == meta.Video {
		job, err := s.queue(context.WithoutCancel(r.Context()), "copy", i.ID, 0, e.String(), i.Name)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, map[string]any{"job": job})
		return
	}
	i.Edit, i.body = 1, e.String() // any number: nothing is cached under it
	src := s.source(i).Full()
	b, err := s.Thumbs.Draw(src)
	if err != nil {
		refuse(w, problem("This photo could not be changed: "+err.Error()))
		return
	}
	ew, eh := e.Size(i.W, i.H)
	s.keepNew(w, r, b, renamed(cleanName(i.Name), "edited", src.Ext()), meta.Info{Width: ew, Height: eh, Orientation: 1}, i.ID, i.Taken)
}

// saveFrame keeps one moment of a video as a photo.
func (s *Server) saveFrame(w http.ResponseWriter, r *http.Request) {
	var in struct{ At float64 }
	if !read(w, r, &in) {
		return
	}
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if i.Kind != meta.Video || !s.Clips.Ready() {
		refuse(w, problem("A frame can only be taken from a video."))
		return
	}
	b, err := s.Clips.Frame(r.Context(), s.current(i), in.At)
	if err != nil {
		fail(w, err)
		return
	}
	info, _ := meta.Read(bytes.NewReader(b), int64(len(b)), "frame.jpg")
	at := time.Duration(in.At * float64(time.Second)).Truncate(time.Second)
	s.keepNew(w, r, b, renamed(cleanName(i.Name), "at "+at.String(), ".jpg"), info, i.ID, i.Taken+int64(at.Seconds()))
}

// keepNew adds a photo Storedit made to the library, on the day its source was taken.
func (s *Server) keepNew(w http.ResponseWriter, r *http.Request, b []byte, name string, info meta.Info, from, taken int64) {
	id, err := s.keepBytes(context.WithoutCancel(r.Context()), b, "Edited", name, info, from, taken)
	if full(err) {
		http.Error(w, "The server's disk is full.", http.StatusInsufficientStorage)
	} else if err != nil {
		fail(w, err)
	} else {
		reply(w, map[string]any{"file": id})
	}
}

func (s *Server) keepBytes(ctx context.Context, b []byte, folder, name string, info meta.Info, from, taken int64) (int64, error) {
	dir := filepath.Join(s.Uploads, ".partial")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return 0, err
	}
	return s.keepMade(ctx, tmp.Name(), folder, name, info, from, taken)
}

// keepMade adds a file made from another one, on the same day.
func (s *Server) keepMade(ctx context.Context, tmp, dir, name string, info meta.Info, from, taken int64) (int64, error) {
	info.Taken = time.Unix(taken, 0).UTC()
	at := s.Store.Moment(info.Taken)
	os.Chtimes(tmp, at, at) // so the date is right even if the index is ever made again
	// What is made from a locked file is locked too.
	owner, album, err := s.ownerOf(ctx, from)
	if err != nil {
		return 0, err
	}
	var id int64
	if owner > 0 {
		id, err = s.keepLocked(ctx, owner, album, tmp, name, info)
	} else {
		id, err = s.keep(ctx, tmp, dir, name, info)
	}
	if err == nil {
		made := 0
		if dir == "Edited" {
			made = madeEdit
		}
		_, err = s.Store.W.ExecContext(ctx, `UPDATE files SET source = ?, made = ? WHERE id = ?`, from, made, id)
	}
	return id, err
}

// keyframe says where a lossless cut near this moment would really fall.
func (s *Server) keyframe(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	at, err := strconv.ParseFloat(r.FormValue("at"), 64)
	if err != nil || !(at >= 0) || i.Kind != meta.Video || !s.Clips.Ready() {
		refuse(w, problem("There is no cutting point here."))
		return
	}
	k := 0.0
	if at > 0 {
		if k, err = s.Clips.Keyframe(r.Context(), s.path(i), at); err != nil {
			fail(w, err)
			return
		}
	}
	reply(w, map[string]any{"at": k})
}

// filmstrip is a row of frames from the original, for the cutting bar.
func (s *Server) filmstrip(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if i.Kind != meta.Video || !s.Clips.Ready() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	i.Edit = 0
	s.frames(w, r, i, thumb.Strip)
}

// sheet is what the player shows above its seekbar. It is made the first time
// someone watches the video.
func (s *Server) sheet(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if i.Kind != meta.Video || !s.Clips.Ready() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.frames(w, r, i, thumb.Sheet)
}

func (s *Server) frames(w http.ResponseWriter, r *http.Request, i Item, size thumb.Size) {
	src := s.source(i)
	src.Size = size
	if p := s.standinPath(i); i.Edit == 0 && there(p) { // far less work
		src.Path = p
	}
	if src.Duration == 0 { // the index does not know the length of every kind of file
		c, err := s.Clips.Probe(r.Context(), src.Path)
		if err != nil { // a file that cannot be read has none
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "no picture", http.StatusNotFound)
			return
		}
		src.Duration = time.Duration(c.Length * float64(time.Second))
	}
	s.picture(w, r, src)
}

type version struct {
	ID     int64           `json:"id"`
	By     string          `json:"by"`
	Made   int64           `json:"made"`
	Recipe json.RawMessage `json:"recipe"`
}

func scanVersion(rows *sql.Rows) (v version, err error) {
	var b string
	err = rows.Scan(&v.ID, &v.By, &v.Made, &b)
	v.Recipe = json.RawMessage(b)
	return
}

// tidyEdited removes made videos that have not been shown for a day, since they
// can be made again, and makes those that should be there but are not.
func (s *Server) tidyEdited(ctx context.Context) error {
	shown, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.edit > 0 AND f.kind = 2`)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, i := range shown {
		keep[filepath.Base(s.current(i))] = true
	}
	dir := filepath.Join(s.Uploads, ".edited")
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	have := map[string]bool{}
	for _, f := range files {
		fi, err := f.Info()
		if err == nil && !keep[f.Name()] && time.Since(fi.ModTime()) > 24*time.Hour {
			os.Remove(filepath.Join(dir, f.Name()))
			continue
		}
		have[f.Name()] = true
	}
	for _, i := range shown {
		if have[filepath.Base(s.current(i))] || !s.Clips.Ready() {
			continue
		}
		if _, err := os.Stat(s.path(i)); err != nil {
			continue // its drive may not be connected
		}
		if _, err := s.queue(ctx, "edit", i.ID, i.Edit, "{}", i.Name); err != nil {
			return err
		}
	}
	return nil
}

// dropEdited deletes the made videos of files that are deleted for good.
func (s *Server) dropEdited(ids []int64) {
	files, _ := os.ReadDir(filepath.Join(s.Uploads, ".edited"))
	for _, f := range files {
		a, _, _ := strings.Cut(f.Name(), "-")
		if id, err := strconv.ParseInt(a, 10, 64); err == nil && slices.Contains(ids, id) {
			os.Remove(filepath.Join(s.Uploads, ".edited", f.Name()))
		}
	}
}
