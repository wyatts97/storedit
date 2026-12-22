package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/store"
)

func TestCopies(t *testing.T) {
	h, s, _ := start(t)
	ctx := context.Background()
	count := func() int {
		l, err := store.Copies(s.Store.Path)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	age := func() { // as if it were made two days ago
		l, _ := store.Copies(s.Store.Path)
		dir := filepath.Join(filepath.Dir(s.Store.Path), "copies")
		to := "storedit-" + time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02-150405") + ".db"
		if err := os.Rename(filepath.Join(dir, l[0].Name), filepath.Join(dir, to)); err != nil {
			t.Fatal(err)
		}
	}
	s.CopyDaily(ctx)
	if count() != 1 {
		t.Fatal("no first copy")
	}
	must(t, "POST", h.URL+"/api/tags", `{"name":"one"}`)
	s.CopyDaily(ctx)
	if count() != 1 {
		t.Fatal("two on one day")
	}
	age()
	s.CopyDaily(ctx)
	if count() != 2 {
		t.Fatal("no copy after a day")
	}
	// Nobody changed anything: looking for files and visits do not count.
	os.Remove(filepath.Join(filepath.Dir(s.Store.Path), "copies", must(t, "GET", h.URL+"/api/copies", "")["copies"].([]any)[1].(map[string]any)["name"].(string)))
	age()
	if _, err := s.Store.R.Exec(`SELECT 1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	s.CopyDaily(ctx)
	if count() != 1 {
		t.Fatal("a copy though nothing changed")
	}

	b := must(t, "POST", h.URL+"/api/copies", "")
	l := b["copies"].([]any)
	if len(l) != 2 || b["error"] != nil {
		t.Fatalf("copies: %v", b)
	}
	name := l[0].(map[string]any)["name"].(string)
	c, body, head := do(t, "GET", h.URL+"/api/copies/"+name, "")
	if c != 200 || !strings.HasPrefix(body, "SQLite format 3") || !strings.Contains(head.Get("Content-Disposition"), name) || head.Get("Cache-Control") != "no-store" {
		t.Fatalf("download: %d %v", c, head)
	}
	for _, n := range []string{"t.db", "..%2Ft.db", "..%5Ct.db", "storedit-2020-01-01-000000.db"} {
		if c, _, _ := do(t, "GET", h.URL+"/api/copies/"+n, ""); c != 404 {
			t.Errorf("%s gave %d", n, c)
		}
	}

	// What went wrong shows until a copy works again.
	dir := filepath.Join(filepath.Dir(s.Store.Path), "copies")
	os.Rename(dir, dir+"x")
	os.WriteFile(dir, nil, 0o600)
	if c, body, _ := do(t, "POST", h.URL+"/api/copies", ""); c != 422 || !strings.Contains(body, "could not be copied") {
		t.Fatalf("a failed copy gave %d: %s", c, body)
	}
	os.Remove(dir)
	os.Rename(dir+"x", dir)
	if b := must(t, "GET", h.URL+"/api/copies", ""); b["error"] == nil {
		t.Fatal("the failure does not show")
	}
	if b := must(t, "POST", h.URL+"/api/copies", ""); b["error"] != nil {
		t.Fatalf("it still shows: %v", b)
	}
}
