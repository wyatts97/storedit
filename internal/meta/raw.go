package meta

import (
	"bytes"
	"encoding/binary"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

// RAW files hold what a camera's sensor saw, and with it a finished JPEG, nearly
// always as large as the photo. That is what is shown and edited here: it has the
// colours the camera showed, and takes no developing. Most kinds of RAW are TIFF
// files with one or more of these JPEGs inside. Canon's CR3 is built like an MP4,
// and Fuji's RAF says at its start where the JPEG is.

var raws = map[string]string{".dng": "image/x-adobe-dng", ".cr2": "image/x-canon-cr2", ".cr3": "image/x-canon-cr3", ".nef": "image/x-nikon-nef",
	".nrw": "image/x-nikon-nrw", ".arw": "image/x-sony-arw", ".raf": "image/x-fuji-raf", ".orf": "image/x-olympus-orf", ".rw2": "image/x-panasonic-rw2",
	".pef": "image/x-pentax-pef", ".srw": "image/x-samsung-srw"}

// RAWType is what to call this kind of file when it is sent, or "" if it is not RAW.
func RAWType(name string) string { return raws[strings.ToLower(filepath.Ext(name))] }

func IsRAW(name string) bool { return RAWType(name) != "" }

// Foreign says whether browsers need a JPEG in place of this photo.
func Foreign(name string) bool { return IsHEIC(name) || IsRAW(name) }

// RAW says where the largest JPEG in a RAW file is, and what the camera wrote about it.
type RAW struct {
	Info
	At, Size int64
	Exif     []byte // TIFF with the camera, date and place, for files made from this one
}

// ReadRAW looks for the JPEG. A file without one gives an error.
func ReadRAW(r io.ReadSeeker, size int64) (RAW, error) {
	x := rawReader{r: r, size: size, bo: binary.LittleEndian}
	head := x.read(0, 32)
	switch {
	case len(head) < 32:
		return x.out, errFormat
	case bytes.HasPrefix(head, []byte("FUJIFILMCCD-RAW ")):
		if b := x.read(84, 8); len(b) == 8 {
			x.offer(int64(binary.BigEndian.Uint32(b)), int64(binary.BigEndian.Uint32(b[4:])))
		}
	case string(head[4:12]) == "ftypcrx ":
		x.cr3()
		x.exif()
	case string(head[:2]) == "II" || string(head[:2]) == "MM":
		if head[0] == 'M' {
			x.bo = binary.BigEndian
		}
		x.tiff(int64(x.bo.Uint32(head[4:])), 0)
		x.exif()
	default:
		return x.out, errFormat
	}
	if max(x.w, x.h) < 1000 && !x.dng { // Olympus and Pentax keep it among notes of their own. A DNG may have pieces of the photo as JPEGs.
		x.search()
	}
	if x.w == 0 {
		return x.out, errFormat
	}
	in, err := readJPEG(io.NewSectionReader(at{r}, x.out.At, x.out.Size))
	if err != nil {
		return x.out, err
	}
	if x.out.Orientation == 0 {
		x.out.Orientation = in.Orientation
	}
	if x.out.Orientation >= 5 && x.h > x.w { // turned already
		x.out.Orientation = 1
	}
	if x.out.Taken.IsZero() {
		x.out.Taken = in.Taken
	}
	if x.out.Camera == "" {
		x.out.Camera = in.Camera
	}
	x.out.Width, x.out.Height = x.w, x.h
	if x.out.Orientation >= 5 {
		x.out.Width, x.out.Height = x.h, x.w
	}
	return x.out, nil
}

// at reads anywhere in something that can only go to a place and read on.
type at struct{ r io.ReadSeeker }

func (a at) ReadAt(b []byte, off int64) (int, error) {
	if r, ok := a.r.(io.ReaderAt); ok {
		return r.ReadAt(b, off)
	}
	if _, err := a.r.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := io.ReadFull(a.r, b)
	if err == io.ErrUnexpectedEOF {
		err = io.EOF
	}
	return n, err
}

type rawEntry struct {
	tag, kind uint16
	count     uint32
	value     [4]byte // or where it is
}

type order interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

type rawReader struct {
	r    io.ReadSeeker
	size int64
	bo   order
	seen int  // how many TIFF folders were read
	dng  bool // Adobe's kind, which phones make too
	out  RAW
	w, h int // of the largest JPEG so far, as stored

	main, shot, place []field // about the photo, the shot and the place
}

// read gives fewer bytes than asked at the end of the file, and none outside it.
func (x *rawReader) read(off int64, n int) []byte {
	if off < 0 || off >= x.size || n <= 0 {
		return nil
	}
	b := make([]byte, min(int64(n), x.size-off))
	got, _ := at{x.r}.ReadAt(b, off)
	return b[:got]
}

// offer looks at what may be a JPEG and keeps it if it is the largest. The
// sensor's own picture can be a kind of JPEG too, but not one with 8 bits that Go reads.
func (x *rawReader) offer(off, n int64) {
	if off <= 0 || n < 100 || off+n > x.size {
		return
	}
	at := off
	b := x.read(at, 2)
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
		return
	}
	at += 2
	for range 64 {
		b := x.read(at, 10)
		if len(b) < 10 || b[0] != 0xFF || at >= off+n {
			return
		}
		m, l := b[1], int64(binary.BigEndian.Uint16(b[2:]))
		switch {
		case m == 0xFF:
			at++
			continue
		case m == 0xDA || m == 0xD9 || l < 2:
			return
		case m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC:
			h, w := int(binary.BigEndian.Uint16(b[5:])), int(binary.BigEndian.Uint16(b[7:]))
			if m <= 0xC2 && b[4] == 8 && (b[9] == 3 || b[9] == 1) && w*h > x.w*x.h {
				x.w, x.h, x.out.At, x.out.Size = w, h, off, n
			}
			return
		}
		at += 2 + l
	}
}

