package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
)

func TestProjects(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	if got := must(t, "PUT", api+"projects/mine?name=First&rev=0", `{"studio":1}`)["rev"]; got != 1.0 {
		t.Fatalf("the first save is %v", got)
	}
	must(t, "PUT", api+"projects/mine?name=First&rev=1", `{"studio":1,"a":1}`)
	if c, _, _ := do(t, "PUT", api+"projects/mine?name=Other&rev=1", `{"studio":1,"b":1}`); c != 409 {
		t.Errorf("another window overwrote a newer save: %d", c)
	}
	if _, err := s.Store.W.Exec(`INSERT INTO projects (id, name, body, updated) VALUES ('old', 'Old', '{}', 1)`); err != nil { // from OpenReel
		t.Fatal(err)
	}
	if c, _, _ := do(t, "GET", api+"projects/old", ""); c != 404 {
		t.Errorf("an OpenReel project gave %d", c)
	}
	if c, _, _ := do(t, "PUT", api+"projects/old?name=Old&rev=0", `{}`); c != 409 {
		t.Errorf("the studio overwrote an OpenReel project: %d", c)
	}
	if p := must(t, "GET", api+"projects/mine?with=name", ""); p["name"] != "First" || p["rev"] != 2.0 || fmt.Sprint(p["body"]) != "map[a:1 studio:1]" {
		t.Errorf("the project is %v", p)
	}
	_, b, _ := do(t, "GET", api+"projects", "")
	if !strings.Contains(b, `"name":"First"`) || strings.Contains(b, "Old") {
		t.Errorf("the list is %s", b)
	}
	do(t, "DELETE", api+"projects/mine", "")
	if c, _, _ := do(t, "GET", api+"projects/mine", ""); c != 404 {
		t.Errorf("a removed project gave %d", c)
	}
}

func TestDesigns(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	must(t, "PUT", api+"projects/cover?name=Cover&rev=0&kind=design", `{"design":1}`)
	must(t, "PUT", api+"projects/film?name=Film&rev=0", `{"studio":1}`)
	if c, _, _ := do(t, "PUT", api+"projects/cover?name=Cover&rev=1", `{"studio":1}`); c != 409 {
		t.Errorf("a design was saved over as a video: %d", c)
	}
	if p := must(t, "GET", api+"projects/cover?with=name", ""); p["kind"] != "design" {
		t.Errorf("the design is %v", p)
	}
	if _, b, _ := do(t, "GET", api+"projects", ""); !strings.Contains(b, `"name":"Cover","updated":`) || !strings.Contains(b, `"kind":"design"`) || !strings.Contains(b, `"kind":"video"`) {
		t.Errorf("the list is %s", b)
	}

	var png bytes.Buffer
	png.Write(picture(t, 64, 36))
	for _, want := range []string{"Cover.png", "Cover (2).png"} {
		if c, b, _ := do(t, "POST", api+"studio/picture?name=Cover.png", png.String()); c != 200 || !strings.Contains(b, `"`+want+`"`) {
			t.Fatalf("saving the picture gave %d %s, not %s", c, b, want)
		}
	}
	got, _ := filepath.Glob(filepath.Join(s.Uploads, "Designs", "*"))
	if len(got) != 2 {
		t.Errorf("the folder has %v", got)
	}
	for _, bad := range []string{"run.exe", "film.mp4", "../../evil.png"} {
		c, _, _ := do(t, "POST", api+"studio/picture?name="+bad, "not a picture")
		if c != 400 {
			t.Errorf("%s gave %d", bad, c)
		}
	}
}

