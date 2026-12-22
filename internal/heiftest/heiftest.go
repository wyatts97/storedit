// Package heiftest writes small HEIC files for tests: one HEVC picture, or two tiles
// joined as phones store them, with a turn, a mirror and EXIF as asked. Only tests import it.
package heiftest

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// Picture is what to write. The picture is blue, with a red square in its top left corner
// as stored, so that a test can tell which way up it was drawn.
type Picture struct {
	W, H   int
	Turn   int    // quarter turns anticlockwise
	Mirror int    // 0 none, 1 left to right, 2 top to bottom
	Taken  string // EXIF date, such as "2024:05:06 07:08:09"
	Grid   bool   // two tiles side by side, each half as wide
	Colour string // stands in for a colour profile
	Gain   string // apple or iso: a second picture half as large that makes its right half brighter, 4 times at most

	gain   string
	second *tile
}

type tile struct{ hvcC, frame []byte }

// Make encodes the picture with ffmpeg's libx265 and wraps it as HEIC.
func Make(ffmpeg, dir string, p Picture) ([]byte, error) {
	box := p.W / 4
	picture := "color=c=blue:s=" + itoa(p.W) + "x" + itoa(p.H) + ",drawbox=x=0:y=0:w=" + itoa(box) + ":h=" + itoa(box) + ":c=red:t=fill"
	crops := []string{""}
	if p.Grid {
		half := itoa(p.W / 2)
		crops = []string{",crop=" + half + ":" + itoa(p.H) + ":0:0", ",crop=" + half + ":" + itoa(p.H) + ":" + half + ":0"}
	}
	if p.Gain != "" {
		half := itoa(p.W / 4)
		crops = append(crops, "gain")
		p.gain = "color=c=black:s=" + itoa(p.W/2) + "x" + itoa(p.H/2) + ",format=gray,drawbox=x=" + half + ":w=" + half + ":c=white:t=fill"
	}
	var tiles []tile
	for _, crop := range crops {
		mp4, what := filepath.Join(dir, "frame.mp4"), []string{picture + crop, "yuv420p"}
		if crop == "gain" {
			what = []string{p.gain, "gray"}
		}
		cmd := exec.Command(ffmpeg, "-v", "error", "-y", "-f", "lavfi", "-i", what[0], "-frames:v", "1", "-c:v", "libx265", "-x265-params", "log-level=none", "-pix_fmt", what[1])
		if crop == "gain" {
			cmd.Args = append(cmd.Args, "-vf", "scale=out_range=pc,format=gray", "-color_range", "pc")
		}
		cmd.Args = append(cmd.Args, "-tag:v", "hvc1", mp4)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, errors.New(string(out))
		}
		b, err := os.ReadFile(mp4)
		if err != nil {
			return nil, err
		}
		var t tile
		walk(b, func(path, k string, body []byte) {
			switch {
			case k == "mdat":
				t.frame = body
			case k == "hvcC":
				t.hvcC = body
			}
		})
		if t.hvcC == nil || t.frame == nil {
			return nil, errors.New("no HEVC picture in ffmpeg's file")
		}
		tiles = append(tiles, t)
	}
	if p.Gain != "" {
		p.second, tiles = &tiles[len(tiles)-1], tiles[:len(tiles)-1]
	}
	return wrap(p, tiles), nil
}

// walk visits boxes, going inside those that hold others.
func walk(b []byte, f func(path, kind string, body []byte)) {
	var in func(b []byte, path string)
	in = func(b []byte, path string) {
		for len(b) >= 8 {
			l := int(binary.BigEndian.Uint32(b))
			if l < 8 || l > len(b) {
				return
			}
			k, body := string(b[4:8]), b[8:l]
			f(path, k, body)
			switch k {
			case "moov", "trak", "mdia", "minf", "stbl":
				in(body, path+"/"+k)
			case "stsd":
				if len(body) > 8 {
					in(body[8:], path+"/"+k)
				}
			case "hvc1", "hev1":
				if len(body) > 78 {
					in(body[78:], path+"/"+k)
				}
			}
			b = b[l:]
		}
	}
	in(b, "")
}

// Header writes the file with stand-in picture bytes, for tests of the header alone.
func Header(p Picture) []byte {
	t := []tile{{[]byte{1}, []byte{0}}}
	if p.Grid {
		t = append(t, t[0])
	}
	return wrap(p, t)
}

