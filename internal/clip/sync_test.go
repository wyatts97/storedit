package clip

import (
	"context"
	"encoding/binary"
	"math"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"storedit/internal/edit"
)

// clapper writes twelve seconds that flash and beep together, once a second. Keyframes are 1.5 seconds apart.
func clapper(t *testing.T, tool Tool, name, video string, args ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	a := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30000/1001:d=12,eq=brightness=-0.5,drawbox=c=white:t=fill:enable='between(mod(t,1),0.5,0.6)'" + video,
		"-f", "lavfi", "-i", "aevalsrc='0.8*sin(2*PI*1000*t)*between(mod(t,1),0.5,0.6)+0.01*(random(0)-0.5)':s=44100:d=12"}
	if b, err := exec.Command(tool.FFmpeg, append(append(a, args...), p)...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	return p
}

// claps finds when the flashes and the beeps begin. Heard is when a player that ignores gaps in the sound plays the beeps.
func claps(t *testing.T, tool Tool, p string) (seen, beeps, heard []float64) {
	t.Helper()
	ctx := context.Background()
	b, err := tool.output(ctx, tool.FFmpeg, "-v", "error", "-i", p, "-map", "0:v:0", "-vf", "scale=32:18,format=gray,signalstats,metadata=print:key=lavfi.signalstats.YAVG:file=-", "-fps_mode", "passthrough", "-f", "null", "-")
	if err != nil {
		t.Fatal(err)
	}
	at, lit := 0.0, false
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if _, v, ok := strings.Cut(l, "pts_time:"); ok {
			at, _ = strconv.ParseFloat(v, 64)
		} else if v, ok := strings.CutPrefix(l, "lavfi.signalstats.YAVG="); ok {
			y, _ := strconv.ParseFloat(v, 64)
			if y > 180 && !lit {
				seen = append(seen, at)
			}
			lit = y > 180
		}
	}
	for n, f := range []string{"aresample=8000:async=1:first_pts=0:min_hard_comp=0.001", "aresample=8000"} {
		b, err := tool.output(ctx, tool.FFmpeg, "-v", "error", "-i", p, "-map", "0:a:0", "-af", f, "-ac", "1", "-f", "s16le", "-")
		if err != nil {
			t.Fatal(err)
		}
		var l []float64
		quiet := 400
		for k := 0; k+1 < len(b); k += 2 {
			if math.Abs(float64(int16(binary.LittleEndian.Uint16(b[k:])))) > 6000 {
				if quiet > 200 {
					l = append(l, float64(k/2)/8000)
				}
				quiet = 0
			} else {
				quiet++
			}
		}
		if n == 0 {
			beeps = l
		} else {
			heard = l
		}
	}
	return seen, beeps, heard
}

