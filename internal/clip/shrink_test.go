package clip

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"os/exec"
	"path/filepath"
	"testing"
)

// film writes a video as a phone would: turned, with a place and a date, and larger than it needs to be.
func film(t *testing.T, tool Tool, name string, args ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	a := []string{"-v", "error", "-f", "lavfi", "-i", "mandelbrot=s=480x270:r=30:end_scale=0.01:maxiter=200", "-f", "lavfi", "-i", "sine", "-f", "lavfi", "-i", "sine=f=900", "-t", "7",
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-c:a", "aac", "-metadata", "creation_time=2024-05-06T07:08:09Z", "-metadata", "location=+51.5000-000.1000/",
		"-metadata", "com.apple.quicktime.make=Apple", "-movflags", "use_metadata_tags"}
	if b, err := exec.Command(tool.FFmpeg, append(append(a, args...), p)...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return p
}

func TestShrink(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	big := []string{"-c:v", "libx264", "-preset", "ultrafast", "-crf", "6", "-pix_fmt", "yuv420p"}
	for _, x := range []struct {
		name, file string
		args       []string
	}{
		{"plain", "a.mp4", big},
		{"uneven pace", "a.MOV", append([]string{"-vf", "select='mod(n,7)',settb=1/600", "-fps_mode", "vfr"}, big...)},
		{"hdr", "a.mov", []string{"-vf", "setparams=color_primaries=bt2020:color_trc=arib-std-b67:colorspace=bt2020nc", "-c:v", "libx265", "-preset", "ultrafast", "-crf", "4", "-x265-params", "log-level=error", "-pix_fmt", "yuv420p10le"}},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			src := film(t, tool, x.file, x.args...)
			if x.name == "plain" { // turned, as when a phone is held upright
				p := filepath.Join(t.TempDir(), "turned.mp4")
				if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-display_rotation", "90", "-i", src, "-map", "0", "-map_metadata", "0", "-c", "copy", "-movflags", "use_metadata_tags", p).CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, b)
				}
				src = p
			}
			dir := t.TempDir()
			tr, err := tool.Try(ctx, src, dir)
			if err != nil {
				t.Fatal(err)
			}
			if m, err := jpeg.Decode(bytes.NewReader(tr.Picture)); err != nil || m.Bounds().Dx() < 2*250 {
				t.Errorf("the picture of before and after is wrong: %v", err)
			}
			out := filepath.Join(dir, "out"+ShrinkExt(src))
			if err := tool.Shrink(ctx, src, out, tr.Quality, nil); err != nil {
				t.Fatal(err)
			}
			a, _ := tool.Probe(ctx, src)
			b, err := tool.Probe(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("quality %d: %d KB, expected %d, got %d, in %.0f s", tr.Quality, a.Size>>10, tr.Size>>10, b.Size>>10, tr.Seconds)
			if b.Codec != "hevc" || b.W != a.W || b.H != a.H || b.HDR != a.HDR || b.HDR != (x.name == "hdr") || len(b.Sounds) != 2 || b.Frames != a.Frames {
				t.Errorf("got %+v in place of %+v", b, a)
			}
			if r := float64(b.Size) / float64(tr.Size); r < 0.5 || r > 2 {
				t.Errorf("the size was guessed %.1f times off", r)
			}
			for _, want := range []string{"2024-05-06T07:08:09", "+51.5000-000.1000", "Apple"} {
				if l, _ := tool.output(ctx, tool.FFprobe, "-v", "error", "-show_entries", "format_tags", "-of", "json", out); !bytes.Contains(l, []byte(want)) {
					t.Errorf("%s is lost: %s", want, l)
				}
			}
			if x.name != "plain" {
				return
			}
			// A file that was made once is not worth making again.
			if _, err := tool.Try(ctx, out, t.TempDir()); !errors.As(err, new(Already)) {
				t.Errorf("a second time gave %v", err)
			}
			// Another video is not taken for a good copy.
			c, _ := tool.Probe(ctx, film(t, tool, "other.mp4", append([]string{"-vf", "hue=h=90,negate,transpose=1"}, big...)...))
			if l, err := tool.likeness(ctx, c, 3, 1, out, 3); err != nil || l > 0.9 {
				t.Errorf("another video is %.2f alike, %v", l, err)
			}
		})
	}
	t.Run("see-through", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "a.mov")
		if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:d=1", "-c:v", "qtrle", "-pix_fmt", "argb", p).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		if _, err := tool.Try(ctx, p, t.TempDir()); !errors.As(err, new(Already)) {
			t.Errorf("it gave %v", err)
		}
	})
}