var sizes = [...]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8, 13: 4}

// bytes gives the value of an entry.
func (x *rawReader) bytes(e rawEntry) []byte {
	if e.kind == 0 || int(e.kind) >= len(sizes) || e.count == 0 || e.count > 1<<16 {
		return nil
	}
	n := sizes[e.kind] * int(e.count)
	if n <= 4 {
		return e.value[:n]
	}
	if b := x.read(int64(x.bo.Uint32(e.value[:])), n); len(b) == n {
		return b
	}
	return nil
}

func (x *rawReader) numbers(e rawEntry) (l []int64) {
	b := x.bytes(e)
	for ; e.kind == 3 && len(b) >= 2; b = b[2:] {
		l = append(l, int64(x.bo.Uint16(b)))
	}
	for ; (e.kind == 4 || e.kind == 13) && len(b) >= 4; b = b[4:] {
		l = append(l, int64(x.bo.Uint32(b)))
	}
	return l
}

func (x *rawReader) folder(off int64) (l []rawEntry, next int64) {
	b := x.read(off, 2)
	if len(b) < 2 {
		return nil, 0
	}
	n := int(x.bo.Uint16(b))
	if n > 1000 {
		return nil, 0
	}
	b = x.read(off+2, 12*n+4)
	for ; n > 0 && len(b) >= 12; n, b = n-1, b[12:] {
		l = append(l, rawEntry{x.bo.Uint16(b), x.bo.Uint16(b[2:]), x.bo.Uint32(b[4:]), [4]byte(b[8:12])})
	}
	if n == 0 && len(b) >= 4 {
		next = int64(x.bo.Uint32(b))
	}
	return l, next
}

