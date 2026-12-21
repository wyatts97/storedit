package server

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
)

const wish = `{"video":{"codec":"hevc","crf":26,"audio":"copy"},"photo":{"format":"webp","quality":80,"exact":true}}`

func TestCompress(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api, ctx := h.URL+"/api/", context.Background()
	s.Clips, s.Thumbs.FFmpeg = tool, tool.FFmpeg
	dir := filepath.Join(s.Uploads, "2024", "05")
	os.MkdirAll(dir, 0o755)
	film, shot, theirs := filepath.Join(dir, "IMG_1.MOV"), filepath.Join(dir, "Screen.png"), filepath.Join(s.Root, "theirs.png")
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "mandelbrot=s=480x270:r=30:end_scale=0.01:maxiter=200", "-t", "4", "-metadata", "creation_time=2024-05-06T07:08:09Z",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "6", "-pix_fmt", "yuv420p", film).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	m := image.NewNRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x / 9), uint8(y), uint8(x), 255})
		}
	}
	var b bytes.Buffer
	(&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, m)
	os.WriteFile(shot, b.Bytes(), 0o644)
	os.WriteFile(theirs, b.Bytes(), 0o644)
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	id := func(name string) (n int64) {
		t.Helper()
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE name = ?`, name).Scan(&n); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return n
	}
	video, screen, jpg := id("IMG_1.MOV"), id("Screen.png"), id("100% sun_set.jpg")

	for n, x := range map[int64]string{id("theirs.png"): "sandboxed", jpg: "sandboxed"} {
		if got := must(t, "POST", fmt.Sprintf("%scompress/%d", api, n), wish); !strings.Contains(fmt.Sprint(got["why"]), x) || got["after"] != nil {
			t.Errorf("file %d gave %v", n, got)
		}
	}
	if got := must(t, "POST", fmt.Sprintf("%scompress/%d", api, jpg), strings.Replace(wish, "{", `{"keep":true,`, 1)); got["why"] != nil || got["after"] == nil || got["picture"] == nil {
		t.Errorf("a JPEG that stays gave %v", got)
	}
	was := must(t, "GET", fmt.Sprintf("%sitems/%d", api, video), "")
	x := must(t, "POST", fmt.Sprintf("%scompress/%d", api, video), wish)
	if x["why"] != nil || x["after"].(float64) > 0.8*x["size"].(float64) || x["picture"] == nil || x["like"] == nil {
		t.Fatalf("the video gave %v", x["why"])
	}
	if y := must(t, "POST", fmt.Sprintf("%scompress/%d", api, screen), wish); y["why"] != nil || y["after"].(float64) > 0.5*y["size"].(float64) {
		t.Fatalf("the PNG gave %v", y)
	}
	if l, _ := filepath.Glob(filepath.Join(s.Uploads, ".partial", "*")); len(l) > 0 {
		t.Errorf("a trial left %v", l)
	}

	must(t, "POST", api+"albums", fmt.Sprintf(`{"name":"Trip","ids":[%d]}`, video))
	do(t, "POST", api+"favourites/add", fmt.Sprintf(`{"ids":[%d]}`, video))
	if c, _, _ := do(t, "POST", api+"compress", fmt.Sprintf(`{"ids":[%d],"video":{"codec":"hevc","crf":26,"audio":"copy","extra":"-i a.mp4"}}`, video)); c != 422 {
		t.Errorf("an argument that names a file gave %d", c)
	}
	body := strings.Replace(wish, "{", fmt.Sprintf(`{"ids":[%d,%d,%d],`, video, screen, jpg), 1)
	if n := must(t, "POST", api+"compress", body); n["jobs"] != 2.0 || len(n["left"].([]any)) != 1 {
		t.Fatalf("queued %v", n)
	}
	if n := must(t, "POST", api+"compress", body)["jobs"]; n != 0.0 {
		t.Errorf("the same files were queued twice: %v", n)
	}
	work(t, s)
	idle(t, api)

	// The new file has the place and all that belonged to the old one.
	var small, tiny int64
	s.Store.R.QueryRow(`SELECT file FROM replaced WHERE was = ?`, video).Scan(&small)
	s.Store.R.QueryRow(`SELECT file FROM replaced WHERE was = ?`, screen).Scan(&tiny)
	now := must(t, "GET", fmt.Sprintf("%sitems/%d", api, small), "")
	if now["name"] != "IMG_1.MOV" || now["dir"] != was["dir"] || now["taken"] != was["taken"] || now["favourite"] != true || len(now["albums"].([]any)) != 1 || now["w"] != was["w"] || now["size"].(float64) > 0.8*was["size"].(float64) {
		t.Errorf("the smaller video says %v\nand the original said %v", now, was)
	}
	if p := must(t, "GET", fmt.Sprintf("%sitems/%d", api, tiny), ""); p["name"] != "Screen.webp" || p["type"] != "image/webp" {
		t.Errorf("the smaller picture says %v", p)
	}
	if u := must(t, "GET", fmt.Sprintf("%sitems/%d", api, video), "")["until"].(float64); time.Until(time.Unix(int64(u), 0)) < waits-time.Hour {
		t.Errorf("the original is deleted at %v", u)
	}
	in := func(list string, n int64) bool {
		_, b, _ := do(t, "GET", api+list, "")
		return strings.Contains(strings.ReplaceAll(strings.ReplaceAll(b, "[", ","), "]", ","), fmt.Sprintf(",%d,", n))
	}
	if !in("library", small) || in("library", video) || !in("trash", video) {
		t.Error("the library and the trash do not show what they should")
	}

	// It stays that way when the folder is read again, and nothing is deleted early.
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(film); err != nil {
		t.Fatalf("the original was deleted early: %v", err)
	}
	size, sum := int64(was["size"].(float64)), ""
	sum, _ = sample(film, size)
	late := func() {
		s.Store.W.Exec(`UPDATE files SET until = 1 WHERE until > 0`)
		if err := s.Rescan(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// As long as the smaller file is not in the library, the original stays.
	do(t, "POST", api+"trash", fmt.Sprintf(`{"ids":[%d]}`, small))
	late()
	if _, err := os.Stat(film); err != nil {
		t.Fatalf("the original was deleted while the smaller file was in the trash: %v", err)
	}
	if _, err := os.Stat(shot); err == nil {
		t.Error("the original picture is still there after 30 days")
	}
	do(t, "POST", api+"trash/restore", fmt.Sprintf(`{"ids":[%d]}`, small))
	late()
	if fi, err := os.Stat(film); err != nil || fi.Size() == size {
		t.Error("the original video is still there after 30 days")
	} // and the smaller one has its name
	if n := id("IMG_1.MOV"); n != small {
		t.Errorf("file %d has the name on disk in place of %d", n, small)
	}
	if p := must(t, "GET", fmt.Sprintf("%sitems/%d", api, small), ""); p["name"] != "IMG_1.MOV" {
		t.Errorf("it is called %v", p["name"])
	}
	// A project that knows the old id finds the new file, and a phone does not send the original again.
	if p := must(t, "GET", fmt.Sprintf("%sitems/%d", api, video), ""); p["id"] != float64(small) {
		t.Errorf("the old id gives %v", p)
	}
	if _, b, _ := do(t, "POST", api+"uploads/have", fmt.Sprintf(`[{"size":%d,"sample":"%s"}]`, size, sum)); !strings.Contains(b, fmt.Sprintf(`"file":[%d]`, small)) {
		t.Errorf("a phone is told %s", b)
	}
}

// Keeping both makes a new file and leaves everything else alone.
func TestCompressKeep(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api := h.URL + "/api/"
	s.Clips, s.Thumbs.FFmpeg = tool, tool.FFmpeg
	work(t, s)
	before := must(t, "GET", api+"items/1", "")
	must(t, "POST", api+"compress", `{"ids":[1],"keep":true,"photo":{"format":"jpeg","quality":100}}`)
	idle(t, api)
	var name, dir string
	if err := s.Store.R.QueryRow(`SELECT name, dir FROM files WHERE source = 1`).Scan(&name, &dir); err != nil || dir != "Converted" || !strings.HasSuffix(name, " compressed.jpg") {
		t.Errorf("it made %s in %s, %v", name, dir, err)
	}
	if now := must(t, "GET", api+"items/1", ""); now["size"] != before["size"] || now["until"] != before["until"] {
		t.Errorf("the original changed to %v", now)
	}
}

// A result that may not be whole never replaces the original. It is kept, so that someone can look at it.
func TestCompressDoubt(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api := h.URL + "/api/"
	s.Clips, s.Thumbs.FFmpeg, s.Live = tool, tool.FFmpeg, true
	p := filepath.Join(s.Root, "short.mp4") // says it lasts 10 seconds, and has far less
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=25:d=10", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "5", "-pix_fmt", "yuv420p", "-movflags", "+faststart", p).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	fi, _ := os.Stat(p)
	if err := os.Truncate(p, fi.Size()/2); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	work(t, s)
	for n, keep := range []string{"true", "false"} {
		must(t, "POST", api+"compress", `{"ids":[2],"keep":`+keep+`,"video":{"codec":"h264","crf":30,"audio":"copy"}}`)
		for range 300 {
			var left int
			if s.Store.R.QueryRow(`SELECT count(*) FROM jobs WHERE error = ''`).Scan(&left); left == 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		var why string
		var made, gone int
		s.Store.R.QueryRow(`SELECT error FROM jobs ORDER BY id DESC LIMIT 1`).Scan(&why)
		s.Store.R.QueryRow(`SELECT count(*) FROM files WHERE source = 2 AND dir = 'Converted'`).Scan(&made)
		s.Store.R.QueryRow(`SELECT count(*) FROM files WHERE id = 2 AND trashed > 0`).Scan(&gone)
		if !strings.HasPrefix(why, "It lasts ") || !strings.Contains(why, "in Converted") || made != n+1 || gone != 0 {
			t.Errorf("keep %s: %q, %d made, %d in the trash", keep, why, made, gone)
		}
	}
}

// An original that someone takes back out of the trash is no longer deleted by itself.
func TestCompressTakenBack(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	api, ctx := h.URL+"/api/", context.Background()
	s.Clips, s.Thumbs.FFmpeg, s.Live = tool, tool.FFmpeg, true
	var b bytes.Buffer
	(&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, image.NewNRGBA(image.Rect(0, 0, 400, 300)))
	p := filepath.Join(s.Root, "a.png")
	os.WriteFile(p, b.Bytes(), 0o644)
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	work(t, s)
	must(t, "POST", api+"compress", strings.Replace(wish, "{", `{"ids":[2],`, 1))
	idle(t, api)
	if _, err := os.Stat(filepath.Join(s.Root, "a.webp")); err != nil {
		t.Fatalf("in live mode the smaller file belongs beside the original: %v", err)
	}
	do(t, "POST", api+"trash/restore", `{"ids":[2]}`)
	do(t, "POST", api+"trash", `{"ids":[2]}`)
	s.Store.W.Exec(`UPDATE files SET until = 1 WHERE until > 0`)
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("it was deleted: %v", err)
	}
}
