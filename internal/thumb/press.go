package thumb

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"io"
	"os"
	"slices"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"storedit/internal/clip"
	"storedit/internal/edit"
	"storedit/internal/meta"
)

// Press is how someone wants a photo compressed.
type Press struct {
	Format  string `json:"format"`  // webp or jpeg
	Quality int    `json:"quality"` // 1 to 100
	Most    int    `json:"most"`    // percent of the original's size: quality goes down until it fits, though not below 30
	Side    int    `json:"side"`    // most pixels on the long side, 0 as it is
	Exact   bool   `json:"exact"`   // PNGs stay the same in every pixel
	Strip   bool   `json:"strip"`   // leave out the date, the place and the camera
}

func (w Press) Check() error {
	switch {
	case w.Format != "webp" && w.Format != "jpeg":
		return clip.Message("Choose a photo format from the list.")
	case w.Quality < 1 || w.Quality > 100:
		return clip.Message("Photo quality goes from 1 to 100.")
	case w.Most < 0 || w.Most > 100:
		return clip.Message("The size limit goes from 5 to 100%.")
	case w.Side != 0 && (w.Side < 16 || w.Side > 30000):
		return clip.Message("Choose a photo size from the list.")
	}
	return nil
}

// Pressed is a compressed photo.
type Pressed struct {
	Bytes   []byte
	Ext     string
	W, H    int
	Lost    []string // what it does not have any more
	Picture []byte   // JPEG: a piece of the original, and beside it the same piece afterwards
}

