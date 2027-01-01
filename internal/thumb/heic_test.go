package thumb

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"storedit/internal/heiftest"
	"storedit/internal/meta"
)

// heicMaker gives a Maker that can draw HEIC, or skips without ffmpeg and libx265.
func heicMaker(t *testing.T) (*Maker, string) {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	if _, err := heiftest.Make(ff, dir, heiftest.Picture{W: 64, H: 48}); err != nil {
		t.Skip("ffmpeg cannot make HEVC here: ", err)
	}
	return New(filepath.Join(dir, "thumbs"), ff), dir
}

// TestHEIC draws HEIC photos turned and mirrored every way, and checks that each comes
// out the way up a JPEG with the same EXIF orientation does.
func TestHEIC(t *testing.T) {
	m, dir := heicMaker(t)
	if oldFFmpeg() {
		t.Skip("needs ffmpeg 8.1: such photos are refused before that")
	}
	for q := range 4 {
		for mirror := range 3 {
			p := heiftest.Picture{W: 64, H: 48, Turn: q, Mirror: mirror, Taken: "2024:05:06 07:08:09", Grid: (q+mirror)%2 == 1}
			b, err := heiftest.Make(m.FFmpeg, dir, p)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "p.heic")
			if err := os.WriteFile(path, b, 0o644); err != nil {
				t.Fatal(err)
			}
			h, err := meta.ReadHEIF(bytes.NewReader(b), int64(len(b)))
			if err != nil {
				t.Fatal(err)
			}
			_, _, orient := h.Shown()
			// The same picture as stored, turned the way EXIF says.
			stored := image.NewRGBA(image.Rect(0, 0, 64, 48))
			for y := range 48 {
				for x := range 64 {
					c := color.RGBA{0, 0, 255, 255}
					if x < 16 && y < 16 {
						c = color.RGBA{255, 0, 0, 255}
					}
					stored.Set(x, y, c)
				}
			}
			want := turn(stored, orient)
			got, err := decodeHEIC(path, h, 1000, 1000)
			if err != nil {
				t.Fatal(err)
			}
			if got.Rect != want.Rect {
				t.Fatalf("turn %d mirror %d: drawn %v, want %v", q, mirror, got.Rect, want.Rect)
			}
			w, ht := got.Rect.Dx(), got.Rect.Dy()
			for _, at := range [][2]int{{4, 4}, {w - 5, 4}, {4, ht - 5}, {w - 5, ht - 5}} {
				g, e := got.RGBAAt(at[0], at[1]), want.RGBAAt(at[0], at[1])
				if (g.R > 128) != (e.R > 128) {
					t.Errorf("turn %d mirror %d: corner %v is %v, want %v", q, mirror, at, g, e)
				}
			}
			// Through the thumbnail and the full picture as the server asks for them.
			for _, size := range []Size{Grid, Full} {
				out, err := m.Get(t.Context(), Source{ID: int64(q*3 + mirror + 1), MTime: int64(size), Path: path, Kind: meta.Photo, Orient: 1, Size: size})
				if err != nil {
					t.Fatal(err)
				}
				f, _ := os.Open(out)
				c, err := jpeg.DecodeConfig(f)
				f.Close()
				if err != nil || c.Width != w || c.Height != ht {
					t.Errorf("size %d: %dx%d, %v; want %dx%d", size, c.Width, c.Height, err, w, ht)
				}
				if size == Full {
					f, _ := os.Open(out)
					in, err := meta.Read(f, 0, "x.jpg")
					f.Close()
					if err != nil || in.Taken.Year() != 2024 {
						t.Errorf("the full picture lost its date: %+v %v", in, err)
					}
				}
			}
		}
	}
}
