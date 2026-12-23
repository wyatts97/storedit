package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"storedit/internal/meta"
)

// Upload links. Whoever has the address /u/{token} can send photos and videos without an account,
// and sees nothing of the library: not even whether it had a file already. In the code such a link
// is an inlet, to tell it from share links.
//
//	GET    /u/{token}               the page. POST opens it with a password
//	POST   /u/{token}/files         {name, size, modified}  ->  {id, offset}
//	PATCH  /u/{token}/files/{id}    ?at=offset              ->  {offset} or {done}
//	DELETE /u/{token}/files/{id}
//
// The files go where those of the person who made the link would, and besides that in an album, or
// only in a private album. A link takes a number of bytes in all, so that nobody can fill the
// disk with it. A file counts from when it is announced; one that is given up stops counting.

type inlet struct {
	ID      int64  `json:"id"`
	Token   string `json:"-"`
	URL     string `json:"url"`
	Name    string `json:"name"`
	Album   int64  `json:"album"`   // 0 for none
	Private int64  `json:"private"` // 0 for none
	Into    string `json:"into"`    // the name of either
	Locked  bool   `json:"locked"`
	pass    string
	Ends    int64  `json:"ends"` // unix seconds, 0 for never
	Most    int64  `json:"most"` // bytes, 0 for no limit
	By      string `json:"by"`
	Made    int64  `json:"made"`
	Files   int64  `json:"files"` // that arrived
	Bytes   int64  `json:"bytes"`
	Last    int64  `json:"last"` // when the last one did, or 0
	owner   int64
	Mine    bool `json:"mine"`
}

const (
	mostFiles = 10000     // with one link
	keepFree  = 1 << 30   // bytes on the disk that strangers cannot fill
	givenUp   = time.Hour // without anything arriving
)

const inlets = `SELECT s.id, s.token, s.name, coalesce(s.album, 0), coalesce(s.private, 0), coalesce(a.name, p.name, ''), s.pass, s.ends, s.most, u.name, s.made, s.files, s.bytes, s.last, s.owner
	FROM inlets s JOIN users u ON u.id = s.owner LEFT JOIN albums a ON a.id = s.album LEFT JOIN private p ON p.id = s.private`

func scanInlet(rows *sql.Rows) (x inlet, err error) {
	err = rows.Scan(&x.ID, &x.Token, &x.Name, &x.Album, &x.Private, &x.Into, &x.pass, &x.Ends, &x.Most, &x.By, &x.Made, &x.Files, &x.Bytes, &x.Last, &x.owner)
	x.Locked = x.pass != ""
	return
}

// inletsOf finds links as this person sees them. An admin sees everyone's, to be able to end them,
// but not the names of private albums.
func (s *Server) inletsOf(r *http.Request, where string, args ...any) ([]inlet, error) {
	u := who(r)
	l, err := collect(r.Context(), s.Store.R, scanInlet, inlets+` WHERE (? OR s.owner = ?) AND `+where+` ORDER BY s.id DESC`, append([]any{u.Admin, u.ID}, args...)...)
	for n := range l {
		x := &l[n]
		if x.URL = "/u/" + x.Token; len(s.URLs) > 0 {
			x.URL = s.publicURL() + x.URL
		}
		if x.Mine = x.owner == u.ID; !x.Mine && x.Private > 0 {
			x.Into = ""
		}
	}
	return l, err
}

func (s *Server) listInlets(w http.ResponseWriter, r *http.Request) {
	l, err := s.inletsOf(r, alive)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, l)
}

func (s *Server) sendInlet(w http.ResponseWriter, r *http.Request, id int64) {
	l, err := s.inletsOf(r, `s.id = ?`, id)
	if err == nil && len(l) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, l[0])
}

// inletTerms are the parts of a link that can be changed later. Nil leaves one as it is.
type inletTerms struct {
	terms
	Most    *int64
	Album   *int64 // 0 for none
	Private *int64
}

