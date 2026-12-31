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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"storedit/internal/meta"
	"storedit/internal/scan"
	"storedit/internal/store"
)

// The locked album: files that only one person sees, behind a PIN of four digits. It is a
// lock in the app. On the server's disk they are ordinary files.
//
// Private albums are the same without the PIN: an account can have as many as it likes, and what
// is in one has its number in files.private. See private.go.
//
// A locked file has its owner in files.locked. It also has the bit apartFrom in files.hidden,
// so everything that asks for files that are not hidden leaves it out. What looks up a file by
// its number goes through load, which says "not found" to everyone but the owner with the album
// open. Lists of numbers that people send go through only.
//
//	GET    /api/locked         ->  {pin, open}
//	PUT    /api/locked/pin     {old, pin}
//	POST   /api/locked/open    {pin};  DELETE closes it;  PUT says it is still in use
//	GET    /api/locked/files   ->  like /api/library, and /api/locked/details like its details
//	GET    /api/locked/search  ?q=, in the names
//	POST   /api/locked/add     {ids};  also while it is closed
//	POST   /api/locked/remove  {ids}
//	POST   /api/locked/delete  {ids}, for good
//
// Files move to .locked/<owner>/<number> in the uploads folder, so that nothing else that reads
// the media folder shows them. files.back is where they came from. Moving can take long, or wait
// for a file that is in use, so it happens after the answer: see settle.

const (
	apartFrom   = 2               // the bit in files.hidden
	closesAfter = 5 * time.Minute // without use, and the album closes
	freeTries   = 5               // wrong PINs before the first wait
)

const inLocked = `(SELECT id FROM files WHERE locked > 0)`

var isPIN = regexp.MustCompile(`^[0-9]{4}$`)

type locking struct {
	mu    sync.Mutex
	open  map[[32]byte]time.Time // sessions that have it open, and when they last used it
	wrong map[int64]*wrong       // by person: four digits are few, so an address of their own does not help
}

// isOpen says whether whoever asks has their locked album open. Using it keeps it open.
func (s *Server) isOpen(r *http.Request, use bool) bool {
	l, h := &s.locks, thisOne(r)
	l.mu.Lock()
	defer l.mu.Unlock()
	at, ok := l.open[h]
	if ok && time.Since(at) > closesAfter {
		delete(l.open, h)
		ok = false
	}
	if ok && use {
		l.open[h] = time.Now()
	}
	return ok
}

// opened lets through only those who have their album open.
func (s *Server) opened(h http.HandlerFunc) http.HandlerFunc {
	return s.member(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !s.isOpen(r, true) {
			http.Error(w, "The locked album is closed.", http.StatusForbidden)
			return
		}
		h(w, r)
	})
}

// sees says whether whoever asks may see this file now.
func (s *Server) sees(r *http.Request, i Item) bool {
	return i.locked == 0 || i.locked == who(r).ID && (i.private > 0 || s.isOpen(r, true))
}

// only drops the locked files from a list someone sent: all of them, or with inside only
// those they cannot see now.
func (s *Server) only(r *http.Request, ids []int64, inside bool) []int64 {
	no := `locked > 0`
	if inside {
		no = fmt.Sprintf(`locked NOT IN (0, %d)`, who(r).ID)
		if left := s.without(r.Context(), ids, `locked > 0 AND private = 0`); len(left) < len(ids) && !s.isOpen(r, true) {
			ids = left
		}
	}
	return s.without(r.Context(), ids, no)
}

// without drops the files that no holds for from a list.
func (s *Server) without(ctx context.Context, ids []int64, no string) []int64 {
	l, err := collect(ctx, s.Store.R, one[int64], `SELECT id FROM files WHERE locked > 0 AND `+no+` AND id IN (SELECT value FROM json_each(?))`, pack(ids))
	if err != nil {
		log.Printf("locked files: %v", err)
		return nil
	}
	if len(l) == 0 {
		return ids
	}
	drop := make(map[int64]bool, len(l))
	for _, id := range l {
		drop[id] = true
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return drop[id] })
}

// cached tells the browser how to keep an answer. Nothing of a locked file is kept.
func cached(w http.ResponseWriter, how string) {
	if w.Header().Get("Cache-Control") != "no-store" {
		w.Header().Set("Cache-Control", how)
	}
}

