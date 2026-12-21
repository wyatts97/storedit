package thumb

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"storedit/internal/clip"
)

// withChunk puts a chunk after the header of a PNG.
func withChunk(b []byte, kind string, body []byte) []byte {
	c := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	c = append(append(c, kind...), body...)
	c = binary.BigEndian.AppendUint32(c, crc32.ChecksumIEEE(c[4:]))
	return append(append(append([]byte{}, b[:33]...), c...), b[33:]...)
}

func TestLossless(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	m := New(t.TempDir(), ff)
	draw := func(p image.Image) []byte {
		var b bytes.Buffer
		(&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, p)
		return b.Bytes()
	}
	clear, solid, grey := image.NewNRGBA(image.Rect(0, 0, 301, 200)), image.NewNRGBA(image.Rect(0, 0, 301, 200)), image.NewGray(image.Rect(0, 0, 64, 64))
	for y := range 200 {
		for x := range 301 {
			clear.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), uint8(x * y), uint8(x + y)})
			solid.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), uint8(x * y), 255})
			if x < 64 && y < 64 {
				grey.SetGray(x, y, color.Gray{uint8(4 * x)})
			}
		}
	}
	profile := bytes.Repeat([]byte("Display P3 "), 50)
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write(profile)
	w.Close()
	tagged := withChunk(draw(solid), "iCCP", append([]byte("P3\x00\x00"), z.Bytes()...))
	try := func(b []byte) ([]byte, error) {
		p := filepath.Join(t.TempDir(), "a.png")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return m.Lossless(context.Background(), p)
	}
	for name, in := range map[string][]byte{"solid": draw(solid), "see-through": draw(clear), "grey": draw(grey), "with a profile": tagged, "see-through with notes": withChunk(draw(clear), "eXIf", []byte("MM\x00*\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00"))} {
		b, err := try(in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if name == "with a profile" && !bytes.Contains(b, profile) {
			t.Error("the colour profile is lost")
		}
		if name != "with a profile" && name != "see-through with notes" {
			continue
		}
		p := filepath.Join(t.TempDir(), "a.webp") // others must be able to read it too
		os.WriteFile(p, b, 0o600)
		if out, err := exec.Command(ff, "-v", "error", "-i", p, "-f", "null", "-").CombinedOutput(); err != nil || len(out) > 0 {
			t.Errorf("%s: ffmpeg cannot read it: %v %s", name, err, out)
		}
	}
	deep := image.NewNRGBA64(image.Rect(0, 0, 20, 20))
	for name, in := range map[string][]byte{"16 bits": draw(deep), "HDR": withChunk(draw(solid), "cICP", []byte{9, 16, 0, 1}), "animated": withChunk(draw(solid), "acTL", make([]byte, 8)),
		"text": withChunk(draw(solid), "tEXt", append([]byte("parameters\x00"), bytes.Repeat([]byte("a castle "), 40)...)), "gamma": withChunk(draw(solid), "gAMA", []byte{0, 0, 0xff, 0}), "nonsense": []byte("hello")} {
		if _, err := try(in); !errors.As(err, new(clip.Already)) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}
