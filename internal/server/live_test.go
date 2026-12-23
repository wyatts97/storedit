package server

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveChanges(t *testing.T) {
	h, s, pic := start(t)
	put(t, s, "a", "one.jpg", pic)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	r, _ := http.NewRequestWithContext(ctx, "GET", h.URL+"/api/live", nil)
	r.Header.Set("Cookie", cookies[h.URL])
	res, err := http.DefaultClient.Do(r)
	if err != nil || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%v %v", res, err)
	}
	defer res.Body.Close()
	said := make(chan string, 100)
	go func() {
		for l := bufio.NewScanner(res.Body); l.Scan(); {
			if n, ok := strings.CutPrefix(l.Text(), "data: "); ok {
				said <- n
			}
		}
		close(said)
	}()
	next := func(within time.Duration) string {
		select {
		case n := <-said:
			return n
		case <-time.After(within):
			return ""
		}
	}
	first := next(5 * time.Second)
	if first == "" {
		t.Fatal("it does not say where it begins")
	}
	if n := next(300 * time.Millisecond); n != "" {
		t.Fatalf("nothing changed, and it said %s", n)
	}

	// Many files at once are told of together.
	for k := range 5 {
		b := photo(60+k, 40)
		_, x, _ := do(t, "POST", h.URL+"/api/uploads", fmt.Sprintf(`{"name":"%d.jpg","size":%d}`, k, len(b)))
		do(t, "PATCH", fmt.Sprintf("%s/api/uploads/%v?at=0", h.URL, decode(t, x)["id"]), string(b))
	}
	second := next(2 * livePace)
	if second == "" || second == first {
		t.Fatalf("after uploading it said %q", second)
	}
	if n := next(livePace + time.Second); n != "" {
		t.Fatalf("five files were told of twice: %s", n)
	}

	do(t, "GET", h.URL+"/api/library", "") // as a page does

	// Files found in the media folder too, but not a look that finds nothing.
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := next(300 * time.Millisecond); n != "" {
		t.Fatalf("a scan without news said %s", n)
	}
	if err := os.WriteFile(filepath.Join(s.Root, "found.jpg"), photo(99, 70), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := next(2 * livePace); n == "" || n == second {
		t.Fatal("a file that was found was not told of")
	}
}
