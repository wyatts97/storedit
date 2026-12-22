package clip

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Compressing a video as someone asked. How good it looks is theirs to judge:
// a trial encodes a few moments and shows them beside the original. All that is
// insisted on is that the finished file is whole.

// broken is how little a picture that came out wrong resembles the original (see resembles).
// Heavy noise that was smoothed away gives 0.92, and a wrong colour or another film at most 0.4.
const broken = 0.6

// Trial is how a video would come out.
type Trial struct {
	Size    int64
	Seconds float64  // that making it would take
	Like    float64  // likeness, 0 when it was not measured
	Picture []byte   // JPEG: a piece of the original, and beside it the same piece afterwards
	Lost    []string // what the new file would not have
}

var seeThrough = regexp.MustCompile(`^(yuva|gbra|ya\d|argb|rgba|abgr|bgra|ayuv|vuya|pal8)`)

func (c Clip) deep() bool {
	return c.HDR || strings.Contains(c.Pix, "10") || strings.Contains(c.Pix, "12")
}

// hdr says whether the new file is HDR.
func (w Settings) hdr(c Clip) bool {
	return c.HDR && (w.Codec == "copy" || !w.SDR && w.Codec != "h264")
}

// lost lists what the new file would not have.
func (c Clip) lost(w Settings, t tracks) []string {
	l := t.lost
	if c.HDR && !w.hdr(c) {
		l = append(l, "HDR becomes SDR.")
	}
	if w.Codec != "copy" && seeThrough.MatchString(c.Pix) {
		l = append(l, "See-through parts are filled in.")
	}
	return l
}

func (c Clip) shrinks(w Settings, out string) error {
	if err := w.Check(); err != nil {
		return err
	}
	if c.Length <= 0 {
		return Already("It does not say how long it is.")
	}
	if kind := strings.ToLower(strings.TrimPrefix(filepath.Ext(out), ".")); w.Codec == "copy" && !slices.Contains(holds[kind].video, c.Codec) {
		return Already(fmt.Sprintf("Its video cannot go in a %s file as it is.", strings.ToUpper(kind)))
	}
	return nil
}

func (c Clip) shot(w Settings) shot {
	pw, ph := smaller(c.W, c.H, w.Side)
	extra, _ := extras(w.Extra)
	s := shot{in: [][]string{{"-i", "file:" + c.Path}}, w: pw, h: ph, total: c.Length, large: c.W*c.H >= 1920*1080,
		spec: Spec{Codec: w.Codec, Num: w.CRF, Rate: w.Rate * 1000, Keys: w.Keys, Preset: w.Preset, Tune: w.Tune,
			Deep: w.Codec != "h264" && (w.hdr(c) || w.Bits == 10 || w.Bits == 0 && c.deep())},
		// These mean something to the processor's encoders alone. A preset does too, but waits for
		// when the processor has to take over.
		soft: w.Processor || w.Tune != "" || len(extra) > 0}
	f := []string{}
	if w.Deinterlace {
		f = append(f, "bwdif=mode=send_frame:deint=interlaced")
	}
	if pw != c.W || ph != c.H {
		f = append(f, fmt.Sprintf("scale=%d:%d:flags=lanczos", pw, ph))
		if c.square {
			f = append(f, "setsar=1")
		}
	}
	switch w.Denoise {
	case 1:
		f = append(f, "hqdn3d=2:1.5:3:2.5")
	case 2:
		f = append(f, "hqdn3d=5:4:8:7")
	}
	if w.FPS > 0 && c.Rate > w.FPS+0.5 {
		f = append(f, "fps="+secs(w.FPS))
	} else { // phones do not take pictures at an even pace: keep the moment of each as it is
		s.extra = []string{"-enc_time_base:v", "demux", "-fps_mode", "vfr"}
	}
	if c.HDR && !w.hdr(c) {
		f = append(f, flatten)
	}
	s.graph = fmt.Sprintf("[0:%d]%s", c.video, strings.Join(append(f, "null"), ","))
	s.plain = len(f) == 0 && !c.HDR && c.Rotation == 0 && c.video == 0 && c.square && c.Pix == "yuv420p" && !s.spec.Deep
	s.extra = append(s.extra, extra...)
	return s
}

