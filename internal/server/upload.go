package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"storedit/internal/meta"
	"storedit/internal/scan"
)

// An upload is sent in pieces. What has arrived is kept, so picking the same
// file again later, even after a restart, carries on from there. The last piece
// may carry the SHA-256 of the whole file; if the server's differs, the file
// changed on the way and has to be sent again.
//
//	POST  /api/uploads {name, size, modified, sample}  ->  {id, offset}
//	PATCH /api/uploads/{id}?at=offset[&hash=sha256]    ->  {offset} or {done, file, duplicate}

const unfinished = 7 * 24 * time.Hour

type upload struct {
	ID       string `json:"id"`
	Name     string `json:"-"`
	Size     int64  `json:"-"`
	Modified int64  `json:"-"` // milliseconds
	Key      string `json:"-"` // see keyOf
	Offset   int64  `json:"offset"`
	user     int64
	locked   bool  // goes in the locked album of user
	private  int64 // or in this private one
	inlet    int64 // the upload link it came with, or 0. See inlet.go
}

func (s *Server) partial(id string) string { return filepath.Join(s.Uploads, ".partial", id) }

func cleanName(n string) string {
	n = n[strings.LastIndexAny(n, `/\`)+1:]
	n = strings.Trim(unsafeName.ReplaceAllString(n, " "), " .")
	ext := path.Ext(n)
	stem := []rune(strings.TrimSpace(strings.TrimSuffix(n, ext)))
	if len(stem) > 60 { // file systems count bytes, and some letters take four
		stem = stem[:60]
	}
	return string(stem) + ext
}

func (s *Server) startUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name           string
		Size, Modified int64
		Sample         string
		Locked         bool
		Private        int64
	}
	if !read(w, r, &in) {
		return
	}
	if in.Sample != "" && !isSample.MatchString(in.Sample) {
		http.Error(w, "That request was not understood.", http.StatusBadRequest)
		return
	}
	name := cleanName(in.Name)
	if meta.KindOf(name) == meta.None || strings.TrimSuffix(name, path.Ext(name)) == "" {
		http.Error(w, "Storedit cannot show this kind of file.", http.StatusUnsupportedMediaType)
		return
	}
	if in.Size <= 0 {
		http.Error(w, "This file is empty.", http.StatusUnprocessableEntity)
		return
	}
	if in.Locked {
		if pin, err := s.pinOf(r.Context(), who(r).ID); err != nil || pin == "" || meta.KindOf(name) == meta.Sound {
			refuse(w, cmp.Or(err, error(noPIN)))
			return
		}
	}
	if in.Private > 0 {
		if _, err := s.privateOf(r.Context(), in.Private, who(r).ID); err != nil || meta.KindOf(name) == meta.Sound {
			refuse(w, cmp.Or(err, error(problem("Only photos and videos can go in a private album."))))
			return
		}
	}
	if err := os.MkdirAll(filepath.Join(s.Uploads, ".partial"), 0o755); err != nil {
		fail(w, err)
		return
	}
	var u upload
	err := s.Store.W.QueryRowContext(r.Context(), `INSERT INTO uploads (id, user, name, size, modified, created, key, locked, private) VALUES (?,?,?,?,?,unixepoch(),?,?,?)
		ON CONFLICT (user, size, key) DO UPDATE SET created = excluded.created, locked = excluded.locked, private = excluded.private RETURNING id`,
		strings.ToLower(rand.Text()), who(r).ID, name, in.Size, in.Modified, keyOf(in.Sample, name, in.Modified), in.Locked, in.Private).Scan(&u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	if fi, err := os.Stat(s.partial(u.ID)); err == nil {
		u.Offset = fi.Size()
	}
	reply(w, u)
}

func (s *Server) sendUpload(w http.ResponseWriter, r *http.Request) {
	u := upload{ID: r.PathValue("id"), user: who(r).ID}
	err := s.Store.R.QueryRowContext(r.Context(), `SELECT name, size, modified, key, locked, private FROM uploads WHERE id = ? AND user = ? AND inlet IS NULL`, u.ID, u.user).Scan(&u.Name, &u.Size, &u.Modified, &u.Key, &u.locked, &u.private)
	if err != nil {
		fail(w, err)
		return
	}
	if id, duplicate, done := s.receive(w, r, u); done {
		reply(w, map[string]any{"done": true, "file": id, "duplicate": duplicate})
	}
}

// receive takes one piece of an upload. It answers itself, unless the file is done.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, u upload) (id int64, duplicate, done bool) {
	if _, busy := s.receiving.LoadOrStore(u.ID, true); busy {
		http.Error(w, "Another piece of this file is still arriving.", http.StatusLocked)
		return
	}
	defer s.receiving.Delete(u.ID)

	f, err := os.OpenFile(s.partial(u.ID), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	if u.Offset, err = f.Seek(0, io.SeekEnd); err != nil {
		fail(w, err)
		return
	}
	q := r.URL.Query()
	if at, err := strconv.ParseInt(q.Get("at"), 10, 64); err != nil || at != u.Offset {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		fmt.Fprintf(w, `{"offset":%d}`, u.Offset)
		return
	}
	sum, err := s.resume(u.ID, f, u.Offset)
	if err != nil {
		fail(w, err)
		return
	}
	n, err := io.Copy(io.MultiWriter(f, sum), &patient{r: io.LimitReader(r.Body, u.Size-u.Offset+1), c: http.NewResponseController(w)})
	u.Offset += n
	if u.Offset > u.Size {
		f.Close()
		s.drop(r.Context(), u.ID)
		http.Error(w, "More arrived than the file holds. Send it again.", http.StatusBadRequest)
		return
	}
	s.keepSum(u.ID, sum)
	if err != nil { // what did arrive is kept
		if full(err) {
			http.Error(w, "The server's disk is full.", http.StatusInsufficientStorage)
			return
		}
		http.Error(w, "The connection broke.", http.StatusBadRequest)
		return
	}
	if u.Offset < u.Size {
		reply(w, u)
		return
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		fail(w, err)
		return
	}
	if sum.n != u.Size || !sumMatches(sum, q.Get("hash")) {
		s.drop(r.Context(), u.ID)
		http.Error(w, "The file changed while it was being sent, so it has to be sent again.", http.StatusPreconditionFailed)
		return
	}
	if id, duplicate, err = s.finish(context.WithoutCancel(r.Context()), u); err != nil {
		fail(w, err)
		return
	}
	return id, duplicate, true
}

// patient gives up on a sender that has gone quiet, rather than after a fixed time.
type patient struct {
	r io.Reader
	c *http.ResponseController
}

func (p *patient) Read(b []byte) (int, error) {
	p.c.SetReadDeadline(time.Now().Add(45 * time.Second))
	n, err := p.r.Read(b)
	if err != nil {
		p.c.SetReadDeadline(time.Time{})
	}
	return n, err
}

func (s *Server) cancelUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, err := s.Store.W.ExecContext(r.Context(), `DELETE FROM uploads WHERE id = ? AND user = ? AND inlet IS NULL`, id, who(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 { // so id is one we made, not a path
		os.Remove(s.partial(id))
		os.Remove(s.sumPath(id))
	}
	w.WriteHeader(http.StatusNoContent)
}

// finish files a complete upload under its year and month and adds it to the index.
func (s *Server) finish(ctx context.Context, u upload) (id int64, duplicate bool, err error) {
	tmp := s.partial(u.ID)
	if id, err = s.same(ctx, tmp, u.Size, u.among()); err != nil {
		return 0, false, err
	}
	if duplicate = id > 0; duplicate {
		os.Remove(tmp)
		if u.locked || u.private > 0 { // it was in the library until now
			if _, err := s.lock(ctx, u.user, u.private, []int64{id}); err != nil {
				return 0, false, err
			}
		}
	} else {
		info, _ := scan.Info(tmp, u.Name, u.Size) // an unreadable header still leaves a file worth keeping
		at := time.Now()
		if u.Modified > 0 {
			at = time.UnixMilli(u.Modified)
			os.Chtimes(tmp, at, at)
		}
		at = scan.Taken(s.Store, info, at)
		if u.locked || u.private > 0 {
			id, err = s.keepLocked(ctx, u.user, u.private, tmp, u.Name, info)
		} else {
			id, err = s.keep(ctx, tmp, s.folder(ctx, "", at), u.Name, info)
		}
		if err != nil {
			return 0, false, err
		}
	}
	os.Remove(s.sumPath(u.ID))
	if v, ok := strings.CutPrefix(u.Key, "s:"); ok { // the next backup need not read it
		if _, err := s.Store.W.ExecContext(ctx, `UPDATE files SET sample = ?, sampled = mtime WHERE id = ?`, v, id); err != nil {
			log.Printf("sample of file %d: %v", id, err)
		}
	}
	if u.inlet > 0 {
		err = s.arrived(ctx, u, id)
	} else {
		_, err = s.Store.W.ExecContext(ctx, `DELETE FROM uploads WHERE id = ?`, u.ID)
	}
	s.ring() // a rule may be about it
	s.soon()
	return id, duplicate, err
}

// among finds the files that an upload may turn out to be: those in the library and what this
// person locked. What strangers send changes nothing that is there already, so theirs has to be
// where the upload is going.
func (u upload) among() string {
	switch {
	case u.inlet == 0:
		return fmt.Sprintf(`locked IN (0, %d)`, u.user)
	case u.private > 0:
		return fmt.Sprintf(`locked = %d AND private = %d AND trashed = 0 AND hidden = %d`, u.user, u.private, apartFrom)
	}
	return `locked = 0 AND trashed = 0 AND hidden = 0`
}

// erased is a file someone deleted for good that is still in the media folder. The other
// hidden files are locked, or parts of live photos, which come only from imports.
const erased = `hidden > 0 AND locked = 0 AND (trashed > 0 OR id NOT IN (SELECT file FROM imported))`

// same looks for a file with the same contents. One in the trash comes back out, and
// so does one that was deleted for good but is still in the media folder. among says which
// files to look at. The others are not mentioned: this one is then kept as another file.
func (s *Server) same(ctx context.Context, p string, size int64, among string) (int64, error) {
	l, err := collect(ctx, s.Store.R, scanPlace, `SELECT id, root, dir, name FROM files WHERE size = ? AND gone = 0 AND `+among+` ORDER BY trashed > 0, hidden, id LIMIT 50`, size)
	if err != nil {
		return 0, err
	}
	for _, i := range l {
		if equal(p, s.path(i)) {
			_, err := s.Store.W.ExecContext(ctx, `UPDATE files SET trashed = 0, until = 0, hidden = 0 WHERE id = ? AND locked = 0 AND (trashed > 0 OR `+erased+`)`, i.ID)
			s.changed(i.ID)
			return i.ID, err
		}
	}
	return 0, nil
}

func equal(a, b string) bool {
	x, err := os.Open(a)
	if err != nil {
		return false
	}
	defer x.Close()
	y, err := os.Open(b)
	if err != nil {
		return false
	}
	defer y.Close()
	over := func(err error) bool { return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) }
	p, q := make([]byte, 256<<10), make([]byte, 256<<10)
	for {
		n, e := io.ReadFull(x, p)
		m, f := io.ReadFull(y, q)
		if !bytes.Equal(p[:n], q[:m]) {
			return false
		}
		if e != nil || f != nil {
			return over(e) && over(f)
		}
	}
}

// Layouts of the folders that uploads and imports are filed in, by the date taken.
var layouts = map[string]string{"month": "2006/01", "year": "2006", "day": "2006/01/02", "none": ""}

// folder is where a new file taken at this time goes, inside base, as the setting says.
func (s *Server) folder(ctx context.Context, base string, at time.Time) string {
	var l string
	s.Store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = 'layout'`).Scan(&l)
	f, ok := layouts[l]
	if !ok {
		f = layouts["month"]
	}
	if f != "" {
		f = at.UTC().Format(f)
	}
	return strings.Trim(base+"/"+f, "/")
}

func (s *Server) setLayout(w http.ResponseWriter, r *http.Request) {
	var in struct{ Layout string }
	if !read(w, r, &in) {
		return
	}
	if _, ok := layouts[in.Layout]; !ok {
		refuse(w, problem("Pick month, year, day or none."))
		return
	}
	s.exec(w, r, `INSERT INTO settings (name, value) VALUES ('layout', ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value`, in.Layout)
}

// keep moves a finished file into its home folder and indexes it. It never
// replaces a file: a name that is taken gets a number.
func (s *Server) keep(ctx context.Context, tmp, dir, name string, info meta.Info) (int64, error) {
	base, root := s.home(ctx)
	return s.keepIn(ctx, base, root, tmp, dir, name, info)
}

func (s *Server) keepIn(ctx context.Context, base string, root int, tmp, dir, name string, info meta.Info) (int64, error) {
	folder := filepath.Join(base, filepath.FromSlash(dir))
	try, err := claim(folder, name)
	if err != nil {
		return 0, err
	}
	to := filepath.Join(folder, try)
	if err := move(tmp, to); err != nil {
		os.Remove(to)
		return 0, err
	}
	fi, err := os.Stat(to)
	if err != nil {
		return 0, err
	}
	id, err := scan.Add(ctx, s.Store, root, dir, try, fi.Size(), fi.ModTime().UnixNano(), info)
	if err != nil {
		s.changed()
		return id, err
	}
	s.changed(id)
	return id, nil
}

// claim makes an empty file with this name, or with a number behind it if it is taken.
func claim(folder, name string) (string, error) {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		try := name
		if i > 1 {
			try = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		// Hard links would be neater, but many NAS shares lack them.
		c, err := os.OpenFile(filepath.Join(folder, try), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return try, c.Close()
	}
	return "", errors.New("too many files share that name")
}

// move puts a file in place of to. When the two are on different disks, as the
// media folder and the data folder often are, it is copied and then removed.
func move(from, to string) error {
	if os.Rename(from, to) == nil {
		return nil
	}
	return copyOver(from, to)
}

// copyOver copies a file over to, which already exists, then removes it.
func copyOver(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		return err
	}
	os.Chtimes(to, fi.ModTime(), fi.ModTime())
	in.Close()
	return os.Remove(from)
}

// tidy drops uploads nobody came back for, and old sign-ins.
func (s *Server) tidy(ctx context.Context) {
	old, err := collect(ctx, s.Store.W, one[string], `DELETE FROM uploads WHERE created < ? RETURNING id`, time.Now().Add(-unfinished).Unix())
	if err != nil {
		log.Printf("old uploads: %v", err)
	}
	for _, id := range old {
		os.Remove(s.partial(id))
		os.Remove(s.sumPath(id))
	}
	s.tidyInlets(ctx)
	if _, err := s.Store.W.ExecContext(ctx, `DELETE FROM sessions WHERE used < ?`, time.Now().Add(-staySigned).Unix()); err != nil {
		log.Printf("old sessions: %v", err)
	}
	for _, left := range []string{"new-*", "design-*", "immich-*", "motion-*", "cutout-*"} { // Storedit was stopped while making these
		l, _ := filepath.Glob(filepath.Join(s.Uploads, ".partial", left))
		for _, p := range l {
			if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
				os.RemoveAll(p)
			}
		}
	}
}
