package clip

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"iter"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Videos are encoded by the graphics card when it can, which is several times
// faster and leaves the processor free. What a computer can really do is only
// known by trying, so Detect encodes a few frames with each kind. Anything the
// card fails at later is done again by the processor.

// Engine is one way to encode on a graphics card.
type Engine struct {
	Kind   string          // as ffmpeg calls it: vaapi, nvenc, qsv, amf
	Device string          // Linux: which card
	Maker  string          // Linux: whose it is, as a number: AMD or Intel
	Codecs map[string]bool // h264, hevc, av1
}

var engines = map[string]string{"vaapi": "AMD or Intel graphics (VAAPI)", "nvenc": "NVIDIA graphics (NVENC)", "qsv": "Intel graphics (Quick Sync)", "amf": "AMD graphics (AMF)"}

func (e *Engine) String() string {
	if e == nil {
		return ""
	}
	return engines[e.Kind]
}

const amd, intel = "0x1002", "0x8086"

// maker says whose card it is, or nothing when that is not known.
func maker(card string) string {
	b, _ := os.ReadFile("/sys/class/drm/" + filepath.Base(card) + "/device/vendor")
	return strings.TrimSpace(string(b))
}

// Paced says whether the card can be told to go faster or slower. With VAAPI, the
// numbers for that mean something else for each maker.
func (e *Engine) Paced() bool {
	return e != nil && (e.Kind != "vaapi" || e.Maker == amd || e.Maker == intel)
}

// pace turns a preset of the processor's encoder into one of three speeds, as cards have
// few: 0 is fast, 1 balanced and 2 slow. The page works it out in the same way.
func pace(preset string) int {
	if n, err := strconv.Atoi(preset); err == nil { // AV1
		switch {
		case n > 8:
			return 0
		case n > 6:
			return 1
		}
		return 2
	}
	switch i := slices.Index(presets, preset); {
	case i > slices.Index(presets, "medium"):
		return 2
	case i >= slices.Index(presets, "fast"):
		return 1
	}
	return 0
}

// Makes lists the codecs that the card can make.
func (e *Engine) Makes() []string {
	l := []string{}
	if e != nil {
		for _, c := range []string{"h264", "hevc", "av1"} {
			if e.Codecs[c] {
				l = append(l, c)
			}
		}
	}
	return l
}

// Engine is nil when the processor does all the work.
func (t Tool) Engine() *Engine {
	if t.gpu == nil {
		return nil
	}
	return t.gpu.Load()
}

// Detect finds out what the graphics card can do. want is auto, off, or the
// name of one kind to try.
func (t Tool) Detect(ctx context.Context, want string) error {
	if want == "off" || !t.Ready() || t.gpu == nil {
		return nil
	}
	var l []Engine
	cards, _ := filepath.Glob("/dev/dri/renderD*")
	for _, c := range cards {
		l = append(l, Engine{Kind: "vaapi", Device: c, Maker: maker(c)})
	}
	if found, _ := filepath.Glob("/dev/nvidia[0-9]*"); len(found) > 0 || runtime.GOOS == "windows" {
		l = append(l, Engine{Kind: "nvenc"})
	}
	if runtime.GOOS == "windows" {
		l = append(l, Engine{Kind: "amf"}, Engine{Kind: "qsv"})
	}
	if want != "auto" && want != "" {
		if engines[want] == "" {
			return fmt.Errorf("the graphics setting %q must be auto, off, vaapi, nvenc, qsv or amf", want)
		}
		some := l[:0]
		for _, e := range l {
			if e.Kind == want {
				some = append(some, e)
			}
		}
		if l = some; len(l) == 0 {
			l = []Engine{{Kind: want}}
		}
	}
	var wg sync.WaitGroup
	why := make([]error, len(l))
	for i := range l {
		wg.Go(func() {
			l[i].Codecs = map[string]bool{}
			for _, c := range []string{"h264", "hevc", "av1"} {
				err := t.try(ctx, &l[i], c)
				if l[i].Codecs[c] = err == nil; c == "h264" && err != nil {
					why[i] = err
					return
				}
				if errors.Is(err, errDamaged) {
					log.Printf("%s: %v in %s, so the processor makes those", l[i].String(), err, strings.ToUpper(c))
				}
			}
		})
	}
	wg.Wait()
	for i := range l {
		if l[i].Codecs["h264"] {
			t.gpu.Store(&l[i])
			return nil
		}
		if runtime.GOOS != "windows" || want == l[i].Kind { // there is a card, so say why it is not used
			log.Printf("%s cannot be used: %v", l[i].String()+" "+l[i].Device, why[i])
		}
	}
	return nil
}

