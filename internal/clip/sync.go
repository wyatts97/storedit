package clip

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"storedit/internal/edit"
)

// Keeping sound and picture together. A file says when each piece of sound is
// heard, and may leave gaps. Encoders and some players take no notice of that
// and play one piece after the other, so whatever follows a gap comes too early.

// steady fills gaps with silence, so that sound is in the right place even when nobody looks at the times.
const steady = "aresample=async=1:first_pts=0:min_hard_comp=0.03"

// Slipped is what people are told when the sound of a new file is not where it was.
const Slipped = Message("The sound came out of step with the picture, so this was not kept. The original is unchanged.")

const (
	bin   = 0.01 // seconds that one level of loudness stands for
	loose = 0.05 // seconds that sound may be off, which nobody notices
)

// silent says whether ffmpeg cannot read this kind of sound.
func silent(kind string) bool {
	return kind == "" || kind == "none" || kind == "unknown" || kind == "apac"
}

// kbits is the bitrate for a sound track. The AAC encoder can run forever on a single channel at 192 and up.
func (c Clip) kbits(n, want int) string {
	if n < len(c.channels) && c.channels[n] == 1 {
		want = min(want, 128)
	}
	return strconv.Itoa(want) + "k"
}

// slack is how far a sound track gets from its place, in seconds, when it is played without looking at the times.
func (t Tool) slack(ctx context.Context, c Clip, track int) float64 {
	b, err := t.output(ctx, t.FFprobe, "-v", "error", "-select_streams", "a:"+strconv.Itoa(track), "-show_entries", "packet=pts_time,duration_time", "-of", "csv=p=0", "file:"+c.Path)
	if err != nil {
		return 0
	}
	var at, long []float64
	for l := range strings.Lines(string(b)) {
		f := strings.Split(strings.TrimSpace(l), ",")
		if len(f) < 2 {
			continue
		}
		a, err := strconv.ParseFloat(f[0], 64)
		d, bad := strconv.ParseFloat(f[1], 64)
		if err == nil && bad == nil {
			at, long = append(at, a), append(long, d)
		}
	}
	if len(at) == 0 {
		return 0
	}
	usual := math.Inf(1)
	if slices.Contains([]string{"aac", "mp3", "ac3", "eac3"}, c.Sounds[track]) { // every piece is as long. In an MP4 the one before a gap claims to last until the next.
		l := slices.Sorted(slices.Values(long))
		usual = l[len(l)/2]
	}
	most, played := 0.0, c.Start
	for n := range at {
		most = max(most, math.Abs(at[n]-played))
		if long[n] > 1.2*usual {
			long[n] = usual
		}
		played += long[n]
	}
	return most
}

// listen finds the sound tracks with gaps, which must not be copied as they are.
func (t Tool) listen(ctx context.Context, c *Clip) {
	c.gaps = make([]bool, len(c.Sounds))
	for n, k := range c.Sounds {
		c.gaps[n] = !silent(k) && t.slack(ctx, *c, n) > loose
	}
}

// stretch is a part of a video. Pictures are stored in another order than they are
// shown in, so where it ends is said in both.
type stretch struct {
	from, to float64
	stored   float64 // when the first picture after it is read, 0 for the end of the video
}

func stretches(parts [][2]float64) (l []stretch) {
	for _, p := range parts {
		l = append(l, stretch{from: p[0], to: p[1]})
	}
	return l
}

func total(l []stretch) (sum float64) {
	for _, p := range l {
		sum += p.to - p.from
	}
	return sum
}

