package edit

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"testing"

	"storedit/internal/meta"
)

var update = flag.Bool("update", false, "write testdata/looks.json again")

// sample is one edit with its answers: what some colours become, and which point
// of a 400 by 300 original is seen at some points of the edited picture.
type sample struct {
	Recipe json.RawMessage `json:"recipe"`
	Looks  [][3]byte       `json:"looks"`
	Points [][2]float64    `json:"points"`
}

var colours = [][4]byte{{0, 0, 0, 255}, {20, 40, 90, 255}, {128, 128, 128, 255}, {200, 120, 60, 255}, {240, 250, 235, 255}, {255, 255, 255, 255}}
var spots = [][2]float64{{0, 0}, {1, 0}, {0.25, 0.5}, {1, 1}}

// The same file is read by web/src/edit/recipe.test.ts.
func TestLooks(t *testing.T) {
	var l []sample
	b, err := os.ReadFile("testdata/looks.json")
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	if err != nil {
		t.Fatal(err)
	}
	for n, s := range l {
		r, err := Read(s.Recipe)
		if err != nil {
			t.Fatalf("%s: %v", s.Recipe, err)
		}
		look, m := r.look(), r.back(400, 300)
		var looks [][3]byte
		for _, c := range colours {
			look.apply(c[:])
			looks = append(looks, [3]byte(c[:3]))
		}
		var points [][2]float64
		for _, p := range spots {
			points = append(points, [2]float64{m.a*p[0] + m.b*p[1] + m.c, m.d*p[0] + m.e*p[1] + m.f})
		}
		if *update {
			l[n].Looks, l[n].Points = looks, points
			continue
		}
		for i := range looks {
			if looks[i] != s.Looks[i] {
				t.Errorf("%s: colour %v became %v, want %v", s.Recipe, colours[i], looks[i], s.Looks[i])
			}
		}
		for i := range points {
			if math.Abs(points[i][0]-s.Points[i][0])+math.Abs(points[i][1]-s.Points[i][1]) > 1e-9 {
				t.Errorf("%s: point %v comes from %v, want %v", s.Recipe, spots[i], points[i], s.Points[i])
			}
		}
	}
	if *update {
		b, _ := json.MarshalIndent(l, "", "  ")
		os.WriteFile("testdata/looks.json", append(b, '\n'), 0o644)
	}
}

// No setting may make a darker tone come out lighter than a brighter one.
func TestTonesStayInOrder(t *testing.T) {
	for _, e := range []float64{-100, 0, 100} {
		for _, c := range []float64{-100, 0, 100} {
			for _, h := range []float64{-100, 0, 100} {
				for _, s := range []float64{-100, 0, 100} {
					l := Recipe{Exposure: e, Contrast: c, Highlights: h, Shadows: s}.look()
					for i := 1; i < 256; i++ {
						if l.table[1][i] < l.table[1][i-1]-0.01 {
							t.Fatalf("exposure %v, contrast %v, highlights %v, shadows %v: %d is darker than %d", e, c, h, s, i, i-1)
						}
					}
				}
			}
		}
	}
	if !(Recipe{}).look().plain {
		t.Error("an empty edit changes colours")
	}
}

func TestRead(t *testing.T) {
	for in, want := range map[string]string{
		`{}`: `{}`, `{"exposure":0,"speed":1,"filter":"warm","crop":[0,0,1,1]}`: `{}`,
		`{"crop":[-0.0004,0,0.5,1.0005]}`: `{"crop":[0,0,0.5,1]}`,
		`{"parts":[[1,2],[3,4]]}`:         `{"parts":[[1,2],[3,4]]}`,
		`{"exposure":101}`:                "", `{"filter":"x","strength":1}`: "", `{"crop":[0.5,0,0.6,1]}`: "", `{"parts":[[3,4],[1,2]]}`: "",
		`{"parts":[[2,2]]}`: "", `{"speed":9}`: "", `{"turn":4}`: "", `no`: "",
	} {
		r, err := Read([]byte(in))
		if (err != nil) != (want == "") || err == nil && r.String() != want {
			t.Errorf("%s gave %s, %v", in, r, err)
		}
	}
}

// Each pixel of the picture says where it is.
func grid(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 99, 255})
		}
	}
	return m
}

