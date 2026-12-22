// Package thumb makes and caches grid thumbnails.
package thumb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"

	"storedit/internal/edit"
	"storedit/internal/jpegscale"
	"storedit/internal/meta"
)

const (
	Height  = 320  // grid pictures
	Preview = 1920 // longest side of the full-screen picture
)

type Maker struct {
	Dir    string // cache folder
	FFmpeg string // empty when not installed
	slots  chan struct{}
	big    chan struct{} // full-size photos need a lot of memory
	mu     sync.Mutex
	busy   map[string]*job
	now    atomic.Int64    // requests from people waiting right now
	failed map[string]bool // not worth trying again in the background
}

type job struct {
	done chan struct{}
	err  error
}

func New(dir, ffmpeg string) *Maker {
	if heicFFmpeg == "" {
		heicFFmpeg = ffmpeg
	}
	return &Maker{Dir: dir, FFmpeg: ffmpeg, slots: make(chan struct{}, runtime.NumCPU()), big: make(chan struct{}, 2), busy: map[string]*job{}, failed: map[string]bool{}}
}

type Source struct {
	ID, MTime int64
	Path      string
	Kind      meta.Kind
	Orient    int
	Duration  time.Duration
	Size      Size
	Edit      int64        // which edit this shows, 0 for the original
	Recipe    *edit.Recipe // photos only: an edited video is a file of its own
	raw       **image.RGBA // takes the drawn photo instead of writing it as a file
}

type Size int

const (
	Grid  Size = iota
	Large      // for the full screen; of a video, its cover in a link
	Full       // every pixel of an edited photo
	Strip      // frames side by side, videos only
)

// Frames is how many pictures a Strip holds.
const Frames = 16

func (s Source) file() string {
	name := fmt.Sprintf("%d-%x", s.ID, s.MTime)
	if s.Edit > 0 {
		name += fmt.Sprintf("-e%d", s.Edit)
	}
	return filepath.Join(fmt.Sprintf("%02x", s.ID&0xff), name+[]string{"", "-p", "-f", "-s"}[s.Size]+s.Ext())
}

// Full asks for every pixel.
func (s Source) Full() Source { s.Size = Full; return s }

// Ext is the kind of picture file this makes.
func (s Source) Ext() string {
	if s.Size == Full && strings.EqualFold(filepath.Ext(s.Path), ".png") { // may be see-through
		return ".png"
	}
	return ".jpg"
}

// Has returns the path of a thumbnail if it is ready.
func (m *Maker) Has(s Source) (string, bool) {
	out := filepath.Join(m.Dir, s.file())
	if _, err := os.Stat(out); err != nil {
		return "", false
	}
	return out, true
}

// Get returns the path of a ready thumbnail, making it on first use.
// Requests for the same one share the work.
func (m *Maker) Get(ctx context.Context, s Source) (string, error) {
	m.now.Add(1)
	defer m.now.Add(-1)
	return m.get(ctx, s)
}

