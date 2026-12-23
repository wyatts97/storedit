package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"storedit/internal/mirror"
	"storedit/internal/store"
)

// The library backup: a second copy of the media folder, the uploads and the database on another
// disk, in a cloud, or both. How files are copied is in package mirror. (backup.go is about phones
// that send their photos here.) It runs when an admin asks for it, and by itself only if one
// chose that.
//
//	GET    /api/mirror        ->  the settings, how the last ones went and what runs now
//	PUT    /api/mirror        {disk, locked, every}, each only to change it
//	PUT    /api/mirror/cloud  {endpoint, region, bucket, folder, key, secret}; DELETE forgets it
//	POST   /api/mirror        starts one;  DELETE stops it
//
// The settings are in backup.json beside the database, and not in it, because copies of the
// database leave the server and the secret key of the cloud must not.

type mirroring struct {
	mu     sync.Mutex
	loaded bool
	set    mirrorSettings
	to     string // disk or cloud while one runs
	now    mirror.Progress
	stop   context.CancelFunc
	timer  *time.Timer
	next   time.Time
}

type mirrorSettings struct {
	Disk   bool                  `json:"disk"`
	Cloud  *cloudSettings        `json:"cloud,omitempty"`
	NoLock bool                  `json:"withoutLocked,omitempty"`
	Every  string                `json:"every,omitempty"` // day, week or empty
	Began  int64                 `json:"began,omitempty"` // the last one that was not cut short by a restart
	Last   map[string]mirrorLast `json:"last,omitempty"`  // by disk and cloud
}

type cloudSettings struct {
	Endpoint string `json:"endpoint"`
	Region   string `json:"region"`
	Bucket   string `json:"bucket"`
	Folder   string `json:"folder"`
	Key      string `json:"key"`
	Secret   string `json:"secret,omitempty"`
}

type mirrorLast struct {
	At       int64    `json:"at"`
	Files    int      `json:"files"`
	Bytes    int64    `json:"bytes"`
	Copied   int      `json:"copied"`
	Sent     int64    `json:"sent"`
	Failed   int      `json:"failed"`
	Failures []string `json:"failures"`
	Error    string   `json:"error,omitempty"`
	Stopped  bool     `json:"stopped,omitempty"`
	Good     int64    `json:"good"` // when all of it was last copied
}

func (s *Server) mirrorFile() string { return filepath.Join(filepath.Dir(s.Store.Path), "backup.json") }

// mirrored gives the settings to look at or change. The lock must be held.
func (s *Server) mirrored() *mirrorSettings {
	m := &s.mirror
	if !m.loaded {
		m.loaded = true
		b, err := os.ReadFile(s.mirrorFile())
		if err == nil {
			err = json.Unmarshal(b, &m.set)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("settings of the library backup: %v", err)
		}
		if m.set.Last == nil {
			m.set.Last = map[string]mirrorLast{}
		}
	}
	return &m.set
}

// keepMirrored writes the settings down. The lock must be held.
func (s *Server) keepMirrored() error {
	b, err := json.MarshalIndent(s.mirror.set, "", "  ")
	if err != nil {
		return err
	}
	p := s.mirrorFile()
	if err := os.WriteFile(p+".new", b, 0o600); err != nil { // it has a secret
		return err
	}
	return os.Rename(p+".new", p)
}

func (s *Server) disk() mirror.Disk { return mirror.Disk{Dir: s.Backup, Free: freeSpace, Full: full} }

