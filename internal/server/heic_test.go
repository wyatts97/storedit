package server

import (
	"context"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/heiftest"
	"storedit/internal/thumb"
)

// TestHEIC: a HEIC photo is in the library, shown to browsers as JPEG and downloaded as it is.
func TestHEIC(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	h, s, _ := start(t)
	b, err := heiftest.Make(ff, t.TempDir(), heiftest.Picture{W: 64, H: 48, Turn: 1, Taken: "2021:02:03 04:05:06", Grid: true})
	if err != nil {
		t.Skip("ffmpeg cannot make HEVC here: ", err)
	}
	s.Thumbs = thumb.New(filepath.Join(t.TempDir(), "thumbs"), ff)
	if err := os.WriteFile(filepath.Join(s.Root, "IMG_0001.HEIC"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	it := must(t, "GET", h.URL+"/api/items/2", "")
	if it["name"] != "IMG_0001.HEIC" || it["w"] != 48.0 || it["h"] != 64.0 || it["kind"] != 1.0 || it["taken"] != float64(time.Date(2021, 2, 3, 4, 5, 6, 0, time.UTC).Unix()) {
		t.Fatalf("details: %v", it)
	}
	for _, at := range []string{"file/2", "preview/2", "thumb/2"} {
		c, body, head := do(t, "GET", h.URL+"/api/"+at, "")
		im, err := jpeg.DecodeConfig(strings.NewReader(body))
		if c != 200 || err != nil || head.Get("Content-Type") != "image/jpeg" || im.Width*64 != im.Height*48 {
			t.Errorf("%s: %d %s %+v %v", at, c, head.Get("Content-Type"), im, err)
		}
	}
	if c, body, head := do(t, "GET", h.URL+"/api/file/2?download=1", ""); c != 200 || body != string(b) || head.Get("Content-Type") != "image/heic" {
		t.Errorf("download: %d %s, %d bytes", c, head.Get("Content-Type"), len(body))
	}
}
