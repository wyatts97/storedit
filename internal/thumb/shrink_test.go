package thumb

import (
	"image"
	"image/color"
	"math"
	"testing"

	"golang.org/x/image/draw"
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
