// Package meta reads size, date and duration from media files by looking only
// at their headers. Nothing here decodes pixels or starts another program.
package meta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path/filepath"
	"strings"
	"time"

	_ "golang.org/x/image/webp"
)

type Kind uint8

const (
	None  Kind = 0
	Photo Kind = 1
	Video Kind = 2
	Sound Kind = 3 // for the studio only: the library does not show these
)

var kinds = map[string]Kind{
	".jpg": Photo, ".jpeg": Photo, ".png": Photo, ".gif": Photo, ".webp": Photo, ".heic": Photo, ".heif": Photo, ".hif": Photo,
	".mp4": Video, ".mov": Video, ".m4v": Video, ".mkv": Video, ".webm": Video,
	".mp3": Sound, ".m4a": Sound, ".aac": Sound, ".wav": Sound, ".flac": Sound, ".ogg": Sound, ".opus": Sound,
}

// KindOf decides from the file name alone, so a scan never opens other files.
func KindOf(name string) Kind {
	if IsRAW(name) {
		return Photo
	}
	return kinds[strings.ToLower(filepath.Ext(name))]
}

// IsHEIC says whether a photo needs ffmpeg to be drawn.
func IsHEIC(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".heic", ".heif", ".hif":
		return true
	}
	return false
}

type Info struct {
	Width, Height int // as displayed, after rotation
	Orientation   int // EXIF 1..8, photos only
	Duration      time.Duration
	Taken         time.Time // on the clock where it was taken, held as UTC; zero when the file does not say
	Moment        time.Time // the same in real UTC, for videos of phones. Those of Android only have this one
	Camera        string    // photos only
	Live          string    // what an iPhone writes in both a live photo and its video
}

var errFormat = errors.New("unrecognised media header")

// Read returns what the header says. ext picks the parser.
func Read(r io.ReadSeeker, size int64, name string) (Info, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return readJPEG(r)
	case ".mp4", ".mov", ".m4v":
		return readMP4(r, size)
	case ".mkv", ".webm":
		return readMatroska(r, size)
	case ".png", ".gif", ".webp":
		c, _, err := image.DecodeConfig(r)
		return Info{Width: c.Width, Height: c.Height, Orientation: 1}, err
	case ".heic", ".heif", ".hif":
		h, err := ReadHEIF(r, size)
		if err != nil {
			return Info{}, err
		}
		var in Info
		if len(h.Exif) > 0 {
			readEXIF(h.Exif, &in)
		}
		// The header's own turn is what counts, and ffmpeg applies it as it draws.
		in.Width, in.Height, _ = h.Shown()
		in.Orientation = 1
		return in, nil
	}
	if IsRAW(name) {
		x, err := ReadRAW(r, size)
		return x.Info, err
	}
	if KindOf(name) == Sound { // how long it lasts is found when the studio asks
		return Info{}, nil
	}
	return Info{}, errFormat
}

// readJPEG walks the segments up to the frame header, picking up EXIF on the way.
func readJPEG(r io.ReadSeeker) (Info, error) {
	in := Info{Orientation: 1}
	// Dates and size sit near the start. Segments beyond this are jumped over.
	buf := make([]byte, 12<<10)
	n, err := io.ReadFull(r, buf)
	if err != nil && err != io.ErrUnexpectedEOF {
		return in, err
	}
	buf = buf[:n]
	if n < 4 || buf[0] != 0xFF || buf[1] != 0xD8 {
		return in, errFormat
	}
	base := int64(0) // file offset of buf[0]
	pos := int64(2)
	for range 256 {
		if pos-base+9 > int64(len(buf)) { // large segment: jump over it
			if _, err := r.Seek(pos, io.SeekStart); err != nil {
				return in, err
			}
			n, _ := io.ReadFull(r, buf[:cap(buf)])
			if n < 9 {
				return in, errFormat
			}
			buf, base = buf[:n], pos
		}
		b := buf[pos-base:]
		if b[0] != 0xFF {
			return in, errFormat
		}
		m := b[1]
		if m == 0xFF { // fill byte
			pos++
			continue
		}
		l := int64(binary.BigEndian.Uint16(b[2:]))
		if l < 2 {
			return in, errFormat
		}
		switch {
		case m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC:
			in.Height = int(binary.BigEndian.Uint16(b[5:]))
			in.Width = int(binary.BigEndian.Uint16(b[7:]))
			if in.Orientation >= 5 {
				in.Width, in.Height = in.Height, in.Width
			}
			return in, nil
		case m == 0xE1:
			end := min(2+l, int64(len(b)))
			if seg := b[4:max(4, end)]; bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				readEXIF(seg[6:], &in)
			}
		case m == 0xDA || m == 0xD9:
			return in, errFormat
		}
		pos += 2 + l
	}
	return in, errFormat
}