func (s *Server) pinOf(ctx context.Context, user int64) (pin string, err error) {
	err = s.Store.R.QueryRowContext(ctx, `SELECT pin FROM users WHERE id = ?`, user).Scan(&pin)
	return
}

const noPIN = problem("Choose a PIN for your locked album first.")

func (s *Server) lockedState(w http.ResponseWriter, r *http.Request) {
	pin, err := s.pinOf(r.Context(), who(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"pin": pin != "", "open": s.isOpen(r, false)})
}

// rightPIN checks a PIN and answers if it is wrong. After a few wrong ones each next try
// takes longer to be allowed, up to an hour.
func (s *Server) rightPIN(w http.ResponseWriter, r *http.Request, pin, saved string) bool {
	l, id, now := &s.locks, who(r).ID, time.Now()
	l.mu.Lock()
	if l.wrong == nil {
		l.wrong = map[int64]*wrong{}
	}
	x := l.wrong[id]
	if x == nil {
		x = &wrong{}
		l.wrong[id] = x
	}
	left := x.until.Sub(now)
	if left <= 0 { // counted before checking, so that many at once do not slip through
		if x.n++; x.n >= freeTries {
			x.until = now.Add(min(time.Minute<<min(x.n-freeTries, 10), time.Hour))
		}
	}
	l.mu.Unlock()
	if left > 0 {
		n := int(left.Minutes()) + 1
		minutes := "minutes"
		if n == 1 {
			minutes = "minute"
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(left.Seconds())+1))
		http.Error(w, fmt.Sprintf("Too many wrong PINs. Wait %d %s.", n, minutes), http.StatusTooManyRequests)
		return false
	}
	checking <- struct{}{}
	ok := matches(pin, saved)
	<-checking
	if !ok {
		http.Error(w, "That PIN is not right.", http.StatusForbidden)
		return false
	}
	l.mu.Lock()
	delete(l.wrong, id)
	l.mu.Unlock()
	return true
}

// setPIN chooses or changes the PIN, and leaves the album open here only.
func (s *Server) setPIN(w http.ResponseWriter, r *http.Request) {
	var in struct{ Old, PIN string }
	if !read(w, r, &in) {
		return
	}
	if !isPIN.MatchString(in.PIN) {
		refuse(w, problem("Use a PIN of 4 digits."))
		return
	}
	id := who(r).ID
	saved, err := s.pinOf(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	if saved != "" && !s.rightPIN(w, r, in.Old, saved) {
		return
	}
	res, err := s.Store.W.ExecContext(r.Context(), `UPDATE users SET pin = ? WHERE id = ? AND pin = ?`, newHash(in.PIN), id, saved)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "The PIN was just changed on another device.", http.StatusConflict)
		return
	}
	all, err := collect(r.Context(), s.Store.R, one[[]byte], `SELECT hash FROM sessions WHERE user = ?`, id)
	if err != nil {
		fail(w, err)
		return
	}
	s.locks.mu.Lock()
	for _, h := range all {
		delete(s.locks.open, [32]byte(h))
	}
	s.locks.mu.Unlock()
	s.openHere(r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) openHere(r *http.Request) {
	l := &s.locks
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open = map[[32]byte]time.Time{}
	}
	for h, at := range l.open {
		if time.Since(at) > closesAfter {
			delete(l.open, h)
		}
	}
	l.open[thisOne(r)] = time.Now()
}