// same says whether the new pictures can be compared with the old ones, one by one.
func (w Settings) same(c Clip) bool {
	return w.Codec != "copy" && w.hdr(c) == c.HDR && !w.Deinterlace && (w.FPS == 0 || c.Rate <= w.FPS+0.5) && !seeThrough.MatchString(c.Pix)
}

// Shrink writes the compressed video to out, whose name ends in w.Ext, and
// makes sure that it is whole.
func (t Tool) Shrink(ctx context.Context, path, out string, w Settings, done func(float64)) error {
	c, err := t.Probe(ctx, path)
	if err == nil {
		err = c.shrinks(w, out)
	}
	if err != nil {
		return err
	}
	k := c.tracks(w, out)
	rest := append([]string{}, k.args...)
	if w.Strip {
		rest = append(rest, nameless...)
	} else {
		rest = append(rest, "-map_metadata", "0")
		if e := strings.ToLower(filepath.Ext(out)); e == ".mp4" || e == ".mov" {
			rest = append(rest, "-movflags", "+use_metadata_tags")
		}
	}
	part := func(p float64) {
		if done != nil {
			done(p * 0.97)
		}
	}
	s := c.shot(w)
	s.told = true
	if w.Codec == "copy" {
		s.w, s.h = c.W, c.H
		args := []string{"-i", "file:" + path, "-map", "0:" + strconv.Itoa(c.video), "-c:v", "copy"}
		if e := strings.ToLower(filepath.Ext(out)); c.Codec == "hevc" && (e == ".mp4" || e == ".mov") {
			args = append(args, "-tag:v", "hvc1")
		}
		args = append(append(args, rest...), finish(out)...)
		tell(args)
		err = t.run(ctx, args, c.Length, part)
	} else {
		if w.Most > 0 && w.Rate == 0 {
			dir := out + ".look"
			if err = os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			if s, _, err = t.settle(ctx, c, w, dir, false); err != nil {
				return err
			}
			s.told = true
		}
		s.extra = append(s.extra, rest...)
		err = t.render(ctx, s, out, part)
		if fi, e := os.Stat(out); err == nil && e == nil && w.Most > 0 && s.spec.Rate == 0 {
			if other := float64(c.Size) - c.picture() + float64(k.bits)*c.Length/8; float64(fi.Size())-other > 1.15*c.limit(w) { // the moments were easier than the rest
				s.spec.Rate = c.rate(w)
				err = t.render(ctx, s, out, part)
			}
		}
	}
	if err != nil {
		return err
	}
	err = t.stands(ctx, c, w, s, k.sound, out)
	if d := (Doubt{}); errors.As(err, &d) && w.Codec != "copy" && !s.soft && t.Engine() != nil && strings.HasPrefix(d.Why, "The picture") {
		log.Printf("%s Trying the processor.", d)
		s.soft = true // the graphics card may be to blame
		if err = t.render(ctx, s, out, part); err == nil {
			err = t.stands(ctx, c, w, s, k.sound, out)
		}
	}
	return err
}

// Doubt says that a file was made but may not be right. The file is there to be
// looked at, and the original must stay.
type Doubt struct {
	Why  string // for people
	Note string // for the log
}

func (d Doubt) Error() string { return d.Why + " " + d.Note }

