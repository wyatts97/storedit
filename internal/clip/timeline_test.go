package clip

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, s string) *Timeline {
	t.Helper()
	p := &Timeline{}
	if err := json.Unmarshal([]byte(s), p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTimelineCheck(t *testing.T) {
	const head = `{"studio":1,"w":640,"h":360,"fps":30,"tracks":[{"kind":"picture","clips":[`
	for _, s := range []string{
		`{"studio":1,"w":640,"h":360,"fps":30,"tracks":[]}`, `{"studio":1,"w":641,"h":360,"fps":30}`, `{"w":640,"h":360,"fps":30}`,
		head + `{"kind":"video","at":0,"len":0}]}]}`, head + `{"kind":"video","at":-1,"len":5}]}]}`, head + `{"kind":"sound","at":0,"len":5}]}]}`,
		head + `{"kind":"video","at":0,"len":5},{"kind":"video","at":4,"len":5}]}]}`, head + `{"kind":"video","at":0,"len":5,"scale":1e9}]}]}`,
		head + `{"kind":"video","at":0,"len":5},{"kind":"video","at":5,"len":5,"blend":{"kind":"x;y","len":2}}]}]}`,
		head + `{"kind":"video","at":0,"len":5,"look":{"filter":"nope","strength":5}}]}]}`, head + `{"kind":"video","at":0,"len":500000}]}]}`,
	} {
		var m Message
		if err := read(t, s).Check(); !errors.As(err, &m) {
			t.Errorf("%s gave %v", s, err)
		}
	}
	var l []string
	for i := range 40 {
		l = append(l, fmt.Sprintf(`{"kind":"photo","at":%d,"len":10}`, i*10))
	}
	p := read(t, head+strings.Join(l, ",")+`]}]}`)
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	c := p.chunks()
	if p.alone(0, 10) == nil || p.alone(0, 20) != nil || len(c) != 5 || c[0] != [2]int{0, 80} || c[4] != [2]int{320, 400} {
		t.Errorf("forty pictures in a row are made as %v", c)
	}
}

// What is hidden is left out of the export, so anything that can be seen through or past must not count as hiding.
func TestTimelineHidden(t *testing.T) {
	const head, low = `{"studio":1,"w":640,"h":360,"fps":30,"tracks":[{"kind":"picture","clips":[`, `]},{"kind":"picture","clips":[{"kind":"video","at":0,"len":300,"w":640,"h":360}]}]}`
	for top, want := range map[string]int{
		`{"kind":"video","at":0,"len":300,"w":1920,"h":1080}`:               1,
		`{"kind":"video","at":0,"len":300,"w":360,"h":640,"scale":4}`:       1,
		`{"kind":"video","at":0,"len":300,"w":360,"h":640}`:                 2,
		`{"kind":"video","at":0,"len":300,"w":1920,"h":1080,"x":0.6}`:       2,
		`{"kind":"video","at":0,"len":300,"w":1920,"h":1080,"turn":5}`:      2,
		`{"kind":"video","at":0,"len":300,"w":1920,"h":1080,"opacity":0.9}`: 2,
		`{"kind":"video","at":0,"len":300,"w":1920,"h":1080,"fadeIn":120}`:  2,
		`{"kind":"video","at":0,"len":300,"w":1920,"h":1080,"fadeOut":200}`: 2,
		`{"kind":"video","at":110,"len":190,"w":1920,"h":1080}`:             2,
		`{"kind":"video","at":0,"len":150,"w":1920,"h":1080}`:               2,
		`{"kind":"text","at":0,"len":300,"w":640,"h":360}`:                  2,
		`{"kind":"video","at":0,"len":300,"w":1920,"h":1080,"opacity":0}`:   1,
	} {
		p := read(t, head+top+low)
		if err := p.Check(); err != nil {
			t.Fatal(top, err)
		}
		if l := p.seen(100, 200); len(l) != want {
			t.Errorf("with %s on top, %d are seen instead of %d", top, len(l), want)
		}
	}
	p := read(t, head+`{"kind":"text","at":0,"len":90,"w":100,"h":50}`+low)
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	if c := p.chunks(); len(c) != 2 || c[1] != [2]int{90, 300} || p.alone(90, 300) == nil || p.alone(0, 90) != nil {
		t.Errorf("a title and then only the video are made as %v", c)
	}
}

// Each source is one colour a second, so a frame tells which moment it is from.
func TestTimeline(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	// 240 frames whose brightness is their number, with a beep that starts at 4 s.
	src := filepath.Join(dir, "it's a clip: 1.mp4")
	if os.PathSeparator == '\\' {
		src = filepath.Join(dir, "it's a clip.mp4")
	}
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=320x180:r=30:d=8,format=gray,geq=lum=N,scale=out_color_matrix=bt709:out_range=tv:flags=accurate_rnd,format=yuv420p",
		"-f", "lavfi", "-i", "sine=f=1000:r=48000:d=8,volume=0:enable='lt(t,4)'", "-c:v", "libx264", "-crf", "8", "-colorspace", "bt709", "-c:a", "aac", "file:"+src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	red := filepath.Join(dir, "red.png")
	m := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := range 10000 {
		m.Set(i%100, i/100, color.NRGBA{255, 0, 0, 255})
	}
	f, _ := os.Create(red)
	png.Encode(f, m)
	f.Close()

	p := read(t, `{"studio":1,"w":320,"h":180,"fps":30,"tracks":[
		{"kind":"picture","clips":[{"id":"r","kind":"photo","at":75,"len":30,"w":100,"h":100,"scale":0.25,"x":0.9,"y":0.2}]},
		{"kind":"picture","clips":[{"id":"a","kind":"video","at":0,"len":45,"from":1,"w":320,"h":180},{"id":"b","kind":"video","at":45,"len":60,"from":3,"speed":2,"w":320,"h":180},
			{"id":"c","kind":"video","at":105,"len":30,"from":0.5,"w":320,"h":180,"blend":{"kind":"fade","len":10},"fadeOut":10}]},
		{"kind":"sound","clips":[]}]}`)
	for i := range p.Tracks {
		for j := range p.Tracks[i].Clips {
			c := &p.Tracks[i].Clips[j]
			c.Path = src
			if c.Kind == "photo" {
				c.Path = red
			}
		}
	}
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	// All at once, and in as many parts as there can be, which must not show.
	for _, n := range []int{8, 1} {
		t.Run(fmt.Sprintf("%d together", n), func(t *testing.T) {
			was := together
			together = n
			defer func() { together = was }()
			finished(t, tool, p, filepath.Join(dir, fmt.Sprintf("out%d.mp4", n)))
		})
	}
}

func finished(t *testing.T, tool Tool, p *Timeline, out string) {
	if err := tool.Timeline(context.Background(), p, out, Spec{Codec: "h264", Level: Best}, nil); err != nil {
		t.Fatal(err)
	}
	c, err := tool.Probe(context.Background(), out)
	off := 0.02
	if Old(tool.FFmpeg) {
		off = 0.07 // it leaves the last two frames out of the length it writes down. They are there, as is checked below
	}
	if err != nil || c.W != 320 || c.H != 180 || !c.Audio || math.Abs(c.Length-4.5) > off {
		t.Fatalf("made %+v, %v", c, err)
	}
	raw, err := exec.Command(tool.FFmpeg, "-v", "error", "-i", "file:"+out, "-vf", "scale=in_color_matrix=bt709:flags=accurate_rnd+full_chroma_int,format=rgb24", "-f", "rawvideo", "-").Output()
	if err != nil || len(raw) != 135*320*180*3 {
		t.Fatalf("%d frames, %v", len(raw)/(320*180*3), err)
	}
	at := func(frame, x, y int) [3]int {
		i := (frame*320*180 + y*320 + x) * 3
		return [3]int{int(raw[i]), int(raw[i+1]), int(raw[i+2])}
	}
	near := func(what string, got [3]int, want [3]float64, by float64) {
		t.Helper()
		for i := range 3 {
			if math.Abs(float64(got[i])-want[i]) > by {
				t.Errorf("%s is %v, not %v", what, got, want)
				return
			}
		}
	}
	gray := func(v float64) [3]float64 { return [3]float64{v, v, v} }
	for _, x := range []struct {
		frame int
		want  float64
	}{{0, 30}, {1, 31}, {44, 74}, {45, 90}, {46, 92}, {104, 208}, {120, 30}, {124, 34}, {134, 4.4}, {130, 40 * 0.5}} {
		near(fmt.Sprintf("frame %d", x.frame), at(x.frame, 100, 120), gray(x.want), 2)
	}
	near("halfway the blend", at(110, 100, 120), gray(0.45*220+0.55*20), 2)
	near("the photo", at(80, 288, 36), [3]float64{255, 0, 0}, 6)
	near("beside the photo", at(80, 200, 36), gray(160), 2)
	near("before the photo", at(74, 288, 36), gray(148), 2)
	near("after the photo", at(105, 288, 36), gray(0.05*15+0.95*210), 2)

	// The beep is heard from where the second clip reaches it: after 45 frames and half a second.
	pcm, err := exec.Command(tool.FFmpeg, "-v", "error", "-i", "file:"+out, "-ac", "1", "-ar", "8000", "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	loud := func(from, to float64) (top int) {
		for i := int(from * 8000); i < int(to*8000) && 2*i+1 < len(pcm); i++ {
			top = max(top, int(int16(uint16(pcm[2*i])|uint16(pcm[2*i+1])<<8)))
		}
		return top
	}
	if a, b := loud(0, 1.9), loud(2.1, 3.3); a > 300 || b < 1500 {
		t.Errorf("it is %d loud before the beep and %d during it", a, b)
	}
}