func TestStudio(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api := h.URL + "/api/"
	s.Clips, s.Thumbs.FFmpeg = tool, tool.FFmpeg
	for name, args := range map[string][]string{
		"big.mp4":   {"-f", "lavfi", "-i", "testsrc2=s=2560x1440:r=10:d=2", "-f", "lavfi", "-i", "sine=d=2", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p"},
		"song.mp3":  {"-f", "lavfi", "-i", "sine=d=3"},
		"noise.ogg": {"-f", "lavfi", "-i", "anullsrc=d=1"},
	} {
		if b, err := exec.Command(tool.FFmpeg, append(append([]string{"-v", "error"}, args...), filepath.Join(s.Root, name))...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Music is for the studio only.
	_, b, _ := do(t, "GET", api+"library", "")
	var shown struct{ K []int }
	if err := json.Unmarshal([]byte(b), &shown); err != nil || len(shown.K) != 2 || slices.Contains(shown.K, 3) {
		t.Errorf("the library shows music: %s", b)
	}
	_, b, _ = do(t, "GET", api+"studio/sounds", "")
	var sounds []medium
	json.Unmarshal([]byte(b), &sounds)
	if len(sounds) != 2 {
		t.Fatalf("the sounds are %s", b)
	}
	id := func(name string) (n int64) {
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE name = ?`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	big, song, photo := id("big.mp4"), id("song.mp3"), id("100% sun_set.jpg")
	ask := func() (l []medium) {
		_, b, _ := do(t, "GET", fmt.Sprintf("%sstudio/media?ids=%d,%d,%d,999", api, big, song, photo), "")
		json.Unmarshal([]byte(b), &l)
		return l
	}
	if l := ask(); len(l) != 4 || !l[0].Making || l[0].Standin || l[1].Seconds < 2.9 || l[1].Seconds > 3.2 || l[2].W != 900 || !l[3].Missing {
		t.Fatalf("the studio hears %+v", l)
	}
	ask() // asking again makes no second copy
	if c, b, _ := do(t, "GET", fmt.Sprintf("%sstudio/wave/%d", api, song), ""); c != 200 || len(b) < 110 || len(b) > 130 || b[60] < 10 {
		t.Errorf("the wave of 3 seconds gave %d with %d heights", c, len(b))
	}

	ctx, stop := context.WithCancel(context.Background())
	working := make(chan struct{})
	go func() { defer close(working); s.Work(ctx) }()
	defer func() { stop(); <-working }()
	settled := func() {
		t.Helper()
		for range 600 {
			_, b, _ := do(t, "GET", api+"jobs", "")
			if strings.Contains(b, `"waiting":0`) {
				if strings.Contains(b, `"error"`) {
					t.Fatalf("a job failed: %s", b)
				}
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the queue never emptied")
	}
	settled()
	if l := ask(); !l[0].Standin || l[0].Making || l[0].W != 2560 {
		t.Fatalf("afterwards the studio hears %+v", l)
	}
	if c, err := tool.Probe(ctx, s.standinPath(Item{ID: big, MTime: mtime(t, s, big)})); err != nil || c.H != 720 {
		t.Errorf("the lighter copy is %+v, %v", c, err)
	}

	var words bytes.Buffer
	png.Encode(&words, image.NewNRGBA(image.Rect(0, 0, 60, 20)))
	project := fmt.Sprintf(`{"studio":1,"w":1920,"h":1080,"fps":10,"tracks":[
		{"kind":"picture","clips":[{"id":"w","kind":"text","at":0,"len":10,"w":600,"h":200}]},
		{"kind":"picture","clips":[{"id":"v","kind":"video","file":%d,"at":0,"len":15,"w":2560,"h":1440},{"id":"p","kind":"photo","file":%d,"at":15,"len":5,"w":900,"h":600}]},
		{"kind":"sound","clips":[{"id":"s","kind":"sound","file":%d,"at":5,"len":10}]}]}`, big, photo, song)
	send := func(name, project string) string {
		return fmt.Sprintf(`{"name":%q,"side":360,"project":%s,"words":{"w":%q}}`, name, project, base64.StdEncoding.EncodeToString(words.Bytes()))
	}
	must(t, "POST", api+"studio/export", send("My film", project))
	settled()
	film := must(t, "GET", fmt.Sprintf("%sitems/%d", api, id("My film.mp4")), "")
	if film["w"] != 640.0 || film["h"] != 360.0 || film["durationMs"] != 2000.0 || film["dir"] != "Uploads/Studio" || film["source"] != nil {
		t.Errorf("the film is %v", film)
	}
	for _, bad := range []string{strings.Replace(project, fmt.Sprintf(`"file":%d`, song), `"file":999`, 1), `{"studio":1,"w":1920,"h":1080,"fps":10,"tracks":[]}`, `{}`,
		`{"studio":1,"w":1920,"h":1080,"fps":10,"tracks":[{"kind":"picture","clips":[{"id":"w","kind":"text","at":0,"len":10}]}]}`} {
		if c, b, _ := do(t, "POST", api+"studio/export", send("x", bad)); c != 422 {
			t.Errorf("%s gave %d %s", bad, c, b)
		}
	}
}

func mtime(t *testing.T, s *Server, id int64) int64 {
	i, err := s.findItem(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return i.MTime
}

// picture is a PNG of a size.
func picture(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