// tiff goes through the folders of a TIFF file and offers the JPEGs in them.
func (x *rawReader) tiff(off int64, depth int) {
	for ; off > 0 && depth < 4 && x.seen < 40; x.seen++ {
		l, next := x.folder(off)
		one := map[uint16]int64{}
		for _, e := range l {
			switch e.tag {
			case 0x0103, 0x0111, 0x0117, 0x0201, 0x0202:
				if v := x.numbers(e); len(v) == 1 {
					one[e.tag] = v[0]
				}
			case 0x002E: // Panasonic
				x.offer(int64(x.bo.Uint32(e.value[:])), int64(e.count))
			case 0x014A:
				for _, at := range x.numbers(e) {
					x.tiff(at, depth+1)
				}
			}
		}
		x.offer(one[0x0201], one[0x0202])
		if one[0x0103] == 6 || one[0x0103] == 7 {
			x.offer(one[0x0111], one[0x0117])
		}
		if x.main == nil {
			x.main = x.pick(l, aboutPhoto)
			for _, e := range l {
				x.dng = x.dng || e.tag == 0xC612
				if v := x.numbers(e); len(v) != 1 {
					continue
				} else if e.tag == 0x8769 {
					l, _ := x.folder(v[0])
					x.shot = x.pick(l, aboutShot)
				} else if e.tag == 0x8825 {
					l, _ := x.folder(v[0])
					x.place = x.pick(l, nil)
				}
			}
		}
		off = next
	}
}

// What is worth keeping: maker, model, way up, dates, names, and how the shot was taken.
var (
	aboutPhoto = []uint16{0x010F, 0x0110, 0x0112, 0x0132, 0x013B, 0x8298}
	aboutShot  = []uint16{0x829A, 0x829D, 0x8822, 0x8827, 0x9003, 0x9004, 0x9010, 0x9011, 0x9012, 0x9201, 0x9202, 0x9203, 0x9204, 0x9205, 0x9207, 0x9209, 0x920A, 0xA402, 0xA403, 0xA405, 0xA432, 0xA433, 0xA434}
)

// exif puts that in a small TIFF of its own, and reads the rest from there.
func (x *rawReader) exif() {
	if x.main == nil {
		return
	}
	x.out.Exif = x.write()
	var in Info
	readEXIF(x.out.Exif, &in)
	x.out.Camera, x.out.Taken, x.out.Orientation = in.Camera, in.Taken, in.Orientation
}

type field struct {
	rawEntry
	body []byte
}

func (x *rawReader) pick(l []rawEntry, tags []uint16) (f []field) {
	for _, e := range l {
		if b := x.bytes(e); b != nil && len(b) < 4096 && (tags == nil || slices.Contains(tags, e.tag)) {
			f = append(f, field{e, b})
		}
	}
	return f
}

// write lays out a TIFF with the first folder and up to two inside it.
func (x *rawReader) write() []byte {
	bo, main := x.bo, slices.Clone(x.main)
	b := []byte("II")
	if bo.Uint16([]byte{0, 1}) == 1 {
		b = []byte("MM")
	}
	b = bo.AppendUint32(bo.AppendUint16(b, 42), 8)
	put := func(l []field) (at map[uint16]int) { // where the value of each entry is
		at = map[uint16]int{}
		slices.SortFunc(l, func(a, b field) int { return int(a.tag) - int(b.tag) })
		b = bo.AppendUint16(b, uint16(len(l)))
		later := len(b) + 12*len(l) + 4
		var rest []byte
		for _, f := range l {
			b = bo.AppendUint32(bo.AppendUint16(bo.AppendUint16(b, f.tag), f.kind), f.count)
			at[f.tag] = len(b)
			if len(f.body) <= 4 {
				b = append(b, append(slices.Clone(f.body), 0, 0, 0, 0)[:4]...)
				continue
			}
			b = bo.AppendUint32(b, uint32(later+len(rest)))
			rest = append(rest, f.body...)
			if len(rest)%2 == 1 {
				rest = append(rest, 0)
			}
		}
		b = append(bo.AppendUint32(b, 0), rest...)
		return at
	}
	inside := map[uint16][]field{0x8769: x.shot, 0x8825: x.place}
	for _, tag := range []uint16{0x8769, 0x8825} {
		if len(inside[tag]) > 0 {
			main = append(main, field{rawEntry{tag: tag, kind: 4, count: 1}, make([]byte, 4)})
		}
	}
	at := put(main)
	for _, tag := range []uint16{0x8769, 0x8825} {
		if len(inside[tag]) > 0 {
			bo.PutUint32(b[at[tag]:], uint32(len(b)))
			put(inside[tag])
		}
	}
	return b
}

