package meta

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"
)

type rawTag struct {
	tag, kind uint16
	count     uint32
	value     uint32
}

// builder writes TIFF files piece by piece.
type builder struct {
	b  []byte
	bo order
}

func (t *builder) add(b []byte) uint32 {
	if len(t.b)%2 == 1 {
		t.b = append(t.b, 0)
	}
	at := len(t.b)
	t.b = append(t.b, b...)
	return uint32(at)
}

func (t *builder) text(tag uint16, s string) rawTag {
	return rawTag{tag, 2, uint32(len(s) + 1), t.add([]byte(s + "\x00"))}
}

func (t *builder) short(tag, v uint16) rawTag {
	b := t.bo.AppendUint16(t.bo.AppendUint16(nil, v), 0)
	return rawTag{tag, 3, 1, t.bo.Uint32(b)}
}

func (t *builder) folder(next uint32, l ...rawTag) uint32 {
	b := t.bo.AppendUint16(nil, uint16(len(l)))
	for _, e := range l {
		b = t.bo.AppendUint32(t.bo.AppendUint32(t.bo.AppendUint16(t.bo.AppendUint16(b, e.tag), e.kind), e.count), e.value)
	}
	return t.add(t.bo.AppendUint32(b, next))
}

func jpegOf(w, h int) []byte {
	m := image.NewGray(image.Rect(0, 0, w, h))
	m.SetGray(3, 3, color.Gray{200})
	var b bytes.Buffer
	jpeg.Encode(&b, m, nil)
	return b.Bytes()
}

// shots writes the folders about the shot and the place.
func (t *builder) shots() []rawTag {
	long := func(tag uint16, v uint32) rawTag { return rawTag{tag, 4, 1, v} }
	return []rawTag{t.text(0x010F, "Canon"), t.text(0x0110, "Canon EOS R5"), t.short(0x0112, 6),
		long(0x8769, t.folder(0, t.text(0x9003, "2024:05:06 07:08:09"), t.short(0x8827, 400), t.text(0x927C, "secret notes"))),
		long(0x8825, t.folder(0, rawTag{1, 2, 2, t.bo.Uint32([]byte("N\x00\x00\x00"))}))}
}

func start(bo order, magic string) *builder {
	return &builder{bo: bo, b: append([]byte(magic), make([]byte, 28)...)}
}