func (s *Server) mirrorStatus(w http.ResponseWriter, r *http.Request) {
	type running struct {
		To         string `json:"to"`
		Step       string `json:"step"`
		Done       int    `json:"done"`
		Total      int    `json:"total"`
		Bytes      int64  `json:"bytes"`
		TotalBytes int64  `json:"totalBytes"`
	}
	var out struct {
		Folder bool                  `json:"folder"` // whether there is one for a disk
		Away   bool                  `json:"away"`   // the disk that was chosen is not there
		Same   bool                  `json:"same"`   // it is the disk that the files are on
		Free   uint64                `json:"free"`
		Disk   bool                  `json:"disk"`
		Cloud  *cloudSettings        `json:"cloud"`
		Locked bool                  `json:"locked"`
		Every  string                `json:"every"`
		Next   int64                 `json:"next"`
		Last   map[string]mirrorLast `json:"last"`
		Now    *running              `json:"now"`
	}
	if s.Backup != "" {
		i, err := os.Stat(s.Backup)
		if out.Folder = err == nil && i.IsDir(); out.Folder {
			at, err := diskOf(s.Backup)
			out.Free = at.free
			for _, dir := range []string{s.Root, s.Uploads} {
				if d, err2 := diskOf(dir); err == nil && err2 == nil && d.id == at.id {
					out.Same = true
				}
			}
		}
	}
	m := &s.mirror
	m.mu.Lock()
	set := s.mirrored()
	out.Disk, out.Locked, out.Every, out.Last = set.Disk, !set.NoLock, set.Every, map[string]mirrorLast{}
	for k, v := range set.Last {
		out.Last[k] = v
	}
	if set.Cloud != nil {
		c := *set.Cloud
		c.Secret = ""
		out.Cloud = &c
	}
	if !m.next.IsZero() {
		out.Next = m.next.Unix()
	}
	if m.to != "" {
		out.Now = &running{m.to, m.now.Step, m.now.Done, m.now.Total, m.now.Bytes, m.now.TotalBytes}
	}
	m.mu.Unlock()
	out.Away = out.Disk && !s.disk().Marked()
	reply(w, out)
}

func (s *Server) setMirror(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Disk, Locked *bool
		Every        *string
	}
	if !read(w, r, &in) {
		return
	}
	if in.Every != nil && *in.Every != "" && *in.Every != "day" && *in.Every != "week" {
		refuse(w, problem("Pick every day, every week or never."))
		return
	}
	if in.Disk != nil && *in.Disk {
		if s.Backup == "" {
			refuse(w, problem("Storedit was not given a folder on another disk."))
			return
		}
		if err := s.disk().Mark(); err != nil {
			refuse(w, problem(err.Error()))
			return
		}
	}
	s.changeMirror(w, r, func(set *mirrorSettings) {
		if in.Disk != nil {
			set.Disk = *in.Disk
			delete(set.Last, "disk") // it may be another one
		}
		if in.Locked != nil {
			set.NoLock = !*in.Locked
		}
		if in.Every != nil {
			set.Every = *in.Every
		}
	})
}

func (s *Server) changeMirror(w http.ResponseWriter, r *http.Request, f func(*mirrorSettings)) {
	s.mirror.mu.Lock()
	f(s.mirrored())
	err := s.keepMirrored()
	s.armMirror()
	s.mirror.mu.Unlock()
	if err != nil {
		fail(w, err)
		return
	}
	s.mirrorStatus(w, r)
}

func (s *Server) setMirrorCloud(w http.ResponseWriter, r *http.Request) {
	var in cloudSettings
	if !read(w, r, &in) {
		return
	}
	s.mirror.mu.Lock()
	was := s.mirrored().Cloud
	s.mirror.mu.Unlock()
	if in.Secret == "" && was != nil && was.Key == strings.TrimSpace(in.Key) { // the page does not have it
		in.Secret = was.Secret
	}
	c, err := mirror.Cloud(in.Endpoint, in.Region, in.Bucket, in.Folder, in.Key, in.Secret)
	if err == nil {
		c.Wait = 200 * time.Millisecond // someone is waiting
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		err = c.Try(ctx)
		cancel()
	}
	if err != nil {
		if r.Context().Err() == nil {
			refuse(w, problem(mirrorTrouble(err)))
		}
		return
	}
	s.changeMirror(w, r, func(set *mirrorSettings) {
		now := &cloudSettings{c.Endpoint, c.InRegion(), c.Bucket, c.Folder, c.Key, c.Secret}
		if was == nil || was.Endpoint != now.Endpoint || was.Bucket != now.Bucket || was.Folder != now.Folder {
			delete(set.Last, "cloud")
		}
		set.Cloud = now
	})
}

func (s *Server) dropMirrorCloud(w http.ResponseWriter, r *http.Request) {
	s.changeMirror(w, r, func(set *mirrorSettings) { set.Cloud = nil; delete(set.Last, "cloud") })
}

func (s *Server) startMirror(w http.ResponseWriter, r *http.Request) {
	if err := s.mirrorNow(); err != nil {
		refuse(w, err)
		return
	}
	s.mirrorStatus(w, r)
}

