package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"storedit/internal/clip"
)

func TestSizeTag(t *testing.T) {
	for _, x := range []struct {
		w, h int
		want string
	}{
		{7680, 4320, "8K"}, {3840, 2160, "4K"}, {2160, 3840, "4K"}, {4096, 2160, "4K"}, {3840, 1600, "4K"}, {2560, 1440, "1440p"},
		{1920, 1080, "1080p"}, {1080, 1080, "1080p"}, {1440, 1080, "1080p"}, {1920, 800, "1080p"}, {1280, 720, "720p"}, {854, 480, ""}, {0, 0, ""},
	} {
		got := ""
		if n := sizeTag(x.w, x.h); n >= 0 {
			got = automatic[n]
		}
		if got != x.want {
			t.Errorf("%d x %d is %q, not %q", x.w, x.h, got, x.want)
		}
	}
	if automatic[tagHDR] != "HDR" || automatic[tagCompressed] != "Compressed" {
		t.Error("the places of the tags are wrong")
	}
}

func TestAutomatic(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t) // has a photo, 1
	api := h.URL + "/api/"
	s.Clips, s.Thumbs.FFmpeg, s.Live = tool, tool.FFmpeg, true
	make := func(name, size string, more ...string) {
		t.Helper()
		args := append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=" + size + ":r=10:d=2", "-c:v", "libx264", "-preset", "ultrafast", "-g", "10", "-pix_fmt", "yuv420p"}, more...)
		if b, err := exec.Command(tool.FFmpeg, append(args, filepath.Join(s.Root, name))...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	make("bright.mp4", "1920x1080", "-x264-params", "colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc")
	make("plain.mkv", "1280x720")
	make("small.mp4", "320x180")
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := func(name string) (n int64) {
		t.Helper()
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE name = ? AND trashed = 0`, name).Scan(&n); err != nil {
			t.Fatal(name, err)
		}
		return
	}
	tags := func(id int64) []string {
		out := []string{}
		for _, x := range must(t, "GET", fmt.Sprintf("%sitems/%d", api, id), "")["automatic"].([]any) {
			out = append(out, x.(string))
		}
		return out
	}
	want := func(id int64, w ...string) {
		t.Helper()
		for range 100 {
			if must(t, "GET", api+"automatic", "")["left"] == 0.0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if got := tags(id); !slices.Equal(got, w) {
			t.Errorf("file %d has %v in place of %v", id, got, w)
		}
	}
	bright, plain, small := id("bright.mp4"), id("plain.mkv"), id("small.mp4")

	// Off until an admin turns them on, and then nothing is read either.
	s.learn(context.Background())
	want(bright)
	if a := must(t, "GET", api+"automatic", ""); a["on"] != false || len(a["tags"].([]any)) != 0 {
		t.Errorf("before: %v", a)
	}
	if d := must(t, "GET", api+"library/details", ""); len(d["autos"].([]any)) != 0 {
		t.Errorf("details before: %v", d["autos"])
	}
	do(t, "PUT", api+"automatic", `{"on":true}`)
	want(bright, "1080p", "HDR")
	want(plain, "720p") // its size had to be read
	want(small)
	want(1)

	list := func(p string) (l []int64) {
		t.Helper()
		_, b, _ := do(t, "GET", api+p, "")
		if err := json.Unmarshal([]byte(b), &l); err != nil {
			t.Fatal(b)
		}
		return
	}
	if l := list("automatic/HDR/files"); !slices.Equal(l, []int64{bright}) {
		t.Errorf("HDR: %v", l)
	}
	if l := list("search?q=hdr"); !slices.Equal(l, []int64{bright}) {
		t.Errorf("searching for hdr: %v", l)
	}
	if l := list("automatic/none/files"); len(l) != 0 {
		t.Errorf("no such tag: %v", l)
	}
	d := must(t, "GET", api+"library/details", "")
	for n, x := range d["id"].([]any) {
		if got := int(d["a"].([]any)[n].(float64)); int64(x.(float64)) == bright && got != 1<<3|1<<tagHDR || int64(x.(float64)) == 1 && got != 0 {
			t.Errorf("file %v has bits %b", x, got)
		}
	}

	// They follow what is done in the app.
	work(t, s)
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, small), `{"parts":[[1,2]]}`)
	idle(t, api)
	want(small, "Edited")
	do(t, "POST", api+"edits", fmt.Sprintf(`{"set":[{"file":%d,"edit":0}]}`, small))
	want(small)
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, small), `{"parts":[[0,1]]}`)
	idle(t, api)
	final := int64(must(t, "POST", fmt.Sprintf("%sitems/%d/final", api, small), "{}")["file"].(float64))
	want(final, "Finalized")
	must(t, "POST", api+"compress", fmt.Sprintf(`{"ids":[%d],"video":{"codec":"h264","crf":45,"audio":"copy"}}`, final))
	idle(t, api)
	if l := list("automatic/compressed/files"); len(l) != 1 {
		t.Errorf("compressed: %v", l)
	} else {
		want(l[0], "Finalized", "Compressed")
	}
	must(t, "POST", fmt.Sprintf("%sitems/%d/copy", api, bright), `{"parts":[[0,1]]}`)
	idle(t, api)
	l := list("automatic/Edited/files")
	if len(l) != 1 || !slices.Contains(tags(l[0]), "1080p") {
		t.Errorf("a copy with an edit: %v", l)
	}

	// Off again leaves nothing to see, and the person's own tags alone.
	must(t, "POST", api+"tags", fmt.Sprintf(`{"name":"HDR","ids":[%d]}`, plain))
	do(t, "PUT", api+"automatic", `{"on":false}`)
	want(bright)
	if l := list("search?q=hdr"); !slices.Equal(l, []int64{plain}) {
		t.Errorf("their own tag: %v", l)
	}
}
