// Package clip cuts, changes and joins videos by running ffmpeg. Cutting alone
// copies the video as it is, which takes seconds and loses nothing.
package clip

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"storedit/internal/edit"
	"storedit/internal/meta"
)

type Tool struct {
	FFmpeg, FFprobe string
	Brake           *Brake
	gpu             *gpu
}

// Find looks for ffmpeg and ffprobe, which are installed together.
func Find() Tool {
	t := Tool{Brake: &Brake{}, gpu: &gpu{}}
	t.FFmpeg, _ = exec.LookPath("ffmpeg")
	t.FFprobe, _ = exec.LookPath("ffprobe")
	return t
}

// Old says whether this ffmpeg is from before 8.1, which cannot join the tiles of a phone's HEIC photo and
// misplaces the sound of some videos that do not start at 0. One that does not say its number is taken as new.
func Old(ffmpeg string) bool {
	b, err := exec.Command(ffmpeg, "-version").Output()
	return err == nil && older(string(b))
}

func older(says string) bool {
	m := numbered.FindStringSubmatch(says)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major < 8 || major == 8 && minor < 1
}

var numbered = regexp.MustCompile(`^ffmpeg version n?(\d+)\.(\d+)`)

func (t Tool) Ready() bool { return t.FFmpeg != "" && t.FFprobe != "" }

// Stream is which one in the file has the picture. A cover is another.
func (c Clip) Stream() int { return c.video }

// Clip is what a video file says about itself.
type Clip struct {
	Path          string
	W, H          int // as shown
	Rotation      int // counter-clockwise, as stored in the file
	Start, Length float64
	Rate          float64 // frames a second
	HDR           bool
	transfer      string // how HDR stores brightness: smpte2084 (PQ) or arib-std-b67 (HLG)
	Codec, Pix    string // such as h264 and yuv420p
	Sound         string // such as aac
	Size          int64
	Bits          int                      // a second, of the picture alone; 0 when the file does not say
	Frames        int                      // 0 when the file does not say
	Sounds        []string                 // the kind of every sound track
	Texts         []string                 // the kind of every subtitle track
	rates         []int                    // bits a second of every sound track, 0 when the file does not say
	channels      []int                    // of every sound track
	gaps          []bool                   // the sound tracks that must not be copied, once listen has looked
	seek          func(at float64) float64 // for the studio: from where to read, so that the picture at a moment comes out
	late          float64                  // seconds from the start of the file to the first picture
	whole         float64                  // seconds until the last of its streams ends
	square        bool                     // its pixels are, as nearly all are
	video         int                      // stream number
	Audio         bool
	Camera        string
	Taken         time.Time // on the clock where it was made, held as UTC; zero when the file does not say
	colours       string    // how they are stored, such as bt709; often empty
	same          string    // files with the same text here can be joined without encoding
}

