package alike

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"testing"

	"golang.org/x/image/draw"
)

// scene is a picture with soft shapes in it, a different one for every seed.
func scene(seed uint64, w, h int) *image.RGBA {
	r := rand.New(rand.NewPCG(seed, 1))
	type blob struct{ x, y, size, r, g, b float64 }
	var l []blob
	for range 14 {
		l = append(l, blob{r.Float64(), r.Float64(), 0.05 + 0.2*r.Float64(), 200*r.Float64() - 100, 200*r.Float64() - 100, 200*r.Float64() - 100})
	}
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := [3]float64{120, 120, 120}
			for _, b := range l {
				dx, dy := float64(x)/float64(w)-b.x, float64(y)/float64(h)-b.y
				k := math.Exp(-(dx*dx + dy*dy) / (b.size * b.size))
				c[0], c[1], c[2] = c[0]+k*b.r, c[1]+k*b.g, c[2]+k*b.b
			}
			at := func(v float64) uint8 { return uint8(min(255, max(0, v))) }
			m.SetRGBA(x, y, color.RGBA{at(c[0]), at(c[1]), at(c[2]), 255})
		}
	}
	return m
}

// copied is the picture at another size, squeezed hard.
func copied(t *testing.T, m image.Image, w, h, quality int) image.Image {
	t.Helper()
	d := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(d, d.Bounds(), m, m.Bounds(), draw.Src, nil)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, d, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func look(t *testing.T, m image.Image) *Look {
	t.Helper()
	l, err := of(m)
	if err != nil {
		t.Fatal(err)
	}
	return &l
}

func TestCopiesLookTheSame(t *testing.T) {
	var all []*Look
	for seed := range uint64(40) {
		m := scene(seed, 480, 320)
		l := look(t, m)
		for _, c := range []struct{ w, h, quality int }{{480, 320, 60}, {240, 160, 80}, {300, 200, 40}} {
			if o := look(t, copied(t, m, c.w, c.h, c.quality)); !l.Same(o) || !o.Same(l) {
				t.Errorf("picture %d at %dx%d, quality %d does not look like itself", seed, c.w, c.h, c.quality)
			}
		}
		for n, o := range all {
			if l.Same(o) {
				t.Errorf("pictures %d and %d look the same", seed, n)
			}
		}
		all = append(all, l)
		if o, ok := Unpack(l.Pack()); !ok || o != *l {
			t.Fatal("a look changes when it is kept")
		}
	}
}

func TestOtherColoursAreAnotherPicture(t *testing.T) {
	m := scene(3, 480, 320)
	red := image.NewRGBA(m.Rect)
	for i := 0; i < len(m.Pix); i += 4 { // as light as before, in red
		red.Pix[i], red.Pix[i+1], red.Pix[i+2], red.Pix[i+3] = uint8(min(255, int(m.Pix[i])+40)), uint8(max(0, int(m.Pix[i+1])-20)), m.Pix[i+2], 255
	}
	if look(t, m).Same(look(t, red)) {
		t.Fatal("a picture in other colours looks the same")
	}
}

func TestPlainPicturesAreLeftOut(t *testing.T) {
	if _, err := of(image.NewGray(image.Rect(0, 0, 480, 320))); !errors.Is(err, ErrPlain) {
		t.Fatalf("a black picture: %v", err)
	}
	if _, ok := Unpack(nil); ok {
		t.Fatal("nothing was taken for a look")
	}
}

func BenchmarkSame(b *testing.B) {
	x, _ := of(scene(1, 480, 320))
	y, _ := of(scene(2, 480, 320))
	for b.Loop() {
		x.Same(&y)
	}
}

func BenchmarkOf(b *testing.B) {
	var f bytes.Buffer
	jpeg.Encode(&f, scene(1, 480, 320), nil)
	m, _ := jpeg.Decode(&f)
	for b.Loop() {
		of(m)
	}
}
