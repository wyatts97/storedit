package thumb

import (
	"context"
	"errors"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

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
			p, err := m.Get(context.Background(), s)
			if err != nil {
				t.Fatal(err)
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
			for _, n := range []int{0, 9, 40, 60, 90, 99} {
				r, _, b, _ := pic.At((n%SheetSide*2+1)*x.w/SheetSide/2, (n/SheetSide*2+1)*x.h/SheetSide/2).RGBA()
				if (r > b) != (n < 50) {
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
