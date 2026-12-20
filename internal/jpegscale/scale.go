// Package jpegscale decodes JPEG pictures straight to a half, quarter or
// eighth of their size, which is several times faster than decoding all of a
// large photo only to shrink it.
//
// It is Go's own image/jpeg decoder (see LICENSE) with the last step changed:
// each 8 by 8 block is turned into 4, 2 or 1 pixels a side, using only the
// coarse part of what the file stores about it. reader.go, scan.go, huffman.go
// and dct.go follow the original closely so that fixes can be carried over.
package jpegscale

import (
	"image"
	"image/color"
	"image/jpeg"
	"io"
)

// Decode returns the picture at the smallest size that is still at least minW
// by minH, or at full size if it is smaller than that.
func Decode(r io.ReadSeeker, minW, minH int) (image.Image, error) {
	c, err := jpeg.DecodeConfig(r)
	if err != nil {
		return nil, err
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	// Print colours and plain RGB are rare in photos, so they take the usual way.
	if c.ColorModel != color.YCbCrModel && c.ColorModel != color.GrayModel || blockPixels(c.Width, c.Height, minW, minH) == 8 {
		return jpeg.Decode(r)
	}
	d := decoder{minW: minW, minH: minH}
	return d.decode(r, false)
}

func scaled(n, size int) int { return (n*size + 7) / 8 }

func blockPixels(w, h, minW, minH int) int {
	for _, s := range []int{1, 2, 4} {
		if scaled(w, s) >= minW && scaled(h, s) >= minH {
			return s
		}
	}
	return 8
}

// Cosines times a half, in 4096ths.
const (
	c0 = 1448 // cos(pi/4) / 2
	c1 = 1892 // cos(pi/8) / 2
	c3 = 784  // cos(3 pi/8) / 2
)

// small writes a block as size by size pixels. The first pass keeps 3 extra
// bits for the second.
func small(b *block, size int, dst []byte, stride int) {
	switch size {
	case 1:
		dst[0] = level((b[0] + 4) >> 3)
	case 2:
		p, q := (b[0]+b[1])*c0>>9, (b[0]-b[1])*c0>>9
		r, s := (b[8]+b[9])*c0>>9, (b[8]-b[9])*c0>>9
		dst[0], dst[1] = level(((p+r)*c0+1<<14)>>15), level(((q+s)*c0+1<<14)>>15)
		dst[stride], dst[stride+1] = level(((p-r)*c0+1<<14)>>15), level(((q-s)*c0+1<<14)>>15)
	case 4:
		var t [16]int32
		for v := range 4 {
			in := b[v*8 : v*8+4 : v*8+4]
			if in[1]|in[2]|in[3] == 0 {
				dc := in[0] * c0 >> 9
				t[v], t[4+v], t[8+v], t[12+v] = dc, dc, dc, dc
				continue
			}
			e, f := (in[0]+in[2])*c0, (in[0]-in[2])*c0
			o, p := in[1]*c1+in[3]*c3, in[1]*c3-in[3]*c1
			t[v], t[4+v], t[8+v], t[12+v] = (e+o)>>9, (f+p)>>9, (f-p)>>9, (e-o)>>9
		}
		_ = dst[3*stride+3]
		for x := range 4 {
			in := t[x*4 : x*4+4 : x*4+4]
			e, f := (in[0]+in[2])*c0+1<<14, (in[0]-in[2])*c0+1<<14
			o, p := in[1]*c1+in[3]*c3, in[1]*c3-in[3]*c1
			dst[x], dst[stride+x] = level((e+o)>>15), level((f+p)>>15)
			dst[2*stride+x], dst[3*stride+x] = level((f-p)>>15), level((e-o)>>15)
		}
	}
}

func level(v int32) uint8 { return uint8(max(0, min(255, v+128))) }
