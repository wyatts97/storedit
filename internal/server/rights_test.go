package server

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
	"storedit/internal/thumb"
)

// member adds a person who is no admin and signs them in.
func member(t *testing.T, url, name string) string {
	t.Helper()
	if c, b, _ := do(t, "POST", url+"/api/people", `{"name":"`+name+`","password":"only for tests"}`); c != 200 {
		t.Fatalf("adding %s: %d %s", name, c, b)
	}
	c, b, head := do(t, "POST", url+"/api/session", `{"name":"`+name+`","password":"only for tests"}`, "Cookie", "", "User-Agent", "Mozilla/5.0 (Windows NT 10.0) Chrome/140.0 Safari/537.36")
	if c != 200 {
		t.Fatalf("signing in %s: %d %s", name, c, b)
	}
	return cookieOf(head)
}

// People can delete what they made; everything else is up to an admin.
func TestWhoMayDelete(t *testing.T) {
	h, s, pic := start(t)
	api := h.URL + "/api/"
	sam, kim := member(t, h.URL, "Sam"), member(t, h.URL, "Kim")
	file := put(t, s, "a", "b.jpg", pic)
	as := func(who, method, path, body string) (int, string) {
		c, b, _ := do(t, method, api+path, body, "Cookie", who)
		return c, b
	}
	ids := fmt.Sprintf(`"ids":[%d]`, file)
	for _, x := range []struct{ made, at, list string }{
		{`{"name":"Trip"}`, "albums", "albums"},
		{`{"name":"Link",` + ids + `}`, "shares", "shares"},
		{`{}`, "projects", "projects"},
	} {
		new := func() (id string) {
			t.Helper()
			if x.at == "projects" {
				if c, b := as(sam, "PUT", "projects/one?name=One", `{}`); c != 200 {
					t.Fatalf("project: %d %s", c, b)
				}
				return "one"
			}
			c, b := as(sam, "POST", x.at, x.made)
			if c != 200 {
				t.Fatalf("%s: %d %s", x.at, c, b)
			}
			return fmt.Sprint(int(decode(t, b)["id"].(float64)))
		}
		id := new()
		for who, mine := range map[string]string{sam: "true", kim: "false"} {
			if _, b := as(who, "GET", x.list, ""); !strings.Contains(b, `"mine":`+mine) {
				t.Errorf("%s, mine should be %s: %s", x.list, mine, b)
			}
		}
		if c, _ := as(kim, "DELETE", x.at+"/"+id, ""); c != 403 {
			t.Errorf("Kim deleting Sam's %s gave %d", x.at, c)
		}
		if x.at == "shares" {
			if c, _ := as(kim, "PATCH", "shares/"+id, `{"password":""}`); c != 403 {
				t.Errorf("Kim changing Sam's link gave %d", c)
			}
			if c, _ := as(sam, "PATCH", "shares/"+id, `{"name":"Mine"}`); c != 200 {
				t.Errorf("Sam changing a link gave %d", c)
			}
		}
		if c, _ := as(sam, "DELETE", x.at+"/"+id, ""); c != 204 {
			t.Errorf("Sam deleting an own %s gave %d", x.at, c)
		}
		if c, _ := as(sam, "DELETE", x.at+"/"+id, ""); c != 404 {
			t.Errorf("deleting it again gave %d", c)
		}
		if c, _, _ := do(t, "DELETE", api+x.at+"/"+new(), ""); c != 204 {
			t.Errorf("an admin deleting %s gave %d", x.at, c)
		}
	}
	// Adding to an album does not make it yours.
	as(sam, "POST", "albums", `{"name":"Both"}`)
	_, b := as(kim, "POST", "albums", `{"name":"both",`+ids+`}`)
	if c, _ := as(kim, "DELETE", fmt.Sprintf("albums/%v", decode(t, b)["id"]), ""); c != 403 {
		t.Errorf("Kim deleted an album after adding to it: %d", c)
	}
	for _, x := range []string{"DELETE jobs", fmt.Sprintf("POST items/%d/final", file)} {
		m, p, _ := strings.Cut(x, " ")
		if c, _ := as(sam, m, p, "{}"); c != 403 {
			t.Errorf("%s as Sam gave %d", x, c)
		}
	}
}

