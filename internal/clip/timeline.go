package clip

import (
	"context"
	"encoding/json"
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

// Timeline is a studio project. web/src/studio/project.ts has the same rules for
// the preview: what lies on top, how clips take over from each other, and how
// loud everything is. Places are whole frames; places inside a file are seconds.
type Timeline struct {
	Studio int     `json:"studio"`
	W      int     `json:"w"`
	H      int     `json:"h"`
	FPS    int     `json:"fps"`
	Tracks []Track `json:"tracks"` // the first one lies on top
}

type Track struct {
	Kind  string  `json:"kind"` // picture or sound
	Off   bool    `json:"off"`
	Clips []Piece `json:"clips"`
}

// Piece is one clip on the timeline.
type Piece struct {
	ID      string       `json:"id"`
	Kind    string       `json:"kind"` // video, photo, text or sound
	File    int64        `json:"file"`
	At      int          `json:"at"`
	Len     int          `json:"len"`
	From    float64      `json:"from"`
	Speed   float64      `json:"speed"`
	Volume  *float64     `json:"volume"`
	FadeIn  int          `json:"fadeIn"`
	FadeOut int          `json:"fadeOut"`
	X       *float64     `json:"x"`
	Y       *float64     `json:"y"`
	Scale   float64      `json:"scale"`
	Turn    float64      `json:"turn"`
	Opacity *float64     `json:"opacity"`
	W       int          `json:"w"`
	H       int          `json:"h"`
	Look    *edit.Recipe `json:"look"`
	Blend   *struct {
		Kind string `json:"kind"` // fade, black, slide or push
		Len  int    `json:"len"`
	} `json:"blend"`

	Path string `json:"-"` // the file, or the picture of the words
}

// together is how many pictures are drawn in one go: more files open at once need a lot of memory.
var together = 8

func (p *Piece) end() int { return p.At + p.Len }

func or(v *float64, other float64) float64 {
	if v == nil {
		return other
	}
	return *v
}

// exact has colours converted without rounding them down.
const exact = "accurate_rnd+full_chroma_int+full_chroma_inp"

const (
	longestTimeline = 4 * 3600 // seconds
)

// Check makes sure of everything that ends up in a command.
func (t *Timeline) Check() error {
	bad := func(v float64, low, high float64) bool { return !(v >= low && v <= high) } // also what is no number
	if t.Studio != 1 || t.W < 16 || t.H < 16 || t.W > 7680 || t.H > 7680 || t.W%2+t.H%2 != 0 || t.FPS < 1 || t.FPS > 120 || len(t.Tracks) > 200 {
		return Message("This project cannot be read.")
	}
	n := 0
	for i := range t.Tracks {
		k := &t.Tracks[i]
		slices.SortFunc(k.Clips, func(a, b Piece) int { return a.At - b.At })
		for j := range k.Clips {
			c := &k.Clips[j]
			if c.Speed == 0 {
				c.Speed = 1
			}
			if c.Scale == 0 {
				c.Scale = 1
			}
			wrong := c.At < 0 || c.Len < 1 || c.end() > longestTimeline*t.FPS || c.FadeIn < 0 || c.FadeOut < 0 || j > 0 && k.Clips[j-1].end() > c.At ||
				bad(c.From, 0, 1e6) || bad(c.Speed, 0.1, 10) || bad(or(c.Volume, 1), 0, 4) || bad(or(c.X, 0), -10, 10) || bad(or(c.Y, 0), -10, 10) ||
				bad(c.Scale, 0.01, 20) || bad(c.Turn, -3600, 3600) || bad(or(c.Opacity, 1), 0, 1)
			switch c.Kind {
			case "sound":
				wrong = wrong || k.Kind != "sound"
			case "video", "photo", "text":
				wrong = wrong || k.Kind != "picture"
			default:
				wrong = true
			}
			if c.Look != nil {
				b, _ := json.Marshal(c.Look.Look())
				look, err := edit.Read(b)
				wrong = wrong || err != nil
				c.Look = &look
			}
			if b := c.Blend; b != nil {
				if j == 0 || k.Clips[j-1].end() != c.At || b.Len < 1 {
					c.Blend = nil
				} else {
					wrong = wrong || !slices.Contains([]string{"fade", "black", "slide", "push"}, b.Kind)
					b.Len = min(b.Len, c.Len, k.Clips[j-1].Len)
				}
			}
			if wrong {
				return Message("Something on the timeline cannot be read.")
			}
			n++
		}
	}
	if n == 0 {
		return Message("There is nothing on the timeline yet.")
	}
	if n > 5000 {
		return Message("There are too many clips on the timeline.")
	}
	return nil
}

// Resize gives the finished video another short side.
func (t *Timeline) Resize(side int) {
	if side <= 0 || side == min(t.W, t.H) {
		return
	}
	k := float64(side) / float64(min(t.W, t.H))
	t.W, t.H = int(math.Round(float64(t.W)*k/2))*2, int(math.Round(float64(t.H)*k/2))*2
	for _, l := range t.Tracks {
		for i := range l.Clips {
			if c := &l.Clips[i]; c.Kind == "text" { // the only ones whose size is not taken from the frame
				c.W, c.H = int(math.Round(float64(c.W)*k)), int(math.Round(float64(c.H)*k))
			}
		}
	}
}

func (t *Timeline) length() (n int) {
	for _, k := range t.Tracks {
		for _, c := range k.Clips {
			n = max(n, c.end())
		}
	}
	return n
}

// span is a clip with the frames it is seen: longer than its own when the next
// one takes over from it.
type span struct {
	*Piece
	next *Piece // takes over, if any
	to   int
}

func (s span) over() int {
	if s.next == nil {
		return 0
	}
	return s.next.Blend.Len
}

func spans(k Track) (l []span) {
	for i := range k.Clips {
		c := &k.Clips[i]
		s := span{Piece: c, to: c.end()}
		if i+1 < len(k.Clips) && k.Clips[i+1].Blend != nil {
			s.next = &k.Clips[i+1]
			s.to += s.over()
		}
		l = append(l, s)
	}
	return l
}

// pictures lists what is seen, the lowest first.
func (t *Timeline) pictures() (l []span) {
	for _, k := range slices.Backward(t.Tracks) {
		if k.Kind == "picture" && !k.Off {
			l = append(l, spans(k)...)
		}
	}
	return l
}

// covers says whether nothing below a clip is seen through all of a part.
func (t *Timeline) covers(s span, a, b int) bool {
	switch strings.ToLower(filepath.Ext(s.Path)) {
	case ".png", ".gif", ".webp": // may be see-through, as words are
		return false
	}
	if s.Kind == "text" || s.Turn != 0 || or(s.Opacity, 1) < 1 || s.At > a || s.to < b || s.next != nil && b > s.end() ||
		s.Blend != nil && a < s.At+s.Blend.Len || a < s.At+s.FadeIn || s.next == nil && b > s.end()-s.FadeOut {
		return false
	}
	w, h := t.size(s.Piece)
	x, y := or(s.X, 0.5)*float64(t.W), or(s.Y, 0.5)*float64(t.H)
	const bit = 0.01
	return x-w/2 < bit && y-h/2 < bit && x+w/2 > float64(t.W)-bit && y+h/2 > float64(t.H)-bit
}

// seen lists the pictures of a part, the lowest first, without what is hidden below others.
func (t *Timeline) seen(a, b int) (l []span) {
	for _, s := range t.pictures() {
		if s.At < b && s.to > a && or(s.Opacity, 1) > 0 {
			if t.covers(s, a, b) {
				l = l[:0]
			}
			l = append(l, s)
		}
	}
	return l
}

// alone gives the only clip to be seen in a part if it fills the frame as it is.
func (t *Timeline) alone(a, b int) *span {
	if l := t.seen(a, b); len(l) == 1 && l[0].Look == nil && t.covers(l[0], a, b) {
		return &l[0]
	}
	return nil
}

// chunks cuts the timeline where clips begin and end, so that no part has too
// many files. Long stretches of a single clip are parts too, as they are quicker.
func (t *Timeline) chunks() (l [][2]int) {
	total := t.length()
	edges := []int{0, total}
	for _, s := range t.pictures() {
		edges = append(edges, s.At, s.to, min(s.At+s.FadeIn, s.to), max(s.end()-s.FadeOut, s.At), s.end())
		if s.Blend != nil {
			edges = append(edges, s.At+s.Blend.Len)
		}
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)
	from := 0
	flush := func(to int) {
		if to > from {
			l = append(l, [2]int{from, to})
			from = to
		}
	}
	for i := 1; i < len(edges) && edges[i] <= total; i++ {
		a, b := edges[i-1], edges[i]
		if b-a >= 2*t.FPS && t.alone(a, b) != nil {
			flush(a)
			flush(b)
		} else if len(t.seen(from, b)) > together {
			flush(a)
		}
	}
	flush(total)
	return l
}

// Timeline makes the finished video. Every picture on it must have its Path.
func (t Tool) Timeline(ctx context.Context, p *Timeline, out string, spec Spec, done func(float64)) error {
	if done == nil {
		done = func(float64) {}
	}
	dir, err := os.MkdirTemp(filepath.Dir(out), filepath.Base(out)+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	known := map[string]Clip{}
	for _, k := range p.Tracks {
		for i := range k.Clips {
			if c := &k.Clips[i]; c.Kind == "video" && !k.Off {
				if _, ok := known[c.Path]; !ok {
					k, err := t.Probe(ctx, c.Path)
					if err != nil {
						return err
					}
					k.seek = func(at float64) float64 { from, _ := t.before(ctx, k, at); return from }
					known[c.Path] = k
				}
			}
		}
	}
	sound := filepath.Join(dir, "sound.m4a")
	heard, err := t.mix(ctx, p, known, sound)
	if err != nil {
		return err
	}
	done(0.03)
	// The card may give up at any part, and parts made in different ways cannot be put together.
	err = t.parts(ctx, p, known, dir, sound, heard, out, spec, done)
	if e := t.Engine(); err != nil && e != nil && ctx.Err() == nil && !strings.Contains(err.Error(), "No space left") {
		why, _, _ := strings.Cut(err.Error(), "\n")
		log.Printf("%s could not make this video, trying the processor: %s", e, why)
		slow := t
		slow.gpu = nil
		err = slow.parts(ctx, p, known, dir, sound, heard, out, spec, done)
	}
	return err
}

func (t Tool) parts(ctx context.Context, p *Timeline, known map[string]Clip, dir, sound string, heard bool, out string, spec Spec, done func(float64)) error {
	e := t.Engine()
	if e != nil && !e.Codecs[spec.Codec] {
		e = nil
	}
	total := p.length()
	var list []entry
	for n, c := range p.chunks() {
		s, err := p.shot(c[0], c[1], known, dir)
		if err != nil {
			return err
		}
		s.spec = spec
		// Every part starts with a complete picture, and counts time finely enough for any frame rate.
		s.extra = []string{"-an", "-video_track_timescale", strconv.Itoa(p.FPS * 1000), "-color_primaries", "bt709", "-color_trc", "bt709", "-colorspace", "bt709", "-color_range", "tv"}
		name := filepath.Join(dir, fmt.Sprintf("part-%d.mp4", n))
		from, size := float64(c[0])/float64(total), float64(c[1]-c[0])/float64(total)
		if err := t.run(ctx, s.args(e, false, name), s.total, func(v float64) { done(0.03 + 0.95*(from+v*size)) }); err != nil {
			return err
		}
		if e != nil {
			if err := t.sound(ctx, s, name); err != nil {
				return err
			}
		}
		list = append(list, entry{path: name})
	}
	names, err := writeList(filepath.Join(dir, "parts"), list)
	if err != nil {
		return err
	}
	args := []string{"-f", "concat", "-safe", "0", "-i", names}
	if heard {
		args = append(args, "-i", "file:"+sound, "-map", "0:v:0", "-map", "1:a:0")
	}
	args = append(args, "-c", "copy")
	if spec.Codec == "hevc" {
		args = append(args, "-tag:v", "hvc1")
	}
	return t.run(ctx, append(args, finish(out)...), 0, nil)
}

// shot draws the frames from a up to b.
func (t *Timeline) shot(a, b int, known map[string]Clip, dir string) (s shot, err error) {
	fps := float64(t.FPS)
	s = shot{w: t.W, h: t.H, total: float64(b-a) / fps}
	if c := t.alone(a, b); c != nil {
		in, stream, v := t.read(*c, a, b-a, known)
		w, h := t.size(c.Piece)
		wide, high := int(math.Round(w)), int(math.Round(h))
		// Full colour until it is cropped, or the picture could move by a pixel where a part begins.
		v = append(v, fmt.Sprintf("scale=%d:%d:flags=bicubic+%s%s:out_color_matrix=bt709:out_range=tv,format=yuv444p", wide, high, exact, c.colour(known)))
		if wide != t.W || high != t.H {
			v = append(v, fmt.Sprintf("crop=%d:%d:%d:%d", t.W, t.H, int(math.Round(w/2-or(c.X, 0.5)*float64(t.W))), int(math.Round(h/2-or(c.Y, 0.5)*float64(t.H)))))
		}
		v = append(v, "setsar=1", "tpad=stop=-1:stop_mode=clone", fmt.Sprintf("trim=end_frame=%d", b-a), fmt.Sprintf("setpts=N/%d/TB", t.FPS), "format=yuv420p")
		s.in, s.large = [][]string{in}, c.Kind == "video" && known[c.Path].W*known[c.Path].H >= 1920*1080
		s.graph = "[0:" + stream + "]" + strings.Join(v, ",")
		return s, nil
	}
	s.in = append(s.in, []string{"-f", "lavfi", "-i", fmt.Sprintf("color=c=black:s=%dx%d:r=%d:d=%s,format=gbrp", t.W, t.H, t.FPS, secs(s.total))})
	var g strings.Builder
	base, n := "0:v", 0
	for _, c := range t.seen(a, b) {
		from, to := max(a, c.At), min(b, c.to)
		n++
		frames := to - from
		in, stream, v := t.read(c, from, frames, known)
		s.in = append(s.in, in)
		fmt.Fprintf(&g, "[%d:%s]", n, stream)
		w, h := t.size(c.Piece)
		wide, high := max(1, int(math.Round(w))), max(1, int(math.Round(h)))
		pix := "gbrp"
		see := c.Kind != "video" || c.Turn != 0 || or(c.Opacity, 1) < 1 || c.FadeIn+c.FadeOut > 0 || c.Blend != nil || c.next != nil
		if see {
			pix = "gbrap"
		}
		v = append(v, fmt.Sprintf("scale=%d:%d:flags=bicubic+%s%s", wide, high, exact, c.colour(known)), "format="+pix, "setsar=1")
		if c.Look != nil && c.Kind != "text" {
			look, err := paint(*c.Look, filepath.Join(dir, "look-"+strconv.Itoa(n)+"-"+strconv.Itoa(a)+".cube"))
			if err != nil {
				return s, err
			}
			v = append(v, look...)
		}
		x, y := or(c.X, 0.5)*float64(t.W), or(c.Y, 0.5)*float64(t.H)
		tw, th := float64(wide), float64(high)
		if c.Turn != 0 {
			r := c.Turn * math.Pi / 180
			tw, th = math.Abs(math.Cos(r))*tw+math.Abs(math.Sin(r))*th, math.Abs(math.Sin(r))*tw+math.Abs(math.Cos(r))*th
			tw, th = math.Ceil(tw/2)*2, math.Ceil(th/2)*2
			v = append(v, fmt.Sprintf("rotate=%s:ow=%d:oh=%d:c=none", secs(r), int(tw), int(th)))
		}
		if o := or(c.Opacity, 1); o < 1 {
			v = append(v, "colorchannelmixer=aa="+secs(o))
		}
		// A picture that ends early stands still.
		v = append(v, "tpad=stop=-1:stop_mode=clone", fmt.Sprintf("trim=end_frame=%d", frames))
		// Fades count from the start of the clip, which this part may not have. That is
		// at one second, as they can begin half a frame earlier and time cannot be below 0.
		fade := func(way string, start float64, size int) {
			v = append(v, fmt.Sprintf("fade=t=%s:st=%s:d=%s:alpha=1", way, secs(1+start/fps), secs(float64(size)/fps)))
		}
		v = append(v, fmt.Sprintf("settb=1/%d", t.FPS*1000), fmt.Sprintf("setpts=N/%d/TB+%s/TB", t.FPS, secs(1+float64(from-c.At)/fps)))
		if c.FadeIn > 0 {
			fade("in", 0, c.FadeIn)
		}
		if c.FadeOut > 0 && c.next == nil {
			fade("out", float64(c.Len-c.FadeOut), c.FadeOut)
		}
		left := secs(x - tw/2)
		slide := func(start, size int, enter bool) string { // in the time of this part
			done := fmt.Sprintf("((t*%d-%d+0.5)/%d)", t.FPS, start-a, size)
			if enter {
				return fmt.Sprintf("%s+%d*max(0,1-%s)", left, t.W, done)
			}
			return fmt.Sprintf("%s-%d*max(0,%s)", left, t.W, done)
		}
		where := left
		if k := c.Blend; k != nil {
			switch k.Kind {
			case "fade":
				fade("in", -0.5, k.Len)
			case "black":
				fade("in", float64(k.Len)/2-0.5, (k.Len+1)/2)
			default:
				where = slide(c.At, k.Len, true)
			}
		}
		if c.next != nil {
			switch k := c.next.Blend; k.Kind {
			case "black":
				fade("out", float64(c.Len)-0.5, (k.Len+1)/2)
			case "push":
				where = slide(c.end(), k.Len, false)
			}
		}
		v = append(v, fmt.Sprintf("setpts=PTS+(%s)/TB", secs(float64(c.At-a)/fps-1)))
		fmt.Fprintf(&g, "%s[p%d];", strings.Join(v, ","), n)
		fmt.Fprintf(&g, "[%s][p%d]overlay=x='%s':y=%s:format=gbrp:eof_action=pass:enable='between(t,%s,%s)'[b%d];",
			base, n, where, secs(y-th/2), secs((float64(from-a)-0.5)/fps), secs((float64(to-a)-0.5)/fps), n)
		base = "b" + strconv.Itoa(n)
	}
	fmt.Fprintf(&g, "[%s]trim=end_frame=%d,scale=flags=bicubic+%s:out_color_matrix=bt709:out_range=tv,format=yuv420p", base, b-a, exact)
	s.graph = g.String()
	return s, nil
}

// read opens a clip from a frame on, with one picture for every frame of the timeline.
func (t *Timeline) read(c span, from, frames int, known map[string]Clip) (in []string, stream string, v []string) {
	fps := float64(t.FPS)
	if c.Kind != "video" { // read and changed once, then held by tpad. Before ffmpeg 9, fps gives nothing for one that lasts no time
		return []string{"-i", "file:" + c.Path}, "v:0", []string{fmt.Sprintf("fps=%d", t.FPS), "trim=end_frame=1", "setpts=0"}
	}
	k := known[c.Path]
	at := c.From + float64(from-c.At)/fps*c.Speed
	at = min(at, max(0, k.Length-0.5/max(1, k.Rate))) // past its end it stands still on the last picture
	back := max(0, at-1)
	if k.seek != nil { // the picture at this moment may begin earlier
		back = min(back, k.seek(at))
	}
	in = []string{"-ss", secs(back), "-t", secs(at - back + float64(frames)/fps*c.Speed + 1), "-i", "file:" + c.Path}
	// Shown at a moment is the last picture that began before it, as in a browser.
	v = []string{fmt.Sprintf("setpts=(PTS-%s/TB)/%s-0.0005/TB", secs(at-back), secs(c.Speed)), fmt.Sprintf("fps=%d:round=up:start_time=0", t.FPS)}
	if k.HDR {
		v = append(v, flatten)
	}
	return in, strconv.Itoa(k.video), v
}

func (s span) colour(known map[string]Clip) string {
	if s.Kind != "video" {
		return ""
	}
	return ":in_color_matrix=" + known[s.Path].matrix()
}

// size is how large a picture is in the frame, before it is turned.
func (t *Timeline) size(c *Piece) (float64, float64) {
	w, h, k := float64(c.W), float64(c.H), 1.0
	if c.W <= 0 || c.H <= 0 {
		w, h = float64(t.W), float64(t.H)
	}
	if c.Kind != "text" {
		k = min(float64(t.W)/w, float64(t.H)/h)
	}
	return w * k * c.Scale, h * k * c.Scale
}

// matrix is how the colours of a video are stored. Files often do not say, and
// browsers then go by the size too.
func (c Clip) matrix() string {
	if c.HDR {
		return "bt709" // after flatten
	}
	switch c.colours {
	case "bt709", "bt2020nc":
		return map[string]string{"bt709": "bt709", "bt2020nc": "bt2020"}[c.colours]
	case "smpte170m", "bt470bg":
		return "bt601"
	}
	if min(c.W, c.H) < 720 {
		return "bt601"
	}
	return "bt709"
}

// paint gives the filters for light and colour, which work on red, green and blue.
// They read a table from the file called name.
func paint(r edit.Recipe, name string) ([]string, error) {
	table, colour := r.Cube()
	if table == nil {
		return nil, nil
	}
	l := []string{"lut1d=file='" + escape(name) + "':interp=linear"}
	if colour != 1 {
		l = append(l, saturate(colour, 0.2126, 0.7152))
	}
	return l, os.WriteFile(name, table, 0o600)
}

// paintHDR is paint for HDR pictures. It may need a second file, name + ".2.cube".
func (c Clip) paintHDR(r edit.Recipe, name string) ([]string, error) {
	table, back, colour := r.CubeHDR(c.transfer == "smpte2084")
	if table == nil {
		return nil, nil
	}
	l := []string{"lut1d=file='" + escape(name) + "':interp=linear"}
	if colour != 1 {
		l = append(l, saturate(colour, 0.2627, 0.678))
	}
	err := os.WriteFile(name, table, 0o600)
	if back != nil {
		l = append(l, "lut1d=file='"+escape(name+".2.cube")+"':interp=linear")
		err = errors.Join(err, os.WriteFile(name+".2.cube", back, 0o600))
	}
	return l, err
}

// saturate moves colours away from grey, or towards it. red and green are their parts of brightness.
func saturate(k, red, green float64) string {
	r, g, b := red*(1-k), green*(1-k), (1-red-green)*(1-k)
	f := secs
	return "colorchannelmixer=" + strings.Join([]string{"rr=" + f(r+k), "rg=" + f(g), "rb=" + f(b), "gr=" + f(r), "gg=" + f(g+k), "gb=" + f(b), "br=" + f(r), "bg=" + f(g), "bb=" + f(b+k)}, ":")
}

// escape writes a file name for use between quotes inside a filter.
func escape(p string) string {
	return strings.NewReplacer(`\`, `/`, `:`, `\:`, `'`, `'\\\''`).Replace(filepath.ToSlash(p))
}

// mix makes all of the sound at once, which is quick, and says whether there is any.
func (t Tool) mix(ctx context.Context, p *Timeline, known map[string]Clip, out string) (bool, error) {
	fps := float64(p.FPS)
	var in []string
	var g, names strings.Builder
	n := 0
	for _, k := range p.Tracks {
		if k.Off {
			continue
		}
		for _, c := range spans(k) {
			volume := or(c.Volume, 1)
			if volume == 0 || c.Kind == "photo" || c.Kind == "text" || c.Kind == "video" && !known[c.Path].Audio {
				continue
			}
			long := float64(c.to-c.At) / fps
			in = append(in, "-vn", "-ss", secs(c.From), "-t", secs(long*c.Speed+0.1), "-i", "file:"+c.Path)
			v := []string{"aresample=48000:async=1:first_pts=0:min_hard_comp=0.03", "aformat=sample_fmts=fltp:channel_layouts=stereo", "asetpts=PTS-STARTPTS"}
			for left := c.Speed; math.Abs(left-1) > 1e-6; {
				step := min(2, max(0.5, left))
				v = append(v, "atempo="+secs(step))
				left /= step
			}
			v = append(v, "atrim=end="+secs(long), "volume="+secs(volume))
			fade := func(way string, start, size int) {
				if size > 0 {
					v = append(v, fmt.Sprintf("afade=t=%s:st=%s:d=%s:curve=tri", way, secs(float64(start)/fps), secs(float64(size)/fps)))
				}
			}
			fade("in", 0, c.FadeIn)
			if c.Blend != nil {
				fade("in", 0, c.Blend.Len)
			}
			if c.next != nil {
				fade("out", c.Len, c.over())
			} else {
				fade("out", c.Len-c.FadeOut, c.FadeOut)
			}
			v = append(v, fmt.Sprintf("adelay=%d:all=1", int(math.Round(float64(c.At)/fps*1000))))
			fmt.Fprintf(&g, "[%d:a:0]%s[s%d];", n, strings.Join(v, ","), n)
			fmt.Fprintf(&names, "[s%d]", n)
			n++
		}
	}
	if n == 0 {
		return false, nil
	}
	total := secs(float64(p.length()) / fps)
	fmt.Fprintf(&g, "%samix=inputs=%d:normalize=0:duration=longest:dropout_transition=0,apad=whole_dur=%s,atrim=end=%s,alimiter=limit=0.98:level=0[a]", names.String(), n, total, total)
	// A long timeline does not fit on a command line.
	script := out + ".txt"
	if err := os.WriteFile(script, []byte(g.String()), 0o600); err != nil {
		return false, err
	}
	err := t.run(ctx, append(in, "-/filter_complex", script, "-map", "[a]", "-c:a", "aac", "-b:a", "192k", "-y", "file:"+out), 0, nil)
	return err == nil, err
}
