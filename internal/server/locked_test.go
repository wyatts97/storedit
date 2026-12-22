package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// locker is a person with a locked album, for tests.
type locker struct {
	t         *testing.T
	api, name string
}

func (l locker) do(method, path, body string) (int, string) {
	l.t.Helper()
	c, b, _ := do(l.t, method, l.api+path, body, "Cookie", l.name)
	return c, b
}

func (l locker) ok(method, path, body string) string {
	l.t.Helper()
	c, b := l.do(method, path, body)
	if c/100 != 2 {
		l.t.Fatalf("%s %s %s: %d %s", method, path, body, c, b)
	}
	return b
}

func (l locker) has(id int64) bool {
	l.t.Helper()
	return holds(l.t, l.ok("GET", "locked/files", ""), id)
}

func holds(t *testing.T, library string, id int64) bool {
	t.Helper()
	for _, x := range decode(t, library)["id"].([]any) {
		if int64(x.(float64)) == id {
			return true
		}
	}
	return false
}

func idsOf(l ...int64) string { return fmt.Sprintf(`{"ids":%s}`, pack(l)) }

func TestLockedAlbum(t *testing.T) {
	h, s, pic := start(t)
	s.Live = true
	id, other := put(t, s, "trip", "a.jpg", pic), put(t, s, "trip", "b.jpg", photo(64, 48))
	sam, kim := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}, locker{t, h.URL + "/api/", member(t, h.URL, "Kim")}
	owner := locker{t, h.URL + "/api/", ""}
	owner.name = member(t, h.URL, "Boss")
	if _, err := s.Store.W.Exec(`UPDATE users SET admin = 1 WHERE name = 'Boss'`); err != nil {
		t.Fatal(err)
	}
	s.forget()

	if c, _ := sam.do("POST", "locked/add", idsOf(id)); c != 422 {
		t.Fatalf("locking without a PIN gave %d", c)
	}
	for _, pin := range []string{"", "123", "12345", "abcd", "١٢٣٤"} {
		if c, _ := sam.do("PUT", "locked/pin", `{"pin":"`+pin+`"}`); c != 422 {
			t.Errorf("PIN %q gave %d", pin, c)
		}
	}
	sam.ok("PUT", "locked/pin", `{"pin":"0000"}`)
	sam.ok("DELETE", "locked/open", "")

	// What it takes along: an edit, a tag, an album, a favourite, a link and a copy.
	edit := decode(t, sam.ok("POST", fmt.Sprintf("items/%d/edits", id), `{"turn":1}`))["edit"]
	copied := int64(decode(t, sam.ok("POST", fmt.Sprintf("items/%d/copy", id), `{"turn":2}`))["file"].(float64))
	album := decode(t, kim.ok("POST", "albums", fmt.Sprintf(`{"name":"Trip","ids":[%d,%d]}`, id, other)))["id"]
	tag := decode(t, kim.ok("POST", "tags", fmt.Sprintf(`{"name":"secret","ids":[%d]}`, id)))["id"]
	kim.ok("POST", "favourites/add", idsOf(id, other))
	link := decode(t, kim.ok("POST", "shares", fmt.Sprintf(`{"ids":[%d,%d]}`, id, other)))
	whole := decode(t, kim.ok("POST", "shares", fmt.Sprintf(`{"album":%v}`, album)))
	from, _ := s.findItem(t.Context(), id)
	was := s.path(from)

	if b := sam.ok("POST", "locked/add", idsOf(id)); !strings.Contains(b, `"locked":2`) {
		t.Fatalf("the photo and its copy should be locked: %s", b)
	}
	s.settle(t.Context())
	i, err := s.findItem(t.Context(), id)
	if err != nil || !there(s.path(i)) || there(was) || !strings.HasPrefix(s.path(i), s.lockedRoot()) {
		t.Fatalf("it is at %s: %v", s.path(i), err)
	}
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}

	hidden := func(when string, p locker) {
		t.Helper()
		for _, id := range []int64{id, copied} {
			for path := range s.routes() {
				method, at, _ := strings.Cut(path, " ")
				if !regexp.MustCompile(`/(items|thumb|preview|file|compress|studio/file|studio/wave)/\{id\}`).MatchString(at) {
					continue
				}
				at = strings.TrimPrefix(strings.Replace(at, "{id}", fmt.Sprint(id), 1), "/api/")
				c, b := p.do(method, at, `{"name":"x","turn":1,"photo":{"format":"jpeg","quality":60}}`)
				if c != 404 && !(c == 403 && strings.Contains(b, "admin")) {
					t.Errorf("%s: %s %s gave %d %.80s", when, method, at, c, b)
				}
			}
			for _, at := range []string{"library", "trash", "library/details"} {
				if holds(t, p.ok("GET", at, ""), id) {
					t.Errorf("%s: it is in %s", when, at)
				}
			}
			in := regexp.MustCompile(fmt.Sprintf(`\b%d\b`, id))
			for _, at := range []string{"search?q=jpg", "search?q=secret", "search?q=trip", "favourites", "duplicates", fmt.Sprintf("albums/%v/files", album), fmt.Sprintf("tags/%v/files", tag),
				fmt.Sprintf("shares/%v", link["id"])} {
				b := p.ok("GET", at, "")
				if strings.HasPrefix(at, "shares") {
					b = fmt.Sprint(decode(t, b)["count"], decode(t, b)["first"])
					if !strings.HasPrefix(b, "1 ") {
						t.Errorf("%s: the link has %s files", when, b)
					}
					b = b[2:]
				}
				if in.MatchString(b) {
					t.Errorf("%s: %s has it: %s", when, at, b)
				}
			}
			if b := p.ok("GET", fmt.Sprintf("studio/media?ids=%d", id), ""); !strings.Contains(b, `"missing":true`) {
				t.Errorf("%s: the studio has it: %s", when, b)
			}
			for _, x := range []string{"trash", "trash/restore", "favourites/add", "favourites/remove", "duplicates/apart", fmt.Sprintf("tags/%v/remove", tag), fmt.Sprintf("albums/%v/remove", album)} {
				p.ok("POST", x, idsOf(id))
			}
			p.ok("POST", "dates", fmt.Sprintf(`{"ids":[%d],"how":"by","value":86400}`, id))
			p.ok("PUT", "dates", fmt.Sprintf(`{"before":[{"id":%d,"taken":5}]}`, id))
			p.ok("POST", "edits/paste", fmt.Sprintf(`{"ids":[%d],"look":{"light":50}}`, id))
			if c, _ := p.do("POST", "edits", fmt.Sprintf(`{"set":[{"file":%d,"edit":0}]}`, id)); c != 404 {
				t.Errorf("%s: going back to the original gave %d", when, c)
			}
			if c, _ := p.do("POST", "zip", idsOf(id)); c != 422 {
				t.Errorf("%s: a zip gave %d", when, c)
			}
			if c, _ := p.do("POST", "shares", idsOf(id)); c != 422 {
				t.Errorf("%s: a link gave %d", when, c)
			}
			if b := p.ok("POST", "convert", fmt.Sprintf(`{"ids":[%d],"photo":{"format":"jpeg","level":1}}`, id)); !strings.Contains(b, `"jobs":0`) {
				t.Errorf("%s: converting gave %s", when, b)
			}
			if c, _, _ := do(t, "GET", fmt.Sprintf("%s%s/%d/large.jpg", h.URL, link["url"], id), "", "Cookie", ""); c != 404 {
				t.Errorf("%s: the link shows it: %d", when, c)
			}
			if c, _, _ := do(t, "GET", fmt.Sprintf("%s%s/%d/large.jpg", h.URL, whole["url"], id), "", "Cookie", ""); c != 404 {
				t.Errorf("%s: the album's link shows it: %d", when, c)
			}
		}
		for _, x := range []string{"GET locked/files", "GET locked/details", "GET locked/search?q=jpg", "PUT locked/open", "POST locked/remove", "POST locked/delete"} {
			m, at, _ := strings.Cut(x, " ")
			if c, _ := p.do(m, at, idsOf(id)); p.name != kim.name && c != 403 {
				t.Errorf("%s: %s gave %d", when, x, c)
			}
		}
	}
	hidden("an admin", owner)
	hidden("its owner, closed", sam)
	kim.ok("PUT", "locked/pin", `{"pin":"1111"}`)
	hidden("someone with an album of their own open", kim)
	if kim.has(id) {
		t.Error("Kim's locked album has Sam's file")
	}
	kim.ok("POST", "locked/remove", idsOf(id))
	kim.ok("POST", "locked/delete", idsOf(id))

	// Open.
	if c, _ := sam.do("POST", "locked/open", `{"pin":"1111"}`); c != 403 {
		t.Fatalf("a wrong PIN gave %d", c)
	}
	sam.ok("POST", "locked/open", `{"pin":"0000"}`)
	if !sam.has(id) || !sam.has(copied) || sam.has(other) {
		t.Fatal("the open album is not right")
	}
	if b := sam.ok("GET", "locked/search?q=jpg", ""); !strings.Contains(b, fmt.Sprint(id)) || strings.Contains(b, fmt.Sprint(other)) {
		t.Errorf("searching in it gave %s", b)
	}
	at := fmt.Sprintf("items/%d", id)
	if b := decode(t, sam.ok("GET", at, "")); b["edit"] != edit || b["locked"] != true || len(b["copies"].([]any)) != 1 || b["taken"] != float64(from.Taken) {
		t.Fatalf("it changed: %v", b)
	}
	for _, x := range []string{"thumb", "preview", "file"} {
		c, _, head := do(t, "GET", fmt.Sprintf("%s/api/%s/%d?v=%d", h.URL, x, id, stamp(i.MTime, i.Edit)), "", "Cookie", sam.name)
		if c != 200 || head.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d, %s", x, c, head.Get("Cache-Control"))
		}
	}
	made := int64(decode(t, sam.ok("POST", at+"/copy", `{"turn":3}`))["file"].(float64))
	if !sam.has(made) || holds(t, kim.ok("GET", "library", ""), made) {
		t.Error("a copy of a locked file is not locked")
	}
	if c, b, _ := do(t, "GET", h.URL+decode(t, sam.ok("POST", "zip", idsOf(id)))["url"].(string), "", "Cookie", sam.name); c != 200 || !strings.HasPrefix(b, "PK") {
		t.Errorf("a zip of it gave %d", c)
	}
	if c, _ := sam.do("POST", "shares", idsOf(id)); c != 422 {
		t.Errorf("a link to an open locked file gave %d", c)
	}

	// It came from the library, so only an admin may delete it.
	if b := sam.ok("POST", "locked/delete", idsOf(id, made)); !strings.Contains(b, `"deleted":1`) || !sam.has(id) || sam.has(made) {
		t.Errorf("deleting: %s", b)
	}

	// Without use it closes.
	s.locks.mu.Lock()
	for k := range s.locks.open {
		s.locks.open[k] = time.Now().Add(-closesAfter - time.Second)
	}
	s.locks.mu.Unlock()
	hidden("its owner, after a while", sam)

	// Out again: the same place, number, edit, tag and album. Its copy stays.
	sam.ok("POST", "locked/open", `{"pin":"0000"}`)
	sam.ok("POST", "locked/remove", idsOf(id))
	s.settle(t.Context())
	if !there(was) || sam.has(id) || !sam.has(copied) {
		t.Error("it did not go back")
	}
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b := decode(t, kim.ok("GET", at, "")); b["edit"] != edit || b["dir"] != "trip" || b["favourite"] != true || len(b["albums"].([]any)) != 1 || len(b["tags"].([]any)) != 1 || len(b["copies"].([]any)) != 0 {
		t.Errorf("it is not as it was: %v", b)
	}
	if !holds(t, kim.ok("GET", "library", ""), id) {
		t.Error("it is not in the library")
	}
}

