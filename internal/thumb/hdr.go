package thumb

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"storedit/internal/edit"
	"storedit/internal/meta"
)

// iPhones and others put a second, small picture in a HEIC photo, which says where it
// is brighter than white. The JPEGs made of such a photo get it too, in the form that
// browsers know: the usual JPEG first, for every screen, and the other one behind it.
// Google calls that Ultra HDR. It is said twice, as Google did first and as ISO 21496-1 does.

// bright adds the second picture to a JPEG that shows the photo s, w by h, edits and
// all. fw and fh are the size of the original. It says no if there is none.
func bright(s Source, picture []byte, n notes, fw, fh, w, h int) ([]byte, bool) {
	f, err := os.Open(s.Path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false
	}
	g, err := meta.ReadGain(f, fi.Size())
	if g == nil && err == nil {
		return nil, false
	}
	var m *image.RGBA
	if err == nil {
		m, err = decodeGain(g)
	}
	if err != nil { // the photo is fine without
		log.Printf("HDR of %s: %v", filepath.Base(s.Path), err)
		return nil, false
	}
	if g.Headroom > 0 {
		apple(g, m)
	}
	h2, err := meta.ReadHEIF(f, fi.Size())
	if err != nil {
		return nil, false
	}
	_, _, orient := h2.Shown()
	// As many pixels as it has for the part that is shown, and no more than the photo.
	cw, ch := s.Recipe.Size(fw, fh)
	k := min(1, float64(max(g.Width, g.Height))/float64(max(fw, fh))*float64(max(cw, ch))/float64(max(w, h)))
	m = edit.Render(m, orient, fw, fh, s.Recipe.Shape(), max(1, int(float64(w)*k)), max(1, int(float64(h)*k)))
	var small image.Image = m
	if !g.Colour {
		grey := image.NewGray(m.Rect)
		for i := range grey.Pix {
			grey.Pix[i] = m.Pix[4*i]
		}
		small = grey
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, small, &jpeg.Options{Quality: 85}); err != nil {
		return nil, false
	}
	return together(picture, n, b.Bytes(), g), true
}

// decodeGain has ffmpeg draw the pieces, and puts them in their places.
func decodeGain(g *meta.Gain) (*image.RGBA, error) {
	if heicFFmpeg == "" {
		return nil, errors.New("ffmpeg is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	look := "null"
	if g.Range > 0 {
		look = "setparams=range=" + []string{"tv", "pc"}[g.Range-1]
	}
	cmd := exec.CommandContext(ctx, heicFFmpeg, "-v", "error", "-nostdin", "-f", "hevc", "-i", "pipe:0", "-vf", look, "-fps_mode", "passthrough",
		"-pix_fmt", "rgba", "-c:v", "pam", "-f", "image2pipe", "pipe:1")
	var out, errb bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(g.HEVC), &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, bytes.TrimSpace(errb.Bytes()))
	}
	m, r := image.NewRGBA(image.Rect(0, 0, g.Width, g.Height)), bufio.NewReader(&out)
	for n := 0; n%g.Across*g.TileW < g.Width && n/g.Across*g.TileH < g.Height; n++ {
		t, err := readPAM(r)
		if err != nil {
			return nil, err
		}
		x, y := n%g.Across*g.TileW, n/g.Across*g.TileH
		draw.Draw(m, image.Rect(x, y, x+g.TileW, y+g.TileH), t, image.Point{}, draw.Src)
		if n%g.Across == g.Across-1 && (n/g.Across+1)*g.TileH >= g.Height {
			break
		}
	}
	return m, nil
}

// apple turns Apple's kind of gain into the standard one. Apple's numbers are how
// much brighter, stored as video is, and the standard's are log2 of that.
func apple(g *meta.Gain, m *image.RGBA) {
	top := math.Log2(g.Headroom)
	var table [256]byte
	for i := range table {
		v := float64(i) / 255
		if v < 0.081 {
			v /= 4.5
		} else {
			v = math.Pow((v+0.099)/1.099, 1/0.45)
		}
		table[i] = byte(math.Round(255 * math.Log2(1+(g.Headroom-1)*v) / top))
	}
	for i := range m.Pix {
		if i%4 != 3 {
			m.Pix[i] = table[m.Pix[i]]
		}
	}
	for c := range 3 {
		g.Min[c], g.Max[c], g.Gamma[c], g.Base[c], g.Alt[c] = 0, top, 1, 0, 0
	}
	g.From, g.To = 0, top
}

const isoName = "urn:iso:std:iso:ts:21496:-1\x00"

func segment(mark byte, name string, body []byte) []byte {
	l := 2 + len(name) + len(body)
	return append(append([]byte{0xFF, mark, byte(l >> 8), byte(l)}, name...), body...)
}

