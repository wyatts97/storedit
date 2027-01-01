package thumb

import (
	"bytes"
	"encoding/binary"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"storedit/internal/edit"
	"storedit/internal/heiftest"
	"storedit/internal/meta"
)

// A JPEG made of an HDR HEIC says where it is brighter, at the same places as the photo.
func TestHDRPhotos(t *testing.T) {
	m, dir := heicMaker(t)
	if oldFFmpeg() {
		t.Skip("needs ffmpeg 8.1: such photos are refused before that")
	}
	id := int64(0)
	for _, kind := range []string{"apple", "iso", ""} {
		for turn := range 2 {
			b, err := heiftest.Make(m.FFmpeg, dir, heiftest.Picture{W: 256, H: 192, Turn: turn, Grid: turn == 1, Gain: kind, Colour: "colours", Taken: "2024:05:06 07:08:09"})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, kind+strconv.Itoa(turn)+".heic")
			if err := os.WriteFile(path, b, 0o644); err != nil {
				t.Fatal(err)
			}
			for _, r := range []*edit.Recipe{nil, {Crop: &[4]float64{0.5, 0, 0.5, 1}, Contrast: 20}, {Turn: 2}} {
				for _, size := range []Size{Full, Large, Grid} {
					id++
					s := Source{ID: id, Path: path, Kind: meta.Photo, Orient: 1, Size: size, Recipe: r}
					if r != nil {
						s.Edit = 1
					}
					out, err := m.Get(t.Context(), s)
					if err != nil {
						t.Fatal(err)
					}
					b, _ := os.ReadFile(out)
					whole, err := jpeg.Decode(bytes.NewReader(b))
					if err != nil {
						t.Fatal(err)
					}
					at := bytes.Index(b, []byte("MPF\x00"))
					if (at > 0) != (kind != "" && size != Grid) {
						t.Fatalf("%s turn %d size %d: a second picture: %v", kind, turn, size, at > 0)
					}
					if size != Grid && !bytes.Contains(b, []byte("ICC_PROFILE\x00\x01\x01colours")) {
						t.Error("the colour profile is gone")
					}
					if bytes.Contains(b, []byte("2024:05:06")) != (size == Full) {
						t.Errorf("size %d: what the camera wrote is only for the full size", size)
					}
					if at < 0 {
						continue
					}
					// Where the list says the pictures are.
					l := b[at+4+8+2+3*12+4:]
					one, two, from := binary.BigEndian.Uint32(l[4:]), binary.BigEndian.Uint32(l[20:]), binary.BigEndian.Uint32(l[24:])
					second := b[at+4+int(from):]
					if int(one)+int(two) != len(b) || len(second) != int(two) || !bytes.HasPrefix(second, []byte{0xFF, 0xD8, 0xFF}) || !bytes.HasSuffix(b[:one], []byte{0xFF, 0xD9}) {
						t.Fatalf("the list is wrong: %d and %d of %d, at %d", one, two, len(b), from)
					}
					if !strings.Contains(string(b[:one]), `Item:Length="`+strconv.Itoa(int(two))+`"`) || !strings.Contains(string(second), `hdrgm:GainMapMax="2.000000"`) || !strings.Contains(string(second), `hdrgm:HDRCapacityMax="2.000000"`) {
						t.Error("the notes are wrong")
					}
					i := bytes.Index(second, []byte(isoName)) + len(isoName)
					if g := (meta.Gain{}); !g.Standard(second[i:]) || g.Max[0] != 2 || g.Gamma[2] != 1 || g.To != 2 || g.Colour {
						t.Errorf("as the standard has it: %+v", g)
					}
					gain, err := jpeg.Decode(bytes.NewReader(second))
					if err != nil {
						t.Fatal(err)
					}
					gw, gh, w, h := gain.Bounds().Dx(), gain.Bounds().Dy(), whole.Bounds().Dx(), whole.Bounds().Dy()
					if d := float64(gw)/float64(gh) - float64(w)/float64(h); d > 0.03 || d < -0.03 || gw > w || gw*3 < w {
						t.Errorf("it is %d by %d for %d by %d", gw, gh, w, h)
					}
					// The stored right half is the bright one. Turned to the left it is on top.
					light := func(x, y float64) bool {
						v, _, _, _ := gain.At(int(x*float64(gw)), int(y*float64(gh))).RGBA()
						if v>>8 > 20 && v>>8 < 235 {
							t.Errorf("%d in the gain", v>>8)
						}
						return v > 0x8000
					}
					got := [2]bool{light(0.1, 0.1), light(0.9, 0.9)}
					want := [2]bool{false, true}
					switch {
					case turn == 1:
						want = [2]bool{true, false}
					case r != nil && r.Crop != nil:
						want = [2]bool{true, true}
					}
					if r != nil && r.Turn == 2 {
						want[0], want[1] = want[1], want[0]
					}
					if got != want {
						t.Errorf("%s turn %d size %d %v: bright at %v, want %v", kind, turn, size, r, got, want)
					}
				}
			}
		}
	}
}
