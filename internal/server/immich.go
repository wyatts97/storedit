package server

import (
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"storedit/internal/meta"
	"storedit/internal/scan"
)

// Importing from Immich: Storedit asks Immich's API, with a key, for every photo and
// video, copies the originals into its own folder under immich-import, and brings
// over albums, tags, descriptions, favourites, the archive and the trash. Immich is only read.

const importFolder = "immich-import"

type importing struct {
	mu     sync.Mutex
	status importStatus
	stop   context.CancelFunc
}

type importStatus struct {
	Running    bool          `json:"running"`
	Step       string        `json:"step"`
	Done       int           `json:"done"`
	Total      int           `json:"total"`
	Bytes      int64         `json:"bytes"`
	TotalBytes int64         `json:"totalBytes"`
	Result     *importResult `json:"result,omitempty"`
	Error      string        `json:"error,omitempty"`
}

type importResult struct {
	Version    string   `json:"version"`
	Listed     int      `json:"listed"`  // photos and videos Immich has, without the moving parts of live photos
	Copied     int      `json:"copied"`  // copied into immich-import this time
	Already    int      `json:"already"` // the same file was in the library already, so it was not copied again
	Before     int      `json:"before"`  // copied by an earlier import
	Bytes      int64    `json:"bytes"`
	Albums     int      `json:"albums"`
	InAlbums   int      `json:"inAlbums"`
	Tags       int      `json:"tags"`
	Tagged     int      `json:"tagged"`
	Favourites int      `json:"favourites"`
	Trashed    int      `json:"trashed"`
	Archived   int      `json:"archived"`
	Described  int      `json:"described"`
	LiveParts  int      `json:"liveParts"`
	Skipped    []string `json:"skipped"` // kinds of file Storedit does not show
	Failed     []string `json:"failed"`
	Warnings   []string `json:"warnings"`
	Stopped    bool     `json:"stopped"`
}

func (s *Server) importStatus(w http.ResponseWriter, r *http.Request) {
	s.immich.mu.Lock()
	st := s.immich.status
	s.immich.mu.Unlock()
	reply(w, st)
}

func (s *Server) stopImport(w http.ResponseWriter, r *http.Request) {
	s.immich.mu.Lock()
	if s.immich.stop != nil {
		s.immich.stop()
	}
	s.immich.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) startImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
		Key string `json:"key"`
	}
	if !read(w, r, &in) {
		return
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(in.URL), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		refuse(w, problem("Enter Immich's address, such as http://192.168.1.20:2283."))
		return
	}
	u.Path = strings.TrimSuffix(u.Path, "/api")
	im := &immich{base: u.String(), key: strings.TrimSpace(in.Key), c: &http.Client{Timeout: 2 * time.Minute},
		files: &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 2 * time.Minute}}}
	if im.key == "" {
		refuse(w, problem("Enter an API key from Immich: Account settings, API keys."))
		return
	}
	// Ask once now, so that a wrong address or key is said at once.
	var v struct{ Major, Minor, Patch int }
	if err := im.call(r.Context(), "GET", "/api/server/version", nil, &v); err != nil {
		refuse(w, problem(err.Error()))
		return
	}
	if err := im.call(r.Context(), "GET", "/api/users/me", nil, &struct{}{}); err != nil {
		refuse(w, problem(err.Error()))
		return
	}
	s.immich.mu.Lock()
	if s.immich.status.Running {
		s.immich.mu.Unlock()
		refuse(w, problem("An import is already running."))
		return
	}
	ctx, stop := context.WithCancel(s.life())
	s.immich.status, s.immich.stop = importStatus{Running: true, Step: "Reading Immich's list of photos and videos"}, stop
	s.immich.mu.Unlock()
	user := who(r).ID
	s.going.Go(func() {
		defer stop()
		res, err := s.runImport(ctx, im, user)
		if res != nil {
			res.Version = fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
			res.Stopped = ctx.Err() != nil
		}
		if ctx.Err() != nil && res != nil {
			err = nil // stopped on purpose: what was copied is kept and labelled
		}
		s.immich.mu.Lock()
		s.immich.status, s.immich.stop = importStatus{Result: res}, nil
		if err != nil {
			s.immich.status.Error = err.Error()
			log.Printf("import from Immich: %v", err)
		}
		s.immich.mu.Unlock()
	})
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) importStep(f func(*importStatus)) {
	s.immich.mu.Lock()
	f(&s.immich.status)
	s.immich.mu.Unlock()
}

