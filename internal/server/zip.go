package server

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"mime"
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
)

// Several files in one zip, put together while it is sent: nothing is written to
// the disk. They are stored as they are, as pictures and videos do not get smaller.
//
//	POST /api/zip {ids, name}  ->  {url, files, left, size, about}; left could not be found,
//	                               and about says that size is a guess
//	GET  /api/zip/{token}      ->  the zip, for an hour
//
// It takes two steps because a browser only saves a file well from an address,
// and the numbers of thousands of files do not fit in one.

type zips struct {
	mu sync.Mutex
	m  map[string]bundle
}

type bundle struct {
	user int64
	name string
	ids  []int64
	made time.Time
	kept []int64 // without those behind a PIN
}

const zipLasts = time.Hour

type packed struct {
	Item
	as   string // its name in the zip
	path string // empty: an edited photo that has yet to be drawn
	size int64  // of the original while path is empty
}

func (s *Server) startZip(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs  []int64
		Name string
	}
	if !read(w, r, &in) {
		return
	}
	in.IDs = s.only(r, in.IDs, true)
	l, left, err := s.packing(r.Context(), in.IDs)
	if err != nil {
		fail(w, err)
		return
	}
	if len(l) == 0 {
		refuse(w, problem("None of these files could be found."))
		return
	}
	now := time.Now()
	name := fileName(strings.TrimSpace(in.Name))
	if name == "" {
		name = "Storedit " + now.Format(time.DateOnly)
	}
	token := rand.Text()
	s.zips.mu.Lock()
	if s.zips.m == nil {
		s.zips.m = map[string]bundle{}
	}
	for t, b := range s.zips.m {
		if now.Sub(b.made) > zipLasts {
			delete(s.zips.m, t)
		}
	}
	s.zips.m[token] = bundle{who(r).ID, name + ".zip", in.IDs, now, s.without(r.Context(), in.IDs, `locked > 0 AND private = 0`)}
	s.zips.mu.Unlock()
	size, about := int64(0), false
	for _, p := range l {
		size += p.size
		about = about || p.path == ""
	}
	reply(w, map[string]any{"url": "/api/zip/" + token, "files": len(l), "left": left, "size": size, "about": about})
}

// packing finds what is shown of each file, as a download of one gives, in the order asked for.
func (s *Server) packing(ctx context.Context, ids []int64) (out []packed, left int, err error) {
	l, err := collect(ctx, s.Store.R, scanItem, items+` JOIN json_each(?) j ON j.value = f.id WHERE f.gone = 0 AND (f.hidden = 0 OR f.locked > 0) AND f.kind < 3 ORDER BY j.key`, pack(ids))
	if err != nil {
		return nil, 0, err
	}
	used, seen := map[string]bool{}, map[int64]bool{}
	for _, i := range l {
		if seen[i.ID] {
			continue
		}
		seen[i.ID] = true
		p := packed{Item: i, path: s.current(i)}
		name := i.Name
		if i.Edit > 0 {
			if i.Kind == meta.Photo {
				full := s.source(i).Full()
				p.path, _ = s.Thumbs.Has(full)
				name = renamed(name, "edited", full.Ext())
			} else {
				name = renamed(name, "edited", i.ext)
			}
		}
		if p.path != "" {
			fi, err := os.Stat(p.path)
			if err != nil || !fi.Mode().IsRegular() {
				left++
				continue
			}
			p.size = fi.Size()
		} else if fi, err := os.Stat(s.path(i)); err != nil {
			left++
			continue
		} else {
			p.size = fi.Size()
		}
		p.as = unique(fileName(name), used)
		out = append(out, p)
	}
	return out, left + countNew(ids, seen), nil
}

// countNew is how many different ids are not in seen.
func countNew(ids []int64, seen map[int64]bool) (n int) {
	other := map[int64]bool{}
	for _, id := range ids {
		if !seen[id] && !other[id] {
			other[id] = true
			n++
		}
	}
	return
}

