package thumb

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/draw"

	"storedit/internal/edit"
)

// The result is the same as the library's own, only sooner.
func TestResize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			a := uint8(255)
			if x > 300 {
				a = uint8(y * 255 / 299)
			}
			src.Set(x, y, color.NRGBA{uint8(x * 255 / 399), uint8(y * 255 / 299), uint8((x/20 + y/20) % 2 * 255), a})
		}
	}
	for _, size := range [][2]int{{150, 112}, {399, 10}, {1, 1}, {700, 500}} {
		got := resize(src, size[0], size[1])
		want := image.NewRGBA(got.Rect)
		draw.CatmullRom.Scale(want, want.Rect, src, src.Rect, draw.Src, nil)
		sum, worst := 0.0, 0.0
		for i := range got.Pix {
			d := math.Abs(float64(got.Pix[i]) - float64(want.Pix[i]))
			sum += d
			worst = max(worst, d)
		}
		if mean := sum / float64(len(got.Pix)); mean > 0.6 || worst > 6 {
			t.Errorf("%v differs by %.2f on average and %v at most", size, mean, worst)
		}
	}
}

func BenchmarkResize(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	for b.Loop() {
		resize(src, 2000, 1500)
	}
}

// Fine lines in a screenshot become an even grey. Picking a few pixels makes stripes of them.
func TestScreenshots(t *testing.T) {
	dir := t.TempDir()
	lines := image.NewNRGBA(image.Rect(0, 0, 1290, 2796))
	for i := range lines.Pix {
		lines.Pix[i] = 255
	}
	for y := 0; y < 2796; y += 2 {
		clear(lines.Pix[y*lines.Stride:][:lines.Stride])
		for x := range 1290 {
			lines.Pix[y*lines.Stride+x*4+3] = 255
		}
	}
	path := filepath.Join(dir, "shot.PNG")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	(&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, lines)
	f.Close()
	m := New(filepath.Join(dir, "made"), "")
	for _, s := range []Source{{ID: 1, Path: path}, {ID: 1, Path: path, Size: Large}, {ID: 1, Path: path, Edit: 2, Recipe: &edit.Recipe{Flip: true}}} {
		out, err := m.Get(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := os.Open(out)
		p, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		low, high := uint32(255), uint32(0)
		for y := 4; y < p.Bounds().Dy()-4; y++ { // the edges see less of the picture
			v, _, _, _ := p.At(p.Bounds().Dx()/2, y).RGBA()
			low, high = min(low, v>>8), max(high, v>>8)
		}
		if s.Size == Grid && (p.Bounds().Dy() != Height || low < 115 || high > 140) || s.Size == Large && high-low > 150 {
			t.Errorf("size %d, edit %d: %v from %d to %d", s.Size, s.Edit, p.Bounds(), low, high)
		}
	}
}

// Thumbnails from before screenshots were shrunk well are made again. Others stay.
func TestMadeAgain(t *testing.T) {
	dir := t.TempDir()
	var all []Source
	for id, name := range []string{"a.png", "b.jpg"} {
		path := filepath.Join(dir, name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if p := image.NewRGBA(image.Rect(0, 0, 30, 20)); name == "a.png" {
			png.Encode(f, p)
		} else {
			jpeg.Encode(f, p, nil)
		}
		f.Close()
		all = append(all, Source{ID: int64(id + 1), MTime: 7, Path: path})
	}
	m := New(filepath.Join(dir, "made"), "")
	was := []string{"01/1-7.jpg", "01/1-7-p.jpg", "02/2-7.jpg", "02/2-7-p.jpg"}
	for _, n := range was {
		os.MkdirAll(filepath.Join(m.Dir, filepath.Dir(n)), 0o755)
		os.WriteFile(filepath.Join(m.Dir, n), []byte("old"), 0o644)
	}
	if n := m.Fill(context.Background(), all); n != 1 {
		t.Errorf("made %d", n)
	}
	m.Get(context.Background(), Source{ID: 1, MTime: 7, Path: all[0].Path, Size: Large})
	if n := m.Fill(context.Background(), all); n != 0 {
		t.Errorf("made %d the second time", n)
	}
	for n, want := range map[string]bool{was[0]: false, was[1]: false, was[2]: true, was[3]: true, "01/1-7-c.jpg": true, "01/1-7-c-p.jpg": true} {
		if _, err := os.Stat(filepath.Join(m.Dir, n)); (err == nil) != want {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func BenchmarkScreenshot(b *testing.B) {
	src := image.NewNRGBA(image.Rect(0, 0, 1290, 2796))
	for b.Loop() {
		shrink(src, 147, 320, 2)
	}
}
