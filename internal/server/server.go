// Package server is the HTTP side: the app, accounts, the index, originals with
// range support, thumbnails, uploads, albums and saved projects.
package server

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"storedit/internal/clip"
	"storedit/internal/meta"
	"storedit/internal/scan"
	"storedit/internal/store"
	"storedit/internal/thumb"
)

type Server struct {
	Store   *store.Store
	Thumbs  *thumb.Maker
	Root    string // media folder, changed only in live mode
	Uploads string // Storedit's own folder: uploads in sandboxed mode, and its working files
	Backup  string // a folder on another disk for the library backup, or empty: see mirror.go
	// Live lets Storedit change the media folder: deleting and renaming change the
	// files there, and new files are put there. Otherwise it is sandboxed and only reads it.
	Live     bool
	ReadOnly bool // live mode was asked for, but the media folder cannot be written to
	Web      fs.FS
	Clips    clip.Tool
	URLs     []string        // public addresses from ParseURLs
	Life     context.Context // ends when Storedit does; nil in tests

	going   sync.WaitGroup // requests, and what goes on after them
	mu      sync.RWMutex
	library pressed // rebuilt after each scan
	last    scan.Result
	checked time.Time // when that was
	scanMu  sync.Mutex
	busy    atomic.Bool
	found   atomic.Int64 // files seen by the scan now running
	stale   atomic.Bool  // the library changed since it was last put together. Set by changed
	making  sync.Mutex
	filling atomic.Bool

	auth       auth
	work       worker
	waves      sync.Mutex
	motions    sync.Mutex
	cutouts    fetching
	receiving  sync.Map // uploads with a piece on its way
	immich     importing
	mirror     mirroring
	twins      duplicates
	working    working
	trying     sync.Mutex // one trial of compression at a time
	finishing  sync.Mutex // one edit is finalized at a time
	learning   learning
	copying    copying
	zips       zips
	rest       resting
	locks      locking
	challenges challenges
	live       living
	zoning     sync.Mutex // dates move to another time zone

	allDetails kept[pressed]
	allTrash   kept[pressed]
	allTags    kept[[]tagged] // the automatic ones
	allShares  kept[[]share]
}

// Library is column-shaped: one array per field. For 50,000 files that is
// several times smaller and faster to parse than an array of objects.
type Library struct {
	ID    []int64  `json:"id"`
	Taken []int64  `json:"t"` // unix seconds, newest first
	Ratio []int    `json:"r"` // width / height * 1000
	Kind  []uint8  `json:"k"` // 1 photo, 2 video
	Dur   []int64  `json:"d"` // tenths of a second
	Dir   []int    `json:"f"` // index into Dirs
	Ver   []int64  `json:"v"` // changes when the file does
	Dirs  []string `json:"dirs"`
}

func (s *Server) Rescan(ctx context.Context) error {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	s.busy.Store(true)
	defer s.busy.Store(false)
	s.found.Store(0)
	s.tidy(ctx)
	s.expire(ctx)
	s.adopt(ctx)
	s.settleAll(ctx)
	var res scan.Result
	var failed error
	for place, root := range []string{store.Media: s.Root, store.Uploads: s.Uploads} {
		if _, err := os.Stat(root); place == store.Uploads && errors.Is(err, fs.ErrNotExist) {
			continue // nothing uploaded yet
		}
		r, err := scan.Run(ctx, s.Store, place, root, &s.found)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && !errors.Is(err, scan.ErrEmpty) { // the other folder may be fine
			failed = errors.Join(failed, fmt.Errorf("%s: %w", root, err))
			continue
		}
		if err != nil {
			log.Printf("scan of %s: %v", root, err)
		}
		res.Files, res.Added, res.Changed, res.Moved = res.Files+r.Files, res.Added+r.Added, res.Changed+r.Changed, res.Moved+r.Moved
		res.Removed, res.Unreadable, res.Took = res.Removed+r.Removed, res.Unreadable+r.Unreadable, res.Took+r.Took
	}
	s.tidyStudio()
	if err := errors.Join(s.tidyEdited(ctx), s.tidyLight(ctx)); err != nil {
		log.Printf("edited videos: %v", err)
	}
	s.ring()
	s.mu.Lock()
	if failed == nil {
		s.last, s.checked = res, time.Now()
	}
	s.mu.Unlock()
	was := s.tag()
	err := s.Reload(ctx)
	if s.tag() != was { // the scan found something
		s.live.tell()
	}
	return errors.Join(failed, err)
}