// immich talks to Immich's API.
type immich struct {
	base, key string
	c         *http.Client // for questions
	files     *http.Client // for originals, which can take long
}

type immichError struct {
	status int
	msg    string
}

func (e immichError) Error() string { return e.msg }

func (im *immich) request(ctx context.Context, c *http.Client, method, at string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, im.base+at, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", im.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("Storedit could not reach Immich at %s. Check the address, and that Storedit's computer can reach it.", im.base)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		res.Body.Close()
		return nil, immichError{res.StatusCode, "Immich did not accept the API key."}
	case res.StatusCode == http.StatusForbidden:
		res.Body.Close()
		return nil, immichError{res.StatusCode, "The API key is not allowed to do this. Give it all permissions, or make a new one."}
	case res.StatusCode >= 300:
		b, _ := io.ReadAll(io.LimitReader(res.Body, 2000))
		res.Body.Close()
		var e struct{ Message any }
		json.Unmarshal(b, &e)
		return nil, immichError{res.StatusCode, fmt.Sprintf("Immich answered %s for %s: %v", res.Status, at, e.Message)}
	}
	return res, nil
}

func (im *immich) call(ctx context.Context, method, at string, body, out any) error {
	res, err := im.request(ctx, im.c, method, at, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 256<<20)).Decode(out); err != nil {
		return fmt.Errorf("Immich's answer to %s could not be read. Is this Immich's address?", at)
	}
	return nil
}

type immichAsset struct {
	ID               string      `json:"id"`
	Type             string      `json:"type"`
	OriginalPath     string      `json:"originalPath"`
	OriginalFileName string      `json:"originalFileName"`
	FileCreatedAt    string      `json:"fileCreatedAt"`
	FileModifiedAt   string      `json:"fileModifiedAt"`
	Checksum         string      `json:"checksum"` // SHA-1 of the original, in base64
	IsFavorite       bool        `json:"isFavorite"`
	IsTrashed        bool        `json:"isTrashed"`
	IsArchived       bool        `json:"isArchived"`
	Visibility       string      `json:"visibility"`
	LivePhotoVideoID *string     `json:"livePhotoVideoId"`
	ExifInfo         *immichExif `json:"exifInfo"`
}

type immichExif struct {
	FileSizeInByte   *int64  `json:"fileSizeInByte"`
	DateTimeOriginal *string `json:"dateTimeOriginal"`
	Description      *string `json:"description"`
}

func (a immichAsset) description() string {
	if a.ExifInfo != nil && a.ExifInfo.Description != nil {
		return *a.ExifInfo.Description
	}
	return ""
}

func (a immichAsset) size() int64 {
	if a.ExifInfo != nil && a.ExifInfo.FileSizeInByte != nil {
		return *a.ExifInfo.FileSizeInByte
	}
	return -1
}

// taken is when Immich says the picture was taken, for files whose own header does not say.
func (a immichAsset) taken() time.Time {
	for _, v := range []*string{func() *string {
		if a.ExifInfo != nil {
			return a.ExifInfo.DateTimeOriginal
		}
		return nil
	}(), &a.FileCreatedAt, &a.FileModifiedAt} {
		if v == nil {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, *v); err == nil && t.Year() > 1900 {
			return t
		}
	}
	return time.Now()
}