func (s *Server) stopMirror(w http.ResponseWriter, r *http.Request) {
	s.mirror.mu.Lock()
	if s.mirror.stop != nil {
		s.mirror.stop()
	}
	s.mirror.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// ScheduleMirror has the next backup start by itself, if someone chose that.
func (s *Server) ScheduleMirror() {
	s.mirror.mu.Lock()
	defer s.mirror.mu.Unlock()
	s.mirrored()
	s.armMirror()
}

// armMirror sets the clock for the next one. The lock must be held.
func (s *Server) armMirror() {
	m := &s.mirror
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	m.next = time.Time{}
	if m.set.Every == "" || !m.set.Disk && m.set.Cloud == nil || m.to != "" || s.life().Err() != nil {
		return
	}
	at, err := time.LoadLocation(s.zoneName(s.life()))
	if err != nil {
		at = time.UTC
	}
	m.next = nextMirror(m.set.Every, m.set.Began, time.Now(), at)
	m.timer = time.AfterFunc(time.Until(m.next), func() {
		if err := s.mirrorNow(); err != nil {
			log.Printf("library backup: %v", err)
		}
	})
}

// nextMirror is 3 at night, a day or a week after the last one. One that was missed comes soon.
func nextMirror(every string, began int64, now time.Time, at *time.Location) time.Time {
	from := now
	if began > 0 {
		gap := 12 * time.Hour // one from this evening counts for tonight
		if every == "week" {
			gap += 6 * 24 * time.Hour
		}
		from = time.Unix(began, 0).Add(gap)
	}
	from = from.In(at)
	next := time.Date(from.Year(), from.Month(), from.Day(), 3, 0, 0, 0, at)
	if next.Before(from) {
		next = time.Date(from.Year(), from.Month(), from.Day()+1, 3, 0, 0, 0, at)
	}
	if soon := now.Add(5 * time.Minute); next.Before(soon) {
		return soon
	}
	return next
}

func mirrorTrouble(err error) string {
	var a mirror.Stop
	var b mirror.Trouble
	var c mirror.Down
	switch {
	case errors.As(err, &a):
		return string(a)
	case errors.As(err, &b):
		return string(b)
	case errors.As(err, &c):
		return string(c)
	}
	log.Printf("library backup: %v", err)
	return "The backup ran into a problem. The server log has the details."
}

// mirrorNow starts a backup to everything that was chosen.
func (s *Server) mirrorNow() error {
	m := &s.mirror
	m.mu.Lock()
	defer m.mu.Unlock()
	set := *s.mirrored()
	if s.life().Err() != nil {
		return s.life().Err()
	}
	if m.to != "" {
		return problem("A backup is already running.")
	}
	targets := map[string]mirror.Target{}
	if set.Disk {
		targets["disk"] = s.disk()
	}
	if c := set.Cloud; c != nil {
		t, err := mirror.Cloud(c.Endpoint, c.Region, c.Bucket, c.Folder, c.Key, c.Secret)
		if err != nil {
			return problem(mirrorTrouble(err))
		}
		targets["cloud"] = t
	}
	if len(targets) == 0 {
		return problem("Choose a disk or a cloud first.")
	}
	ctx, stop := context.WithCancel(s.life())
	began := time.Now()
	m.stop, m.now, m.to = stop, mirror.Progress{Step: "Comparing"}, "cloud"
	if set.Disk {
		m.to = "disk"
	}
	if m.timer != nil {
		m.timer.Stop()
	}
	m.next = time.Time{}
	s.going.Go(func() {
		defer stop()
		for _, to := range []string{"disk", "cloud"} {
			if t := targets[to]; t != nil && ctx.Err() == nil {
				s.mirrorTo(ctx, to, t, set.NoLock)
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.to, m.stop = "", nil
		if s.life().Err() != nil { // a restart: one that was planned starts again after it
			return
		}
		m.set.Began = began.Unix()
		if err := s.keepMirrored(); err != nil {
			log.Printf("settings of the library backup: %v", err)
		}
		s.armMirror()
	})
	return nil
}

func (s *Server) mirrorTo(ctx context.Context, to string, t mirror.Target, noLock bool) {
	m, began := &s.mirror, time.Now()
	m.mu.Lock()
	m.to, m.now = to, mirror.Progress{Step: "Comparing"}
	m.mu.Unlock()
	first, trees, notes, err := s.toMirror(ctx, noLock)
	var p mirror.Progress
	if err == nil {
		p, err = mirror.Run(ctx, first, trees, t, func(p mirror.Progress) { m.mu.Lock(); m.now = p; m.mu.Unlock() })
	}
	last := mirrorLast{At: time.Now().Unix(), Files: p.Files, Bytes: p.FilesBytes, Copied: p.Copied, Sent: p.CopiedBytes, Failed: p.Failed + len(notes), Failures: append(notes, p.Failures...)}
	switch {
	case ctx.Err() != nil:
		last.Stopped = true
	case err != nil:
		last.Error = mirrorTrouble(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	last.Good = m.set.Last[to].Good
	if err == nil && last.Failed == 0 {
		last.Good = last.At
	}
	m.set.Last[to] = last
	if err := s.keepMirrored(); err != nil {
		log.Printf("settings of the library backup: %v", err)
	}
	log.Printf("library backup to the %s: %d of %d files copied, %d failed, in %v %s", to, last.Copied, last.Files, last.Failed, time.Since(began).Round(time.Second), last.Error)
}

// toMirror lists what belongs in a backup. notes says what is missing from it.
func (s *Server) toMirror(ctx context.Context, noLock bool) (first []mirror.File, trees []mirror.Tree, notes []string, err error) {
	notes = []string{}
	// The database comes first, as everything else is of less use without it. There is one for each
	// day of the week, so that nothing has to be deleted there and a week can be gone back.
	s.copying.mu.Lock()
	if !s.copying.known || s.copying.at != s.changes(ctx) {
		err = s.copyNow(ctx)
	}
	s.copying.mu.Unlock()
	if err != nil {
		notes = append(notes, "Database: "+err.Error())
	}
	l, err := store.Copies(s.Store.Path)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, c := range l {
		if c.Why == "" {
			p := filepath.Join(filepath.Dir(s.Store.Path), "copies", c.Name)
			if i, err := os.Stat(p); err == nil {
				day := strings.ToLower(time.Unix(c.Made, 0).UTC().Weekday().String())
				first = append(first, mirror.File{Path: p, Name: mirror.Database + "/storedit-" + day + ".db", Size: i.Size(), Time: i.ModTime()})
			}
			break
		}
	}

	// Locked files that are not in .locked: they wait to be moved, or are in a media folder that is never changed.
	type place struct {
		id, root  int64
		dir, name string
	}
	locked, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (p place, err error) { return p, rows.Scan(&p.id, &p.root, &p.dir, &p.name) },
		`SELECT id, root, dir, name FROM files WHERE locked > 0`)
	if err != nil {
		return nil, nil, nil, err
	}
	apart, ids := map[string]bool{}, map[string]bool{}
	for _, p := range locked {
		apart[strconv.FormatInt(p.root, 10)+"/"+strings.TrimPrefix(p.dir+"/"+p.name, "/")] = true
		ids[strconv.FormatInt(p.id, 10)] = true
	}
	quiet := func(root int) func(string) bool {
		return func(rel string) bool { return apart[strconv.Itoa(root)+"/"+rel] || strings.HasPrefix(rel, ".locked/") }
	}
	plain := func(rel string) bool { return !strings.HasPrefix(rel[strings.LastIndex(rel, "/")+1:], ".") }
	media := quiet(store.Media)
	trees = append(trees, mirror.Tree{From: s.Root, As: mirror.Media, Quiet: media, Take: func(rel string) bool { return plain(rel) && !(noLock && media(rel)) }})

	// A media folder whose disk is away looks empty.
	var some bool
	if err := s.Store.R.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM files WHERE root = 0 AND gone = 0)`).Scan(&some); err != nil {
		return nil, nil, nil, err
	}
	if d, err := os.Open(s.Root); err != nil {
		trees = trees[:0]
		notes = append(notes, "The media folder cannot be read. Is its disk connected?")
	} else {
		if l, _ := d.Readdirnames(1); len(l) == 0 && some {
			notes = append(notes, "The media folder is empty. Is its disk connected?")
		}
		d.Close()
	}

	if there(s.Uploads) {
		up := quiet(store.Uploads)
		trees = append(trees, mirror.Tree{From: s.Uploads, As: mirror.Uploads, Quiet: up, Take: func(rel string) bool {
			top, in, _ := strings.Cut(rel, "/")
			switch top {
			case ".locked":
				return !noLock
			case ".edited": // finished videos, named after the number of their file
				id, _, _ := strings.Cut(in, "-")
				return !(noLock && ids[id])
			}
			return plain(rel) && !(noLock && up(rel)) // the other folders with a dot can be made again
		}})
	}
	return first, trees, notes, nil
}
