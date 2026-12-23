package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"regexp"
	"strings"

	"storedit/internal/meta"
	"storedit/internal/thumb"
)

// What visitors of a share link get: a small page of its own, so that it opens
// at once and Discord and others find the preview in it.

//go:embed page
var pageFiles embed.FS

var pages = template.Must(template.New("").Funcs(template.FuncMap{"clock": clock}).ParseFS(pageFiles, "page/*.html"))

// pageVersion is part of the addresses of the page's style and script.
var pageVersion = func() string {
	h := sha256.New()
	for _, n := range []string{"page/share.css", "page/share.js", "page/upload.js"} {
		b, _ := pageFiles.ReadFile(n)
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)[:6])
}()

func clock(ms int64) string {
	n := ms / 1000
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// public adds every address strangers can reach, besides the sign-in page.
func (s *Server) public(mux *http.ServeMux) {
	mux.HandleFunc("GET /s/{token}", s.openShare)
	mux.HandleFunc("POST /s/{token}", s.unlockShare)
	mux.HandleFunc("GET /s/{token}/{id}/{what}", s.shareFile)
	mux.HandleFunc("GET /u/{token}", s.openInlet)
	mux.HandleFunc("POST /u/{token}", s.unlockInlet)
	mux.HandleFunc("POST /u/{token}/files", s.inletStart)
	mux.HandleFunc("PATCH /u/{token}/files/{id}", s.inletSend)
	mux.HandleFunc("DELETE /u/{token}/files/{id}", s.inletCancel)
	mux.HandleFunc("GET /s/page/{name}", func(w http.ResponseWriter, r *http.Request) {
		n := r.PathValue("name")
		if n != "share.css" && n != "share.js" && n != "upload.js" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeFileFS(w, r, pageFiles, "page/"+n)
	})
}

var tokenShape = regexp.MustCompile(`^[a-z2-7]{16}$`)

func (s *Server) findShare(r *http.Request) (share, error) {
	t := r.PathValue("token")
	if !tokenShape.MatchString(t) {
		return share{}, sql.ErrNoRows
	}
	l, err := collect(r.Context(), s.Store.R, scanShare, shares+` WHERE s.token = ? AND `+alive, t)
	if err == nil && len(l) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		return share{}, err
	}
	return l[0], nil
}

// visit is a link as far as its password goes.
type visit struct{ path, token, pass string }

func (x share) visit() visit { return visit{"/s/" + x.Token, x.Token, x.pass} }

func (x share) open(r *http.Request) bool { return x.visit().open(r) }

// key is what the browser keeps after the right password. It stops working when
// the password changes.
func (x visit) key() string {
	m := hmac.New(sha256.New, []byte(x.pass))
	m.Write([]byte(x.token))
	return hex.EncodeToString(m.Sum(nil))
}

func (x visit) open(r *http.Request) bool {
	if x.pass == "" {
		return true
	}
	c, err := r.Cookie("share")
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(x.key())) == 1
}

func secureVisit(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") || strings.HasPrefix(r.Header.Get("Origin"), "https://")
}

type page struct {
	Version, Font string
	Site, Path    string // the address of this link: https://media.example.com and /s/abc
	Title, About  string
	Files         []exhibit
	Originals     bool
	Size          string // of all files, when they can be downloaded together
	Wrong         string
}

type exhibit struct {
	Path    string
	Video   bool
	Ready   bool // false for a video whose copy is still being made
	W, H    int
	CW, CH  int // the cover
	Dur     int64
	Version int64
	Ratio   float64
}

func (s *Server) page(w http.ResponseWriter, r *http.Request, status int, name string, p page) {
	p.Version, p.Font = pageVersion, s.font()
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", sitePolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "same-origin") // none at all would make the password form look like another site's
	h.Set("Cache-Control", "private, no-cache")
	w.WriteHeader(status)
	if err := pages.ExecuteTemplate(w, name, p); err != nil && r.Context().Err() == nil {
		log.Printf("share page: %v", err)
	}
}

// font finds the app's letters, whose file name changes with each build.
func (s *Server) font() string {
	l, _ := fs.Glob(s.Web, "assets/hanken-grotesk-latin-wght-normal*.woff2")
	if len(l) == 0 {
		return ""
	}
	return "/" + l[0]
}

