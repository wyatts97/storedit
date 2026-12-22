package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"storedit/internal/store"
)

func waitFor(t *testing.T, what string, yes func() bool) {
	t.Helper()
	for range 200 {
		if yes() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("waited too long: " + what)
}

// While nobody is there it does not look for new files. The first visit after that starts a look.
func TestResting(t *testing.T) {
	h, s, photo := start(t)
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); s.Watch(ctx, 50*time.Millisecond) }()
	defer func() { stop(); <-ended }()
	waitFor(t, "resting", s.rest.due.Load)
	files := func() (n int) {
		s.Store.R.QueryRow(`SELECT count(*) FROM files`).Scan(&n)
		return
	}
	if err := os.WriteFile(filepath.Join(s.Root, "new.jpg"), append(bytes.Clone(photo), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	do(t, "GET", h.URL+"/api/library", "", "Cookie", "") // a stranger is no visit
	time.Sleep(300 * time.Millisecond)
	if n := files(); n != 1 {
		t.Fatalf("it looked while nobody was there: %d files", n)
	}
	if v := must(t, "GET", h.URL+"/api/status", ""); v["scanning"] != true {
		t.Error("the visitor is not told of the look")
	}
	waitFor(t, "the new file", func() bool { return files() == 2 })

	// With a rule, new files are dealt with by themselves, so it goes on looking.
	waitFor(t, "resting again", s.rest.due.Load)
	if _, err := s.Store.W.Exec(`INSERT INTO rules (kind, over, body, since) VALUES (1, 0, '{}', 999)`); err != nil {
		t.Fatal(err)
	}
	must(t, "GET", h.URL+"/api/status", "")
	waitFor(t, "a look", func() bool { return !s.busy.Load() })
	if err := os.WriteFile(filepath.Join(s.Root, "newer.jpg"), append(bytes.Clone(photo), 1, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a file for the rule", func() bool { return files() == 3 })
}

// A look that finds nothing new prepares nothing, and answers stay the same for whoever has them.
func TestNothingNew(t *testing.T) {
	h, s, _ := start(t)
	ctx := context.Background()
	s.look(ctx)
	s.look(ctx) // the first may have written what it read
	settled := s.rest.prepared.Load()
	s.look(ctx)
	if s.rest.prepared.Load() != settled {
		t.Error("it prepared again with nothing new")
	}
	for _, p := range []string{"library", "library/details", "trash"} {
		c, b, head := do(t, "GET", h.URL+"/api/"+p, "")
		tag := head.Get("ETag")
		if c != 200 || b == "" || tag == "" {
			t.Fatalf("%s: %d %q", p, c, tag)
		}
		if err := s.Rescan(ctx); err != nil {
			t.Fatal(err)
		}
		if c, _, _ := do(t, "GET", h.URL+"/api/"+p, "", "If-None-Match", tag); c != 304 {
			t.Errorf("%s was sent again: %d", p, c)
		}
	}
	// Any change is seen at once.
	_, _, head := do(t, "GET", h.URL+"/api/library/details", "")
	must(t, "PATCH", h.URL+"/api/items/1", `{"name":"Another"}`)
	if c, _, now := do(t, "GET", h.URL+"/api/library/details", "", "If-None-Match", head.Get("ETag")); c != 200 || now.Get("ETag") == head.Get("ETag") {
		t.Errorf("a new name gave %d", c)
	}
	if c, _, _ := do(t, "POST", h.URL+"/api/trash", `{"ids":[1]}`); c >= 300 {
		t.Fatal(c)
	}
	for _, p := range []string{"library", "trash"} {
		if _, b, _ := do(t, "GET", h.URL+"/api/"+p, ""); (p == "trash") != bytes.Contains([]byte(b), []byte(`"id":[1]`)) {
			t.Errorf("%s after trashing: %s", p, b)
		}
	}
}

func TestKept(t *testing.T) {
	_, s, _ := start(t)
	var k kept[int]
	n := 0
	get := func() int {
		t.Helper()
		v, err := k.get(context.Background(), s.Store, func(context.Context) (int, error) { n++; return n, nil })
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if get() != 1 || get() != 1 {
		t.Error("worked out twice")
	}
	if _, err := s.Store.W.Exec(`UPDATE files SET label = 'x'`); err != nil {
		t.Fatal(err)
	}
	if get() != 2 || get() != 2 {
		t.Error("a change was not seen, or seen twice")
	}
	var bad kept[int]
	bad.get(context.Background(), s.Store, func(context.Context) (int, error) { return 0, fmt.Errorf("no") })
	if v, err := bad.get(context.Background(), s.Store, func(context.Context) (int, error) { return 7, nil }); v != 7 || err != nil {
		t.Error("an error was kept")
	}
}

// The queue sleeps until something changes, but a rule still gets a file that was too new at first.
func TestRuleLater(t *testing.T) {
	_, s, _ := start(t)
	ctx := context.Background()
	if again, err := s.applyRules(ctx); again != 0 || err != nil {
		t.Fatalf("without rules: %v %v", again, err)
	}
	if _, err := s.Store.W.Exec(`INSERT INTO rules (kind, over, body, since) VALUES (1, 0, '{"photo":{"format":"jpeg"}}', 0)`); err != nil {
		t.Fatal(err)
	}
	jobs := func() (n int) {
		s.Store.R.QueryRow(`SELECT count(*) FROM jobs`).Scan(&n)
		return
	}
	if again, err := s.applyRules(ctx); err != nil || again <= time.Minute || again > 2*time.Minute+2*time.Second || jobs() != 0 {
		t.Fatalf("a new file: again in %v, %v, %d jobs", again, err, jobs())
	}
	if _, err := s.Store.W.Exec(`UPDATE files SET mtime = mtime - 180000000000`); err != nil {
		t.Fatal(err)
	}
	if again, err := s.applyRules(ctx); again != 0 || err != nil || jobs() != 1 {
		t.Fatalf("later: again in %v, %v, %d jobs", again, err, jobs())
	}
}

func TestOneShare(t *testing.T) {
	h, s, _ := start(t)
	made := must(t, "POST", h.URL+"/api/shares", `{"ids":[1]}`)
	one := must(t, "GET", fmt.Sprintf("%s/api/shares/%v", h.URL, made["id"]), "")
	if one["count"] != 1.0 || one["first"] != 1.0 || one["title"] != "100% sun_set" || one["url"] != made["url"] {
		t.Errorf("one link: %v", one)
	}
	if c, _, _ := do(t, "GET", h.URL+"/api/shares/99", ""); c != 404 {
		t.Errorf("no link gave %d", c)
	}
	s.Store.W.Exec(`UPDATE files SET trashed = 1`)
	if one := must(t, "GET", fmt.Sprintf("%s/api/shares/%v", h.URL, made["id"]), ""); one["count"] != 0.0 || one["first"] != 0.0 {
		t.Errorf("an empty link: %v", one)
	}
}

func TestShareList(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	list := func() (l []share) {
		t.Helper()
		c, b, _ := do(t, "GET", api+"shares", "")
		if c != 200 || !strings.HasPrefix(b, "[") {
			t.Fatalf("%d %s", c, b)
		}
		if err := json.Unmarshal([]byte(b), &l); err != nil {
			t.Fatal(err)
		}
		return
	}
	if len(list()) != 0 {
		t.Error("links from nowhere")
	}
	must(t, "POST", api+"albums", `{"name":"Trip","ids":[1]}`)
	must(t, "POST", api+"shares", `{"album":1}`)
	must(t, "POST", api+"shares", `{"album":1,"name":"Mine"}`)
	must(t, "POST", api+"shares", `{"ids":[1]}`)
	l := list()
	if len(l) != 3 || l[0].Title != "100% sun_set" || l[1].Title != "Mine" || l[2].Title != "Trip" || l[1].URL == l[2].URL {
		t.Fatalf("%+v", l)
	}
	for _, x := range l {
		if x.Count != 1 || x.First != 1 || x.Waiting == nil || !strings.HasPrefix(x.URL, "/s/") {
			t.Errorf("%+v", x)
		}
	}
	must(t, "PATCH", api+"albums/1", `{"name":"Voyage"}`)
	s.Store.W.Exec(`UPDATE files SET trashed = 1`)
	if l := list(); l[2].Title != "Voyage" || l[2].Count != 0 || l[1].Count != 0 {
		t.Errorf("after changes: %+v", l)
	}
	// One that ends leaves the list without anything being written.
	s.Store.W.Exec(`UPDATE shares SET ends = unixepoch() + 1 WHERE id = 1`)
	if len(list()) != 3 {
		t.Error("it left too soon")
	}
	time.Sleep(2100 * time.Millisecond)
	if len(list()) != 2 {
		t.Error("a link that ended is listed")
	}
}

func TestSmallerFiles(t *testing.T) {
	h, s, _ := start(t)
	var small bytes.Buffer
	z := gzip.NewWriter(&small)
	z.Write([]byte("whole"))
	z.Close()
	s.Web = fstest.MapFS{"assets/a-1.js": {Data: []byte("whole")}, "assets/a-1.js.gz": {Data: small.Bytes()}, "assets/b-1.js": {Data: []byte("only")},
		"index.html": {Data: []byte("whole")}, "index.html.gz": {Data: small.Bytes()}}
	get := func(path, accept string) (*http.Response, []byte) {
		t.Helper()
		r, _ := http.NewRequest("GET", h.URL+path, nil)
		r.Header.Set("Accept-Encoding", accept)
		a, err := http.DefaultTransport.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		b, _ := io.ReadAll(a.Body)
		return a, b
	}
	h.Config.Handler = s.Handler() // it took the files when it was made
	for _, p := range []string{"/assets/a-1.js", "/"} {
		a, b := get(p, "gzip, deflate, br")
		if a.Header.Get("Content-Encoding") != "gzip" || !bytes.Equal(b, small.Bytes()) || a.Header.Get("Vary") != "Accept-Encoding" || a.Header.Get("Content-Security-Policy") == "" || a.Header.Get("Cache-Control") == "" {
			t.Errorf("%s: %v %q", p, a.Header, b)
		}
		if a, b := get(p, "identity"); a.Header.Get("Content-Encoding") != "" || string(b) != "whole" {
			t.Errorf("%s without gzip: %v %q", p, a.Header, b)
		}
	}
	if a, b := get("/assets/b-1.js", "gzip"); a.StatusCode != 200 || a.Header.Get("Content-Encoding") != "" || string(b) != "only" {
		t.Errorf("a file that was not compressed: %v %q", a.Header, b)
	}
	if a, _ := get("/assets/gone.js", "gzip"); a.StatusCode != 404 {
		t.Errorf("a missing file gave %d", a.StatusCode)
	}
}

func TestVersionDoesNotWait(t *testing.T) {
	_, s, _ := start(t)
	a, err := s.Store.Version()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.Store.W.Begin()
	if err != nil {
		t.Fatal(err)
	}
	tx.Exec(`UPDATE files SET label = 'x'`)
	done := make(chan store.Version, 1)
	go func() { v, _ := s.Store.Version(); done <- v }()
	select {
	case v := <-done:
		if v != a {
			t.Error("a change counted before it was finished")
		}
	case <-time.After(3 * time.Second):
		t.Error("it waits for the writer")
	}
	tx.Commit()
	if v, _ := s.Store.Version(); v == a {
		t.Error("the change was not seen")
	}
}
