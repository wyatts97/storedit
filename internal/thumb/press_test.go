package thumb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"storedit/internal/clip"
	"storedit/internal/heiftest"
	"storedit/internal/meta"
)

// TestPress compresses every kind of photo to both formats, and reads the date
// and the colour profile back.
func TestPress(t *testing.T) {
	m, dir := heicMaker(t)
	const w, h = 640, 480
	draw := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			draw.SetNRGBA(x, y, color.NRGBA{uint8(x / 3), uint8(y / 2), uint8((x ^ y) / 4), 255})
		}
	}
	clear := image.NewNRGBA(draw.Rect)
	copy(clear.Pix, draw.Pix)
	clear.SetNRGBA(0, 0, color.NRGBA{})
	profile := strings.Repeat("Display P3 ", 8000) // more than one piece of a JPEG holds
	made, err := heiftest.Make(m.FFmpeg, dir, heiftest.Picture{W: w, H: h, Turn: 1, Taken: "2024:05:06 07:08:09", Colour: profile})
	if err != nil {
		t.Fatal(err)
	}
	hf, err := meta.ReadHEIF(bytes.NewReader(made), int64(len(made)))
	if err != nil || string(hf.Profile) != profile {
		t.Fatalf("the profile of a HEIC was not read: %v", err)
	}
	var j, p, see, moving bytes.Buffer
	jpeg.Encode(&j, draw, &jpeg.Options{Quality: 98})
	png.Encode(&p, draw)
	png.Encode(&see, clear)
	gif.Encode(&moving, draw, nil)
	n := notes{profile: []byte(profile), exif: hf.Exif, xmp: []byte("<x>5 stars</x>")}
	web, err := m.write(context.Background(), under(draw), "webp", 95)
	if err != nil {
		t.Fatal(err)
	}
	if web, err = withNotes(web, w, h, n); err != nil {
		t.Fatal(err)
	}
	gain := n
	gain.xmp = []byte(`<x hdrgm:Version="1.0"/>`)
	for _, x := range []struct {
		name string
		in   []byte
		want Press
		w    int
		tall bool
		told bool // it has a date and a profile
		lost int
	}{
		{"a.jpg", noted(j.Bytes(), n), Press{Format: "webp", Quality: 80}, w, false, true, 0},
		{"a.jpg", noted(j.Bytes(), n), Press{Format: "jpeg", Quality: 70, Side: 320}, 320, false, true, 0},
		{"gain.jpg", noted(j.Bytes(), gain), Press{Format: "webp", Quality: 80}, w, false, true, 1},
		{"a.heic", made, Press{Format: "webp", Quality: 80}, h, true, true, 0},
		{"a.heic", made, Press{Format: "jpeg", Quality: 80}, h, true, true, 0},
		{"a.webp", web, Press{Format: "webp", Quality: 60}, w, false, true, 0},
		{"a.png", p.Bytes(), Press{Format: "webp", Quality: 80}, w, false, false, 0},
		{"exact.png", p.Bytes(), Press{Format: "webp", Quality: 1, Exact: true}, w, false, false, 0},
		{"see.png", see.Bytes(), Press{Format: "webp", Quality: 80}, w, false, false, 0},
		{"see.png", see.Bytes(), Press{Format: "jpeg", Quality: 80}, w, false, false, 1},
	} {
		path := filepath.Join(dir, x.name)
		os.WriteFile(path, x.in, 0o600)
		out, err := m.Press(context.Background(), Source{Path: path, Kind: meta.Photo}, x.want, true)
		if err != nil {
			t.Errorf("%s to %s: %v", x.name, x.want.Format, err)
			continue
		}
		c, format, err := image.Decode(bytes.NewReader(out.Bytes))
		if err != nil || format != x.want.Format || c.Bounds().Dx() != x.w || c.Bounds().Dx() != out.W || (c.Bounds().Dy() > c.Bounds().Dx()) != x.tall {
			t.Errorf("%s became a %s of %v, %v", x.name, format, c.Bounds(), err)
			continue
		}
		if len(out.Lost) != x.lost {
			t.Errorf("%s says %q is lost", x.name, out.Lost)
		}
		if _, err := jpeg.Decode(bytes.NewReader(out.Picture)); err != nil && !x.want.Exact {
			t.Errorf("%s has no picture of before and after: %v", x.name, err)
		}
		os.WriteFile(path+out.Ext, out.Bytes, 0o600)
		got, _, err := said(out.Bytes, path+out.Ext)
		if err != nil || x.told && (string(got.profile) != profile || !bytes.Contains(got.exif, []byte("2024:05:06 07:08:09"))) {
			t.Errorf("%s to %s lost its notes: profile %d, exif %q, %v", x.name, x.want.Format, len(got.profile), got.exif, err)
		}
		if x.name == "a.jpg" && string(got.xmp) != string(n.xmp) || x.name == "gain.jpg" && got.xmp != nil {
			t.Errorf("%s has the XMP %q", x.name, got.xmp)
		}
		if b, err := m.feed(context.Background(), out.Bytes, "-i", "pipe:0", "-frames:v", "1", "-c:v", "png", "-f", "image2pipe", "pipe:1"); err != nil {
			t.Errorf("ffmpeg cannot read %s: %v %s", x.name, err, b)
		}
	}
	path := filepath.Join(dir, "small.jpg")
	hard := image.NewNRGBA(draw.Rect)
	for n := range hard.Pix {
		hard.Pix[n] = uint8(n*n>>3) | uint8(n%4/3*255)
	}
	var tight bytes.Buffer
	jpeg.Encode(&tight, hard, &jpeg.Options{Quality: 90})
	os.WriteFile(path, tight.Bytes(), 0o600)
	if out, err := m.Press(context.Background(), Source{Path: path}, Press{Format: "webp", Quality: 95, Most: 70}, false); err != nil || len(out.Bytes) > tight.Len()*7/10 {
		t.Errorf("with a limit it is %d of %d bytes, %v", len(out.Bytes), tight.Len(), err)
	}
	path = filepath.Join(dir, "a.jpg")
	os.WriteFile(path, noted(j.Bytes(), n), 0o600)
	out, err := m.Press(context.Background(), Source{Path: path}, Press{Format: "webp", Quality: 80, Strip: true}, false)
	if got, _, _ := said(out.Bytes, "a.webp"); err != nil || got.exif != nil || got.xmp != nil || got.profile == nil {
		t.Errorf("stripping left %d bytes of EXIF and a profile of %d, %v", len(got.exif), len(got.profile), err)
	}
	path = filepath.Join(dir, "a.gif")
	os.WriteFile(path, moving.Bytes(), 0o600)
	if _, err := m.Press(context.Background(), Source{Path: path}, Press{Format: "webp", Quality: 80}, false); !errors.As(err, new(clip.Already)) {
		t.Errorf("a GIF gave %v", err)
	}
}

func under(p *image.NRGBA) *image.RGBA {
	return &image.RGBA{Pix: p.Pix, Stride: p.Stride, Rect: p.Rect}
}
