package meta

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Gain is the second picture in an HDR photo. It says how much brighter each place
// gets on a screen that can: log2 of that goes from Min to Max. The photo itself
// looks right on every screen. The names are those of ISO 21496-1.
type Gain struct {
	Width, Height int
	TileW, TileH  int // it may be stored in pieces, row by row
	Across        int
	HEVC          []byte  // all of them, one after the other
	Range         int     // 0 not said, 1 limited, 2 full
	Colour        bool    // one number for each of red, green and blue, not one for all
	Headroom      float64 // Apple's own kind: the brightest there is, and Min to Offset are not set
	Min, Max      [3]float64
	Gamma         [3]float64
	Base, Alt     [3]float64 // offsets
	From, To      float64    // log2 of how bright the screen is where it begins to count, and where it counts in full
}

const appleGain = "urn:com:apple:photo:2020:aux:hdrgainmap"

var saidHeadroom = regexp.MustCompile(`HDRGainMapHeadroom\s*(?:=\s*"|>)\s*([0-9.]+)`)

// ReadGain finds it in a HEIC photo. It is nil when there is none that can be used.
func ReadGain(r io.ReadSeeker, size int64) (*Gain, error) {
	f, err := openHEIF(r, size)
	if err != nil {
		return nil, err
	}
	// The standard has an item for the bright photo, made from the main one and the gain.
	for _, ref := range f.refs {
		if it := f.items[ref.from]; ref.kind == "dimg" && it != nil && it.kind == "tmap" && len(ref.to) == 2 && ref.to[0] == f.primary {
			b, err := f.data(it, 4096)
			if err != nil {
				return nil, err
			}
			if g := f.gain(ref.to[1]); g != nil && len(b) > 1 && g.Standard(b[1:]) {
				return g, nil
			}
		}
	}
	for id, it := range f.items {
		for _, p := range f.properties(it) {
			if p.kind != "auxC" || len(p.body) < 4 || !strings.HasPrefix(string(p.body[4:]), appleGain) {
				continue
			}
			h, err := f.headroom()
			if err != nil || h < 1.05 {
				return nil, err
			}
			g := f.gain(id)
			if g != nil {
				g.Headroom, g.Colour = h, false
			}
			return g, nil
		}
	}
	return nil, nil
}

// headroom of photos with Apple's kind of gain is in a note, or follows from two numbers of the camera's.
// https://developer.apple.com/documentation/appkit/applying-apple-hdr-effect-to-your-photos
func (f *heif) headroom() (float64, error) {
	for _, it := range f.items {
		if it.kind != "mime" {
			continue
		}
		b, err := f.data(it, 1<<20)
		if err != nil {
			return 0, err
		}
		if m := saidHeadroom.FindSubmatch(b); m != nil {
			if v, err := strconv.ParseFloat(string(m[1]), 64); err == nil {
				return v, nil
			}
		}
	}
	m, err := f.main()
	if err != nil {
		return 0, err
	}
	a, b, ok := appleNumbers(m.Exif)
	if !ok {
		return 0, nil
	}
	stops := 0.0
	switch {
	case a < 1 && b <= 0.01:
		stops = -20*b + 1.8
	case a < 1:
		stops = -0.101*b + 1.601
	case b <= 0.01:
		stops = -70*b + 3
	default:
		stops = -0.303*b + 2.303
	}
	return math.Pow(2, max(0, stops)), nil
}

// appleNumbers reads fields 33 and 48 of the notes that iPhones put in EXIF.
func appleNumbers(exif []byte) (a, b float64, ok bool) {
	at := bytes.Index(exif, []byte("Apple iOS\x00"))
	if at < 0 || at+16 > len(exif) {
		return 0, 0, false
	}
	t := exif[at:] // places are counted from here, and it is always this way round
	found := 0
	for i := range int(binary.BigEndian.Uint16(t[14:])) {
		e := 16 + 12*i
		if e+12 > len(t) {
			break
		}
		tag, kind, off := binary.BigEndian.Uint16(t[e:]), binary.BigEndian.Uint16(t[e+2:]), int64(binary.BigEndian.Uint32(t[e+8:]))
		if tag != 33 && tag != 48 || kind != 10 && kind != 5 || off+8 > int64(len(t)) {
			continue
		}
		n, d := int32(binary.BigEndian.Uint32(t[off:])), int32(binary.BigEndian.Uint32(t[off+4:]))
		if d == 0 {
			continue
		}
		found++
		if v := float64(n) / float64(d); tag == 33 {
			a = v
		} else {
			b = v
		}
	}
	return a, b, found == 2
}

