package thumb

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"storedit/internal/edit"
	"storedit/internal/meta"
)

// A RAW photo is drawn from the JPEG in it, the way up the camera says.
func TestRAW(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	draw.Draw(m, m.Rect, image.NewUniform(color.RGBA{0, 0, 255, 255}), image.Point{}, draw.Src)
	draw.Draw(m, image.Rect(0, 0, 400, 400), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	var j bytes.Buffer
	jpeg.Encode(&j, m, nil)
	picture := noted(j.Bytes(), notes{profile: []byte("colours")})
	le := binary.LittleEndian
	b := append([]byte("II*\x00"), le.AppendUint32(nil, 8)...)
	const fields = 6
	at := uint32(8 + 2 + 12*fields + 4)
	b = le.AppendUint16(b, fields)
	for _, e := range [][4]uint32{{0x0103, 3, 1, 6}, {0x0110, 2, 6, at}, {0x0111, 4, 1, at + 26}, {0x0112, 3, 1, 6}, {0x0117, 4, 1, uint32(len(picture))}, {0x0132, 2, 20, at + 6}} {
		b = le.AppendUint32(le.AppendUint32(le.AppendUint16(le.AppendUint16(b, uint16(e[0])), uint16(e[1])), e[2]), e[3])
	}
	b = append(append(append(b, 0, 0, 0, 0), "X100V\x002024:05:06 07:08:09\x00"...), picture...)
	path := filepath.Join(t.TempDir(), "a.DNG")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(path)
	in, err := meta.Read(f, int64(len(b)), path)
	f.Close()
	if err != nil || in.Width != 800 || in.Height != 1200 {
		t.Fatalf("%+v, %v", in, err)
	}
	maker := New(t.TempDir(), "")
	for n, x := range []struct {
		size Size
		r    *edit.Recipe
		w, h int
		red  bool // in the top right corner
	}{{Grid, nil, 213, 320, true}, {Large, nil, 800, 1200, true}, {Full, nil, 800, 1200, true}, {Full, &edit.Recipe{Crop: &[4]float64{0, 0, 0.5, 0.5}}, 400, 600, false}} {
		out, err := maker.Get(t.Context(), Source{ID: int64(n), Path: path, Kind: meta.Photo, Orient: in.Orientation, Size: x.size, Recipe: x.r, Edit: int64(n / 3)})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(out)
		p, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil || p.Bounds().Dx() != x.w || p.Bounds().Dy() != x.h {
			t.Fatalf("%d: %v, %v", n, p.Bounds(), err)
		}
		if r, _, _, _ := p.At(x.w-5, 5).RGBA(); (r > 0x8000) != x.red {
			t.Errorf("%d: it is the wrong way up", n)
		}
		if x.size != Full {
			continue
		}
		again, err := meta.Read(bytes.NewReader(b), int64(len(b)), "a.jpg")
		if err != nil || again.Orientation != 1 || again.Camera != "X100V" || again.Taken.Year() != 2024 || !bytes.Contains(b, []byte("colours")) {
			t.Errorf("%d: its notes became %+v, %v", n, again, err)
		}
	}
}
