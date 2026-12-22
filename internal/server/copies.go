package server

import (
	"context"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"storedit/internal/store"
)

// Copies of the database: edits, albums, tags, links and accounts, which no scan
// can find again. How they are made and kept is in store/copies.go.
//
//	GET  /api/copies         ->  {copies: [{name, made, size, why}], error}, newest first
//	POST /api/copies         ->  the same, after making one
//	GET  /api/copies/{name}  ->  the file

type copying struct {
	mu     sync.Mutex // one at a time
	at     int64      // changes when the last copy was made
	known  bool       // whether at says anything: not after a start
	failed atomic.Pointer[string]
	visits atomic.Int64 // writes that only say someone was here
}

func (s *Server) changes(ctx context.Context) int64 {
	n := s.copying.visits.Load()
	return s.Store.Changes(ctx) - n
}

func (s *Server) copyNow(ctx context.Context) error {
	at := s.changes(ctx)
	err := store.MakeCopy(ctx, s.Store.Path, "")
	if err != nil {
		log.Printf("copying the database: %v", err)
		why := "The database could not be copied. The server log has the details."
		if full(err) || strings.Contains(err.Error(), "disk is full") { // the second is how SQLite says it
			why = "The server's disk is full, so the database could not be copied."
		}
		s.copying.failed.Store(&why)
		return problem(why)
	}
	s.copying.at, s.copying.known = at, true
	s.copying.failed.Store(nil)
	return nil
}

// CopyDaily makes a copy if the last one is a day old and something was written
// since. It is called after each look for new files, so it needs no clock of its own.
// It says whether everything is copied now, so that nothing is left to come back for.
func (s *Server) CopyDaily(ctx context.Context) bool {
	c := &s.copying
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil || c.known && c.at == s.changes(ctx) {
		return true
	}
	l, err := store.Copies(s.Store.Path)
	if err != nil {
		log.Printf("copies of the database: %v", err)
	}
	for _, x := range l {
		if x.Why == "" && time.Since(time.Unix(x.Made, 0)) < 24*time.Hour-10*time.Minute { // the looks are not to the minute
			return false
		}
	}
	return s.copyNow(ctx) == nil
}

func (s *Server) listCopies(w http.ResponseWriter, r *http.Request) {
	l, err := store.Copies(s.Store.Path)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"copies": l}
	if why := s.copying.failed.Load(); why != nil {
		out["error"] = *why
	}
	reply(w, out)
}

func (s *Server) makeCopy(w http.ResponseWriter, r *http.Request) {
	s.copying.mu.Lock()
	err := s.copyNow(context.WithoutCancel(r.Context()))
	s.copying.mu.Unlock()
	if err != nil {
		refuse(w, err)
		return
	}
	s.listCopies(w, r)
}

func (s *Server) sendCopy(w http.ResponseWriter, r *http.Request) {
	l, err := store.Copies(s.Store.Path)
	if err != nil {
		fail(w, err)
		return
	}
	name := r.PathValue("name")
	if !slices.ContainsFunc(l, func(c store.Copy) bool { return c.Name == name }) { // so it is only ever one of these
		http.Error(w, "This copy is no longer there.", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, filepath.Join(filepath.Dir(s.Store.Path), "copies", name))
}
