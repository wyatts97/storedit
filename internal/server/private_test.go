package server

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestPrivateAlbums(t *testing.T) {
	h, s, pic := start(t)
	s.Live = true
	id, other, third := put(t, s, "trip", "a.jpg", pic), put(t, s, "trip", "b.jpg", photo(64, 48)), put(t, s, "trip", "c.jpg", photo(65, 48))
	sam, kim := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}, locker{t, h.URL + "/api/", member(t, h.URL, "Kim")}
	owner := locker{t, h.URL + "/api/", ""}
	owner.name = member(t, h.URL, "Boss")
	if _, err := s.Store.W.Exec(`UPDATE users SET admin = 1 WHERE name = 'Boss'`); err != nil {
		t.Fatal(err)
	}
	s.forget()
	link := decode(t, kim.ok("POST", "shares", fmt.Sprintf(`{"ids":[%d,%d]}`, id, other)))
	copied := int64(decode(t, sam.ok("POST", fmt.Sprintf("items/%d/copy", id), `{"turn":2}`))["file"].(float64))
	from, _ := s.findItem(t.Context(), id)
	was := s.path(from)

	a := decode(t, sam.ok("POST", "private", fmt.Sprintf(`{"name":"Gifts","ids":[%d]}`, id)))
	if a["moved"] != 2.0 { // with its copy
		t.Fatalf("made %v", a)
	}
	b := decode(t, kim.ok("POST", "private", fmt.Sprintf(`{"name":"gifts","ids":[%d]}`, third)))
	if b["id"] == a["id"] || b["name"] != "gifts" {
		t.Fatalf("Kim's album is Sam's: %v", b)
	}
	gifts := fmt.Sprintf("private/%v", a["id"])
	in := func(p locker, album string, id int64) bool {
		t.Helper()
		return holds(t, p.ok("GET", album+"/files", ""), id)
	}
	if !in(sam, gifts, id) || !in(sam, gifts, copied) || in(sam, gifts, third) {
		t.Fatal("the album does not have the right files")
	}
	if l := sam.ok("GET", "private", ""); !strings.Contains(l, `"name":"Gifts","count":2`) || strings.Contains(l, "gifts") {
		t.Fatalf("Sam's albums: %s", l)
	}
	s.settle(t.Context())
	i, _ := s.findItem(t.Context(), id)
	if there(was) || !strings.HasPrefix(s.path(i), s.lockedRoot()) {
		t.Fatalf("it is at %s", s.path(i))
	}
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}

	for _, p := range []locker{kim, owner} {
		for path := range s.routes() {
			method, at, _ := strings.Cut(path, " ")
			at = strings.TrimPrefix(at, "/api/")
			switch {
			case regexp.MustCompile(`^(items|thumb|preview|file|compress|studio/file|studio/wave)/\{id\}`).MatchString(at):
				at = strings.Replace(at, "{id}", fmt.Sprint(id), 1)
			case strings.HasPrefix(at, "private/{id}"):
				at = strings.Replace(at, "{id}", fmt.Sprint(a["id"]), 1)
			default:
				continue
			}
			c, x := p.do(method, at, fmt.Sprintf(`{"name":"x","turn":1,"photo":{"format":"jpeg","quality":60},"ids":[%d]}`, id))
			if c != 404 && !(c == 403 && strings.Contains(x, "admin")) {
				t.Errorf("%s %s gave %d %.80s", method, at, c, x)
			}
		}
		for _, at := range []string{"library", "trash", "library/details"} {
			if holds(t, p.ok("GET", at, ""), id) {
				t.Errorf("it is in %s", at)
			}
		}
		if c, _ := p.do("POST", "zip", idsOf(id)); c != 422 {
			t.Errorf("a zip gave %d", c)
		}
		p.ok("POST", "private", fmt.Sprintf(`{"name":"Mine","ids":[%d]}`, id)) // taking it
		if !in(sam, gifts, id) {
			t.Fatal("someone else took it")
		}
	}
	if holds(t, sam.ok("GET", "library", ""), id) {
		t.Error("its owner still has it in the library")
	}
	if c, _, _ := do(t, "GET", fmt.Sprintf("%s%s/%d/large.jpg", h.URL, link["url"], id), "", "Cookie", ""); c != 404 {
		t.Errorf("a link still shows it: %d", c)
	}

	// No PIN is needed for it, and it does not open the locked album.
	at := fmt.Sprintf("items/%d", id)
	if x := decode(t, sam.ok("GET", at, "")); x["dir"] != "Gifts" || x["locked"] != true {
		t.Errorf("its details say %v in %v", x["locked"], x["dir"])
	}
	for _, x := range []string{"private/0/files", "private/-1/files", "private/x/files", "private/99/files"} {
		if c, _ := sam.do("GET", x, ""); c != 404 {
			t.Errorf("%s gave %d", x, c)
		}
	}
	made := int64(decode(t, sam.ok("POST", at+"/copy", `{"turn":3}`))["file"].(float64))
	if !in(sam, gifts, made) {
		t.Error("a copy is somewhere else")
	}
	c, zip, _ := do(t, "GET", h.URL+decode(t, sam.ok("POST", "zip", idsOf(id)))["url"].(string), "", "Cookie", sam.name)
	if c != 200 || !strings.HasPrefix(zip, "PK") {
		t.Errorf("a zip of it gave %d", c)
	}
	if c, _ := sam.do("POST", "shares", idsOf(id)); c != 422 {
		t.Errorf("a link to it gave %d", c)
	}
	if x := sam.ok("GET", gifts+"/search?q=jpg", ""); !strings.Contains(x, fmt.Sprint(id)) || strings.Contains(x, fmt.Sprint(other)) {
		t.Errorf("searching gave %s", x)
	}
	if x := sam.ok("GET", "search?q=jpg", ""); regexp.MustCompile(fmt.Sprintf(`\b%d\b`, id)).MatchString(x) {
		t.Errorf("searching the library finds it: %s", x)
	}

	// From one to another, to the locked album, and back only while that is open.
	cards := fmt.Sprintf("private/%v", decode(t, sam.ok("POST", "private", fmt.Sprintf(`{"name":"Cards","ids":[%d]}`, id)))["id"])
	if in(sam, gifts, id) || !in(sam, cards, id) {
		t.Error("it did not move to the other album")
	}
	sam.ok("PUT", "locked/pin", `{"pin":"1234"}`)
	sam.ok("POST", "locked/add", idsOf(id))
	if in(sam, cards, id) || !sam.has(id) {
		t.Error("it did not move to the locked album")
	}
	sam.ok("DELETE", "locked/open", "")
	sam.ok("POST", "private", fmt.Sprintf(`{"name":"Cards","ids":[%d]}`, id))
	if in(sam, cards, id) {
		t.Error("it came out of a closed locked album")
	}
	sam.ok("POST", "locked/open", `{"pin":"1234"}`)
	sam.ok("POST", "private", fmt.Sprintf(`{"name":"Cards","ids":[%d]}`, id))
	sam.ok("DELETE", "locked/open", "")
	if !in(sam, cards, id) {
		t.Error("it did not come out of the open locked album")
	}

	if c, _ := kim.do("POST", "private", fmt.Sprintf(`{"id":%v,"ids":[%d]}`, a["id"], third)); c != 404 {
		t.Errorf("putting one in Sam's album gave %d", c)
	}
	if x := sam.ok("POST", "private", fmt.Sprintf(`{"id":%v,"ids":[%d]}`, a["id"], other)); !strings.Contains(x, `"moved":1`) || !in(sam, gifts, other) {
		t.Errorf("by its number: %s", x)
	}
	if c, _ := sam.do("PATCH", cards, `{"name":"gifts"}`); c != 422 {
		t.Errorf("a name twice gave %d", c)
	}
	sam.ok("PATCH", cards, `{"name":"Letters"}`)

	// Removing the album puts everything back where it was.
	sam.ok("DELETE", cards, "")
	s.settle(t.Context())
	if !there(was) || !holds(t, kim.ok("GET", "library", ""), id) {
		t.Error("it did not go back")
	}
	if c, _ := sam.do("GET", cards+"/files", ""); c != 404 {
		t.Errorf("the album is still there: %d", c)
	}
	// What was on its way to it does not end up where everyone sees it.
	x, err := s.keepLocked(context.Background(), i.locked, 99, func() string { p := t.TempDir() + "/x"; writeFile(t, p, photo(33, 44)); return p }(), "late.jpg", infoOf(33, 44))
	if err != nil {
		t.Fatal(err)
	}
	sam.ok("POST", "locked/open", `{"pin":"1234"}`)
	if holds(t, sam.ok("GET", "library", ""), x) || !sam.has(x) {
		t.Error("a late file is not in the locked album")
	}
}

func TestUploadsIntoPrivateAlbum(t *testing.T) {
	h, _, _ := start(t)
	sam, kim := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}, locker{t, h.URL + "/api/", member(t, h.URL, "Kim")}
	album := decode(t, sam.ok("POST", "private", `{"name":"Mine"}`))["id"]
	b := photo(70, 60)
	ask := fmt.Sprintf(`{"name":"a.jpg","size":%d,"private":%v}`, len(b), album)
	if c, _ := kim.do("POST", "uploads", ask); c != 404 {
		t.Fatalf("sending to someone else's album gave %d", c)
	}
	u := decode(t, sam.ok("POST", "uploads", ask))
	id := int64(decode(t, sam.ok("PATCH", fmt.Sprintf("uploads/%v?at=0", u["id"]), string(b)))["file"].(float64))
	if !holds(t, sam.ok("GET", fmt.Sprintf("private/%v/files", album), ""), id) || holds(t, sam.ok("GET", "library", ""), id) {
		t.Fatal("it is not in the album")
	}
	if x := sam.ok("POST", fmt.Sprintf("private/%v/delete", album), idsOf(id)); !strings.Contains(x, `"deleted":1`) {
		t.Fatalf("deleting: %s", x)
	}
}
