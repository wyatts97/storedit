package clip

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Settings is how someone wants a video compressed. What is left at zero stays
// as it is in the original.
type Settings struct {
	Container   string  `json:"container"` // mp4, mov, mkv, webm, or empty for the kind the original is
	Codec       string  `json:"codec"`     // hevc, h264, av1, vp9, or copy to leave the picture alone
	CRF         int     `json:"crf"`
	Rate        int     `json:"rate"`      // kbit/s, in place of CRF
	Most        int     `json:"most"`      // percent of the original picture's size: when CRF makes more, a bitrate takes over
	Processor   bool    `json:"processor"` // never the graphics card
	Preset      string  `json:"preset"`    // how fast, as the processor's encoder calls it
	Tune        string  `json:"tune"`
	Side        int     `json:"side"` // most pixels on the short side
	FPS         float64 `json:"fps"`  // most frames a second
	Bits        int     `json:"bits"` // 8 or 10 for each colour
	SDR         bool    `json:"sdr"`
	Keys        int     `json:"keys"`    // most frames between complete pictures
	Denoise     int     `json:"denoise"` // 1 light, 2 strong
	Deinterlace bool    `json:"deinterlace"`
	Audio       string  `json:"audio"`     // copy, aac, opus, mp3, ac3, flac or none
	AudioRate   int     `json:"audioRate"` // kbit/s
	Channels    int     `json:"channels"`  // 1 or 2
	Hz          int     `json:"hz"`
	Strip       bool    `json:"strip"` // leave out the date, the place and the camera
	Extra       string  `json:"extra"` // more for ffmpeg, from the lists below
}

// holds says what goes in each kind of file. Sound that may be copied can be more than what is made here.
var holds = map[string]struct{ video, sound, copy []string }{
	"mp4":  {[]string{"hevc", "h264", "av1", "vp9"}, []string{"aac", "opus", "mp3", "ac3", "flac"}, []string{"aac", "opus", "mp3", "ac3", "flac", "eac3", "alac"}},
	"mov":  {[]string{"hevc", "h264"}, []string{"aac", "mp3", "ac3"}, []string{"aac", "mp3", "ac3", "eac3", "alac", "pcm_s16le", "pcm_s24le"}},
	"mkv":  {[]string{"hevc", "h264", "av1", "vp9"}, []string{"aac", "opus", "mp3", "ac3", "flac"}, nil},
	"webm": {[]string{"av1", "vp9"}, []string{"opus"}, []string{"opus", "vorbis"}},
}

var (
	presets  = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow", "placebo"}
	tunes    = map[string][]string{"h264": {"film", "animation", "grain", "stillimage", "fastdecode", "zerolatency"}, "hevc": {"animation", "grain", "fastdecode", "zerolatency"}}
	encoders = map[string]string{"aac": "aac", "opus": "libopus", "mp3": "libmp3lame", "ac3": "ac3", "flac": "flac"}
	written  = []string{"subrip", "ass", "ssa", "webvtt", "mov_text", "text"} // subtitles that are text, not pictures
)

