package clip

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
)

// Want is what someone asks a converted video to be.
type Want struct {
	Format string `json:"format"` // h264, hevc, av1, gif, sdr: H.264 from HDR, or same: only another kind of file
	Level  Level  `json:"level,omitempty"`
	Side   int    `json:"side,omitempty"` // most pixels on the short side, 0 as it is
	Fit    int64  `json:"fit,omitempty"`  // most bytes, in place of Level
}

// Message is a reason a person can understand.
type Message string

func (m Message) Error() string { return string(m) }

// Already says that a copy would be no use, as the file is small enough as it is.
type Already string

func (m Already) Error() string { return string(m) }

// Check says what is wrong with w, if anything.
func (w Want) Check() error {
	switch w.Format {
	case "h264", "hevc", "av1", "gif", "sdr", "same":
	default:
		return Message("Choose a format from the list.")
	}
	if w.Level < 0 || w.Level > Small || w.Side < 0 || w.Side > 8640 || w.Side > 0 && w.Side < 120 {
		return Message("Choose a quality and size from the list.")
	}
	if w.Fit != 0 && (w.Fit < 1e6 || w.Fit > 1e12 || numbers[w.Format] == [4]int{}) {
		return Message("Choose a size of at least 1 MB.")
	}
	return nil
}

// Ext is the kind of file it makes.
func (w Want) Ext() string {
	if w.Format == "gif" {
		return ".gif"
	}
	return ".mp4"
}

const longestGIF = 60 // seconds

// nameless leaves out what cameras write into a file, such as the place.
var nameless = []string{"-map_metadata", "-1", "-map_chapters", "-1"}

// smaller fits w by h inside a short side, keeping both even.
func smaller(w, h, side int) (int, int) {
	k := 1.0
	if s := min(w, h); side > 0 && s > side {
		k = float64(side) / float64(s)
	}
	even := func(n int) int { return max(2, int(math.Round(float64(n)*k/2))*2) }
	return min(even(w), w/2*2), min(even(h), h/2*2)
}

// budget shares out a number of bytes between picture and sound, and picks the
// largest picture that still looks clean at that rate.
func budget(c Clip, w Want) (rate, sound, side int, fps float64, err error) {
	if c.Length <= 0 {
		return 0, 0, 0, 0, Message("This video does not say how long it is, so its size cannot be planned.")
	}
	bits := (float64(w.Fit)*0.985 - 30_000) * 8 / c.Length
	if c.Audio {
		sound = int(min(160_000, max(32_000, bits*0.1)))
	}
	left := bits - float64(sound)
	if left < 50_000 {
		return 0, 0, 0, 0, Message(fmt.Sprintf("This video is too long to fit in %d MB. Cut it shorter or choose a larger size.", w.Fit/1e6))
	}
	// Bits for each pixel of each frame. Below this the picture falls apart into blocks.
	need := 0.05
	if w.Format != "h264" {
		need = 0.03
	}
	fps = c.Rate
	if fps <= 0 || fps > 60 {
		fps = 60
	}
	per := func(side int, fps float64) float64 {
		pw, ph := smaller(c.W, c.H, side)
		return left / (float64(pw*ph) * fps)
	}
	if side = w.Side; side == 0 {
		for _, s := range []int{min(c.W, c.H), 2160, 1440, 1080, 720, 540, 480, 360, 240} {
			if side = min(s, min(c.W, c.H)); per(side, fps) >= need {
				break
			}
			if fps > 31 && s <= 1080 && per(side, fps/2) >= need { // rather smooth enough than small
				fps /= 2
				break
			}
		}
	}
	pw, ph := smaller(c.W, c.H, side)
	left = min(left, 0.3*float64(pw*ph)*fps) // more would not be seen
	return int(left), sound, side, fps, nil
}

// Convert writes a changed copy of a video to out, whose name ends in w.Ext().
func (t Tool) Convert(ctx context.Context, path, out string, w Want, done func(float64)) error {
	c, err := t.Probe(ctx, path)
	if err != nil {
		return err
	}
	if w.Level == Best { // not chosen
		w.Level = Good
	}
	switch w.Format {
	case "gif":
		return t.gif(ctx, c, out, w, done)
	case "sdr": // slow and careful, and never on the graphics card
		if !c.HDR {
			return Already("This video is not HDR.")
		}
		s := resizeWith(brighter, c, w.Side, c.Rate, Spec{Codec: "h264", Num: 19, Preset: "slow"})
		s.soft, s.told = true, true
		return t.render(ctx, s, out, done)
	case "same":
		if err := t.repack(ctx, c, out, done); err == nil || ctx.Err() != nil {
			return err
		}
		w.Format, w.Level = "h264", High // what is inside does not go in an MP4
	}
	if w.Fit == 0 {
		s := resize(c, w.Side, c.Rate, Spec{Codec: w.Format, Level: w.Level})
		s.told = true
		return t.render(ctx, s, out, done)
	}
	if c.Size > 0 && c.Size <= w.Fit {
		return Already(fmt.Sprintf("This video is already smaller than %d MB.", w.Fit/1e6))
	}
	rate, sound, side, fps, err := budget(c, w)
	if err != nil {
		return err
	}
	s := resize(c, side, fps, Spec{Codec: w.Format, Rate: rate})
	s.sound, s.told = strconv.Itoa(sound), true
	// With bits to spare the card does well. With few, the processor makes a
	// clearly better picture, and the picture is small enough to be quick.
	s.two = w.Format == "h264" && float64(rate) < 0.1*float64(s.w*s.h)*fps
	for range 4 {
		if err := t.render(ctx, s, out, done); err != nil {
			return err
		}
		fi, err := os.Stat(out)
		if err != nil {
			return err
		}
		if fi.Size() <= w.Fit {
			return nil
		}
		s.spec.Rate = int(float64(s.spec.Rate) * 0.97 * float64(w.Fit) / float64(fi.Size()))
	}
	return errors.New("it came out too large four times")
}

