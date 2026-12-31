package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/store"
)

func decode(t *testing.T, b string) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal([]byte(b), &m); err != nil {
		t.Fatalf("%v in %q", err, b)
	}
	return m
}

func cookieOf(h http.Header) string {
	c, _, _ := strings.Cut(h.Get("Set-Cookie"), ";")
	return c
}

func TestNothingOpensWithoutSigningIn(t *testing.T) {
	h, s, _ := start(t)
	for route := range s.routes() {
		method, path, _ := strings.Cut(route, " ")
		if c, b, _ := do(t, method, h.URL+strings.ReplaceAll(path, "{id}", "1"), `{}`, "Cookie", ""); c != 401 {
			t.Errorf("%s gave %d: %s", route, c, b)
		}
		if c, _, _ := do(t, method, h.URL+strings.ReplaceAll(path, "{id}", "1"), `{}`, "Cookie", "storedit=guess"); c != 401 {
			t.Errorf("%s with a made-up cookie gave %d", route, c)
		}
	}
}

func TestAccounts(t *testing.T) {
	h, s, _ := start(t) // signed in as the first account, an admin
	api := h.URL + "/api/"
	if c, _, _ := do(t, "POST", api+"setup", `{"code":"x","name":"b","password":"long enough one"}`); c != 409 {
		t.Fatalf("a second setup gave %d", c)
	}
	if c, b, _ := do(t, "POST", api+"people", `{"name":"Sam","password":"short"}`); c != 422 || !strings.Contains(b, "10") {
		t.Fatalf("a short password gave %d %s", c, b)
	}
	if c, _, _ := do(t, "POST", api+"people", `{"name":"Sam","password":"sams password"}`); c != 200 {
		t.Fatalf("adding a person gave %d", c)
	}
	if c, _, _ := do(t, "POST", api+"people", `{"name":"sam","password":"sams password"}`); c != 422 {
		t.Fatalf("the same name again gave %d", c)
	}

	c, _, head := do(t, "POST", api+"session", `{"name":"SAM","password":"sams password"}`, "Cookie", "", "Origin", h.URL)
	sam := cookieOf(head)
	if c != 200 || !strings.Contains(head.Get("Set-Cookie"), "HttpOnly") || strings.Contains(head.Get("Set-Cookie"), "Secure") {
		t.Fatalf("signing in gave %d, %s", c, head.Get("Set-Cookie"))
	}
	if c, _, _ := do(t, "GET", api+"library", "", "Cookie", sam); c != 200 {
		t.Fatalf("Sam cannot see the library: %d", c)
	}
	for _, route := range []string{"GET people", "POST people", "DELETE people/1", "PUT people/1/password", "POST trash/delete", "GET copies", "POST copies", "GET copies/x", "GET mirror", "PUT mirror", "POST mirror", "DELETE mirror", "PUT mirror/cloud", "DELETE mirror/cloud"} {
		m, p, _ := strings.Cut(route, " ")
		if c, _, _ := do(t, m, api+p, `{"password":"a new password"}`, "Cookie", sam); c != 403 {
			t.Errorf("Sam is no admin, but %s gave %d", route, c)
		}
	}

	// Changing a password signs out the other places.
	_, _, head = do(t, "POST", api+"session", `{"name":"Sam","password":"sams password"}`, "Cookie", "")
	phone := cookieOf(head)
	if c, _, _ := do(t, "PUT", api+"password", `{"old":"wrong password","new":"another password"}`, "Cookie", sam); c != 403 {
		t.Fatalf("a wrong old password gave %d", c)
	}
	if c, _, _ := do(t, "PUT", api+"password", `{"old":"sams password","new":"another password"}`, "Cookie", sam); c != 204 {
		t.Fatalf("changing the password gave %d", c)
	}
	if c, _, _ := do(t, "GET", api+"library", "", "Cookie", sam); c != 200 {
		t.Fatalf("Sam was signed out here too: %d", c)
	}
	if c, _, _ := do(t, "GET", api+"library", "", "Cookie", phone); c != 401 {
		t.Fatalf("the phone is still signed in: %d", c)
	}

	if c, _, _ := do(t, "DELETE", api+"people/1", ""); c != 422 {
		t.Fatalf("removing yourself gave %d", c)
	}
	do(t, "DELETE", api+"people/2", "")
	if c, _, _ := do(t, "GET", api+"library", "", "Cookie", sam); c != 401 {
		t.Fatalf("a removed person still gets %d", c)
	}

	p, err := ResetPassword(context.Background(), s.Store, "owner")
	if err != nil {
		t.Fatal(err)
	}
	c, _, head = do(t, "POST", api+"session", `{"name":"Owner","password":"`+p+`"}`, "Cookie", "", "Origin", "https://media.example.com", "Sec-Fetch-Site", "same-origin")
	if c != 200 || !strings.Contains(head.Get("Set-Cookie"), "Secure") {
		t.Fatalf("the reset password gave %d, %s", c, head.Get("Set-Cookie"))
	}
	do(t, "DELETE", api+"session", "", "Cookie", cookieOf(head))
	if c, _, _ := do(t, "GET", api+"library", "", "Cookie", cookieOf(head)); c != 401 {
		t.Fatalf("after signing out: %d", c)
	}
}