var notInNames = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f\x7f]`)

// fileName makes a name that every system takes, and that never leads to another folder.
func fileName(name string) string {
	return strings.TrimRight(strings.TrimLeft(notInNames.ReplaceAllString(strings.ToValidUTF8(name, "_"), "_"), " "), ". ")
}

// unique gives a name that is not used yet, whatever the case of its letters.
func unique(name string, used map[string]bool) string {
	if name == "" {
		name = "file"
	}
	out, ext := name, filepath.Ext(name)
	for n := 2; used[strings.ToLower(out)]; n++ {
		out = strings.TrimSuffix(name, ext) + " (" + strconv.Itoa(n) + ")" + ext
	}
	used[strings.ToLower(out)] = true
	return out
}

func (s *Server) sendZip(w http.ResponseWriter, r *http.Request) {
	s.zips.mu.Lock()
	b, ok := s.zips.m[r.PathValue("token")]
	s.zips.mu.Unlock()
	if !ok || b.user != who(r).ID || time.Since(b.made) > zipLasts {
		http.Error(w, "This download has ended. Start it again.", http.StatusNotFound)
		return
	}
	if len(b.kept) < len(b.ids) && time.Since(b.made) > closesAfter { // the locked album may be closed by now
		b.ids = b.kept
	}
	s.zipOut(w, r, b.ids, b.name)
}

func (s *Server) zipOut(w http.ResponseWriter, r *http.Request, ids []int64, name string) {
	l, _, err := s.packing(r.Context(), ids)
	if err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Cache-Control", "no-store")
	if !slices.ContainsFunc(l, func(p packed) bool { return p.path == "" }) { // then the browser can say how far it is
		var n length
		if err := s.writeZip(r.Context(), &n, l, true); err != nil {
			fail(w, err)
			return
		}
		h.Set("Content-Length", strconv.FormatInt(int64(n), 10))
	}
	if r.Method == http.MethodHead {
		return
	}
	if err := s.writeZip(r.Context(), w, l, false); err != nil {
		if r.Context().Err() == nil {
			log.Printf("zip: %v", err)
		}
		panic(http.ErrAbortHandler) // so the browser does not take half for the whole
	}
}

type length int64

func (l *length) Write(b []byte) (int, error) { *l += length(len(b)); return len(b), nil }

// writeZip writes the zip, or with dry as many bytes without reading any file.
func (s *Server) writeZip(ctx context.Context, w io.Writer, l []packed, dry bool) error {
	z := zip.NewWriter(w)
	buf := make([]byte, 1<<20)
	missed := []string{}
	for _, p := range l {
		if p.path == "" {
			var err error
			if p.path, err = s.Thumbs.Get(ctx, s.source(p.Item).Full()); ctx.Err() != nil {
				return ctx.Err()
			} else if err != nil {
				log.Printf("zip: drawing %s: %v", s.path(p.Item), err)
				missed = append(missed, p.as)
				continue
			}
			fi, err := os.Stat(p.path)
			if err != nil {
				return err
			}
			p.size = fi.Size()
		}
		// The size is known, but the checksum only after the file, so it follows it.
		h := &zip.FileHeader{Name: p.as, Method: zip.Store, Flags: 0x8 | 0x800, CreatorVersion: 20, ReaderVersion: 20,
			CompressedSize64: uint64(p.size), UncompressedSize64: uint64(p.size)}
		if at := time.Unix(p.Taken, 0).UTC(); at.Year() >= 1980 && at.Year() < 2108 { // all that fits in one
			h.SetModTime(at) // the time on the clock, as in the library
		} else {
			h.SetModTime(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
		}
		to, err := z.CreateRaw(h)
		if err != nil {
			return err
		}
		if dry {
			for left := p.size; left > 0; left -= int64(len(buf)) {
				to.Write(buf[:min(left, int64(len(buf)))])
			}
			continue
		}
		if h.CRC32, err = copyFile(to, p.path, p.size, buf); err != nil {
			return err
		}
	}
	if len(missed) > 0 {
		to, err := z.Create("Not included.txt")
		if err != nil {
			return err
		}
		fmt.Fprintf(to, "These edited photos could not be made:\r\n%s\r\n", strings.Join(missed, "\r\n"))
	}
	return z.Close()
}

func copyFile(to io.Writer, p string, size int64, buf []byte) (uint32, error) {
	f, err := os.Open(p)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sum := crc32.NewIEEE()
	n, err := io.CopyBuffer(io.MultiWriter(to, sum), struct{ io.Reader }{io.LimitReader(f, size)}, buf)
	if err == nil && n != size {
		err = fmt.Errorf("%s got shorter while it was sent", p)
	}
	return sum.Sum32(), err
}