func (s *Server) ended(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, sql.ErrNoRows) {
		fail(w, err)
		return
	}
	s.page(w, r, http.StatusNotFound, "ended.html", page{Title: "This link has ended"})
}

func (s *Server) openShare(w http.ResponseWriter, r *http.Request) {
	x, err := s.findShare(r)
	if err != nil {
		s.ended(w, r, err)
		return
	}
	p := page{Path: "/s/" + x.Token}
	if !x.open(r) {
		p.Title = "Password needed"
		s.page(w, r, http.StatusOK, "locked.html", p)
		return
	}
	if len(s.URLs) > 0 {
		p.Site = s.publicURL()
	} else if p.Site = "http://" + r.Host; secureVisit(r) {
		p.Site = "https://" + r.Host
	}
	l, err := s.files(r.Context(), x)
	if err != nil {
		fail(w, err)
		return
	}
	photos, videos := 0, 0
	for _, i := range l {
		f := s.exhibit(i)
		f.Path = fmt.Sprintf("%s/%d", p.Path, i.ID)
		p.Files = append(p.Files, f)
		if f.Video {
			videos++
		} else {
			photos++
		}
	}
	p.Title, p.About, p.Originals = s.title(r.Context(), x, l), about(photos, videos), x.Originals
	if p.Title == "" {
		p.Title = p.About
	}
	if x.Originals && len(l) > 1 {
		size := int64(0)
		for _, i := range l {
			size += s.sizeOf(i)
		}
		p.Size = human(size)
	}
	agent := strings.ToLower(r.UserAgent())
	if _, member := s.signedIn(r); !member && !strings.Contains(agent, "bot") && !strings.Contains(agent, "externalhit") { // people, not previews
		if _, err := s.Store.W.ExecContext(r.Context(), `UPDATE shares SET views = views + 1 WHERE id = ?`, x.ID); err != nil {
			log.Printf("counting a visit: %v", err)
		}
	}
	s.page(w, r, http.StatusOK, "share.html", p)
}

// human writes a size as the app does.
func human(n int64) string {
	f, unit := float64(n), 0
	units := []string{"B", "KB", "MB", "GB", "TB"}
	for ; f >= 1000 && unit < len(units)-1; unit++ {
		f /= 1000
	}
	if f < 10 && unit > 0 {
		return fmt.Sprintf("%.1f %s", f, units[unit])
	}
	return fmt.Sprintf("%.0f %s", f, units[unit])
}

func about(photos, videos int) string {
	count := func(n int, word string) string {
		if n == 1 {
			return "1 " + word
		}
		return fmt.Sprintf("%d %ss", n, word)
	}
	switch {
	case photos+videos == 0:
		return "Nothing here yet"
	case photos == 0:
		return count(videos, "video")
	case videos == 0:
		return count(photos, "photo")
	}
	return count(photos, "photo") + " and " + count(videos, "video")
}

func (s *Server) exhibit(i Item) exhibit {
	f := exhibit{Video: i.Kind == meta.Video, Ready: true, W: i.W, H: i.H, Dur: i.Dur, Version: stamp(i.MTime, i.Edit)}
	if i.Edit > 0 {
		if f.W, f.H = i.ew, i.eh; f.Video {
			f.Dur = i.edur
		}
	}
	if f.W == 0 || f.H == 0 {
		f.W, f.H = 1600, 900
	}
	f.Ratio = min(4, max(0.4, float64(f.W)/float64(f.H)))
	within := func(most, side int) (int, int) {
		k := min(1, float64(most)/float64(side))
		return max(1, int(float64(f.W)*k)), max(1, int(float64(f.H)*k))
	}
	if !f.Video {
		f.CW, f.CH = within(thumb.Preview, max(f.W, f.H))
		return f
	}
	f.Ready = s.lightReady(i)
	f.CW, f.CH = within(720, f.H)
	f.W, f.H = within(1080, min(f.W, f.H)) // as clip.Light makes them
	return f
}

