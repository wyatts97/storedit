package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"storedit/internal/meta"
)

// Share links. Whoever has the address /s/{token} sees the files in it, and
// nothing else, without an account. Visitors never get an original unless the
// link says so: photos are drawn again and videos are copies that play in every
// browser, kept in the .shared folder inside uploads. Neither holds the place or
// camera the original names. The page itself is in visit.go.

type share struct {
	ID        int64  `json:"id"`
	Token     string `json:"-"`
	URL       string `json:"url"` // without the site when there is no public address
	Name      string `json:"name"`
	Title     string `json:"title"` // the name, or else what visitors see in its place
	Album     int64  `json:"album"` // 0 for picked files
	Locked    bool   `json:"locked"`
	pass      string
	Ends      int64   `json:"ends"` // unix seconds, 0 for never
	Originals bool    `json:"originals"`
	By        string  `json:"by"`
	Made      int64   `json:"made"`
	Views     int64   `json:"views"`
	Count     int     `json:"count"`
	First     int64   `json:"first"`   // a file to show it by
	Waiting   []int64 `json:"waiting"` // videos whose copy is not there yet
	owner     int64
	Mine      bool `json:"mine"` // whether this person can change it
}

const alive = `(s.ends = 0 OR s.ends > unixepoch())`

// inShare finds the files of share ?1.
const inShare = `(f.id IN (SELECT file FROM share_files WHERE share = ?1)
	OR f.id IN (SELECT x.file FROM album_files x JOIN shares s ON s.album = x.album WHERE s.id = ?1)) AND f.gone = 0 AND f.trashed = 0 AND f.hidden = 0`

const visible = ` LEFT JOIN share_files p ON p.share = ?1 AND p.file = f.id WHERE ` + inShare + `
	ORDER BY p.pos, f.taken DESC, f.id DESC LIMIT 2000`

const shares = `SELECT s.id, s.token, s.name, coalesce(s.album, 0), s.pass, s.ends, s.originals, s.by, s.made, s.views, s.owner FROM shares s`

func scanShare(rows *sql.Rows) (x share, err error) {
	err = rows.Scan(&x.ID, &x.Token, &x.Name, &x.Album, &x.pass, &x.Ends, &x.Originals, &x.By, &x.Made, &x.Views, &x.owner)
	x.Locked = x.pass != ""
	return
}

// files gives what a share shows, in order.
func (s *Server) files(ctx context.Context, x share) ([]Item, error) {
	return collect(ctx, s.Store.R, scanItem, items+visible, x.ID)
}

// describe fills in what the person who made the link wants to know. ready is from lights.
func (s *Server) describe(ctx context.Context, x share, ready func(Item) bool) (share, error) {
	// The same files as visitors get, but only what is needed of them: an album can be large.
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (i Item, err error) {
		err = rows.Scan(&i.ID, &i.Kind, &i.Edit, &i.MTime)
		return
	}, `SELECT f.id, f.kind, f.edit, f.mtime FROM files f`+visible, x.ID)
	x.Count, x.Waiting = len(l), []int64{}
	for n, i := range l {
		if n == 0 {
			x.First = i.ID
		}
		if i.Kind == meta.Video && !ready(i) {
			x.Waiting = append(x.Waiting, i.ID)
		}
	}
	if err == nil && len(l) == 1 { // its name can be the title
		l, err = s.files(ctx, x)
	}
	return s.named(ctx, x, l), err
}

// named gives a link its title and address.
func (s *Server) named(ctx context.Context, x share, l []Item) share {
	x.Title = s.title(ctx, x, l)
	if x.URL = "/s/" + x.Token; len(s.URLs) > 0 {
		x.URL = s.publicURL() + x.URL
	}
	return x
}

// title is what a link is called when nobody gave it a name. It can be empty.
func (s *Server) title(ctx context.Context, x share, l []Item) (name string) {
	switch {
	case x.Name != "":
		return x.Name
	case x.Album > 0:
		s.Store.R.QueryRowContext(ctx, `SELECT name FROM albums WHERE id = ?`, x.Album).Scan(&name)
	case len(l) == 1:
		name = strings.TrimSuffix(l[0].Name, filepath.Ext(l[0].Name))
	}
	return name
}

// publicURL is the address links are made with. Discord plays videos from https only.
func (s *Server) publicURL() string {
	if u := s.secureURL(); u != "" {
		return u
	}
	return s.URLs[0]
}

