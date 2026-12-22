package meta

import (
	"encoding/binary"
	"io"
	"slices"
)

// HEIF is what the header of a HEIC photo says about its main picture.
type HEIF struct {
	Width, Height int // stored, before turning
	Turn          int // quarter turns anticlockwise, 0 to 3
	Mirror        int // 0 none, 1 left to right, 2 top to bottom
	Grid          int // when the picture is made of tiles, as phones store it: 1 + its place among ffmpeg's tile grids; otherwise 0
	Exif          []byte
	Profile       []byte // ICC, of its colours
	Transfer      int    // how brightness is stored, in the numbers of video: 16 PQ, 18 HLG, 0 when it does not say
}

// Shown gives the size and the EXIF orientation (1 to 8) that the turn and mirror add up to.
func (h HEIF) Shown() (w, ht, orient int) {
	w, ht = h.Width, h.Height
	if h.Turn%2 == 1 {
		w, ht = ht, w
	}
	// Mirroring comes after turning in HEIF. These are the EXIF numbers for each pair.
	orient = [3][4]int{{1, 8, 3, 6}, {2, 7, 4, 5}, {4, 5, 2, 7}}[h.Mirror][h.Turn]
	return
}

// ReadHEIF reads the meta box of a HEIC or HEIF file: its items, where they are, and
// their properties. The pictures themselves are left alone.
func ReadHEIF(r io.ReadSeeker, size int64) (HEIF, error) {
	f, err := openHEIF(r, size)
	if err != nil {
		return HEIF{}, err
	}
	return f.main()
}

func openHEIF(r io.ReadSeeker, size int64) (out *heif, err error) {
	var h [16]byte
	for pos := int64(0); pos+8 <= size; {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return out, err
		}
		n, err := io.ReadFull(r, h[:min(16, size-pos)])
		if err != nil {
			return out, err
		}
		l, hd := int64(binary.BigEndian.Uint32(h[:])), int64(8)
		if l == 1 && n == 16 {
			l, hd = int64(binary.BigEndian.Uint64(h[8:])), 16
		} else if l == 0 {
			l = size - pos
		}
		if l < hd || l > size-pos {
			return out, errFormat
		}
		switch string(h[4:8]) {
		case "ftyp":
			if pos != 0 {
				return out, errFormat
			}
		case "meta":
			if l > 16<<20 {
				return out, errFormat
			}
			b := make([]byte, l-hd)
			if _, err := r.Seek(pos+hd, io.SeekStart); err != nil {
				return out, err
			}
			if _, err := io.ReadFull(r, b); err != nil {
				return out, err
			}
			return parseHEIF(r, size, b), nil
		default:
			if pos == 0 {
				return out, errFormat
			}
		}
		pos += l
	}
	return out, errFormat
}

type extent struct{ off, n uint64 }

type item struct {
	kind   string
	method int // 0 in the file, 1 in idat
	base   uint64
	parts  []extent
	props  []int // 1-based places in ipco
}

type property struct {
	kind string
	body []byte
}

type reference struct {
	kind string
	from uint32
	to   []uint32
}

// heif is what the meta box says.
type heif struct {
	r       io.ReadSeeker
	size    int64
	primary uint32
	items   map[uint32]*item
	props   []property
	refs    []reference // in order
	idat    []byte
}

