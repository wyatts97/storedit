package server

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Open pages hear at once that the library changed, so that new files show without a refresh.
// Only a number goes out, which is another one after each change. The page then asks for the
// library, as it would by itself. A page that nobody looks at closes its line.
//
//	GET /api/live  ->  events with the number, the first one straight away

type living struct {
	mu   sync.Mutex
	n    int64
	bell chan struct{} // closed at the next change
}

const (
	livePace = 2500 * time.Millisecond // between two events, as many files can arrive in a second
	liveBeat = 45 * time.Second        // proxies cut a line that says nothing for longer
	liveLong = time.Hour               // after which the page opens another, if it is still signed in
)

func (l *living) now() (int64, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.bell == nil {
		l.bell, l.n = make(chan struct{}), time.Now().UnixMilli() // never one from before a restart
	}
	return l.n, l.bell
}

func (l *living) tell() {
	l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	close(l.bell)
	l.bell = make(chan struct{})
	l.n++
}

// changed is called when the library is not what it was, after that is in the database. It is put
// together again when it is asked for. With ids, only those files can be different.
func (s *Server) changed(ids ...int64) {
	s.news.add(ids)
	s.stale.Store(true)
	s.live.tell()
}

func (s *Server) listen(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store, no-transform")
	h.Set("X-Accel-Buffering", "no") // or nginx keeps the events to itself
	out, last := http.NewResponseController(w), int64(-1)
	beat, end := time.NewTicker(liveBeat), time.After(liveLong)
	defer beat.Stop()
	var pace <-chan time.Time // while this is set, changes wait
	for {
		n, bell := s.live.now()
		if pace != nil {
			bell = nil
		} else if n != last {
			fmt.Fprintf(w, "data: %d\n\n", n)
			if last, pace, bell = n, time.After(livePace), nil; out.Flush() != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.life().Done():
			return
		case <-end:
			return
		case <-pace:
			pace = nil
		case <-bell:
		case <-beat.C:
			fmt.Fprint(w, ":\n\n")
			if out.Flush() != nil {
				return
			}
		}
	}
}
