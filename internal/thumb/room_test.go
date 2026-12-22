package thumb

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"storedit/internal/meta"
)

func TestRoomIsNeverOverfull(t *testing.T) {
	r := newRoom(100)
	var now, most atomic.Int64
	var wg sync.WaitGroup
	for n := range 40 {
		wg.Go(func() {
			size := []int64{30, 60, 250}[n%3] // one is larger than the room
			leave := r.take(size)
			for v := now.Add(min(size, 100)); ; {
				m := most.Load()
				if v <= m || most.CompareAndSwap(m, v) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			now.Add(-min(size, 100))
			leave()
		})
	}
	wg.Wait()
	if most.Load() > 100 || r.used != 0 {
		t.Fatalf("at most %d at once, %d left over", most.Load(), r.used)
	}
}

func TestNeeds(t *testing.T) {
	for _, c := range []struct {
		m    color.Model
		want int64
	}{{color.NRGBAModel, 24000}, {color.YCbCrModel, 24000}, {color.NRGBA64Model, 48000}} {
		if n := needs(image.Config{ColorModel: c.m, Width: 100, Height: 60}); n != c.want {
			t.Errorf("%v: %d, want %d", c.m, n, c.want)
		}
	}
}

// A picture has to give its room back, whether it could be read or not.
func TestPicturesLeaveTheRoom(t *testing.T) {
	good, bad := filepath.Join(t.TempDir(), "a.png"), filepath.Join(t.TempDir(), "b.png")
	f, err := os.Create(good)
	if err != nil {
		t.Fatal(err)
	}
	png.Encode(f, image.NewNRGBA(image.Rect(0, 0, 1200, 900)))
	f.Close()
	b, _ := os.ReadFile(good)
	os.WriteFile(bad, b[:60], 0o644)
	for _, size := range []Size{Grid, Large, Full} {
		if b, err := photo(Source{Path: good, Kind: meta.Photo, Orient: 1, Size: size}); err != nil || len(b) == 0 {
			t.Fatalf("size %d: %v", size, err)
		}
		if _, err := photo(Source{Path: bad, Kind: meta.Photo, Orient: 1, Size: size}); err == nil {
			t.Fatalf("size %d: a broken picture was read", size)
		}
	}
	if unpacked.used != 0 {
		t.Fatalf("%d bytes were not given back", unpacked.used)
	}
}
