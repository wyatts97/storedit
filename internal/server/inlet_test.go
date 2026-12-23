package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/meta"
)

func writeFile(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func infoOf(w, h int) meta.Info { return meta.Info{Width: w, Height: h, Orientation: 1} }

func TestUploadLinks(t *testing.T) {
	h, s, _ := start(t)
	sam, kim := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}, locker{t, h.URL + "/api/", member(t, h.URL, "Kim")}
	boss := locker{t, h.URL + "/api/", ""}
	album := decode(t, kim.ok("POST", "albums", `{"name":"Party"}`))["id"]
	link := decode(t, sam.ok("POST", "inlets", fmt.Sprintf(`{"name":"The <b>party</b>","album":%v,"most":60000}`, album)))
	path := link["url"].(string)
	stranger := func(method, at, body string) (int, string) {
		t.Helper()
		c, b, _ := do(t, method, h.URL+path+at, body, "Cookie", "")
		return c, b
	}
	if c, b := stranger("GET", "", ""); c != 200 || !strings.Contains(b, "The &lt;b&gt;party&lt;/b&gt;") || !strings.Contains(b, "They go to Sam.") {
		t.Fatalf("the page gave %d: %s", c, b)
	}
	begin := func(name string, size int) (int, string) {
		return stranger("POST", "/files", fmt.Sprintf(`{"name":%q,"size":%d,"modified":1700000000000}`, name, size))
	}
	send := func(name string, b []byte) {
		t.Helper()
		c, x := begin(name, len(b))
		if c != 200 {
			t.Fatalf("%s gave %d %s", name, c, x)
		}
		id := decode(t, x)["id"]
		half := len(b) / 2
		if c, x := stranger("PATCH", fmt.Sprintf("/files/%v?at=0", id), string(b[:half])); c != 200 || decode(t, x)["offset"] != float64(half) {
			t.Fatalf("half gave %d %s", c, x)
		}
		if c, x := stranger("PATCH", fmt.Sprintf("/files/%v?at=0", id), "x"); c != 409 || decode(t, x)["offset"] != float64(half) {
			t.Fatalf("the wrong place gave %d %s", c, x)
		}
		if c, x := stranger("PATCH", fmt.Sprintf("/files/%v?at=%d", id, half), string(b[half:])); c != 200 || strings.TrimSpace(x) != `{"done":true}` {
			t.Fatalf("the rest gave %d %s", c, x)
		}
	}
	pic := photo(200, 100)
	send("../../a.jpg", pic)
	of := func(p locker, at string) string { return p.ok("GET", at, "") }
	files := fmt.Sprintf("albums/%v/files", album)
	if b := strings.TrimSpace(of(kim, files)); b != "[2]" || !holds(t, of(kim, "library"), 2) {
		t.Fatalf("the album has %s", b)
	}
	// Again: not a second one, and the visitor hears nothing of it.
	send("b.jpg", pic)
	if b := strings.TrimSpace(of(kim, files)); b != "[2]" {
		t.Fatalf("sent twice, the album has %s", b)
	}
	// A file that someone deleted does not come back out of the trash by it.
	kim.ok("POST", "trash", idsOf(2))
	send("c.jpg", pic)
	if !holds(t, of(kim, "trash"), 2) || holds(t, of(kim, "library"), 2) || !holds(t, of(kim, "library"), 3) {
		t.Error("a visitor changed what is in the trash")
	}

	for name, want := range map[string]int{"a.exe": 415, "song.mp3": 415, ".jpg": 415, "page.html": 415} {
		if c, _ := begin(name, 10); c != want {
			t.Errorf("%s gave %d", name, c)
		}
	}
	if c, _ := begin("a.jpg", 0); c != 422 {
		t.Errorf("an empty file gave %d", c)
	}
	x := decode(t, strings.Trim(sam.ok("GET", "inlets", ""), "[]\n"))
	got := int(x["bytes"].(float64))
	if x["files"] != 3.0 || got != 3*len(pic) || x["into"] != "Party" || x["mine"] != true {
		t.Fatalf("the link says %v", x)
	}
	// What was announced counts at once, until it is given up.
	c, b := begin("big.jpg", 60000-got-10)
	if c != 200 {
		t.Fatalf("what fits gave %d %s", c, b)
	}
	big := decode(t, b)["id"].(string)
	if c, _ := begin("more.jpg", 11); c != 413 {
		t.Errorf("too much gave %d", c)
	}
	if c, _ := sam.do("PATCH", "uploads/"+big+"?at=0", "x"); c != 404 {
		t.Errorf("its owner reached a visitor's upload: %d", c)
	}
	stranger("PATCH", "/files/"+big+"?at=0", "abc")
	if _, err := s.Store.W.Exec(`UPDATE uploads SET created = 5 WHERE id = ?`, big); err != nil {
		t.Fatal(err)
	}
	if c, _ := begin("more.jpg", 11); c != 413 {
		t.Errorf("one that still gets pieces was dropped: %d", c)
	}
	old := time.Now().Add(-2 * givenUp)
	os.Chtimes(s.partial(big), old, old)
	if c, _ := begin("more.jpg", 11); c != 200 || there(s.partial(big)) {
		t.Errorf("after giving up: %d", c)
	}

	// Whose it is.
	if b := strings.TrimSpace(kim.ok("GET", "inlets", "")); b != "[]" {
		t.Errorf("Kim sees %s", b)
	}
	at := fmt.Sprintf("inlets/%v", link["id"])
	if c, _ := kim.do("DELETE", at, ""); c != 404 {
		t.Errorf("Kim ending it gave %d", c)
	}
	if c, _, _ := do(t, "PATCH", boss.api+at, `{"name":"x"}`); c != 403 {
		t.Errorf("an admin changing it gave %d", c)
	}

	// Its password, its end.
	sam.ok("PATCH", at, `{"password":"open sesame"}`)
	if c, b := stranger("GET", "", ""); c != 200 || strings.Contains(b, "party") || !strings.Contains(b, "Password needed") {
		t.Errorf("behind a password: %d %s", c, b)
	}
	if c, _ := begin("x.jpg", 5); c != 403 {
		t.Errorf("sending without the password gave %d", c)
	}
	r := exchange(t, h.URL+path, "password=open+sesame")
	if r.code != 303 || r.head.Get("Location") != path {
		t.Fatalf("the password gave %d", r.code)
	}
	if c, _, _ := do(t, "POST", h.URL+path+"/files", `{"name":"x.jpg","size":5}`, "Cookie", cookieOf(r.head)); c != 200 {
		t.Errorf("with the password: %d", c)
	}
	sam.ok("PATCH", at, `{"password":"","most":0,"album":0}`)
	if c, b := begin("ok.jpg", 100); c != 200 {
		t.Errorf("without a limit: %d %s", c, b)
	}
	if _, err := s.Store.W.Exec(`UPDATE inlets SET ends = 5`); err != nil {
		t.Fatal(err)
	}
	if c, _ := begin("ok.jpg", 5); c != 410 {
		t.Errorf("after its end: %d", c)
	}
	if c, b := stranger("GET", "", ""); c != 404 || !strings.Contains(b, "ended") {
		t.Errorf("after its end the page gave %d", c)
	}
	if c, _, _ := do(t, "DELETE", boss.api+at, ""); c != 204 {
		t.Errorf("an admin ending it gave %d", c)
	}
	if l, _ := filepath.Glob(filepath.Join(s.Uploads, ".partial", "*")); len(l) > 0 {
		t.Errorf("left behind: %v", l)
	}
}