func (s *Server) checkInlet(r *http.Request, t inletTerms, owner int64) (pass string, err error) {
	if t.Most != nil && *t.Most < 0 {
		return "", problem("Choose how much can be sent.")
	}
	if t.Album != nil && *t.Album > 0 {
		var n int
		if err := s.Store.R.QueryRowContext(r.Context(), `SELECT count(*) FROM albums WHERE id = ?`, *t.Album).Scan(&n); err != nil || n == 0 {
			return "", problem("That album is no longer there.")
		}
	}
	if t.Private != nil && *t.Private > 0 {
		if _, err := s.privateOf(r.Context(), *t.Private, owner); err != nil {
			return "", problem("That album is no longer there.")
		}
	}
	return t.check()
}

func (s *Server) addInlet(w http.ResponseWriter, r *http.Request) {
	var in inletTerms
	if !read(w, r, &in) {
		return
	}
	pass, err := s.checkInlet(r, in, who(r).ID)
	if err != nil {
		refuse(w, err)
		return
	}
	var id int64
	// 80 bits: nobody finds one by trying.
	if err := s.Store.W.QueryRowContext(r.Context(), `INSERT INTO inlets (token, name, owner, album, private, pass, ends, most, made)
		VALUES (?, coalesce(?, ''), ?, nullif(?, 0), nullif(?, 0), ?, coalesce(?, 0), coalesce(?, 0), unixepoch()) RETURNING id`,
		strings.ToLower(rand.Text()[:16]), in.Name, who(r).ID, in.Album, in.Private, pass, in.Ends, in.Most).Scan(&id); err != nil {
		fail(w, err)
		return
	}
	s.sendInlet(w, r, id)
}

func (s *Server) changeInlet(w http.ResponseWriter, r *http.Request) {
	var in inletTerms
	if !s.ownInlet(w, r, false) || !read(w, r, &in) {
		return
	}
	pass, err := s.checkInlet(r, in, who(r).ID)
	if err != nil {
		refuse(w, err)
		return
	}
	if _, err := s.Store.W.ExecContext(r.Context(), `UPDATE inlets SET name = coalesce(?, name), ends = coalesce(?, ends), most = coalesce(?, most), pass = CASE WHEN ? THEN ? ELSE pass END,
		album = CASE WHEN ?6 IS NULL THEN album ELSE nullif(?6, 0) END, private = CASE WHEN ?7 IS NULL THEN private ELSE nullif(?7, 0) END WHERE id = ?8`,
		in.Name, in.Ends, in.Most, in.Password != nil, pass, in.Album, in.Private, number(r, "id")); err != nil {
		fail(w, err)
		return
	}
	s.sendInlet(w, r, number(r, "id"))
}