func (s *Server) openLocked(w http.ResponseWriter, r *http.Request) {
	var in struct{ PIN string }
	if !read(w, r, &in) {
		return
	}
	saved, err := s.pinOf(r.Context(), who(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	if saved == "" {
		refuse(w, noPIN)
		return
	}
	if s.rightPIN(w, r, in.PIN, saved) {
		s.openHere(r)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) stayOpen(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) closeLocked(w http.ResponseWriter, r *http.Request) {
	s.locks.mu.Lock()
	delete(s.locks.open, thisOne(r))
	s.locks.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// ofOwner finds what someone sees in one of their private albums, or in their locked album with 0.
func ofOwner(id, album int64) string {
	return fmt.Sprintf(`f.locked = %d AND f.private = %d AND f.gone = 0 AND f.trashed = 0 AND f.hidden = %d AND f.kind < 3`, id, album, apartFrom)
}

// inside is ofOwner for the album in the address, which is the locked one if there is none.
func (s *Server) inside(w http.ResponseWriter, r *http.Request) (string, error) {
	if r.PathValue("id") == "" {
		return ofOwner(who(r).ID, 0), nil
	}
	w.Header().Set("Cache-Control", "no-store")
	id, err := s.privateOf(r.Context(), number(r, "id"), who(r).ID)
	return ofOwner(who(r).ID, id), err
}

func (s *Server) lockedFiles(w http.ResponseWriter, r *http.Request) {
	var b pressed
	in, err := s.inside(w, r)
	if err == nil {
		b, err = s.build(r.Context(), in)
	}
	if err != nil {
		fail(w, err)
		return
	}
	b.send(w, r)
}

func (s *Server) lockedDetails(w http.ResponseWriter, r *http.Request) {
	var b pressed
	in, err := s.inside(w, r)
	if err == nil {
		b, err = s.detailsOf(r.Context(), in)
	}
	if err != nil {
		fail(w, err)
		return
	}
	b.send(w, r)
}

func (s *Server) lockedSearch(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	in, err := s.inside(w, r)
	if err == nil {
		ids, err = s.finding(r.Context(), r.FormValue("q"), `SELECT id, name || char(10) || label || char(10) || note FROM files f WHERE `+in+` AND (name LIKE ?1 ESCAPE '\' OR label LIKE ?1 ESCAPE '\' OR note LIKE ?1 ESCAPE '\')`, in, false)
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, ids)
}

func (s *Server) addLocked(w http.ResponseWriter, r *http.Request) {
	var in struct{ IDs []int64 }
	if !read(w, r, &in) {
		return
	}
	pin, err := s.pinOf(r.Context(), who(r).ID)
	if err == nil && pin == "" {
		err = noPIN
	}
	n := 0
	if err == nil {
		n, err = s.lock(context.WithoutCancel(r.Context()), who(r).ID, 0, s.only(r, in.IDs, true))
	}
	if err != nil {
		refuse(w, err)
		return
	}
	reply(w, map[string]any{"locked": n})
}

// originals adds what files took the place of, which waits in the trash.
const originals = `UNION SELECT r.was FROM replaced r JOIN a ON r.file = a.id`

// lock puts files in someone's locked album, or a private one, with the copies made of them, and
// says how many can be seen there. They are out of links from now on. Albums and tags keep them
// for later. Files that are in another album of theirs go from there to this one.
func (s *Server) lock(ctx context.Context, owner, album int64, ids []int64) (n int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		// It may have been removed meanwhile. The locked album is the safest place then.
		if err := tx.QueryRow(`SELECT coalesce((SELECT id FROM private WHERE id = ? AND owner = ?), 0)`, album, owner).Scan(&album); err != nil {
			return err
		}
		var all, own string
		if err := tx.QueryRow(`SELECT json_group_array(f.id) FROM json_each(?) j JOIN files f ON f.id = j.value WHERE f.locked = ? AND f.private <> ? AND f.gone = 0`, pack(ids), owner, album).Scan(&own); err != nil {
			return err
		}
		if err := s.together(tx, &own, owner); err != nil {
			return err
		}
		if err := tx.QueryRow(`WITH RECURSIVE a (id) AS (
				SELECT f.id FROM json_each(?) j JOIN files f ON f.id = j.value WHERE f.locked = 0 AND `+shown+`
				UNION SELECT f.id FROM files f JOIN a ON f.source = a.id WHERE f.source > 0
				`+originals+`)
			SELECT json_group_array(a.id) FROM a JOIN files f ON f.id = a.id WHERE f.locked = 0`, pack(ids)).Scan(&all); err != nil {
			return err
		}
		// The moving part of a live photo, which imports put beside it.
		if err := tx.QueryRow(`SELECT json_group_array(id) FROM (SELECT value AS id FROM json_each(?1) UNION `+moving+`)`, all).Scan(&all); err != nil {
			return err
		}
		if err := tx.QueryRow(`SELECT count(*) FROM files f WHERE f.id IN (SELECT value FROM json_each(?)) AND `+shown, all).Scan(&n); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE files SET locked = ?, private = ?, hidden = hidden | ?, back = root || '/' || dir WHERE locked = 0 AND id IN (SELECT value FROM json_each(?))`, owner, album, apartFrom, all); err != nil {
			return err
		}
		m := 0
		if err := tx.QueryRow(`WITH moved AS (SELECT value AS id FROM json_each(?)) SELECT count(*) FROM files WHERE id IN (SELECT id FROM moved) AND hidden = ? AND trashed = 0`, own, apartFrom).Scan(&m); err != nil {
			return err
		}
		n += m
		if _, err := tx.Exec(`UPDATE files SET private = ? WHERE id IN (SELECT value FROM json_each(?))`, album, own); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM share_files WHERE file IN (SELECT value FROM json_each(?))`, all)
		return err
	})
	if err != nil {
		return 0, err
	}
	s.afterLocking(ctx)
	return n, nil
}

// moving finds the hidden videos with the names of the photos in ?1.
const moving = `SELECT m.id FROM files p JOIN files m ON m.root = p.root AND m.dir = p.dir AND m.kind = 2 AND m.hidden & 1 AND m.id IN (SELECT file FROM imported)
	AND rtrim(m.name, replace(m.name, '.', '')) = rtrim(p.name, replace(p.name, '.', '')) WHERE p.kind = 1 AND p.id IN (SELECT value FROM json_each(?1))`

// together adds to a list of locked files what belongs to them: what they took the place of, and
// the moving parts of live photos.
func (s *Server) together(tx *sql.Tx, ids *string, owner int64) error {
	// What was locked together came from one folder, whether it has moved yet or not.
	return tx.QueryRow(`WITH RECURSIVE a (id) AS (SELECT value FROM json_each(?1) `+originals+`)
		SELECT json_group_array(id) FROM (SELECT a.id FROM a JOIN files f ON f.id = a.id WHERE f.locked = ?2 UNION
			SELECT m.id FROM files p JOIN files m ON m.locked = p.locked AND m.back = p.back AND m.back <> '' AND m.kind = 2 AND m.hidden & 1
				AND rtrim(m.name, replace(m.name, '.', '')) = rtrim(p.name, replace(p.name, '.', '')) WHERE p.locked = ?2 AND p.kind = 1 AND p.id IN (SELECT id FROM a))`, *ids, owner).Scan(ids)
}

func (s *Server) afterLocking(ctx context.Context) {
	s.changed()
	if err := s.lightCopies(ctx); err != nil {
		log.Printf("copies for links: %v", err)
	}
	s.ring()
	s.going.Go(func() { s.settle(s.life()) })
}

// removeLocked puts files back where everyone sees them. Copies made of them stay locked.
func (s *Server) removeLocked(w http.ResponseWriter, r *http.Request) {
	var in struct{ IDs []int64 }
	if !read(w, r, &in) {
		return
	}
	where, err := s.inside(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	n, ctx := 0, context.WithoutCancel(r.Context())
	if err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		n, err = s.unlock(tx, who(r).ID, where+` AND f.id IN (SELECT value FROM json_each(?))`, pack(in.IDs))
		return
	}); err != nil {
		fail(w, err)
		return
	}
	s.afterLocking(ctx)
	s.soon()
	reply(w, map[string]any{"removed": n})
}