// together writes both pictures as one file.
func together(picture []byte, n notes, gain []byte, g *meta.Gain) []byte {
	channels := 1
	if g.Colour {
		channels = 3
	}
	list := func(name string, v [3]float64) string {
		if channels == 1 {
			return fmt.Sprintf(` hdrgm:%s="%.6f"`, name, v[0])
		}
		return ""
	}
	inside := ""
	at := ` hdrgm:Version="1.0"`
	for _, x := range []struct {
		name string
		v    [3]float64
	}{{"GainMapMin", g.Min}, {"GainMapMax", g.Max}, {"Gamma", g.Gamma}, {"OffsetSDR", g.Base}, {"OffsetHDR", g.Alt}} {
		at += list(x.name, x.v)
		if channels == 3 {
			inside += fmt.Sprintf("<hdrgm:%s><rdf:Seq><rdf:li>%.6f</rdf:li><rdf:li>%.6f</rdf:li><rdf:li>%.6f</rdf:li></rdf:Seq></hdrgm:%[1]s>", x.name, x.v[0], x.v[1], x.v[2])
		}
	}
	at += fmt.Sprintf(` hdrgm:HDRCapacityMin="%.6f" hdrgm:HDRCapacityMax="%.6f" hdrgm:BaseRenditionIsHDR="False"`, g.From, g.To)

	// ISO 21496-1. The two versions come first, then that the colours are the photo's.
	iso := []byte{0, 0, 0, 0, 0x40}
	if g.Colour {
		iso[4] |= 0x80
	}
	be := binary.BigEndian
	const under = 1_000_000
	number := func(v float64) {
		iso = be.AppendUint32(be.AppendUint32(iso, uint32(int32(math.Round(v*under)))), under)
	}
	number(g.From)
	number(g.To)
	for c := range channels {
		for _, v := range []float64{g.Min[c], g.Max[c], g.Gamma[c], g.Base[c], g.Alt[c]} {
			number(v)
		}
	}
	var second bytes.Buffer
	second.Write(gain[:2])
	second.Write(segment(0xE1, xmpName, packet(at, inside)))
	second.Write(segment(0xE2, isoName, iso))
	second.Write(gain[2:])

	n.xmp = packet(` hdrgm:Version="1.0"`, fmt.Sprintf(`<Container:Directory><rdf:Seq>`+
		`<rdf:li rdf:parseType="Resource"><Container:Item Item:Semantic="Primary" Item:Mime="image/jpeg"/></rdf:li>`+
		`<rdf:li rdf:parseType="Resource"><Container:Item Item:Semantic="GainMap" Item:Mime="image/jpeg" Item:Length="%d"/></rdf:li>`+
		`</rdf:Seq></Container:Directory>`, second.Len()))
	first := noted(picture, n)
	head := len(first) - len(picture) + 2
	mark := segment(0xE2, isoName, []byte{0, 0, 0, 0})

	// The list of pictures in the file, a small TIFF. Places count from its start.
	const size = 8 + 2 + 3*12 + 4 + 2*16
	whole := len(first) + len(mark) + 8 + size
	mpf := be.AppendUint32([]byte("MM\x00*"), 8)
	mpf = be.AppendUint16(mpf, 3)
	entry := func(tag, kind uint16, count, v uint32) {
		mpf = be.AppendUint32(be.AppendUint32(be.AppendUint16(be.AppendUint16(mpf, tag), kind), count), v)
	}
	entry(0xB000, 7, 4, be.Uint32([]byte("0100")))
	entry(0xB001, 4, 1, 2)
	entry(0xB002, 7, 32, size-32)
	mpf = be.AppendUint32(mpf, 0)
	for _, v := range [][3]int{{0x030000, whole, 0}, {0, second.Len(), whole - (head + len(mark) + 8)}} {
		for _, v := range v {
			mpf = be.AppendUint32(mpf, uint32(v))
		}
		mpf = be.AppendUint32(mpf, 0)
	}
	var out bytes.Buffer
	for _, b := range [][]byte{first[:head], mark, segment(0xE2, "MPF\x00", mpf), first[head:], second.Bytes()} {
		out.Write(b)
	}
	return out.Bytes()
}

// packet is a note in XMP.
func packet(at, inside string) []byte {
	var b strings.Builder
	b.WriteString(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about=""` +
		` xmlns:hdrgm="http://ns.adobe.com/hdr-gain-map/1.0/" xmlns:Container="http://ns.google.com/photos/1.0/container/" xmlns:Item="http://ns.google.com/photos/1.0/container/item/"`)
	b.WriteString(at + ">" + inside + `</rdf:Description></rdf:RDF></x:xmpmeta>`)
	return []byte(b.String())
}