// try encodes a second with the card, and looks at what came out: drivers can
// make a file that is broken without saying so.
func (t Tool) try(ctx context.Context, e *Engine, codec string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "storedit-card-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	out, film := filepath.Join(dir, "a.mp4"), []string{"-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=1"}
	s := shot{in: [][]string{film}, w: 640, h: 360, total: 1, graph: "[0:0]null", spec: Spec{Codec: codec, Level: Good}}
	if _, err := t.output(ctx, t.FFmpeg, append([]string{"-v", "error", "-nostdin"}, s.args(e, false, out)...)...); err != nil {
		return err
	}
	if err := t.sound(ctx, s, out); err != nil {
		return err
	}
	return t.shows(ctx, film, out)
}

var errDamaged = errors.New("the picture comes out damaged")

// shows says whether a file shows the film that it was made from.
func (t Tool) shows(ctx context.Context, film []string, out string) error {
	const tiny = "scale=160:90:flags=area,format=yuv420p,gblur=1"
	b, err := t.output(ctx, t.FFmpeg, slices.Concat([]string{"-v", "error", "-nostdin"}, film, []string{"-i", "file:" + out,
		"-filter_complex", "[0:v:0]" + tiny + "[a];[1:v:0]" + tiny + "[b];[b][a]ssim=eof_action=endall:ts_sync_mode=nearest,metadata=print:file=-", "-f", "null", os.DevNull})...)
	if err != nil {
		return err
	}
	l, ok := likes(b)
	if !ok {
		return errors.New("it made no picture")
	}
	if l < broken {
		return fmt.Errorf("%w (%.2f alike)", errDamaged, l)
	}
	return nil
}

func (e *Engine) device() []string {
	if e.Kind != "vaapi" {
		return nil
	}
	return []string{"-init_hw_device", "vaapi=gpu:" + e.Device, "-filter_hw_device", "gpu"}
}

// decode lets the card read the video too. ffmpeg reads what it cannot by itself.
func (e *Engine) decode() []string {
	switch e.Kind {
	case "vaapi":
		return []string{"-hwaccel", "vaapi", "-hwaccel_device", "gpu"}
	case "nvenc":
		return []string{"-hwaccel", "cuda"}
	}
	return []string{"-hwaccel", "d3d11va"}
}

// upload ends the filters: it hands the pictures to the encoder.
func (e *Engine) upload(deep bool) string {
	f := "format=nv12"
	if deep {
		f = "format=p010le"
	}
	if e.Kind == "vaapi" {
		f += ",hwupload"
	}
	return f
}

// Level is how much of the picture to keep.
type Level int

const (
	Best Level = iota // edits: no difference to be seen
	High
	Good
	Small
)

// Spec says how to encode a video.
type Spec struct {
	Codec  string // h264, hevc, av1
	Level  Level
	Cap    int    // most bits a second for the picture, 0 for no limit
	Rate   int    // exactly this many bits a second instead of Level
	Keys   int    // a complete picture at least every so many frames
	Num    int    // a quality number in place of Level
	Deep   bool   // ten bits a colour, as HDR needs
	Preset string // how fast, in the words of the processor's encoder
	Tune   string // for the processor alone
}

// Quality numbers, where lower is better. They mean about the same for every encoder here.
var numbers = map[string][4]int{"h264": {18, 21, 24, 28}, "hevc": {20, 24, 27, 31}, "av1": {24, 30, 36, 44}, "vp9": {24, 31, 35, 42}}