// cuts moves the parts to where the video can be cut without encoding it: from
// a complete picture, to a point that no later picture reaches back over.
func (t Tool) cuts(ctx context.Context, c Clip, parts [][2]float64) ([]stretch, error) {
	var l []stretch
	add := func(p stretch) {
		if n := len(l) - 1; n < 0 || p.from >= l[n].to+0.002 {
			l = append(l, p)
		} else if p.to > l[n].to {
			l[n].to, l[n].stored = p.to, p.stored
		}
	}
	for _, p := range stretches(parts) {
		if p.from > 0 {
			k, err := t.keyframe(ctx, c, p.from)
			if err != nil {
				return nil, err
			}
			p.from = k
		}
		add(p)
	}
	if !spliced(c.Path, l) {
		return l, nil
	}
	whole := l
	l = nil
	for _, p := range whole {
		pics, err := t.pictures(ctx, c, p.to, 3)
		if err != nil {
			return nil, err
		}
		if e, ok := clean(pics, p.to); ok && e.shown > p.from {
			p.to, p.stored = e.shown, e.read
		} else if p.to < c.Length-0.5 {
			return nil, errors.New("no clean point to cut at")
		}
		add(p)
	}
	for _, p := range l {
		if p.from == 0 {
			continue
		}
		pics, err := t.pictures(ctx, c, p.from+0.001, 1)
		if err != nil {
			return nil, err
		}
		for _, q := range pics {
			if q.shown < pics[0].shown-0.0005 {
				return nil, errors.New("pictures after a cut need some from before it")
			}
		}
	}
	return l, nil
}

// spliced says whether copying these parts takes more than starting to read at
// the right place. ffmpeg starts too early in an MKV or WebM.
func spliced(path string, l []stretch) bool {
	e := strings.ToLower(filepath.Ext(path))
	return len(l) > 1 || l[0].from > 0 && (e == ".mkv" || e == ".webm")
}

// picture says when a picture is shown, and when it is read from the file.
type picture struct {
	shown, read float64
	whole       bool // it needs no other
}

// pictures lists those around a moment, in the order they are stored: from the
// complete one before it to some seconds after. With more at 0 it lists them all.
func (t Tool) pictures(ctx context.Context, c Clip, at, more float64) (l []picture, err error) {
	args := []string{"-v", "error", "-select_streams", strconv.Itoa(c.video)}
	if more > 0 {
		args = append(args, "-read_intervals", secs(c.Start+at)+"%"+secs(c.Start+at+more))
	}
	b, err := t.output(ctx, t.FFprobe, append(args, "-show_entries", "packet=pts_time,dts_time,flags", "-of", "csv=p=0", "file:"+c.Path)...)
	if err != nil {
		return nil, err
	}
	for s := range strings.Lines(string(b)) {
		f := strings.Split(strings.TrimSpace(s), ",")
		if len(f) < 3 {
			continue
		}
		shown, err := strconv.ParseFloat(f[0], 64)
		if err != nil {
			continue
		}
		read, err := strconv.ParseFloat(f[1], 64)
		if err != nil {
			read = math.NaN()
		}
		l = append(l, picture{shown - c.Start, read - c.Start, strings.Contains(f[2], "K")})
	}
	return l, nil
}

// clean finds the first picture after the best cut near a moment: everything
// stored before it is also shown before it, and before all that follow.
func clean(l []picture, at float64) (best picture, ok bool) {
	after := make([]float64, len(l)+1) // the first shown of the pictures from here on
	after[len(l)] = math.Inf(1)
	for n := len(l) - 1; n >= 0; n-- {
		after[n] = min(after[n+1], l[n].shown)
	}
	last := math.Inf(-1)
	for n := 1; n < len(l); n++ {
		last = max(last, l[n-1].shown)
		if last < after[n] && !math.IsNaN(l[n].read) && (!ok || math.Abs(after[n]-at) < math.Abs(best.shown-at)) {
			best, ok = picture{shown: after[n], read: l[n].read}, true
		}
	}
	return best, ok
}

// tidy makes sure that no picture of one part ended up among those of the next.
func (t Tool) tidy(ctx context.Context, n Clip, parts []stretch) error {
	l, err := t.pictures(ctx, n, 0, 0)
	if err != nil {
		return err
	}
	const near = 0.004
	at, k, last := n.late, 0, 0.0
	for _, p := range parts[:len(parts)-1] {
		at += p.to - p.from
		for ; k < len(l) && !(l[k].whole && math.Abs(l[k].shown-at) < near); k++ {
			last = max(last, l[k].shown)
		}
		if k == len(l) || last > at-near {
			return fmt.Errorf("the parts do not meet at %.3f s", at)
		}
	}
	return nil
}