func parseHEIF(r io.ReadSeeker, size int64, meta []byte) *heif {
	f := &heif{r: r, size: size, items: map[uint32]*item{}}
	get := func(id uint32) *item {
		if f.items[id] == nil {
			f.items[id] = &item{}
		}
		return f.items[id]
	}
	meta = append(meta, make([]byte, max(0, 4-len(meta)))...)
	boxes(meta[4:], func(k string, b []byte) {
		switch k {
		case "iref":
			if len(b) < 4 {
				return
			}
			n := 2 // item ids are 2 bytes in version 0, 4 in version 1
			if b[0] != 0 {
				n = 4
			}
			boxes(b[4:], func(k string, r []byte) {
				id := func(at int) uint32 {
					if n == 2 {
						return uint32(binary.BigEndian.Uint16(r[at:]))
					}
					return binary.BigEndian.Uint32(r[at:])
				}
				if len(r) < n+2 {
					return
				}
				ref := reference{kind: k, from: id(0)}
				for at := n + 2; at+n <= len(r) && len(ref.to) < int(binary.BigEndian.Uint16(r[n:])); at += n {
					ref.to = append(ref.to, id(at))
				}
				f.refs = append(f.refs, ref)
			})
		case "pitm":
			if len(b) >= 6 && b[0] == 0 {
				f.primary = uint32(binary.BigEndian.Uint16(b[4:]))
			} else if len(b) >= 8 {
				f.primary = binary.BigEndian.Uint32(b[4:])
			}
		case "iinf":
			if len(b) < 6 {
				return
			}
			skip := 6
			if b[0] != 0 {
				skip = 8
			}
			if len(b) < skip {
				return
			}
			boxes(b[skip:], func(k string, e []byte) {
				if k != "infe" || len(e) < 4 || e[0] < 2 {
					return
				}
				p := 4
				var id uint32
				if e[0] == 2 && len(e) >= p+8 {
					id, p = uint32(binary.BigEndian.Uint16(e[p:])), p+4
				} else if e[0] >= 3 && len(e) >= p+10 {
					id, p = binary.BigEndian.Uint32(e[p:]), p+6
				} else {
					return
				}
				get(id).kind = string(e[p : p+4])
			})
		case "iloc":
			readIloc(b, get)
		case "idat":
			f.idat = b
		case "iprp":
			boxes(b, func(k string, b []byte) {
				switch k {
				case "ipco":
					boxes(b, func(k string, b []byte) { f.props = append(f.props, property{k, b}) })
				case "ipma":
					readIpma(b, get)
				}
			})
		}
	})
	return f
}

func (f *heif) properties(it *item) (l []property) {
	for _, p := range it.props {
		if p >= 1 && p <= len(f.props) {
			l = append(l, f.props[p-1])
		}
	}
	return l
}

// data reads the bytes of an item, or nil when there are none or more than most.
func (f *heif) data(it *item, most uint64) ([]byte, error) {
	var total uint64
	for _, e := range it.parts {
		if total += e.n; e.n > most || total > most {
			return nil, nil
		}
	}
	b := make([]byte, 0, total)
	for _, e := range it.parts {
		at := it.base + e.off
		switch {
		case it.method == 1 && at+e.n <= uint64(len(f.idat)):
			b = append(b, f.idat[at:at+e.n]...)
		case it.method == 0 && at+e.n <= uint64(f.size):
			part := make([]byte, e.n)
			if _, err := f.r.Seek(int64(at), io.SeekStart); err != nil {
				return nil, err
			}
			if _, err := io.ReadFull(f.r, part); err != nil {
				return nil, err
			}
			b = append(b, part...)
		}
	}
	return b, nil
}

