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
	"math"
	"os"
	"os/exec"
	"path/filepath"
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

func (t Tool) Ready() bool { return t.FFmpeg != "" && t.FFprobe != "" }

// Clip is what a video file says about itself.
type Clip struct {
	Path          string
	W, H          int // as shown
	Rotation      int // counter-clockwise, as stored in the file
	Start, Length float64
	Rate          float64 // frames a second
	HDR           bool
	Codec, Pix    string // such as h264 and yuv420p
	Sound         string // such as aac
	Size          int64
	Bits          int      // a second, of the picture alone; 0 when the file does not say
	Frames        int      // 0 when the file does not say
	Sounds        []string // the kind of every sound track
	Texts         []string // the kind of every subtitle track
	rates         []int    // bits a second of every sound track, 0 when the file does not say
	square        bool     // its pixels are, as nearly all are
	video         int      // stream number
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
			Index                                                                                   int
			Codec_type, Codec_name, Pix_fmt, Color_transfer, Color_space, Avg_frame_rate, Time_base string
			Extradata_hash, Sample_rate, Duration, Sample_aspect_ratio, Bit_rate, Nb_frames         string
			Width, Height, Channels                                                                 int
			Disposition                                                                             struct{ Attached_pic int }
			Side_data_list                                                                          []struct{ Rotation float64 }
		}
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return c, err
	}
	c = Clip{Path: path, video: -1, same: strings.ToLower(filepath.Ext(path))}
	c.Length, _ = strconv.ParseFloat(in.Format.Duration, 64)
	c.Start, _ = strconv.ParseFloat(in.Format.Start_time, 64)
	c.Size, _ = strconv.ParseInt(in.Format.Size, 10, 64)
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
			c.Sounds, c.rates = append(c.Sounds, s.Codec_name), append(c.rates, n)
		case "subtitle":
			c.Texts = append(c.Texts, s.Codec_name)
		}
		switch {
		case s.Codec_type == "video" && c.video < 0 && s.Disposition.Attached_pic == 0:
			c.video, c.W, c.H, c.Codec, c.Pix = s.Index, s.Width, s.Height, s.Codec_name, s.Pix_fmt
			c.colours = s.Color_space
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
			c.HDR = s.Color_transfer == "smpte2084" || s.Color_transfer == "arib-std-b67"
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
	b, err := t.output(ctx, t.FFprobe, "-v", "error", "-select_streams", "v:0", "-read_intervals", secs(at)+"%+#1",
		"-show_entries", "packet=pts_time", "-of", "csv=p=0", "file:"+path)
	if err != nil {
		return 0, err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	v, err := strconv.ParseFloat(strings.Trim(line, ", \r"), 64)
	if err != nil {
		return 0, errors.New("no cutting point found")
	}
	return max(0, v), nil
}

// Copies says whether an edit can be made without encoding the video again.
func Copies(r edit.Recipe, path string) bool {
	if r.Exact || r.Crop != nil || r.Flip || r.Speed != 0 {
		return false
	}
	if r.Turn != 0 { // these files can say "show me turned"
		switch strings.ToLower(filepath.Ext(path)) {
		case ".mp4", ".m4v", ".mov":
		default:
			return false
		}
	}
	return true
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
	parts, total := r.Parts, 0.0
	if len(parts) == 0 {
		parts = [][2]float64{{0, c.Length}}
	}
	for i := range parts {
		parts[i][1] = min(parts[i][1], c.Length)
		if parts[i][1]-parts[i][0] < 0.001 {
			return errors.New("one of the parts is past the end of the video")
		}
		total += parts[i][1] - parts[i][0]
	}
	if !Copies(r, path) {
		return t.encode(ctx, c, out, r, parts, total, done)
	}
	var args []string
	stream := strconv.Itoa(c.video)
	if r.Turn != 0 {
		args = append(args, "-display_rotation:v:0", strconv.Itoa(half(c.Rotation-90*r.Turn)))
	}
	if len(parts) == 1 {
		if a := parts[0][0]; a > 0 {
			args = append(args, "-ss", secs(a+0.001)) // just after, or rounding could land on the keyframe before
		}
		args = append(args, "-i", "file:"+path)
		if len(r.Parts) > 0 {
			args = append(args, "-t", secs(total))
		}
	} else {
		list := []entry{}
		for _, p := range parts {
			list = append(list, entry{path, c.Start + p[0], c.Start + p[1]})
		}
		f, err := writeList(out, list)
		if err != nil {
			return err
		}
		defer os.Remove(f)
		stream = "v:0"
		args = append(args, "-f", "concat", "-safe", "0", "-i", "file:"+f)
	}
	args = append(args, "-map", "0:"+stream, "-c", "copy", "-avoid_negative_ts", "make_zero")
	if r.Mute {
		args = append(args, "-an")
	} else {
		args = append(args, "-map", "0:a?")
	}
	return t.run(ctx, append(args, finish(out)...), total, done)
}

type entry struct {
	path    string
	in, out float64 // out 0: to the end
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

// Screens without HDR, and the H.264 made here, need its brightness brought into their range.
const flatten = "zscale=t=linear:npl=203" + toSDR

// brighter is for the copies made with "HDR to SDR". It takes white to be 100 nits, as tonemap does.
const brighter = "zscale=t=linear:npl=100" + toSDR

const toSDR = ",format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"

func (t Tool) encode(ctx context.Context, c Clip, out string, r edit.Recipe, parts [][2]float64, total float64, done func(float64)) error {
	sound := c.Audio && !r.Mute
	s := shot{spec: Spec{Codec: "h264", Level: Best}, large: c.W*c.H >= 1920*1080}
	var graph, pads strings.Builder
	for i, p := range parts {
		in := []string{"-t", secs(p[1] - p[0]), "-i", "file:" + c.Path}
		if p[0] > 0 {
			in = append([]string{"-ss", secs(p[0])}, in...)
		}
		s.in = append(s.in, in)
		fmt.Fprintf(&pads, "[%d:%d]", i, c.video)
		if sound {
			fmt.Fprintf(&pads, "[%d:a:0]", i)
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
		v = append(v, flatten)
	}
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
	cw, ch := min(even(float64(w)*box[2]), w/2*2), min(even(float64(h)*box[3]), h/2*2)
	if cw != w || ch != h {
		v = append(v, fmt.Sprintf("crop=%d:%d:%d:%d", cw, ch, min(w-cw, int(math.Round(float64(w)*box[0]))), min(h-ch, int(math.Round(float64(h)*box[1])))))
	}
	if speed != 1 {
		v = append(v, "setpts=PTS/"+secs(speed))
		if speed > 1 && c.Rate > 0 { // do not keep four times the frames
			v = append(v, "fps="+secs(c.Rate))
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
// are fitted inside it.
func (t Tool) Join(ctx context.Context, l []Clip, out string, done func(float64)) error {
	total := 0.0
	for _, c := range l {
		total += c.Length
	}
	if Alike(l) {
		list := []entry{}
		for _, c := range l {
			list = append(list, entry{path: c.Path})
		}
		f, err := writeList(out, list)
		if err != nil {
			return err
		}
		defer os.Remove(f)
		args := []string{"-f", "concat", "-safe", "0"}
		if l[0].Rotation != 0 {
			args = append(args, "-display_rotation:v:0", strconv.Itoa(half(l[0].Rotation)))
		}
		args = append(args, "-i", "file:"+f, "-map", "0:v:0", "-map", "0:a?", "-c", "copy")
		return t.run(ctx, append(args, finish(out)...), total, done)
	}
	s := shot{spec: Spec{Codec: "h264", Level: Best}, total: total}
	var graph, pads strings.Builder
	w, h, rate := l[0].W/2*2, l[0].H/2*2, l[0].Rate
	if rate <= 0 || rate > 120 {
		rate = 30
	}
	for i, c := range l {
		s.in = append(s.in, []string{"-i", "file:" + c.Path})
		fmt.Fprintf(&graph, "[%d:%d]", i, c.video)
		if c.HDR {
			graph.WriteString(flatten + ",")
		}
		fmt.Fprintf(&graph, "scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=%d:%d:-1:-1,setsar=1,fps=%s,format=yuv420p[v%d];", w, h, w, h, secs(rate), i)
		if c.Audio {
			fmt.Fprintf(&graph, "[%d:a:0]aresample=48000,aformat=channel_layouts=stereo,apad,atrim=duration=%s[a%d];", i, secs(c.Length), i)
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
	args := []string{"-v", "error", "-nostdin", "-ss", secs(at), "-i", "file:" + path, "-map", "0:" + strconv.Itoa(c.video), "-frames:v", "1"}
	if c.HDR {
		args = append(args, "-vf", flatten)
	}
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
