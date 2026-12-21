package thumb

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"os"

	"compress/zlib"

	"storedit/internal/clip"
)

// Lossless makes a PNG into a WebP that is the same in every pixel, and checks
// that it is. The colour profile and the camera's notes go along: without its
// profile a phone's screenshot would look paler.
func (m *Maker) Lossless(ctx context.Context, path string) ([]byte, error) {
	m.big <- struct{}{}
	defer func() { <-m.big }()
	in, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(in))
	if err != nil || format != "png" {
		return nil, clip.Already("It is not a PNG that can be read.")
	}
	if c.Width > 16383 || c.Height > 16383 {
		return nil, clip.Already("It is larger than a WebP can be.")
	}
	if len(in) > 24 && in[24] == 16 {
		return nil, clip.Already("It has more colours than a WebP can keep.")
	}
	notes, err := pngNotes(in)
	if err != nil {
		return nil, err
	}
	b, err := m.feed(ctx, in, "-noautorotate", "-f", "png_pipe", "-i", "pipe:0", "-frames:v", "1", "-c:v", "libwebp", "-pix_fmt", "bgra", "-lossless", "1", "-compression_level", "5", "-quality", "80", "-f", "image2pipe", "pipe:1")
	if err != nil {
		return nil, err
	}
	if b, err = withNotes(b, c.Width, c.Height, notes); err != nil {
		return nil, err
	}
	was, _, err := image.Decode(bytes.NewReader(in))
	if err != nil {
		return nil, err
	}
	is, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if was.Bounds() != is.Bounds() {
		return nil, errors.New("the WebP has another size")
	}
	for y := range c.Height {
		for x := range c.Width {
			r, g, l, a := was.At(x, y).RGBA()
			u, v, w, z := is.At(x, y).RGBA()
			if r != u || g != v || l != w || a != z {
				return nil, clip.Already("It cannot be kept exactly as it is in a smaller file.")
			}
		}
	}
	return b, nil
}

// usual is where a PNG says the colours of any screen lie.
var usual = []byte{0, 0, 0x7a, 0x26, 0, 0, 0x80, 0x84, 0, 0, 0xfa, 0, 0, 0, 0x80, 0xe8, 0, 0, 0x75, 0x30, 0, 0, 0xea, 0x60, 0, 0, 0x3a, 0x98, 0, 0, 0x17, 0x70}

type notes struct {
	profile, exif, xmp []byte
	text               bool // a PNG has more to say, which only a PNG can keep
}

// pngNotes reads what a PNG says beside its pixels.
func pngNotes(b []byte) (n notes, err error) {
	var plain, odd bool // colours as on any screen, or described in an old way that a profile overrules
	for at := 8; at+12 <= len(b); {
		size := int(binary.BigEndian.Uint32(b[at:]))
		if size < 0 || at+12+size > len(b) {
			break
		}
		kind, body := string(b[at+4:at+8]), b[at+8:at+8+size]
		switch kind {
		case "iCCP": // a name, 0, the method, and the packed profile
			if k := bytes.IndexByte(body, 0); k >= 0 && k+2 <= len(body) {
				z, err := zlib.NewReader(bytes.NewReader(body[k+2:]))
				if err != nil {
					return n, err
				}
				if n.profile, err = io.ReadAll(io.LimitReader(z, 16<<20)); err != nil {
					return n, err
				}
			}
		case "eXIf":
			n.exif = body
		case "cICP": // HDR and wide colour said in four numbers, which WebP has no place for
			if !bytes.HasPrefix(body, []byte{1, 13}) {
				return n, clip.Already("Its colours are described in a way that a WebP cannot keep.")
			}
		case "acTL":
			return n, clip.Already("It is animated.")
		case "sRGB":
			plain = true
		case "gAMA":
			odd = odd || size != 4 || binary.BigEndian.Uint32(body) != 45455
		case "cHRM":
			odd = odd || !bytes.Equal(body, usual)
		case "tEXt", "zTXt", "iTXt":
			if v, ok := bytes.CutPrefix(body, []byte("XML:com.adobe.xmp\x00\x00\x00\x00\x00")); ok {
				n.xmp = v
			} else if size > 200 { // image generators keep what they were asked here
				n.text = true
			}
		case "IEND":
			if odd && !plain && n.profile == nil {
				return n, clip.Already("Its colours are described in a way that a WebP cannot keep.")
			}
			return n, nil
		}
		at += 12 + size
	}
	return n, nil
}

// withNotes puts them in a WebP that has only a picture.
func withNotes(b []byte, w, h int, n notes) ([]byte, error) {
	if len(b) < 25 || string(b[:4]) != "RIFF" {
		return nil, errors.New("ffmpeg did not make a WebP")
	}
	if len(n.profile)+len(n.exif)+len(n.xmp) == 0 {
		return b, nil
	}
	var out bytes.Buffer
	put := func(kind string, body []byte) {
		out.WriteString(kind)
		binary.Write(&out, binary.LittleEndian, uint32(len(body)))
		out.Write(body)
		if len(body)%2 > 0 {
			out.WriteByte(0)
		}
	}
	head := make([]byte, 10)
	l := chunks(b)
	for _, c := range l {
		if c.kind == "ALPH" || c.kind == "VP8L" && len(c.body) > 4 && c.body[4]&0x10 != 0 { // the picture says it is see-through
			head[0] |= 1 << 4
		}
	}
	if n.profile != nil {
		head[0] |= 1 << 5
	}
	if n.exif != nil {
		head[0] |= 1 << 3
	}
	if n.xmp != nil {
		head[0] |= 1 << 2
	}
	head[4], head[5], head[6] = byte(w-1), byte((w-1)>>8), byte((w-1)>>16)
	head[7], head[8], head[9] = byte(h-1), byte((h-1)>>8), byte((h-1)>>16)
	put("VP8X", head)
	if n.profile != nil {
		put("ICCP", n.profile)
	}
	for _, c := range l {
		if c.kind == "ALPH" || c.kind == "VP8 " || c.kind == "VP8L" {
			put(c.kind, c.body)
		}
	}
	if n.exif != nil {
		put("EXIF", n.exif)
	}
	if n.xmp != nil {
		put("XMP ", n.xmp)
	}
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(out.Len()+4)), append([]byte("WEBP"), out.Bytes()...)...), nil
}
