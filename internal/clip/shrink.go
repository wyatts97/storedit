package clip

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Making a video smaller so that it can take the place of the original. No one
// setting suits every video, so a few moments are encoded first and compared
// with the original. HDR, every sound track, the date and the place are kept.

const (
	alike   = 0.97 // least likeness (SSIM of the brightness, 1 is the same) that passes for the original
	Worth   = 0.8  // of the size: a video that would stay larger than this is left alone
	Smaller = 0.9  // the same for the finished file, as moments only say so much
)

// Qualities that Shrink takes, best first. A trial starts in the middle.
var Qualities = []int{20, 24, 28}

// Trial is how a video would come out.
type Trial struct {
	Quality int
	Size    int64
	Seconds float64 // that making it would take
	Picture []byte  // JPEG: a piece of the original, and beside it the same piece afterwards
}

// NoLoss is why a video is left alone after a trial.
const NoLoss = Already("It cannot be made smaller without losing quality you could see.")

var seeThrough = regexp.MustCompile(`^(yuva|gbra|ya\d|argb|rgba|abgr|bgra|ayuv|vuya|pal8)`)

var copied = []string{"aac", "mp3", "ac3", "eac3", "alac"} // sound that goes in an MP4 or MOV as it is

// shrinks says what stands in the way of replacing this video, if anything.
func (c Clip) shrinks() error {
	switch {
	case c.Length <= 0:
		return Already("It does not say how long it is.")
	case c.Texts > 0:
		return Already("It has subtitles, which would be lost.")
	case seeThrough.MatchString(c.Pix):
		return Already("Parts of it are see-through, which would be lost.")
	case c.W%2+c.H%2 > 0:
		return Already("It has an odd number of pixels, which HEVC cannot keep.")
	}
	for _, s := range c.Sounds {
		if s == "" || s == "none" || s == "unknown" || s == "apac" {
			return Already("It has a kind of sound that would be lost, such as spatial audio.")
		}
	}
	return nil
}

func (c Clip) deep() bool {
	return c.HDR || strings.Contains(c.Pix, "10") || strings.Contains(c.Pix, "12")
}

// ShrinkExt is the kind of file it makes.
func ShrinkExt(path string) string {
	if e := strings.ToLower(filepath.Ext(path)); e == ".mov" || e == ".mp4" {
		return filepath.Ext(path)
	}
	return ".mp4"
}

func shrunk(c Clip, q int) shot {
	s := shot{in: [][]string{{"-i", "file:" + c.Path}}, graph: fmt.Sprintf("[0:%d]null", c.video), w: c.W, h: c.H, total: c.Length,
		spec: Spec{Codec: "hevc", Num: q, Deep: c.deep()}, large: c.W*c.H >= 1920*1080,
		plain: !c.HDR && c.Rotation == 0 && c.video == 0 && c.square && c.Pix == "yuv420p"}
	// Phones do not take pictures at an even pace: keep the moment of each as it is.
	s.extra = []string{"-enc_time_base:v", "demux", "-fps_mode", "vfr"}
	return s
}

// Shrink writes the smaller video to out, whose name ends in ShrinkExt, and
// makes sure that it can stand in for the original.
func (t Tool) Shrink(ctx context.Context, path, out string, q int, done func(float64)) error {
	c, err := t.Probe(ctx, path)
	if err == nil {
		err = c.shrinks()
	}
	if err != nil {
		return err
	}
	s := shrunk(c, q)
	for n, k := range c.Sounds {
		s.extra = append(s.extra, "-map", fmt.Sprintf("0:a:%d", n))
		if slices.Contains(copied, k) {
			s.extra = append(s.extra, fmt.Sprintf("-c:a:%d", n), "copy")
		} else {
			s.extra = append(s.extra, fmt.Sprintf("-c:a:%d", n), "aac", fmt.Sprintf("-b:a:%d", n), "256k")
		}
	}
	s.extra = append(s.extra, "-map_metadata", "0", "-movflags", "+use_metadata_tags")
	if err := t.render(ctx, s, out, func(p float64) {
		if done != nil {
			done(p * 0.97)
		}
	}); err != nil {
		return err
	}
	return t.stands(ctx, c, out)
}