// Check says what is wrong with w, if anything.
func (w Settings) Check() error {
	in := func(l ...string) func(string) bool { return func(s string) bool { return slices.Contains(l, s) } }
	most := 51
	if w.Codec == "av1" || w.Codec == "vp9" {
		most = 63
	}
	kind, known := holds[w.Container]
	switch {
	case !in("hevc", "h264", "av1", "vp9", "copy")(w.Codec):
		return Message("Choose a video codec from the list.")
	case w.Container != "" && !known:
		return Message("Choose a container from the list.")
	case !in("copy", "aac", "opus", "mp3", "ac3", "flac", "none")(w.Audio):
		return Message("Choose an audio codec from the list.")
	case known && w.Codec != "copy" && !slices.Contains(kind.video, w.Codec), known && encoders[w.Audio] != "" && !slices.Contains(kind.sound, w.Audio):
		return Message(fmt.Sprintf("%s files cannot hold that. Choose another codec or container.", strings.ToUpper(w.Container)))
	case w.Codec != "copy" && w.Rate == 0 && (w.CRF < 1 || w.CRF > most):
		return Message(fmt.Sprintf("CRF goes from 1 to %d here.", most))
	case w.Rate != 0 && (w.Rate < 50 || w.Rate > 400_000):
		return Message("The video bitrate goes from 50 to 400000 kbit/s.")
	case w.Most < 0 || w.Most > 100 || w.Most > 0 && w.Most < 5:
		return Message("The size limit goes from 5 to 100%.")
	case w.AudioRate != 0 && (w.AudioRate < 16 || w.AudioRate > 640):
		return Message("The audio bitrate goes from 16 to 640 kbit/s.")
	case w.Side != 0 && (w.Side < 120 || w.Side > 8640):
		return Message("Choose a resolution from the list.")
	case w.FPS != 0 && !(w.FPS >= 1 && w.FPS <= 240):
		return Message("The frame rate goes from 1 to 240.")
	case w.Bits != 0 && w.Bits != 8 && w.Bits != 10, w.Denoise < 0, w.Denoise > 2, w.Channels < 0, w.Channels > 2:
		return Message("Choose each setting from its list.")
	case w.Keys < 0 || w.Keys > 10_000:
		return Message("The keyframe interval goes from 1 to 10000 frames.")
	case w.Hz != 0 && !slices.Contains([]int{48000, 44100, 32000}, w.Hz), w.Audio == "opus" && w.Hz != 0 && w.Hz != 48000:
		return Message("That audio codec does not take this sample rate.")
	case w.Tune != "" && !slices.Contains(tunes[w.Codec], w.Tune):
		return Message("That tuning is not for this video codec.")
	}
	if n, err := strconv.Atoi(w.Preset); w.Preset != "" {
		switch w.Codec {
		case "av1":
			if err != nil || n < 0 || n > 13 {
				return Message("The AV1 preset goes from 0 to 13.")
			}
		case "vp9":
			if err != nil || n < 0 || n > 8 {
				return Message("The VP9 speed goes from 0 to 8.")
			}
		case "h264", "hevc":
			if !slices.Contains(presets, w.Preset) {
				return Message("Choose a preset from the list.")
			}
		}
	}
	_, err := extras(w.Extra)
	return err
}

// What may be typed for ffmpeg. Free text would let a page read and overwrite
// any file on the server, so only options that change the encoding are taken,
// and nothing that names a file.
var (
	allowed = strings.Fields(`maxrate minrate bufsize bf refs g keyint_min sc_threshold qmin qmax qdiff qcomp crf preset tune b:v b:a q:a profile:v profile:a level level:v
		i_qfactor b_qfactor rc-lookahead aq-mode aq-strength psy psy-rd trellis subq me_method me_range direct-pred weightp weightb partitions deblock b-pyramid b_strategy
		coder cmp threads slices deadline quality cpu-used row-mt tile-columns tile-rows lag-in-frames auto-alt-ref arnr-strength arnr-maxframes sharpness tune-content
		frame-parallel colorspace color_primaries color_trc color_range cutoff application vbr compression_level frame_duration aac_coder joint_stereo
		x264-params x265-params svtav1-params`)
	keys = strings.Fields(`crf crf-max crf-min qp bitrate vbv-maxrate vbv-bufsize keyint min-keyint scenecut no-scenecut open-gop no-open-gop bframes b-adapt b-pyramid b-bias
		ref rc-lookahead lookahead-slices me subme merange max-merge rect no-rect amp no-amp rd rdoq-level psy-rd psy-rdoq rdoq psy no-psy aq-mode aq-strength aq-motion
		cutree no-cutree mbtree no-mbtree qcomp qpmin qpmax qpstep ipratio pbratio cbqpoffs crqpoffs chroma-qp-offset deblock no-deblock sao no-sao limit-sao selective-sao
		strong-intra-smoothing no-strong-intra-smoothing ctu min-cu-size max-tu-size tu-intra-depth tu-inter-depth limit-refs limit-modes limit-tu early-skip no-early-skip
		rskip fast-intra b-intra tskip weightp weightb trellis partitions 8x8dct no-8x8dct direct cabac no-cabac fade-compensation nr nr-intra nr-inter noise-reduction
		pools frame-threads threads sliced-threads slices wpp no-wpp pmode no-pmode hdr10-opt no-hdr10-opt repeat-headers colorprim transfer colormatrix range
		master-display max-cll level profile tune fast-decode film-grain film-grain-denoise adaptive-film-grain enable-variance-boost variance-boost-strength variance-octile
		enable-qm qm-min qm-max enable-overlays enable-tf scd lookahead sharpness enable-cdef enable-restoration enable-dlf irefresh-type hierarchical-levels lp preset
		noise-norm-strength psy-rd ac-bias tile-rows tile-columns log-level`)
	value = regexp.MustCompile(`^[\w.,:=+()%-]+$`)
)