// stands says whether a finished file is whole, as the original may be deleted.
// The answer is a Doubt when it does not seem to be.
func (t Tool) stands(ctx context.Context, c Clip, w Settings, s shot, sound int, out string) error {
	n, err := t.Probe(ctx, out)
	if err != nil {
		return err
	}
	paced := w.FPS > 0 && c.Rate > w.FPS+0.5 || w.Deinterlace
	why := ""
	switch {
	case math.Abs(n.Length-c.Length) > 0.5+c.Length/500:
		why = fmt.Sprintf("It lasts %.1f seconds in place of %.1f.", n.Length, c.Length)
	case len(n.Sounds) != sound:
		why = fmt.Sprintf("It has %d of %d sound tracks.", len(n.Sounds), sound)
	case !paced && c.Frames > 0 && n.Frames > 0 && math.Abs(float64(n.Frames-c.Frames)) > 2+float64(c.Frames)/200:
		why = fmt.Sprintf("It has %d pictures in place of %d.", n.Frames, c.Frames)
	case n.W != s.w || n.H != s.h:
		why = fmt.Sprintf("It is %d by %d in place of %d by %d.", n.W, n.H, s.w, s.h)
	case n.HDR != w.hdr(c):
		why = "Its HDR did not come out right."
	}
	if err := plays(out); why == "" && err != nil && w.Codec != "copy" {
		return Doubt{"It may not play in browsers.", err.Error()}
	}
	if why != "" {
		return Doubt{why, fmt.Sprintf("Made %+v from %+v", n, c)}
	}
	if !w.same(c) {
		return nil
	}
	at, size := c.moments(1)
	for _, a := range at {
		l, err := t.resembles(ctx, c, a, size, out)
		if err == nil && l >= broken {
			continue
		}
		// Some files are hard to jump around in. Going through both from the start settles it.
		all, bad := t.resembles(ctx, c, -1, 0, out)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Printf("%s looks %.2f like the original at %.1f s (%v) and %.2f as a whole (%v); below %.2f counts as damaged", filepath.Base(out), l, a, err, all, bad, broken)
		if bad != nil || all < broken {
			return Doubt{"The picture may be damaged.", fmt.Sprintf("It looks %.2f like the original (%v)", all, bad)}
		}
		return nil
	}
	return nil
}

// moments are where a video is looked at, and for how many seconds.
func (c Clip) moments(size float64) ([]float64, float64) {
	if c.Length < 6*size {
		size = min(size, c.Length)
		return []float64{(c.Length - size) / 2}, size
	}
	return []float64{0.15 * c.Length, 0.5 * c.Length, 0.8 * c.Length}, size
}

// picture is how many bytes of the file are its picture, as far as it says.
func (c Clip) picture() float64 {
	if c.Bits > 0 {
		return min(float64(c.Size), float64(c.Bits)*c.Length/8)
	}
	return float64(c.Size)
}

func (c Clip) limit(w Settings) float64 { return c.picture() * float64(w.Most) / 100 }
func (c Clip) rate(w Settings) int      { return max(50_000, int(c.limit(w)*0.97*8/c.Length)) }

// Try finds out how a video would come out. It writes what it needs into dir.
func (t Tool) Try(ctx context.Context, path, dir string, w Settings) (x Trial, err error) {
	t.Brake = nil // someone is waiting, and the queue may be paused
	c, err := t.Probe(ctx, path)
	out := "x" + w.Ext(path)
	if err == nil {
		err = c.shrinks(w, out)
	}
	if err != nil {
		return x, err
	}
	k := c.tracks(w, out)
	x.Lost = c.lost(w, k)
	sound := float64(k.bits) * c.Length / 8
	if w.Codec == "copy" {
		x.Size, x.Seconds = max(1, c.Size+int64(sound)), c.Length/100
		return x, nil
	}
	_, l, err := t.settle(ctx, c, w, dir, true)
	if err != nil {
		return x, err
	}
	x.Size, x.Like, x.Seconds = max(1, c.Size-int64(c.picture()-l.after)+int64(sound)), l.like, l.seconds
	n := len(l.at) / 2
	x.Picture, err = t.beside(ctx, c, l.at[n], l.size, moment(dir, n), w)
	return x, err
}

// look is what a few moments say about the whole video.
type look struct {
	after   float64 // bytes of the picture
	seconds float64
	like    float64 // 0 when it was not measured
	at      []float64
	size    float64 // of each moment, in seconds
}

func moment(dir string, n int) string { return filepath.Join(dir, fmt.Sprintf("%d.mkv", n)) }

// settle encodes a few moments, and turns to a bitrate when they come out
// larger than they may: grain and rain take far more than they are worth.
func (t Tool) settle(ctx context.Context, c Clip, w Settings, dir string, measure bool) (shot, look, error) {
	s := c.shot(w)
	l, err := t.look(ctx, c, w, s, dir, measure)
	if err != nil || w.Most == 0 || w.Rate > 0 || l.after <= c.limit(w) {
		return s, l, err
	}
	s.spec.Rate = c.rate(w)
	first := l.seconds
	l, err = t.look(ctx, c, w, s, dir, measure)
	l.seconds = max(l.seconds, first/2)
	return s, l, err
}

