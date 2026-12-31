package server

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/url"
	"reflect"
	"slices"
	"testing"
)

type difference struct {
	Tag  string
	Gone []int64
	Set  Library
	ID   []int64 // of a whole library
}

func since(t *testing.T, at, tag string) (d difference) {
	t.Helper()
	c, b, _ := do(t, "GET", at+"/api/library?since="+url.QueryEscape(tag), "")
	if c != 200 {
		t.Fatalf("asking what is different gave %d: %s", c, b)
	}
	if err := json.Unmarshal([]byte(b), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// Whatever happens to files, reading only those gives the same list as reading them all, and a page
// that applies the difference has that list too.
func TestOnlyWhatChangedIsReadAndSent(t *testing.T) {
	h, s, _ := start(t)
	ctx := t.Context()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.Store.W.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 120 {
		exec(`INSERT INTO files (root, dir, name, size, mtime, kind, w, h, taken) VALUES (?, ?, ?, 1, ?, 1, 40, 30, ?)`, i%2, fmt.Sprintf("d%d", i%7), fmt.Sprintf("%d.jpg", i), i, i/3*1000)
	}
	s.changed()
	whole := func() (l Library, tag string) {
		t.Helper()
		c, b, head := do(t, "GET", h.URL+"/api/library", "")
		if err := json.Unmarshal([]byte(b), &l); c != 200 || err != nil {
			t.Fatal(c, err)
		}
		return l, head.Get("ETag")
	}
	page, tag := whole()
	slow, slowTag := page, tag // this one only looks now and then
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 60 {
		var ids []int64
		for range 1 + r.IntN(4) {
			id := 1 + r.Int64N(121)
			ids = append(ids, id)
			switch r.IntN(6) {
			case 0:
				exec(`UPDATE files SET trashed = 1 WHERE id = ?`, id)
			case 1:
				exec(`UPDATE files SET trashed = 0, locked = 0 WHERE id = ?`, id)
			case 2:
				exec(`UPDATE files SET taken = ? WHERE id = ?`, r.Int64N(40)*1000, id)
			case 3:
				exec(`UPDATE files SET root = 1, dir = ? WHERE id = ?`, fmt.Sprintf("new%d", r.IntN(9)), id)
			case 4:
				exec(`UPDATE files SET mtime = mtime + 1000000000, h = ? WHERE id = ?`, 20+r.IntN(30), id)
			case 5:
				exec(`UPDATE files SET locked = 1, hidden = ? WHERE id = ?`, apartFrom, id)
				exec(`UPDATE files SET hidden = 0 WHERE id = ? AND locked = 0`, id)
			}
		}
		s.changed(ids...)
		apply := func(l Library, tag string) (Library, string) {
			t.Helper()
			d := since(t, h.URL, tag)
			if d.Tag == "" {
				t.Fatalf("round %d: the whole library came", round)
			}
			out := map[int64]bool{}
			for _, id := range slices.Concat(d.Gone, d.Set.ID) {
				out[id] = true
			}
			for _, id := range d.Gone {
				if !slices.Contains(l.ID, id) {
					t.Fatalf("round %d: %d is said to be gone, which this page never had", round, id)
				}
			}
			return l.with(out, d.Set), d.Tag
		}
		page, tag = apply(page, tag)
		if round%9 == 8 {
			slow, slowTag = apply(slow, slowTag)
			if !reflect.DeepEqual(slow, page) || slowTag != tag {
				t.Fatalf("round %d: after nine changes at once the list is another", round)
			}
		}
		all, err := s.list(ctx, shown)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(page, all) || tag != all.hash() {
			t.Fatalf("round %d: the page has\n%v\nand not\n%v", round, page, all)
		}
	}
	if d := since(t, h.URL, tag); d.Tag != tag || len(d.Gone)+len(d.Set.ID) != 0 {
		t.Fatalf("without a change it said %v", d)
	}
	// One it does not know, such as from before a restart, gets everything.
	if d := since(t, h.URL, `"other"`); d.Tag != "" || !slices.Equal(d.ID, page.ID) {
		t.Fatal("a page the server does not know did not get the whole library")
	}
	// The etag is the same after a restart, so what a browser kept is still good.
	s.library, s.steps = nil, nil
	if _, now := whole(); now != tag {
		t.Fatal("the same library got another etag")
	}
}

func TestAFileThatCameAndWentIsNotMentioned(t *testing.T) {
	h, s, _ := start(t)
	_, _, head := do(t, "GET", h.URL+"/api/library", "")
	if _, err := s.Store.W.Exec(`INSERT INTO files (id, dir, name, size, mtime, kind, taken) VALUES (77, '', 'x.jpg', 1, 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	s.changed(77)
	do(t, "GET", h.URL+"/api/library", "")
	if d := since(t, h.URL, head.Get("ETag")); !slices.Equal(d.Set.ID, []int64{77}) {
		t.Fatalf("a new file: %v", d)
	}
	if _, err := s.Store.W.Exec(`UPDATE files SET locked = 1, hidden = ? WHERE id = 77`, apartFrom); err != nil {
		t.Fatal(err)
	}
	s.changed(77)
	if d := since(t, h.URL, head.Get("ETag")); d.Tag == "" || len(d.Gone)+len(d.Set.ID) != 0 {
		t.Fatalf("a file that was locked since: %v", d)
	}
}
