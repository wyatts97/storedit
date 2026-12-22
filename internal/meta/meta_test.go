package meta

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"testing"
	"time"
)

// photo builds a JPEG with an EXIF block, padded so the frame header lies beyond the first read.
func photo(t *testing.T, bo binary.AppendByteOrder, orient uint16, pad int) []byte {
	t.Helper()
	var j bytes.Buffer
	if err := jpeg.Encode(&j, image.NewGray(image.Rect(0, 0, 64, 32)), nil); err != nil {
		t.Fatal(err)
	}
	b := []byte("II*\x00")
	if bo == binary.AppendByteOrder(binary.BigEndian) {
		b = []byte("MM\x00*")
	}
	entry := func(tag, typ uint16, n, v uint32) {
		b = bo.AppendUint32(bo.AppendUint32(bo.AppendUint16(bo.AppendUint16(b, tag), typ), n), v)
	}
	b = bo.AppendUint16(bo.AppendUint32(b, 8), 2)
	v := uint32(orient)
	if b[0] == 'M' {
		v <<= 16 // a short sits in the first two bytes of the value
	}
	entry(0x0112, 3, 1, v)
	entry(0x8769, 4, 1, 38)
	b = bo.AppendUint16(bo.AppendUint32(b, 0), 1)
	entry(0x9003, 2, 20, 56)
	b = append(bo.AppendUint32(b, 0), "2024:02:29 23:59:58\x00"...)
	b = append(b, make([]byte, pad)...)
	out := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(b)+8))
	out = append(append(out, "Exif\x00\x00"...), b...)
	return append(out, j.Bytes()[2:]...)
}

func TestJPEG(t *testing.T) {
	for _, bo := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, pad := range []int{0, 11_900, 12_200, 60_000} {
			b := photo(t, bo, 6, pad)
			in, err := Read(bytes.NewReader(b), int64(len(b)), "X.JPG")
			want := time.Date(2024, 2, 29, 23, 59, 58, 0, time.UTC)
			if err != nil || in.Width != 32 || in.Height != 64 || in.Orientation != 6 || !in.Taken.Equal(want) {
				t.Errorf("%v pad %d: %+v, %v", bo, pad, in, err)
			}
		}
	}
}

func box(kind string, body []byte) []byte {
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(body)+8)), kind...), body...)
}

func TestMP4WithIndexAtTheEnd(t *testing.T) {
	be := binary.BigEndian
	mvhd := make([]byte, 100)
	be.PutUint32(mvhd[4:], uint32(2082844800+1_700_000_000))
	be.PutUint32(mvhd[12:], 600)
	be.PutUint32(mvhd[16:], 600*90)
	tkhd := make([]byte, 84) // turned a quarter: a = 0
	be.PutUint32(tkhd[76:], 1920<<16)
	be.PutUint32(tkhd[80:], 1080<<16)
	b := append(box("ftyp", []byte("isom")), box("mdat", make([]byte, 5000))...)
	b = append(b, box("moov", append(box("mvhd", mvhd), box("trak", box("tkhd", tkhd))...))...)
	in, err := Read(bytes.NewReader(b), int64(len(b)), "a.mov")
	if err != nil || in.Width != 1080 || in.Height != 1920 || in.Duration != 90*time.Second || in.Taken.Unix() != 1_700_000_000 {
		t.Fatalf("%+v, %v", in, err)
	}
}

// Headers come from files we did not make, so no input may crash the scan.
func FuzzRead(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00II*\x00\x08\x00\x00\x00"), true)
	f.Add(box("moov", box("trak", box("tkhd", make([]byte, 84)))), false)
	f.Add(film(mkDuration, false), false)
	f.Fuzz(func(t *testing.T, b []byte, jpg bool) {
		name := "a.mp4"
		if jpg {
			name = "a.jpg"
		}
		Read(bytes.NewReader(b), int64(len(b)), name)
		Read(bytes.NewReader(b), int64(len(b)), "a.mkv")
	})
}

// shot is the EXIF of a photo that names its camera and the time.
func shot(bo binary.AppendByteOrder, maker, model string) []byte {
	b := []byte("II*\x00")
	if bo == binary.AppendByteOrder(binary.BigEndian) {
		b = []byte("MM\x00*")
	}
	b = bo.AppendUint16(bo.AppendUint32(b, 8), 3)
	var after []byte
	const end = 8 + 2 + 3*12 + 4
	for _, e := range []struct {
		tag uint16
		s   string
	}{{0x010F, maker}, {0x0110, model}, {0x0132, "2024:02:29 23:59:58"}} {
		s := e.s + "\x00"
		b = bo.AppendUint32(bo.AppendUint16(bo.AppendUint16(b, e.tag), 2), uint32(len(s)))
		if len(s) <= 4 {
			b = append(b, (s + "\x00\x00\x00")[:4]...)
			continue
		}
		b = bo.AppendUint32(b, uint32(end+len(after)))
		after = append(after, s...)
	}
	return append(append(b, 0, 0, 0, 0), after...)
}

func TestCamera(t *testing.T) {
	for _, x := range [][3]string{
		{"Apple", "iPhone 14 Pro", "iPhone 14 Pro"}, {"Canon", "Canon EOS R5", "Canon EOS R5"}, {"NIKON CORPORATION", "NIKON Z 6", "NIKON Z 6"},
		{"SONY", "ILCE-7M3", "SONY ILCE-7M3"}, {"LG", "X1", "LG X1"}, {"", "Pixel 8", "Pixel 8"}, {"Apple", "", ""}, {"Sony ", " A\x00junk", "Sony A"},
	} {
		for _, bo := range []binary.AppendByteOrder{binary.LittleEndian, binary.BigEndian} {
			exif := shot(bo, x[0], x[1])
			jpg := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(exif)+8))
			jpg = append(append(append(jpg, "Exif\x00\x00"...), exif...), 0xFF, 0xC0, 0, 9, 8, 0, 4, 0, 8, 1, 0)
			body := append([]byte("VP8X\x03\x00\x00\x00abc\x00EXIF"), binary.LittleEndian.AppendUint32(nil, uint32(len(exif)))...)
			webp := append(append([]byte("RIFF....WEBP"), body...), exif...)
			for name, b := range map[string][]byte{"a.JPG": jpg, "a.webp": webp} {
				camera, taken := Shot(bytes.NewReader(b), int64(len(b)), name)
				if camera != x[2] || taken.Format("2006-01-02 15:04:05") != "2024-02-29 23:59:58" {
					t.Errorf("%s by %q %q: %q at %v", name, x[0], x[1], camera, taken)
				}
			}
			for n := range exif { // cut short, it must not fail
				readEXIF(exif[:n], &Info{})
			}
		}
	}
}
