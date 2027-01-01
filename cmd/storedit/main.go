// Storedit: store your photos and videos, and edit them in the same place.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"storedit/internal/clip"
	"storedit/internal/scan"
	"storedit/internal/server"
	"storedit/internal/store"
	"storedit/internal/thumb"
	"storedit/web"
)

// version is set when a release is built, and empty otherwise.
var version string

func main() {
	media := flag.String("media", "", "folder with your photos and videos")
	mode := flag.String("mode", "sandboxed", "sandboxed: the media folder is never changed; live: deleting and renaming change the files there too, and new files are put there")
	data := flag.String("data", "data", "folder for the index, accounts and thumbnails")
	uploads := flag.String("uploads", "", "folder where uploads and finished videos are stored (default: uploads, inside the data folder)")
	backup := flag.String("backup", "", "folder on another disk for the library backup, which an admin turns on in Settings")
	addr := flag.String("addr", "127.0.0.1:8420", "address to listen on; use 0.0.0.0:8420 to reach it from other computers")
	urls := flag.String("url", "", "public address set up in your reverse proxy, such as https://media.example.com; separate several with commas")
	gpu := flag.String("gpu", "auto", "graphics card for encoding: auto, off, vaapi (AMD and Intel on Linux), nvenc (NVIDIA), qsv (Intel) or amf (AMD)")
	every := flag.Duration("every", time.Hour, "how often to look for new files; 0 for only at the start")
	reset := flag.String("reset-password", "", "name of an account to give a new password, then exit")
	resetPIN := flag.String("reset-pin", "", "name of an account to take the PIN off its locked album, then exit")
	restore := flag.String("restore", "", "name of a database copy to go back to, then exit; list shows them")
	user := flag.String("user", "", "user and group to run as when started by root, such as 1000:1000 (not on Windows)")
	scanOnly := flag.Bool("scan", false, "scan once, print the time and exit")
	// Each can be set in the environment too, as STOREDIT_MEDIA and so on.
	flag.VisitAll(func(f *flag.Flag) {
		name := "STOREDIT_" + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
		if v := os.Getenv(name); v != "" {
			if err := f.Value.Set(v); err != nil {
				log.Fatalf("%s: %v", name, err)
			}
		}
	})
	flag.Parse()
	if err := become(*user, *backup, *data, *uploads); err != nil {
		log.Fatal(err)
	}
	if *mode != "sandboxed" && *mode != "live" {
		log.Fatalf("the mode must be sandboxed or live, not %q", *mode)
	}
	if *restore != "" {
		if err := goBack(filepath.Join(*data, "storedit.db"), *restore); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *resetPIN != "" {
		st, err := store.Open(filepath.Join(*data, "storedit.db"))
		if err == nil {
			err = server.ResetPIN(context.Background(), st, *resetPIN)
			st.Close()
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s can choose a new PIN by opening the locked album.\n", *resetPIN)
		return
	}
	if err := run(context.Background(), *media, *data, *uploads, *backup, *addr, *urls, *gpu, *reset, *mode, *every, *scanOnly); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, media, data, uploads, backup, addr, urls, gpu, reset, mode string, every time.Duration, scanOnly bool) error {
	public, err := server.ParseURLs(urls)
	if err != nil {
		return err
	}
	if reset != "" {
		st, err := store.Open(filepath.Join(data, "storedit.db"))
		if err != nil {
			return err
		}
		defer st.Close()
		p, err := server.ResetPassword(context.Background(), st, reset)
		if err == nil {
			fmt.Printf("The new password for %s is %s\nChange it after signing in.\n", reset, p)
		}
		return err
	}
	if media == "" {
		return fmt.Errorf("choose a media folder with -media")
	}
	if f, err := os.Open(media); err != nil {
		return fmt.Errorf("the media folder cannot be opened: %w", err)
	} else if _, err = f.Readdirnames(1); err != nil && err != io.EOF {
		return fmt.Errorf("the media folder cannot be read: %w", err)
	} else {
		f.Close()
	}
	if err := os.MkdirAll(data, 0o700); err != nil { // holds accounts
		return err
	}
	if f, err := os.CreateTemp(data, ".try-*"); err != nil {
		return fmt.Errorf("the data folder cannot be written to: %w", err)
	} else {
		f.Close()
		os.Remove(f.Name())
	}
	if uploads == "" {
		uploads = filepath.Join(data, "uploads")
	}
	if err := apart("uploads", uploads, "media", media); err != nil {
		return err
	}
	if backup != "" {
		for _, f := range [][2]string{{"media", media}, {"uploads", uploads}, {"data", data}} {
			if err := apart("backup", backup, f[0], f[1]); err != nil {
				return err
			}
		}
	}
	st, err := store.Open(filepath.Join(data, "storedit.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if scanOnly {
		r, err := scan.Run(ctx, st, store.Media, media, nil)
		if err != nil {
			return err
		}
		fmt.Printf("%d files in %v: %d new, %d changed, %d moved, %d removed, %d unreadable\n", r.Files, r.Took.Round(time.Millisecond), r.Added, r.Changed, r.Moved, r.Removed, r.Unreadable)
		return nil
	}

	clips := clip.Find()
	if !clips.Ready() {
		log.Print("ffmpeg and ffprobe were not both found, so videos cannot be edited and may have no thumbnails")
	} else if clip.Old(clips.FFmpeg) {
		log.Print("This ffmpeg is older than 8.1: HEIC photos from phones are not shown, and some videos cannot be edited. The Docker image has a newer one")
	}
	s := &server.Server{Store: st, Thumbs: thumb.New(filepath.Join(data, "thumbs"), clips.FFmpeg), Clips: clips, Root: media,
		Uploads: uploads, Backup: backup, Web: web.Files(), URLs: public, Life: ctx, Version: version}
	if mode == "live" {
		if f, err := os.CreateTemp(media, ".storedit-try-*"); err != nil {
			s.ReadOnly = true
			log.Printf("Live mode needs a media folder that can be written to, so Storedit runs sandboxed: %v", err)
		} else {
			f.Close()
			os.Remove(f.Name())
			s.Live = true
		}
	}
	log.Printf("Mode: %s", map[bool]string{false: "sandboxed, the media folder is never changed", true: "live, changes in Storedit change the media folder"}[s.Live])
	if err := s.Reload(ctx); err != nil { // show the last known library at once
		return err
	}
	s.ScheduleMirror()
	looking := make(chan struct{})
	go func() {
		defer close(looking)
		s.Watch(ctx, every)
	}()
	working := make(chan struct{})
	go func() {
		defer close(working)
		if err := clips.Detect(ctx, gpu); err != nil {
			log.Print(err)
		}
		if e := clips.Engine(); e != nil {
			log.Printf("Videos are encoded by %s", e)
		} else {
			log.Print("Videos are encoded by the processor")
		}
		s.Work(ctx)
	}()
	// Everything stops before the database closes. Docker waits 10 seconds in all.
	defer func() {
		stop()
		<-working
		end := time.Now().Add(3 * time.Second)
		ok := s.Settle(time.Until(end))
		select {
		case <-looking:
		case <-time.After(time.Until(end)):
			ok = false
		}
		if !ok {
			log.Print("Stopped before everything was finished. What is missing is done after the next start.")
		}
	}()
	h := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if h.Shutdown(c) != nil { // a long upload or video; an upload goes on later
			h.Close()
		}
	}()
	at := "http://" + addr
	if host, port, err := net.SplitHostPort(addr); err == nil && (host == "" || net.ParseIP(host).IsUnspecified()) {
		at = "http://ADDRESS-OF-THIS-SERVER:" + port
	}
	log.Printf("%s is at %s", strings.TrimSpace("Storedit "+version), at)
	for _, u := range public {
		log.Printf("Public address: %s", u)
	}
	code, err := s.SetupCode(ctx)
	if err != nil {
		return err
	}
	if code != "" {
		if len(public) > 0 {
			at = public[0]
		}
		log.Printf("Create your account at %s/#setup=%s", at, code)
	}
	if err := h.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	<-closed // it returns as soon as closing begins
	return nil
}

// goBack puts a copy of the database in its place, or lists the copies.
func goBack(db, name string) error {
	if name != "list" {
		if err := store.Restore(context.Background(), db, name); err != nil {
			return err
		}
		fmt.Println("The copy is back in place. What it replaced is in the copies folder too.\nStart Storedit again. Everyone has to sign in again.")
		return nil
	}
	l, err := store.Copies(db)
	if err != nil {
		return err
	}
	if len(l) == 0 {
		fmt.Println("There are no copies yet.")
	}
	for _, c := range l {
		fmt.Printf("%s  %s  %.1f MB\n", c.Name, time.Unix(c.Made, 0).Format("Mon 2 Jan 2006 15:04"), float64(c.Size)/1e6)
	}
	return nil
}

// apart refuses to store uploads inside the media folder: that folder is only
// ever read, and files in both places would show up twice. Nor can a backup be
// inside what it is a copy of.
func apart(one, first, other, second string) error {
	a, err := filepath.Abs(second)
	if err != nil {
		return err
	}
	b, err := filepath.Abs(first)
	if err != nil {
		return err
	}
	for _, p := range [][2]string{{a, b}, {b, a}} {
		if rel, err := filepath.Rel(p[0], p[1]); err == nil && filepath.IsLocal(rel) {
			return fmt.Errorf("the %s folder %q and the %s folder %q must be separate, not one inside the other", one, b, other, a)
		}
	}
	return nil
}