func TestUploadLinkIntoPrivateAlbum(t *testing.T) {
	h, _, _ := start(t)
	sam, kim := locker{t, h.URL + "/api/", member(t, h.URL, "Sam")}, locker{t, h.URL + "/api/", member(t, h.URL, "Kim")}
	album := decode(t, sam.ok("POST", "private", `{"name":"Surprise"}`))["id"]
	ask := fmt.Sprintf(`{"private":%v}`, album)
	if c, _ := kim.do("POST", "inlets", ask); c != 422 {
		t.Fatalf("a link to someone else's album gave %d", c)
	}
	path := decode(t, sam.ok("POST", "inlets", ask))["url"].(string)
	send := func(b []byte) {
		t.Helper()
		c, x, _ := do(t, "POST", h.URL+path+"/files", fmt.Sprintf(`{"name":"a.jpg","size":%d}`, len(b)), "Cookie", "")
		if c != 200 {
			t.Fatalf("%d %s", c, x)
		}
		if c, x, _ := do(t, "PATCH", fmt.Sprintf("%s%s/files/%v?at=0", h.URL, path, decode(t, x)["id"]), string(b), "Cookie", ""); c != 200 {
			t.Fatalf("%d %s", c, x)
		}
	}
	files := fmt.Sprintf("private/%v/files", album)
	send(photo(50, 40))
	if !holds(t, sam.ok("GET", files, ""), 2) || holds(t, kim.ok("GET", "library", ""), 2) {
		t.Fatal("it is not in the private album")
	}
	// What is in the library stays there when a stranger sends the same.
	u := decode(t, kim.ok("POST", "uploads", fmt.Sprintf(`{"name":"k.jpg","size":%d}`, len(photo(51, 40)))))
	kim.ok("PATCH", fmt.Sprintf("uploads/%v?at=0", u["id"]), string(photo(51, 40)))
	send(photo(51, 40))
	if !holds(t, kim.ok("GET", "library", ""), 3) || !holds(t, sam.ok("GET", files, ""), 4) {
		t.Error("a visitor's file took one out of the library")
	}
	if _, b, _ := do(t, "GET", h.URL+"/api/inlets", ""); strings.Contains(b, "Surprise") || !strings.Contains(b, `"mine":false`) {
		t.Errorf("an admin sees %s", b)
	}
	// The link ends with the album.
	sam.ok("DELETE", fmt.Sprintf("private/%v", album), "")
	if c, _, _ := do(t, "GET", h.URL+path, "", "Cookie", ""); c != 404 {
		t.Errorf("the link still opens: %d", c)
	}
	if !holds(t, kim.ok("GET", "library", ""), 2) {
		t.Error("its files did not go to the library")
	}
}
