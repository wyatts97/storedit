package meta

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"

	"storedit/internal/heiftest"
)

// withXMP puts XML into a JPEG, after its first bytes.
func withXMP(jpg []byte, xmp string) []byte {
	b := append([]byte("http://ns.adobe.com/xap/1.0/\x00"), xmp...)
	out := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(b)+2))
	return append(append(out, b...), jpg[2:]...)
}

func TestMotion(t *testing.T) {
	jpg := photo(t, binary.LittleEndian, 1, 0)
	video := append(append(box("ftyp", []byte("mp42")), box("moov", make([]byte, 40))...), box("mdat", make([]byte, 3000))...)
	list := func(items string) string { return "<x:xmpmeta><rdf:Seq>" + items + "</rdf:Seq></x:xmpmeta>" }
	const first = `<Container:Item Item:Mime="image/jpeg" Item:Semantic="Primary" Item:Length="0" Item:Padding="0"/>`
	item := func(kind string, n int) string {
		return fmt.Sprintf(`<Container:Item Item:Semantic="%s" Item:Mime="x/y" Item:Length="%d"/>`, kind, n)
	}

	// Samsung lists what it added at the very end, counted back from that list.
	le := binary.LittleEndian
	named := func(kind uint16, name string, data []byte) []byte {
		b := le.AppendUint32(le.AppendUint16([]byte{0, 0}, kind), uint32(len(name)))
		return append(append(b, name...), data...)
	}
	other, film := named(0x0A01, "Image_UTC_Data", []byte("1700000000000")), named(0x0A30, "MotionPhoto_Data", video)
	dir := le.AppendUint32(le.AppendUint32([]byte("SEFH"), 106), 2)
	dir = le.AppendUint32(le.AppendUint32(le.AppendUint16(append(dir, 0, 0), 0x0A01), uint32(len(other)+len(film))), uint32(len(other)))
	dir = le.AppendUint32(le.AppendUint32(le.AppendUint16(append(dir, 0, 0), 0x0A30), uint32(len(film))), uint32(len(film)))
	tail := append(append([]byte{}, other...), film...)
	tail = append(le.AppendUint32(append(tail, dir...), uint32(len(dir))), "SEFT"...)

	heic := heiftest.Header(heiftest.Picture{W: 64, H: 48})
	join := func(l ...[]byte) []byte { return bytes.Join(l, nil) }
	for name, x := range map[string]struct {
		b    []byte
		file string
		want int // how far from the end it begins, or 0
	}{
		"list":            {join(withXMP(jpg, list(first+item("MotionPhoto", len(video)))), video), "a.jpg", len(video)},
		"more behind it":  {join(withXMP(jpg, list(first+item("MotionPhoto", len(video))+item("Other", 50))), video, make([]byte, 50)), "a.JPG", len(video) + 50},
		"gain map first":  {join(withXMP(jpg, list(first+item("GainMap", 70)+item("MotionPhoto", len(video)))), make([]byte, 70), video), "a.jpeg", len(video)},
		"older":           {join(withXMP(jpg, fmt.Sprintf(`<rdf:Description GCamera:MicroVideo="1" GCamera:MicroVideoOffset="%d"/>`, len(video))), video), "MVIMG_1.jpg", len(video)},
		"samsung":         {join(jpg, tail), "a.jpg", len(tail) - len(other) - 24},
		"samsung heic":    {join(heic, tail), "a.heic", len(tail) - len(other) - 24},
		"heic":            {join(heic, box("mpvd", video)), "a.heic", len(video)},
		"plain":           {jpg, "a.jpg", 0},
		"plain heic":      {heic, "a.heic", 0},
		"video cut off":   {withXMP(jpg, list(first+item("MotionPhoto", len(video)))), "a.jpg", 0},
		"too long":        {join(withXMP(jpg, list(first+item("MotionPhoto", 999999999))), video), "a.jpg", 0},
		"not a video":     {join(withXMP(jpg, list(first+item("MotionPhoto", 3000))), make([]byte, 3000)), "a.jpg", 0},
		"only a gain map": {join(withXMP(jpg, list(first+item("GainMap", len(video)))), video), "a.jpg", 0},
	} {
		at, n := Motion(bytes.NewReader(x.b), int64(len(x.b)), x.file)
		if x.want == 0 {
			if n != 0 {
				t.Errorf("%s: found one at %d, %d long", name, at, n)
			}
			continue
		}
		if int(at) != len(x.b)-x.want || int(n) != len(video) {
			t.Errorf("%s: at %d, %d long, want at %d, %d long", name, at, n, len(x.b)-x.want, len(video))
		}
	}
}

// notes is the EXIF of an iPhone's photo with an identifier among its own notes.
func notes(id string) []byte {
	be := binary.BigEndian
	m := append([]byte("Apple iOS\x00\x00\x01MM"), 0, 1)
	m = be.AppendUint32(be.AppendUint32(be.AppendUint16(be.AppendUint16(m, 0x0011), 2), uint32(len(id)+1)), 32)
	m = append(append(append(m, 0, 0, 0, 0), id...), 0)
	b := be.AppendUint16(be.AppendUint32([]byte("MM\x00*"), 8), 1)
	b = be.AppendUint32(be.AppendUint32(be.AppendUint16(be.AppendUint16(b, 0x927C), 7), uint32(len(m))), 26)
	return append(append(b, 0, 0, 0, 0), m...)
}

func TestLive(t *testing.T) {
	const id = "8A3C1B52-0E0B-4B6C-9C0E-1F2A3B4C5D6E"
	var in Info
	readEXIF(notes(id), &in)
	if in.Live != id {
		t.Errorf("read %q from a photo", in.Live)
	}
	for n := range len(notes(id)) { // cut off anywhere
		readEXIF(notes(id)[:n], &Info{})
	}
	b := phoneVideo(false, "com.apple.quicktime.content.identifier", id)
	if in, err := Read(bytes.NewReader(b), int64(len(b)), "a.mov"); err != nil || in.Live != id {
		t.Errorf("read %q from a video, %v", in.Live, err)
	}
}

func FuzzMotion(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x30http://ns.adobe.com/xap/1.0/\x00MicroVideoOffset=\"9\""), "a.jpg")
	f.Add(box("mpvd", box("ftyp", nil)), "a.heic")
	f.Add([]byte("SEFH\x01\x00\x00\x00\x01\x00\x00\x00\x00\x00\x30\x0a\x01\x00\x00\x00\x01\x00\x00\x00\x18\x00\x00\x00SEFT"), "a.jpg")
	f.Fuzz(func(t *testing.T, b []byte, name string) {
		if at, n := Motion(bytes.NewReader(b), int64(len(b)), name); at < 0 || n < 0 || at+n > int64(len(b)) {
			t.Errorf("a video at %d, %d long, in %d bytes", at, n, len(b))
		}
	})
}