// Standard reads what ISO 21496-1 says about a gain. It says no to one that cannot be used.
func (g *Gain) Standard(b []byte) bool {
	if len(b) < 5 || binary.BigEndian.Uint16(b) != 0 {
		return false
	}
	flags := b[4]
	b = b[5:]
	ok := true
	next := func() uint32 {
		if len(b) < 4 {
			ok = false
			return 0
		}
		v := binary.BigEndian.Uint32(b)
		b = b[4:]
		return v
	}
	under := uint32(0)
	if flags&8 != 0 {
		under = next()
	}
	part := func(signed bool) float64 {
		n := next()
		d := under
		if flags&8 == 0 {
			d = next()
		}
		if d == 0 {
			ok = false
			return 0
		}
		if signed {
			return float64(int32(n)) / float64(d)
		}
		return float64(n) / float64(d)
	}
	g.From, g.To = part(false), part(false)
	g.Colour = flags&0x80 != 0
	for c := range 3 {
		if c > 0 && !g.Colour {
			g.Min[c], g.Max[c], g.Gamma[c], g.Base[c], g.Alt[c] = g.Min[0], g.Max[0], g.Gamma[0], g.Base[0], g.Alt[0]
			continue
		}
		g.Min[c], g.Max[c], g.Gamma[c], g.Base[c], g.Alt[c] = part(true), part(true), part(false), part(true), part(true)
		ok = ok && g.Gamma[c] > 0 && g.Max[c] >= g.Min[c]
	}
	return ok && flags&4 == 0 && g.To > g.From // or the photo is the bright one
}

// gain collects the pieces of the picture that an item is.
func (f *heif) gain(id uint32) *Gain {
	it := f.items[id]
	if it == nil {
		return nil
	}
	g := &Gain{Across: 1}
	g.Width, g.Height = f.look(it, g)
	tiles := []uint32{id}
	switch it.kind {
	case "hvc1":
	case "grid":
		tiles = nil
		for _, r := range f.refs {
			if r.kind == "dimg" && r.from == id {
				tiles = r.to
			}
		}
		b, err := f.data(it, 64)
		if err != nil || len(b) < 8 || len(tiles) != (int(b[2])+1)*(int(b[3])+1) {
			return nil
		}
		g.Across = int(b[3]) + 1
	default:
		return nil
	}
	for n, id := range tiles {
		t := f.items[id]
		if t == nil || t.kind != "hvc1" {
			return nil
		}
		w, h := f.look(t, g)
		if n == 0 {
			g.TileW, g.TileH = w, h
		}
		b, err := f.data(t, 32<<20)
		if err != nil || len(b) == 0 || w != g.TileW || h != g.TileH {
			return nil
		}
		var conf []byte
		for _, p := range f.properties(t) {
			if p.kind == "hvcC" {
				conf = p.body
			}
		}
		if g.HEVC = plainHEVC(g.HEVC, conf, b); g.HEVC == nil {
			return nil
		}
	}
	if g.Width <= 0 || g.Height <= 0 || g.TileW <= 0 || g.TileH <= 0 || g.Width*g.Height > 100_000_000 {
		return nil
	}
	return g
}

// look gives the size of an item, and notes the range of its numbers.
func (f *heif) look(it *item, g *Gain) (w, h int) {
	for _, p := range f.properties(it) {
		switch b := p.body; {
		case p.kind == "ispe" && len(b) >= 12:
			w, h = int(binary.BigEndian.Uint32(b[4:])), int(binary.BigEndian.Uint32(b[8:]))
		case p.kind == "colr" && len(b) >= 11 && string(b[:4]) == "nclx":
			g.Range = 1 + int(b[10]>>7)
		}
	}
	return w, h
}

// plainHEVC adds a picture as a file of video alone has it: with its settings
// before it, and a mark before every part in place of its length.
func plainHEVC(out, conf, b []byte) []byte {
	if len(conf) < 23 {
		return nil
	}
	mark := []byte{0, 0, 0, 1}
	size, p := int(conf[21]&3)+1, 23
	for range conf[22] {
		if p+3 > len(conf) {
			return nil
		}
		n := int(binary.BigEndian.Uint16(conf[p+1:]))
		p += 3
		for range n {
			if p+2 > len(conf) {
				return nil
			}
			l := int(binary.BigEndian.Uint16(conf[p:]))
			if p += 2; p+l > len(conf) {
				return nil
			}
			out = append(append(out, mark...), conf[p:p+l]...)
			p += l
		}
	}
	for len(b) > size {
		l := 0
		for _, v := range b[:size] {
			l = l<<8 | int(v)
		}
		if b = b[size:]; l <= 0 || l > len(b) {
			return nil
		}
		out = append(append(out, mark...), b[:l]...)
		b = b[l:]
	}
	return out
}