// TestInStep cuts, speeds up and compresses videos like those of phones and
// screen recorders. Every flash must keep its beep, in players that ignore gaps too.
func TestInStep(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	h264 := func(more ...string) []string {
		return append([]string{"-c:v", "libx264", "-preset", "veryfast", "-bf", "2", "-g", "45", "-sc_threshold", "0", "-pix_fmt", "yuv420p", "-c:a", "aac"}, more...)
	}
	hevc := func(open string) []string {
		return []string{"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "keyint=45:log-level=error:open-gop=" + open, "-tag:v", "hvc1", "-video_track_timescale", "600", "-pix_fmt", "yuv420p", "-c:a", "aac"}
	}
	parts := [][2]float64{{0, 2.2}, {3.2, 4.2}, {6.3, 8.2}, {9.1, 11.2}} // the keyframes are at 3, 6 and 9
	for _, src := range []struct {
		name, file, video string
		args              []string
		codec             string // after cutting out parts
		off               float64
	}{
		{"phone", "a.mov", "", h264("-video_track_timescale", "600"), "h264", 0.03},
		{"hevc", "a.mov", "", hevc("0"), "hevc", 0.03},
		{"hevc that has to be encoded", "a.mov", "", hevc("1"), "h264", 0.03},
		{"uneven", "a.mov", ",select='not(eq(mod(n\\,7)\\,3))'", h264("-fps_mode", "vfr", "-video_track_timescale", "600"), "h264", 0.08}, // some flashes begin a picture late
		{"late sound", "a.mp4", "", h264("-af", "aselect='gte(t,0.3)'"), "h264", 0.03},
		{"gap", "a.mp4", "", h264("-af", "aselect='not(between(t,2.7,3.3))'"), "h264", 0.03},
		{"does not start at 0", "a.mkv", "", h264("-output_ts_offset", "1.4"), "h264", 0.03},
	} {
		t.Run(src.name, func(t *testing.T) {
			t.Parallel()
			p := clapper(t, tool, src.file, src.video, src.args...)
			check := func(what, f string, flashes int) {
				t.Helper()
				seen, beeps, heard := claps(t, tool, f)
				if src.name == "uneven" { // its keyframes are elsewhere
					flashes = len(seen)
				}
				if len(seen) != flashes || len(beeps) != flashes || len(heard) != flashes {
					t.Errorf("%s: %d flashes and %d beeps in place of %d: %.2f, %.2f", what, len(seen), len(beeps), flashes, seen, beeps)
					return
				}
				for n := range seen {
					if math.Abs(beeps[n]-seen[n]) > src.off || math.Abs(heard[n]-seen[n]) > src.off {
						t.Errorf("%s: the flash at %.3f s beeps at %.3f, or at %.3f without looking at the times", what, seen[n], beeps[n], heard[n])
					}
				}
			}
			for _, x := range []struct {
				name    string
				r       edit.Recipe
				flashes int
			}{
				{"cut", edit.Recipe{Parts: parts}, 7},
				{"exact", edit.Recipe{Exact: true, Parts: parts}, 7},
				{"faster", edit.Recipe{Speed: 1.5, Parts: [][2]float64{{0, 6.2}, {7, 11.2}}}, 10},
				{"trim", edit.Recipe{Parts: [][2]float64{{6.3, 11.2}}}, 5},
			} {
				out := filepath.Join(t.TempDir(), "o"+Ext(x.r, p))
				if err := tool.Edit(ctx, p, out, x.r, nil); err != nil {
					t.Errorf("%s: %v", x.name, err)
					continue
				}
				check(x.name, out, x.flashes)
				if err := tool.InStep(ctx, p, out, x.r); err != nil {
					t.Errorf("%s: %v", x.name, err)
				}
				if x.name != "cut" {
					continue
				}
				if c, _ := tool.Probe(ctx, out); c.Codec != src.codec {
					t.Errorf("cutting gave %s", c.Codec)
				}
				small := filepath.Join(t.TempDir(), "s.mp4")
				if err := tool.Shrink(ctx, out, small, Settings{Codec: "h264", Preset: "ultrafast", CRF: 28, Audio: "copy"}, nil); err != nil {
					t.Errorf("compressing: %v", err)
				}
				check("compressed", small, x.flashes)
			}
			small := filepath.Join(t.TempDir(), "s.mp4")
			if err := tool.Shrink(ctx, p, small, Settings{Codec: "h264", Preset: "ultrafast", CRF: 28, Audio: "copy"}, nil); err != nil {
				t.Errorf("compressing the original: %v", err)
			}
			check("the original, compressed", small, 12)
		})
	}
}

// TestSlipped moves the sound on purpose. Nothing may take the place of an original then.
func TestSlipped(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "a.mp4")
	// Louder and quieter without repeating itself, as music and voices are.
	loud := "aevalsrc='(0.1+0.4*pow(sin(t*1.7)*sin(t*2.9+1)*sin(t*0.71+2),2)*8)*(random(0)-0.5)':s=44100:c=stereo:d=40"
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30:d=40", "-f", "lavfi", "-i", loud, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac", src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	for _, x := range []struct {
		name   string
		filter string
		bad    bool
	}{
		{"as it was", "anull", false},
		{"quieter", "volume=0.3", false},
		{"late", "adelay=120:all=1", true},
		{"early", "atrim=start=0.3,asetpts=PTS-STARTPTS", true},
		{"drifting", "atempo=1.01", true},
		{"gone wrong half way", "aselect='not(between(t,15,15.5))',asetpts=N/SR/TB", true},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			out := filepath.Join(t.TempDir(), "b.mp4")
			if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-i", src, "-c:v", "copy", "-af", x.filter, "-c:a", "aac", "-b:a", "96k", out).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, b)
			}
			if err := tool.InStep(ctx, src, out, edit.Recipe{}); (err != nil) != x.bad {
				t.Errorf("it says %v", err)
			}
		})
	}
}

// TestInStepTurned cuts a video that was held upright, joins it with another, and
// compresses sound that ffmpeg's AAC encoder would never finish at 192 kbit/s.
func TestInStepTurned(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	flat := clapper(t, tool, "a.mp4", "", "-c:v", "libx264", "-preset", "veryfast", "-g", "45", "-sc_threshold", "0", "-pix_fmt", "yuv420p", "-c:a", "aac", "-af", "aselect='not(between(t,2.7,3.3))',agate=threshold=0.05:range=0")
	p := filepath.Join(t.TempDir(), "turned.mp4")
	if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-display_rotation", "90", "-i", flat, "-c", "copy", p).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	check := func(what, f string, flashes int) {
		t.Helper()
		c, err := tool.Probe(ctx, f)
		if err != nil || c.W != 180 || c.H != 320 {
			t.Errorf("%s: %d by %d, %v", what, c.W, c.H, err)
		}
		seen, beeps, heard := claps(t, tool, f)
		if len(seen) != flashes || len(beeps) != flashes || len(heard) != flashes {
			t.Fatalf("%s: %d flashes, %d beeps", what, len(seen), len(beeps))
		}
		for n := range seen {
			if math.Abs(beeps[n]-seen[n]) > 0.03 || math.Abs(heard[n]-seen[n]) > 0.03 {
				t.Errorf("%s: the flash at %.3f s beeps at %.3f, or %.3f", what, seen[n], beeps[n], heard[n])
			}
		}
	}
	cut := filepath.Join(t.TempDir(), "cut.mp4")
	if err := tool.Edit(ctx, p, cut, edit.Recipe{Parts: [][2]float64{{0, 2.2}, {6.3, 11.2}}}, nil); err != nil {
		t.Fatal(err)
	}
	check("cut", cut, 7)
	c, _ := tool.Probe(ctx, p)
	joined := filepath.Join(t.TempDir(), "joined.mp4")
	if err := tool.Join(ctx, []Clip{c, c}, joined, nil); err != nil {
		t.Fatal(err)
	}
	check("joined", joined, 24)
	small := filepath.Join(t.TempDir(), "small.mp4")
	if err := tool.Shrink(ctx, p, small, Settings{Codec: "h264", Preset: "ultrafast", CRF: 28, Audio: "aac"}, nil); err != nil {
		t.Fatal(err)
	}
	check("compressed", small, 12)
}
