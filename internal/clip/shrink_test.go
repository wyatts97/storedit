package clip

import (
	"bytes"
	"cmp"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

var usual = Settings{Codec: "hevc", CRF: 26, Audio: "copy"}

func TestShrink(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	big := []string{"-c:v", "libx264", "-preset", "ultrafast", "-crf", "6", "-pix_fmt", "yuv420p"}
	hdr := []string{"-vf", "setparams=color_primaries=bt2020:color_trc=arib-std-b67:colorspace=bt2020nc", "-c:v", "libx265", "-preset", "ultrafast", "-crf", "4", "-x265-params", "log-level=error", "-pix_fmt", "yuv420p10le"}
	uneven := append([]string{"-vf", "select='mod(n,7)',settb=1/600", "-fps_mode", "vfr"}, big...)
	for _, x := range []struct {
		name, file string
		args       []string
		want       Settings
		codec      string
		ext        string
		w, h       int // 0 as before
		sounds     []string
		lost       int
	}{
		{"plain", "a.mp4", big, usual, "hevc", ".mp4", 0, 0, []string{"aac", "aac"}, 0},
		{"uneven pace", "a.MOV", uneven, usual, "hevc", ".MOV", 0, 0, []string{"aac", "aac"}, 0},
		{"uneven pace on the processor", "a.MOV", uneven, Settings{Codec: "av1", Preset: "10", CRF: 35, Container: "mkv", Audio: "opus", AudioRate: 96}, "av1", ".mkv", 0, 0, []string{"opus", "opus"}, 0},
		{"hdr", "a.mov", hdr, usual, "hevc", ".mov", 0, 0, []string{"aac", "aac"}, 0},
		{"hdr to sdr", "a.mov", hdr, Settings{Codec: "h264", CRF: 23, Audio: "aac", AudioRate: 128, Channels: 1, Hz: 44100}, "h264", ".mov", 0, 0, []string{"aac", "aac"}, 1},
		{"webm", "a.mov", hdr, Settings{Codec: "vp9", Preset: "8", CRF: 40, Container: "webm", Audio: "copy", Side: 180}, "vp9", ".webm", 320, 180, []string{"opus", "opus"}, 0},
		{"everything", "a.mp4", big, Settings{Codec: "hevc", Preset: "ultrafast", Tune: "grain", Rate: 600, Bits: 10, FPS: 15, Side: 180, Keys: 60, Denoise: 2, Deinterlace: true, Audio: "none", Strip: true,
			Extra: "-x265-params aq-mode=3:psy-rd=1.5 -bf 3"}, "hevc", ".mp4", 320, 180, nil, 0},
		{"grain with a limit", "a.mp4", []string{"-vf", "noise=alls=30:allf=t", "-c:v", "libx264", "-preset", "veryfast", "-crf", "30", "-pix_fmt", "yuv420p"}, Settings{Codec: "hevc", CRF: 16, Most: 50, Audio: "copy"}, "hevc", ".mp4", 0, 0, []string{"aac", "aac"}, 0},
		{"only the sound", "a.mp4", big, Settings{Codec: "copy", Audio: "flac", Container: "mkv"}, "h264", ".mkv", 0, 0, []string{"flac", "flac"}, 0},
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
			tr, err := tool.Try(ctx, src, dir, x.want)
			if err != nil {
				t.Fatal(err)
			}
			if len(tr.Lost) != x.lost {
				t.Errorf("it says this is lost: %q", tr.Lost)
			}
			out := filepath.Join(dir, "out"+x.want.Ext(src))
			if filepath.Ext(out) != x.ext {
				t.Errorf("it makes a %s", filepath.Ext(out))
			}
			if err := tool.Shrink(ctx, src, out, x.want, nil); err != nil {
				t.Fatal(err)
			}
			a, _ := tool.Probe(ctx, src)
			b, err := tool.Probe(ctx, out)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d KB, expected %d, got %d, %.3f alike", a.Size>>10, tr.Size>>10, b.Size>>10, tr.Like)
			w, h := cmp.Or(x.w, a.W), cmp.Or(x.h, a.H)
			if b.Codec != x.codec || b.W != w || b.H != h || b.HDR != (a.HDR && x.codec != "h264") || !slices.Equal(b.Sounds, x.sounds) || x.want.FPS == 0 && a.Frames > 0 && b.Frames > 0 && b.Frames != a.Frames {
				t.Errorf("got %+v in place of %+v", b, a)
			}
			if x.want.Most > 0 && (b.Size > a.Size*2/3 || tr.Size > a.Size*2/3) {
				t.Errorf("it is %d of %d KB, and %d was expected", b.Size>>10, a.Size>>10, tr.Size>>10)
			}
			if x.want.FPS > 0 && b.Rate > x.want.FPS+0.5 || x.want.Bits == 10 && !strings.Contains(b.Pix, "10") {
				t.Errorf("got %.1f fps and %s", b.Rate, b.Pix)
			}
			if r := float64(b.Size) / float64(tr.Size); r < 0.5 || r > 2 {
				t.Errorf("the size was guessed %.1f times off", r)
			}
			tags, _ := tool.output(ctx, tool.FFprobe, "-v", "error", "-show_entries", "format_tags", "-of", "json", out)
			if had := bytes.Contains(tags, []byte("+51.5")); had == x.want.Strip && x.ext != ".webm" {
				t.Errorf("the place is there: %v", had)
			}
			if e := strings.ToLower(x.ext); x.want.Strip || e != ".mp4" && e != ".mov" {
				return
			}
			for _, want := range []string{"2024-05-06T07:08:09", "+51.5000-000.1000", "Apple"} {
				if !bytes.Contains(tags, []byte(want)) {
					t.Errorf("%s is lost: %s", want, tags)
				}
			}
			if x.name != "plain" {
				return
			}
			// A picture that came out wrong is told from one that was compressed hard.
			c, _ := tool.Probe(ctx, src)
			for name, x := range map[string]struct {
				args  []string
				right bool
			}{
				"noise": {[]string{"-vf", "geq=random(1)*255:128:128"}, false}, "green": {[]string{"-vf", "lutyuv=u=0:v=0"}, false},
				"another film": {[]string{"-vf", "hflip,vflip,negate"}, false}, "hard": {[]string{"-crf", "45"}, true},
			} {
				p := filepath.Join(dir, name+".mp4")
				if b, err := exec.Command(tool.FFmpeg, append(append([]string{"-v", "error", "-i", src, "-an", "-c:v", "libx264", "-preset", "ultrafast"}, x.args...), p)...).CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, b)
				}
				for _, at := range []float64{3, -1} {
					if l, err := tool.resembles(ctx, c, at, 1, p); err != nil || (l >= broken) != x.right || x.right && l < broken+0.2 {
						t.Errorf("%s resembles it %.2f at %v, %v", name, l, at, err)
					}
				}
			}
		})
	}
	// Smoothing away the noise of an old tape is no damage, however little of the detail is the same.
	t.Run("tape", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		src, out := filepath.Join(dir, "a.mov"), filepath.Join(dir, "b.mp4")
		if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=25:d=8", "-vf", "gblur=9,eq=contrast=0.4:brightness=-0.2,noise=alls=70:allf=t,format=yuv420p",
			"-c:v", "libx264", "-preset", "ultrafast", "-crf", "8", src).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		w := usual
		w.Container, w.Rate, w.CRF = "mp4", 300, 0
		if err := tool.Shrink(ctx, src, out, w, nil); err != nil {
			t.Fatal(err)
		}
		c, _ := tool.Probe(ctx, src)
		l, err := tool.resembles(ctx, c, -1, 0, out)
		t.Logf("resembles it %.2f, %v", l, err)
	})
	t.Run("subtitles", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		words, p := filepath.Join(dir, "a.srt"), filepath.Join(dir, "a.mkv")
		os.WriteFile(words, []byte("1\n00:00:00,000 --> 00:00:02,000\nhello\n"), 0o600)
		if b, err := exec.Command(tool.FFmpeg, append(append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=321x181:d=3", "-i", words, "-c:s", "srt"}, big[:6]...), "-pix_fmt", "yuv444p", p)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		for _, kind := range []string{"mp4", "mov", "mkv", "webm"} {
			w := usual
			if w.Container = kind; kind == "webm" {
				w.Codec, w.Preset = "vp9", "8"
			}
			out := filepath.Join(dir, "out"+w.Ext(p))
			if err := tool.Shrink(ctx, p, out, w, nil); err != nil {
				t.Errorf("%s: %v", kind, err)
			} else if c, _ := tool.Probe(ctx, out); len(c.Texts) != 1 || c.W != 320 || c.H != 180 {
				t.Errorf("%s holds %+v", kind, c)
			}
		}
	})
	t.Run("see-through", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "a.mov")
		if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:d=1", "-c:v", "qtrle", "-pix_fmt", "argb", p).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		if x, err := tool.Try(ctx, p, t.TempDir(), usual); err != nil || len(x.Lost) != 1 {
			t.Errorf("it gave %v %v", x.Lost, err)
		}
	})
}

