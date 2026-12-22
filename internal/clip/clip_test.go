package clip

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"math"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"storedit/internal/edit"
)

// make10 writes ten seconds of moving test picture with sound and a keyframe every second.
func make10(t *testing.T, tool Tool, name string, args ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	a := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=10", "-f", "lavfi", "-i", "sine=d=10"}
	if len(args) == 0 {
		args = []string{"-c:v", "libx264", "-preset", "ultrafast", "-bf", "2", "-g", "30", "-pix_fmt", "yuv420p", "-c:a", "aac"}
	}
	if b, err := exec.Command(tool.FFmpeg, append(append(a, args...), p)...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return p
}

func frame(t *testing.T, tool Tool, p string, at float64) image.Image {
	t.Helper()
	b, err := tool.Frame(context.Background(), p, at)
	if err != nil {
		t.Fatal(err)
	}
	m, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// apart is the average difference between two pictures, after asking b for the point that matches each of a's.
func apart(a, b image.Image, match func(x, y int) (int, int)) float64 {
	sum, n := 0.0, 0
	for y := 4; y < a.Bounds().Dy()-4; y += 3 {
		for x := 4; x < a.Bounds().Dx()-4; x += 3 {
			bx, by := match(x, y)
			r, g, l, _ := a.At(x, y).RGBA()
			u, v, w, _ := b.At(bx, by).RGBA()
			sum += math.Abs(float64(r)-float64(u)) + math.Abs(float64(g)-float64(v)) + math.Abs(float64(l)-float64(w))
			n++
		}
	}
	return sum / float64(n) / 3 / 257
}

func same(x, y int) (int, int) { return x, y }

func TestEdits(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	src := make10(t, tool, "it's a clip.mp4")
	ctx := context.Background()
	if k, err := tool.Keyframe(ctx, src, 4.5); err != nil || math.Abs(k-4) > 0.01 {
		t.Fatalf("keyframe before 4.5 = %v, %v", k, err)
	}
	if d := apart(frame(t, tool, src, 3), frame(t, tool, src, 3.5), same); d < 14 {
		t.Fatalf("moments half a second apart differ by only %.1f, so comparing pictures proves nothing", d)
	}
	for _, x := range []struct {
		name         string
		r            edit.Recipe
		length       float64
		w, h         int
		at, from     float64 // the edited video at this moment shows the original at that one
		match        func(x, y int) (int, int)
		copied, mute bool
	}{
		{"trim", edit.Recipe{Parts: [][2]float64{{4, 7.5}}}, 3.5, 640, 360, 1.2, 5.11, same, true, false}, // a copied cut begins a few pictures early
		{"cut out the middle", edit.Recipe{Parts: [][2]float64{{0, 3}, {6, 10}}}, 7, 640, 360, 4.2, 7.2, same, true, false},
		{"turn", edit.Recipe{Turn: 1}, 10, 360, 640, 2.2, 2.2, func(x, y int) (int, int) { return y, 359 - x }, true, false},
		{"turn and cut", edit.Recipe{Turn: 3, Mute: true, Parts: [][2]float64{{1, 2}, {5, 8}}}, 4, 360, 640, 2.2, 6.2, func(x, y int) (int, int) { return 639 - y, x }, true, true},
		{"exact", edit.Recipe{Exact: true, Parts: [][2]float64{{1.5, 2.5}, {6.3, 8.3}}}, 3, 640, 360, 2, 7.3, same, false, false},
		{"crop, flip, turn", edit.Recipe{Flip: true, Turn: 1, Crop: &[4]float64{0.5, 0.25, 0.5, 0.5}}, 10, 180, 320, 3, 3,
			func(x, y int) (int, int) { return 639 - (y + 160), 359 - (x + 180) }, false, false},
		{"faster", edit.Recipe{Speed: 2, Mute: true}, 5, 640, 360, 2, 4, same, false, true},
		{"slower", edit.Recipe{Speed: 0.25, Parts: [][2]float64{{2, 4}}}, 8, 640, 360, 4, 3, same, false, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			if Copies(x.r, src) != x.copied {
				t.Fatalf("copied = %v", !x.copied)
			}
			out, last := filepath.Join(t.TempDir(), "out"+Ext(x.r, src)), 0.0
			if err := tool.Edit(ctx, src, out, x.r, func(p float64) { last = p }); err != nil {
				t.Fatal(err)
			}
			c, err := tool.Probe(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(c.Length-x.length) > 0.12 || c.W != x.w || c.H != x.h || c.Audio == x.mute || last < 0.9 {
				t.Errorf("got %.2f s, %d by %d, sound %v, progress %v", c.Length, c.W, c.H, c.Audio, last)
			}
			a, b := frame(t, tool, out, x.at), frame(t, tool, src, x.from)
			if d := apart(a, b, x.match); d > 12 {
				t.Errorf("the picture is off by %.1f", d)
			}
		})
	}
}

// What is saved has the colours that a photo gets from the same edit.
func TestColours(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx, dir := context.Background(), t.TempDir()
	for _, matrix := range []string{"bt709", "smpte170m", "unknown"} {
		src := filepath.Join(dir, matrix+".mp4")
		to := map[string]string{"bt709": "bt709", "smpte170m": "bt601", "unknown": "bt601"}[matrix] // small, so browsers take it for bt601
		if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "color=0xC87850:s=320x180:r=30:d=1,format=gbrp,drawbox=w=160:color=0x285078:t=fill",
			"-vf", "scale=out_color_matrix="+to+":out_range=tv,format=yuv420p", "-colorspace", matrix, "-c:v", "libx264", "-crf", "10", src).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		for name, r := range map[string]edit.Recipe{
			"light": {Exposure: 30, Contrast: 20, Warmth: 40}, "mono": {Filter: "mono", Strength: 100}, "film": {Filter: "film", Strength: 80, Colour: 30, Crop: &[4]float64{0, 0, 1, 0.5}},
		} {
			t.Run(matrix+" "+name, func(t *testing.T) {
				out := filepath.Join(dir, matrix+name+Ext(r, src))
				if Copies(r, src) {
					t.Fatal("it would only be copied")
				}
				if err := tool.Edit(ctx, src, out, r, nil); err != nil {
					t.Fatal(err)
				}
				b, err := exec.Command(tool.FFmpeg, "-v", "error", "-i", out, "-frames:v", "1", "-vf", "scale=in_color_matrix=bt709,format=rgba", "-f", "rawvideo", "-").Output()
				if err != nil || len(b) < 320*90*4 {
					t.Fatalf("%v, %d bytes", err, len(b))
				}
				photo := image.NewNRGBA(image.Rect(0, 0, 2, 1))
				copy(photo.Pix, []byte{0x28, 0x50, 0x78, 255, 0xC8, 0x78, 0x50, 255})
				want := edit.Render(photo, 1, 2, 1, r.Look(), 2, 1).Pix
				for i, x := range []int{80, 240} {
					got := b[4*(320*40+x):][:3]
					for c := range 3 {
						if math.Abs(float64(got[c])-float64(want[4*i+c])) > 4 {
							t.Fatalf("it has %v where a photo has %v", got, want[4*i:][:3])
						}
					}
				}
				if c, _ := tool.Probe(ctx, out); c.colours != "bt709" {
					t.Errorf("it says its colours are stored as %q", c.colours)
				}
				if l, _ := filepath.Glob(filepath.Join(dir, "*.cube")); len(l) > 0 {
					t.Errorf("left behind: %v", l)
				}
			})
		}
	}
}

func TestJoin(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	a, b := make10(t, tool, "a.mp4"), make10(t, tool, "b.mp4")
	tall := make10(t, tool, "tall.webm", "-vf", "scale=180:320", "-c:v", "libvpx", "-deadline", "realtime", "-an", "-t", "4")
	for _, x := range []struct {
		name   string
		files  []string
		alike  bool
		length float64
	}{{"alike", []string{a, b}, true, 20}, {"different", []string{a, tall, b}, false, 24}} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			l := make([]Clip, len(x.files))
			var wg sync.WaitGroup
			for i, f := range x.files {
				wg.Go(func() { l[i], _ = tool.Probe(ctx, f) })
			}
			wg.Wait()
			if Alike(l) != x.alike {
				t.Fatalf("alike = %v", !x.alike)
			}
			out := filepath.Join(t.TempDir(), "out"+JoinExt(l))
			if err := tool.Join(ctx, l, out, nil); err != nil {
				t.Fatal(err)
			}
			c, err := tool.Probe(ctx, out)
			if err != nil || math.Abs(c.Length-x.length) > 0.2 || c.W != 640 || c.H != 360 || !c.Audio {
				t.Fatalf("got %+v, %v", c, err)
			}
			if d := apart(frame(t, tool, out, x.length-7), frame(t, tool, b, 3), same); d > 12 {
				t.Errorf("the last clip is off by %.1f", d)
			}
		})
	}
}

func TestHDR(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	src := make10(t, tool, "hdr.mp4", "-t", "1", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
		"-color_primaries", "bt2020", "-color_trc", "arib-std-b67", "-colorspace", "bt2020nc")
	out := filepath.Join(t.TempDir(), "out.mp4")
	if err := tool.Edit(context.Background(), src, out, edit.Recipe{Speed: 2}, nil); err != nil {
		t.Skipf("this ffmpeg cannot convert HDR: %v", err)
	}
	if c, err := tool.Probe(context.Background(), out); err != nil || c.HDR {
		t.Fatalf("%+v, %v", c, err)
	}
}