// Sandboxed, a file in the media folder is only hidden.
func TestLockingInSandbox(t *testing.T) {
	h, s, pic := start(t)
	id := put(t, s, "a", "b.jpg", pic)
	sam := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}
	sam.ok("PUT", "locked/pin", `{"pin":"1234"}`)
	sam.ok("POST", "locked/add", idsOf(id))
	s.settle(t.Context())
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !there(filepath.Join(s.Root, "a", "b.jpg")) || !sam.has(id) || holds(t, sam.ok("GET", "library", ""), id) {
		t.Fatal("it should stay in place and be hidden")
	}
	sam.ok("POST", "locked/remove", idsOf(id))
	if !holds(t, sam.ok("GET", "library", ""), id) {
		t.Fatal("it did not come back")
	}
}

// The original of a compressed file waits in the trash that everyone sees.
func TestLockingReplacedOriginals(t *testing.T) {
	h, s, pic := start(t)
	was, id := put(t, s, "a", "big.jpg", pic), put(t, s, "a", "small.jpg", photo(50, 40))
	if _, err := s.Store.W.Exec(`UPDATE files SET trashed = 9, until = 99999999999 WHERE id = ?1; UPDATE files SET source = ?1 WHERE id = ?2;
		INSERT INTO replaced (was, file, size, sample) VALUES (?1, ?2, 1, 'x')`, was, id); err != nil {
		t.Fatal(err)
	}
	sam := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}
	sam.ok("PUT", "locked/pin", `{"pin":"1234"}`)
	if !holds(t, sam.ok("GET", "trash", ""), was) {
		t.Fatal("the original should be in the trash")
	}
	sam.ok("POST", "locked/add", idsOf(id))
	if holds(t, sam.ok("GET", "trash", ""), was) || !sam.has(id) || sam.has(was) {
		t.Fatal("the original can still be seen")
	}
	sam.ok("POST", "locked/remove", idsOf(id))
	if !holds(t, sam.ok("GET", "trash", ""), was) || !holds(t, sam.ok("GET", "library", ""), id) {
		t.Fatal("they did not come back")
	}
}

