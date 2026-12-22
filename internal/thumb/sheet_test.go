package thumb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
	"storedit/internal/meta"
)

// The first half of each video is red and the second is blue, so a picture from
// the wrong moment shows.
func TestSheet(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	for _, x := range []struct {
		name, size string
		secs       string // of each half
		dur        time.Duration
		big        bool
		w, h       int
	}{
		{"short.mp4", "320x180", "3", 6 * time.Second, false, 1920, 1080},
		{"tall.mov", "180x320", "2", 4 * time.Second, false, 1080, 1920},
		{"long.mkv", "320x240", "20", 40 * time.Second, false, 1920, 1440},
		{"big.mp4", "320x180", "20", 40 * time.Second, true, 1920, 1080},
		{"instant.mp4", "320x180", "0.1", 200 * time.Millisecond, false, 1920, 1080},
		{"five.mp4", "320x180", "150", 5 * time.Minute, false, 13 * 192, 13 * 108},
		{"five-tall.mp4", "180x320", "150", 5 * time.Minute, true, 13 * 108, 13 * 192},
		{"half-hour.mp4", "64x64", "900", 30 * time.Minute, false, 20 * 192, 20 * 192},
	} {
		t.Run(x.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, x.name)
			if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "color=red:s="+x.size+":r=20:d="+x.secs, "-f", "lavfi", "-i", "color=blue:s="+x.size+":r=20:d="+x.secs,
				"-filter_complex", "concat=n=2", "-c:v", "libx264", "-preset", "ultrafast", "-g", "40", "-pix_fmt", "yuv420p", path).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, b)
			}
			if x.big {
				defer func(n int64) { readWhole = n }(readWhole)
				readWhole = 0
			}
			m := New(filepath.Join(dir, "thumbs"), ff)
			s := Source{ID: 7, Path: path, Kind: meta.Video, Duration: x.dur, Size: Sheet}
			// One that was made when every video got as many.
			old := filepath.Join(m.Dir, "07", "7-0-t.jpg")
			long := x.dur > 200*time.Second
			if long {
				os.MkdirAll(filepath.Dir(old), 0o755)
				os.WriteFile(old, nil, 0o600)
			}
			p, err := m.Get(context.Background(), s)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(old); (err == nil) == long {
				t.Errorf("the old name: %v", err)
			}
			f, err := os.Open(p)
			if err != nil {
				t.Fatal(err)
			}
			pic, err := jpeg.Decode(f)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if b := pic.Bounds(); b.Dx() != x.w || b.Dy() != x.h {
				t.Fatalf("the sheet is %v", b)
			}
			side := max(x.w, x.h) / sheetBox // as the player works it out
			all := side * side
			for _, n := range []int{0, 9, all * 2 / 5, all * 3 / 5, all - 10, all - 1} {
				r, _, b, _ := pic.At((n%side*2+1)*x.w/side/2, (n/side*2+1)*x.h/side/2).RGBA()
				if (r > b) != (2*n < all) {
					t.Errorf("picture %d is from the wrong half", n)
				}
			}

			// Tidying keeps it while the file is there.
			grid := s
			grid.Size = Grid
			m.Fill(context.Background(), []Source{grid})
			if _, ok := m.Has(s); !ok {
				t.Error("tidying removed the sheet")
			}
			m.Fill(context.Background(), nil)
			if _, ok := m.Has(s); ok {
				t.Error("the sheet outlived its video")
			}
		})
	}
}

// Going to many moments at once gives the same pictures as going to each by itself.
func TestVisit(t *testing.T) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	dir, ctx := t.TempDir(), context.Background()
	run := func(args ...string) {
		t.Helper()
		if b, err := exec.Command(tool.FFmpeg, append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	plain, cover := filepath.Join(dir, "plain.mp4"), filepath.Join(dir, "cover.png")
	run("-f", "lavfi", "-i", "testsrc2=s=320x180:r=20:d=60", "-c:v", "libx264", "-preset", "veryfast", "-g", "50", "-pix_fmt", "yuv420p", plain)
	run("-f", "lavfi", "-i", "color=red:s=800x800", "-frames:v", "1", cover)
	m := New(filepath.Join(dir, "thumbs"), tool.FFmpeg)
	for name, args := range map[string][]string{
		"it's plain.mp4": {"-i", plain, "-c", "copy"},
		"turned.mp4":     {"-display_rotation", "90", "-i", plain, "-c", "copy"},
		"late.ts":        {"-i", plain, "-c", "copy", "-output_ts_offset", "5000"},
		"late.mkv":       {"-i", plain, "-c", "copy", "-output_ts_offset", "50"},
		"cover.mp4":      {"-i", plain, "-i", cover, "-map", "0", "-map", "1", "-c", "copy", "-disposition:v:1", "attached_pic"},
		"wide.mp4":       {"-i", plain, "-c", "copy", "-aspect", "3:1"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			run(append(args, path)...)
			c, err := tool.Probe(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			const n, look = 10, "scale=160:-2,setsar=1"
			at := func(i int) float64 { return 60*float64(2*i+1)/(2*n) + 0.2 }
			l := m.visit(ctx, path, c.Stream(), n, look, func(i int) float64 { return c.Start + at(i) })
			if l == nil {
				if strings.HasSuffix(name, ".ts") { // has no index to go by, so each is looked up by itself
					return
				}
				t.Fatal("no pictures")
			}
			for i, b := range l {
				one, err := m.run(ctx, "-skip_frame", "nokey", "-noaccurate_seek", "-ss", fmt.Sprint(at(i)), "-i", path, "-frames:v", "1", "-fps_mode", "passthrough", "-vf", look, "-q:v", "4", "-f", "mjpeg", "pipe:1")
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(b, one) {
					t.Errorf("picture %d is another one", i)
				}
			}
		})
	}
}

func TestSheetSide(t *testing.T) {
	for long, want := range map[time.Duration]int{0: 10, time.Minute: 10, 200 * time.Second: 10, 201 * time.Second: 11, 5 * time.Minute: 13, 10 * time.Minute: 18, time.Hour: 20, 100 * time.Hour: 20} {
		if n := sheetSide(long); n != want {
			t.Errorf("%v gives %d across", long, n)
		}
	}
}

func TestSheetNobodyWaits(t *testing.T) {
	m := New(t.TempDir(), "ffmpeg")
	m.sheet <- struct{}{} // another one is being made
	ctx, leave := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer leave()
	if _, err := m.Get(ctx, Source{ID: 1, Path: "x.mp4", Kind: meta.Video, Size: Sheet}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("leaving gave %v", err)
	}
	if len(m.busy) != 0 {
		t.Fatal("it is still wanted")
	}
}