func (s *Server) listShares(w http.ResponseWriter, r *http.Request) {
	l, err := s.allShares.get(r.Context(), s.Store, func(ctx context.Context) ([]share, error) {
		l, err := collect(ctx, s.Store.R, scanShare, shares+` WHERE `+alive+` ORDER BY s.id DESC`)
		ready, albums := s.lights(), map[int64]share{}
		for n, x := range l {
			if err != nil {
				break
			}
			if same, ok := albums[x.Album]; ok && x.Album > 0 { // a large album takes a while
				x.Count, x.First, x.Waiting = same.Count, same.First, same.Waiting
				l[n] = s.named(ctx, x, nil)
				continue
			}
			l[n], err = s.describe(ctx, x, ready)
			albums[x.Album] = l[n]
		}
		return l, err
	})
	if err != nil {
		fail(w, err)
		return
	}
	now, u := time.Now().Unix(), who(r)
	l = slices.DeleteFunc(slices.Clone(l), func(x share) bool { return x.Ends > 0 && x.Ends <= now }) // everyone gets the same list
	for n := range l {
		l[n].Mine = u.Admin || l[n].owner == u.ID
	}
	reply(w, l)
}

// terms are the parts of a link that can be changed later. Nil leaves one as it is.
type terms struct {
	Name      *string
	Password  *string // empty takes it off
	Ends      *int64
	Originals *bool
}

func (t terms) check() (pass string, err error) {
	if t.Name != nil {
		*t.Name = strings.Join(strings.Fields(*t.Name), " ")
		if utf8.RuneCountInString(*t.Name) > 80 {
			return "", problem("Enter a title of up to 80 characters.")
		}
	}
	if t.Ends != nil && *t.Ends != 0 && *t.Ends <= time.Now().Unix() {
		return "", problem("Choose an end in the future.")
	}
	if t.Password != nil && *t.Password != "" {
		if utf8.RuneCountInString(*t.Password) < 4 || len(*t.Password) > 1000 {
			return "", problem("Use a password with at least 4 characters.")
		}
		checking <- struct{}{}
		pass = newHash(*t.Password)
		<-checking
	}
	return pass, nil
}

func (s *Server) addShare(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs   []int64
		Album int64
		terms
	}
	if !read(w, r, &in) {
		return
	}
	pass, err := in.check()
	if err != nil {
		refuse(w, err)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	token := strings.ToLower(rand.Text()[:16]) // 80 bits: nobody finds one by trying
	var id, ends int64
	var name string
	if in.Name != nil {
		name = *in.Name
	}
	if in.Ends != nil {
		ends = *in.Ends
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRow(`INSERT INTO shares (token, name, album, pass, ends, originals, by, owner, made) VALUES (?, ?, nullif(?, 0), ?, ?, ?, ?, ?, unixepoch()) RETURNING id`,
			token, name, in.Album, pass, ends, in.Originals != nil && *in.Originals, who(r).Name, who(r).ID).Scan(&id); err != nil {
			return err
		}
		if in.Album != 0 {
			return nil
		}
		res, err := tx.Exec(`INSERT OR IGNORE INTO share_files (share, file, pos) SELECT ?, f.id, j.key FROM json_each(?) j JOIN files f ON f.id = j.value
			WHERE f.gone = 0 AND f.trashed = 0 AND f.locked = 0`, id, pack(in.IDs))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return problem("Choose some files to share.")
		}
		return nil
	})
	if err != nil {
		refuse(w, err)
		return
	}
	s.answerShare(ctx, w, id, who(r))
}

func (s *Server) answerShare(ctx context.Context, w http.ResponseWriter, id int64, u user) {
	err := s.lightCopies(ctx)
	s.ring()
	if err != nil {
		fail(w, err)
		return
	}
	s.sendShare(ctx, w, id, u)
}

func (s *Server) oneShare(w http.ResponseWriter, r *http.Request) {
	s.sendShare(r.Context(), w, number(r, "id"), who(r))
}

func (s *Server) sendShare(ctx context.Context, w http.ResponseWriter, id int64, u user) {
	l, err := collect(ctx, s.Store.R, scanShare, shares+` WHERE s.id = ?`, id)
	if err == nil && len(l) == 0 {
		err = sql.ErrNoRows
	}
	if err == nil {
		l[0], err = s.describe(ctx, l[0], s.lights())
	}
	if err != nil {
		fail(w, err)
		return
	}
	l[0].Mine = u.Admin || l[0].owner == u.ID
	reply(w, l[0])
}

