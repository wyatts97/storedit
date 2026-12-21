package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"storedit/internal/alike"
)

// drawn is a photo with something in it: the same picture for the same kind, whatever its size.
func drawn(kind, w, h, quality int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			a, b := x*12/w, y*8/h
			v := (a*a*7 + b*b*13 + a*b*(3+kind*5) + kind*a*31) % 200
			m.SetRGBA(x, y, color.RGBA{uint8(v + 20), uint8((v*3 + 40*kind) % 220), uint8(255 - v), 255})
		}
	}
	var out bytes.Buffer
	jpeg.Encode(&out, m, &jpeg.Options{Quality: quality})
	return out.Bytes()
}

func TestDuplicates(t *testing.T) {
	h, s, original := start(t)
	ctx := context.Background()
	at := time.Date(2020, 5, 6, 7, 8, 9, 0, time.UTC)
	put := func(name string, b []byte, when time.Time) {
		t.Helper()
		p := filepath.Join(s.Root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, when, when)
	}
	id := func(name string) (n int64) {
		t.Helper()
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE name = ?`, name).Scan(&n); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return
	}
	scan := func() {
		t.Helper()
		if err := s.Rescan(ctx); err != nil {
			t.Fatal(err)
		}
		s.Prepare(ctx)
	}
	type answer struct {
		Checking bool
		Groups   []duplicateGroup
	}
	found := func() answer {
		t.Helper()
		c, b, _ := do(t, "GET", h.URL+"/api/duplicates", "")
		var a answer
		if err := json.Unmarshal([]byte(b), &a); c != 200 || err != nil {
			t.Fatalf("duplicates: %d %s", c, b)
		}
		return a
	}
	post := func(what, body string) string {
		t.Helper()
		c, b, _ := do(t, "POST", h.URL+"/api/duplicates/"+what, body)
		if c >= 300 {
			t.Fatalf("%s: %d %s", what, c, b)
		}
		return b
	}

	if a := found(); !a.Checking || len(a.Groups) != 0 {
		t.Fatalf("before looking: %+v", a)
	}
	photo := drawn(1, 1200, 800, 92)
	put("trip/beach.jpg", photo, at)
	put("copies/beach (2).jpg", photo, at)
	put("chat/IMG-WA01.jpg", drawn(1, 600, 400, 60), at.AddDate(0, 1, 0))
	put("trip/hill.jpg", drawn(2, 1200, 800, 92), at)
	put("trip/burst1.jpg", drawn(3, 1200, 800, 92), at)
	put("trip/burst2.jpg", drawn(3, 1200, 800, 91), at.Add(2*time.Second)) // the next one, taken in a row
	// The same size and the same ends, but not the same in the middle.
	one, two := big(1), big(1)
	two[len(two)-edge-100] ^= 1
	put("odd/a.jpg", one, at)
	put("odd/b.jpg", two, at)
	put("odd/copy of the first.jpg", original, at)
	scan()

	a := found()
	if a.Checking || len(a.Groups) != 3 {
		t.Fatalf("found %+v", a)
	}
	group := func(name string) duplicateGroup {
		t.Helper()
		for _, g := range found().Groups {
			if slices.Contains(g.Files, id(name)) {
				return g
			}
		}
		return duplicateGroup{}
	}
	beach, twice, small := id("beach.jpg"), id("beach (2).jpg"), id("IMG-WA01.jpg")
	if g := group("beach.jpg"); !slices.Equal(g.Files, []int64{beach, twice, small}) || !slices.Equal(g.Sets, []int{0, 0, 1}) || g.Sizes[0] != int64(len(photo)) {
		t.Fatalf("the beach: %+v, want %d, %d and %d", g, beach, twice, small)
	}
	if g := group("burst1.jpg"); g.Files != nil {
		t.Fatalf("photos taken in a row are taken for duplicates: %+v", g)
	}

	// Only what is the same to the last byte goes when asked for that.
	x, y := id("a.jpg"), id("b.jpg")
	if g := group("a.jpg"); len(g.Files) != 2 || g.Sets[0] != g.Sets[1] {
		t.Fatalf("the same size and ends: %+v", g)
	}
	if b := post("keep", fmt.Sprintf(`{"keep":%d,"drop":[%d],"identical":true}`, x, y)); decode(t, b)["trashed"].([]any) == nil || len(decode(t, b)["trashed"].([]any)) != 0 {
		t.Fatalf("a file that differs in the middle was trashed: %s", b)
	}

	// The one that stays takes over what the others had.
	body := func(ids ...int64) string { b, _ := json.Marshal(ids); return string(b) }
	do(t, "POST", h.URL+"/api/albums", fmt.Sprintf(`{"name":"Summer","ids":%s}`, body(twice, small)))
	do(t, "POST", h.URL+"/api/tags", fmt.Sprintf(`{"name":"sea","ids":%s}`, body(small)))
	do(t, "POST", h.URL+"/api/favourites/add", fmt.Sprintf(`{"ids":%s}`, body(twice)))
	c, b, _ := do(t, "POST", h.URL+"/api/shares", fmt.Sprintf(`{"ids":%s}`, body(small)))
	if c != 200 {
		t.Fatalf("sharing: %d %s", c, b)
	}
	if b := post("keep", fmt.Sprintf(`{"keep":%d,"drop":[%d,%d]}`, beach, twice, small)); len(decode(t, b)["trashed"].([]any)) != 2 {
		t.Fatalf("keeping one: %s", b)
	}
	for _, q := range []string{`SELECT count(*) FROM album_files WHERE file = ?`, `SELECT count(*) FROM tag_files WHERE file = ?`,
		`SELECT count(*) FROM favourites WHERE file = ?`, `SELECT count(*) FROM share_files WHERE file = ?`} {
		var n int
		if s.Store.R.QueryRow(q, beach).Scan(&n); n != 1 {
			t.Errorf("%s: %d, want 1", q, n)
		}
	}
	if g := group("beach.jpg"); g.Files != nil {
		t.Fatalf("still a duplicate: %+v", g)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "copies", "beach (2).jpg")); err != nil {
		t.Fatalf("the file itself was touched: %v", err)
	}

	// Out of the trash they are duplicates again, unless someone said they are not.
	do(t, "POST", h.URL+"/api/trash/restore", fmt.Sprintf(`{"ids":%s}`, body(twice, small)))
	if g := group("beach.jpg"); len(g.Files) != 3 {
		t.Fatalf("after restoring: %+v", g)
	}
	post("apart", fmt.Sprintf(`{"ids":%s}`, body(small, beach, twice)))
	scan()
	if g := group("beach.jpg"); g.Files != nil {
		t.Fatalf("kept apart, but still there: %+v", g)
	}
	post("together", fmt.Sprintf(`{"ids":%s}`, body(small, beach, twice)))
	if g := group("beach.jpg"); len(g.Files) != 3 {
		t.Fatalf("after undoing: %+v", g)
	}

	// Nothing is read twice, and a changed file is looked at again.
	s.twins.seen = 0
	os.RemoveAll(s.Thumbs.Dir)
	s.seek(ctx, true)
	if made, _ := filepath.Glob(filepath.Join(s.Thumbs.Dir, "*", "*.jpg")); len(made) != 0 {
		t.Fatalf("%d pictures were read again", len(made))
	}
	put("chat/IMG-WA01.jpg", drawn(4, 600, 400, 60), at.AddDate(0, 2, 0))
	scan()
	if g := group("beach.jpg"); !slices.Equal(g.Files, []int64{beach, twice}) {
		t.Fatalf("after the small one became another picture: %+v", g)
	}

	if c, _, _ := do(t, "POST", h.URL+"/api/duplicates/keep", fmt.Sprintf(`{"keep":%d,"drop":[%d]}`, beach, beach)); c < 400 {
		t.Fatalf("keeping and dropping the same file gave %d", c)
	}
	if c, _, _ := do(t, "POST", h.URL+"/api/duplicates/keep", fmt.Sprintf(`{"keep":999,"drop":[%d]}`, beach)); c != 409 {
		t.Fatalf("keeping a file that is not there gave %d", c)
	}
}

// Every file against every other in a library of 50,000 photos of one shape.
func BenchmarkGrouping(b *testing.B) {
	l := make([]twin, 50_000)
	r := rand.New(rand.NewPCG(1, 2))
	look := make([]byte, alike.Bytes)
	for n := range l {
		for i := range look {
			look[i] = byte(r.Uint32())
		}
		l[n] = twin{id: int64(n), kind: 1, w: 4000, h: 3000, taken: int64(n) * 5000}
		l[n].look, l[n].looks = alike.Unpack(look)
	}
	for b.Loop() {
		if g := grouped(l); len(g) != 0 {
			b.Fatal(len(g))
		}
	}
}

// A copy made on purpose is not a duplicate, and a slow change from one picture
// to the next does not make one large group.
func TestGrouping(t *testing.T) {
	l := []twin{{id: 1, w: 3, h: 2, key: "a"}, {id: 2, w: 3, h: 2, key: "a", name: "longer"}, {id: 3, w: 3, h: 2}, {id: 4, w: 3, h: 2, key: "b"}}
	if g := grouped(l); len(g) != 1 || len(g[0]) != 2 || g[0][0].id != 1 {
		t.Fatalf("%+v", g)
	}
	a, b := twin{id: 1, looks: true}, twin{id: 2, looks: true, source: 1}
	if a.looksLike(&b) || b.looksLike(&a) {
		t.Fatal("a converted copy is taken for a duplicate")
	}
	if b.source = 0; !a.looksLike(&b) {
		t.Fatal("the same look is not seen")
	}
	// One size and moments apart: photos taken in a row, but the same video if it is as long.
	a, b = twin{id: 1, kind: 1, taken: 100, looks: true}, twin{id: 2, kind: 1, taken: 102, looks: true}
	if a.looksLike(&b) {
		t.Fatal("photos taken in a row are taken for duplicates")
	}
	a.kind, b.kind, a.dur, b.dur = 2, 2, 9000, 9040
	if !a.looksLike(&b) {
		t.Fatal("a compressed copy of a video is not seen")
	}
	if b.dur = 12000; a.looksLike(&b) {
		t.Fatal("a longer video is taken for a duplicate")
	}
}