// splice puts parts of one video, or whole videos of one kind, after each other.
// The pictures are copied. The sound is made again as one piece without gaps, and
// lasts as long as the pictures of every part.
func (t Tool) splice(ctx context.Context, l []Clip, parts []stretch, out string, turned *int, mute bool, done func(float64)) error {
	list := []entry{}
	for i, p := range parts {
		c, e := l[i], entry{path: l[i].Path, long: p.to - p.from}
		if p.from > 0 || p.stored != 0 {
			// ffprobe rounds, and a cut must not land just before its picture.
			e.in, e.out = c.Start+p.from+0.000001, c.Start+p.stored-0.000002
			if p.stored == 0 {
				e.out = c.Start + c.Length + 1
			}
		}
		list = append(list, e)
	}
	f, err := writeList(out, list)
	if err != nil {
		return err
	}
	defer os.Remove(f)
	var args []string
	if turned != nil {
		args = append(args, "-display_rotation:v:0", strconv.Itoa(half(*turned)))
	}
	// Sound often begins a moment before 0. Without seek_timestamp the pictures would be moved along by that.
	args = append(args, "-seek_timestamp", "1", "-f", "concat", "-safe", "0", "-i", "file:"+f)
	ext := strings.ToLower(filepath.Ext(out))
	var graph, sound []string
	for n, kind := range l[0].Sounds {
		if mute || silent(kind) || slices.ContainsFunc(l, func(c Clip) bool { return n >= len(c.Sounds) || silent(c.Sounds[n]) }) {
			continue
		}
		names, k := "", strconv.Itoa(len(sound)/6)
		for i, p := range parts {
			name := fmt.Sprintf("[s%di%d]", n, i)
			graph = append(graph, fmt.Sprintf("[%d:a:%d]%s", i+1, n, piece(p.to-p.from))+name)
			names += name
		}
		end, codec := "", "aac"
		if ext == ".webm" {
			end, codec = ",aformat=channel_layouts=7.1|5.1|stereo|mono", "libopus"
		}
		graph = append(graph, fmt.Sprintf("%sconcat=n=%d:v=0:a=1%s[a%s]", names, len(parts), end, k))
		sound = append(sound, "-map", "[a"+k+"]", "-c:a:"+k, codec, "-b:a:"+k, l[0].kbits(n, 256))
	}
	if len(sound) > 0 {
		for i, p := range parts {
			if p.from > 0 {
				args = append(args, "-ss", secs(p.from))
			}
			args = append(args, "-t", secs(p.to-p.from), "-vn", "-i", "file:"+l[i].Path)
		}
		args = append(args, "-filter_complex", strings.Join(graph, ";"))
	}
	args = append(args, "-map", "0:v:0", "-c:v", "copy")
	if l[0].Codec == "hevc" && (ext == ".mp4" || ext == ".mov") {
		args = append(args, "-tag:v", "hvc1")
	}
	return t.run(ctx, append(append(args, sound...), finish(out)...), total(parts), done)
}

// piece makes sound start at once, without gaps, and last exactly this long.
func piece(long float64) string {
	return steady + ",apad,atrim=end=" + secs(long) + ",asetpts=PTS-STARTPTS"
}

// InStep checks an edited video against the one it was made from. It gives
// Slipped when the sound is not where it belongs.
func (t Tool) InStep(ctx context.Context, path, out string, r edit.Recipe) error {
	c, err := t.Probe(ctx, path)
	if err != nil {
		return err
	}
	if r.Mute || !c.Audio {
		return nil
	}
	parts := [][2]float64{{0, c.Length}}
	if len(r.Parts) > 0 {
		parts = nil
		for _, p := range r.Parts {
			parts = append(parts, [2]float64{p[0], min(p[1], c.Length)})
		}
	}
	n, err := t.Probe(ctx, out)
	if err != nil {
		return err
	}
	if !n.Audio || silent(c.Sounds[0]) {
		return nil
	}
	if a := t.slack(ctx, n, 0); a > 2*loose && a > t.slack(ctx, c, 0)+loose {
		log.Printf("%s: its sound has gaps that add up to %.2f s", filepath.Base(out), a)
		return Slipped
	}
	if Copies(r, path) {
		if l, err := t.cuts(ctx, c, parts); err == nil {
			if err := t.inStep(ctx, c, out, l, 0, true); !errors.Is(err, Slipped) {
				return err
			}
		}
	}
	return t.inStep(ctx, c, out, stretches(parts), r.Speed, false) // it may have been encoded all the same
}