func (s *Server) changeShare(w http.ResponseWriter, r *http.Request) {
	var in terms
	if !s.made(w, r, "shares") || !read(w, r, &in) {
		return
	}
	pass, err := in.check()
	if err != nil {
		refuse(w, err)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	if _, err := s.Store.W.ExecContext(ctx, `UPDATE shares SET name = coalesce(?, name), ends = coalesce(?, ends), originals = coalesce(?, originals),
		pass = CASE WHEN ? THEN ? ELSE pass END WHERE id = ?`, in.Name, in.Ends, in.Originals, in.Password != nil, pass, number(r, "id")); err != nil {
		fail(w, err)
		return
	}
	s.answerShare(ctx, w, number(r, "id"), who(r))
}

func (s *Server) removeShare(w http.ResponseWriter, r *http.Request) {
	if !s.made(w, r, "shares") {
		return
	}
	s.exec(w, r, `DELETE FROM shares WHERE id = ?`, number(r, "id"))
	if err := s.lightCopies(context.WithoutCancel(r.Context())); err != nil { // none may be needed any more
		log.Printf("copies for links: %v", err)
	}
}

// Copies that play everywhere

func (s *Server) lightPath(i Item) string {
	return filepath.Join(s.Uploads, ".shared", fmt.Sprintf("%d-%d-%x.mp4", i.ID, i.Edit, i.MTime))
}

// lightReady says whether visitors can play this video. Without ffmpeg there are
// no copies, and they get the video itself.
func (s *Server) lightReady(i Item) bool {
	if !s.Clips.Ready() {
		return true
	}
	_, err := os.Stat(s.lightPath(i))
	return err == nil
}

// lights is lightReady for many videos: it looks in the folder once.
func (s *Server) lights() func(Item) bool {
	if !s.Clips.Ready() {
		return func(Item) bool { return true }
	}
	l, _ := os.ReadDir(filepath.Join(s.Uploads, ".shared"))
	have := make(map[string]bool, len(l))
	for _, f := range l {
		have[f.Name()] = true
	}
	return func(i Item) bool { return have[filepath.Base(s.lightPath(i))] }
}

// shared lists the videos that some link shows.
func (s *Server) shared(ctx context.Context) ([]Item, error) {
	return collect(ctx, s.Store.R, scanItem, items+` WHERE f.kind = 2 AND f.gone = 0 AND f.trashed = 0 AND f.locked = 0 AND f.id IN (
		SELECT x.file FROM share_files x JOIN shares s ON s.id = x.share WHERE `+alive+`
		UNION SELECT x.file FROM album_files x JOIN shares s ON s.album = x.album WHERE `+alive+`)`)
}

// lightCopies queues the copies that links need and do not have, ahead of other
// work, and takes those off that no link needs any more.
func (s *Server) lightCopies(ctx context.Context) error {
	l, err := s.shared(ctx)
	if err != nil {
		return err
	}
	var ids []int64
	ready := s.lights()
	for _, i := range l {
		if !ready(i) {
			ids = append(ids, i.ID)
		}
	}
	// Nearly always nothing has changed, and asking first does not write to the disk.
	need, changes := pack(ids), false
	if err := s.Store.R.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE kind = 'share' AND file NOT IN (SELECT value FROM json_each(?1)))
		OR EXISTS (SELECT 1 FROM json_each(?1) WHERE value NOT IN (SELECT file FROM jobs WHERE kind = 'share'))`, need).Scan(&changes); err != nil || !changes {
		return err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM jobs WHERE kind = 'share' AND file NOT IN (SELECT value FROM json_each(?))`, need)
		if err == nil {
			_, err = tx.Exec(`INSERT INTO jobs (kind, file, body, name, low) SELECT 'share', f.id, '{}', coalesce(nullif(f.label, ''), f.name), -1 FROM files f
				WHERE f.id IN (SELECT value FROM json_each(?)) AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.kind = 'share' AND j.file = f.id)`, need)
		}
		return err
	})
	s.dropStopped(ctx)
	return err
}

// tidyLight deletes copies that no link needs any more.
func (s *Server) tidyLight(ctx context.Context) error {
	l, err := s.shared(ctx)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, i := range l {
		keep[filepath.Base(s.lightPath(i))] = true
	}
	dir := filepath.Join(s.Uploads, ".shared")
	have, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, f := range have {
		if fi, err := f.Info(); err == nil && !keep[f.Name()] && time.Since(fi.ModTime()) > time.Hour {
			os.Remove(filepath.Join(dir, f.Name()))
		}
	}
	return err
}