func (f *heif) main() (out HEIF, err error) {
	items, primary := f.items, f.primary
	var joined []uint32 // items made from others
	for _, r := range f.refs {
		if r.kind == "dimg" {
			joined = append(joined, r.from)
		}
	}
	main := items[primary]
	if main == nil {
		return out, errFormat
	}
	// ffmpeg makes one group of streams for each grid or overlay, in iref's order, and
	// names them by that place: the item id would pick a single tile.
	if main.kind == "grid" || main.kind == "iovl" {
		for _, id := range joined {
			if it := items[id]; it != nil && (it.kind == "grid" || it.kind == "iovl") {
				out.Grid++
				if id == primary {
					break
				}
			}
		}
		if !slices.Contains(joined, primary) {
			out.Grid = 0 // tiles without a reference to them: ffmpeg cannot join them either
		}
	}
	for _, p := range f.properties(main) {
		b := p.body
		switch p.kind {
		case "ispe":
			if len(b) >= 12 {
				out.Width, out.Height = int(binary.BigEndian.Uint32(b[4:])), int(binary.BigEndian.Uint32(b[8:]))
			}
		case "colr":
			if len(b) > 4 && (string(b[:4]) == "prof" || string(b[:4]) == "rICC") {
				out.Profile = b[4:]
			} else if len(b) >= 10 && string(b[:4]) == "nclx" {
				out.Transfer = int(binary.BigEndian.Uint16(b[6:]))
			}
		case "irot":
			if len(b) >= 1 {
				out.Turn = int(b[0] & 3)
			}
		case "imir":
			if len(b) >= 1 {
				// 0 flips top to bottom and 1 left to right, as libheif and ffmpeg read it.
				// The first edition of HEIF said this the other way round.
				out.Mirror = 2 - int(b[0]&1)
			}
		}
	}
	if out.Width == 0 || out.Height == 0 {
		return out, errFormat
	}
	for _, it := range items {
		if it.kind != "Exif" || len(it.parts) == 0 {
			continue
		}
		b, err := f.data(it, 1<<20)
		if err != nil {
			return out, err
		}
		// The item begins with where in it the TIFF header starts.
		if len(b) >= 4 {
			if skip := uint64(binary.BigEndian.Uint32(b)); 4+skip < uint64(len(b)) {
				out.Exif = b[4+skip:]
			}
		}
		break
	}
	return out, nil
}

// readIloc finds where each item's bytes are.
func readIloc(b []byte, get func(uint32) *item) {
	if len(b) < 8 {
		return
	}
	v := b[0]
	offSize, lenSize, baseSize, idxSize := int(b[4]>>4), int(b[4]&15), int(b[5]>>4), int(b[5]&15)
	if v == 0 {
		idxSize = 0
	}
	p := 6
	num := func(n int) (uint64, bool) {
		if p+n > len(b) {
			return 0, false
		}
		var x uint64
		for i := range n {
			x = x<<8 | uint64(b[p+i])
		}
		p += n
		return x, true
	}
	count, ok := num(map[bool]int{true: 4, false: 2}[v == 2])
	for i := uint64(0); ok && i < count; i++ {
		var id uint64
		if id, ok = num(map[bool]int{true: 4, false: 2}[v == 2]); !ok {
			return
		}
		it := get(uint32(id))
		if v == 1 || v == 2 {
			m, _ := num(2)
			it.method = int(m & 15)
		}
		num(2) // data reference
		if it.base, ok = num(baseSize); !ok {
			return
		}
		var n uint64
		if n, ok = num(2); !ok {
			return
		}
		for range n {
			num(idxSize)
			off, ok1 := num(offSize)
			l, ok2 := num(lenSize)
			if !ok1 || !ok2 {
				return
			}
			it.parts = append(it.parts, extent{off, l})
		}
	}
}

// readIpma links items to their properties.
func readIpma(b []byte, get func(uint32) *item) {
	if len(b) < 8 {
		return
	}
	v, wide := b[0], b[3]&1 == 1
	count := binary.BigEndian.Uint32(b[4:])
	p := 8
	for range count {
		var id uint32
		if v < 1 {
			if p+2 > len(b) {
				return
			}
			id, p = uint32(binary.BigEndian.Uint16(b[p:])), p+2
		} else {
			if p+4 > len(b) {
				return
			}
			id, p = binary.BigEndian.Uint32(b[p:]), p+4
		}
		if p >= len(b) {
			return
		}
		n := int(b[p])
		p++
		it := get(id)
		for range n {
			if wide {
				if p+2 > len(b) {
					return
				}
				it.props = append(it.props, int(binary.BigEndian.Uint16(b[p:])&0x7fff))
				p += 2
			} else {
				if p >= len(b) {
					return
				}
				it.props = append(it.props, int(b[p]&0x7f))
				p++
			}
		}
	}
}