func (t Tool) look(ctx context.Context, c Clip, w Settings, s shot, dir string, measure bool) (l look, err error) {
	long, group := 2.0, 120
	if e := t.Engine(); s.soft || e == nil || !e.Codecs[w.Codec] {
		long, group = 1, 250 // this takes its time
	} else if c.W*c.H > 2560*1440 {
		long = 1
	}
	if w.Keys > 0 {
		group = w.Keys
	}
	l.at, l.size = c.moments(long)
	// A moment starts with a complete picture, which is large. The whole video has one only every so often.
	whole := 1.0
	if c.Rate > 0 {
		whole = min(1, math.Ceil(c.Length*c.Rate/float64(group))*l.size/c.Length)
	}
	measure = measure && w.same(c)
	if measure {
		l.like = 1
	}
	was, is, took := 0.0, 0.0, 0.0 // bytes of the picture in those moments, before and after
	for n, a := range l.at {
		b, err := t.weigh(ctx, c, a, l.size, 1)
		if err != nil {
			return l, err
		}
		was += b
		one, part := s, moment(dir, n)
		one.in, one.total = [][]string{{"-ss", secs(a), "-t", secs(l.size), "-i", "file:" + c.Path}}, l.size
		start := time.Now()
		if err := t.render(ctx, one, part, nil); err != nil {
			return l, err
		}
		took += time.Since(start).Seconds()
		if measure {
			like, err := t.likeness(ctx, c, a, l.size, part)
			if err != nil {
				return l, err
			}
			l.like = min(l.like, like)
		}
		p, err := t.Probe(ctx, part)
		if err == nil {
			b, err = t.weigh(ctx, p, 0, l.size+1, whole)
		}
		if err != nil {
			return l, err
		}
		is += b
	}
	if was == 0 || is == 0 {
		return l, errors.New("no pictures were found where they should be")
	}
	l.after = c.picture() * is / was
	if s.spec.Rate > 0 { // a moment is too short to settle on a rate
		l.after = min(l.after*2, float64(s.spec.Rate)*c.Length/8)
	}
	moments := float64(len(l.at))
	took = max(took/4, took-0.4*moments) // starting ffmpeg takes a moment that a whole video needs only once
	l.seconds = took / (l.size * moments) * c.Length
	return l, nil
}

// weigh counts the bytes of the picture between two moments. Complete pictures count for only this part.
func (t Tool) weigh(ctx context.Context, c Clip, at, size, keys float64) (float64, error) {
	b, err := t.output(ctx, t.FFprobe, "-v", "error", "-select_streams", strconv.Itoa(c.video), "-read_intervals", secs(c.Start+at)+"%"+secs(c.Start+at+size),
		"-show_entries", "packet=pts_time,size,flags", "-of", "csv=p=0", "file:"+c.Path)
	if err != nil {
		return 0, err
	}
	sum := 0.0
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(strings.TrimSpace(l), ",")
		if len(f) < 3 {
			continue
		}
		when, err := strconv.ParseFloat(f[0], 64)
		n, bad := strconv.ParseFloat(f[1], 64)
		if err == nil && bad == nil && when >= c.Start+at && when < c.Start+at+size {
			if strings.Contains(f[2], "K") {
				n *= keys
			}
			sum += n
		}
	}
	return sum, nil
}

// likeness compares a moment of c with a file that holds only that moment, from
// 0 to 1, in full detail.
func (t Tool) likeness(ctx context.Context, c Clip, at, size float64, other string) (float64, error) {
	pix := "yuv420p"
	if c.deep() {
		pix = "yuv420p10le"
	}
	const same = ",setpts=PTS-STARTPTS"                    // both begin with the same picture
	size0 := fmt.Sprintf("scale=%d:%d,", c.W/2*2, c.H/2*2) // the other may be smaller
	args := []string{"-v", "error", "-nostdin", "-ss", secs(at), "-t", secs(size), "-i", "file:" + c.Path, "-i", "file:" + other}
	b, err := t.output(ctx, t.FFmpeg, append(args, "-filter_complex", fmt.Sprintf("[0:%d]%sformat=%s%s[a];[1:v:0]%sformat=%s%s[b];"+
		"[b][a]ssim=eof_action=endall:ts_sync_mode=nearest,metadata=print:key=lavfi.ssim.Y:file=-", c.video, size0, pix, same, size0, pix, same), "-f", "null", os.DevNull)...)
	if err != nil {
		return 0, err
	}
	l := scores(b, "Y")
	if len(l) == 0 {
		return 0, errors.New("the two videos could not be compared")
	}
	sum := 0.0
	for _, v := range l {
		sum += v
	}
	return sum / float64(len(l)), nil
}