func TestRender(t *testing.T) {
	src := grid(40, 30)
	for _, x := range []struct {
		orient int
		r      Recipe
		w, h   int
		corner [2]uint8 // which pixel of the file ends up top left
	}{
		{1, Recipe{}, 40, 30, [2]uint8{0, 0}},
		{1, Recipe{Turn: 1}, 30, 40, [2]uint8{0, 29}},
		{1, Recipe{Turn: 2}, 40, 30, [2]uint8{39, 29}},
		{1, Recipe{Flip: true}, 40, 30, [2]uint8{39, 0}},
		{1, Recipe{Flip: true, Turn: 1}, 30, 40, [2]uint8{39, 29}},
		{6, Recipe{}, 30, 40, [2]uint8{0, 29}}, // a phone held upright
		{6, Recipe{Turn: 3}, 40, 30, [2]uint8{0, 0}},
		{1, Recipe{Crop: &[4]float64{0.25, 0.5, 0.5, 0.3}}, 20, 9, [2]uint8{10, 15}},
		{1, Recipe{Crop: &[4]float64{0.2512, 0.49, 0.493, 0.31}}, 20, 9, [2]uint8{10, 15}}, // between pixels
	} {
		fw, fh := 40, 30
		if x.orient >= 5 {
			fw, fh = fh, fw
		}
		w, h := x.r.Size(fw, fh)
		if w != x.w || h != x.h {
			t.Errorf("%d %s: %d by %d", x.orient, x.r, w, h)
			continue
		}
		out := Render(src, x.orient, fw, fh, x.r, w, h)
		if c := out.RGBAAt(0, 0); c.R != x.corner[0] || c.G != x.corner[1] || c.B != 99 {
			t.Errorf("%d %s: top left is %v, want %v", x.orient, x.r, c, x.corner)
		}
		for i := 2; i < len(out.Pix); i += 4 {
			if out.Pix[i] != 99 {
				t.Fatalf("%s: pixels were mixed or missed", x.r)
			}
		}
	}
	// Straightening: the middle stays, and a point to its right moves down.
	out := Render(src, 1, 40, 30, Recipe{Tilt: 10}, 40, 30)
	if c := out.RGBAAt(20, 15); c.R != 20 || c.G != 15 {
		t.Errorf("the middle moved: %v", c)
	}
	if c := out.RGBAAt(30, 15); c.R < 29 || c.R > 31 || c.G < 12 || c.G > 14 {
		t.Errorf("tilted the wrong way: %v", c)
	}
}

func TestJPEGKeepsItsDetails(t *testing.T) {
	// EXIF with a sideways orientation, a date, and a link to a small picture.
	x := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x02\x00")
	entry := func(tag, kind uint16, n, v uint32) {
		x = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(x, tag), kind)
		x = binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(x, n), v)
	}
	entry(0x0112, 3, 1, 6)
	entry(0x0132, 2, 20, 38)
	x = binary.LittleEndian.AppendUint32(x, 999)
	x = append(x, "2024:05:06 07:08:09\x00"...)
	var plain, in, out bytes.Buffer
	jpeg.Encode(&plain, grid(40, 30), nil)
	in.Write(plain.Bytes()[:2])
	for _, s := range [][]byte{append([]byte{0xFF, 0xE1}, x...), []byte("\xFF\xE2ICC_PROFILE\x00\x01\x01colours")} {
		in.Write(s[:2])
		binary.Write(&in, binary.BigEndian, uint16(len(s)))
		in.Write(s[2:])
	}
	in.Write(plain.Bytes()[2:])
	if err := WriteJPEG(&out, grid(30, 40), 90, bytes.NewReader(in.Bytes())); err != nil {
		t.Fatal(err)
	}
	i, err := meta.Read(bytes.NewReader(out.Bytes()), int64(out.Len()), "a.jpg")
	if err != nil || i.Orientation != 1 || i.Width != 30 || i.Taken.Format("2006-01-02") != "2024-05-06" {
		t.Fatalf("%+v, %v", i, err)
	}
	if !bytes.Contains(out.Bytes(), []byte("ICC_PROFILE\x00\x01\x01colours")) || bytes.Contains(out.Bytes(), []byte{0xE7, 3, 0, 0}) {
		t.Error("the colour profile was lost, or the old small picture is still linked")
	}
	if _, err := jpeg.Decode(&out); err != nil {
		t.Error(err)
	}
}

func BenchmarkRender24MP(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 6000, 4000), image.YCbCrSubsampleRatio420)
	for b.Loop() {
		Render(src, 1, 6000, 4000, Recipe{Exposure: 20, Colour: 10, Tilt: 2, Crop: &[4]float64{0.05, 0.05, 0.9, 0.9}}, 5400, 3600)
	}
}
