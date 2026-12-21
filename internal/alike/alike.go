// Package alike tells whether two pictures look the same, such as a photo and a
// smaller or more compressed copy of it. It works on their thumbnails.
package alike

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/jpeg"
	"math/bits"
	"os"
)

const (
	side     = 16                    // the picture is taken as this many cells each way
	tones    = 4                     // and its colours as this many
	Bytes    = 64 + tones*tones*3    // a Look, written down
	step     = 2000                  // how much lighter or darker counts, in thousandths of a level: more than compression does
	plain    = 24                    // with fewer such steps than this there is nothing to go by
	opposite = 2                     // steps that may go the other way in a copy
	unsure   = 32                    // steps that may be there in one and not in the other
	Drift    = 5 * tones * tones * 3 // how far all colours together may be off
)

// Look is what a picture looks like: for each cell whether the next one is
// clearly lighter or clearly darker, and the rough colours. The first finds
// copies whatever their size and quality; the second tells apart pictures that
// differ only in colour.
type Look struct {
	up, down [side * side / 64]uint64
	tone     [tones * tones * 3]uint8
}

// ErrPlain is for a picture without enough in it to compare, such as a black frame.
var ErrPlain = errors.New("the picture is too plain to compare")

// Of reads a picture, which should be a small one.
func Of(path string) (l Look, err error) {
	f, err := os.Open(path)
	if err != nil {
		return l, err
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		return l, err
	}
	return of(m)
}

func of(m image.Image) (l Look, err error) {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < side+1 || h < side {
		return l, ErrPlain
	}
	var light, count [side][side + 1]int
	var colour [tones][tones][3]int
	var area [tones][tones]int
	fast, _ := m.(*image.YCbCr) // what thumbnails are
	cells := make([][2]int, w)  // which cell and colour each column belongs to
	for x := range cells {
		cells[x] = [2]int{x * (side + 1) / w, x * tones / w}
	}
	for y := range h {
		cy, ty := y*side/h, y*tones/h
		for x := range w {
			var r, g, bl int
			if fast != nil {
				n, k := fast.YOffset(b.Min.X+x, b.Min.Y+y), fast.COffset(b.Min.X+x, b.Min.Y+y)
				r8, g8, b8 := color.YCbCrToRGB(fast.Y[n], fast.Cb[k], fast.Cr[k])
				r, g, bl = int(r8), int(g8), int(b8)
			} else {
				r16, g16, b16, _ := m.At(b.Min.X+x, b.Min.Y+y).RGBA()
				r, g, bl = int(r16>>8), int(g16>>8), int(b16>>8)
			}
			cx, tx := cells[x][0], cells[x][1]
			light[cy][cx] += 299*r + 587*g + 114*bl
			count[cy][cx]++
			colour[ty][tx][0] += r
			colour[ty][tx][1] += g
			colour[ty][tx][2] += bl
			area[ty][tx]++
		}
	}
	differ := 0
	for y := range side {
		for x := range side {
			d := light[y][x+1]/count[y][x+1] - light[y][x]/count[y][x] // in thousandths
			n := y*side + x
			if d > step {
				l.up[n/64] |= 1 << (n % 64)
				differ++
			} else if d < -step {
				l.down[n/64] |= 1 << (n % 64)
				differ++
			}
		}
	}
	if differ < plain {
		return Look{}, ErrPlain
	}
	for y := range tones {
		for x := range tones {
			for c := range 3 {
				l.tone[(y*tones+x)*3+c] = uint8(colour[y][x][c] / area[y][x])
			}
		}
	}
	return l, nil
}

// Same says whether one looks like a copy of the other.
func (l *Look) Same(o *Look) bool {
	against, other := 0, 0
	for i := range l.up {
		against += bits.OnesCount64(l.up[i]&o.down[i] | l.down[i]&o.up[i])
		other += bits.OnesCount64(l.up[i] ^ o.up[i] | l.down[i] ^ o.down[i])
		if against > opposite || other > unsure {
			return false
		}
	}
	off := 0
	for i := range l.tone {
		d := int(l.tone[i]) - int(o.tone[i])
		off += max(d, -d)
	}
	return off <= Drift
}

// Sum adds up the colours. Those of two copies are at most Drift apart, so in a
// list sorted by it only near neighbours need comparing.
func (l *Look) Sum() (n int) {
	for _, t := range l.tone {
		n += int(t)
	}
	return
}

// Pack and Unpack are for keeping a Look.
func (l *Look) Pack() []byte {
	b := make([]byte, 0, Bytes)
	for i := range l.up {
		b = binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint64(b, l.up[i]), l.down[i])
	}
	return append(b, l.tone[:]...)
}

func Unpack(b []byte) (l Look, ok bool) {
	if len(b) != Bytes {
		return l, false
	}
	for i := range l.up {
		l.up[i], l.down[i] = binary.BigEndian.Uint64(b[i*16:]), binary.BigEndian.Uint64(b[i*16+8:])
	}
	copy(l.tone[:], b[64:])
	return l, true
}