func TestGuessingIsSlowedDown(t *testing.T) {
	h, s, _ := start(t)
	try := func(password, from string) int {
		c, _, _ := do(t, "POST", h.URL+"/api/session", `{"name":"owner","password":"`+password+`"}`, "Cookie", "", "X-Forwarded-For", from)
		return c
	}
	s.URLs = []string{"https://media.example.com"} // behind a proxy
	for i := range tries {
		// Only the last address is the proxy's word; the rest can be made up.
		if c := try("wrong", fmt.Sprintf("10.0.0.%d, 203.0.113.9", i)); c != 403 {
			t.Fatalf("try %d gave %d", i, c)
		}
	}
	if c := try(ownerPassword, "203.0.113.9"); c != 429 {
		t.Fatalf("after %d wrong tries: %d", tries, c)
	}
	if c := try(ownerPassword, "203.0.113.10"); c != 200 {
		t.Fatalf("someone else is blocked too: %d", c)
	}

	// Without a proxy nobody can be believed about their address.
	h, _, _ = start(t)
	last := 0
	for i := range tries { // starting took one
		last = try("wrong", fmt.Sprintf("203.0.113.%d", i))
	}
	if last != 429 {
		t.Fatalf("made-up addresses got past the limit: %d", last)
	}
}

func photo(w, h int) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil)
	return b.Bytes()
}