// resize encodes a whole video again, smaller if side asks for it.
func resize(c Clip, side int, fps float64, spec Spec) shot {
	return resizeWith(flatten, c, side, fps, spec)
}

// resizeWith also says how HDR becomes SDR.
func resizeWith(flat string, c Clip, side int, fps float64, spec Spec) shot {
	w, h := smaller(c.W, c.H, side)
	s := shot{in: [][]string{{"-i", "file:" + c.Path}}, w: w, h: h, total: c.Length, spec: spec, extra: nameless,
		large: c.W*c.H >= 1920*1080, plain: !c.HDR && c.Rotation == 0 && c.video == 0 && c.square && c.Pix == "yuv420p"}
	s.graph = fmt.Sprintf("[0:%d]scale=%d:%d", c.video, w, h)
	if c.square {
		s.graph += ",setsar=1" // rounding the size may have bent it a little
	}
	if c.HDR {
		s.graph += "," + flat // after making it smaller: it is slow
	}
	if fps > 0 && c.Rate > fps+1 {
		s.graph += ",fps=" + secs(fps)
		s.plain = false
	}
	if c.Audio {
		s.after = "[0:a:0]" + steady + ",aformat=channel_layouts=stereo|mono[a]"
		s.sound = c.kbits(0, 192)
	}
	return s
}

func (t Tool) repack(ctx context.Context, c Clip, out string, done func(float64)) error {
	args := []string{"-i", "file:" + c.Path, "-map", "0:" + strconv.Itoa(c.video), "-map", "0:a:0?", "-c:v", "copy"}
	if c.Codec == "hevc" {
		args = append(args, "-tag:v", "hvc1")
	}
	if t.listen(ctx, &c); c.Sound == "aac" && !c.gaps[0] {
		args = append(args, "-c:a", "copy")
	} else {
		args = append(args, "-c:a", "aac", "-b:a", "192k", "-ac", "2", "-filter:a", steady)
	}
	return t.run(ctx, append(append(args, nameless...), finish(out)...), c.Length, done)
}

func (t Tool) gif(ctx context.Context, c Clip, out string, w Want, done func(float64)) error {
	if c.Length > longestGIF {
		return Message(fmt.Sprintf("A GIF can be up to %d seconds. Cut the video shorter first.", longestGIF))
	}
	side := w.Side
	if side == 0 {
		side = 360
	}
	pw, ph := smaller(c.W, c.H, side)
	graph := fmt.Sprintf("[0:%d]", c.video)
	fps := 15.0
	if c.Rate > 0 {
		fps = min(fps, c.Rate)
	}
	graph += fmt.Sprintf("fps=%s,scale=%d:%d:flags=lanczos", secs(fps), pw, ph)
	if c.HDR {
		graph += "," + flatten
	}
	graph += ",split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle"
	return t.run(ctx, []string{"-i", "file:" + c.Path, "-filter_complex", graph, "-an", "-loop", "0", "-y", "file:" + out}, c.Length, done)
}

// Light writes a copy that plays in every browser without waiting, for share
// links: H.264, at most 1080p, and without what the camera wrote into the file.
// A video that is like that already is copied as it is.
func (t Tool) Light(ctx context.Context, path, out string, done func(float64)) error {
	c, err := t.Probe(ctx, path)
	if err != nil {
		return err
	}
	const most = 10_000_000 // bits a second
	if c.Codec == "h264" && c.Pix == "yuv420p" && min(c.W, c.H) <= 1080 && c.Length > 0 && float64(c.Size*8)/c.Length <= most*1.1 {
		if err := t.repack(ctx, c, out, done); err == nil || ctx.Err() != nil {
			return err
		}
	}
	w, h := smaller(c.W, c.H, 1080)
	rate := min(60, c.Rate)
	if rate <= 0 {
		rate = 30
	}
	limit := int(min(most, 0.16*float64(w*h)*rate))
	return t.render(ctx, resize(c, 1080, 60, Spec{Codec: "h264", Level: Good, Cap: max(limit, 500_000)}), out, done)
}