// name is the file's name on the phone it came from, with the kind it really is.
func (a immichAsset) name() string {
	n := cleanName(a.OriginalFileName)
	if e := path.Ext(a.OriginalPath); meta.KindOf(n) == meta.None && meta.KindOf("x"+e) != meta.None {
		n = strings.TrimSuffix(n, path.Ext(n)) + e
	}
	if strings.TrimSuffix(n, path.Ext(n)) == "" {
		n = "Immich " + a.ID[:min(8, len(a.ID))] + path.Ext(n)
	}
	return n
}

// search lists every asset that matches, a page at a time.
func (im *immich) search(ctx context.Context, filter map[string]any, each func([]immichAsset)) error {
	page, cursor := 1, ""
	for range 100_000 {
		body := map[string]any{"size": 1000}
		if cursor != "" {
			body["cursor"] = cursor
		} else {
			body["page"] = page
		}
		for k, v := range filter {
			body[k] = v
		}
		var out struct {
			Assets struct {
				Items      []immichAsset `json:"items"`
				NextPage   *string       `json:"nextPage"`
				NextCursor *string       `json:"nextCursor"`
			} `json:"assets"`
		}
		if err := im.call(ctx, "POST", "/api/search/metadata", body, &out); err != nil {
			return err
		}
		each(out.Assets.Items)
		next := 0
		switch a := out.Assets; {
		case len(a.Items) == 0:
			return nil
		case a.NextCursor != nil && *a.NextCursor != "" && *a.NextCursor != cursor:
			cursor = *a.NextCursor
		case a.NextPage != nil && *a.NextPage != "":
			if _, err := fmt.Sscan(*a.NextPage, &next); err != nil || next <= page {
				return fmt.Errorf("Immich gave a next page Storedit does not understand: %q", *a.NextPage)
			}
			page = next
		default:
			return nil
		}
	}
	return nil
}

// ids lists the assets in an album or with a tag.
func (im *immich) ids(ctx context.Context, filter map[string]any) ([]string, error) {
	var l []string
	err := im.search(ctx, filter, func(a []immichAsset) {
		for _, x := range a {
			l = append(l, x.ID)
		}
	})
	return l, err
}

// download copies an original into tmp, checking it against Immich's checksum.
func (im *immich) download(ctx context.Context, a immichAsset, tmp string, sent func(int64)) error {
	res, err := im.request(ctx, im.files, "GET", "/api/assets/"+url.PathEscape(a.ID)+"/original", nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha1.New()
	n, err := io.Copy(io.MultiWriter(f, h, counter(sent)), res.Body)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(tmp)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("the copy broke off: %w", err)
	}
	if want := a.size(); want >= 0 && n != want {
		os.Remove(tmp)
		return fmt.Errorf("Immich sent %d bytes of %d", n, want)
	}
	if sum, err := base64.StdEncoding.DecodeString(a.Checksum); err == nil && len(sum) == sha1.Size && !bytes.Equal(sum, h.Sum(nil)) {
		os.Remove(tmp)
		return errors.New("the copy is not the same as Immich's file")
	}
	return nil
}

type counter func(int64)

func (c counter) Write(b []byte) (int, error) { c(int64(len(b))); return len(b), nil }

