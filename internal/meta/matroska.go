package meta

import (
	"encoding/binary"
	"io"
	"math"
	"time"
)

// Elements of a Matroska file, which .mkv and .webm both are.
const (
	mkHead    = 0x1A45DFA3
	mkSegment = 0x18538067
	mkSeeks   = 0x114D9B74 // where the others are
	mkInfo    = 0x1549A966
	mkTracks  = 0x1654AE6B
	mkCluster = 0x1F43B675 // pictures and sound
)

// number reads an element's id, with its length marker, or its size, without.
// A size of -1 means that the writer did not know it.
func number(b []byte, id bool) (v int64, n int) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0
	}
	n = 1
	for m := b[0]; m&0x80 == 0; m <<= 1 {
		n++
	}
	if n > len(b) || id && n > 4 {
		return 0, 0
	}
	for _, x := range b[:n] {
		v = v<<8 | int64(x)
	}
	if id {
		return v, n
	}
	ones := int64(1)<<(7*n) - 1
	if v &= ones; v == ones {
		v = -1
	}
	return v, n
}

// elements goes through those in b, as far as they are whole.
func elements(b []byte, f func(id int64, body []byte)) {
	for {
		id, n := number(b, true)
		if n == 0 {
			return
		}
		l, m := number(b[n:], false)
		if m == 0 || l < 0 || l > int64(len(b)-n-m) {
			return
		}
		b = b[n+m:]
		f(id, b[:l])
		b = b[l:]
	}
}

func whole(b []byte) (v int64) {
	if len(b) > 8 {
		return 0
	}
	for _, x := range b {
		v = v<<8 | int64(x)
	}
	return max(v, 0)
}

func decimal(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}

// readMatroska jumps from element to element, up to the first pictures. What is not
// before those is looked up in the file's own list, so this takes a few small reads.
func readMatroska(r io.ReadSeeker, size int64) (Info, error) {
	var in Info
	var h [12]byte
	// next reads the start of the element at pos and returns where its body is.
	next := func(pos int64) (id, body, l int64, err error) {
		if pos < 0 || pos >= size {
			return 0, 0, 0, errFormat
		}
		if _, err = r.Seek(pos, io.SeekStart); err != nil {
			return
		}
		b := h[:min(int64(len(h)), size-pos)]
		if _, err = io.ReadFull(r, b); err != nil {
			return
		}
		id, n := number(b, true)
		l, m := number(b[n:], false)
		if n == 0 || m == 0 {
			return 0, 0, 0, errFormat
		}
		return id, pos + int64(n+m), l, nil
	}
	id, pos, l, err := next(0)
	if err != nil {
		return in, err
	}
	if id != mkHead || l < 0 {
		return in, errFormat
	}
	for id, pos = 0, pos+l; id != mkSegment; {
		var body int64
		if id, body, l, err = next(pos); err != nil {
			return in, err
		}
		if pos = body; id != mkSegment {
			if l < 0 {
				return in, errFormat
			}
			pos += l
		}
	}

	start := pos
	seen, listed := map[int64]bool{}, map[int64]int64{}
	read := func(id, body, l int64) {
		if seen[id] || l < 0 || l > 4<<20 || l > size-body {
			return
		}
		b := make([]byte, l)
		if _, err := r.Seek(body, io.SeekStart); err != nil {
			return
		}
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		switch id {
		case mkSeeks:
			elements(b, func(id int64, b []byte) {
				var of, at int64 = 0, -1
				elements(b, func(id int64, b []byte) {
					switch id {
					case 0x53AB:
						of = whole(b)
					case 0x53AC:
						at = whole(b)
					}
				})
				if _, ok := listed[of]; !ok && at >= 0 {
					listed[of] = at
				}
			})
			return // there may be another
		case mkInfo:
			in.Duration = lasts(b)
		case mkTracks:
			in.Width, in.Height = frame(b)
		}
		seen[id] = true
	}
	for n := 0; n < 200 && !(seen[mkInfo] && seen[mkTracks]); n++ {
		id, body, l, err := next(pos)
		if err != nil || id == mkCluster || l < 0 {
			break
		}
		if id == mkSeeks || id == mkInfo || id == mkTracks {
			read(id, body, l)
		}
		pos = body + l
	}
	for _, want := range []int64{mkSeeks, mkInfo, mkTracks} { // a list can point at a second one
		if at, ok := listed[want]; ok && !seen[want] {
			if id, body, l, err := next(start + at); err == nil && id == want {
				read(id, body, l)
			}
		}
	}
	if in.Width == 0 || in.Height == 0 {
		return in, errFormat
	}
	return in, nil
}

// lasts returns 0 when the file does not say, such as one a browser recorded.
func lasts(b []byte) time.Duration {
	scale, d := int64(1e6), 0.0
	elements(b, func(id int64, b []byte) {
		switch id {
		case 0x2AD7B1:
			scale = whole(b)
		case 0x4489:
			d = decimal(b)
		}
	})
	if d *= float64(scale); d > 0 && d < 1e17 { // three years, and not NaN
		return time.Duration(d)
	}
	return 0
}

// frame returns the size at which the first video track is shown.
func frame(b []byte) (w, h int) {
	elements(b, func(id int64, b []byte) {
		if id != 0xAE || w > 0 {
			return
		}
		var kind, pw, ph, dw, dh, unit int64
		var roll float64
		elements(b, func(id int64, b []byte) {
			switch id {
			case 0x83:
				kind = whole(b)
			case 0xE0:
				elements(b, func(id int64, b []byte) {
					switch v := min(whole(b), 1<<20); id {
					case 0xB0:
						pw += v
					case 0xBA:
						ph += v
					case 0x54CC, 0x54DD: // cut off at the left and right
						pw -= v
					case 0x54BB, 0x54AA: // and at the top and bottom
						ph -= v
					case 0x54B0:
						dw = v
					case 0x54BA:
						dh = v
					case 0x54B2:
						unit = v
					case 0x7670:
						elements(b, func(id int64, b []byte) {
							if id == 0x7675 {
								roll = decimal(b)
							}
						})
					}
				})
			}
		})
		if kind != 1 || pw <= 0 || ph <= 0 || pw > 1<<16 || ph > 1<<16 {
			return
		}
		// Whatever the unit, its two sides give the shape, unless it is unknown (4).
		if dw > 0 && dh > 0 && unit != 4 {
			if x := (ph*dw + dh/2) / dh; x > 0 && x <= 1<<16 {
				pw = x
			}
		}
		if q := math.Abs(math.Remainder(roll, 180)); q > 45 { // lies on its side
			pw, ph = ph, pw
		}
		w, h = int(pw), int(ph)
	})
	return w, h
}
