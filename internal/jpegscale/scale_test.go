package jpegscale

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"testing"
)

func sample(w, h int) image.Image {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, color.RGBA{uint8(128 + 100*math.Sin(float64(x)/40)), uint8(128 + 100*math.Cos(float64(y)/55)), uint8((x + y) / 8), 255})
		}
	}
	return m
}

// Each small pixel should be close to the average of the pixels it stands for.
func TestSmallMatchesAverage(t *testing.T) {
	gray := image.NewGray(image.Rect(0, 0, 250, 131))
	for i := range gray.Pix {
		gray.Pix[i] = uint8(i % 250)
	}
	// Colour is stored at half the detail, so it lags behind where it changes fast.
	limit := map[string]float64{"colour": 16, "gray": 3}
	for name, src := range map[string]image.Image{"colour": sample(645, 483), "gray": gray} {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, src, &jpeg.Options{Quality: 92}); err != nil {
			t.Fatal(err)
		}
		full, _ := jpeg.Decode(bytes.NewReader(b.Bytes()))
		w, h := full.Bounds().Dx(), full.Bounds().Dy()
		for _, size := range []int{1, 2, 4, 8} {
			got, err := Decode(bytes.NewReader(b.Bytes()), scaled(w, size), scaled(h, size))
			if err != nil {
				t.Fatal(err)
			}
			if g := got.Bounds(); g.Dx() != scaled(w, size) || g.Dy() != scaled(h, size) {
				t.Fatalf("%s at %d: got %v from %d by %d", name, size, g, w, h)
			}
			k, worst := 8/size, 0.0
			for y := 0; y < h/k; y++ {
				for x := 0; x < w/k; x++ {
					var want [3]float64
					for dy := range k {
						for dx := range k {
							r, g, b, _ := full.At(x*k+dx, y*k+dy).RGBA()
							want[0] += float64(r>>8) / float64(k*k)
							want[1] += float64(g>>8) / float64(k*k)
							want[2] += float64(b>>8) / float64(k*k)
						}
					}
					r, g, b, _ := got.At(x, y).RGBA()
					for i, v := range []uint32{r, g, b} {
						worst = max(worst, math.Abs(float64(v>>8)-want[i]))
					}
				}
			}
			if worst > limit[name] {
				t.Errorf("%s at %d: a pixel is off by %.1f", name, size, worst)
			}
		}
	}
}

func FuzzDecode(f *testing.F) {
	for _, n := range []int{9, 70} {
		var b bytes.Buffer
		jpeg.Encode(&b, sample(n, n/2+1), nil)
		f.Add(b.Bytes())
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err != nil || c.Width*c.Height > 1<<20 {
			return
		}
		for _, n := range []int{1, c.Height / 4, c.Height / 2} {
			m, err := Decode(bytes.NewReader(b), 1, n)
			if err == nil && m.Bounds().Dy() < min(n, c.Height) {
				t.Fatalf("asked for %d high, got %v", n, m.Bounds())
			}
		}
	})
}

func BenchmarkPhoto(b *testing.B) {
	p := os.Getenv("PHOTO")
	if p == "" {
		b.Skip("set PHOTO to a large JPEG")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		b.Fatal(err)
	}
	for name, h := range map[string]int{"full": 1 << 20, "half": 1100, "eighth": 320} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := Decode(bytes.NewReader(data), 1, h); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