func TestUploadsIntoLockedAlbum(t *testing.T) {
	h, s, _ := start(t)
	sam, kim := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}, locker{t, h.URL + "/api/", member(t, h.URL, "Kim")}
	send := func(p locker, name string, b []byte, locked bool) (id int64, duplicate bool) {
		t.Helper()
		u := decode(t, p.ok("POST", "uploads", fmt.Sprintf(`{"name":%q,"size":%d,"locked":%v}`, name, len(b), locked)))
		d := decode(t, p.ok("PATCH", fmt.Sprintf("uploads/%v?at=0", u["id"]), string(b)))
		return int64(d["file"].(float64)), d["duplicate"].(bool)
	}
	if c, _ := sam.do("POST", "uploads", `{"name":"a.jpg","size":9,"locked":true}`); c != 422 {
		t.Fatalf("without a PIN: %d", c)
	}
	sam.ok("PUT", "locked/pin", `{"pin":"1234"}`)
	b := photo(90, 60)
	id, _ := send(sam, "a.jpg", b, true)
	if !sam.has(id) || holds(t, kim.ok("GET", "library", ""), id) {
		t.Fatal("the upload is not locked")
	}
	p := filepath.Join(t.TempDir(), "x")
	os.WriteFile(p, b, 0o600)
	key, _ := sample(p, int64(len(b)))
	have := func(p locker) string {
		return p.ok("POST", "uploads/have", fmt.Sprintf(`[{"size":%d,"sample":"%s"}]`, len(b), key))
	}
	// A backup does not send Sam's own file again, and does not tell Kim about it.
	if x := have(sam); !strings.Contains(x, fmt.Sprintf(`"file":[%d]`, id)) {
		t.Errorf("Sam: %s", x)
	}
	if x := have(kim); !strings.Contains(x, `"file":[0]`) {
		t.Errorf("Kim: %s", x)
	}
	if again, dup := send(sam, "again.jpg", b, false); again != id || !dup || !sam.has(id) {
		t.Error("sending it again took it out")
	}
	hers, dup := send(kim, "hers.jpg", b, false)
	if hers == id || dup || !holds(t, kim.ok("GET", "library", ""), hers) {
		t.Error("Kim's own file was not kept")
	}
	// One that is in the library already goes from there into the locked album.
	c := photo(80, 61)
	open, _ := send(kim, "open.jpg", c, false)
	if x, dup := send(sam, "open.jpg", c, true); x != open || !dup || !sam.has(open) || holds(t, kim.ok("GET", "library", ""), open) {
		t.Error("it stayed in the library")
	}

	// Files sent straight there may be deleted by whoever did.
	at, _ := s.findItem(t.Context(), id)
	if b := sam.ok("POST", "locked/delete", idsOf(id)); !strings.Contains(b, `"deleted":1`) || there(s.path(at)) || there(filepath.Dir(s.path(at))) {
		t.Errorf("deleting: %s", b)
	}

	// Removing someone deletes what only they could open, after asking.
	var who int64
	s.Store.R.QueryRow(`SELECT id FROM users WHERE name = 'Sam'`).Scan(&who)
	s.settle(t.Context())
	at, _ = s.findItem(t.Context(), open)
	person := fmt.Sprintf("%s/api/people/%d", h.URL, who)
	if c, b, _ := do(t, "DELETE", person, ""); c != 409 {
		t.Fatalf("removing Sam gave %d %s", c, b)
	}
	if c, b, _ := do(t, "DELETE", person+"?locked=delete", ""); c != 204 || there(s.path(at)) {
		t.Fatalf("removing Sam gave %d %s", c, b)
	}
}