func TestRAW(t *testing.T) {
	small, middle, large := jpegOf(160, 120), jpegOf(1600, 1200), jpegOf(3000, 2000)
	sensor := append([]byte{0xFF, 0xD8, 0xFF, 0xC3, 0, 14, 14, 0x20, 0, 0x30, 0, 2, 1, 0x11, 0, 2}, make([]byte, 5000)...) // larger, but not a picture to look at
	long := func(tag uint16, v int) rawTag { return rawTag{tag, 4, 1, uint32(v)} }
	strip := func(b *builder, p []byte, kind uint16) []rawTag {
		return []rawTag{b.short(0x0103, kind), long(0x0111, int(b.add(p))), long(0x0117, len(p))}
	}
	finish := func(b *builder, first uint32) []byte { b.bo.PutUint32(b.b[4:], first); return b.b }
	le, be := binary.LittleEndian, binary.BigEndian

	files := map[string][]byte{}
	// Canon: the first folder has the large one, the second a small one, the last the sensor's.
	b := start(le, "II*\x00")
	last := b.folder(0, strip(b, sensor, 6)...)
	next := b.folder(last, long(0x0201, int(b.add(small))), long(0x0202, len(small)))
	files["a.CR2"] = finish(b, b.folder(next, append(strip(b, large, 6), b.shots()...)...))
	// Nikon, Sony, Adobe: in folders inside the first.
	b = start(be, "MM\x00*")
	subs := be.AppendUint32(be.AppendUint32(nil, b.folder(0, long(0x0201, int(b.add(large))), long(0x0202, len(large)))), b.folder(0, strip(b, sensor, 7)...))
	files["a.nef"] = finish(b, b.folder(0, append(b.shots(), rawTag{0x014A, 4, 2, b.add(subs)})...))
	b = start(le, "II*\x00")
	inner := b.folder(0, strip(b, large, 7)...)
	files["a.dng"] = finish(b, b.folder(0, append(b.shots(), long(0x014A, int(inner)), rawTag{0xC612, 1, 4, 0x0401})...))
	// Panasonic has a field of its own.
	b = start(le, "IIU\x00")
	files["a.rw2"] = finish(b, b.folder(0, append(b.shots(), rawTag{0x002E, 7, uint32(len(large)), b.add(large)})...))
	// Olympus hides it, and only the small one is in a folder.
	b = start(le, "IIRO")
	b.add(large)
	files["a.orf"] = finish(b, b.folder(0, append(b.shots(), long(0x0201, int(b.add(small))), long(0x0202, len(small)))...))
	// Fuji: the JPEG says everything itself.
	b = start(le, "II*\x00")
	exif := finish(b, b.folder(0, b.shots()...))
	seg := append([]byte{0xFF, 0xE1, byte((len(exif) + 8) >> 8), byte(len(exif) + 8)}, "Exif\x00\x00"...)
	own := append(append(append([]byte{0xFF, 0xD8}, seg...), exif...), large[2:]...)
	raf := append([]byte("FUJIFILMCCD-RAW 0201"), make([]byte, 128)...)
	be.PutUint32(raf[84:], uint32(len(raf)))
	be.PutUint32(raf[88:], uint32(len(own)))
	files["a.raf"] = append(append(raf, own...), sensor...)
	// Canon's newer kind.
	box := func(kind string, parts ...[]byte) []byte {
		body := bytes.Join(parts, nil)
		return append(append(be.AppendUint32(nil, uint32(8+len(body))), kind...), body...)
	}
	notes := func(f func(b *builder) uint32) []byte { b := start(le, "II*\x00"); return finish(b, f(b)) }
	cr3 := func(at int) []byte {
		track := func(off, n int) []byte {
			return box("trak", box("mdia", box("minf", box("stbl",
				box("stsz", make([]byte, 4), be.AppendUint32(nil, uint32(n)), be.AppendUint32(nil, 1)),
				box("co64", make([]byte, 4), be.AppendUint32(nil, 1), be.AppendUint64(nil, uint64(off)))))))
		}
		return append(box("ftyp", []byte("crx \x00\x00\x00\x01crx isom")), box("moov",
			box("uuid", []byte("\x85\xc0\xb6\x87\x82\x0f\x11\xe0\x81\x11\xf4\xce\x46\x2b\x6a\x48"),
				box("CMT1", notes(func(b *builder) uint32 { return b.folder(0, b.shots()[:3]...) })),
				box("CMT2", notes(func(b *builder) uint32 { return b.folder(0, b.text(0x9003, "2024:05:06 07:08:09")) }))),
			track(at, len(large)), track(at+len(large), len(sensor)))...)
	}
	files["a.cr3"] = append(cr3(len(cr3(0))+8), box("mdat", large, sensor)...)

	for name, b := range files {
		x, err := ReadRAW(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if c, err := jpeg.DecodeConfig(bytes.NewReader(b[x.At:][:x.Size])); err != nil || c.Width != 3000 {
			t.Errorf("%s: the picture is %d wide, %v", name, c.Width, err)
		}
		in, err := Read(bytes.NewReader(b), int64(len(b)), name)
		if err != nil || in.Width != 2000 || in.Height != 3000 || in.Orientation != 6 || in.Camera != "Canon EOS R5" || !in.Taken.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) {
			t.Errorf("%s: %+v, %v", name, in, err)
		}
		if name == "a.raf" {
			continue
		}
		var again Info
		if readEXIF(x.Exif, &again); again.Camera != in.Camera || !again.Taken.Equal(in.Taken) || bytes.Contains(x.Exif, []byte("secret")) {
			t.Errorf("%s: its notes became %+v", name, again)
		}
		if KindOf(name) != Photo || !Foreign(name) || RAWType(name) == "" {
			t.Errorf("%s is not taken for a photo", name)
		}
		for n := 0; n < len(b); n += 1 + n/3 { // cut short anywhere, it may not be read but must not crash
			ReadRAW(bytes.NewReader(b[:n]), int64(n))
		}
	}
	// A DNG with nothing but pieces has no picture to show, and turned ones are not turned again.
	b = start(le, "II*\x00")
	b.add(middle)
	if x, err := ReadRAW(bytes.NewReader(finish(b, b.folder(0, rawTag{0xC612, 1, 4, 0x0401}))), int64(len(b.b))); err == nil {
		t.Errorf("a piece was taken for the photo: %+v", x)
	}
	b = start(le, "II*\x00")
	tall := jpegOf(1200, 1600)
	if x, err := ReadRAW(bytes.NewReader(finish(b, b.folder(0, append(strip(b, tall, 6), b.shots()...)...))), int64(len(b.b))); err != nil || x.Orientation != 1 || x.Height != 1600 {
		t.Errorf("turned twice: %+v, %v", x.Info, err)
	}
	loop := start(le, "II*\x00")
	at := loop.folder(32, long(0x014A, 32))
	if _, err := ReadRAW(bytes.NewReader(finish(loop, at)), int64(len(loop.b))); err == nil {
		t.Error("a loop has a picture")
	}
}

// The two numbers that iPhones give for how bright a photo gets.
func TestAppleNumbers(t *testing.T) {
	be := binary.BigEndian
	b := []byte("something before it Apple iOS\x00\x00\x01MM\x00\x02")
	for i, tag := range []uint16{33, 48} {
		b = be.AppendUint32(be.AppendUint32(be.AppendUint16(be.AppendUint16(b, tag), 10), 1), uint32(16+24+8*i))
	}
	for _, v := range []int32{101, 100, -5, 1000} {
		b = be.AppendUint32(b, uint32(v))
	}
	if x, y, ok := appleNumbers(b); !ok || x != 1.01 || y != -0.005 {
		t.Errorf("got %v, %v, %v", x, y, ok)
	}
	if _, _, ok := appleNumbers(b[:40]); ok {
		t.Error("half of them was enough")
	}
}