// ownInlet says whether the link in the address is this person's. An admin may end that of someone
// else, but not change where its files go.
func (s *Server) ownInlet(w http.ResponseWriter, r *http.Request, end bool) bool {
	var owner int64
	u := who(r)
	err := s.Store.R.QueryRowContext(r.Context(), `SELECT owner FROM inlets WHERE id = ?`, number(r, "id")).Scan(&owner)
	if err != nil || owner != u.ID && !u.Admin {
		fail(w, sql.ErrNoRows)
		return false
	}
	if owner != u.ID && !end {
		http.Error(w, "Only whoever made this link can change it.", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) removeInlet(w http.ResponseWriter, r *http.Request) {
	if !s.ownInlet(w, r, true) {
		return
	}
	if err := s.dropUploads(context.WithoutCancel(r.Context()), `inlet = ?`, number(r, "id")); err != nil {
		fail(w, err)
		return
	}
	s.exec(w, r, `DELETE FROM inlets WHERE id = ?`, number(r, "id"))
}

// dropUploads gives up on unfinished uploads.
func (s *Server) dropUploads(ctx context.Context, where string, args ...any) error {
	l, err := collect(ctx, s.Store.W, one[string], `DELETE FROM uploads WHERE `+where+` RETURNING id`, args...)
	for _, id := range l {
		os.Remove(s.partial(id))
		os.Remove(s.sumPath(id))
	}
	return err
}

// dropGivenUp stops counting what visitors announced and then did not send.
func (s *Server) dropGivenUp(ctx context.Context, where string, args ...any) error {
	old := time.Now().Add(-givenUp)
	l, err := collect(ctx, s.Store.R, one[string], `SELECT id FROM uploads WHERE created < ? AND `+where, append([]any{old.Unix()}, args...)...)
	for _, id := range l {
		_, busy := s.receiving.Load(id)
		if fi, err := os.Stat(s.partial(id)); !busy && (err != nil || fi.ModTime().Before(old)) {
			s.drop(ctx, id)
		}
	}
	return err
}

var isPartial = regexp.MustCompile(`^[a-z2-7]{26}$`)

// tidyInlets also removes pieces of uploads that are not in the database.
func (s *Server) tidyInlets(ctx context.Context) {
	if err := s.dropGivenUp(ctx, `inlet IS NOT NULL`); err != nil {
		log.Printf("upload links: %v", err)
	}
	known, err := collect(ctx, s.Store.R, one[string], `SELECT id FROM uploads`)
	if err != nil {
		return
	}
	has := map[string]bool{}
	for _, id := range known {
		has[id] = true
	}
	l, _ := os.ReadDir(filepath.Dir(s.partial("x")))
	for _, f := range l {
		if fi, err := f.Info(); err == nil && isPartial.MatchString(f.Name()) && !has[f.Name()] && time.Since(fi.ModTime()) > 24*time.Hour {
			os.Remove(s.partial(f.Name()))
			os.Remove(s.sumPath(f.Name()))
		}
	}
}

// For visitors

func (s *Server) findInlet(r *http.Request) (inlet, error) {
	t := r.PathValue("token")
	if !tokenShape.MatchString(t) {
		return inlet{}, sql.ErrNoRows
	}
	l, err := collect(r.Context(), s.Store.R, scanInlet, inlets+` WHERE s.token = ? AND `+alive, t)
	if err == nil && len(l) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		return inlet{}, err
	}
	return l[0], nil
}

func (x inlet) visit() visit { return visit{"/u/" + x.Token, x.Token, x.pass} }

func (s *Server) openInlet(w http.ResponseWriter, r *http.Request) {
	x, err := s.findInlet(r)
	if err != nil {
		s.ended(w, r, err)
		return
	}
	p := page{Path: x.visit().path}
	if !x.visit().open(r) {
		p.Title = "Password needed"
		s.page(w, r, http.StatusOK, "locked.html", p)
		return
	}
	if p.Title = x.Name; p.Title == "" {
		p.Title = "Send photos and videos"
	}
	p.About = "They go to " + x.By + ". "
	if x.Most > 0 {
		p.About += "Up to " + human(max(0, x.Most-x.Bytes)) + " in all. "
	}
	s.page(w, r, http.StatusOK, "upload.html", p)
}

func (s *Server) unlockInlet(w http.ResponseWriter, r *http.Request) {
	x, err := s.findInlet(r)
	if err != nil {
		s.ended(w, r, err)
		return
	}
	s.unlockVisit(w, r, x.visit())
}

// inletFor finds the link for sending files with it, and answers if it cannot be used.
func (s *Server) inletFor(w http.ResponseWriter, r *http.Request) (inlet, bool) {
	x, err := s.findInlet(r)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "This link has ended.", http.StatusGone)
			return x, false
		}
		fail(w, err)
		return x, false
	}
	if !x.visit().open(r) {
		http.Error(w, "The password of this link was changed. Open it again.", http.StatusForbidden)
		return x, false
	}
	return x, true
}