// unlock puts the files of someone that a query finds back in the library, and says how many
// can be seen there.
func (s *Server) unlock(tx *sql.Tx, owner int64, where string, args ...any) (n int, err error) {
	var all string
	if err = tx.QueryRow(`SELECT json_group_array(f.id) FROM files f WHERE `+where, args...).Scan(&all); err != nil {
		return
	}
	if err = s.together(tx, &all, owner); err != nil {
		return
	}
	if _, err = tx.Exec(`UPDATE files SET locked = 0, private = 0, hidden = hidden & ~? WHERE locked = ? AND id IN (SELECT value FROM json_each(?))`, apartFrom, owner, all); err != nil {
		return
	}
	err = tx.QueryRow(`SELECT count(*) FROM files f WHERE f.id IN (SELECT value FROM json_each(?)) AND `+shown, all).Scan(&n)
	return
}

// eraseLocked deletes locked files for good, as they cannot go to the trash that everyone sees.
// Only admins may do that to files from the library, as they were everyone's.
func (s *Server) eraseLocked(w http.ResponseWriter, r *http.Request) {
	var in struct{ IDs []int64 }
	if !read(w, r, &in) {
		return
	}
	u, ctx := who(r), context.WithoutCancel(r.Context())
	where, err := s.inside(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	l, err := collect(ctx, s.Store.R, scanPlace, `WITH RECURSIVE a (id) AS (SELECT f.id FROM json_each(?) j JOIN files f ON f.id = j.value
		WHERE `+where+` AND (? OR f.back = '') `+originals+`)
		SELECT id, root, dir, name FROM files WHERE locked = ? AND id IN (SELECT id FROM a)`, pack(in.IDs), u.Admin, u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	done, removed, err := s.eraseAll(ctx, l)
	if err != nil {
		fail(w, err)
		return
	}
	n := 0
	for _, id := range in.IDs {
		if slices.Contains(done, id) || slices.Contains(removed, id) {
			n++
		}
	}
	reply(w, map[string]any{"deleted": n})
}

func (s *Server) lockedRoot() string { return filepath.Join(s.Uploads, ".locked") }

// keepLocked files something new in someone's locked album, or in a private one. If that was
// removed meanwhile, the locked album is the safest place.
func (s *Server) keepLocked(ctx context.Context, owner, album int64, tmp, name string, info meta.Info) (int64, error) {
	s.making.Lock() // nobody gets a library with it while it is not locked yet
	defer s.making.Unlock()
	id, err := s.keepIn(ctx, s.lockedRoot(), store.Locked, tmp, fmt.Sprintf("%d/new-%s", owner, strings.ToLower(rand.Text()[:12])), name, info)
	if err == nil {
		_, err = s.Store.W.ExecContext(ctx, `UPDATE files SET locked = ?1, private = coalesce((SELECT id FROM private WHERE id = ?2 AND owner = ?1), 0), hidden = ?3 WHERE id = ?4`, owner, album, apartFrom, id)
	}
	return id, err
}

// ownerOf is who locked a file, or 0, and which private album it is in.
func (s *Server) ownerOf(ctx context.Context, id int64) (owner, album int64, err error) {
	err = s.Store.R.QueryRowContext(ctx, `SELECT locked, private FROM files WHERE id = ?`, id).Scan(&owner, &album)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

// settle moves files that were locked into .locked, and those that were taken out back.
func (s *Server) settle(ctx context.Context) {
	s.scanMu.Lock() // a scan would take a file that is moving for one that is gone
	defer s.scanMu.Unlock()
	s.settleAll(ctx)
}

func (s *Server) settleAll(ctx context.Context) {
	s.work.mu.Lock()
	quick, big := s.work.quick.id, s.work.big.id
	s.work.mu.Unlock()
	// A file that something is being made from waits until that is done.
	l, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.id IN (SELECT id FROM files WHERE locked > 0 AND root <> 2 UNION ALL SELECT id FROM files WHERE root = 2 AND locked = 0)
		AND f.gone = 0 AND f.id NOT IN (SELECT file FROM jobs WHERE id IN (?, ?))`, quick, big)
	if err != nil {
		log.Printf("locked files: %v", err)
		return
	}
	for _, i := range l {
		if ctx.Err() != nil {
			return
		}
		if i.locked > 0 && i.Root == store.Media && !s.Live {
			continue // the media folder is never changed
		}
		if err := s.settleOne(ctx, i); err != nil {
			log.Printf("moving file %d for the locked album: %v", i.ID, err)
		}
	}
}

func (s *Server) settleOne(ctx context.Context, i Item) error {
	from := s.path(i)
	base, root, dir, back := s.lockedRoot(), store.Locked, fmt.Sprintf("%d/%d", i.locked, i.ID), ""
	if i.locked == 0 {
		if err := s.Store.R.QueryRowContext(ctx, `SELECT back FROM files WHERE id = ?`, i.ID).Scan(&back); err != nil {
			return err
		}
		place, was, ok := strings.Cut(back, "/")
		switch {
		case ok && place == strconv.Itoa(store.Media) && s.Live:
			base, root, dir = s.Root, store.Media, was
		case ok && place == strconv.Itoa(store.Uploads):
			base, root, dir = s.Uploads, store.Uploads, was
		default:
			base, root = s.home(ctx)
			dir = s.folder(ctx, "", time.Unix(i.Taken, 0))
		}
	}
	if _, err := os.Stat(from); err != nil {
		return err
	}
	if root == store.Media { // its drive may not be connected
		if _, err := os.Stat(base); err != nil {
			return err
		}
	}
	folder := filepath.Join(base, filepath.FromSlash(dir))
	name := i.disk
	if root == store.Locked { // a folder for each file, so a try that was cut off is written over
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(folder, name), os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		f.Close()
	} else {
		var err error
		if name, err = claim(folder, name); err != nil {
			return err
		}
	}
	to := filepath.Join(folder, name)
	if err := move(from, to); err != nil {
		os.Remove(to)
		return err
	}
	fi, err := os.Stat(to)
	if err == nil {
		err = scan.Free(ctx, s.Store, root, dir, name)
	}
	if err == nil {
		// Someone may have changed their mind meanwhile. Then the next round moves it back.
		_, err = s.Store.W.ExecContext(ctx, `UPDATE files SET root = ?1, dir = ?2, label = CASE WHEN label = '' AND name <> ?3 THEN name ELSE label END, name = ?3, mtime = ?4,
			back = CASE WHEN ?1 = 2 THEN back ELSE '' END WHERE id = ?5`, root, dir, name, fi.ModTime().UnixNano(), i.ID)
	}
	if err != nil {
		return errors.Join(err, os.Rename(to, from))
	}
	if i.Root == store.Locked {
		os.Remove(filepath.Dir(from)) // empty now
	}
	s.changed(i.ID)
	return nil
}

// adopt finds locked files that the index has somewhere else, as it does after going back to
// an older copy of the database.
func (s *Server) adopt(ctx context.Context) {
	people, err := os.ReadDir(s.lockedRoot())
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("locked files: %v", err)
		}
		return
	}
	dirs, err := collect(ctx, s.Store.R, one[string], `SELECT dir FROM files WHERE root = 2`)
	if err != nil {
		log.Printf("locked files: %v", err)
		return
	}
	known, strays := map[string]bool{}, 0
	for _, d := range dirs {
		known[d] = true
	}
	for _, p := range people {
		owner, err := strconv.ParseInt(p.Name(), 10, 64)
		if err != nil {
			continue
		}
		l, _ := os.ReadDir(filepath.Join(s.lockedRoot(), p.Name()))
		for _, d := range l {
			dir := p.Name() + "/" + d.Name()
			in := filepath.Join(s.lockedRoot(), p.Name(), d.Name())
			if known[dir] || os.Remove(in) == nil { // an empty one is only left over
				continue
			}
			files, _ := os.ReadDir(in)
			id, _ := strconv.ParseInt(d.Name(), 10, 64)
			i, err := s.findItem(ctx, id)
			if err != nil || i.ID != id || len(files) != 1 || i.Root == store.Locked || there(s.path(i)) {
				strays += len(files)
				continue
			}
			fi, err := files[0].Info()
			if err != nil || fi.Size() != i.Size {
				strays++
				continue
			}
			if _, err := s.Store.W.ExecContext(ctx, `UPDATE files SET back = root || '/' || dir, root = 2, dir = ?, name = ?, mtime = ?, gone = 0, locked = ?, hidden = hidden | ? WHERE id = ?`,
				dir, files[0].Name(), fi.ModTime().UnixNano(), owner, apartFrom, id); err != nil {
				log.Printf("locked file %d: %v", id, err)
			}
			s.changed()
		}
	}
	if strays > 0 {
		log.Printf("%d files in %s are not in the index. They were locked after the copy of the database that is used now was made", strays, s.lockedRoot())
	}
}

// ResetPIN takes the PIN off someone's locked album. They choose another when they open it.
func ResetPIN(ctx context.Context, st *store.Store, name string) error {
	res, err := st.W.ExecContext(ctx, `UPDATE users SET pin = '' WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("there is no account called %q", name)
	}
	return nil
}
