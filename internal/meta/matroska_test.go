package meta

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"
	"time"
)

// el writes one Matroska element.
func el(id uint32, body ...[]byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, id)
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	all := bytes.Join(body, nil)
	return append(binary.BigEndian.AppendUint64(b, 1<<56|uint64(len(all))), all...)
}

func num(v uint64) []byte   { return binary.BigEndian.AppendUint64(nil, v) }
func dec(v float64) []byte  { return binary.BigEndian.AppendUint64(nil, math.Float64bits(v)) }
func dec4(v float32) []byte { return binary.BigEndian.AppendUint32(nil, math.Float32bits(v)) }

var (
	mkDuration = el(0x4489, dec(90_500))
	mkStart    = append(el(mkHead, el(0x4282, []byte("webm"))), 0x18, 0x53, 0x80, 0x67, 0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF) // a segment of unknown size
)

func video(more ...[]byte) []byte {
	return el(0xAE, el(0x83, []byte{1}), el(0xE0, append([][]byte{el(0xB0, []byte{7, 128}), el(0xBA, []byte{4, 56})}, more...)...))
}

// film is a file of 1920 × 1080, with its sound first. late puts what matters behind the pictures.
func film(duration []byte, late bool) []byte {
	info := el(mkInfo, el(0x2AD7B1, num(1e6)), duration)
	tracks := el(mkTracks, el(0xAE, el(0x83, []byte{2})), video())
	cluster := el(mkCluster, make([]byte, 5000))
	if !late {
		return bytes.Join([][]byte{mkStart, el(0xEC, make([]byte, 100)), info, tracks, cluster}, nil)
	}
	list := func(a, b int) []byte {
		return el(mkSeeks, el(0x4DBB, el(0x53AB, []byte{0x15, 0x49, 0xA9, 0x66}), el(0x53AC, num(uint64(a)))),
			el(0x4DBB, el(0x53AB, []byte{0x16, 0x54, 0xAE, 0x6B}), el(0x53AC, num(uint64(b)))))
	}
	at := len(list(0, 0)) + len(cluster)
	return bytes.Join([][]byte{mkStart, list(at, at+len(info)), cluster, info, tracks}, nil)
}

func TestMatroska(t *testing.T) {
	for name, c := range map[string]struct {
		b    []byte
		w, h int
		d    time.Duration
	}{
		"usual":           {film(mkDuration, false), 1920, 1080, 90500 * time.Millisecond},
		"at the end":      {film(mkDuration, true), 1920, 1080, 90500 * time.Millisecond},
		"short number":    {film(el(0x4489, dec4(2000)), false), 1920, 1080, 2 * time.Second},
		"no length":       {film(nil, false), 1920, 1080, 0},
		"not a number":    {film(el(0x4489, dec(math.NaN())), false), 1920, 1080, 0},
		"negative":        {film(el(0x4489, dec(-5)), false), 1920, 1080, 0},
		"far too long":    {film(el(0x4489, dec(1e300)), false), 1920, 1080, 0},
		"odd length size": {film(el(0x4489, []byte{1, 2}), false), 1920, 1080, 0},
	} {
		in, err := Read(bytes.NewReader(c.b), int64(len(c.b)), "a.mkv")
		if err != nil || in.Width != c.w || in.Height != c.h || in.Duration != c.d {
			t.Errorf("%s: %+v, %v", name, in, err)
		}
	}
	for name, c := range map[string]struct {
		more [][]byte
		w, h int
	}{
		"shown wider":  {[][]byte{el(0x54B0, num(2560)), el(0x54BA, num(1080))}, 2560, 1080},
		"as a shape":   {[][]byte{el(0x54B0, num(4)), el(0x54BA, num(3)), el(0x54B2, num(3))}, 1440, 1080},
		"unknown unit": {[][]byte{el(0x54B0, num(4)), el(0x54BA, num(3)), el(0x54B2, num(4))}, 1920, 1080},
		"cropped":      {[][]byte{el(0x54BB, num(140)), el(0x54AA, num(140))}, 1920, 800},
		"on its side":  {[][]byte{el(0x7670, el(0x7675, dec4(-90)))}, 1080, 1920},
		"upside down":  {[][]byte{el(0x7670, el(0x7675, dec4(180)))}, 1920, 1080},
	} {
		if w, h := frame(video(c.more...)); w != c.w || h != c.h {
			t.Errorf("%s: %d × %d", name, w, h)
		}
	}
}

// counted says how much was read of a file.
type counted struct {
	io.ReadSeeker
	n int
}

func (c *counted) Read(b []byte) (int, error) {
	n, err := c.ReadSeeker.Read(b)
	c.n += n
	return n, err
}

func TestMatroskaDamage(t *testing.T) {
	whole := film(mkDuration, false)
	end := bytes.Index(whole, []byte{0x1F, 0x43, 0xB6, 0x75})
	for n := range end { // cut off anywhere before its tracks are complete
		if in, err := Read(bytes.NewReader(whole[:n]), int64(n), "a.webm"); err == nil {
			t.Fatalf("cut off at %d gave %+v", n, in)
		}
	}
	for at := range end { // no single byte may make it go wrong
		for _, x := range []byte{0x00, 0x01, 0x7F, 0xFF} {
			b := bytes.Clone(whole)
			b[at] = x
			if in, _ := Read(bytes.NewReader(b), int64(len(b)), "a.mkv"); in.Duration < 0 || in.Width < 0 || in.Height < 0 {
				t.Fatalf("%x at %d gave %+v", x, at, in)
			}
		}
	}
	// A size that is a lie is not believed, and the pictures are not read.
	lie := bytes.Join([][]byte{mkStart, {0x16, 0x54, 0xAE, 0x6B, 0x01, 0, 0, 0xFF, 0, 0, 0, 0}, make([]byte, 100)}, nil)
	if _, err := Read(bytes.NewReader(lie), int64(len(lie)), "a.mkv"); err == nil {
		t.Fatal("tracks of a terabyte were read")
	}
	c := &counted{ReadSeeker: bytes.NewReader(film(mkDuration, true))}
	if _, err := Read(c, int64(len(film(mkDuration, true))), "a.mkv"); err != nil || c.n > 1000 {
		t.Fatalf("read %d bytes, %v", c.n, err)
	}
}
