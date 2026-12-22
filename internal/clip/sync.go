package clip

import (
	"cmp"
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
	"sync"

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
	check := func(l []stretch, copied bool) error {
		if err := t.follows(ctx, c, out, l, r, copied); err != nil || r.Mute || !n.Audio {
			return err
		}
		return t.inStep(ctx, c, out, l, r.Speed, copied)
	}
	if r.Mute || !c.Audio || !n.Audio || silent(c.Sounds[0]) {
	} else if a := t.slack(ctx, n, 0); a > 2*loose && a > t.slack(ctx, c, 0)+loose {
		log.Printf("%s: its sound has gaps that add up to %.2f s", filepath.Base(out), a)
		return Slipped
	}
	if Copies(r, path) {
		if l, err := t.cuts(ctx, c, parts); err == nil {
			if err := check(l, true); !errors.Is(err, Slipped) {
				return err
			}
		}
	}
	return check(stretches(parts), false) // it may have been encoded all the same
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
		from = began(c, n, parts)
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

// began is where in a copied video its first part begins.
func began(c, n Clip, parts []stretch) float64 {
	if parts[0].from == 0 {
		return n.late - c.late
	}
	return n.late
}

// first is the moment of the first picture that comes out when ffmpeg starts
// reading at a moment. That can be seconds later: some videos have few complete
// pictures, or build them up bit by bit.
func (t Tool) first(ctx context.Context, c Clip, at float64) (float64, error) {
	args := []string{"-v", "error", "-nostdin", "-noaccurate_seek"}
	if at > 0 {
		args = append(args, "-ss", secs(at))
	}
	b, err := t.output(ctx, t.FFmpeg, append(args, "-copyts", "-i", "file:"+c.Path, "-map", "0:"+strconv.Itoa(c.video), "-frames:v", "1",
		"-vf", "scale=16:16,signalstats,metadata=print:key=lavfi.signalstats.YAVG:file=-", "-fps_mode", "passthrough", "-f", "null", os.DevNull)...)
	if err != nil {
		return 0, err
	}
	if _, s, ok := strings.Cut(string(b), "pts_time:"); ok {
		s, _, _ = strings.Cut(s, "\n")
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return v - c.Start, err
	}
	return 0, errors.New("no picture came out")
}

// before finds the picture that is on screen at a moment, and from where to read
// so that it really comes out. When the next one is less than about half a picture
// away it gives that: encoders count in whole pictures, and two so close together
// would push all that follow back.
func (t Tool) before(ctx context.Context, c Clip, at float64) (from, shown float64) {
	if at <= 0 {
		return 0, 0
	}
	const near = 0.002
	shown = -1
	next := math.Inf(1)
	for _, back := range []float64{0, 5, 30, at} {
		l, err := t.pictures(ctx, c, max(0, at-back), min(back, at)+1)
		for _, p := range l {
			if err != nil {
				break
			}
			if p.shown <= at+near {
				shown = max(shown, p.shown)
			} else {
				next = min(next, p.shown)
			}
		}
		if shown >= 0 {
			break
		}
	}
	if shown < 0 {
		return 0, at // the first one comes later
	}
	if c.Rate > 0 && next-at < min(0.6/c.Rate, 0.1) {
		shown = next
	}
	for _, back := range []float64{0, 2, 5, 12, 30, 60} {
		from = min(shown-near, at) - back
		if from <= 0 {
			break
		}
		if v, err := t.first(ctx, c, from); err == nil && v <= shown+near {
			return from, shown
		}
	}
	return 0, shown
}

// open reads a part of a video. start are filters after which its picture is
// there from 0 on, and lead is how much earlier the file is read.
func (t Tool) open(ctx context.Context, c Clip, at, long float64) (in []string, lead float64, start string) {
	from, shown := t.before(ctx, c, at)
	if from > 0 {
		in = []string{"-ss", secs(from)}
	}
	lead = at - from
	// Players do not agree on what to do when the picture begins later than the sound.
	start = fmt.Sprintf("setpts='if(eq(N,0),0,PTS-%s/TB)'", secs(lead))
	cut := "trim=end=" + secs(lead+long) // -t alone counts from the first picture that comes out
	if shown > from {
		cut += ":start=" + secs(shown-from-0.001)
	}
	start = cut + "," + start
	return append(in, "-t", secs(lead+long), "-i", "file:"+c.Path), lead, start
}

const (
	often = 5.0 // pictures a second that are compared
	small = 32 * 18
)

// follows compares what is seen in a new video with the one it was made from:
// where the first parts begin, and at the end.
func (t Tool) follows(ctx context.Context, c Clip, out string, parts []stretch, r edit.Recipe, copied bool) error {
	n, err := t.Probe(ctx, out)
	if err != nil {
		return err
	}
	if c.HDR && !n.HDR { // as older versions made them
		log.Printf("%s is not HDR, but the original is", filepath.Base(out))
		return Slipped
	}
	speed := cmp.Or(r.Speed, 1)
	from := 0.0
	if copied {
		from = max(0, began(c, n, parts))
		if v, err := t.first(ctx, n, 0); err != nil || v > n.late+0.1 {
			return fmt.Errorf("its first picture needs some from before it (%.2f s, %v)", v, err)
		}
	}
	turn, _, _ := c.shape(r)
	if copied { // both are shown turned by ffmpeg
		turn, _, _ = c.shape(edit.Recipe{Turn: r.Turn})
	}
	for i, p := range parts {
		whole := (p.to - p.from) / speed
		long := min(3, whole)
		at := []float64{0}
		if i > 0 && copied || i > 2 { // tidy has looked at those that are copied
			at = nil
		}
		if i == len(parts)-1 && whole > 2*long && !copied {
			at = append(at, whole-long)
		}
		for _, a := range at {
			if long < 1 {
				continue
			}
			var was, is [][]float64
			var one, two error
			var both sync.WaitGroup
			both.Go(func() { was, one = t.film(ctx, c, p.from+a*speed, long, speed, turn) })
			both.Go(func() { is, two = t.film(ctx, n, from+a, long, 1, nil) })
			both.Wait()
			if err := errors.Join(one, two); err != nil {
				return err
			}
			if strays(was, is) {
				log.Printf("%s: at %.1f s it does not show what the original does", filepath.Base(out), from+a)
				return Slipped
			}
		}
		from += whole
	}
	return nil
}

// film gives tiny grey pictures of a part, without how light or how strong they
// are. One that is all the same is nil.
func (t Tool) film(ctx context.Context, c Clip, at, long, speed float64, turn []string) (l [][]float64, err error) {
	in, _, start := t.open(ctx, c, at, long*speed)
	v := []string{start, "setpts=PTS/" + secs(speed), "fps=" + secs(often) + ":round=up:start_time=0"}
	v = append(append(v, turn...), "scale=32:18:flags=area", "format=gray")
	b, err := t.output(ctx, t.FFmpeg, slices.Concat([]string{"-v", "error", "-nostdin"}, in, []string{"-filter_complex", fmt.Sprintf("[0:%d]%s[v]", c.video, strings.Join(v, ",")),
		"-map", "[v]", "-frames:v", strconv.Itoa(int(long * often)), "-f", "rawvideo", "pipe:1"})...)
	if err != nil {
		return nil, err
	}
	for ; len(b) >= small; b = b[small:] {
		p, mean, dev := make([]float64, small), 0.0, 0.0
		for i := range p {
			mean += float64(b[i]) / small
		}
		for i := range p {
			p[i] = float64(b[i]) - mean
			dev += p[i] * p[i]
		}
		if dev = math.Sqrt(dev); dev < 1.5*math.Sqrt(small) {
			l = append(l, nil)
			continue
		}
		for i := range p {
			p[i] /= dev
		}
		l = append(l, p)
	}
	return l, nil
}

// strays says whether a film shows other moments than it should for more than
// half a second, or stands still while it should not.
func strays(was, is [][]float64) bool {
	like := func(a, b []float64) (sum float64) { // up to 1
		if a == nil || b == nil {
			return math.NaN()
		}
		for i := range a {
			sum += a[i] * b[i]
		}
		return sum
	}
	n := min(len(was), len(is))
	row, still, moves := 0, 0, false
	for k := range n {
		here, best := math.Inf(-1), math.Inf(-1)
		for j := range was {
			v := like(was[j], is[k])
			if v > best {
				best = v
			}
			if j >= k-1 && j <= k+1 && v > here {
				here = v
			}
		}
		if row++; !(best > 0.9 && here < best-0.05) {
			row = 0
		}
		if row >= 3 {
			return true
		}
		if still == k && like(is[0], is[k]) > 0.9995 {
			still++
			moves = moves || like(was[0], was[k]) < 0.9
		}
	}
	return still >= 5 && moves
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