// Press makes a photo smaller. Its colour profile stays with it, as the
// colours of a phone's photo look pale without.
func (m *Maker) Press(ctx context.Context, s Source, want Press, show bool) (p Pressed, err error) {
	if err := want.Check(); err != nil {
		return p, err
	}
	in, err := os.ReadFile(s.Path)
	if err != nil {
		return p, err
	}
	if want.Exact && want.Side == 0 && s.Recipe == nil && bytes.HasPrefix(in, []byte("\x89PNG")) {
		c, _, err := image.DecodeConfig(bytes.NewReader(in))
		if err != nil {
			return p, err
		}
		_, lost, err := said(in, s.Path)
		if err != nil {
			return p, err
		}
		b, err := m.Lossless(ctx, s.Path)
		return Pressed{Bytes: b, Ext: ".webp", W: c.Width, H: c.Height, Lost: lost}, err
	}
	n, lost, err := said(in, s.Path)
	if err != nil {
		return p, err
	}
	p.Lost = lost
	m.big <- struct{}{}
	defer func() { <-m.big }()
	s.Size = Full
	src, err := whole(s)
	if err != nil {
		return p, err
	}
	p.W, p.H = src.Rect.Dx(), src.Rect.Dy()
	if long := max(p.W, p.H); want.Side > 0 && long > want.Side {
		p.W, p.H = max(1, p.W*want.Side/long), max(1, p.H*want.Side/long)
	}
	if want.Format == "webp" && (p.W > 16383 || p.H > 16383) {
		return p, clip.Already("It is larger than a WebP can be. Choose JPEG or a smaller size.")
	}
	if want.Format == "jpeg" && !src.Opaque() {
		under := image.NewRGBA(src.Rect)
		draw.Draw(under, under.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(under, under.Rect, src, src.Rect.Min, draw.Over)
		src = under
		p.Lost = append(p.Lost, "See-through parts turn white.")
	}
	small := src
	if p.W != src.Rect.Dx() || p.H != src.Rect.Dy() {
		small = resize(src, p.W, p.H)
	}
	if want.Strip { // the profile is about the colours, not the person
		n.exif, n.xmp = nil, nil
	}
	edit.Upright(n.exif)
	var b []byte
	for q := want.Quality; ; q -= 8 {
		if b, err = m.write(ctx, small, want.Format, q); err != nil {
			return p, err
		}
		if want.Most == 0 || q-8 < 30 || len(b) <= len(in)*want.Most/100 {
			break
		}
	}
	if show {
		if p.Picture, err = beside(src, b); err != nil {
			return p, err
		}
	}
	if want.Format == "jpeg" {
		p.Bytes, p.Ext = noted(b, n), ".jpg"
		return p, nil
	}
	p.Ext = ".webp"
	p.Bytes, err = withNotes(b, p.W, p.H, n)
	return p, err
}

// beside shows the middle of a photo before and after.
func beside(was *image.RGBA, b []byte) ([]byte, error) {
	is, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	w, h := was.Rect.Dx(), was.Rect.Dy()
	cw, ch := min(w, 1200), min(h, 900)
	x, y := (w-cw)/2, (h-ch)/2
	out := image.NewRGBA(image.Rect(0, 0, 2*cw, ch))
	draw.Draw(out, image.Rect(0, 0, cw, ch), was, was.Rect.Min.Add(image.Pt(x, y)), draw.Src)
	r := is.Bounds()
	at := func(px, py int) image.Point { return image.Pt(r.Min.X+px*r.Dx()/w, r.Min.Y+py*r.Dy()/h) }
	draw.ApproxBiLinear.Scale(out, image.Rect(cw, 0, 2*cw, ch), is, image.Rectangle{Min: at(x, y), Max: at(x+cw, y+ch)}, draw.Src, nil)
	var o bytes.Buffer
	err = jpeg.Encode(&o, out, &jpeg.Options{Quality: 92})
	return o.Bytes(), err
}

// said reads what a photo says beside its pixels, and what of it cannot be kept.
func said(b []byte, path string) (n notes, lost []string, err error) {
	head := b[:min(len(b), 512<<10)]
	switch {
	case meta.IsHEIC(path):
		h, err := meta.ReadHEIF(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return n, nil, err
		}
		n.exif, n.profile = slices.Clone(h.Exif), h.Profile
	case bytes.HasPrefix(b, []byte("\x89PNG")):
		if n, err = pngNotes(b); err != nil {
			return n, nil, err
		}
		if n.exif = slices.Clone(n.exif); n.text {
			lost = append(lost, "Text inside the PNG is left out.")
		}
	case bytes.HasPrefix(b, []byte("\xff\xd8")):
		n = jpegNotes(b)
	case len(b) > 12 && string(b[:4]) == "RIFF":
		for _, c := range chunks(b) {
			switch c.kind {
			case "ICCP":
				n.profile = c.body
			case "EXIF":
				n.exif = slices.Clone(bytes.TrimPrefix(c.body, []byte("Exif\x00\x00")))
			case "XMP ":
				n.xmp = c.body
			case "ANIM":
				return n, nil, clip.Already("It is animated.")
			}
		}
	default:
		return n, nil, clip.Already("Only JPEG, HEIC, PNG and WebP photos can be compressed.")
	}
	if bytes.Contains(head, []byte("hdrgainmap")) || bytes.Contains(head, []byte("hdrgm:")) || bytes.Contains(head, []byte("tmap")) && meta.IsHEIC(path) {
		lost = append(lost, "HDR brightness is left out.")
	}
	if bytes.Contains(head, []byte("MotionPhoto=\"1\"")) || bytes.Contains(head, []byte("MicroVideo=\"1\"")) {
		lost = append(lost, "The moving part is left out.")
	}
	if len(lost) > 0 && !n.text { // it would promise what is not there any more
		n.xmp = nil
	}
	return n, lost, nil
}

func jpegNotes(b []byte) (n notes) {
	for at := 2; at+4 <= len(b) && b[at] == 0xFF; {
		if b[at+1] == 0xFF {
			at++
			continue
		}
		l := int(binary.BigEndian.Uint16(b[at+2:]))
		if b[at+1] == 0xDA || b[at+1] == 0xD9 || l < 2 || at+2+l > len(b) {
			break
		}
		body := b[at+4 : at+2+l]
		switch {
		case b[at+1] == 0xE1 && n.exif == nil && bytes.HasPrefix(body, []byte("Exif\x00\x00")):
			n.exif = slices.Clone(body[6:])
		case b[at+1] == 0xE1 && n.xmp == nil && bytes.HasPrefix(body, []byte(xmpName)):
			n.xmp = body[len(xmpName):]
		case b[at+1] == 0xE2 && len(body) > 14 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")): // in pieces, in order
			n.profile = append(n.profile, body[14:]...)
		}
		at += 2 + l
	}
	return n
}

const xmpName = "http://ns.adobe.com/xap/1.0/\x00"

// noted puts them in a JPEG that has only a picture.
func noted(b []byte, n notes) []byte {
	var out bytes.Buffer
	out.Write(b[:2])
	seg := func(mark byte, name string, body []byte) {
		if l := 2 + len(name) + len(body); len(body) > 0 && l <= 0xFFFF {
			out.Write([]byte{0xFF, mark, byte(l >> 8), byte(l)})
			io.WriteString(&out, name)
			out.Write(body)
		}
	}
	seg(0xE1, "Exif\x00\x00", n.exif)
	seg(0xE1, xmpName, n.xmp)
	const most = 65_000
	total := (len(n.profile) + most - 1) / most
	for k := 0; k < total && total < 256; k++ {
		seg(0xE2, "ICC_PROFILE\x00"+string([]byte{byte(k + 1), byte(total)}), n.profile[k*most:min(len(n.profile), (k+1)*most)])
	}
	out.Write(b[2:])
	return out.Bytes()
}

type chunk struct {
	kind string
	body []byte
}

// chunks reads the parts of a WebP.
func chunks(b []byte) (l []chunk) {
	for at := 12; at+8 <= len(b); {
		size := int(binary.LittleEndian.Uint32(b[at+4:]))
		if size < 0 || size > len(b)-at-8 {
			break
		}
		l = append(l, chunk{string(b[at : at+4]), b[at+8 : at+8+size]})
		at += 8 + size + size%2
	}
	return l
}