// Prepare makes missing thumbnails and looks for duplicates in the background.
func (s *Server) Prepare(ctx context.Context) {
	if !s.filling.CompareAndSwap(false, true) {
		return
	}
	defer s.filling.Store(false)
	all, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.gone = 0 AND f.kind < 3 AND f.hidden = 0 ORDER BY f.taken DESC, f.id DESC`)
	if err != nil {
		log.Printf("thumbnails: %v", err)
		return
	}
	l := make([]thumb.Source, len(all))
	for n, i := range all {
		l[n] = s.source(i)
	}
	s.learn(ctx)
	s.seek(ctx, false) // the same files need no thumbnails, so they show at once
	start := time.Now()
	if n := s.Thumbs.Fill(ctx, l); n > 0 {
		log.Printf("made %d thumbnails in %v", n, time.Since(start).Round(time.Second))
	}
	s.seek(ctx, true) // from the thumbnails
}

func (s *Server) tag() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.library.etag
}

// Reload puts the library together again for the next visitor.
func (s *Server) Reload(ctx context.Context) error {
	s.making.Lock()
	defer s.making.Unlock()
	s.stale.Store(false)
	b, err := s.build(ctx, shown)
	if err != nil {
		s.stale.Store(true)
		return err
	}
	s.mu.Lock()
	s.library = b
	s.mu.Unlock()
	return nil
}

func (s *Server) build(ctx context.Context, which string) (out pressed, err error) {
	rows, err := s.Store.R.QueryContext(ctx, `SELECT f.id, f.root, f.taken, coalesce(e.w, f.w), coalesce(e.h, f.h), f.kind,
		coalesce(nullif(e.dur, 0), f.dur), CASE WHEN f.locked > 0 THEN '' ELSE f.dir END, f.mtime, f.edit, f.locked FROM files f LEFT JOIN edits e ON e.id = f.edit WHERE `+which+` ORDER BY f.taken DESC, f.id DESC`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	l := Library{ID: []int64{}, Taken: []int64{}, Ratio: []int{}, Kind: []uint8{}, Dur: []int64{}, Dir: []int{}, Ver: []int64{}, Dirs: []string{}}
	seen := map[string]int{}
	for rows.Next() {
		var id, taken, dur, mtime, edit, locked int64
		var w, h, root int
		var kind uint8
		var dir string
		if err := rows.Scan(&id, &root, &taken, &w, &h, &kind, &dur, &dir, &mtime, &edit, &locked); err != nil {
			return out, err
		}
		if locked == 0 {
			dir = shownDir(root, dir)
		}
		ratio := 1500
		if w > 0 && h > 0 {
			ratio = min(max(w*1000/h, 300), 4000)
		}
		d, ok := seen[dir]
		if !ok {
			d = len(l.Dirs)
			seen[dir] = d
			l.Dirs = append(l.Dirs, dir)
		}
		l.ID, l.Taken, l.Ratio = append(l.ID, id), append(l.Taken, taken), append(l.Ratio, ratio)
		l.Kind, l.Dur, l.Dir = append(l.Kind, kind), append(l.Dur, dur/100), append(l.Dir, d)
		l.Ver = append(l.Ver, stamp(mtime, edit))
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	// uint8 slices would become base64, so widen Kind on the way out.
	kinds := make([]int, len(l.Kind))
	for i, k := range l.Kind {
		kinds[i] = int(k)
	}
	return press(struct {
		Library
		Kind []int `json:"k"`
	}{l, kinds})
}

// shownDir puts uploads under a folder of their own.
func shownDir(root int, dir string) string {
	if root == store.Locked { // only just taken out
		return "Uploads"
	}
	if root == store.Uploads {
		return strings.TrimSuffix("Uploads/"+dir, "/")
	}
	return dir
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// Everything under /api needs a signed-in person, except these six.
	mux.HandleFunc("GET /api/session", s.session)
	mux.HandleFunc("POST /api/session", s.login)
	mux.HandleFunc("DELETE /api/session", s.logout)
	mux.HandleFunc("POST /api/setup", s.setup)
	mux.HandleFunc("POST /api/passkey/start", s.passkeyStart)
	mux.HandleFunc("POST /api/passkey", s.passkeyIn)
	for path, h := range s.routes() {
		mux.HandleFunc(path, h)
	}
	s.public(mux)
	// Sharing to Storedit from a phone's gallery is taken by the page's service
	// worker. Before that worker is running, the files cannot be kept: go to the app.
	mux.HandleFunc("POST /share", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusSeeOther) })
	mux.Handle("GET /", s.site())
	// Other sites open in the same browser must not be able to write here.
	guard := http.NewCrossOriginProtection()
	for _, u := range s.URLs { // a proxy may hide the address the browser used
		if err := guard.AddTrustedOrigin(u); err != nil {
			log.Printf("public address %s: %v", u, err)
		}
	}
	all := guard.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.going.Add(1)
		defer s.going.Done()
		all.ServeHTTP(w, r)
	})
}

// life is for work that goes on after the request that started it.
func (s *Server) life() context.Context {
	if s.Life == nil {
		return context.Background()
	}
	return s.Life
}

// Settle waits for what is still going on once Life has ended and nobody can ask for
// anything new, so that the database closes after it. It gives up after a while.
func (s *Server) Settle(most time.Duration) bool {
	d := &s.twins
	d.mu.Lock()
	if d.timer != nil {
		d.timer.Stop()
	}
	d.mu.Unlock()
	done := make(chan struct{})
	go func() { s.going.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(most):
		return false
	}
}

// routes lists every address that needs a signed-in person.
func (s *Server) routes() map[string]http.HandlerFunc {
	m, a := s.member, s.admin
	return map[string]http.HandlerFunc{
		"GET /api/live":             m(s.listen),
		"GET /api/library":          m(s.getLibrary),
		"GET /api/trash":            m(s.getTrash),
		"GET /api/library/details":  m(s.details),
		"GET /api/search":           m(s.search),
		"GET /api/status":           m(s.status),
		"GET /api/storage":          m(s.storage),
		"POST /api/scan":            m(s.rescan),
		"GET /api/items/{id}":       m(s.item),
		"GET /api/items/{id}/facts": m(s.facts),
		"GET /api/thumb/{id}":       m(s.thumb),
		"GET /api/preview/{id}":     m(s.preview),
		"GET /api/file/{id}":        m(s.file),
		"GET /api/motion/{id}":      m(s.motion),

		"POST /api/items/{id}/edits": m(s.saveEdit),
		"POST /api/items/{id}/copy":  m(s.saveCopy),
		"POST /api/items/{id}/final": a(s.finalize),
		"POST /api/items/{id}/frame": m(s.saveFrame),
		"GET /api/items/{id}/key":    m(s.keyframe),
		"GET /api/items/{id}/light":  m(s.lighter),
		"POST /api/items/{id}/light": m(s.lighter),
		"GET /api/items/{id}/strip":  m(s.filmstrip),
		"GET /api/items/{id}/sheet":  m(s.sheet),
		"POST /api/edits":            m(s.chooseEdits),
		"POST /api/edits/paste":      m(s.pasteEdits),
		"POST /api/join":             m(s.join),
		"PATCH /api/items/{id}":      m(s.renameFile),
		"PUT /api/items/{id}/note":   m(s.putNote),
		"POST /api/convert":          m(s.convert),
		"POST /api/compress/{id}":    a(s.tryCompress),
		"POST /api/compress":         a(s.compress),
		"GET /api/jobs":              m(s.listJobs),
		"DELETE /api/jobs/{id}":      m(s.dropJob),
		"DELETE /api/jobs":           a(s.dropJobs),
		"PUT /api/jobs/pause":        m(s.setPause),
		"GET /api/rules":             m(s.listRules),
		"POST /api/rules":            a(s.addRule),
		"DELETE /api/rules/{id}":     a(s.removeRule),

		"GET /api/shares":         m(s.listShares),
		"GET /api/shares/{id}":    m(s.oneShare),
		"POST /api/shares":        m(s.addShare),
		"PATCH /api/shares/{id}":  m(s.changeShare),
		"DELETE /api/shares/{id}": m(s.removeShare),

		"GET /api/inlets":         m(s.listInlets),
		"POST /api/inlets":        m(s.addInlet),
		"PATCH /api/inlets/{id}":  m(s.changeInlet),
		"DELETE /api/inlets/{id}": m(s.removeInlet),

		"GET /api/locked":         m(s.lockedState),
		"PUT /api/locked/pin":     m(s.setPIN),
		"POST /api/locked/open":   m(s.openLocked),
		"PUT /api/locked/open":    s.opened(s.stayOpen),
		"DELETE /api/locked/open": m(s.closeLocked),
		"GET /api/locked/files":   s.opened(s.lockedFiles),
		"GET /api/locked/details": s.opened(s.lockedDetails),
		"GET /api/locked/search":  s.opened(s.lockedSearch),
		"POST /api/locked/add":    m(s.addLocked),
		"POST /api/locked/remove": s.opened(s.removeLocked),
		"POST /api/locked/delete": s.opened(s.eraseLocked),

		"GET /api/private":              m(s.privateAlbums),
		"POST /api/private":             m(s.putPrivate),
		"PATCH /api/private/{id}":       m(s.renamePrivate),
		"DELETE /api/private/{id}":      m(s.removePrivate),
		"GET /api/private/{id}/files":   m(s.lockedFiles),
		"GET /api/private/{id}/details": m(s.lockedDetails),
		"GET /api/private/{id}/search":  m(s.lockedSearch),
		"POST /api/private/{id}/remove": m(s.removeLocked),
		"POST /api/private/{id}/delete": m(s.eraseLocked),

		"POST /api/uploads":        m(s.startUpload),
		"POST /api/uploads/have":   m(s.haveUploads),
		"PATCH /api/uploads/{id}":  m(s.sendUpload),
		"DELETE /api/uploads/{id}": m(s.cancelUpload),

		"GET /api/favourites":             m(s.favourites),
		"POST /api/favourites/add":        m(s.favourite(true)),
		"POST /api/favourites/remove":     m(s.favourite(false)),
		"GET /api/albums":                 m(s.albums),
		"POST /api/albums":                m(s.putAlbum),
		"PATCH /api/albums/{id}":          m(s.rename("albums")),
		"DELETE /api/albums/{id}":         m(s.remove("albums")),
		"GET /api/albums/{id}/files":      m(s.albumFiles),
		"POST /api/albums/{id}/remove":    m(s.take(`DELETE FROM album_files WHERE album = ? AND file IN (SELECT value FROM json_each(?))`)),
		"GET /api/tags":                   m(s.tags),
		"POST /api/tags":                  m(s.putTag),
		"PATCH /api/tags/{id}":            m(s.rename("tags")),
		"DELETE /api/tags/{id}":           m(s.remove("tags")),
		"GET /api/tags/{id}/files":        m(s.tagFiles),
		"POST /api/tags/{id}/remove":      m(s.take(`DELETE FROM tag_files WHERE tag = ? AND file IN (SELECT value FROM json_each(?))`)),
		"GET /api/automatic":              m(s.listAutomatic),
		"PUT /api/automatic":              a(s.setAutomatic),
		"GET /api/automatic/{name}/files": m(s.automaticFiles),
		"POST /api/zip":                   m(s.startZip),
		"GET /api/zip/{token}":            m(s.sendZip),
		"POST /api/dates":                 m(s.setDates),
		"PUT /api/dates":                  m(s.putDatesBack),
		"POST /api/trash":                 m(s.trash(true)),
		"POST /api/trash/restore":         m(s.trash(false)),
		"POST /api/trash/delete":          a(s.erase),

		"GET /api/duplicates":           m(s.listDuplicates),
		"POST /api/duplicates/keep":     m(s.keepOne),
		"POST /api/duplicates/apart":    m(s.apart(true)),
		"POST /api/duplicates/together": m(s.apart(false)),

		"GET /api/projects":         m(s.projects),
		"GET /api/projects/{id}":    m(s.project),
		"PUT /api/projects/{id}":    m(s.saveProject),
		"DELETE /api/projects/{id}": m(s.removeProject),

		"GET /api/studio/sounds":    m(s.sounds),
		"GET /api/studio/media":     m(s.studioMedia),
		"GET /api/studio/file/{id}": m(s.studioFile),
		"GET /api/studio/wave/{id}": m(s.wave),
		"POST /api/studio/export":   m(s.makeProject),
		"POST /api/studio/picture":  m(s.savePicture),
		"GET /api/cutout":           m(s.cutout),
		"POST /api/cutout":          m(s.cutout),
		"GET /api/cutout/model":     m(s.cutoutModel),

		"PUT /api/password":             m(s.changePassword),
		"GET /api/passkeys":             m(s.listPasskeys),
		"POST /api/passkeys/start":      m(s.newPasskey),
		"POST /api/passkeys":            m(s.addPasskey),
		"DELETE /api/passkeys/{id}":     m(s.removePasskey),
		"GET /api/devices":              m(s.listDevices),
		"DELETE /api/devices":           m(s.removeDevice),
		"DELETE /api/devices/{id}":      m(s.removeDevice),
		"GET /api/import/immich":        a(s.importStatus),
		"POST /api/import/immich":       a(s.startImport),
		"DELETE /api/import/immich":     a(s.stopImport),
		"PUT /api/layout":               a(s.setLayout),
		"PUT /api/zone":                 a(s.setZone),
		"PUT /api/save-to":              a(s.setSaveTo),
		"GET /api/copies":               a(s.listCopies),
		"POST /api/copies":              a(s.makeCopy),
		"GET /api/copies/{name}":        a(s.sendCopy),
		"GET /api/mirror":               a(s.mirrorStatus),
		"PUT /api/mirror":               a(s.setMirror),
		"POST /api/mirror":              a(s.startMirror),
		"DELETE /api/mirror":            a(s.stopMirror),
		"PUT /api/mirror/cloud":         a(s.setMirrorCloud),
		"DELETE /api/mirror/cloud":      a(s.dropMirrorCloud),
		"GET /api/people":               a(s.listPeople),
		"POST /api/people":              a(s.addPerson),
		"PATCH /api/people/{id}":        a(s.changePerson),
		"DELETE /api/people/{id}":       a(s.removePerson),
		"PUT /api/people/{id}/password": a(s.resetPerson),
	}
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	ctx := s.life() // closing the page should not stop it halfway
	if err := s.Rescan(ctx); err != nil {
		fail(w, err)
		return
	}
	s.going.Go(func() { s.Prepare(ctx) })
	s.status(w, r)
}

// The player turns sounds that browsers do not know into ones they do, with
// WebAssembly in a worker of its own.
const sitePolicy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self' blob:; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; " +
	"object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

// site serves the app.
func (s *Server) site() http.Handler {
	app := http.FileServerFS(s.Web)
	return assets(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", sitePolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		if !s.smaller(w, r) {
			app.ServeHTTP(w, r)
		}
	}))
}

var texts = map[string]string{".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".html": "text/html; charset=utf-8",
	".svg": "image/svg+xml", ".webmanifest": "application/manifest+json", ".wasm": "application/wasm"}

// smaller sends a file of the app the way the build compressed it, if it did and the browser can read that.
func (s *Server) smaller(w http.ResponseWriter, r *http.Request) bool {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	kind := texts[path.Ext(name)]
	if kind == "" || !fs.ValidPath(name) {
		return false
	}
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Range") != "" {
		return false
	}
	b, err := fs.ReadFile(s.Web, name+".gz")
	if err != nil {
		return false
	}
	h.Set("Content-Type", kind)
	h.Set("Content-Encoding", "gzip")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method != http.MethodHead {
		w.Write(b)
	}
	return true
}

func assets(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "assets/") { // file names there carry a hash
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		h.ServeHTTP(w, r)
	})
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	log.Print(err)
	http.Error(w, "something went wrong; the server log has details", http.StatusInternalServerError)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func (s *Server) getTrash(w http.ResponseWriter, r *http.Request) {
	b, err := s.allTrash.get(r.Context(), s.Store, func(ctx context.Context) (pressed, error) {
		return s.build(ctx, `f.gone = 0 AND f.trashed > 0 AND f.hidden = 0`)
	})
	if err != nil {
		fail(w, err)
		return
	}
	b.send(w, r)
}

func (s *Server) getLibrary(w http.ResponseWriter, r *http.Request) {
	if s.stale.Load() {
		if err := s.Reload(context.WithoutCancel(r.Context())); err != nil {
			fail(w, err)
			return
		}
	}
	s.mu.RLock()
	b := s.library
	s.mu.RUnlock()
	b.send(w, r)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	layout, saveTo := "month", "data"
	s.Store.R.QueryRowContext(r.Context(), `SELECT value FROM settings WHERE name = 'layout'`).Scan(&layout)
	if s.Live {
		saveTo = s.saveTo(r.Context())
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	checked := int64(0)
	if !s.checked.IsZero() {
		checked = s.checked.Unix()
	}
	reply(w, map[string]any{"layout": layout, "zone": s.zoneName(r.Context()), "checked": checked, "files": s.last.Files, "added": s.last.Added, "changed": s.last.Changed, "removed": s.last.Removed,
		"unreadable": s.last.Unreadable, "ms": s.last.Took.Milliseconds(), "scanning": s.busy.Load(), "found": s.found.Load(),
		"convert": s.Clips.Ready(), "encoder": s.Clips.Engine().String(), "cards": s.Clips.Engine().Makes(), "paced": s.Clips.Engine().Paced(), "public": len(s.URLs) > 0,
		"mode": map[bool]string{false: "sandboxed", true: "live"}[s.Live], "readOnly": s.ReadOnly, "saveTo": saveTo})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	ids, err := s.matching(r, `SELECT id, name || char(10) || label || char(10) || dir || char(10) || note FROM files
		WHERE locked = 0 AND (name LIKE ?1 ESCAPE '\' OR label LIKE ?1 ESCAPE '\' OR dir LIKE ?1 ESCAPE '\' OR note LIKE ?1 ESCAPE '\')
		UNION ALL SELECT x.file, t.name FROM tags t JOIN tag_files x ON x.tag = t.id WHERE t.name LIKE ?1 ESCAPE '\' AND x.file NOT IN `+inLocked)
	if err != nil {
		fail(w, err)
		return
	}
	auto, err := s.withAutomatic(r.Context(), strings.TrimSpace(r.FormValue("q")))
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, append(ids, auto...))
}