// inStep compares how loud both are, moment by moment, near the end of up to
// eight parts, or in three places when there is one. A copied video may begin
// a little before its first picture, so there it counts from that.
func (t Tool) inStep(ctx context.Context, c Clip, out string, parts []stretch, speed float64, copied bool) error {
	if len(c.Sounds) == 0 || silent(c.Sounds[0]) {
		return nil
	}
	if speed == 0 {
		speed = 1
	}
	const most = 12.0
	type place struct{ was, is, long float64 } // long in seconds of the new file
	var l []place
	from := 0.0
	if copied {
		n, err := t.Probe(ctx, out)
		if err != nil {
			return err
		}
		if from = n.late; parts[0].from == 0 {
			from -= c.late
		}
	}
	for _, p := range parts {
		whole := (p.to - p.from) / speed
		long := min(most, whole)
		if len(parts) == 1 && whole > 3*most {
			l = append(l, place{p.from, from, long}, place{p.from + whole/2*speed, from + whole/2, long})
		}
		l = append(l, place{p.to - long*speed, from + whole - long, long})
		from += whole
	}
	l = slices.DeleteFunc(l, func(p place) bool { return p.long < 1.5 })
	for step := float64(len(l)-1) / 7; len(l) > 8; {
		var some []place
		for n := range 8 {
			some = append(some, l[int(math.Round(float64(n)*step))])
		}
		l = some
	}
	for _, p := range l {
		if p.is < 0 {
			p.is, p.was, p.long = 0, p.was-p.is*speed, p.long+p.is
		}
		was, err := t.loudness(ctx, c.Path, p.was, p.long*speed, bin*speed)
		if err != nil {
			return err
		}
		is, err := t.loudness(ctx, out, p.is, p.long, bin)
		if err != nil {
			return err
		}
		if off, bad := shifted(was, is); bad {
			log.Printf("%s: at %.1f s its sound is %.2f s from where it was", filepath.Base(out), p.is, off)
			return Slipped
		}
	}
	return nil
}

// loudness is how loud the first sound track is, one number for every step seconds.
func (t Tool) loudness(ctx context.Context, path string, at, long, step float64) ([]float64, error) {
	const rate = 8000
	b, err := t.output(ctx, t.FFmpeg, "-v", "error", "-nostdin", "-ss", secs(max(0, at)), "-t", secs(long), "-vn", "-i", "file:"+path, "-map", "0:a:0",
		"-af", steady+",aresample="+strconv.Itoa(rate), "-ac", "1", "-f", "s16le", "pipe:1")
	if err != nil {
		return nil, err
	}
	l := make([]float64, int(long/step))
	for n := range l {
		sum, from, to := 0.0, int(float64(n)*step*rate), int(float64(n+1)*step*rate)
		for k := from; k < to && 2*k+1 < len(b); k++ {
			v := float64(int16(binary.LittleEndian.Uint16(b[2*k:])))
			sum += v * v
		}
		l[n] = math.Sqrt(math.Sqrt(sum / float64(max(1, to-from)))) // quiet parts count too
	}
	return l, nil
}

// shifted says how many seconds b comes after a, and whether that is certain and
// too much. Sound that is even all through says nothing.
func shifted(a, b []float64) (float64, bool) {
	n := min(len(a), len(b))
	reach := min(100, n/3)
	like := func(by int) float64 { // from -1 to 1
		x, y := a[max(0, -by):n-max(0, by)], b[max(0, by):n-max(0, -by)]
		var sx, sy, xx, yy, xy float64
		for i := range x {
			sx, sy = sx+x[i], sy+y[i]
		}
		mx, my := sx/float64(len(x)), sy/float64(len(y))
		for i := range x {
			xx, yy, xy = xx+(x[i]-mx)*(x[i]-mx), yy+(y[i]-my)*(y[i]-my), xy+(x[i]-mx)*(y[i]-my)
		}
		if dev := math.Sqrt(xx / float64(len(x))); dev < 0.5 || dev < 0.1*mx || yy == 0 {
			return math.NaN()
		}
		return xy / math.Sqrt(xx*yy)
	}
	here := like(0)
	best, by := here, 0
	for k := -reach; k <= reach; k++ {
		if v := like(k); v > best {
			best, by = v, k
		}
	}
	off := float64(by) * bin
	return off, best > 0.8 && best > here+0.1 && math.Abs(off) > loose
}