func (m *Maker) get(ctx context.Context, s Source) (string, error) {
	out := filepath.Join(m.Dir, s.file())
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	m.mu.Lock()
	j, ok := m.busy[out]
	if !ok {
		j = &job{done: make(chan struct{})}
		m.busy[out] = j
	}
	m.mu.Unlock()
	if ok {
		select {
		case <-j.done:
			return out, j.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	defer func() {
		m.mu.Lock()
		delete(m.busy, out)
		m.mu.Unlock()
		close(j.done)
	}()
	slots := m.slots
	if s.Size == Full {
		slots = m.big
	}
	slots <- struct{}{}
	defer func() { <-slots }()
	// Finish even if this viewer scrolled past: the next one will want it.
	j.err = m.make(context.WithoutCancel(ctx), s, out)
	return out, j.err
}

func (m *Maker) make(ctx context.Context, s Source, out string) error {
	var b []byte
	var err error
	if s.Size == Strip {
		b, err = m.strip(ctx, s)
	} else if s.Kind == meta.Video {
		height := strconv.Itoa(Height)
		if s.Size == Large {
			height = "'min(720,ih)'"
		}
		b, err = m.frame(ctx, s.Path, min(s.Duration/10, 3*time.Second), height)
	} else {
		b, err = photo(s)
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), "new-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), out)
}

func (m *Maker) frame(ctx context.Context, path string, at time.Duration, height string) ([]byte, error) {
	return m.run(ctx, "-threads", "1", "-ss", fmt.Sprintf("%.3f", at.Seconds()), "-i", "file:"+path, "-frames:v", "1", "-an",
		"-vf", "scale=-2:"+height+":flags=bilinear", "-q:v", "4", "-f", "mjpeg", "pipe:1")
}

// run gives what ffmpeg writes.
func (m *Maker) run(ctx context.Context, args ...string) ([]byte, error) {
	return m.feed(ctx, nil, args...)
}

func (m *Maker) feed(ctx context.Context, in []byte, args ...string) ([]byte, error) {
	if m.FFmpeg == "" {
		return nil, errors.New("ffmpeg is not installed")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.FFmpeg, append([]string{"-v", "error", "-nostdin"}, args...)...)
	if in != nil {
		cmd.Stdin = bytes.NewReader(in)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, bytes.TrimSpace(errb.Bytes()))
	}
	if out.Len() == 0 {
		return nil, errors.New("ffmpeg returned no frame")
	}
	return out.Bytes(), nil
}

// Draw makes a picture of a photo without keeping it.
func (m *Maker) Draw(s Source) ([]byte, error) {
	m.big <- struct{}{}
	defer func() { <-m.big }()
	return photo(s)
}

func photo(s Source) ([]byte, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var c image.Config
	var format string
	var hf meta.HEIF
	if meta.IsHEIC(s.Path) {
		c, hf, err = heicConfig(f)
		format = "heic"
	} else {
		c, format, err = image.DecodeConfig(f)
	}
	if err != nil {
		return nil, err
	}
	if int64(c.Width)*int64(c.Height) > 200_000_000 {
		return nil, errors.New("picture is too large")
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	if s.Recipe != nil || s.Size == Full {
		return edited(s, f, c, format, hf)
	}
	w, h := c.Width, c.Height
	side, limit := h, Height
	if s.Orient >= 5 {
		side = w // the stored width becomes the shown height
	}
	if s.Size == Large {
		side, limit = max(w, h), Preview
	}
	if side > limit {
		w, h = max(1, w*limit/side), max(1, h*limit/side)
	}
	var src image.Image
	switch format {
	case "jpeg":
		src, err = jpegscale.Decode(f, w, h)
	case "heic":
		src, err = decodeHEIC(s.Path, hf, w, h)
	default:
		src, _, err = image.Decode(f)
	}
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var b bytes.Buffer
	err = jpeg.Encode(&b, turn(dst, s.Orient), &jpeg.Options{Quality: 78})
	return b.Bytes(), err
}

func edited(s Source, f *os.File, c image.Config, format string, hf meta.HEIF) ([]byte, error) {
	if s.Recipe == nil {
		s.Recipe = &edit.Recipe{}
	}
	fw, fh := c.Width, c.Height
	if s.Orient >= 5 {
		fw, fh = fh, fw
	}
	w, h := s.Recipe.Size(fw, fh)
	k := 1.0
	switch s.Size {
	case Grid:
		k = min(1, Height/float64(h))
	case Large:
		k = min(1, Preview/float64(max(w, h)))
	}
	w, h = max(1, int(float64(w)*k)), max(1, int(float64(h)*k))
	var src image.Image
	var err error
	switch format {
	case "jpeg":
		src, err = jpegscale.Decode(f, int(float64(c.Width)*k), int(float64(c.Height)*k))
	case "heic":
		src, err = decodeHEIC(s.Path, hf, max(1, int(float64(c.Width)*k)), max(1, int(float64(c.Height)*k)))
	default:
		src, _, err = image.Decode(f)
	}
	if err != nil {
		return nil, err
	}
	out := edit.Render(src, s.Orient, fw, fh, *s.Recipe, w, h)
	if s.raw != nil {
		*s.raw = out
		return nil, nil
	}
	var b bytes.Buffer
	switch {
	case s.Ext() == ".png":
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, out)
	case s.Size == Full && format == "heic":
		err = edit.WriteJPEGExif(&b, out, 93, hf.Exif)
	case s.Size == Full:
		if _, err = f.Seek(0, 0); err == nil {
			err = edit.WriteJPEG(&b, out, 93, f)
		}
	default:
		err = jpeg.Encode(&b, out, &jpeg.Options{Quality: 78})
	}
	return b.Bytes(), err
}

// strip puts frames from the whole length of a video side by side.
func (m *Maker) strip(ctx context.Context, s Source) ([]byte, error) {
	// Reading the file once for its complete pictures is several times faster than
	// looking up each frame. They are seconds apart, which is too rough for a short
	// clip, and reading all of a very long one takes longer.
	if s.Duration > 30*time.Second && s.Duration < 10*time.Minute {
		b, err := m.run(ctx, "-skip_frame", "nokey", "-threads", "2", "-i", "file:"+s.Path, "-frames:v", "1", "-an",
			"-vf", fmt.Sprintf("fps=%d/%.3f,scale=-2:112:flags=bilinear,tpad=stop=%[1]d:stop_mode=clone,tile=%[1]dx1", Frames, s.Duration.Seconds()), "-q:v", "4", "-f", "mjpeg", "pipe:1")
		if err == nil {
			return b, nil
		}
	}
	var frames [Frames]image.Image
	var failed error
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(1, runtime.NumCPU()/2))
	for i := range frames {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			b, err := m.frame(ctx, s.Path, s.Duration*time.Duration(2*i+1)/(2*Frames), "112")
			if err == nil {
				frames[i], err = jpeg.Decode(bytes.NewReader(b))
			}
			if err != nil {
				mu.Lock()
				failed = err
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	w, h := 0, 0
	for _, f := range frames {
		if f != nil {
			w, h = f.Bounds().Dx(), f.Bounds().Dy()
		}
	}
	if w == 0 {
		return nil, failed
	}
	out := image.NewRGBA(image.Rect(0, 0, w*Frames, h))
	for i, f := range frames {
		if f != nil { // one missing frame leaves a gap
			draw.Draw(out, image.Rect(i*w, 0, (i+1)*w, h), f, f.Bounds().Min, draw.Src)
		}
	}
	var b bytes.Buffer
	err := jpeg.Encode(&b, out, &jpeg.Options{Quality: 70})
	return b.Bytes(), err
}

// turn applies the EXIF orientation.
func turn(in *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return in
	}
	w, h := in.Rect.Dx(), in.Rect.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range oh {
		for x := range ow {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			copy(out.Pix[out.PixOffset(x, y):][:4], in.Pix[in.PixOffset(sx, sy):][:4])
		}
	}
	return out
}