func (t Tool) Probe(ctx context.Context, path string) (c Clip, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	b, err := t.output(ctx, t.FFprobe, "-v", "error", "-of", "json", "-show_streams", "-show_format", "-show_data_hash", "md5", "file:"+path)
	if err != nil {
		return c, err
	}
	var in struct {
		Format struct {
			Duration, Start_time, Size string
			Tags                       map[string]string
		}
		Streams []struct {
			Index                                                                                       int
			Codec_type, Codec_name, Pix_fmt, Color_transfer, Color_space, Avg_frame_rate, Time_base     string
			Extradata_hash, Sample_rate, Duration, Start_time, Sample_aspect_ratio, Bit_rate, Nb_frames string
			Width, Height, Channels                                                                     int
			Disposition                                                                                 struct{ Attached_pic int }
			Side_data_list                                                                              []struct{ Rotation float64 }
		}
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return c, err
	}
	c = Clip{Path: path, video: -1, same: strings.ToLower(filepath.Ext(path))}
	c.Length, _ = strconv.ParseFloat(in.Format.Duration, 64)
	c.Start, _ = strconv.ParseFloat(in.Format.Start_time, 64)
	c.Size, _ = strconv.ParseInt(in.Format.Size, 10, 64)
	if e := strings.ToLower(filepath.Ext(path)); (e == ".mkv" || e == ".webm") && c.Start > 0 && c.Length > c.Start {
		c.Length -= c.Start // these say when they end
	}
	c.whole = c.Length
	tag := func(names ...string) string {
		for _, n := range names {
			for k, v := range in.Format.Tags {
				if strings.EqualFold(k, n) {
					return v
				}
			}
		}
		return ""
	}
	c.Camera = meta.Camera(tag("com.apple.quicktime.make", "com.android.manufacturer", "make"), tag("com.apple.quicktime.model", "com.android.model", "model"))
	for _, f := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} { // the usual creation_time is UTC, which is not what a clock there showed
		if d, err := time.Parse(f, tag("com.apple.quicktime.creationdate")); err == nil {
			c.Taken = time.Date(d.Year(), d.Month(), d.Day(), d.Hour(), d.Minute(), d.Second(), 0, time.UTC)
			break
		}
	}
	for _, s := range in.Streams {
		switch s.Codec_type {
		case "audio":
			n, _ := strconv.Atoi(s.Bit_rate)
			c.Sounds, c.rates, c.channels = append(c.Sounds, s.Codec_name), append(c.rates, n), append(c.channels, s.Channels)
		case "subtitle":
			c.Texts = append(c.Texts, s.Codec_name)
		}
		switch {
		case s.Codec_type == "video" && c.video < 0 && s.Disposition.Attached_pic == 0:
			c.video, c.W, c.H, c.Codec, c.Pix = s.Index, s.Width, s.Height, s.Codec_name, s.Pix_fmt
			c.colours = s.Color_space
			if v, err := strconv.ParseFloat(s.Start_time, 64); err == nil {
				c.late = max(0, v-c.Start)
			}
			c.Bits, _ = strconv.Atoi(s.Bit_rate)
			c.Frames, _ = strconv.Atoi(s.Nb_frames)
			for _, d := range s.Side_data_list {
				if d.Rotation != 0 {
					c.Rotation = int(math.Round(d.Rotation))
				}
			}
			if a, b, ok := strings.Cut(s.Avg_frame_rate, "/"); ok {
				n, _ := strconv.ParseFloat(a, 64)
				d, _ := strconv.ParseFloat(b, 64)
				if d > 0 {
					c.Rate = n / d
				}
			}
			if d, err := strconv.ParseFloat(s.Duration, 64); err == nil && d > 0 {
				c.Length = d // sound often runs on a little longer
			}
			c.square = s.Sample_aspect_ratio == "" || s.Sample_aspect_ratio == "1:1" || s.Sample_aspect_ratio == "0:1"
			if c.HDR = s.Color_transfer == "smpte2084" || s.Color_transfer == "arib-std-b67"; c.HDR {
				c.transfer = s.Color_transfer
			}
			c.same += fmt.Sprint(" v ", s.Codec_name, s.Pix_fmt, s.Width, "x", s.Height, s.Time_base, s.Extradata_hash, c.Rotation)
		case s.Codec_type == "audio" && !c.Audio:
			c.Audio, c.Sound = true, s.Codec_name
			c.same += fmt.Sprint(" a ", s.Codec_name, s.Sample_rate, s.Channels, s.Extradata_hash)
		}
	}
	if c.video < 0 || c.W == 0 || c.H == 0 {
		return c, errors.New("there is no video in this file")
	}
	if c.Rotation%180 != 0 {
		c.W, c.H = c.H, c.W
	}
	return c, nil
}

// Keyframe finds the last point up to at where this video can be cut without
// encoding it again.
func (t Tool) Keyframe(ctx context.Context, path string, at float64) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	c, err := t.Probe(ctx, path)
	if err != nil {
		return 0, err
	}
	return t.keyframe(ctx, c, at)
}

