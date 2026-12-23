package server

import (
	"context"
	"database/sql"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
	"storedit/internal/store"
)

func TestShareLinks(t *testing.T) {
	h, s, original := start(t)
	s.URLs = []string{"http://nas.lan", "https://media.example.com"}
	for n := range 2 {
		if err := os.WriteFile(filepath.Join(s.Root, fmt.Sprintf("other %d.jpg", n)), photo(300, 200+n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	made := must(t, "POST", h.URL+"/api/shares", `{"ids":[1],"name":" A <b>day</b> "}`)
	link := made["url"].(string)
	path, ok := strings.CutPrefix(link, "https://media.example.com")
	if !ok || len(path) != len("/s/")+16 {
		t.Fatalf("the link is %s", link)
	}
	visit := func(p string, head ...string) (int, string) {
		c, b, _ := do(t, "GET", h.URL+p, "", append([]string{"Cookie", ""}, head...)...)
		return c, b
	}

	// A stranger sees the one file, drawn again, and nothing around it.
	c, b := visit(path)
	if c != 200 || !strings.Contains(b, "A &lt;b&gt;day&lt;/b&gt;") || !strings.Contains(b, `property="og:image" content="`+link+`/1/large.jpg?v=`) {
		t.Fatalf("the page gave %d: %s", c, b)
	}
	if c, b := visit(path + "/1/large.jpg"); c != 200 || b == string(original) {
		t.Fatalf("the picture gave %d and is the original: %v", c, b == string(original))
	}
	for p, want := range map[string]int{path + "/2/large.jpg": 404, path + "/1/original": 404, path + "/1/video.mp4": 404, path + "/1/../../../api/library": 401,
		"/s/aaaaaaaaaaaaaaaa": 404, "/s/nonsense": 404, "/s/aaaaaaaaaaaaaaaa/1/large.jpg": 404, "/api/file/1": 401, "/api/shares": 401, "/s/page/share.html": 404, "/s/page/share.js": 200} {
		if c, _ := visit(p); c != want {
			t.Errorf("%s gave %d, want %d", p, c, want)
		}
	}
	visit(path, "User-Agent", "Mozilla/5.0 (compatible; Discordbot/2.0; +https://discordapp.com)")
	id := fmt.Sprintf("%s/api/shares/%v", h.URL, made["id"])
	if v := must(t, "PATCH", id, `{"originals":true}`); v["views"] != 1.0 || v["name"] != "A <b>day</b>" {
		t.Fatalf("after one visit: %v", v)
	}
	if c, b := visit(path + "/1/original"); c != 200 || b != string(original) {
		t.Fatalf("the original gave %d", c)
	}

	// A password hides everything, the title too.
	must(t, "PATCH", id, `{"password":"open sesame"}`)
	if c, b := visit(path); c != 200 || strings.Contains(b, "day") || strings.Contains(b, "large.jpg") || !strings.Contains(b, "Password needed") {
		t.Fatalf("a locked link gave %d: %s", c, b)
	}
	if c, _ := visit(path + "/1/large.jpg"); c != 404 {
		t.Fatalf("a picture behind a password gave %d", c)
	}
	form := []string{"Cookie", "", "Content-Type", "application/x-www-form-urlencoded"}
	if c, b, head := do(t, "POST", h.URL+path, "password=wrong", form...); c != 403 || head.Get("Set-Cookie") != "" || !strings.Contains(b, "not right") {
		t.Fatalf("a wrong password gave %d: %s", c, b)
	}
	key := func(password string) string {
		r := exchange(t, h.URL+path, "password="+password)
		if r.code != 303 {
			t.Fatalf("the right password gave %d", r.code)
		}
		return cookieOf(r.head)
	}("open+sesame")
	if c, _ := visit(path+"/1/large.jpg", "Cookie", key); c != 200 {
		t.Fatalf("after the password: %d", c)
	}
	must(t, "PATCH", id, `{"password":"another one"}`)
	if c, _ := visit(path+"/1/large.jpg", "Cookie", key); c != 404 {
		t.Fatalf("the old password still opens it: %d", c)
	}
	must(t, "PATCH", id, `{"password":""}`)

	// Trash, an end and removing the link all close it.
	must(t, "POST", h.URL+"/api/trash", `{"ids":[1]}`)
	if c, _ := visit(path + "/1/large.jpg"); c != 404 {
		t.Fatalf("a file in the trash gave %d", c)
	}
	must(t, "POST", h.URL+"/api/trash/restore", `{"ids":[1]}`)
	if c, _, _ := do(t, "PATCH", id, `{"ends":5}`); c != 422 {
		t.Fatalf("an end in the past gave %d", c)
	}
	must(t, "PATCH", id, fmt.Sprintf(`{"ends":%d}`, time.Now().Unix()+1))
	time.Sleep(1100 * time.Millisecond)
	if c, b := visit(path); c != 404 || !strings.Contains(b, "ended") {
		t.Fatalf("after its end: %d", c)
	}

	// An album link shows what is in the album at the time.
	must(t, "POST", h.URL+"/api/albums", `{"name":"Trip","ids":[2]}`)
	made = must(t, "POST", h.URL+"/api/shares", `{"album":1}`)
	path = strings.TrimPrefix(made["url"].(string), "https://media.example.com")
	if c, _ := visit(path + "/3/small.jpg"); c != 404 {
		t.Fatalf("a file outside the album gave %d", c)
	}
	must(t, "POST", h.URL+"/api/albums", `{"name":"Trip","ids":[3]}`)
	if c, b := visit(path); c != 200 || strings.Count(b, "small.jpg") != 2 || !strings.Contains(b, "<title>Trip</title>") || !strings.Contains(b, "2 photos") {
		t.Fatalf("the album gave %d: %s", c, b)
	}
	must(t, "DELETE", fmt.Sprintf("%s/api/shares/%v", h.URL, made["id"]), "")
	if c, _ := visit(path); c != 404 {
		t.Fatalf("a removed link gave %d", c)
	}
	if c, _, _ := do(t, "POST", h.URL+"/api/shares", `{"ids":[99]}`); c != 422 {
		t.Fatalf("sharing nothing gave %d", c)
	}
}

func TestRenaming(t *testing.T) {
	h, s, original := start(t)
	api := h.URL + "/api/"
	if n := must(t, "PATCH", api+"items/1", `{"name":"  Beach:   day 1.JPG "}`)["name"]; n != "Beach: day 1.jpg" {
		t.Fatalf("renamed to %v", n)
	}
	if b, err := os.ReadFile(filepath.Join(s.Root, "100% sun_set.jpg")); err != nil || string(b) != string(original) {
		t.Fatalf("the media folder was changed: %v", err)
	}
	if c, b, head := do(t, "GET", api+"file/1?download=1", ""); c != 200 || b != string(original) || !strings.Contains(head.Get("Content-Disposition"), "day 1.jpg") {
		t.Fatalf("downloading gave %d, %s", c, head.Get("Content-Disposition"))
	}
	for q, want := range map[string]string{"beach": "[1]", "sun": "[1]", "nope": "[]"} {
		if _, b, _ := do(t, "GET", api+"search?q="+q, ""); strings.TrimSpace(b) != want {
			t.Errorf("search %s = %s", q, b)
		}
	}
	for _, bad := range []string{"", " ", ".jpg", "a/b", `a\\b`, strings.Repeat("x", 151)} {
		if c, _, _ := do(t, "PATCH", api+"items/1", `{"name":"`+bad+`"}`); c != 422 {
			t.Errorf("%q gave %d", bad, c)
		}
	}
	if err := s.Rescan(context.Background()); err != nil { // the name survives a scan
		t.Fatal(err)
	}
	if n := must(t, "GET", api+"items/1", "")["name"]; n != "Beach: day 1.jpg" {
		t.Fatalf("after a scan it is %v", n)
	}
	must(t, "PATCH", api+"items/1", `{"name":"100% sun_set"}`)
	if n := must(t, "GET", api+"items/1", "")["name"]; n != "100% sun_set.jpg" {
		t.Fatalf("back to its own name: %v", n)
	}

	// Storedit's own files are renamed on disk, and never over another one.
	one, two := string(picture(t, 4, 4)), string(picture(t, 6, 6))
	must(t, "POST", api+"studio/picture?name=a.png", one)
	must(t, "POST", api+"studio/picture?name=b.png", two)
	must(t, "PATCH", api+"items/3", `{"name":"a"}`)
	for name, want := range map[string]string{"a.png": one, "a (2).png": two} {
		if b, err := os.ReadFile(filepath.Join(s.Uploads, "Designs", name)); err != nil || string(b) != want {
			t.Errorf("%s holds %d bytes, %v", name, len(b), err)
		}
	}
	if _, b, _ := do(t, "GET", api+"file/3", ""); b != two {
		t.Fatal("after renaming it holds the other picture")
	}
}

func TestConvertingPhotos(t *testing.T) {
	h, s, _ := start(t)
	if err := os.WriteFile(filepath.Join(s.Root, "big.jpg"), photo(3000, 4000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	work(t, s)
	api := h.URL + "/api/"
	if n := must(t, "POST", api+"convert", `{"ids":[2],"photo":{"format":"jpeg","side":1000},"album":"Small ones"}`)["jobs"]; n != 1.0 {
		t.Fatalf("queued %v", n)
	}
	idle(t, api)
	i := must(t, "GET", api+"items/2", "")
	copies := i["copies"].([]any)
	if len(copies) != 1 || copies[0].(map[string]any)["name"] != "big 1000 px.jpg" {
		t.Fatalf("copies: %v", copies)
	}
	id := copies[0].(map[string]any)["id"]
	if got := shape(t, fmt.Sprintf("%sfile/%v", api, id)); got != "750x1000" {
		t.Fatalf("it is %s", got)
	}
	made := must(t, "GET", fmt.Sprintf("%sitems/%v", api, id), "")
	if made["source"].(map[string]any)["id"] != 2.0 || made["taken"] != i["taken"] || len(made["albums"].([]any)) != 1 {
		t.Fatalf("the copy says %v", made)
	}
	for _, bad := range []string{`{"ids":[2]}`, `{"ids":[2],"photo":{"format":"exe"}}`, `{"ids":[2],"photo":{"format":"png","fit":100000}}`, `{"ids":[2],"video":{"format":"h264"}}`} {
		if c, _, _ := do(t, "POST", api+"convert", bad); c != 422 {
			t.Errorf("%s gave %d", bad, c)
		}
	}

	// Paused, nothing is made. A rule is about new files only, and leaves copies alone.
	must(t, "PUT", api+"jobs/pause", `{"paused":true}`)
	must(t, "POST", api+"rules", `{"over":5000,"photo":{"format":"jpeg","fit":30000}}`)
	old := time.Now().Add(-time.Hour)
	p := filepath.Join(s.Root, "new.jpg")
	os.WriteFile(p, photo(2500, 2400), 0o644)
	os.Chtimes(p, old, old)
	s.Rescan(context.Background())
	waiting := func() string {
		q := must(t, "GET", api+"jobs", "")
		names := ""
		for _, j := range q["jobs"].([]any) {
			names += j.(map[string]any)["name"].(string) + " "
		}
		return fmt.Sprintf("%v %v %s", q["paused"], q["waiting"], names)
	}
	for range 50 {
		if waiting() == "true 1 new.jpg " {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if got := waiting(); got != "true 1 new.jpg " {
		t.Fatalf("the queue has %s", got)
	}
	must(t, "PUT", api+"jobs/pause", `{"paused":false}`)
	idle(t, api)
	_, b, _ := do(t, "GET", api+"search?q=new%2030%20KB", "")
	if m := regexp.MustCompile(`^\[(\d+)\]`).FindStringSubmatch(strings.TrimSpace(b)); m == nil {
		t.Fatalf("the rule made %s", b)
	} else if _, b, _ := do(t, "GET", api+"file/"+m[1], ""); len(b) > 30000 || len(b) < 1000 {
		t.Fatalf("its copy holds %d bytes", len(b))
	}
	s.applyRules(context.Background())
	if got := waiting(); got != "false 0 " {
		t.Fatalf("the rule went on: %s", got)
	}
	must(t, "DELETE", api+"rules/1", "")
}

// work runs the queue until the test ends.
func work(t *testing.T, s *Server) {
	ctx, stop := context.WithCancel(context.Background())
	end := make(chan struct{})
	go func() { defer close(end); s.Work(ctx) }()
	t.Cleanup(func() { stop(); <-end })
}

func idle(t *testing.T, api string) {
	t.Helper()
	for range 1200 {
		q := must(t, "GET", api+"jobs", "")
		if l := q["jobs"].([]any); len(l) == 0 {
			return
		} else if e := l[0].(map[string]any)["error"]; e != nil {
			t.Fatalf("a job failed: %v", l)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the queue did not finish")
}

func TestSharingVideos(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	s.Clips, s.Thumbs.FFmpeg = tool, tool.FFmpeg
	p := filepath.Join(s.Root, "holiday.mkv")
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=30:d=3", "-c:v", "libvpx", "-deadline", "realtime",
		"-metadata", "title=secret place", p).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	x := must(t, "POST", h.URL+"/api/shares", `{"ids":[2]}`)
	path := x["url"].(string) // there is no public address
	if len(x["waiting"].([]any)) != 1 || !strings.HasPrefix(path, "/s/") {
		t.Fatalf("a new link says %v", x)
	}
	if c, b, _ := do(t, "GET", h.URL+path, "", "Cookie", ""); c != 200 || !strings.Contains(b, "data-wait") || strings.Contains(b, "og:video") {
		t.Fatalf("before the copy is there: %d %s", c, b)
	}
	if c, _, _ := do(t, "GET", h.URL+path+"/2/video.mp4", "", "Cookie", ""); c != 503 {
		t.Fatalf("the video gave %d", c)
	}
	work(t, s)
	idle(t, h.URL+"/api/")
	c, b, _ := do(t, "GET", h.URL+path, "", "Cookie", "", "X-Forwarded-Proto", "https")
	want := `property="og:video" content="https://` + strings.TrimPrefix(h.URL, "http://") + path + `/2/video.mp4"`
	if c != 200 || !strings.Contains(b, want) || !strings.Contains(b, `og:video:width" content="1280"`) || strings.Contains(b, "data-wait") {
		t.Fatalf("with the copy there: %d, wanted %s in %s", c, want, b)
	}
	c, b, head := do(t, "GET", h.URL+path+"/2/video.mp4", "", "Cookie", "", "Range", "bytes=0-99999999")
	if c != 206 || head.Get("Content-Type") != "video/mp4" || strings.Contains(b, "secret place") {
		t.Fatalf("the video gave %d, %s", c, head.Get("Content-Type"))
	}
	if c, b, _ := do(t, "GET", h.URL+path+"/2/large.jpg", "", "Cookie", ""); c != 200 {
		t.Fatalf("the cover gave %d", c)
	} else if m, err := jpeg.DecodeConfig(strings.NewReader(b)); err != nil || m.Height != 720 {
		t.Fatalf("the cover is %v, %v", m, err)
	}
	if l, _ := filepath.Glob(filepath.Join(s.Uploads, ".shared", "*")); len(l) != 1 {
		t.Fatalf("copies: %v", l)
	}
	if b := must(t, "GET", h.URL+"/api/library", ""); len(b["id"].([]any)) != 2 {
		t.Fatalf("the copy is in the library: %v", b["id"])
	}
}

// A database from phase 2 keeps what is in it.
func TestDatabaseFromPhase2(t *testing.T) {
	p := filepath.Join(t.TempDir(), "two.db")
	st, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE share_files; DROP TABLE shares; DROP TABLE rule_files; DROP TABLE rules; DROP TABLE settings; DROP INDEX files_source;
		ALTER TABLE files DROP COLUMN label; ALTER TABLE files DROP COLUMN source; ALTER TABLE files DROP COLUMN hidden; DROP TABLE imported; ALTER TABLE jobs DROP COLUMN low;
		ALTER TABLE projects DROP COLUMN studio; ALTER TABLE projects DROP COLUMN rev;
		DROP INDEX files_size; ALTER TABLE files DROP COLUMN sample; ALTER TABLE files DROP COLUMN sampled;
		DROP TABLE replaced; ALTER TABLE files DROP COLUMN until; DROP TABLE apart; ALTER TABLE files DROP COLUMN look; ALTER TABLE files DROP COLUMN looked;
		ALTER TABLE files DROP COLUMN made; ALTER TABLE files DROP COLUMN hdr; ALTER TABLE files DROP COLUMN hdrat; ALTER TABLE files DROP COLUMN own;
		ALTER TABLE albums DROP COLUMN owner; ALTER TABLE projects DROP COLUMN owner; ALTER TABLE sessions DROP COLUMN device;
		DROP INDEX files_locked; ALTER TABLE files DROP COLUMN locked; ALTER TABLE files DROP COLUMN back; ALTER TABLE users DROP COLUMN pin; ALTER TABLE uploads DROP COLUMN locked;
		ALTER TABLE files DROP COLUMN private; ALTER TABLE uploads DROP COLUMN private; ALTER TABLE uploads DROP COLUMN inlet; DROP TABLE inlets; DROP TABLE private; DROP TABLE passkeys; ALTER TABLE files DROP COLUMN note; PRAGMA user_version = 2;
		INSERT INTO files (id, dir, name, size, mtime, kind, taken, edit) VALUES (7, 'a', 'b.mp4', 1, 2, 2, 3, 1);
		INSERT INTO edits (file, body, by, made) VALUES (7, '{}', 'me', 1); INSERT INTO jobs (kind, file, edit, body, name) VALUES ('edit', 7, 1, '{}', 'b.mp4');`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if st, err = store.Open(p); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	l, err := collect(context.Background(), st.R, scanItem, items)
	if err != nil || len(l) != 1 || l[0].Name != "b.mp4" || l[0].disk != "b.mp4" || l[0].Edit != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	if j, err := collect(context.Background(), st.R, scanJob, jobs); err != nil || len(j) != 1 {
		t.Fatalf("%v %v", j, err)
	}
}