// A name that someone else than an admin gives is shown, but the file keeps its own.
func TestRenamingOnDisk(t *testing.T) {
	h, s, pic := start(t)
	s.Live = true
	sam := member(t, h.URL, "Sam")
	at := fmt.Sprintf("%s/api/items/%d", h.URL, put(t, s, "a", "old.jpg", pic))
	disk := func(name string) bool { _, err := os.Stat(filepath.Join(s.Root, "a", name)); return err == nil }
	if c, b, _ := do(t, "PATCH", at, `{"name":"Beach"}`, "Cookie", sam); c != 200 || !strings.Contains(b, "Beach.jpg") {
		t.Fatalf("%d %s", c, b)
	}
	if !disk("old.jpg") || disk("Beach.jpg") {
		t.Fatal("Sam renamed the file on disk")
	}
	if _, b, _ := do(t, "GET", at, ""); !strings.Contains(b, `"name":"Beach.jpg"`) {
		t.Fatal(b)
	}
	if c, _, _ := do(t, "PATCH", at, `{"name":"Sea"}`); c != 200 || disk("old.jpg") || !disk("Sea.jpg") {
		t.Fatal("an admin did not rename the file")
	}
}

func TestDevices(t *testing.T) {
	h, _, _ := start(t)
	api := h.URL + "/api/"
	sam := member(t, h.URL, "Sam")
	in := func(agent string) string {
		_, _, head := do(t, "POST", api+"session", `{"name":"Sam","password":"only for tests"}`, "Cookie", "", "User-Agent", agent)
		return cookieOf(head)
	}
	phone := in("Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1")
	in("Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
	list := func(who string) (ids, names []string) {
		t.Helper()
		c, b, _ := do(t, "GET", api+"devices", "", "Cookie", who)
		if c != 200 {
			t.Fatalf("%d %s", c, b)
		}
		for _, x := range decode(t, `{"l":`+b+`}`)["l"].([]any) {
			m := x.(map[string]any)
			ids, names = append(ids, m["id"].(string)), append(names, m["name"].(string))
			if m["here"].(bool) != (len(ids) == 1) {
				t.Fatalf("the first one should be this one: %s", b)
			}
		}
		return
	}
	ids, names := list(sam)
	if l := strings.Join(names, ", "); len(names) != 3 || names[0] != "Chrome on Windows" || !strings.Contains(l, "Safari on iPhone") || !strings.Contains(l, "Firefox on Linux") {
		t.Fatal(l)
	}
	at := ids[1]
	if names[1] != "Safari on iPhone" {
		at = ids[2]
	}
	do(t, "DELETE", api+"devices/"+at, "") // the owner cannot sign Sam's phone out this way
	if c, _, _ := do(t, "GET", api+"library", "", "Cookie", phone); c != 200 {
		t.Fatalf("someone else signed the phone out: %d", c)
	}
	do(t, "DELETE", api+"devices/"+at, "", "Cookie", sam)
	if c, _, _ := do(t, "GET", api+"library", "", "Cookie", phone); c != 401 {
		t.Fatalf("the phone is still signed in: %d", c)
	}
	do(t, "DELETE", api+"devices", "", "Cookie", sam)
	if _, names := list(sam); len(names) != 1 {
		t.Fatalf("left after signing out the others: %v", names)
	}
	if c, _, _ := do(t, "GET", api+"library", ""); c != 200 {
		t.Fatal("the owner was signed out too")
	}
}

func TestChangingPeople(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	sam := member(t, h.URL, "Sam")
	change := func(id int, body string, head ...string) (int, string) {
		c, b, _ := do(t, "PATCH", fmt.Sprintf("%speople/%d", api, id), body, head...)
		return c, b
	}
	do(t, "POST", api+"shares", `{"ids":[1]}`, "Cookie", sam)
	if c, b := change(2, `{"name":" OWNER ","admin":true}`); c != 422 {
		t.Fatalf("a name that is taken: %d %s", c, b)
	}
	if c, _ := change(2, `{"name":"Sam","admin":true}`, "Cookie", sam); c != 403 {
		t.Fatalf("Sam became an admin alone: %d", c)
	}
	if c, _ := change(1, `{"name":"Owner","admin":false}`); c != 422 {
		t.Fatalf("the only admin stopped being one: %d", c)
	}
	if c, b := change(2, `{"name":"Samuel","admin":true}`); c != 204 {
		t.Fatalf("%d %s", c, b)
	}
	if _, b, _ := do(t, "GET", api+"session", "", "Cookie", sam); !strings.Contains(b, `"name":"Samuel","admin":true`) {
		t.Fatal(b) // at once, and still signed in
	}
	if _, b, _ := do(t, "GET", api+"shares", ""); !strings.Contains(b, `"by":"Samuel"`) {
		t.Fatal(b)
	}
	if c, _ := change(1, `{"name":"Owner","admin":false}`, "Cookie", sam); c != 204 {
		t.Fatalf("one admin taking the right from another: %d", c)
	}
	if c, _, _ := do(t, "GET", api+"people", ""); c != 403 {
		t.Fatalf("someone who was an admin still gets %d", c)
	}
	if c, _ := change(9, `{"name":"x"}`, "Cookie", sam); c != 404 {
		t.Fatalf("nobody: %d", c)
	}
	var admins int
	s.Store.R.QueryRow(`SELECT count(*) FROM users WHERE admin`).Scan(&admins)
	if admins != 1 {
		t.Fatalf("%d admins", admins)
	}
}

func TestSearchKnowsOtherCapitals(t *testing.T) {
	h, s, pic := start(t)
	a, b := put(t, s, "Resor", "ÅRSMÖTE 1.jpg", pic), put(t, s, "Žižkov", "x.jpg", append(pic, 1))
	do(t, "POST", h.URL+"/api/tags", fmt.Sprintf(`{"name":"Élan","ids":[%d]}`, a))
	for q, want := range map[string]string{"årsmöte": fmt.Sprintf("[%d]", a), "Årsmöte 1": fmt.Sprintf("[%d]", a), "érsmöte": "[]", "ŽIŽ": fmt.Sprintf("[%d]", b),
		"élan": fmt.Sprintf("[%d]", a), "SUN_SET": "[1]", "sunxset": "[]", "%25+S": "[1]", "": fmt.Sprintf("[1,%d,%d]", a, b)} {
		if _, got, _ := do(t, "GET", h.URL+"/api/search?q="+strings.ReplaceAll(q, " ", "+"), ""); strings.TrimSpace(got) != want {
			t.Errorf("%q gave %s, not %s", q, got, want)
		}
	}
}

// What goes wrong in the media folder does not keep uploads from being seen.
func TestScanGoesOn(t *testing.T) {
	_, s, pic := start(t)
	ctx := context.Background()
	os.MkdirAll(s.Uploads, 0o755)
	os.WriteFile(filepath.Join(s.Uploads, "up.jpg"), pic, 0o644)
	os.WriteFile(filepath.Join(s.Root, "bad.jpg"), pic, 0o644)
	if _, err := s.Store.W.Exec(`CREATE TRIGGER stop BEFORE INSERT ON files WHEN new.name = 'bad.jpg' BEGIN SELECT raise(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(ctx); err == nil {
		t.Fatal("the scan says that all went well")
	}
	var n int
	if s.Store.R.QueryRow(`SELECT count(*) FROM files WHERE name = 'up.jpg' AND root = 1`).Scan(&n); n != 1 {
		t.Fatal("the upload was not found")
	}
}

func TestDownloadAllOfALink(t *testing.T) {
	h, s, pic := start(t)
	a := put(t, s, "a", "one.jpg", pic)
	made := must(t, "POST", h.URL+"/api/shares", fmt.Sprintf(`{"ids":[%d,1],"name":"Our / trip"}`, a))
	at := h.URL + made["url"].(string)
	if c, _, _ := do(t, "GET", at+"/all/zip", "", "Cookie", ""); c != 404 {
		t.Fatalf("a link without originals gave %d", c)
	}
	if _, b, _ := do(t, "GET", at, "", "Cookie", ""); strings.Contains(b, "Download all") {
		t.Fatal("it is offered all the same")
	}
	do(t, "PATCH", fmt.Sprintf("%s/api/shares/%v", h.URL, made["id"]), `{"originals":true}`)
	if _, b, _ := do(t, "GET", at, "", "Cookie", ""); !strings.Contains(b, "Download all<small>"+human(2*int64(len(pic)))) {
		t.Fatal(b)
	}
	c, b, head := do(t, "GET", at+"/all/zip", "", "Cookie", "")
	z, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
	if c != 200 || err != nil || len(z.File) != 2 || z.File[0].Name != "one.jpg" || !strings.Contains(head.Get("Content-Disposition"), "Our _ trip.zip") {
		t.Fatalf("%d %v %s", c, err, head.Get("Content-Disposition"))
	}
	do(t, "PATCH", fmt.Sprintf("%s/api/shares/%v", h.URL, made["id"]), `{"password":"secret one"}`)
	if c, _, _ := do(t, "GET", at+"/all/zip", "", "Cookie", ""); c != 404 {
		t.Fatalf("without the password: %d", c)
	}
	if human(999) != "999 B" || human(1500) != "1.5 KB" || human(34e8) != "3.4 GB" {
		t.Fatal(human(999), human(1500), human(34e8))
	}
}

// A broken picture is tried once, not every time someone sees it.
func TestBrokenPicture(t *testing.T) {
	h, s, _ := start(t)
	id := put(t, s, "a", "broken.png", []byte("no picture"))
	at := fmt.Sprintf("%s/api/thumb/%d", h.URL, id)
	for range 2 {
		if c, _, _ := do(t, "GET", at, ""); c != 404 {
			t.Fatalf("gave %d", c)
		}
	}
	i, err := s.findItem(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Thumbs.Get(context.Background(), s.source(i)); !strings.Contains(fmt.Sprint(err), thumb.ErrBroken.Error()) {
		t.Fatalf("it was tried again: %v", err)
	}
	// What was left halfway is cleared away, unless it is new.
	old, now := filepath.Join(s.Thumbs.Dir, "01", "new-1"), filepath.Join(s.Thumbs.Dir, "01", "new-2")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, nil, 0o644)
	os.WriteFile(now, nil, 0o644)
	os.Chtimes(old, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour))
	s.Thumbs.Fill(context.Background(), nil)
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the old one is still there")
	}
	if _, err := os.Stat(now); err != nil {
		t.Fatal("the new one is gone")
	}
}

// A browser that cannot show a video edits with a lighter copy of the original.
func TestLighterCopy(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	s.Clips = tool
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x240:r=10:d=1", "-c:v", "mpeg4", filepath.Join(s.Root, "old.mp4")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE name = 'old.mp4'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("%s/api/items/%d/light", h.URL, id)
	ask := func(method, want string) {
		t.Helper()
		if c, b, _ := do(t, method, url, ""); c != 200 || strings.TrimSpace(b) != want {
			t.Fatalf("%s gave %d %s", method, c, b)
		}
	}
	ask("GET", `{"ready":false,"making":false,"error":""}`) // looking makes nothing
	ask("POST", `{"ready":false,"making":true,"error":""}`)
	ask("POST", `{"ready":false,"making":true,"error":""}`)
	var n int
	if s.Store.R.QueryRow(`SELECT count(*) FROM jobs`).Scan(&n); n != 1 {
		t.Fatalf("%d jobs", n)
	}
	ctx, stop := context.WithCancel(context.Background())
	working := make(chan struct{})
	go func() { defer close(working); s.Work(ctx) }()
	defer func() { stop(); <-working }()
	for range 400 {
		if _, b, _ := do(t, "GET", url, ""); strings.Contains(b, `"ready":true`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	ask("GET", `{"ready":true,"making":false,"error":""}`)
	if c, b, _ := do(t, "GET", fmt.Sprintf("%s/api/studio/file/%d?original", h.URL, id), ""); c != 200 || !strings.Contains(b[:min(len(b), 64)], "ftyp") {
		t.Fatalf("the copy gave %d", c)
	}
	if c, _, _ := do(t, "POST", h.URL+"/api/items/1/light", ""); c == 200 {
		t.Error("a photo got one too")
	}
}