func (s *Server) inletStart(w http.ResponseWriter, r *http.Request) {
	x, ok := s.inletFor(w, r)
	if !ok {
		return
	}
	var in struct {
		Name           string
		Size, Modified int64
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if !read(w, r, &in) {
		return
	}
	name := cleanName(in.Name)
	if k := meta.KindOf(name); k != meta.Photo && k != meta.Video || strings.TrimSuffix(name, path.Ext(name)) == "" {
		http.Error(w, "Only photos and videos can be sent.", http.StatusUnsupportedMediaType)
		return
	}
	if in.Size <= 0 {
		http.Error(w, "This file is empty.", http.StatusUnprocessableEntity)
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.partial("x")), 0o755); err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	if err := s.dropGivenUp(ctx, `inlet = ?`, x.ID); err != nil {
		fail(w, err)
		return
	}
	// What other visitors have announced needs room as well.
	var coming int64
	if err := s.Store.R.QueryRowContext(ctx, `SELECT coalesce(sum(size), 0) FROM uploads WHERE inlet IS NOT NULL`).Scan(&coming); err != nil {
		fail(w, err)
		return
	}
	for _, dir := range []string{s.Uploads, s.homeDir(ctx)} {
		if free, err := freeSpace(dir); err == nil && in.Size > int64(min(free, 1<<62))-coming-keepFree {
			http.Error(w, "There is no room for this file.", http.StatusInsufficientStorage)
			return
		}
	}
	u := upload{ID: strings.ToLower(rand.Text())}
	// The key is made up, so nobody goes on with what someone else is sending.
	res, err := s.Store.W.ExecContext(ctx, `INSERT INTO uploads (id, user, name, size, modified, created, key, private, inlet)
		SELECT ?1, s.owner, ?2, ?3, ?4, unixepoch(), 'u:' || ?1, coalesce(s.private, 0), s.id FROM inlets s WHERE s.id = ?5
			AND s.files + (SELECT count(*) FROM uploads WHERE inlet = s.id) < ?6
			AND (s.most = 0 OR s.bytes + ?3 + (SELECT coalesce(sum(size), 0) FROM uploads WHERE inlet = s.id) <= s.most)`, u.ID, name, in.Size, in.Modified, x.ID, mostFiles)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		why := "This link cannot take any more files."
		if x.Most > 0 && x.Bytes+in.Size > x.Most {
			why = fmt.Sprintf("This is more than the link takes. There is room for %s.", human(max(0, x.Most-x.Bytes)))
		}
		http.Error(w, why, http.StatusRequestEntityTooLarge)
		return
	}
	reply(w, u)
}

func (s *Server) inletSend(w http.ResponseWriter, r *http.Request) {
	x, ok := s.inletFor(w, r)
	if !ok {
		return
	}
	u := upload{ID: r.PathValue("id"), user: x.owner, inlet: x.ID}
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT name, size, modified, key, private FROM uploads WHERE id = ? AND inlet = ?`, u.ID, x.ID).Scan(&u.Name, &u.Size, &u.Modified, &u.Key, &u.private); err != nil {
		fail(w, err)
		return
	}
	if _, _, done := s.receive(w, r, u); done { // whether the library had it is nobody's business
		reply(w, map[string]any{"done": true})
	}
}

func (s *Server) inletCancel(w http.ResponseWriter, r *http.Request) {
	x, ok := s.inletFor(w, r)
	if !ok {
		return
	}
	if err := s.dropUploads(r.Context(), `id = ? AND inlet = ?`, r.PathValue("id"), x.ID); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// arrived counts a file that came with a link and puts it in the album.
func (s *Server) arrived(ctx context.Context, u upload, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT OR IGNORE INTO album_files (album, file) SELECT album, ? FROM inlets WHERE id = ? AND album IS NOT NULL AND private IS NULL`, id, u.inlet)
		if err == nil {
			_, err = tx.Exec(`UPDATE inlets SET files = files + 1, bytes = bytes + ?, last = unixepoch() WHERE id = ?`, u.Size, u.inlet)
		}
		if err == nil {
			_, err = tx.Exec(`DELETE FROM uploads WHERE id = ?`, u.ID)
		}
		return err
	})
}
