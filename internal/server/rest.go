package server

import (
	"context"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"storedit/internal/store"
)

// Storedit rests while nobody uses it. It looks for new files as often as it was
// told to while someone does, and after a quiet time as soon as someone comes back.

type resting struct {
	due   atomic.Bool // the next visit starts a look for new files
	once  sync.Once
	visit chan struct{}
	soon  atomic.Bool // the queue is about to look again

	prepared atomic.Pointer[store.Version] // the database at the last Prepare
}

func (q *resting) door() chan struct{} {
	q.once.Do(func() { q.visit = make(chan struct{}, 1) })
	return q.visit
}

// Watch looks for new files until ctx ends, or once when every is 0.
func (s *Server) Watch(ctx context.Context, every time.Duration) {
	for first := true; ; first = false {
		s.look(ctx)
		if first {
			s.finishZone(ctx)
		}
		copied := s.CopyDaily(ctx)
		if every <= 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		if s.hasRules(ctx) { // someone wants new files dealt with by themselves
			continue
		}
		s.rest.due.Store(true)
		for back := false; !back; {
			var later <-chan time.Time
			if !copied { // the last changes still get their copy, even if nobody comes back
				later = time.After(every)
			}
			select {
			case <-ctx.Done():
				return
			case <-s.rest.door():
				back = true
			case <-later:
				copied = s.CopyDaily(ctx)
			}
		}
	}
}

func (s *Server) look(ctx context.Context) {
	if err := s.Rescan(ctx); err != nil && ctx.Err() == nil {
		log.Printf("scan: %v", err)
	}
	at, err := s.Store.Version()
	if was := s.rest.prepared.Load(); err == nil && was != nil && *was == at {
		return // nothing at all has changed
	}
	s.Prepare(ctx)
	if ctx.Err() == nil && err == nil {
		s.rest.prepared.Store(&at)
	}
}

// visited is called with everything that someone who is signed in asks for.
func (s *Server) visited(r *http.Request) {
	if s.rest.due.CompareAndSwap(true, false) {
		s.busy.Store(true) // so that this page follows it
		s.rest.door() <- struct{}{}
	}
	// Rules and links may be about what is changed now. The queue looks a moment later, once for many changes.
	if r.Method != http.MethodGet && s.rest.soon.CompareAndSwap(false, true) {
		time.AfterFunc(5*time.Second, func() {
			s.rest.soon.Store(false)
			s.ring()
		})
	}
}

func (s *Server) hasRules(ctx context.Context) (yes bool) {
	s.Store.R.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM rules)`).Scan(&yes)
	return
}