func TestGuessingPINs(t *testing.T) {
	h, s, _ := start(t)
	sam := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}
	sam.ok("PUT", "locked/pin", `{"pin":"1234"}`)
	if c, _ := sam.do("PUT", "locked/pin", `{"pin":"9999"}`); c != 403 {
		t.Fatalf("changing it without the old one gave %d", c)
	}
	last := 0
	for range freeTries {
		last, _ = sam.do("POST", "locked/open", `{"pin":"0000"}`)
	}
	if last != 429 {
		t.Fatalf("after %d wrong PINs: %d", freeTries, last)
	}
	if c, b := sam.do("POST", "locked/open", `{"pin":"1234"}`); c != 429 || !strings.Contains(b, "Wait 1 minute.") {
		t.Fatalf("the right one while waiting: %d %s", c, b)
	}
	if err := ResetPIN(context.Background(), s.Store, "sam"); err != nil {
		t.Fatal(err)
	}
	sam.ok("PUT", "locked/pin", `{"pin":"4321"}`)
	if ResetPIN(context.Background(), s.Store, "nobody") == nil {
		t.Error("there is no such account")
	}
	// Changing it closes the album on other devices.
	_, _, head := do(t, "POST", h.URL+"/api/session", `{"name":"Sam","password":"only for tests"}`, "Cookie", "")
	phone := locker{t, h.URL + "/api/", cookieOf(head)}
	if b := phone.ok("GET", "locked", ""); !strings.Contains(b, `"open":false`) {
		t.Errorf("open on another device: %s", b)
	}
	s.locks.mu.Lock()
	s.locks.wrong = nil
	s.locks.mu.Unlock()
	phone.ok("POST", "locked/open", `{"pin":"4321"}`)
	sam.ok("PUT", "locked/pin", `{"old":"4321","pin":"5555"}`)
	if c, _ := phone.do("GET", "locked/files", ""); c != 403 {
		t.Errorf("still open on the phone: %d", c)
	}
}

// After going back to an older copy of the database, locked files are still locked.
func TestAdoptingLockedFiles(t *testing.T) {
	h, s, pic := start(t)
	s.Live = true
	id := put(t, s, "a", "b.jpg", pic)
	sam := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}
	sam.ok("PUT", "locked/pin", `{"pin":"1234"}`)
	sam.ok("POST", "locked/add", idsOf(id))
	s.settle(t.Context())
	if _, err := s.Store.W.Exec(`UPDATE files SET root = 0, dir = 'a', locked = 0, hidden = 0, back = '' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !sam.has(id) || holds(t, sam.ok("GET", "library", ""), id) {
		t.Fatal("it is not locked any more")
	}
}