func (s *Server) runImport(ctx context.Context, im *immich, user int64) (*importResult, error) {
	res := &importResult{Skipped: []string{}, Failed: []string{}, Warnings: []string{}}

	// Everything Immich lists, in the timeline, the archive and hidden, with the trash.
	assets := map[string]immichAsset{}
	var order []string
	add := func(l []immichAsset) {
		for _, a := range l {
			if _, ok := assets[a.ID]; !ok {
				order = append(order, a.ID)
			}
			assets[a.ID] = a
		}
		s.importStep(func(st *importStatus) { st.Done = len(assets) })
	}
	for _, vis := range []string{"timeline", "archive", "hidden"} {
		err := im.search(ctx, map[string]any{"withExif": true, "withDeleted": true, "visibility": vis}, add)
		var ie immichError
		if errors.As(err, &ie) && ie.status == http.StatusBadRequest && vis == "timeline" { // before visibility was a filter
			err = im.search(ctx, map[string]any{"withExif": true, "withDeleted": true}, add)
			res.Warnings = append(res.Warnings, "This Immich is older than 1.133, so archived photos may be missing. Update Immich and import again.")
			break
		}
		if err != nil {
			return nil, err
		}
	}
	// The moving part of a live photo, if the lists above left it out.
	live := map[string]bool{}
	for _, id := range order {
		if v := assets[id].LivePhotoVideoID; v != nil && *v != "" {
			live[*v] = true
			if _, ok := assets[*v]; !ok {
				var a immichAsset
				if err := im.call(ctx, "GET", "/api/assets/"+url.PathEscape(*v), nil, &a); err == nil {
					assets[a.ID] = a
					order = append(order, a.ID)
				}
			}
		}
	}
	for _, id := range order {
		if !live[id] {
			res.Listed++
		}
	}

	// What an earlier import copied already.
	files := map[string]int64{} // asset → file
	rows, err := collect(ctx, s.Store.R, func(r *sql.Rows) (p [2]any, err error) {
		var ref string
		var id int64
		err = r.Scan(&ref, &id)
		return [2]any{ref, id}, err
	}, `SELECT ref, file FROM imported WHERE source = 'immich'`)
	if err != nil {
		return nil, err
	}
	for _, p := range rows {
		files[p[0].(string)] = p[1].(int64)
	}
	var todo []immichAsset
	var need int64
	for _, id := range order {
		a := assets[id]
		if _, ok := files[id]; ok {
			if !live[id] {
				res.Before++
			}
			continue
		}
		if meta.KindOf(a.name()) == meta.None {
			if len(res.Skipped) < 20 {
				res.Skipped = append(res.Skipped, a.OriginalFileName)
			}
			continue
		}
		todo = append(todo, a)
		need += max(0, a.size())
	}

	// Copy what is new, a few at a time.
	partial := filepath.Join(s.Uploads, ".partial")
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return nil, err
	}
	if free, err := freeSpace(s.homeDir(ctx)); err == nil && free < uint64(need)+512<<20 {
		return nil, fmt.Errorf("Copying needs %s, and the uploads folder has %s free. Make room, then import again.", sizeName(need+512<<20), sizeName(int64(free)))
	}
	s.importStep(func(st *importStatus) {
		st.Step, st.Done, st.Total, st.TotalBytes = "Copying photos and videos", 0, len(todo), need
	})
	fresh := map[string]int64{} // copied or found this time: what Immich knows is brought over for these
	var mu sync.Mutex
	work := make(chan immichAsset)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for a := range work {
				id, copied, err := s.importOne(ctx, im, a, partial)
				mu.Lock()
				switch {
				case err != nil && ctx.Err() == nil:
					if len(res.Failed) < 20 {
						res.Failed = append(res.Failed, fmt.Sprintf("%s: %v", a.OriginalFileName, err))
					}
				case err == nil:
					fresh[a.ID] = id
					if live[a.ID] {
						break
					}
					if copied {
						res.Copied++
						res.Bytes += max(0, a.size())
					} else {
						res.Already++
					}
				}
				mu.Unlock()
				s.importStep(func(st *importStatus) { st.Done++ })
			}
		})
	}
	for _, a := range todo {
		if ctx.Err() != nil {
			break
		}
		work <- a
	}
	close(work)
	wg.Wait()
	for ref, id := range fresh {
		files[ref] = id
	}
	// Also for what was copied before Storedit had descriptions.
	if res.Described, err = s.bringNotes(context.WithoutCancel(ctx), assets, files); err != nil {
		return res, err
	}
	if len(fresh) == 0 {
		return res, nil
	}

	// Albums and tags, for what is new.
	type group struct {
		name string
		ids  []string
	}
	var albums, tags []group
	ctx = context.WithoutCancel(ctx) // what was copied is labelled, even after stopping
	s.importStep(func(st *importStatus) { st.Step, st.Done, st.Total = "Reading albums and tags", 0, 0 })
	var list []struct {
		ID   string `json:"id"`
		Name string `json:"albumName"`
	}
	if err := im.call(ctx, "GET", "/api/albums", nil, &list); err != nil { // the person's own and those shared with them
		res.Warnings = append(res.Warnings, "Albums could not be read: "+err.Error())
	}
	for _, al := range list {
		l, err := im.ids(ctx, map[string]any{"albumIds": []string{al.ID}})
		var ie immichError
		if errors.As(err, &ie) && ie.status == http.StatusBadRequest { // older: the album lists its assets
			var full struct {
				Assets []immichAsset `json:"assets"`
			}
			if err = im.call(ctx, "GET", "/api/albums/"+url.PathEscape(al.ID), nil, &full); err == nil {
				l = l[:0]
				for _, a := range full.Assets {
					l = append(l, a.ID)
				}
			}
		}
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("The album %s could not be read: %v", al.Name, err))
			continue
		}
		albums = append(albums, group{al.Name, l})
	}
	var tagList []struct {
		ID       string  `json:"id"`
		Value    string  `json:"value"`
		Name     string  `json:"name"`
		ParentID *string `json:"parentId"`
	}
	if err := im.call(ctx, "GET", "/api/tags", nil, &tagList); err != nil {
		res.Warnings = append(res.Warnings, "Tags could not be read: "+err.Error())
	}
	// Searching for a tag also finds what has the tags inside it, such as Travel/Spain for
	// Travel. Each tag keeps only its own, and one that only holds others is left out.
	byTag := map[string][]string{}
	parent := map[string]bool{}
	for _, t := range tagList {
		l, err := im.ids(ctx, map[string]any{"tagIds": []string{t.ID}})
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("The tag %s could not be read: %v", t.Value, err))
			continue
		}
		byTag[t.ID] = l
		if t.ParentID != nil {
			parent[*t.ParentID] = true
		}
	}
	for _, t := range tagList {
		l, ok := byTag[t.ID]
		if !ok {
			continue
		}
		if parent[t.ID] {
			inner := map[string]bool{}
			for _, c := range tagList {
				if c.ParentID != nil && *c.ParentID == t.ID {
					for _, id := range byTag[c.ID] {
						inner[id] = true
					}
				}
			}
			own := l[:0:0]
			for _, id := range l {
				if !inner[id] {
					own = append(own, id)
				}
			}
			l = own
		}
		name := t.Value
		if name == "" {
			name = t.Name
		}
		tags = append(tags, group{name, l})
	}
	var archived []string
	for id := range fresh {
		if a := assets[id]; (a.Visibility == "archive" || a.IsArchived) && !live[id] {
			archived = append(archived, id)
		}
	}
	tags = append(tags, group{"Archived", archived})

	// Write it all down at once.
	s.importStep(func(st *importStatus) { st.Step = "Saving" })
	err = s.tx(ctx, func(tx *sql.Tx) error {
		changed := func(q string, args ...any) (bool, error) {
			r, err := tx.Exec(q, args...)
			if err != nil {
				return false, err
			}
			n, _ := r.RowsAffected()
			return n > 0, nil
		}
		for id, f := range fresh {
			a := assets[id]
			if live[id] || a.Visibility == "hidden" {
				if ok, err := changed(`UPDATE files SET hidden = 1 WHERE id = ? AND hidden = 0`, f); err != nil {
					return err
				} else if ok {
					res.LiveParts++
				}
				continue
			}
			if a.IsFavorite {
				if ok, err := changed(`INSERT OR IGNORE INTO favourites (user, file) VALUES (?, ?)`, user, f); err != nil {
					return err
				} else if ok {
					res.Favourites++
				}
			}
			if a.IsTrashed {
				if ok, err := changed(`UPDATE files SET trashed = unixepoch() WHERE id = ? AND trashed = 0`, f); err != nil {
					return err
				} else if ok {
					res.Trashed++
				}
			}
		}
		res.Archived = len(archived)
		put := func(table, name string, ids []string) (int, error) {
			name = strings.Join(strings.Fields(name), " ")
			var mine []int64
			for _, id := range ids {
				if f, ok := fresh[id]; ok && !live[id] {
					mine = append(mine, f)
				}
			}
			if name == "" || len(mine) == 0 {
				return 0, nil
			}
			if utf8.RuneCountInString(name) > 80 {
				name = string([]rune(name)[:80])
			}
			var gid int64
			q := `INSERT INTO tags (name) VALUES (?) ON CONFLICT (name) DO UPDATE SET name = tags.name RETURNING id`
			ins := `INSERT OR IGNORE INTO tag_files (tag, file) VALUES (?, ?)`
			if table == "albums" {
				q = `INSERT INTO albums (name, created) VALUES (?, unixepoch()) ON CONFLICT (name) DO UPDATE SET name = albums.name RETURNING id`
				ins = `INSERT OR IGNORE INTO album_files (album, file) VALUES (?, ?)`
			}
			if err := tx.QueryRow(q, name).Scan(&gid); err != nil {
				return 0, err
			}
			n := 0
			for _, f := range mine {
				if ok, err := changed(ins, gid, f); err != nil {
					return 0, err
				} else if ok {
					n++
				}
			}
			return n, nil
		}
		for _, g := range albums {
			n, err := put("albums", g.name, g.ids)
			if err != nil {
				return err
			}
			if n > 0 {
				res.Albums, res.InAlbums = res.Albums+1, res.InAlbums+n
			}
		}
		for _, g := range tags {
			n, err := put("tags", g.name, g.ids)
			if err != nil {
				return err
			}
			if n > 0 {
				res.Tags, res.Tagged = res.Tags+1, res.Tagged+n
			}
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	s.changed()
	s.ring() // a rule may be about the new files
	s.soon()
	return res, s.Reload(ctx)
}

// importOne copies one original into immich-import, filed by the date it was taken,
// unless the library has the same file already. It says which file it is.
func (s *Server) importOne(ctx context.Context, im *immich, a immichAsset, partial string) (id int64, copied bool, err error) {
	tmp := filepath.Join(partial, "immich-"+a.ID)
	defer os.Remove(tmp)
	err = im.download(ctx, a, tmp, func(n int64) { s.importStep(func(st *importStatus) { st.Bytes += n }) })
	if err != nil {
		return 0, false, err
	}
	fi, err := os.Stat(tmp)
	if err != nil {
		return 0, false, err
	}
	if id, err = s.same(ctx, tmp, fi.Size(), `locked = 0`); err != nil {
		return 0, false, err
	}
	if id == 0 {
		name := a.name()
		info, _ := scan.Info(tmp, name, fi.Size()) // an unreadable header still leaves a file worth keeping
		at := a.taken()
		os.Chtimes(tmp, at, at) // so the date is right even if the index is ever made again
		info.Taken = scan.Taken(s.Store, info, at)
		if id, err = s.keep(ctx, tmp, s.folder(ctx, importFolder, info.Taken), name, info); err != nil {
			return 0, false, err
		}
		copied = true
	}
	_, err = s.Store.W.ExecContext(ctx, `INSERT INTO imported (source, ref, file) VALUES ('immich', ?, ?) ON CONFLICT DO NOTHING`, a.ID, id)
	return id, copied, err
}

func sizeName(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n>>10)
}