func (e *Engine) args(s Spec) []string {
	n, rate, most := cmp.Or(s.Num, numbers[s.Codec][s.Level]), s.Rate, s.Rate*3/2
	if s.Cap > 0 && rate == 0 {
		rate, most = s.Cap*7/10, s.Cap
	}
	a := []string{"-c:v", s.Codec + "_" + e.Kind}
	num := strconv.Itoa
	speed := func(usual string, l ...string) string {
		if s.Preset == "" {
			return usual
		}
		return l[pace(s.Preset)]
	}
	switch e.Kind {
	case "vaapi":
		if s.Preset != "" && e.Maker == amd {
			// The lowest bit says that the others count, and the next two are the speed. 1 by itself
			// would turn on more than that. https://gitlab.freedesktop.org/mesa/mesa, vlVaQualityBits
			a = append(a, "-compression_level", speed("", "0", "3", "5"))
		} else if s.Preset != "" && e.Maker == intel {
			a = append(a, "-compression_level", speed("", "7", "4", "1"))
		}
		if s.Codec == "av1" {
			n *= 4 // counts to 255
		}
		if rate > 0 {
			a = append(a, "-rc_mode", "VBR")
		} else {
			a = append(a, "-rc_mode", "CQP", "-global_quality", num(n))
		}
	case "nvenc":
		a = append(a, "-preset", speed("p5", "p2", "p5", "p7"), "-tune", "hq", "-rc", "vbr")
		if rate == 0 {
			a = append(a, "-cq", num(n), "-b:v", "0")
		}
	case "qsv":
		a = append(a, "-preset", speed("medium", "veryfast", "medium", "veryslow"))
		if rate == 0 {
			a = append(a, "-global_quality", num(n))
		}
	case "amf":
		a = append(a, "-usage", "transcoding", "-quality", speed("quality", "speed", "balanced", "quality"))
		if rate > 0 {
			a = append(a, "-rc", "vbr_peak")
		} else if a = append(a, "-rc", "cqp", "-qp_i", num(n), "-qp_p", num(n)); s.Codec == "av1" {
			a[len(a)-1], a[len(a)-3] = num(n*4), num(n*4)
		}
	}
	if rate > 0 {
		a = append(a, "-b:v", num(rate), "-maxrate", num(most), "-bufsize", num(2*most))
	}
	return append(a, "-g", num(cmp.Or(s.Keys, 120)))
}

// wrap is what the video needs to go in a kind of file. e may be nil.
func (e *Engine) wrap(codec, ext string) []string {
	if codec != "hevc" || strings.EqualFold(ext, ".mkv") {
		return nil
	}
	a := []string{"-tag:v", "hvc1"} // or Apple devices do not play it
	if e != nil && e.Kind == "vaapi" {
		// AMD's driver writes other headers in the video than those it tells ffmpeg of, and
		// hvc1 keeps only the latter, which makes garbage. This adds those in the video as a
		// second description, and mend then takes the wrong one out.
		// https://gitlab.freedesktop.org/mesa/mesa/-/issues/17159
		a = append(a, "-bsf:v", "extract_extradata")
	}
	return a
}

// processor gives the arguments for encoding without a graphics card.
func processor(s Spec) []string {
	n, pix := strconv.Itoa(cmp.Or(s.Num, numbers[s.Codec][s.Level])), "yuv420p"
	if s.Deep {
		pix = "yuv420p10le"
	}
	var a []string
	switch s.Codec {
	case "h264":
		a = []string{"-c:v", "libx264", "-preset", cmp.Or(s.Preset, "veryfast")}
	case "hevc":
		a = []string{"-c:v", "libx265", "-preset", cmp.Or(s.Preset, "fast"), "-x265-params", "log-level=error"}
	case "av1":
		a = []string{"-c:v", "libsvtav1", "-preset", cmp.Or(s.Preset, "8"), "-g", "240"}
	case "vp9":
		a = []string{"-c:v", "libvpx-vp9", "-deadline", "good", "-cpu-used", cmp.Or(s.Preset, "4"), "-row-mt", "1"}
	}
	if s.Tune != "" {
		a = append(a, "-tune", s.Tune)
	}
	if s.Keys > 0 {
		a = append(a, "-g", strconv.Itoa(s.Keys))
	}
	if s.Rate > 0 {
		a = append(a, "-b:v", strconv.Itoa(s.Rate))
		if s.Codec == "h264" && s.Preset == "" {
			a[3] = "medium" // every bit counts
		}
		if s.Codec != "av1" { // it does not take these along with a fixed rate
			a = append(a, "-maxrate", strconv.Itoa(s.Rate*2), "-bufsize", strconv.Itoa(s.Rate*4))
		}
		return append(a, "-pix_fmt", pix)
	}
	a = append(a, "-crf", n, "-pix_fmt", pix)
	if s.Codec == "vp9" {
		a = append(a, "-b:v", "0") // or it is only a limit
	}
	if s.Cap > 0 && s.Codec != "av1" {
		a = append(a, "-maxrate", strconv.Itoa(s.Cap), "-bufsize", strconv.Itoa(2*s.Cap))
	}
	return a
}