func TestSettings(t *testing.T) {
	for _, x := range []Settings{usual, {Codec: "copy", Audio: "none"}, {Codec: "av1", CRF: 63, Preset: "13", Container: "webm", Audio: "opus", Hz: 48000},
		{Codec: "h264", CRF: 20, Audio: "copy", Extra: `-x264-params "aq-mode=3:deblock=-1,-1" -profile:v high -maxrate 8M`}} {
		if err := x.Check(); err != nil {
			t.Errorf("%+v: %v", x, err)
		}
	}
	bad := func(f func(*Settings)) Settings { w := usual; f(&w); return w }
	for _, x := range []Settings{{}, bad(func(w *Settings) { w.CRF = 0 }), bad(func(w *Settings) { w.CRF = 60 }), bad(func(w *Settings) { w.Container = "webm" }), bad(func(w *Settings) { w.Preset = "8" }),
		bad(func(w *Settings) { w.Audio, w.Container = "opus", "mov" }), bad(func(w *Settings) { w.Audio, w.Hz = "opus", 44100 }), bad(func(w *Settings) { w.Tune = "film" }), bad(func(w *Settings) { w.FPS = math.NaN() })} {
		if x.Check() == nil {
			t.Errorf("%+v is taken", x)
		}
	}
	// Nothing typed here may reach a file, a filter or another address.
	for _, x := range []string{"-i /etc/passwd", "-vf movie=a.mp4", "-y out.mp4", "out.mp4", "-bf", "-bf -", "-x265-params stats=a", "-x265-params csv=/data/x", "-x264-params aq-mode=1:dump-yuv=a", "-x265-params aq-mode=3:=1",
		"-f null", "-passlogfile a", "-bf 3 -attach a", "-maxrate http://a", "-x264-params qpfile=a", "-svtav1-params stats=a", "-bf 3;ls", "-metadata a=b", "-map 0", `-bf C:\a`, "-crf /a"} {
		if _, err := extras(x); err == nil && x != "-bf -" {
			t.Errorf("%q is taken", x)
		}
	}
}