// extras reads arguments typed as on a command line.
func extras(s string) ([]string, error) {
	l := strings.Fields(strings.NewReplacer(`"`, "", `'`, "").Replace(s))
	if len(l) > 80 {
		return nil, Message("That is too many extra arguments.")
	}
	for n := 0; n < len(l); n += 2 {
		name, dash := strings.CutPrefix(l[n], "-")
		if !dash || !slices.Contains(allowed, name) {
			return nil, Message(fmt.Sprintf("The extra argument %.40s is not supported.", l[n]))
		}
		if n+1 == len(l) || !value.MatchString(l[n+1]) {
			return nil, Message(fmt.Sprintf("The extra argument %s needs a plain value after it.", l[n]))
		}
		if strings.HasSuffix(name, "-params") {
			for _, p := range strings.Split(l[n+1], ":") {
				if k, _, _ := strings.Cut(p, "="); !slices.Contains(keys, k) {
					return nil, Message(fmt.Sprintf("%.40s is not supported in %s.", k, l[n]))
				}
			}
		}
	}
	return l, nil
}

// Ext is the kind of file it makes of this one.
func (w Settings) Ext(path string) string {
	if w.Container != "" {
		return "." + w.Container
	}
	switch e := strings.ToLower(filepath.Ext(path)); {
	case e == ".mov" && (w.Codec == "copy" || slices.Contains(holds["mov"].video, w.Codec)) && (encoders[w.Audio] == "" || slices.Contains(holds["mov"].sound, w.Audio)), e == ".mp4":
		return filepath.Ext(path)
	}
	return ".mp4"
}

// tracks says what becomes of the sound and the subtitles.
type tracks struct {
	args  []string
	sound int // tracks in the new file
	bits  int // a second that the sound grows, or shrinks when below 0
	lost  []string
}

func (c Clip) tracks(w Settings, out string) (t tracks) {
	kind := strings.ToLower(strings.TrimPrefix(filepath.Ext(out), "."))
	hold := holds[kind]
	for n, k := range c.Sounds {
		if w.Audio == "none" {
			t.bits -= c.rates[n]
			continue
		}
		if silent(k) {
			t.bits -= c.rates[n]
			if l := "Spatial audio is left out."; !slices.Contains(t.lost, l) {
				t.lost = append(t.lost, l)
			}
			continue
		}
		to, at := w.Audio, ":a:"+strconv.Itoa(t.sound)
		t.args = append(t.args, "-map", "0:a:"+strconv.Itoa(n))
		t.sound++
		if to == "copy" {
			if (hold.copy == nil || slices.Contains(hold.copy, k)) && (n >= len(c.gaps) || !c.gaps[n]) {
				t.args = append(t.args, "-c"+at, "copy")
				continue
			}
			to = hold.sound[0]
		}
		t.args = append(t.args, "-c"+at, encoders[to])
		if to != "flac" {
			rate := w.AudioRate
			if rate == 0 {
				rate = 192
			}
			if one := w.Channels == 1 || w.Channels == 0 && c.channels[n] == 1; to == "aac" && one {
				rate = min(rate, 128) // see kbits
			}
			t.args = append(t.args, "-b"+at, strconv.Itoa(rate)+"k")
			if c.rates[n] > 0 {
				t.bits += rate*1000 - c.rates[n]
			}
		}
		filter := steady
		if to == "opus" { // it is particular about how the speakers are named
			filter += ",aformat=channel_layouts=7.1|5.1|stereo|mono"
		}
		t.args = append(t.args, "-filter"+at, filter)
		if w.Channels > 0 {
			t.args = append(t.args, "-ac"+at, strconv.Itoa(w.Channels))
		}
		if w.Hz > 0 {
			t.args = append(t.args, "-ar"+at, strconv.Itoa(w.Hz))
		}
	}
	kept := 0
	for n, k := range c.Texts {
		to := "copy"
		switch {
		case kind == "mkv" && k == "mov_text":
			to = "srt"
		case kind == "mkv":
		case !slices.Contains(written, k):
			if l := "Subtitles are left out. MKV can keep them."; !slices.Contains(t.lost, l) {
				t.lost = append(t.lost, l)
			}
			continue
		case kind == "webm":
			to = "webvtt"
		default:
			to = "mov_text"
		}
		t.args = append(t.args, "-map", "0:s:"+strconv.Itoa(n), "-c:s:"+strconv.Itoa(kept), to)
		kept++
	}
	return t
}