// matching gives the files with q in the text that a query has for them. The query has ?1 for it.
func (s *Server) matching(r *http.Request, query string) ([]int64, error) {
	// The database knows å and Å only as two different letters. It takes any letter in
	// the place of one like that, and what it finds is looked at again below.
	want, plain := strings.ToLower(strings.TrimSpace(r.FormValue("q"))), true
	like := []byte("%")
	for _, c := range want {
		switch {
		case c >= utf8.RuneSelf:
			like, plain = append(like, '_'), false
		case c == '\\' || c == '%' || c == '_':
			like = append(like, '\\', byte(c))
		default:
			like = append(like, byte(c))
		}
	}
	rows, err := s.Store.R.QueryContext(r.Context(), query, string(append(like, '%')))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids, seen := []int64{}, map[int64]bool{}
	for rows.Next() {
		var id int64
		var text sql.RawBytes
		if err := rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		if !seen[id] && (plain || strings.Contains(strings.ToLower(string(text)), want)) {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

type Item struct {
	ID     int64     `json:"id"`
	Root   int       `json:"-"`
	Dir    string    `json:"dir"`
	Name   string    `json:"name"` // as shown
	disk   string    // as the file is called
	Size   int64     `json:"size"`
	MTime  int64     `json:"-"`
	Kind   meta.Kind `json:"kind"`
	W      int       `json:"w"`
	H      int       `json:"h"`
	Orient int       `json:"-"`
	Dur    int64     `json:"durationMs"`
	Taken  int64     `json:"taken"`
	Type   string    `json:"type"`

	// The edit that is shown. W, H and Dur above are the original's.
	Edit      int64  `json:"edit"`
	body, ext string // what the edit is, and the kind of file a made video is
	ew, eh    int
	edur      int64
	locked    int64 // whose locked or private album it is in, or 0
	private   int64 // which private album, or 0 for the locked one
}

var types = map[string]string{".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".mkv": "video/x-matroska", ".webm": "video/webm",
	".heic": "image/heic", ".heif": "image/heif", ".hif": "image/heif",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".wav": "audio/wav", ".flac": "audio/flac", ".ogg": "audio/ogg", ".opus": "audio/ogg"}

const items = `SELECT f.id, f.root, f.dir, f.name, coalesce(nullif(f.label, ''), f.name), f.size, f.mtime, f.kind, f.w, f.h, f.orient, f.dur, f.taken, f.edit,
	coalesce(e.body, ''), coalesce(e.ext, ''), coalesce(e.w, 0), coalesce(e.h, 0), coalesce(e.dur, 0), f.locked, f.private FROM files f LEFT JOIN edits e ON e.id = f.edit`

func scanItem(rows *sql.Rows) (i Item, err error) {
	err = rows.Scan(&i.ID, &i.Root, &i.Dir, &i.disk, &i.Name, &i.Size, &i.MTime, &i.Kind, &i.W, &i.H, &i.Orient, &i.Dur, &i.Taken, &i.Edit, &i.body, &i.ext, &i.ew, &i.eh, &i.edur, &i.locked, &i.private)
	i.Type = typeOf(filepath.Ext(i.Name))
	return
}

func typeOf(ext string) string {
	ext = strings.ToLower(ext)
	if t := cmp.Or(types[ext], meta.RAWType(ext)); t != "" {
		return t
	}
	return mime.TypeByExtension(ext)
}

// load finds the file in the address. A locked one is not there for anyone who cannot see it,
// and browsers are told not to keep anything of it.
func (s *Server) load(w http.ResponseWriter, r *http.Request) (Item, error) {
	i, err := s.findItem(r.Context(), number(r, "id"))
	if err == nil && !s.sees(r, i) {
		return Item{}, sql.ErrNoRows
	}
	if i.locked > 0 {
		w.Header().Set("Cache-Control", "no-store")
	}
	if r.URL.Query().Has("original") {
		i.Edit = 0
	}
	return i, err
}

// home is where new files go: Storedit's own folder, or the media folder when it
// is live and an admin chose it.
func (s *Server) home(ctx context.Context) (string, int) {
	if s.Live && s.saveTo(ctx) == "media" {
		return s.Root, store.Media
	}
	return s.Uploads, store.Uploads
}

func (s *Server) homeDir(ctx context.Context) string { d, _ := s.home(ctx); return d }

// saveTo is the folder an admin chose for new files: data (the first choice) or media.
func (s *Server) saveTo(ctx context.Context) string {
	v := "data"
	s.Store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = 'saveTo'`).Scan(&v)
	return v
}

func (s *Server) setSaveTo(w http.ResponseWriter, r *http.Request) {
	var in struct{ SaveTo string }
	if !read(w, r, &in) {
		return
	}
	if in.SaveTo != "data" && in.SaveTo != "media" {
		refuse(w, problem("Pick data or media."))
		return
	}
	if in.SaveTo == "media" && !s.Live {
		refuse(w, problem("New files can go in the media folder only in live mode."))
		return
	}
	s.exec(w, r, `INSERT INTO settings (name, value) VALUES ('saveTo', ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value`, in.SaveTo)
}

func (s *Server) path(i Item) string {
	root := s.Root
	switch i.Root {
	case store.Uploads:
		root = s.Uploads
	case store.Locked:
		root = s.lockedRoot()
	}
	return filepath.Join(root, filepath.FromSlash(i.Dir), i.disk)
}

func (s *Server) item(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	out := struct {
		Item
		Favourite bool            `json:"favourite"`
		Uploaded  bool            `json:"uploaded"`
		Albums    []group         `json:"albums"`
		Tags      []group         `json:"tags"`
		Automatic []string        `json:"automatic"`
		Editable  bool            `json:"editable"`
		Recipe    json.RawMessage `json:"recipe"`  // the edit that is shown
		History   []version       `json:"history"` // newest first
		Original  map[string]any  `json:"original"`
		Source    *related        `json:"source"` // what this was made from
		Copies    []related       `json:"copies"`
		Until     int64           `json:"until"` // when it leaves the trash by itself, or 0
		Dated     bool            `json:"dated"` // whether someone set its date
		Note      string          `json:"note"`  // its description: see note.go
		Locked    bool            `json:"locked"`
	}{Item: i, Uploaded: i.Root != store.Media, Locked: i.locked > 0, Editable: s.canEdit(i), Recipe: json.RawMessage("{}"), Automatic: []string{},
		Original: map[string]any{"w": i.W, "h": i.H, "durationMs": i.Dur}}
	if i.Edit > 0 { // describe what people see, and what /api/file sends
		out.Recipe, out.W, out.H = json.RawMessage(i.body), i.ew, i.eh
		if out.Type = typeOf(i.ext); i.Kind == meta.Video {
			out.Dur = i.edur
		} else {
			out.Type = typeOf(s.source(i).Full().Ext())
		}
	}
	out.Dir = shownDir(i.Root, i.Dir)
	if i.locked > 0 {
		out.Dir = "Locked album"
	}
	db, ctx := s.Store.R, r.Context()
	if i.private > 0 {
		db.QueryRowContext(ctx, `SELECT name FROM private WHERE id = ?`, i.private).Scan(&out.Dir)
	}
	if err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM favourites WHERE user = ? AND file = ?)`, who(r).ID, i.ID).Scan(&out.Favourite); err == nil {
		out.Albums, err = collect(ctx, db, scanGroup, `SELECT a.id, a.name, 0 FROM album_files x JOIN albums a ON a.id = x.album WHERE x.file = ? ORDER BY a.name`, i.ID)
	}
	if err == nil {
		err = db.QueryRowContext(ctx, `SELECT CASE WHEN trashed > 0 AND id IN (SELECT was FROM replaced) THEN until ELSE 0 END, own IS NOT NULL, note FROM files WHERE id = ?`, i.ID).Scan(&out.Until, &out.Dated, &out.Note)
	}
	if err == nil {
		out.Tags, err = collect(ctx, db, scanGroup, `SELECT t.id, t.name, 0 FROM tag_files x JOIN tags t ON t.id = x.tag WHERE x.file = ? ORDER BY t.name`, i.ID)
	}
	if err == nil {
		var l []tagged
		l, err = s.automatics(ctx, `f.id = ?`, i.ID)
		for n, name := range automatic {
			if len(l) > 0 && l[0].tags>>n&1 == 1 {
				out.Automatic = append(out.Automatic, name)
			}
		}
	}
	if err == nil {
		out.History, err = collect(ctx, db, scanVersion, `SELECT id, by, made, body FROM edits WHERE file = ? ORDER BY id DESC`, i.ID)
	}
	if err == nil {
		out.Copies, err = collect(ctx, db, scanRelated, relatives+` WHERE source = ? AND gone = 0 AND trashed = 0 AND locked IN (0, ?) ORDER BY id`, i.ID, i.locked)
	}
	if err == nil {
		var from []related
		if from, err = collect(ctx, db, scanRelated, relatives+` WHERE id = (SELECT source FROM files WHERE id = ?) AND gone = 0 AND trashed = 0 AND locked IN (0, ?)`, i.ID, i.locked); len(from) > 0 {
			out.Source = &from[0]
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, out)
}

// facts are details that only the file itself knows. They are read when someone
// looks, so that the index stays small and scanning stays fast.
func (s *Server) facts(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	var out struct {
		Size   int64   `json:"size"` // of an edited video; the item has the original's
		Codec  string  `json:"codec"`
		FPS    float64 `json:"fps"`
		HDR    bool    `json:"hdr"`
		Bits   int     `json:"bits"` // a second, sound included
		Camera string  `json:"camera"`
		Taken  int64   `json:"taken"` // on the clock where it was taken, or 0
		Live   bool    `json:"live"`  // a photo that moves: see motion.go
	}
	taken := time.Time{}
	switch {
	case i.Kind == meta.Photo:
		if f, err := os.Open(s.path(i)); err == nil {
			out.Camera, taken = meta.Shot(f, i.Size, i.disk)
			f.Close()
		}
		if out.Live, err = s.moves(r.Context(), i); err != nil {
			fail(w, err)
			return
		}
	case i.Kind == meta.Video && s.Clips.Ready():
		c, err := s.Clips.Probe(r.Context(), s.current(i))
		if err != nil {
			break // a file that cannot be read has no facts
		}
		out.Codec, out.FPS, out.HDR = c.Codec, c.Rate, c.HDR
		if c.Length > 0 {
			out.Bits = int(float64(c.Size) * 8 / c.Length)
		}
		if i.Edit > 0 {
			out.Size = c.Size
			c, _ = s.Clips.Probe(r.Context(), s.path(i))
		}
		out.Camera, taken = c.Camera, c.Taken
	}
	if !taken.IsZero() {
		out.Taken = taken.Unix()
	}
	reply(w, out)
}

// related is a file made from another one, or the one it was made from.
type related struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

const relatives = `SELECT id, coalesce(nullif(label, ''), name), size FROM files`

func scanRelated(rows *sql.Rows) (x related, err error) {
	err = rows.Scan(&x.ID, &x.Name, &x.Size)
	return
}

func (s *Server) source(i Item) thumb.Source {
	src := thumb.Source{ID: i.ID, MTime: i.MTime, Path: s.current(i), Kind: i.Kind, Orient: i.Orient, Duration: time.Duration(i.Dur) * time.Millisecond, Edit: i.Edit}
	if i.Edit > 0 && i.Kind == meta.Video {
		src.Duration = time.Duration(i.edur) * time.Millisecond
	} else if i.Edit > 0 {
		r := s.recipe(i)
		src.Recipe = &r
	}
	return src
}

func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	s.picture(w, r, s.source(i))
}

// preview is a photo at screen size, far quicker to send and draw than the
// original. Small photos and animations are sent as they are.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	if i.Kind != meta.Photo || i.Edit == 0 && !meta.Foreign(i.Name) && (i.Type == "image/gif" || i.Type == "image/webp" || max(i.W, i.H) <= thumb.Preview) {
		s.file(w, r)
		return
	}
	src := s.source(i)
	src.Size = thumb.Large
	s.picture(w, r, src)
}

// stamp changes when a file or its edit does. It is part of the addresses of pictures.
func stamp(mtime, edit int64) int64 { return mtime/1e9%100000 + edit*100000 }

func (s *Server) picture(w http.ResponseWriter, r *http.Request, src thumb.Source) {
	p, err := s.Thumbs.Get(r.Context(), src)
	if err != nil {
		if r.Context().Err() == nil && !errors.Is(err, thumb.ErrBroken) {
			log.Printf("picture of %s: %v", src.Path, err)
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "no picture", http.StatusNotFound)
		return
	}
	// A page that has not heard of a change yet asks under the old version. Keeping
	// the new picture under that would show it again after going back to the old one.
	q := r.URL.Query()
	v, _ := strconv.ParseInt(q.Get("v"), 10, 64)
	if q.Has("original") {
		v %= 100000
	}
	if v == stamp(src.MTime, src.Edit) {
		cached(w, "private, max-age=31536000, immutable")
	} else {
		cached(w, "private, no-cache")
	}
	http.ServeFile(w, r, p)
}

func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	s.sendFile(w, r, i, r.URL.Query().Has("download"))
}

// sendFile sends what is shown of a file, at its full size.
func (s *Server) sendFile(w http.ResponseWriter, r *http.Request, i Item, download bool) {
	p, name := s.current(i), i.Name
	if !download && i.Edit == 0 && meta.Foreign(s.path(i)) { // browsers cannot show it, or only Safari can
		var err error
		if p, err = s.Thumbs.Get(r.Context(), s.source(i).Full()); err != nil {
			fail(w, err)
			return
		}
		i.Type = "image/jpeg"
	}
	if i.Edit > 0 {
		if i.Kind == meta.Photo {
			var err error
			if p, err = s.Thumbs.Get(r.Context(), s.source(i).Full()); err != nil {
				fail(w, err)
				return
			}
		}
		name, i.Type = renamed(name, "edited", filepath.Ext(p)), typeOf(filepath.Ext(p))
	}
	if !download {
		name = ""
	}
	s.send(w, r, p, name, i.Type)
}

var unsafeName = regexp.MustCompile(`[^\p{L}\p{N} ._()-]+`)