// cr3 finds the JPEGs of a CR3: one is a track of its own, a smaller one is in a box near it.
func (x *rawReader) cr3() {
	const details = "\x85\xc0\xb6\x87\x82\x0f\x11\xe0\x81\x11\xf4\xce\x46\x2b\x6a\x48"
	for pos := int64(0); pos+8 <= x.size; {
		h := x.read(pos, 16)
		if len(h) < 16 {
			return
		}
		l, hd := int64(binary.BigEndian.Uint32(h)), int64(8)
		if l == 1 {
			l, hd = int64(binary.BigEndian.Uint64(h[8:])), 16
		} else if l == 0 {
			l = x.size - pos
		}
		if l < hd || l > x.size-pos {
			return
		}
		if string(h[4:8]) == "moov" && l < 16<<20 {
			boxes(x.read(pos+hd, int(l-hd)), func(k string, b []byte) {
				switch {
				case k == "uuid" && len(b) > 16 && string(b[:16]) == details:
					boxes(b[16:], x.canon)
				case k == "trak":
					x.track(b)
				}
			})
		}
		pos += l
	}
}

// canon reads the camera's notes: CMT1 is a TIFF folder about the photo, CMT2 about the shot, CMT4 about the place.
func (x *rawReader) canon(kind string, b []byte) {
	if len(b) < 16 || !strings.HasPrefix(kind, "CMT") {
		return
	}
	y := rawReader{r: bytes.NewReader(b), size: int64(len(b)), bo: binary.LittleEndian}
	if b[0] == 'M' {
		y.bo = binary.BigEndian
	}
	x.bo = y.bo // the same in all three
	l, _ := y.folder(int64(y.bo.Uint32(b[4:])))
	switch kind {
	case "CMT1":
		x.main = y.pick(l, aboutPhoto)
	case "CMT2":
		x.shot = y.pick(l, aboutShot)
	case "CMT4":
		x.place = y.pick(l, nil)
	}
}

// track offers the only sample of a track.
func (x *rawReader) track(b []byte) {
	var off, n int64
	var in func(k string, b []byte)
	in = func(k string, b []byte) {
		switch {
		case k == "mdia" || k == "minf" || k == "stbl":
			boxes(b, in)
		case k == "stsz" && len(b) >= 12:
			if n = int64(binary.BigEndian.Uint32(b[4:])); n == 0 && len(b) >= 16 {
				n = int64(binary.BigEndian.Uint32(b[12:]))
			}
		case k == "stco" && len(b) >= 12:
			off = int64(binary.BigEndian.Uint32(b[8:]))
		case k == "co64" && len(b) >= 16:
			off = int64(binary.BigEndian.Uint64(b[8:]))
		}
	}
	boxes(b, in)
	x.offer(off, n)
}

// search looks for a JPEG in the first part of the file.
func (x *rawReader) search() {
	const step = 1 << 20
	for pos := int64(0); pos < min(x.size, 32*step); pos += step {
		b := x.read(pos, step+2)
		for i := 0; ; {
			k := bytes.Index(b[i:], []byte("\xff\xd8\xff"))
			if k < 0 || i+k >= step {
				break
			}
			x.offer(pos+int64(i+k), x.size-pos-int64(i+k))
			i += k + 3
		}
	}
}