// shot is a video to encode: what goes in and what happens to the picture.
type shot struct {
	in    [][]string // arguments of each file, ending in -i and its name
	graph string     // filters, ending in the open chain of the picture
	after string     // filters for the sound, making [a]; empty without sound
	w, h  int        // afterwards
	total float64    // seconds afterwards
	spec  Spec
	sound string   // bits a second
	plain bool     // only made smaller, which the card can do by itself
	large bool     // worth reading with the card
	extra []string // for the file that is made
	soft  bool     // not for the graphics card
	told  bool     // write what ffmpeg is asked to do in the log
	two   bool     // look at everything once before encoding, to spend a fixed size well
}

// render tries the graphics card first and the processor last.
func (t Tool) render(ctx context.Context, s shot, out string, done func(float64)) error {
	if e := t.Engine(); e != nil && e.Codecs[s.spec.Codec] && !s.two && !s.soft {
		ways := []string{"mixed"}
		if s.plain && e.Kind == "vaapi" {
			ways = []string{"whole", "mixed"}
		}
		for _, way := range ways {
			args := s.args(e, way == "whole", out)
			if s.told {
				tell(args)
			}
			err := t.run(ctx, args, s.total, done)
			if err == nil {
				err = t.sound(ctx, s, out)
			}
			if err == nil || ctx.Err() != nil || strings.Contains(err.Error(), "No space left") {
				return err
			}
			why, _, _ := strings.Cut(err.Error(), "\n")
			log.Printf("%s could not make this video (%s), trying another way: %s", e, way, why)
		}
	}
	if !s.two {
		args := s.args(nil, false, out)
		if s.told {
			tell(args)
		}
		return t.run(ctx, args, s.total, done)
	}
	notes := out + ".pass"
	defer func() {
		l, _ := filepath.Glob(notes + "*")
		for _, f := range l {
			os.Remove(f)
		}
	}()
	part := func(from, size float64) func(float64) {
		return func(p float64) {
			if done != nil {
				done(from + p*size)
			}
		}
	}
	one := s
	one.after, one.sound, one.extra = "", "", []string{"-an", "-pass", "1", "-passlogfile", notes, "-f", "null"}
	if err := t.run(ctx, append(one.args(nil, false, ""), "-"), s.total, part(0, 0.4)); err != nil {
		return err
	}
	s.extra = append([]string{"-pass", "2", "-passlogfile", notes}, s.extra...)
	args := s.args(nil, false, out)
	if s.told {
		tell(args)
	}
	return t.run(ctx, args, s.total, part(0.4, 0.6))
}

// tell writes a command in the log, ready to be tried by hand.
func tell(args []string) {
	l := []string{"ffmpeg"}
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " ;[]()'\"&|") {
			a = `"` + strings.ReplaceAll(a, `"`, `\"`) + `"`
		}
		l = append(l, a)
	}
	log.Print(strings.Join(l, " "))
}

// sound out whether the card made what was asked: some drivers round sizes up
// or stop early without saying so.
func (t Tool) sound(ctx context.Context, s shot, out string) error {
	if e := strings.ToLower(filepath.Ext(out)); s.spec.Codec == "hevc" && (e == ".mp4" || e == ".mov") {
		if err := mend(out); err != nil {
			return err
		}
	}
	c, err := t.Probe(ctx, out)
	if err != nil {
		return err
	}
	if c.W != s.w || c.H != s.h || c.Length < s.total*0.95-0.5 {
		return fmt.Errorf("it made %d by %d and %.1f s in place of %d by %d and %.1f s", c.W, c.H, c.Length, s.w, s.h, s.total)
	}
	return plays(out)
}