func (t Tool) keyframe(ctx context.Context, c Clip, at float64) (float64, error) {
	// Just after, so that asking for a keyframe gives that one and not the one before.
	b, err := t.output(ctx, t.FFprobe, "-v", "error", "-select_streams", strconv.Itoa(c.video), "-read_intervals", secs(c.Start+at+0.001)+"%+#1",
		"-show_entries", "packet=pts_time", "-of", "csv=p=0", "file:"+c.Path)
	if err != nil {
		return 0, err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	v, err := strconv.ParseFloat(strings.Trim(line, ", \r"), 64)
	if err != nil {
		return 0, errors.New("no cutting point found")
	}
	return max(0, v-c.Start), nil
}

// Copies says whether an edit can be made without encoding the video again.
func Copies(r edit.Recipe, path string) bool {
	if r.Exact || r.Crop != nil || r.Flip || r.Speed != 0 || !r.Look().Empty() {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v", ".mov":
		return true
	case ".mkv", ".webm":
		return r.Turn == 0 // these files cannot say "show me turned"
	}
	return r.Turn == 0 && (len(r.Parts) == 0 || len(r.Parts) == 1 && r.Parts[0][0] == 0)
}

// Ext is the kind of file an edit makes.
func Ext(r edit.Recipe, path string) string {
	if e := strings.ToLower(filepath.Ext(path)); Copies(r, path) && e != ".m4v" {
		return e
	}
	return ".mp4"
}

// Edit writes the edited video to out, whose name ends in Ext. done is told how
// far along it is, 0 to 1.
func (t Tool) Edit(ctx context.Context, path, out string, r edit.Recipe, done func(float64)) error {
	c, err := t.Probe(ctx, path)
	if err != nil {
		return err
	}
	parts := slices.Clone(r.Parts)
	if len(parts) == 0 {
		parts = [][2]float64{{0, c.Length}}
	}
	for i := range parts {
		parts[i][1] = min(parts[i][1], c.Length)
		if parts[i][1]-parts[i][0] < 0.001 {
			return errors.New("one of the parts is past the end of the video")
		}
	}
	heard := func(parts []stretch, copied bool) error {
		if err := t.follows(ctx, c, out, parts, r, copied); err != nil || r.Mute {
			return err
		}
		return t.inStep(ctx, c, out, parts, r.Speed, copied)
	}
	if Copies(r, path) {
		l, err := t.cuts(ctx, c, parts)
		if err == nil {
			err = t.copied(ctx, c, out, r, l, done)
		}
		if err == nil {
			err = heard(l, true)
		}
		if err == nil || ctx.Err() != nil || strings.Contains(err.Error(), "No space left") {
			return err
		}
		if strings.EqualFold(filepath.Ext(out), ".webm") { // the encoder makes other kinds
			log.Printf("%s cannot be cut without encoding it: %v", filepath.Base(path), err)
			return Message("This video cannot be cut there without encoding it. Choose exact cuts.")
		}
		log.Printf("%s cannot be cut without encoding it (%v), so it is encoded", filepath.Base(path), err)
	}
	once := func(t Tool) error {
		if err := t.encode(ctx, c, out, r, parts, total(stretches(parts)), done); err != nil {
			return err
		}
		return heard(stretches(parts), false)
	}
	if err = once(t); errors.Is(err, Slipped) && t.Engine() != nil {
		log.Printf("%s: %s made it, trying the processor", filepath.Base(path), t.Engine())
		t.gpu = nil
		err = once(t)
	}
	return err
}

// copied makes an edit that leaves the pictures as they are.
func (t Tool) copied(ctx context.Context, c Clip, out string, r edit.Recipe, parts []stretch, done func(float64)) error {
	total := total(parts)
	if spliced(c.Path, parts) {
		turned, l := c.Rotation-90*r.Turn, make([]Clip, len(parts))
		for i := range l {
			l[i] = c
		}
		if err := t.splice(ctx, l, parts, out, &turned, r.Mute, done); err != nil {
			return err
		}
		n, err := t.Probe(ctx, out)
		if err == nil && math.Abs(n.Length-total) > 0.3 {
			err = fmt.Errorf("it lasts %.2f s in place of %.2f", n.Length, total)
		}
		if err == nil {
			err = t.tidy(ctx, n, parts)
		}
		return err
	}
	var args []string
	stream := strconv.Itoa(c.video)
	if r.Turn != 0 {
		args = append(args, "-display_rotation:v:0", strconv.Itoa(half(c.Rotation-90*r.Turn)))
	}
	if a := parts[0].from; a > 0 {
		args = append(args, "-ss", secs(a+0.001)) // just after, or rounding could land on the keyframe before
	}
	args = append(args, "-i", "file:"+c.Path)
	if len(r.Parts) > 0 {
		args = append(args, "-t", secs(total))
	}
	zero := "make_zero"
	if parts[0].from == 0 { // pictures from before the start, which phones leave in a trimmed video, stay hidden
		zero = "disabled"
	}
	args = append(args, "-map", "0:"+stream, "-c", "copy", "-avoid_negative_ts", zero)
	if r.Mute {
		args = append(args, "-an")
	} else {
		args = append(args, "-map", "0:a?")
	}
	return t.run(ctx, append(args, finish(out)...), total, done)
}

type entry struct {
	path    string
	in, out float64 // out 0: all of it
	long    float64 // until the next one starts, 0: as long as it is
}

func writeList(out string, l []entry) (string, error) {
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	for _, e := range l {
		p, err := filepath.Abs(e.path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "file 'file:%s'\n", strings.ReplaceAll(filepath.ToSlash(p), "'", `'\''`))
		if e.out > 0 {
			fmt.Fprintf(&b, "inpoint %s\noutpoint %s\n", secs(e.in), secs(e.out))
		}
		if e.long > 0 {
			fmt.Fprintf(&b, "duration %s\n", secs(e.long))
		}
	}
	name := out + ".txt"
	return name, os.WriteFile(name, []byte(b.String()), 0o600)
}

func half(deg int) int {
	for deg > 180 {
		deg -= 360
	}
	for deg <= -180 {
		deg += 360
	}
	return deg
}

func finish(out string) []string {
	if e := strings.ToLower(filepath.Ext(out)); e == ".mp4" || e == ".mov" { // the index first, so playing starts at once
		return []string{"-movflags", "+faststart", "-y", "file:" + out}
	}
	return []string{"-y", "file:" + out}
}

// fresh leaves out what Dolby Vision and HDR10+ say about every picture. It is about
// the picture before the edit, and players do without.
const fresh = "sidedata=mode=delete:type=DOVI_RPU_BUFFER,sidedata=mode=delete:type=DOVI_METADATA,sidedata=mode=delete:type=DYNAMIC_HDR_PLUS"

// keeps is how a video that stays HDR is encoded: H.264 is hardly ever played in ten bits.
var keeps = Spec{Codec: "hevc", Level: Best, Deep: true}

// Screens without HDR, and the H.264 made here, need its brightness brought into their range.
const flatten = "zscale=t=linear:npl=203" + toSDR

// brighter is for the copies made with "HDR to SDR". It takes white to be 100 nits, as tonemap does.
const brighter = "zscale=t=linear:npl=100" + toSDR

const toSDR = ",format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"

// ToSDR gives filters for pictures whose brightness is stored as HDR video does, in the numbers of its standard.
func ToSDR(transfer int) string {
	name := map[int]string{16: "smpte2084", 18: "arib-std-b67"}[transfer]
	if name == "" {
		return ""
	}
	return "setparams=color_primaries=bt2020:color_trc=" + name + ":colorspace=bt2020nc," + flatten
}

// shape gives the filters that turn and crop, and the size that is left.
func (c Clip) shape(r edit.Recipe) (v []string, cw, ch int) {
	if r.Flip {
		v = append(v, "hflip")
	}
	v = append(v, [][]string{{}, {"transpose=1"}, {"hflip", "vflip"}, {"transpose=2"}}[r.Turn]...)
	w, h := c.W, c.H
	if r.Turn%2 == 1 {
		w, h = h, w
	}
	box := [4]float64{0, 0, 1, 1}
	if r.Crop != nil {
		box = *r.Crop
	}
	even := func(n float64) int { return max(2, int(math.Round(n/2))*2) }
	cw, ch = min(even(float64(w)*box[2]), w/2*2), min(even(float64(h)*box[3]), h/2*2)
	if cw != w || ch != h {
		v = append(v, fmt.Sprintf("crop=%d:%d:%d:%d", cw, ch, min(w-cw, int(math.Round(float64(w)*box[0]))), min(h-ch, int(math.Round(float64(h)*box[1])))))
	}
	return v, cw, ch
}

func (t Tool) encode(ctx context.Context, c Clip, out string, r edit.Recipe, parts [][2]float64, total float64, done func(float64)) error {
	sound := c.Audio && !r.Mute
	s := shot{spec: Spec{Codec: "h264", Level: Best}, large: c.W*c.H >= 1920*1080}
	var graph, pads strings.Builder
	for i, p := range parts {
		in, lead, start := t.open(ctx, c, p[0], p[1]-p[0])
		s.in = append(s.in, in)
		fmt.Fprintf(&graph, "[%d:%d]%s[p%d];", i, c.video, start, i)
		fmt.Fprintf(&pads, "[p%d]", i)
		if sound {
			early := ""
			if lead > 0 {
				early = fmt.Sprintf("atrim=start=%s,asetpts=PTS-%[1]s/TB,", secs(lead))
			}
			fmt.Fprintf(&graph, "[%d:a:0]%s[s%d];", i, early+piece(p[1]-p[0]), i)
			fmt.Fprintf(&pads, "[s%d]", i)
		}
	}
	a := 0
	if sound {
		a = 1
	}
	fmt.Fprintf(&graph, "%sconcat=n=%d:v=1:a=%d[v0]", pads.String(), len(parts), a)
	if sound {
		graph.WriteString("[a0]")
	}
	speed := r.Speed
	if speed == 0 {
		speed = 1
	}
	var v []string
	if c.HDR {
		s.spec, v = keeps, append(v, fresh)
	}
	turned, cw, ch := c.shape(r)
	v = append(v, turned...)
	if speed != 1 {
		v = append(v, "setpts=PTS/"+secs(speed))
		if speed > 1 && c.Rate > 0 { // do not keep four times the frames
			v = append(v, "fps="+secs(c.Rate))
		}
	}
	if table := out + ".cube"; !r.Look().Empty() { // last, when there are fewest pixels left
		defer os.Remove(table)
		look, err := paint(r, table)
		from, to, deep, flat := c.matrix(), "bt709", "gbrp10le", "yuv420p" // in ten bits, or skies would show steps
		if c.HDR {
			defer os.Remove(table + ".2.cube")
			look, err = c.paintHDR(r, table)
			from, to, deep, flat = "bt2020", "bt2020", "gbrp12le", "yuv420p10le"
		}
		if err != nil {
			return err
		}
		if look != nil {
			v = append(v, "scale=flags=bicubic+"+exact+":in_color_matrix="+from, "format="+deep)
			v = append(append(v, look...), "scale=flags=bicubic+"+exact+":out_color_matrix="+to+":out_range=tv", "format="+flat)
		}
	}
	graph.WriteString(";[v0]" + strings.Join(append(v, "null"), ","))
	if sound {
		var l []string
		for left := speed; left != 1; {
			step := min(2, max(0.5, left))
			l = append(l, "atempo="+secs(step))
			left /= step
		}
		s.sound = c.kbits(0, 192)
		s.after = "[a0]" + strings.Join(append(l, "anull"), ",") + "[a]"
	}
	s.graph, s.w, s.h, s.total = graph.String(), cw, ch, total/speed
	return t.render(ctx, s, out, done)
}

// Alike says whether Join can copy these clips.
func Alike(l []Clip) bool {
	for _, c := range l {
		if c.same != l[0].same {
			return false
		}
	}
	return true
}

// JoinExt is the kind of file Join makes.
func JoinExt(l []Clip) string {
	if Alike(l) {
		return Ext(edit.Recipe{}, l[0].Path)
	}
	return ".mp4"
}

// Join puts clips one after the other. Clips of another shape than the first
// are fitted inside it. The result is HDR if all of them are, in the same way.
func (t Tool) Join(ctx context.Context, l []Clip, out string, done func(float64)) error {
	total := 0.0
	for _, c := range l {
		total += c.Length
	}
	if Alike(l) {
		parts := make([]stretch, len(l))
		for i, c := range l {
			parts[i].to = max(c.whole, c.Length)
		}
		return t.splice(ctx, l, parts, out, &l[0].Rotation, false, done)
	}
	s := shot{spec: Spec{Codec: "h264", Level: Best}, total: total}
	var graph, pads strings.Builder
	w, h, rate := l[0].W/2*2, l[0].H/2*2, l[0].Rate
	if rate <= 0 || rate > 120 {
		rate = 30
	}
	hdr, pix := l[0].HDR && !slices.ContainsFunc(l, func(c Clip) bool { return c.transfer != l[0].transfer }), "yuv420p"
	if hdr {
		s.spec, pix = keeps, "yuv420p10le"
	}
	for i, c := range l {
		s.in = append(s.in, []string{"-i", "file:" + c.Path})
		fmt.Fprintf(&graph, "[%d:%d]", i, c.video)
		if hdr {
			graph.WriteString(fresh + ",")
		} else if c.HDR {
			graph.WriteString(flatten + ",")
		}
		fmt.Fprintf(&graph, "scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=%d:%d:-1:-1,setsar=1,fps=%s,format=%s[v%d];", w, h, w, h, secs(rate), pix, i)
		if c.Audio {
			fmt.Fprintf(&graph, "[%d:a:0]"+steady+",aresample=48000,aformat=channel_layouts=stereo,apad,atrim=duration=%s[a%d];", i, secs(c.Length), i)
		} else {
			fmt.Fprintf(&graph, "anullsrc=r=48000:cl=stereo,atrim=duration=%s[a%d];", secs(c.Length), i)
		}
		fmt.Fprintf(&pads, "[v%d][a%d]", i, i)
	}
	fmt.Fprintf(&graph, "%sconcat=n=%d:v=1:a=1[v0][a0];[v0]null", pads.String(), len(l))
	s.graph, s.after, s.w, s.h = graph.String(), "[a0]anull[a]", w, h
	return t.render(ctx, s, out, done)
}

// Frame saves one moment of a video as a JPEG.
func (t Tool) Frame(ctx context.Context, path string, at float64) ([]byte, error) {
	c, err := t.Probe(ctx, path)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	last := 0.05
	if c.Rate > 0 {
		last = 1.5 / c.Rate
	}
	at = max(0, min(at, c.Length-last))
	in, _, look := t.open(ctx, c, at, 5)
	if c.HDR {
		look += "," + flatten
	}
	args := slices.Concat([]string{"-v", "error", "-nostdin"}, in, []string{"-map", "0:" + strconv.Itoa(c.video), "-frames:v", "1", "-vf", look})
	b, err := t.output(ctx, t.FFmpeg, append(args, "-q:v", "2", "-f", "mjpeg", "pipe:1")...)
	if err == nil && len(b) == 0 {
		err = errors.New("ffmpeg returned no frame")
	}
	return b, err
}

func secs(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }

func (t Tool) output(ctx context.Context, name string, args ...string) ([]byte, error) {
	var out, errs bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", filepath.Base(name), err, bytes.TrimSpace(errs.Bytes()))
	}
	return out.Bytes(), nil
}

// run starts ffmpeg behind everything else the computer is doing.
func (t Tool) run(ctx context.Context, args []string, total float64, done func(float64)) error {
	cmd := exec.CommandContext(ctx, t.FFmpeg, append([]string{"-v", "error", "-nostdin", "-nostats", "-progress", "pipe:1"}, args...)...)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	lines, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := startQuietly(cmd); err != nil {
		return err
	}
	t.Brake.watch(cmd.Process)
	for s := bufio.NewScanner(lines); s.Scan(); {
		if v, ok := strings.CutPrefix(s.Text(), "out_time_us="); ok && total > 0 && done != nil {
			if us, err := strconv.ParseFloat(v, 64); err == nil {
				done(min(1, max(0, us/1e6/total)))
			}
		}
	}
	t.Brake.watch(nil) // before Wait, after which its number may belong to another program
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := bytes.TrimSpace(errs.Bytes())
		if len(msg) > 600 {
			msg = msg[len(msg)-600:]
		}
		return fmt.Errorf("ffmpeg: %w: %s", err, msg)
	}
	return nil
}