// wrap writes item 1, the picture, and item 2, the EXIF. A grid's tiles are items 3 and on.
func wrap(p Picture, tiles []tile) []byte {
	exifItem := append([]byte{0, 0, 0, 0}, tiff(p.Taken)...)
	var props [][]byte
	prop := func(b []byte) byte { props = append(props, b); return byte(len(props)) }
	ispe := func(w, h int) []byte { return full("ispe", u32(uint32(w)), u32(uint32(h))) }
	var picture []byte // the picture's own properties
	type item struct {
		id    uint16
		kind  string
		data  []byte
		props []byte
	}
	var items []item
	if p.Grid {
		size := prop(ispe(p.W/len(tiles), p.H))
		for i, t := range tiles {
			items = append(items, item{uint16(3 + i), "hvc1", t.frame, []byte{prop(mk("hvcC", t.hvcC)), size}})
		}
		picture = []byte{prop(ispe(p.W, p.H))}
	} else {
		picture = []byte{prop(mk("hvcC", tiles[0].hvcC)), prop(ispe(p.W, p.H))}
	}
	if p.Turn != 0 {
		picture = append(picture, prop(mk("irot", []byte{byte(p.Turn)})))
	}
	if p.Mirror != 0 {
		picture = append(picture, prop(mk("imir", []byte{byte(2 - p.Mirror)})))
	}
	if p.Colour != "" {
		picture = append(picture, prop(mk("colr", []byte("prof"+p.Colour))))
	}
	first := item{1, "hvc1", tiles[0].frame, picture}
	if p.Grid {
		// ImageGrid: version, flags, one row, as many columns as tiles, then the whole size.
		first = item{1, "grid", append([]byte{0, 0, 0, byte(len(tiles) - 1)}, append(u16(uint16(p.W)), u16(uint16(p.H))...)...), picture}
	}
	items = append([]item{first, {2, "Exif", exifItem, nil}}, items...)
	var refs [][]byte
	if g := p.second; g != nil {
		props := []byte{prop(mk("hvcC", g.hvcC)), prop(ispe(p.W/2, p.H/2))}
		if p.Gain == "apple" {
			props = append(props, prop(full("auxC", []byte("urn:com:apple:photo:2020:aux:hdrgainmap\x00"))))
			items = append(items, item{21, "mime", []byte(`<x HDRGainMap:HDRGainMapHeadroom="4.0"/>`), nil})
			refs = append(refs, mk("auxl", u16(20), u16(1), u16(1)))
		} else { // log2 of it goes from 0 to 2
			b := []byte{0, 0, 0, 0, 0, 0}
			for _, v := range []uint32{0, 1, 2, 1, 0, 1, 2, 1, 1, 1, 0, 1, 0, 1} {
				b = append(b, u32(v)...)
			}
			items = append(items, item{21, "tmap", b, nil})
			refs = append(refs, mk("dimg", u16(21), u16(2), u16(1), u16(20)))
		}
		items = append(items, item{20, "hvc1", g.frame, props})
	}

	var infe, ipma [][]byte
	for _, it := range items {
		infe = append(infe, fullv(2, "infe", u16(it.id), u16(0), []byte(it.kind), []byte{0}))
		if it.props != nil {
			ipma = append(ipma, u16(it.id), []byte{byte(len(it.props))}, it.props)
		}
	}
	iprp := mk("iprp", mk("ipco", bytes.Join(props, nil)), full("ipma", u32(uint32(len(ipma)/3)), bytes.Join(ipma, nil)))
	var iref []byte
	if p.Grid {
		to := [][]byte{u16(1), u16(uint16(len(tiles)))}
		for i := range tiles {
			to = append(to, u16(uint16(3+i)))
		}
		refs = append([][]byte{mk("dimg", to...)}, refs...)
	}
	if len(refs) > 0 {
		iref = full("iref", refs...)
	}
	head := func(at int) []byte {
		loc := [][]byte{{0x44, 0x00}, u16(uint16(len(items)))}
		for _, it := range items {
			loc = append(loc, u16(it.id), u16(0), u16(1), u32(uint32(at)), u32(uint32(len(it.data))))
			at += len(it.data)
		}
		meta := full("meta",
			full("hdlr", u32(0), []byte("pict"), make([]byte, 12), []byte{0}),
			full("pitm", u16(1)),
			full("iinf", u16(uint16(len(items))), bytes.Join(infe, nil)),
			iref,
			full("iloc", loc...),
			iprp)
		return append(mk("ftyp", []byte("heic"), u32(0), []byte("mif1heic")), meta...)
	}
	// The places in iloc depend on the length of what comes before the pictures.
	h := head(0)
	h = head(len(h) + 8)
	var data [][]byte
	for _, it := range items {
		data = append(data, it.data)
	}
	return append(h, mk("mdat", data...)...)
}

// tiff is the smallest EXIF that holds a date taken.
func tiff(date string) []byte {
	if len(date) != 19 {
		return nil
	}
	le := binary.LittleEndian
	b := []byte("II*\x00")
	b = le.AppendUint32(b, 8)
	b = le.AppendUint16(b, 1) // IFD0: one entry, the EXIF IFD
	b = le.AppendUint16(b, 0x8769)
	b = le.AppendUint16(b, 4)
	b = le.AppendUint32(b, 1)
	b = le.AppendUint32(b, 26)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint16(b, 1) // EXIF IFD at 26: the date taken
	b = le.AppendUint16(b, 0x9003)
	b = le.AppendUint16(b, 2)
	b = le.AppendUint32(b, 20)
	b = le.AppendUint32(b, 44)
	b = le.AppendUint32(b, 0)
	return append(b, date+"\x00"...)
}

func mk(kind string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	return append(append(u32(uint32(8+len(body))), kind...), body...)
}
func full(kind string, parts ...[]byte) []byte { return fullv(0, kind, parts...) }
func fullv(v byte, kind string, parts ...[]byte) []byte {
	return mk(kind, append([][]byte{{v, 0, 0, 0}}, parts...)...)
}
func u32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
func u16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