// scores reads what the ssim filter said of one plane, picture by picture.
func scores(b []byte, plane string) (l []float64) {
	for _, s := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(s), "lavfi.ssim."+plane+"="); ok {
			if x, err := strconv.ParseFloat(v, 64); err == nil {
				l = append(l, x)
			}
		}
	}
	return l
}

// resembles says whether another file shows the same film, from 0 to 1, at a
// moment, or with at below 0 all through. The pictures are made tiny first, so
// that noise and fine detail, which compressing takes away, do not count.
func (t Tool) resembles(ctx context.Context, c Clip, at, size float64, other string) (float64, error) {
	one, two, rate := []string{"-i", "file:" + c.Path}, []string{"-i", "file:" + other}, 8.0
	if at >= 0 {
		cut := []string{"-ss", secs(at), "-t", secs(size)}
		one, two = append(slices.Clone(cut), one...), append(slices.Clone(cut), two...)
	} else {
		rate = min(2, 200/c.Length)
	}
	pix := "yuv420p"
	if c.deep() {
		pix = "yuv420p10le"
	}
	tiny := fmt.Sprintf("fps=%s,scale=160:90:flags=area,format=%s,gblur=1", secs(rate), pix)
	b, err := t.output(ctx, t.FFmpeg, slices.Concat([]string{"-v", "error", "-nostdin"}, one, two, []string{"-filter_complex", fmt.Sprintf("[0:%d]%s[a];[1:v:0]%s[b];"+
		"[b][a]ssim=eof_action=endall:ts_sync_mode=nearest,metadata=print:file=-", c.video, tiny, tiny), "-f", "null", os.DevNull})...)
	if err != nil {
		return 0, err
	}
	l, ok := likes(b)
	if !ok {
		return 0, errors.New("the two videos could not be compared")
	}
	return l, nil
}

// likes sums up what the ssim filter said, and whether it said anything.
func likes(b []byte) (float64, bool) {
	l, u, v := scores(b, "Y"), scores(b, "U"), scores(b, "V")
	if len(l) == 0 || len(u) != len(l) || len(v) != len(l) {
		return 0, false
	}
	for n := range l { // wrong colours are as bad as a wrong shape
		l[n] = (l[n] + u[n] + v[n]) / 3
	}
	slices.Sort(l)
	return l[len(l)/10], true // nearly all of it must be right, but a cut may fall between two pictures
}

// beside cuts the same piece out of a moment before and after, pixel for pixel.
func (t Tool) beside(ctx context.Context, c Clip, at, size float64, other string, s Settings) ([]byte, error) {
	w, h := min(c.W, 1200)/2*2, min(c.H, 900)/2*2
	f := fmt.Sprintf("setpts=PTS-STARTPTS,trim=start=%s,setpts=PTS-STARTPTS,scale=%d:%d,setsar=1,crop=%d:%d", secs(size/2), c.W/2*2, c.H/2*2, w, h)
	g := f
	if c.HDR {
		f += "," + flatten
	}
	if s.hdr(c) {
		g += "," + flatten
	}
	return t.output(ctx, t.FFmpeg, "-v", "error", "-nostdin", "-ss", secs(at), "-t", secs(size), "-i", "file:"+c.Path, "-i", "file:"+other,
		"-filter_complex", fmt.Sprintf("[0:%d]%s,format=yuv420p[a];[1:v:0]%s,format=yuv420p[b];[a][b]hstack", c.video, f, g), "-frames:v", "1", "-q:v", "2", "-f", "mjpeg", "pipe:1")
}
