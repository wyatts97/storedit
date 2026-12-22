package thumb

import (
	"image"
	"image/draw"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// share is what one row or column of the result takes from the source.
type share struct {
	from    int
	weights []float32
}

// shares spreads a Catmull-Rom curve over the source, wider the more it shrinks.
func shares(size, from int) []share {
	out := make([]share, size)
	step := float64(from) / float64(size)
	wide := max(1, step)
	for i := range out {
		mid := (float64(i)+0.5)*step - 0.5
		a, b := max(0, int(math.Ceil(mid-2*wide))), min(from-1, int(math.Floor(mid+2*wide)))
		w, sum := make([]float32, b-a+1), 0.0
		for k := range w {
			x := math.Abs(float64(a+k)-mid) / wide
			v := 0.0
			switch {
			case x < 1:
				v = (1.5*x-2.5)*x*x + 1
			case x < 2:
				v = ((-0.5*x+2.5)*x-4)*x + 2
			}
			w[k] = float32(v)
			sum += v
		}
		for k := range w {
			w[k] /= float32(sum)
		}
		out[i] = share{a, w}
	}
	return out
}

const band = 48 // rows of the result made in one go

// resize gives src another size, sharply, on every core. Only the rows at work
// are held in between, as a photo can be very large.
func resize(src image.Image, w, h int) *image.RGBA {
	return shrink(src, w, h, runtime.GOMAXPROCS(0))
}

// shrink is resize on so many cores.
func shrink(src image.Image, w, h, cores int) *image.RGBA {
	from := src.Bounds()
	plain, _ := src.(*image.RGBA)
	across, down := shares(w, from.Dx()), shares(h, from.Dy())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	var all sync.WaitGroup
	var next atomic.Int64
	for range cores {
		all.Go(func() {
			var mid []float32
			sum := make([]float32, w*4)
			var line *image.RGBA // a row of a picture that is stored in another way
			if plain == nil {
				line = image.NewRGBA(image.Rect(0, 0, from.Dx(), 1))
			}
			for {
				b := int(next.Add(band))
				a := b - band
				if a >= h {
					return
				}
				b = min(b, h)
				first := down[a].from
				rows := down[b-1].from + len(down[b-1].weights) - first
				if len(mid) < rows*w*4 {
					mid = make([]float32, rows*w*4)
				}
				for y := range rows {
					var row []byte
					if plain != nil {
						row = plain.Pix[(first+y)*plain.Stride:]
					} else {
						draw.Draw(line, line.Rect, src, image.Pt(from.Min.X, from.Min.Y+first+y), draw.Src)
						row = line.Pix
					}
					squeeze(row, mid[y*w*4:][:w*4], across)
				}
				for y := a; y < b; y++ {
					clear(sum)
					for k, v := range down[y].weights {
						row := mid[(down[y].from+k-first)*w*4:][:w*4]
						for i := range sum {
							sum[i] += v * row[i]
						}
					}
					out := dst.Pix[y*dst.Stride:][:w*4]
					for i := 0; i < len(sum); i += 4 {
						alpha := min(255, max(0, sum[i+3]+0.5))
						out[i+3] = uint8(alpha)
						for c := range 3 { // no colour is brighter than its alpha allows
							out[i+c] = uint8(min(alpha, max(0, sum[i+c]+0.5)))
						}
					}
				}
			}
		})
	}
	all.Wait()
	return dst
}

// squeeze makes one row as wide as the result.
func squeeze(row []byte, out []float32, across []share) {
	for x, s := range across {
		var r, g, b, a float32
		p := row[s.from*4:][:len(s.weights)*4]
		for k, v := range s.weights {
			q := p[k*4 : k*4+4 : k*4+4]
			r += v * float32(q[0])
			g += v * float32(q[1])
			b += v * float32(q[2])
			a += v * float32(q[3])
		}
		o := out[x*4 : x*4+4 : x*4+4]
		o[0], o[1], o[2], o[3] = r, g, b, a
	}
}