func readEXIF(t []byte, in *Info) {
	if len(t) < 8 {
		return
	}
	var bo binary.ByteOrder = binary.LittleEndian
	if t[0] == 'M' {
		bo = binary.BigEndian
	}
	var modified, original, maker, model string
	var notes []byte
	text := func(e []byte) string {
		n, off := int64(bo.Uint32(e[4:])), int64(bo.Uint32(e[8:]))
		if n <= 4 { // so short that it stands in place of the offset
			return string(e[8 : 8+n])
		}
		if n > 100 || off+n > int64(len(t)) {
			return ""
		}
		return string(t[off : off+n])
	}
	str := func(e []byte) string {
		n, off := int64(bo.Uint32(e[4:])), int64(bo.Uint32(e[8:]))
		if n < 19 || off+19 > int64(len(t)) {
			return ""
		}
		return string(t[off : off+19])
	}
	var walk func(off int64, depth int)
	walk = func(off int64, depth int) {
		if depth > 2 || off < 8 || off+2 > int64(len(t)) {
			return
		}
		for i := range int64(bo.Uint16(t[off:])) {
			p := off + 2 + i*12
			if p+12 > int64(len(t)) {
				return
			}
			switch e := t[p : p+12]; bo.Uint16(e) {
			case 0x010F:
				maker = text(e)
			case 0x0110:
				model = text(e)
			case 0x0112:
				if v := int(bo.Uint16(e[8:])); v >= 1 && v <= 8 {
					in.Orientation = v
				}
			case 0x0132:
				modified = str(e)
			case 0x9003:
				original = str(e)
			case 0x927C:
				if n, off := int64(bo.Uint32(e[4:])), int64(bo.Uint32(e[8:])); off < int64(len(t)) {
					notes = t[off:min(off+n, int64(len(t)))]
				}
			case 0x8769:
				walk(int64(bo.Uint32(e[8:])), depth+1)
			}
		}
	}
	walk(int64(bo.Uint32(t[4:])), 0)
	in.Camera, in.Live = Camera(maker, model), appleLive(notes)
	if original == "" {
		original = modified
	}
	// EXIF has no time zone. Treating it as UTC keeps the day the camera showed.
	if d, err := time.Parse("2006:01:02 15:04:05", original); err == nil && d.Year() > 1970 {
		in.Taken = d
	}
}

// Camera puts a maker and a model together the way people say it.
func Camera(maker, model string) string {
	clean := func(s string) string {
		s, _, _ = strings.Cut(s, "\x00")
		return strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	}
	maker, model = clean(maker), clean(model)
	first, _, _ := strings.Cut(maker, " ")
	if model == "" || maker == "Apple" || strings.HasPrefix(strings.ToLower(model), strings.ToLower(first)) {
		return model
	}
	return maker + " " + model
}

// Shot returns the camera and the time on its clock, as far as a photo says.
func Shot(r io.ReadSeeker, size int64, name string) (camera string, taken time.Time) {
	var in Info
	if strings.EqualFold(filepath.Ext(name), ".webp") {
		var h [8]byte
		for pos := int64(12); pos+8 <= size; {
			if _, err := r.Seek(pos, io.SeekStart); err != nil {
				break
			}
			if _, err := io.ReadFull(r, h[:]); err != nil {
				break
			}
			l := int64(binary.LittleEndian.Uint32(h[4:]))
			if string(h[:4]) == "EXIF" && l < 1<<20 {
				b := make([]byte, l)
				if _, err := io.ReadFull(r, b); err == nil {
					readEXIF(bytes.TrimPrefix(b, []byte("Exif\x00\x00")), &in)
				}
				break
			}
			pos += 8 + l + l&1
		}
	} else {
		in, _ = Read(r, size, name)
	}
	return in.Camera, in.Taken
}

// readMP4 finds the moov box by seeking, so a 10 GB file costs a few small reads.
func readMP4(r io.ReadSeeker, size int64) (Info, error) {
	var in Info
	var h [16]byte
	for pos := int64(0); pos+8 <= size; {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return in, err
		}
		n, err := io.ReadFull(r, h[:min(16, size-pos)])
		if err != nil {
			return in, err
		}
		l, hd := int64(binary.BigEndian.Uint32(h[:])), int64(8)
		if l == 1 && n == 16 {
			l, hd = int64(binary.BigEndian.Uint64(h[8:])), 16
		} else if l == 0 {
			l = size - pos
		}
		if l < hd || l > size-pos {
			return in, errFormat
		}
		if string(h[4:8]) == "moov" {
			if l > 64<<20 {
				return in, errFormat
			}
			b := make([]byte, l-hd)
			if _, err := r.Seek(pos+hd, io.SeekStart); err != nil {
				return in, err
			}
			if _, err := io.ReadFull(r, b); err != nil {
				return in, err
			}
			parseMoov(b, &in)
			if in.Width == 0 || in.Height == 0 {
				return in, errFormat
			}
			return in, nil
		}
		pos += l
	}
	return in, errFormat
}