// plays says whether browsers can read what ffmpeg can. An MP4 may describe its
// video more than once, for different parts of it. ffmpeg follows that, but
// browsers do not, and show garbage.
func plays(out string) error {
	if e := strings.ToLower(filepath.Ext(out)); e != ".mp4" && e != ".mov" {
		return nil
	}
	n, err := descriptions(out)
	if err == nil && n != 1 {
		err = fmt.Errorf("%w for browsers: it is described %d times", errDamaged, n)
	}
	return err
}

// descriptions counts how often an MP4 describes its first video track.
func descriptions(name string) (int, error) {
	f, err := os.Open(name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	for at := int64(0); at+8 <= fi.Size(); {
		var h [16]byte
		if _, err := f.ReadAt(h[:min(16, fi.Size()-at)], at); err != nil {
			return 0, err
		}
		l, head := int64(binary.BigEndian.Uint32(h[:])), int64(8)
		switch l {
		case 0:
			l = fi.Size() - at
		case 1:
			l, head = int64(binary.BigEndian.Uint64(h[8:])), 16
		}
		if l < head || l > fi.Size()-at {
			break // cut short
		}
		if string(h[4:8]) == "moov" && l < 256<<20 {
			b := make([]byte, l-head)
			if _, err := f.ReadAt(b, at+head); err != nil {
				return 0, err
			}
			for b := range boxes(b, "trak") {
				for m := range boxes(b, "mdia") {
					video, n := false, 0
					for h := range boxes(m, "hdlr") {
						video = len(h) >= 12 && string(h[8:12]) == "vide"
					}
					for i := range boxes(m, "minf") {
						for s := range boxes(i, "stbl") {
							for d := range boxes(s, "stsd") {
								if len(d) >= 8 {
									n = int(binary.BigEndian.Uint32(d[4:]))
								}
							}
						}
					}
					if video {
						return n, nil
					}
				}
			}
			break
		}
		at += l
	}
	return 0, errors.New("the file does not say what is in it")
}

// boxes goes through the parts of one kind in a part of an MP4.
func boxes(b []byte, kind string) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		for len(b) >= 8 {
			l := int64(binary.BigEndian.Uint32(b))
			if l < 8 || l > int64(len(b)) || string(b[4:8]) == kind && !yield(b[8:l]) {
				return
			}
			b = b[l:]
		}
	}
}

func (s shot) args(e *Engine, whole bool, out string) []string {
	var a []string
	if e != nil {
		a = e.device()
	}
	for _, in := range s.in {
		if e != nil && (whole || s.large && len(s.in) == 1) {
			a = append(a, e.decode()...)
			if whole {
				a = append(a, "-hwaccel_output_format", "vaapi", "-extra_hw_frames", "8")
			}
		}
		a = append(a, in...)
	}
	graph := s.graph
	switch {
	case whole:
		graph = fmt.Sprintf("[0:v:0]scale_vaapi=w=%d:h=%d:format=nv12:mode=hq", s.w, s.h)
	case e != nil:
		graph += "," + e.upload(s.spec.Deep)
	case s.spec.Deep:
		graph += ",format=yuv420p10le"
	default:
		graph += ",format=yuv420p"
	}
	graph += "[v]"
	if s.after != "" {
		graph += ";" + s.after
	}
	a = append(a, "-filter_complex", graph, "-map", "[v]")
	if s.after != "" {
		a = append(a, "-map", "[a]", "-c:a", "aac", "-b:a", cmp.Or(s.sound, "192k"))
	}
	if e != nil {
		a = append(a, e.args(s.spec)...)
	} else {
		a = append(a, processor(s.spec)...)
	}
	a = append(a, e.wrap(s.spec.Codec, filepath.Ext(out))...)
	a = append(a, s.extra...)
	if out == "" {
		return a
	}
	return append(a, finish(out)...)
}

// Brake pauses the ffmpeg that is running and lets it go on.
type Brake struct {
	mu  sync.Mutex
	on  bool
	now *os.Process
}

func (b *Brake) Set(on bool) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.on == on {
		return
	}
	if b.on = on; b.now != nil {
		hold(b.now, on)
	}
}

func (b *Brake) watch(p *os.Process) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.now = p; p != nil && b.on {
		hold(p, true)
	}
}

type gpu = atomic.Pointer[Engine]
