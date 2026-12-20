package edit

import (
	"image"
	"image/draw"
	"math"
	"runtime"
	"sync"
)

// affine maps a point: x' = a x + b y + c, y' = d x + e y + f.
type affine struct{ a, b, c, d, e, f float64 }

// after gives the map that does n first and then m.
func (m affine) after(n affine) affine {
	return affine{m.a*n.a + m.b*n.d, m.a*n.b + m.b*n.e, m.a*n.c + m.b*n.f + m.c,
		m.d*n.a + m.e*n.d, m.d*n.b + m.e*n.e, m.d*n.c + m.e*n.f + m.f}
}

// back finds where in the upright original (w by h) each point of the edited
// picture comes from. Both are measured from 0 to 1.
func (r Recipe) back(w, h float64) affine {
	c := [4]float64{0, 0, 1, 1}
	if r.Crop != nil {
		c = *r.Crop
	}
	tw, th := w, h
	if r.Turn%2 == 1 {
		tw, th = h, w
	}
	if r.Tilt == 0 { // on whole pixels nothing needs to be mixed, so nothing gets softer
		w, h := r.Size(int(w), int(h))
		c = [4]float64{math.Round(c[0]*tw) / tw, math.Round(c[1]*th) / th, float64(w) / tw, float64(h) / th}
	}
	// To pixels around the middle of the turned picture.
	m := affine{c[2] * tw, 0, (c[0] - 0.5) * tw, 0, c[3] * th, (c[1] - 0.5) * th}
	if r.Tilt != 0 {
		sin, cos := math.Sincos(r.Tilt * math.Pi / 180)
		m = affine{cos, sin, 0, -sin, cos, 0}.after(m)
	}
	for range r.Turn {
		m = affine{0, 1, 0, -1, 0, 0}.after(m)
	}
	if r.Flip {
		m = affine{-1, 0, 0, 0, 1, 0}.after(m)
	}
	return affine{1 / w, 0, 0.5, 0, 1 / h, 0.5}.after(m)
}

// stored undoes the EXIF orientation: from the upright picture to the one in the file, both 0 to 1.
func stored(orient int) affine {
	switch orient {
	case 2:
		return affine{-1, 0, 1, 0, 1, 0}
	case 3:
		return affine{-1, 0, 1, 0, -1, 1}
	case 4:
		return affine{1, 0, 0, 0, -1, 1}
	case 5:
		return affine{0, 1, 0, 1, 0, 0}
	case 6:
		return affine{0, 1, 0, -1, 0, 1}
	case 7:
		return affine{0, -1, 1, -1, 0, 1}
	case 8:
		return affine{0, -1, 1, 1, 0, 0}
	}
	return affine{1, 0, 0, 0, 1, 0}
}

// Render makes the edited picture, w by h. src is the picture as stored, at any
// scale; fullW and fullH are the upright original's size.
func Render(src image.Image, orient, fullW, fullH int, r Recipe, w, h int) *image.RGBA {
	in, look := pixels(src), r.look()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := float64(in.Rect.Dx()), float64(in.Rect.Dy())
	m := affine{sw, 0, -0.5, 0, sh, -0.5}.after(stored(orient)).after(r.back(float64(fullW), float64(fullH))).
		after(affine{1 / float64(w), 0, 0.5 / float64(w), 0, 1 / float64(h), 0.5 / float64(h)})
	// Nothing turned by an odd angle and nothing resized: every pixel can be taken as it is.
	whole := func(v float64) bool { return math.Abs(v-math.Round(v)) < 1e-6 }
	exact := r.Tilt == 0 && whole(m.a) && whole(m.b) && whole(m.d) && whole(m.e)
	sharp := r.Tilt != 0 && math.Hypot(m.a, m.d) < 1.3 // not shrinking much: keep it crisp
	bands(h, func(from, to int) {
		for y := from; y < to; y++ {
			row := out.Pix[y*out.Stride : y*out.Stride+4*w]
			sx, sy := m.b*float64(y)+m.c, m.e*float64(y)+m.f
			for x := range w {
				px, py, p := sx+m.a*float64(x), sy+m.d*float64(x), row[4*x:4*x+4:4*x+4]
				switch {
				case exact:
					copy(p, in.Pix[offset(in, int(math.Round(px)), int(math.Round(py))):][:4])
				case sharp:
					cubic(in, px, py, p)
				default:
					linear(in, px, py, p)
				}
				if look.plain || p[3] == 0 {
					continue
				}
				if a := uint32(p[3]); a < 255 { // see-through pixels are stored darkened
					for i := range 3 {
						p[i] = byte(min(255, uint32(p[i])*255/a))
					}
					look.apply(p)
					for i := range 3 {
						p[i] = byte(uint32(p[i]) * a / 255)
					}
					continue
				}
				look.apply(p)
			}
		}
	})
	return out
}

func bands(h int, f func(from, to int)) {
	n := min(h, runtime.NumCPU())
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { f(h*i/n, h*(i+1)/n) })
	}
	wg.Wait()
}

func pixels(src image.Image) *image.RGBA {
	b := src.Bounds()
	if m, ok := src.(*image.RGBA); ok && b.Min == (image.Point{}) {
		return m
	}
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	bands(b.Dy(), func(from, to int) {
		draw.Draw(out, image.Rect(0, from, b.Dx(), to), src, image.Pt(b.Min.X, b.Min.Y+from), draw.Src)
	})
	return out
}

func offset(m *image.RGBA, x, y int) int {
	return min(max(y, 0), m.Rect.Max.Y-1)*m.Stride + 4*min(max(x, 0), m.Rect.Max.X-1)
}

func linear(m *image.RGBA, x, y float64, p []byte) {
	fx, fy := math.Floor(x), math.Floor(y)
	x0, y0, u, v := int(fx), int(fy), int32((x-fx)*256), int32((y-fy)*256)
	a, b := m.Pix[offset(m, x0, y0):][:4], m.Pix[offset(m, x0+1, y0):][:4]
	c, d := m.Pix[offset(m, x0, y0+1):][:4], m.Pix[offset(m, x0+1, y0+1):][:4]
	for i := range 4 {
		top := int32(a[i])*(256-u) + int32(b[i])*u
		low := int32(c[i])*(256-u) + int32(d[i])*u
		p[i] = byte((top*(256-v) + low*v + 1<<15) >> 16)
	}
}

// cubic looks at 16 pixels (Catmull-Rom), so straightening does not blur.
func cubic(m *image.RGBA, x, y float64, p []byte) {
	fx, fy := math.Floor(x), math.Floor(y)
	wx, wy := weights(float32(x-fx)), weights(float32(y-fy))
	var sum [4]float32
	for j := range 4 {
		var line [4]float32
		for i := range 4 {
			q, w := m.Pix[offset(m, int(fx)+i-1, int(fy)+j-1):][:4], wx[i]
			for c := range 4 {
				line[c] += w * float32(q[c])
			}
		}
		for c := range 4 {
			sum[c] += wy[j] * line[c]
		}
	}
	for c := range 4 {
		p[c] = byte8(sum[c])
	}
	for c := range 3 {
		p[c] = min(p[c], p[3])
	}
}

func weights(t float32) [4]float32 {
	return [4]float32{((-0.5*t+1)*t - 0.5) * t, (1.5*t-2.5)*t*t + 1, ((-1.5*t+2)*t + 0.5) * t, (0.5*t - 0.5) * t * t}
}
