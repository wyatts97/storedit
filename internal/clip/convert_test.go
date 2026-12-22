package clip

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"storedit/internal/edit"
)

func TestBudget(t *testing.T) {
	uhd := Clip{W: 3840, H: 2160, Rate: 60, Audio: true}
	for _, x := range []struct {
		name    string
		seconds float64
		w       Want
		side    int
		fps     float64
		fails   bool
	}{
		{"a minute in 20 MB", 60, Want{Format: "h264", Fit: 20e6}, 1080, 30, true},
		{"half a minute in 50 MB", 30, Want{Format: "h264", Fit: 50e6}, 1440, 60, true},
		{"ten minutes in 20 MB", 600, Want{Format: "h264", Fit: 20e6}, 240, 60, true},
		{"a size of one's own", 60, Want{Format: "h264", Fit: 20e6, Side: 480}, 480, 60, true},
		{"three hours in 5 MB", 10800, Want{Format: "h264", Fit: 5e6}, 0, 0, false},
	} {
		c := uhd
		c.Length = x.seconds
		rate, sound, side, fps, err := budget(c, x.w)
		if (err == nil) != x.fails {
			t.Errorf("%s: %v", x.name, err)
			continue
		}
		t.Logf("%s: %d kbit/s picture, %d sound, %d lines, %.0f fps", x.name, rate/1000, sound/1000, side, fps)
		if err == nil && float64(rate+sound)*x.seconds/8 > float64(x.w.Fit) {
			t.Errorf("%s: %d bits a second do not fit", x.name, rate+sound)
		}
		if err == nil && x.w.Side > 0 && side != x.w.Side {
			t.Errorf("%s: %d lines", x.name, side)
		}
	}
}

func size(t *testing.T, p string) int64 {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

func TestConvert(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	noisy := make10(t, tool, "big.mp4", "-vf", "noise=alls=40:allf=t", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "12", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-metadata", "location=+51.5-000.1/", "-metadata", "title=secret", "-movflags", "use_metadata_tags")
	plain := make10(t, tool, "plain.mp4")
	mkv := make10(t, tool, "in.mkv", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "libopus")
	for _, x := range []struct {
		name, src string
		w         Want
		codec     string
		W, H      int
	}{
		{"fit", noisy, Want{Format: "h264", Fit: 2e6}, "h264", 0, 0},
		{"fit hevc", noisy, Want{Format: "hevc", Fit: 1e6, Side: 240}, "hevc", 426, 240},
		{"smaller", plain, Want{Format: "h264", Level: Good, Side: 180}, "h264", 320, 180},
		{"never larger", plain, Want{Format: "hevc", Level: Small, Side: 1080}, "hevc", 640, 360},
		{"av1", plain, Want{Format: "av1", Level: Small, Side: 180}, "av1", 320, 180},
		{"same", mkv, Want{Format: "same"}, "h264", 640, 360},
		{"gif", plain, Want{Format: "gif", Side: 120}, "gif", 214, 120},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			if err := x.w.Check(); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(t.TempDir(), "out"+x.w.Ext())
			if err := tool.Convert(ctx, x.src, out, x.w, nil); err != nil {
				t.Fatal(err)
			}
			c, err := tool.Probe(ctx, out)
			if err != nil || c.Codec != x.codec || math.Abs(c.Length-10) > 0.2 || x.W > 0 && (c.W != x.W || c.H != x.H) {
				t.Fatalf("got %+v, %v", c, err)
			}
			if n := size(t, out); x.w.Fit > 0 && (n > x.w.Fit || n < x.w.Fit*8/10) {
				t.Errorf("%d bytes do not fit in %d, or waste it", n, x.w.Fit)
			}
			if b, _ := os.ReadFile(out); strings.Contains(string(b), "secret") || strings.Contains(string(b), "+51.5") {
				t.Error("the copy still says where it was made")
			}
		})
	}
	t.Run("light", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out.mp4")
		if err := tool.Light(ctx, noisy, out, nil); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(out); strings.Contains(string(b), "secret") || strings.Contains(string(b), "+51.5") {
			t.Error("the copy for a link still says where it was made")
		}
	})
	var small Already
	if err := tool.Convert(ctx, plain, filepath.Join(t.TempDir(), "out.mp4"), Want{Format: "h264", Fit: 900e6}, nil); !errors.As(err, &small) {
		t.Errorf("a video that fits already gave %v", err)
	}
}