// stands says whether a finished file can take the place of c.
func (t Tool) stands(ctx context.Context, c Clip, out string) error {
	n, err := t.Probe(ctx, out)
	if err != nil {
		return err
	}
	if n.W != c.W || n.H != c.H || n.HDR != c.HDR || len(n.Sounds) != len(c.Sounds) || math.Abs(n.Length-c.Length) > 0.2+c.Length/1000 ||
		c.Frames > 0 && n.Frames > 0 && math.Abs(float64(n.Frames-c.Frames)) > 2+float64(c.Frames)/200 {
		return fmt.Errorf("the smaller video is not the same: %+v in place of %+v", n, c)
	}
	if c.Size > 0 && float64(n.Size) > Smaller*float64(c.Size) {
		return Already("It came out hardly any smaller, so it was left as it is.")
	}
	at, size := c.moments(2)
	for _, a := range at {
		l, err := t.likeness(ctx, c, a, size, out, a)
		if err != nil {
			return err
		}
		if l < alike-0.01 { // a little is lost by not starting on the same picture
			return NoLoss
		}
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

// Try finds how small a video can be made with no difference to be seen. It
// writes what it needs into dir.
func (t Tool) Try(ctx context.Context, path, dir string) (x Trial, err error) {
	t.Brake = nil // someone is waiting, and the queue may be paused
	c, err := t.Probe(ctx, path)
	if err == nil {
		err = c.shrinks()
	}
	if err != nil {
		return x, err
	}
	long := 2.0
	if e := t.Engine(); e == nil || !e.Codecs["hevc"] || c.W*c.H > 2560*1440 {
		long = 1 // this takes its time
	}
	at, size := c.moments(long)
	// A moment starts with a complete picture, which is large. The whole video has one only every so often.
	keys := 1.0
	if c.Rate > 0 {
		keys = min(1, math.Ceil(c.Length*c.Rate/120)*size/c.Length)
	}
	was := 0.0 // bytes of the picture in those moments
	for _, a := range at {
		n, err := t.weigh(ctx, c, a, size, 1)
		if err != nil {
			return x, err
		}
		was += n
	}
	if was == 0 {
		return x, errors.New("no pictures were found where they should be")
	}
	part := func(q, n int) string { return filepath.Join(dir, fmt.Sprintf("%d-%d.mp4", q, n)) }
	try := func(q int) (share, took, like float64, err error) {
		like = 1
		for n, a := range at {
			s := shrunk(c, q)
			s.in, s.total = [][]string{{"-ss", secs(a), "-t", secs(size), "-i", "file:" + path}}, size
			start := time.Now()
			if err := t.render(ctx, s, part(q, n), nil); err != nil {
				return 0, 0, 0, err
			}
			took += time.Since(start).Seconds()
			l, err := t.likeness(ctx, c, a, size, part(q, n), -1)
			if err != nil {
				return 0, 0, 0, err
			}
			if like = min(like, l); like < alike {
				return 0, 0, like, NoLoss
			}
			b, err := t.Probe(ctx, part(q, n))
			if err != nil {
				return 0, 0, 0, err
			}
			w, err := t.weigh(ctx, b, 0, size+1, keys)
			if err != nil {
				return 0, 0, 0, err
			}
			share += w / was
		}
		return share, took, like, nil
	}
	mid := len(Qualities) / 2
	x.Quality = Qualities[mid]
	share, took, like, err := try(x.Quality)
	switch { // a step makes a difference of 0.005 to 0.02 in a picture full of detail
	case err == nil && like > alike+0.004:
		if s, k, _, e := try(Qualities[mid+1]); e == nil && s < share {
			x.Quality, share, took = Qualities[mid+1], s, k
		} else if e != nil && e != NoLoss {
			return x, e
		}
	case err == NoLoss && like > alike-0.02:
		x.Quality = Qualities[mid-1]
		share, took, _, err = try(x.Quality)
	}
	if err != nil {
		return x, err
	}
	picture := float64(c.Size)
	if c.Bits > 0 {
		picture = min(picture, float64(c.Bits)*c.Length/8)
	}
	x.Size = c.Size - int64(picture*(1-share))
	took = max(took/4, took-0.4*float64(len(at))) // starting ffmpeg takes a moment that a whole video needs only once
	x.Seconds = took / (size * float64(len(at))) * c.Length
	if float64(x.Size) > Worth*float64(c.Size) {
		if share > Worth {
			return x, NoLoss
		}
		return x, Already("It would hardly get smaller.")
	}
	n := len(at) / 2
	x.Picture, err = t.beside(ctx, c, at[n], size, part(x.Quality, n))
	return x, err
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

// likeness compares a moment of c with the same moment of another file, from 0
// to 1. from is where that is, or -1 when the other file holds only the moment.
func (t Tool) likeness(ctx context.Context, c Clip, at, size float64, other string, from float64) (float64, error) {
	pix := "yuv420p"
	if c.deep() {
		pix = "yuv420p10le"
	}
	in, same := []string{"-i", "file:" + other}, ",setpts=PTS-STARTPTS" // both begin with the same picture
	if from >= 0 {
		in, same = append([]string{"-ss", secs(from), "-t", secs(size)}, in...), ""
	}
	args := append([]string{"-v", "error", "-nostdin", "-ss", secs(at), "-t", secs(size), "-i", "file:" + c.Path}, in...)
	b, err := t.output(ctx, t.FFmpeg, append(args, "-filter_complex", fmt.Sprintf("[0:%d]format=%s%s[a];[1:v:0]format=%s%s[b];"+
		"[b][a]ssim=eof_action=endall:ts_sync_mode=nearest,metadata=print:key=lavfi.ssim.Y:file=-", c.video, pix, same, pix, same), "-f", "null", os.DevNull)...)
	if err != nil {
		return 0, err
	}
	sum, n := 0.0, 0.0
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "lavfi.ssim.Y="); ok {
			if x, err := strconv.ParseFloat(v, 64); err == nil {
				sum, n = sum+x, n+1
			}
		}
	}
	if n == 0 {
		return 0, errors.New("the two videos could not be compared")
	}
	return sum / n, nil
}

// beside cuts the same piece out of a moment before and after, pixel for pixel.
func (t Tool) beside(ctx context.Context, c Clip, at, size float64, other string) ([]byte, error) {
	w, h := min(c.W, 1200)/2*2, min(c.H, 900)/2*2
	f := fmt.Sprintf("setpts=PTS-STARTPTS,trim=start=%s,setpts=PTS-STARTPTS,crop=%d:%d", secs(size/2), w, h)
	if c.HDR {
		f += "," + flatten
	}
	return t.output(ctx, t.FFmpeg, "-v", "error", "-nostdin", "-ss", secs(at), "-t", secs(size), "-i", "file:"+c.Path, "-i", "file:"+other,
		"-filter_complex", fmt.Sprintf("[0:%d]%s,format=yuv420p[a];[1:v:0]%s,format=yuv420p[b];[a][b]hstack", c.video, f, f), "-frames:v", "1", "-q:v", "2", "-f", "mjpeg", "pipe:1")
}