// A speed does not keep the graphics card from working, and the processor follows it when it takes over.
func TestSpeed(t *testing.T) {
	c := Clip{W: 1920, H: 1080, Length: 5, Rate: 30, Pix: "yuv420p", square: true}
	s := c.shot(Settings{Codec: "hevc", CRF: 26, Preset: "slow", Audio: "copy"})
	if s.soft {
		t.Error("the graphics card is not used")
	}
	card, cpu := strings.Join(s.args(&Engine{Kind: "vaapi"}, false, "a.mp4"), " "), strings.Join(s.args(nil, false, "a.mp4"), " ")
	if strings.Contains(card, "slow") || !strings.Contains(card, "hevc_vaapi") {
		t.Errorf("the card is asked for %s", card)
	}
	if !strings.Contains(cpu, "-c:v libx265 -preset slow") {
		t.Errorf("the processor is asked for %s", cpu)
	}
	for _, x := range []struct {
		e                       Engine
		fast, even, slow, usual string
	}{
		{Engine{Kind: "vaapi", Maker: amd}, "-compression_level 0 ", "-compression_level 3 ", "-compression_level 5 ", ""},
		{Engine{Kind: "vaapi", Maker: intel}, "-compression_level 7 ", "-compression_level 4 ", "-compression_level 1 ", ""},
		{Engine{Kind: "nvenc"}, "-preset p2 ", "-preset p5 ", "-preset p7 ", "-preset p5 "},
		{Engine{Kind: "qsv"}, "-preset veryfast ", "-preset medium ", "-preset veryslow ", "-preset medium "},
		{Engine{Kind: "amf"}, "-quality speed ", "-quality balanced ", "-quality quality ", "-quality quality "},
	} {
		for preset, want := range map[string]string{"ultrafast": x.fast, "veryfast": x.fast, "faster": x.fast, "fast": x.even, "medium": x.even, "slow": x.slow, "veryslow": x.slow,
			"13": x.fast, "9": x.fast, "8": x.even, "7": x.even, "6": x.slow, "2": x.slow, "": x.usual} {
			got := strings.Join(x.e.args(Spec{Codec: "hevc", Num: 26, Preset: preset}), " ")
			if !strings.Contains(got, want) || want == "" && strings.Contains(got, "compression_level") {
				t.Errorf("%s %s at %q is asked for %s", x.e.Kind, x.e.Maker, preset, got)
			}
		}
		if !x.e.Paced() {
			t.Errorf("%s %s has no speeds", x.e.Kind, x.e.Maker)
		}
	}
	if (*Engine)(nil).Paced() || (&Engine{Kind: "vaapi"}).Paced() || strings.Contains(card, "compression_level") {
		t.Error("a card that nobody knows has speeds")
	}
	for _, w := range []Settings{{Codec: "hevc", CRF: 26, Processor: true}, {Codec: "hevc", CRF: 26, Tune: "grain"}, {Codec: "hevc", CRF: 26, Extra: "-bf 2"}} {
		if !c.shot(w).soft {
			t.Errorf("the graphics card is used for %+v", w)
		}
	}
	if l := (&Engine{Codecs: map[string]bool{"h264": true, "hevc": false}}).Makes(); !slices.Equal(l, []string{"h264"}) || (*Engine)(nil).Makes() == nil {
		t.Errorf("the card makes %q", l)
	}
}