func (s *Server) unlockShare(w http.ResponseWriter, r *http.Request) {
	x, err := s.findShare(r)
	if err != nil {
		s.ended(w, r, err)
		return
	}
	s.unlockVisit(w, r, x.visit())
}

func (s *Server) unlockVisit(w http.ResponseWriter, r *http.Request, x visit) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	password := r.PostFormValue("password")
	if x.pass != "" {
		// guess answers in plain text when it refuses; visitors get the page back instead.
		no := &quietly{head: http.Header{}}
		if !s.guess(no, r, "That password is not right. Try again.", func() bool { return matches(password, x.pass) }) {
			s.page(w, r, no.status, "locked.html", page{Path: x.path, Title: "Password needed", Wrong: strings.TrimSpace(no.text.String())})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "share", Value: x.key(), Path: x.path, HttpOnly: true, Secure: secureVisit(r),
			SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600})
	}
	http.Redirect(w, r, x.path, http.StatusSeeOther)
}

// quietly keeps an answer instead of sending it.
type quietly struct {
	head   http.Header
	status int
	text   strings.Builder
}

func (q *quietly) Header() http.Header         { return q.head }
func (q *quietly) WriteHeader(n int)           { q.status = n }
func (q *quietly) Write(b []byte) (int, error) { return q.text.Write(b) }

// shareFile sends one picture, video or original of a link.
func (s *Server) shareFile(w http.ResponseWriter, r *http.Request) {
	x, err := s.findShare(r)
	if err == nil && !x.open(r) {
		err = sql.ErrNoRows
	}
	if err == nil && r.PathValue("id") == "all" && r.PathValue("what") == "zip" && x.Originals {
		s.shareZip(w, r, x)
		return
	}
	var l []Item
	if err == nil {
		l, err = collect(r.Context(), s.Store.R, scanItem, items+` WHERE f.id = ?2 AND `+inShare, x.ID, number(r, "id"))
	}
	if err == nil && len(l) == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		fail(w, err)
		return
	}
	i, h := l[0], w.Header()
	h.Set("X-Robots-Tag", "noindex")
	h.Set("X-Content-Type-Options", "nosniff")
	src := s.source(i)
	switch what := r.PathValue("what"); {
	case what == "large.jpg" && i.Edit == 0 && i.Type == "image/gif": // it may move
		s.send(w, r, s.path(i), "", i.Type)
	case what == "large.jpg", what == "small.jpg":
		if what == "large.jpg" {
			src.Size = thumb.Large
		}
		p, err := s.Thumbs.Get(r.Context(), src)
		if err != nil {
			http.Error(w, "no picture", http.StatusNotFound)
			return
		}
		h.Set("Cache-Control", "private, max-age=3600")
		http.ServeFile(w, r, p)
	case what == "video.mp4" && i.Kind == meta.Video:
		if !s.lightReady(i) {
			h.Set("Retry-After", "10")
			http.Error(w, "This video is still being made ready.", http.StatusServiceUnavailable)
			return
		}
		p := s.lightPath(i)
		if !s.Clips.Ready() {
			p = s.current(i)
		}
		s.send(w, r, p, "", "video/mp4")
	case what == "original" && x.Originals:
		s.sendFile(w, r, i, true)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// shareZip sends all files of a link in one zip.
func (s *Server) shareZip(w http.ResponseWriter, r *http.Request, x share) {
	l, err := s.files(r.Context(), x)
	if err != nil {
		fail(w, err)
		return
	}
	ids := make([]int64, len(l))
	for n, i := range l {
		ids[n] = i.ID
	}
	name := fileName(s.title(r.Context(), x, l))
	if name == "" {
		name = "Storedit"
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	s.zipOut(w, r, ids, name+".zip")
}

// send answers with a file, in parts if asked. A name makes it a download.
func (s *Server) send(w http.ResponseWriter, r *http.Request, p, name, kind string) {
	f, err := os.Open(p) // read-only: originals are never written
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("X-Content-Type-Options", "nosniff")
	if name != "" {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	h.Set("ETag", fmt.Sprintf(`"%x-%x"`, fi.ModTime().UnixNano(), fi.Size()))
	cached(w, "private, no-cache")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}