func TestUploadsResume(t *testing.T) {
	h, s, original := start(t)
	up := h.URL + "/api/uploads"
	begin := func(name string, size int) (string, int) {
		t.Helper()
		c, b, _ := do(t, "POST", up, fmt.Sprintf(`{"name":%q,"size":%d,"modified":1700000000000}`, name, size))
		if c != 200 {
			t.Fatalf("starting %s gave %d %s", name, c, b)
		}
		m := decode(t, b)
		return m["id"].(string), int(m["offset"].(float64))
	}
	data := photo(300, 200)
	id, _ := begin(`C:\fake\..\..\trip.jpg`, len(data))
	if c, b, _ := do(t, "PATCH", up+"/"+id+"?at=0", string(data[:400])); c != 200 || decode(t, b)["offset"] != 400.0 {
		t.Fatalf("first piece: %d %s", c, b)
	}
	if c, b, _ := do(t, "PATCH", up+"/"+id+"?at=0", string(data[:400])); c != 409 || decode(t, b)["offset"] != 400.0 {
		t.Fatalf("sending it twice: %d %s", c, b)
	}

	// A connection that breaks halfway keeps what arrived.
	u, _ := url.Parse(h.URL)
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "PATCH /api/uploads/%s?at=400 HTTP/1.1\r\nHost: x\r\nCookie: %s\r\nContent-Length: %d\r\n\r\n%s", id, cookies[h.URL], len(data)-400, data[400:500])
	time.Sleep(200 * time.Millisecond)
	conn.Close()
	time.Sleep(200 * time.Millisecond)
	again, at := begin("trip.jpg", len(data))
	if again != id || at != 500 {
		t.Fatalf("after a broken connection: %s at %d, want %s at 500", again, at, id)
	}
	c, b, _ := do(t, "PATCH", up+"/"+id+"?at=500", string(data[500:]))
	if m := decode(t, b); c != 200 || m["done"] != true || m["duplicate"] != false {
		t.Fatalf("last piece: %d %s", c, b)
	}
	got, err := os.ReadFile(filepath.Join(s.Uploads, "2023", "11", "trip.jpg"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("the stored file: %v, %d bytes", err, len(got))
	}
	if _, b, _ := do(t, "GET", h.URL+"/api/library", ""); !strings.Contains(b, `"Uploads/2023/11"`) {
		t.Fatalf("the upload is not in the library: %s", b)
	}

	send := func(name string, data []byte) map[string]any {
		t.Helper()
		id, at := begin(name, len(data))
		c, b, _ := do(t, "PATCH", fmt.Sprintf("%s/%s?at=%d", up, id, at), string(data[at:]))
		if c != 200 {
			t.Fatalf("%s: %d %s", name, c, b)
		}
		return decode(t, b)
	}
	if m := send("again.jpg", data); m["duplicate"] != true {
		t.Fatalf("the same picture again: %v", m)
	}
	if m := send("from the folder.jpg", original); m["duplicate"] != true || m["file"] != 1.0 {
		t.Fatalf("a picture already in the media folder: %v", m)
	}
	other := photo(301, 200)
	if m := send("trip.jpg", other); m["duplicate"] != false {
		t.Fatalf("a different picture with the same name: %v", m)
	}
	if _, err := os.Stat(filepath.Join(s.Uploads, "2023", "11", "trip (2).jpg")); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil || s.last.Added+s.last.Changed+s.last.Removed != 0 {
		t.Fatalf("a scan after uploading: %+v %v", s.last, err)
	}

	for name, want := range map[string]int{"run.exe": 415, ".jpg": 415, "": 415} {
		if c, _, _ := do(t, "POST", up, fmt.Sprintf(`{"name":%q,"size":5}`, name)); c != want {
			t.Errorf("%q gave %d", name, c)
		}
	}
	id, _ = begin("big.jpg", 10)
	if c, _, _ := do(t, "PATCH", up+"/"+id+"?at=0", strings.Repeat("x", 11)); c != 400 {
		t.Errorf("too much data gave %d", c)
	}
	do(t, "POST", h.URL+"/api/people", `{"name":"Sam","password":"sams password"}`)
	_, _, head := do(t, "POST", h.URL+"/api/session", `{"name":"Sam","password":"sams password"}`, "Cookie", "")
	if c, _, _ := do(t, "PATCH", up+"/"+id+"?at=0", "x", "Cookie", cookieOf(head)); c != 404 {
		t.Errorf("someone else's upload gave %d", c)
	}
	do(t, "DELETE", up+"/"+id, "")
	if left, _ := os.ReadDir(filepath.Join(s.Uploads, ".partial")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestOrganising(t *testing.T) {
	h, s, original := start(t)
	api := h.URL + "/api/"
	must := func(method, path, body string, want int) string {
		t.Helper()
		c, b, _ := do(t, method, api+path, body)
		if c != want {
			t.Fatalf("%s %s gave %d: %s", method, path, c, b)
		}
		return strings.TrimSpace(b)
	}
	must("POST", "studio/picture?name=cut.png", string(picture(t, 4, 4)), 200) // file 2, Storedit's own
	must("POST", "albums", `{"name":"  Summer   trip ","ids":[1,2,99]}`, 200)
	must("POST", "albums", `{"name":"summer TRIP","ids":[1]}`, 200) // the same album
	if b := must("GET", "albums", "", 200); !strings.HasPrefix(b, `[{"id":1,"name":"Summer trip","count":2,"mine":true,"cover":`) || strings.Count(b, `"id"`) != 1 {
		t.Fatalf("albums: %s", b)
	}
	must("POST", "tags", `{"name":"beach","ids":[1]}`, 200)
	must("POST", "favourites/add", `{"ids":[1]}`, 204)
	m := decode(t, must("GET", "items/1", "", 200))
	if m["favourite"] != true || m["uploaded"] != false || len(m["tags"].([]any)) != 1 || len(m["albums"].([]any)) != 1 {
		t.Fatalf("details: %v", m)
	}
	if b := must("GET", "search?q=bea", "", 200); b != "[1]" {
		t.Fatalf("searching for a tag: %s", b)
	}
	other := fmt.Sprintf("albums/%v", decode(t, must("POST", "albums", `{"name":"Other"}`, 200))["id"])
	must("PATCH", other, `{"name":"Summer trip"}`, 422)
	must("PATCH", other, `{"name":"Winter"}`, 204)
	must("POST", "albums/1/remove", `{"ids":[2]}`, 204)
	if b := must("GET", "albums/1/files", "", 200); b != "[1]" {
		t.Fatalf("after taking one out: %s", b)
	}

	must("POST", "trash", `{"ids":[1,2]}`, 204)
	if b := must("GET", "library", "", 200); !strings.Contains(b, `"id":[]`) {
		t.Fatalf("the library still shows trash: %s", b)
	}
	if b := must("GET", "trash", "", 200); !strings.Contains(b, `"id":[2,1]`) {
		t.Fatalf("trash: %s", b)
	}
	must("POST", "trash/restore", `{"ids":[2]}`, 204)
	// File 2 is not in the trash, so it may not go.
	if b := must("POST", "trash/delete", `{"ids":[2]}`, 200); b != `{"deleted":[],"removed":[]}` {
		t.Fatalf("deleted %s", b)
	}
	must("POST", "trash", `{"ids":[2]}`, 204)
	if b := must("POST", "trash/delete", `{"ids":[2]}`, 200); b != `{"deleted":[2],"removed":[]}` {
		t.Fatalf("deleted %s", b)
	}
	if _, err := os.Stat(filepath.Join(s.Uploads, "Designs", "cut.png")); !os.IsNotExist(err) {
		t.Fatalf("the upload is still there: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(s.Root, "100% sun_set.jpg")); err != nil || !bytes.Equal(b, original) {
		t.Fatalf("a file in the media folder was touched: %v", err)
	}
	must("POST", "trash/restore", `{"ids":[1]}`, 204)
	if m := decode(t, must("GET", "items/1", "", 200)); len(m["tags"].([]any)) != 1 {
		t.Fatalf("restoring lost the tags: %v", m)
	}
	must("DELETE", "tags/1", "", 204)
	must("GET", "file/1", "", 200)
}

func TestScreenSizedPictures(t *testing.T) {
	h, s, original := start(t)
	if _, b, _ := do(t, "GET", h.URL+"/api/preview/1", ""); b != string(original) {
		t.Fatal("a small photo should be sent as it is")
	}
	if err := os.WriteFile(filepath.Join(s.Root, "big.jpg"), photo(3000, 4000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, b, _ := do(t, "GET", h.URL+"/api/preview/2", "")
	if c, err := jpeg.DecodeConfig(strings.NewReader(b)); err != nil || c.Width != 1440 || c.Height != 1920 {
		t.Fatalf("got %d by %d, %v", c.Width, c.Height, err)
	}
	s.Prepare(context.Background())
	made, _ := filepath.Glob(filepath.Join(s.Thumbs.Dir, "*", "*.jpg"))
	if len(made) != 3 { // two small, one large
		t.Fatalf("pictures: %v", made)
	}
	do(t, "GET", h.URL+"/api/thumb/2", "")
	os.Remove(filepath.Join(s.Root, "big.jpg"))
	s.Rescan(context.Background())
	s.Prepare(context.Background())
	if made, _ = filepath.Glob(filepath.Join(s.Thumbs.Dir, "*", "*.jpg")); len(made) != 1 {
		t.Fatalf("pictures of a file that is gone were kept: %v", made)
	}
}

// A database from phase 0 keeps its file ids and projects.
func TestOlderDatabase(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE files (id INTEGER PRIMARY KEY, dir TEXT NOT NULL, name TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL,
		kind INTEGER NOT NULL, w INTEGER NOT NULL DEFAULT 0, h INTEGER NOT NULL DEFAULT 0, orient INTEGER NOT NULL DEFAULT 1, dur INTEGER NOT NULL DEFAULT 0,
		taken INTEGER NOT NULL, UNIQUE (dir, name));
		CREATE INDEX files_taken ON files (taken DESC, id DESC);
		CREATE TABLE projects (id TEXT PRIMARY KEY, name TEXT NOT NULL, body BLOB NOT NULL, updated INTEGER NOT NULL);
		INSERT INTO files (id, dir, name, size, mtime, kind, taken) VALUES (7, 'a', 'b.jpg', 1, 2, 1, 3);
		INSERT INTO projects VALUES ('p', 'Trip', '{}', 4);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 { // and opening it again changes nothing
		st, err := store.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		var name, project string
		if err := st.R.QueryRow(`SELECT name, (SELECT name FROM projects) FROM files WHERE id = 7 AND root = 0`).Scan(&name, &project); err != nil || name != "b.jpg" || project != "Trip" {
			t.Fatalf("%s %s %v", name, project, err)
		}
		st.Close()
	}
}