// Whether real HDR looks right is for eyes to judge. This is about what is asked of ffmpeg, and what comes out.
func TestSDR(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	tool.gpu.Store(&Engine{Kind: "vaapi", Device: "/dev/dri/none", Codecs: map[string]bool{"h264": true}}) // must be left alone
	hdr := make10(t, tool, "hdr.mp4", "-t", "2", "-vf", "setparams=color_primaries=bt2020:color_trc=smpte2084:colorspace=bt2020nc", "-c:v", "libx265", "-preset", "ultrafast",
		"-x265-params", "log-level=error", "-pix_fmt", "yuv420p10le", "-c:a", "aac")
	if c, err := tool.Probe(ctx, hdr); err != nil || !c.HDR {
		t.Fatalf("the test film is not HDR: %+v, %v", c, err)
	}
	var said bytes.Buffer
	log.SetOutput(&said)
	defer log.SetOutput(os.Stderr)
	for side, high := range map[int]int{0: 360, 180: 180} {
		said.Reset()
		w, out := Want{Format: "sdr", Side: side}, filepath.Join(t.TempDir(), "out.mp4")
		if err := cmp.Or(w.Check(), tool.Convert(ctx, hdr, out, w, nil)); err != nil {
			t.Fatal(err)
		}
		c, err := tool.Probe(ctx, out)
		if err != nil || c.HDR || c.Codec != "h264" || c.Pix != "yuv420p" || c.colours != "bt709" || c.H != high || !c.Audio || math.Abs(c.Length-2) > 0.1 {
			t.Errorf("got %+v, %v", c, err)
		}
		for _, x := range []string{"zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p",
			"-c:v libx264 -preset slow -crf 19", "-c:a aac -b:a 128k", "-movflags +faststart"} {
			if !strings.Contains(said.String(), x) {
				t.Errorf("not asked for %s: %s", x, said.String())
			}
		}
		if strings.Contains(said.String(), "vaapi") {
			t.Error("the graphics card was used")
		}
	}
	var no Already
	if err := tool.Convert(ctx, make10(t, tool, "plain.mp4"), filepath.Join(t.TempDir(), "out.mp4"), Want{Format: "sdr"}, nil); !errors.As(err, &no) {
		t.Errorf("a video without HDR gave %v", err)
	}
	if (Want{Format: "sdr", Fit: 20e6}).Check() == nil {
		t.Error("it cannot be made to fit a size")
	}
}

// Runs only where there is a graphics card that can encode.
func TestGraphicsCard(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	if err := tool.Detect(ctx, "nonsense"); err == nil {
		t.Error("a kind that does not exist was accepted")
	}
	if err := tool.Detect(ctx, "auto"); err != nil {
		t.Fatal(err)
	}
	src := make10(t, tool, "a.mp4")
	e := tool.Engine()
	if e == nil {
		t.Skip("no graphics card can encode here")
	}
	t.Logf("%s: %v", e, e.Codecs)
	for codec := range e.Codecs {
		if !e.Codecs[codec] {
			continue
		}
		for name, spec := range map[string]Spec{"level": {Codec: codec, Level: Good}, "rate": {Codec: codec, Rate: 900_000}, "cap": {Codec: codec, Level: Good, Cap: 900_000}} {
			c, err := tool.Probe(ctx, src)
			if err != nil {
				t.Fatal(err)
			}
			s, out := resize(c, 180, 0, spec), filepath.Join(t.TempDir(), "o.mp4")
			s.large = true
			if err := tool.run(ctx, s.args(e, false, out), 10, nil); err != nil {
				t.Errorf("%s %s: %v", codec, name, err)
				continue
			}
			if err := tool.sound(ctx, s, out); err != nil {
				t.Errorf("%s %s: %v", codec, name, err)
			}
			if d := apart(frame(t, tool, out, 3), frame(t, tool, src, 3), func(x, y int) (int, int) { return 2 * x, 2 * y }); d > 14 {
				t.Errorf("%s %s: the picture is off by %.1f", codec, name, d)
			}
			if n := size(t, out); name != "level" && n > 1_900_000 {
				t.Errorf("%s %s: %d bytes", codec, name, n)
			}
		}
	}
}

