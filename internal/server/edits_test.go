package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
)

func fingerprint(t *testing.T, p string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

// must makes a request that has to work and returns its JSON.
func must(t *testing.T, method, url, body string) map[string]any {
	t.Helper()
	c, b, _ := do(t, method, url, body)
	if c != 200 && c != 204 {
		t.Fatalf("%s %s gave %d: %s", method, url, c, b)
	}
	if c == 204 {
		return nil
	}
	return decode(t, b)
}

func shape(t *testing.T, url string) string {
	t.Helper()
	c, b, _ := do(t, "GET", url, "")
	m, err := jpeg.DecodeConfig(strings.NewReader(b))
	if c != 200 || err != nil {
		t.Fatalf("%s gave %d, %v", url, c, err)
	}
	return fmt.Sprintf("%dx%d", m.Width, m.Height)
}

func TestPhotoEdits(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	original := fingerprint(t, filepath.Join(s.Root, "100% sun_set.jpg"))
	library := func() string { _, b, _ := do(t, "GET", api+"library", ""); return b }

	first := must(t, "POST", api+"items/1/edits", `{"turn":1,"exposure":20}`)["edit"]
	if got := shape(t, api+"file/1") + " " + shape(t, api+"thumb/1") + " " + shape(t, api+"preview/1") + " " + shape(t, api+"file/1?original"); got != "600x900 213x320 600x900 900x600" {
		t.Fatalf("after turning: %s", got)
	}
	if b := library(); !strings.Contains(b, `"r":[666]`) {
		t.Fatalf("the library has the old shape: %s", b)
	}
	second := must(t, "POST", api+"items/1/edits", `{"crop":[0,0,0.5,0.5]}`)["edit"]
	if got := shape(t, api+"file/1"); got != "450x300" {
		t.Fatalf("after cropping: %s", got)
	}
	_, _, head := do(t, "GET", api+"file/1?download=1", "")
	if d := head.Get("Content-Disposition"); !strings.Contains(d, "sun_set edited.jpg") {
		t.Fatalf("downloads as %s", d)
	}
	i := must(t, "GET", api+"items/1", "")
	if i["w"] != 450.0 || i["original"].(map[string]any)["w"] != 900.0 || len(i["history"].([]any)) != 2 || i["edit"] != second {
		t.Fatalf("item says %v", i)
	}

	// Pictures are kept by the browser only under the version they belong to.
	for v, want := range map[string]bool{"": false, "&v=1": false, fmt.Sprintf("&v=%.0f", must(t, "GET", api+"library", "")["v"].([]any)[0]): true} {
		_, _, head := do(t, "GET", api+"thumb/1?"+v, "")
		if got := strings.Contains(head.Get("Cache-Control"), "immutable"); got != want {
			t.Errorf("thumb?%s is kept: %v", v, got)
		}
	}

	// Back to the first edit, then to the original. Nothing is forgotten.
	must(t, "POST", api+"edits", fmt.Sprintf(`{"set":[{"file":1,"edit":%v}]}`, first))
	if got := shape(t, api+"file/1"); got != "600x900" {
		t.Fatalf("back to the first edit: %s", got)
	}
	must(t, "POST", api+"items/1/edits", `{}`)
	if i := must(t, "GET", api+"items/1", ""); i["edit"] != 0.0 || len(i["history"].([]any)) != 2 {
		t.Fatalf("after going back to the original: %v", i)
	}
	if c, _, _ := do(t, "POST", api+"edits", `{"set":[{"file":1,"edit":999}]}`); c != 404 {
		t.Fatalf("an edit that does not exist gave %d", c)
	}
	for _, bad := range []string{`{"crop":[0,0,2,1]}`, `nonsense`} {
		if c, _, _ := do(t, "POST", api+"items/1/edits", bad); c != 422 {
			t.Errorf("%s gave %d", bad, c)
		}
	}

	// A copy is a file of its own, on the same day.
	must(t, "POST", api+"edits", fmt.Sprintf(`{"set":[{"file":1,"edit":%v}]}`, second))
	id := must(t, "POST", api+"items/1/copy", `{"turn":1}`)["file"]
	copied := must(t, "GET", fmt.Sprintf("%sitems/%v", api, id), "")
	if copied["name"] != "100  sun_set edited.jpg" || copied["w"] != 600.0 || copied["taken"] != i["taken"] || copied["edit"] != 0.0 {
		t.Fatalf("the copy is %v", copied)
	}

	// Pasting changes light and colour, and keeps the crop.
	pasted := must(t, "POST", api+"edits/paste", fmt.Sprintf(`{"ids":[1,%v],"look":{"filter":"mono","strength":100,"turn":2}}`, id))
	if l := pasted["before"].([]any); len(l) != 2 {
		t.Fatalf("pasted onto %v", l)
	}
	if got := fmt.Sprint(must(t, "GET", api+"items/1", "")["recipe"]); got != "map[crop:[0 0 0.5 0.5] filter:mono strength:100]" {
		t.Fatalf("after pasting: %s", got)
	}
	back, _ := json.Marshal(map[string]any{"set": pasted["before"]})
	must(t, "POST", api+"edits", string(back))
	if got := must(t, "GET", api+"items/1", "")["edit"]; got != second {
		t.Fatalf("undoing the paste gave %v", got)
	}

	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := must(t, "GET", api+"items/1", "")["edit"]; got != second {
		t.Fatalf("a rescan lost the edit: %v", got)
	}
	if fingerprint(t, filepath.Join(s.Root, "100% sun_set.jpg")) != original {
		t.Fatal("the original was changed")
	}
}

func TestVideoEdits(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api := h.URL + "/api/"
	s.Clips, s.Thumbs.FFmpeg = tool, tool.FFmpeg
	src := filepath.Join(s.Root, "clip.mp4")
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=6", "-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-pix_fmt", "yuv420p", src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	original := fingerprint(t, src)
	os.MkdirAll(filepath.Join(s.Uploads, ".partial"), 0o755)
	os.WriteFile(filepath.Join(s.Uploads, ".partial", "job-1-old.mp4"), []byte("left by a crash"), 0o644)
	ctx, stop := context.WithCancel(context.Background())
	working := make(chan struct{})
	go func() { defer close(working); s.Work(ctx) }()
	defer func() { stop(); <-working }()
	settled := func() {
		t.Helper()
		for range 400 {
			_, b, _ := do(t, "GET", api+"jobs", "")
			if strings.Contains(b, `"waiting":0`) && strings.Contains(b, `"jobs":[]`) {
				return
			}
			if strings.Contains(b, `"error"`) {
				t.Fatalf("a job failed: %s", b)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the queue never emptied")
	}
	length := func(id any) float64 {
		t.Helper()
		return must(t, "GET", fmt.Sprintf("%sitems/%v", api, id), "")["durationMs"].(float64)
	}

	if k := must(t, "GET", api+"items/2/key?at=2.7", "")["at"]; k != 2.0 {
		t.Fatalf("cutting point %v", k)
	}
	first := must(t, "POST", api+"items/2/edits", `{"parts":[[2,5]]}`)["edit"]
	settled()
	if d := length(2); d < 2900 || d > 3100 {
		t.Fatalf("after trimming it lasts %v", d)
	}
	_, whole, _ := do(t, "GET", api+"file/2", "")
	if bytes.Equal([]byte(whole), nil) || len(whole) >= int(must(t, "GET", api+"items/2", "")["size"].(float64)) {
		t.Fatalf("the trimmed video is %d bytes", len(whole))
	}
	if got := shape(t, api+"items/2/strip"); got != "3184x112" && got != "3200x112" {
		t.Errorf("the strip of frames is %s", got)
	}
	// The player's pictures follow the edit, and are kept.
	v := must(t, "GET", api+"items/2", "")["edit"]
	if got := shape(t, api+"items/2/sheet"); got != "1920x1080" {
		t.Errorf("the seekbar's pictures are %s", got)
	}
	if l, _ := filepath.Glob(filepath.Join(s.Thumbs.Dir, "02", fmt.Sprintf("2-*-e%v-t.jpg", v))); len(l) != 1 {
		t.Errorf("%d sheets were kept", len(l))
	}
	if c, _, _ := do(t, "GET", api+"items/1/sheet", ""); c != 404 {
		t.Errorf("a photo's sheet gave %d", c)
	}

	// A new edit always starts from the original, not from the last result.
	must(t, "POST", api+"items/2/edits", `{"speed":2,"mute":true,"turn":1}`)
	settled()
	if i := must(t, "GET", api+"items/2", ""); i["w"] != 180.0 || i["durationMs"].(float64) > 3100 || i["type"] != "video/mp4" {
		t.Fatalf("after the second edit: %v", i)
	}

	// Light and colour are for videos too; straightening is not.
	must(t, "POST", api+"items/2/edits", `{"filter":"mono","strength":100,"exposure":20,"tilt":5}`)
	settled()
	if got := fmt.Sprint(must(t, "GET", api+"items/2", "")["recipe"]); got != "map[exposure:20 filter:mono strength:100]" {
		t.Fatalf("the look of a video is kept as %s", got)
	}
	_, pic, _ := do(t, "GET", api+"thumb/2", "")
	grey, err := jpeg.Decode(strings.NewReader(pic))
	if err != nil {
		t.Fatal(err)
	}
	for x := range grey.Bounds().Dx() {
		r, g, b, _ := grey.At(x, grey.Bounds().Dy()/2).RGBA()
		if max(r, g, b)-min(r, g, b) > 12<<8 {
			t.Fatalf("the video in black and white has the colour %d %d %d", r>>8, g>>8, b>>8)
		}
	}

	// Even when its file is lost, an old edit can come back.
	made, _ := filepath.Glob(filepath.Join(s.Uploads, ".edited", "*"))
	if len(made) != 3 {
		t.Fatalf("made videos: %v", made)
	}
	for _, p := range made {
		os.Remove(p)
	}
	must(t, "POST", api+"edits", fmt.Sprintf(`{"set":[{"file":2,"edit":%v}]}`, first))
	settled()
	if i := must(t, "GET", api+"items/2", ""); i["edit"] != first || i["w"] != 320.0 {
		t.Fatalf("back to the first edit: %v", i)
	}

	frame := must(t, "POST", api+"items/2/frame", `{"at":1.5}`)["file"]
	if f := must(t, "GET", fmt.Sprintf("%sitems/%v", api, frame), ""); f["name"] != "clip at 1s.jpg" || f["w"] != 320.0 {
		t.Fatalf("the frame is %v", f)
	}
	must(t, "POST", api+"items/2/copy", `{"parts":[[0,1]]}`)
	must(t, "POST", api+"join", `{"ids":[2,2]}`)
	settled()
	_, b, _ := do(t, "GET", api+"search?q=clip%20", "")
	var ids []int
	json.Unmarshal([]byte(b), &ids)
	got := map[string]float64{}
	for _, id := range ids {
		i := must(t, "GET", fmt.Sprintf("%sitems/%v", api, id), "")
		got[i["name"].(string)] = i["durationMs"].(float64)
	}
	if d := got["clip joined.mp4"]; d < 5800 || d > 6200 {
		t.Errorf("joined: %v", got)
	}
	if d := got["clip edited.mp4"]; d < 900 || d > 1100 {
		t.Errorf("copied: %v", got)
	}
	if c, _, _ := do(t, "POST", api+"join", `{"ids":[1,2]}`); c != 422 {
		t.Errorf("joining a photo gave %d", c)
	}

	// Deleting a file for good takes its edited videos along, and no others.
	for _, id := range ids {
		if must(t, "GET", fmt.Sprintf("%sitems/%v", api, id), "")["name"] != "clip edited.mp4" {
			continue
		}
		must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, id), `{"mute":true}`)
		settled()
		mine := filepath.Join(s.Uploads, ".edited", fmt.Sprintf("%d-*", id))
		if l, _ := filepath.Glob(mine); len(l) != 1 {
			t.Fatalf("edited videos of the copy: %v", l)
		}
		must(t, "POST", api+"trash", fmt.Sprintf(`{"ids":[%d]}`, id))
		must(t, "POST", api+"trash/delete", fmt.Sprintf(`{"ids":[%d]}`, id))
		if l, _ := filepath.Glob(mine); len(l) != 0 {
			t.Errorf("left after deleting: %v", l)
		}
	}
	if l, _ := filepath.Glob(filepath.Join(s.Uploads, ".edited", "2-*")); len(l) == 0 {
		t.Error("another file's edited video was deleted")
	}

	// Cancelling: the job goes, the shown version stays, and the edit that never was leaves no trace.
	stop()
	<-working
	before := len(must(t, "GET", api+"items/2", "")["history"].([]any))
	job := must(t, "POST", api+"items/2/edits", `{"flip":true}`)["job"]
	must(t, "DELETE", fmt.Sprintf("%sjobs/%v", api, job), "")
	if i := must(t, "GET", api+"items/2", ""); i["edit"] != first || len(i["history"].([]any)) != before {
		t.Errorf("after cancelling: %v", i)
	}
	if fingerprint(t, src) != original {
		t.Fatal("the original was changed")
	}
	if left, _ := filepath.Glob(filepath.Join(s.Uploads, ".partial", "*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Finalizing makes the edited video the only file, and the original goes to the trash.
func TestFinalize(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api := h.URL + "/api/"
	s.Clips, s.Thumbs.FFmpeg, s.Live = tool, tool.FFmpeg, true
	src := filepath.Join(s.Root, "clip.mp4")
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=6", "-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-pix_fmt", "yuv420p", src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	original := fingerprint(t, src)
	work(t, s)
	final := func(id any) (int, string) {
		c, b, _ := do(t, "POST", fmt.Sprintf("%sitems/%v/final", api, id), "{}")
		return c, b
	}
	if c, b := final(2); c != 422 || !strings.Contains(b, "Only an edited video") {
		t.Errorf("without an edit: %d %s", c, b)
	}
	must(t, "POST", api+"items/2/edits", `{"parts":[[1,5]]}`)
	idle(t, api)
	must(t, "POST", api+"items/2/edits", `{"parts":[[2,4]]}`)
	idle(t, api)
	album := must(t, "POST", api+"albums", `{"name":"Trip"}`)["id"]
	if _, err := s.Store.W.Exec(`INSERT INTO album_files (album, file) VALUES (?, 2)`, album); err != nil {
		t.Fatal(err)
	}
	_, shown, _ := do(t, "GET", api+"file/2", "")
	size := func(id float64) float64 { // as sorting and filtering have it
		d := must(t, "GET", api+"library/details", "")
		for n, x := range d["id"].([]any) {
			if x == id {
				return d["s"].([]any)[n].(float64)
			}
		}
		return -1
	}
	want := float64((len(shown) + 999) / 1000)
	if n := size(2); n != want {
		t.Errorf("the edited video counts as %v KB in place of %v", n, want)
	}

	s.Live = false
	if c, b := final(2); c != 422 || !strings.Contains(b, "sandboxed") {
		t.Errorf("in sandboxed mode: %d %s", c, b)
	}
	s.Live = true
	id := must(t, "POST", api+"items/2/final", "{}")["file"].(float64)
	i := must(t, "GET", fmt.Sprintf("%sitems/%v", api, id), "")
	if i["name"] != "clip.mp4" || i["edit"] != 0.0 || i["size"] != float64(len(shown)) || i["durationMs"].(float64) > 2200 || len(i["albums"].([]any)) != 1 || len(i["history"].([]any)) != 0 {
		t.Errorf("made %v", i)
	}
	if _, b, _ := do(t, "GET", fmt.Sprintf("%sfile/%v", api, id), ""); b != shown {
		t.Error("it is not the edited video")
	}
	if n := size(id); n != want {
		t.Errorf("afterwards it counts as %v KB in place of %v", n, want)
	}
	if l, _ := os.ReadDir(filepath.Join(s.Uploads, ".edited")); len(l) != 0 {
		t.Errorf("%d other versions were left", len(l))
	}
	if c, _ := final(2); c != 422 {
		t.Errorf("a second time gives %d", c)
	}

	// Now it can be compressed in its place.
	if r := must(t, "POST", api+"compress", fmt.Sprintf(`{"ids":[%v],"video":{"codec":"h264","crf":40,"audio":"copy"}}`, id)); r["jobs"] != 1.0 {
		t.Errorf("compressing it: %v", r)
	}
	idle(t, api)

	// The original is as it was, without its edits.
	if fingerprint(t, src) != original {
		t.Error("the original changed")
	}
	do(t, "POST", api+"trash/restore", `{"ids":[2]}`)
	if o := must(t, "GET", api+"items/2", ""); o["edit"] != 0.0 || o["durationMs"].(float64) < 5900 || len(o["history"].([]any)) != 0 {
		t.Errorf("restored: %v", o)
	}
}

// An edit whose sound has slipped is made again, and never takes the place of the original.
func TestFinalizeInStep(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api := h.URL + "/api/"
	s.Clips, s.Thumbs.FFmpeg, s.Live = tool, tool.FFmpeg, true
	run := func(args ...string) {
		t.Helper()
		if b, err := exec.Command(tool.FFmpeg, append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	src := filepath.Join(s.Root, "clip.mp4")
	run("-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=12", "-f", "lavfi", "-i", "aevalsrc='(0.05+pow(sin(t*1.7)*sin(t*2.9+1),2))*(random(0)-0.5)':s=44100:c=stereo:d=12",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-pix_fmt", "yuv420p", "-c:a", "aac", src)
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	work(t, s)
	must(t, "POST", api+"items/2/edits", `{"parts":[[0,4],[6,11]]}`)
	idle(t, api)
	l, _ := filepath.Glob(filepath.Join(s.Uploads, ".edited", "*.mp4"))
	if len(l) != 1 {
		t.Fatalf("made %v", l)
	}
	late := filepath.Join(t.TempDir(), "late.mp4") // as older versions could make it
	run("-i", l[0], "-c:v", "copy", "-af", "adelay=250:all=1", late)
	b, _ := os.ReadFile(late)
	if err := os.WriteFile(l[0], b, 0o644); err != nil {
		t.Fatal(err)
	}
	if c, b, _ := do(t, "POST", api+"items/2/final", "{}"); c != 422 || !strings.Contains(b, "out of step") {
		t.Fatalf("finalizing it: %d %s", c, b)
	}
	idle(t, api)
	if i := must(t, "GET", api+"items/2", ""); i["edit"] != 2.0 {
		t.Errorf("it was not made again: %v", i)
	}
	must(t, "POST", api+"items/2/final", "{}")
}

func TestTurningMany(t *testing.T) {
	h, s, pic := start(t)
	api := h.URL + "/api/"
	other := put(t, s, "trip", "b.jpg", append(pic, 1))
	must(t, "POST", api+"items/1/edits", `{"exposure":20,"crop":[0.1,0.2,0.3,0.4]}`)
	shape := func(id int64) string {
		return fmt.Sprint(must(t, "GET", fmt.Sprintf("%sitems/%d", api, id), "")["recipe"])
	}
	was := shape(1)
	first := must(t, "POST", api+"edits/turn", fmt.Sprintf(`{"ids":[1,%d,999],"turn":1}`, other))
	if l := first["before"].([]any); len(l) != 2 || first["making"] != 0.0 {
		t.Fatalf("turned %v", first)
	}
	if got := shape(1); got != "map[crop:[0.4 0.1 0.4 0.3] exposure:20 turn:1]" {
		t.Errorf("the crop did not turn along: %s", got)
	}
	if x := must(t, "GET", fmt.Sprintf("%sitems/%d", api, other), ""); x["w"] != 600.0 || x["h"] != 900.0 {
		t.Errorf("turned to %v by %v", x["w"], x["h"])
	}
	must(t, "POST", api+"edits/turn", fmt.Sprintf(`{"ids":[%d],"turn":3}`, other)) // back again
	if x := must(t, "GET", fmt.Sprintf("%sitems/%d", api, other), ""); x["edit"] != 0.0 {
		t.Errorf("turning back left edit %v", x["edit"])
	}
	back, _ := json.Marshal(map[string]any{"set": first["before"]})
	must(t, "POST", api+"edits", string(back))
	if got := shape(1); got != was {
		t.Errorf("undoing gave %s", got)
	}
	for _, bad := range []string{"0", "4", "-1"} {
		if c, _, _ := do(t, "POST", api+"edits/turn", `{"ids":[1],"turn":`+bad+`}`); c != 422 {
			t.Errorf("turning by %s gave %d", bad, c)
		}
	}
}

func TestTurningVideosTwiceAddsUp(t *testing.T) {
	api, _, id := lanes(t) // nothing takes from the queue here
	v := id("b.mp4")
	for range 2 {
		if x := must(t, "POST", api+"edits/turn", fmt.Sprintf(`{"ids":[%d],"turn":1}`, v)); x["making"] != 1.0 {
			t.Fatalf("turned %v", x)
		}
	}
	if q := must(t, "GET", api+"jobs", ""); q["waiting"] != 1.0 {
		t.Errorf("the queue is %v", q)
	}
	l := must(t, "GET", fmt.Sprintf("%sitems/%d", api, v), "")["history"].([]any)
	if got := fmt.Sprint(l[0].(map[string]any)["recipe"]); got != "map[turn:2]" {
		t.Errorf("two turns gave %s", got)
	}
}
