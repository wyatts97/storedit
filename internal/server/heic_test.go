package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
	"storedit/internal/heiftest"
	"storedit/internal/thumb"
)

// TestHEIC: a HEIC photo is in the library, shown to browsers as JPEG and downloaded as it is.
func TestHEIC(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	if clip.Old(ff) {
		t.Skip("needs ffmpeg 8.1: photos made of tiles are refused before that")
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

// TestRAW: so is a RAW photo, which can be edited too, but never compressed.
func TestRAW(t *testing.T) {
	h, s, _ := start(t)
	s.Thumbs = thumb.New(filepath.Join(t.TempDir(), "thumbs"), "")
	var j bytes.Buffer
	jpeg.Encode(&j, image.NewGray(image.Rect(0, 0, 1200, 800)), nil)
	le := binary.LittleEndian
	b := le.AppendUint16(le.AppendUint32([]byte("II*\x00"), 8), 4)
	for _, e := range [][3]uint32{{0x0103, 3, 6}, {0x0111, 4, 62}, {0x0112, 3, 6}, {0x0117, 4, uint32(j.Len())}} {
		b = le.AppendUint32(le.AppendUint32(le.AppendUint16(le.AppendUint16(b, uint16(e[0])), uint16(e[1])), 1), e[2])
	}
	b = append(append(b, 0, 0, 0, 0), j.Bytes()...)
	if err := os.WriteFile(filepath.Join(s.Root, "DSC_0001.NEF"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	it := must(t, "GET", h.URL+"/api/items/2", "")
	if it["w"] != 800.0 || it["h"] != 1200.0 || it["kind"] != 1.0 || it["editable"] != true {
		t.Fatalf("details: %v", it)
	}
	shown := func(w, h2 int) {
		t.Helper()
		for _, at := range []string{"file/2", "preview/2", "thumb/2"} {
			c, body, head := do(t, "GET", h.URL+"/api/"+at, "")
			im, err := jpeg.DecodeConfig(strings.NewReader(body))
			if c != 200 || err != nil || head.Get("Content-Type") != "image/jpeg" || at != "thumb/2" && (im.Width != w || im.Height != h2) {
				t.Errorf("%s: %d %s %dx%d %v", at, c, head.Get("Content-Type"), im.Width, im.Height, err)
			}
		}
	}
	shown(800, 1200)
	if c, body, head := do(t, "GET", h.URL+"/api/file/2?download=1", ""); c != 200 || body != string(b) || head.Get("Content-Type") != "image/x-nikon-nef" {
		t.Errorf("download: %d %s, %d bytes", c, head.Get("Content-Type"), len(body))
	}
	must(t, "POST", h.URL+"/api/items/2/edits", `{"crop":[0,0,1,0.5]}`)
	shown(800, 600)
	if c, body, head := do(t, "GET", h.URL+"/api/file/2?download=1", ""); c != 200 || !strings.HasPrefix(body, "\xff\xd8") || !strings.Contains(head.Get("Content-Disposition"), ".jpg") {
		t.Errorf("edited download: %d %v", c, head)
	}
	if now, err := os.ReadFile(filepath.Join(s.Root, "DSC_0001.NEF")); err != nil || !bytes.Equal(now, b) {
		t.Error("the RAW file was changed")
	}
	if _, err := s.Thumbs.Press(context.Background(), thumb.Source{Path: filepath.Join(s.Root, "DSC_0001.NEF"), Orient: 1}, thumb.Press{Format: "jpeg", Quality: 80}); err == nil || !strings.HasPrefix(err.Error(), "Only JPEG") {
		t.Error("a RAW file was compressed: ", err)
	}
}