// A card that stops working must not stop the work.
// AMD's driver tells ffmpeg of other headers than those it writes in the video.
// This makes such a file by putting the headers of one encoding on another.
func TestWrongHeaders(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	dir, ctx := t.TempDir(), context.Background()
	film := []string{"-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=2"}
	run := func(args ...string) {
		t.Helper()
		if b, err := exec.Command(tool.FFmpeg, append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	var b [2][]byte
	var at, n [2]int
	for i := range b {
		p := filepath.Join(dir, "a.mp4")
		run(append(film, "-pix_fmt", "yuv420p", "-c:v", "libx265", "-preset", "fast", "-tag:v", "hev1", "-x265-params", fmt.Sprintf("log-level=none:info=0:repeat-headers=1:keyint=30:signhide=%d", i), p)...)
		b[i], _ = os.ReadFile(p)
		at[i] = bytes.Index(b[i], []byte("hvcC"))
		n[i] = int(binary.BigEndian.Uint32(b[i][at[i]-4:])) - 4
	}
	if n[0] != n[1] {
		t.Skip("this x265 writes headers of another length")
	}
	copy(b[0][at[0]:], b[1][at[1]:at[1]+n[1]])
	src := filepath.Join(dir, "driver.mp4")
	os.WriteFile(src, b[0], 0o600)
	const raw = "hevc_mp4toannexb" // as encoders write it
	bad, twice := filepath.Join(dir, "bad.mp4"), filepath.Join(dir, "twice.mp4")
	run("-i", src, "-c", "copy", "-tag:v", "hvc1", "-bsf:v", raw, bad)
	if err := tool.shows(ctx, film, bad); !errors.Is(err, errDamaged) {
		t.Errorf("the damage is not seen: %v", err)
	}
	// ffmpeg reads this one well, and browsers do not.
	run("-i", src, "-c", "copy", "-tag:v", "hvc1", "-bsf:v", raw+",extract_extradata", "-movflags", "+faststart", twice)
	if err := tool.shows(ctx, film, twice); err != nil {
		t.Error(err)
	}
	if err := plays(twice); !errors.Is(err, errDamaged) {
		t.Errorf("a second description is not seen: %v", err)
	}
	// Taking the wrong one out changes nothing else: every picture and its moment stay.
	frames := func(p string) string {
		b, err := exec.Command(tool.FFmpeg, "-v", "error", "-i", p, "-f", "framemd5", "-").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return string(b)
	}
	was, large := frames(twice), size(t, twice)
	if err := mend(twice); err != nil {
		t.Fatal(err)
	}
	if err := cmp.Or(tool.shows(ctx, film, twice), plays(twice)); err != nil {
		t.Error(err)
	}
	if frames(twice) != was || size(t, twice) != large {
		t.Error("mending changed the video")
	}
	// One that is good already is left alone.
	b1, _ := os.ReadFile(twice)
	if err := mend(twice); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(twice); !bytes.Equal(b1, b2) {
		t.Error("a good file was changed")
	}
	if args := (&Engine{Kind: "vaapi"}).wrap("hevc", ".mp4"); !slices.Contains(args, "extract_extradata") {
		t.Errorf("made with %q", args)
	}
}

func TestCardFails(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	tool.gpu.Store(&Engine{Kind: "vaapi", Device: "/dev/dri/none", Codecs: map[string]bool{"h264": true}})
	src, out := make10(t, tool, "a.mp4"), filepath.Join(t.TempDir(), "out.mp4")
	if err := tool.Edit(context.Background(), src, out, edit.Recipe{Speed: 2}, nil); err != nil {
		t.Fatal(err)
	}
	if err := tool.Convert(context.Background(), src, out, Want{Format: "h264", Side: 180}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestBrake(t *testing.T) {
	tool := Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	src, out := make10(t, tool, "a.mp4"), filepath.Join(t.TempDir(), "out.mp4")
	if err := exec.Command(tool.FFmpeg, "-v", "error", "-stream_loop", "6", "-i", src, "-c", "copy", out).Run(); err != nil {
		t.Fatal(err)
	}
	tool.Brake.Set(true)
	end := make(chan error)
	go func() {
		end <- tool.Edit(context.Background(), out, filepath.Join(t.TempDir(), "slow.mp4"), edit.Recipe{Speed: 1.5}, func(float64) {})
	}()
	select {
	case err := <-end:
		t.Fatalf("it went on while paused: %v", err)
	case <-time.After(2 * time.Second):
	}
	for n := range 300 { // quick jobs come and go, and it must never be left frozen
		tool.Brake.Set(n%2 == 1)
		time.Sleep(time.Duration(n%4) * time.Millisecond)
	}
	tool.Brake.Set(false)
	select {
	case err := <-end:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Minute):
		t.Fatal("it stayed frozen")
	}
}
