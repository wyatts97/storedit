// mklib writes a large pretend library for speed tests: real JPEG files with
// EXIF dates, plus copies of any sample videos it is given.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

func main() {
	out := flag.String("out", "", "new folder to fill")
	n := flag.Int("n", 50000, "number of files")
	long := flag.Int("long", 800, "long side of the pictures in pixels")
	videos := flag.String("videos", "", "folder of sample .mp4 files; every 20th file becomes a copy of one")
	flag.Parse()
	if _, err := os.Stat(*out); *out == "" || err == nil {
		log.Fatal("-out must name a folder that does not exist yet")
	}
	clips, _ := filepath.Glob(filepath.Join(*videos, "*.mp4"))
	var clip [][]byte
	for _, c := range clips {
		b, err := os.ReadFile(c)
		if err != nil {
			log.Fatal(err)
		}
		clip = append(clip, b)
	}
	base := make([][]byte, 48)
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.NumCPU())
	for i := range base {
		wg.Go(func() { slots <- struct{}{}; base[i] = picture(i, *long); <-slots })
	}
	wg.Wait()

	start := time.Date(2018, 1, 1, 8, 0, 0, 0, time.UTC)
	step := time.Until(start) / -time.Duration(*n)
	work := make(chan int, 256)
	for range runtime.NumCPU() * 2 {
		wg.Go(func() {
			for i := range work {
				t := start.Add(time.Duration(i) * step)
				place := []string{"Camera", "Phone", "Drone"}[i/400%3]
				dir := filepath.Join(*out, place, t.Format("2006"), t.Format("2006-01-02"))
				if err := os.MkdirAll(dir, 0o755); err != nil {
					log.Fatal(err)
				}
				name, b := fmt.Sprintf("IMG_%05d.jpg", i), withEXIF(base[i%len(base)], t, i)
				if len(clip) > 0 && i%20 == 0 {
					name, b = fmt.Sprintf("VID_%05d.mp4", i), clip[i/20%len(clip)]
				}
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, b, 0o644); err != nil {
					log.Fatal(err)
				}
				os.Chtimes(p, t, t)
			}
		})
	}
	for i := range *n {
		work <- i
	}
	close(work)
	wg.Wait()
}

// picture draws a hilly landscape, so thumbnails look varied and compress like photos.
func picture(seed, long int) []byte {
	r := rand.New(rand.NewPCG(uint64(seed), 7))
	w, h := long, long*[]int{2, 3, 9}[seed%3]/[]int{3, 4, 16}[seed%3]
	if seed%5 == 4 {
		w, h = h, w
	}
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	hue := r.Float64() * 6.28
	tone := func(v, shift float64) color.RGBA {
		f := func(p float64) uint8 { return uint8(255 * min(1, max(0, v*(0.6+0.4*math.Cos(hue+shift+p))))) }
		return color.RGBA{f(0), f(2.1), f(4.2), 255}
	}
	type hill struct{ base, amp, freq, ph float64 }
	hills := make([]hill, 4)
	for i := range hills {
		hills[i] = hill{0.45 + 0.14*float64(i), 0.05 + r.Float64()*0.08, 2 + r.Float64()*7, r.Float64() * 6}
	}
	for x := range w {
		fx := float64(x) / float64(w)
		for y := range h {
			fy := float64(y) / float64(h)
			c := tone(1-fy*0.5, 0)
			for i, l := range hills {
				if fy > l.base+l.amp*math.Sin(fx*l.freq+l.ph)+0.01*math.Sin(fx*60+l.ph) {
					c = tone(0.75-0.16*float64(i), 0.8*float64(i+1))
				}
			}
			g := r.IntN(13) - 6 // sensor noise
			im.SetRGBA(x, y, color.RGBA{add(c.R, g), add(c.G, g), add(c.B, g), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: 85}); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

func add(v uint8, g int) uint8 { return uint8(min(255, max(0, int(v)+g))) }

func withEXIF(jpg []byte, t time.Time, i int) []byte {
	le := binary.LittleEndian
	b := []byte("II*\x00\x08\x00\x00\x00\x01\x00")                    // one entry in the first directory
	b = le.AppendUint32(append(b, 0x69, 0x87, 4, 0, 1, 0, 0, 0), 26)  // pointing at the EXIF directory
	b = append(b, 0, 0, 0, 0, 1, 0)                                   // which also has one entry
	b = le.AppendUint32(append(b, 0x03, 0x90, 2, 0, 20, 0, 0, 0), 44) // DateTimeOriginal
	b = append(append(b, 0, 0, 0, 0), t.Format("2006:01:02 15:04:05")+"\x00"...)
	b = fmt.Appendf(b, "file %d", i) // makes every file different
	seg := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(b)+8))
	seg = append(append(seg, "Exif\x00\x00"...), b...)
	return append(seg, jpg[2:]...)
}