func boxes(b []byte, f func(kind string, body []byte)) {
	for len(b) >= 8 {
		l := int64(binary.BigEndian.Uint32(b))
		if l < 8 || l > int64(len(b)) {
			return
		}
		f(string(b[4:8]), b[8:l])
		b = b[l:]
	}
}

func parseMoov(b []byte, in *Info) {
	var tags phoneTags
	boxes(b, func(k string, b []byte) {
		switch k {
		case "mvhd":
			var created, dur uint64
			var scale uint32
			if len(b) >= 32 && b[0] == 1 {
				created, scale, dur = binary.BigEndian.Uint64(b[4:]), binary.BigEndian.Uint32(b[20:]), binary.BigEndian.Uint64(b[24:])
			} else if len(b) >= 20 {
				created, scale, dur = uint64(binary.BigEndian.Uint32(b[4:])), binary.BigEndian.Uint32(b[12:]), uint64(binary.BigEndian.Uint32(b[16:]))
			}
			if scale > 0 {
				in.Duration = time.Duration(float64(dur) / float64(scale) * float64(time.Second))
			}
			const from1904 = 2082844800
			if created > from1904 {
				in.Taken = time.Unix(int64(created-from1904), 0).UTC()
			}
		case "trak":
			boxes(b, func(k string, b []byte) {
				if k != "tkhd" || len(b) < 84 {
					return
				}
				m := len(b) - 44 // matrix, then width and height, end the box
				if m < 0 {
					return
				}
				w := int(binary.BigEndian.Uint32(b[len(b)-8:]) >> 16)
				h := int(binary.BigEndian.Uint32(b[len(b)-4:]) >> 16)
				if w == 0 || h == 0 || in.Width != 0 {
					return
				}
				if int32(binary.BigEndian.Uint32(b[m:])) == 0 { // a = 0: quarter turn
					w, h = h, w
				}
				in.Width, in.Height = w, h
			})
		case "meta":
			tags.read(b)
		case "udta": // ffmpeg puts it in here
			boxes(b, func(k string, b []byte) {
				if k == "meta" {
					tags.read(b)
				}
			})
		}
	})
	in.Live = tags.live
	// The time above should be in UTC. Phones keep to that, but many cameras put their own clock
	// in it, so of all others it is taken as that.
	if tags.phone {
		in.Moment, in.Taken = in.Taken, time.Time{}
	}
	for _, f := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} {
		d, err := time.Parse(f, tags.created)
		if err != nil || d.Year() <= 1970 {
			continue
		}
		if strings.HasSuffix(tags.created, "Z") { // no word of where that was
			in.Moment, in.Taken = d.UTC(), time.Time{}
		} else {
			in.Taken = time.Date(d.Year(), d.Month(), d.Day(), d.Hour(), d.Minute(), d.Second(), 0, time.UTC)
		}
		break
	}
}

// phoneTags is what phones write beside the picture: names in one box, and values that go by
// their number in another.
type phoneTags struct {
	phone   bool
	created string // with the time zone it was in
	live    string
}

func (t *phoneTags) read(b []byte) {
	if len(b) >= 8 && string(b[4:8]) != "hdlr" { // MP4 has a version first, MOV does not
		b = b[4:]
	}
	var names []string
	boxes(b, func(k string, b []byte) {
		switch k {
		case "keys":
			if len(b) >= 8 {
				boxes(b[8:], func(_ string, name []byte) { names = append(names, string(name)) })
			}
		case "ilst":
			// The kind of each box here is the number of its name, from 1.
			boxes(b, func(k string, b []byte) {
				n := int64(binary.BigEndian.Uint32([]byte(k)))
				if n < 1 || n > int64(len(names)) {
					return
				}
				boxes(b, func(k string, b []byte) {
					if k != "data" || len(b) < 8 {
						return
					}
					switch v := string(b[8:]); names[n-1] {
					case "com.apple.quicktime.creationdate":
						t.phone, t.created = true, v
					case "com.apple.quicktime.content.identifier":
						t.live = v
					case "com.apple.quicktime.make":
						t.phone = t.phone || v == "Apple"
					case "com.android.version":
						t.phone = true
					}
				})
			})
		}
	})
}
