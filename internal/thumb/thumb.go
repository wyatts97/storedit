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
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"

	"storedit/internal/clip"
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
	sheet  chan struct{} // one at a time, as they read much of a video
	mu     sync.Mutex
	busy   map[string]*job
	now    atomic.Int64       // requests from people waiting right now
	failed map[string]failure // by the file it would have made
}

type failure struct {
	err error
	at  time.Time
}

// ErrBroken means that this picture could not be made a moment ago, so it was not tried again.
var ErrBroken = errors.New("tried before")

const tryAgain = time.Hour // someone may have added what was missing

type job struct {
	done chan struct{}
	err  error
}

func New(dir, ffmpeg string) *Maker {
	if heicFFmpeg == "" {
		heicFFmpeg = ffmpeg
	}
	return &Maker{Dir: dir, FFmpeg: ffmpeg, slots: make(chan struct{}, runtime.NumCPU()), big: make(chan struct{}, 2), sheet: make(chan struct{}, 1), busy: map[string]*job{}, failed: map[string]failure{}}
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
	Sheet      // small frames in rows, shown above the player's seekbar
)

const (
	Frames     = 16  // pictures in a Strip
	sheetLeast = 10  // pictures across a Sheet, and down it
	sheetMost  = 20  // more would hardly be told apart on a seekbar
	sheetBox   = 192 // longest side of each of them; the player counts on this
)

// sheetSide is how many pictures go across a Sheet, and down it: enough for one every
// two seconds, within bounds.
func sheetSide(long time.Duration) int {
	return min(sheetMost, max(sheetLeast, int(math.Ceil(math.Sqrt(long.Seconds()/2)))))
}

func (s Source) file() string {
	name := fmt.Sprintf("%d-%x", s.ID, s.MTime)
	if s.Edit > 0 {
		name += fmt.Sprintf("-e%d", s.Edit)
	}
	if s.whole() {
		name += "-c" // those made before they were shrunk well have another name, so they are made again
	}
	size := []string{"", "-p", "-f", "-s", "-t"}[s.Size]
	if meta.IsHEIC(s.Path) && size != "" { // likewise those from before they kept their HDR
		size = map[Size]string{Large: "-q", Full: "-g"}[s.Size]
	}
	if s.Size == Sheet && sheetSide(s.Duration) > sheetLeast { // and those from before long videos got more pictures
		size = "-u"
	}
	return filepath.Join(fmt.Sprintf("%02x", s.ID&0xff), name+size+s.Ext())
}

// whole says whether a photo is read at full size and then shrunk, by its name. A JPEG
// or HEIC is made smaller while it is read, and so is the JPEG in a RAW file.
func (s Source) whole() bool {
	switch strings.ToLower(filepath.Ext(s.Path)) {
	case ".png", ".webp", ".gif":
		return s.Kind != meta.Video
	}
	return false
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
	if f, ok := m.failed[s.file()]; ok && time.Since(f.at) < tryAgain {
		m.mu.Unlock()
		return "", fmt.Errorf("%w: %w", ErrBroken, f.err)
	}
	j, ok := m.busy[out]
	if !ok {
		j = &job{done: make(chan struct{})}
		m.busy[out] = j
	}
	m.mu.Unlock()
	if ok {
		select {
		case <-j.done:
			if errors.Is(j.err, context.Canceled) && ctx.Err() == nil { // only the first one left
				return m.get(ctx, s)
			}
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
	switch s.Size {
	case Full:
		slots = m.big
	case Sheet:
		slots = m.sheet
	}
	select {
	case slots <- struct{}{}:
	case <-ctx.Done(): // nobody is waiting any more
		j.err = ctx.Err()
		return "", j.err
	}
	defer func() { <-slots }()
	// Finish even if this viewer scrolled past: the next one will want it.
	j.err = m.make(context.WithoutCancel(ctx), s, out)
	var place *fs.PathError
	if j.err != nil && !errors.As(j.err, &place) { // it is the file, not the disk
		if _, err := os.Stat(s.Path); err == nil {
			m.mu.Lock()
			m.failed[s.file()] = failure{j.err, time.Now()}
			m.mu.Unlock()
		}
	}
	return out, j.err
}

func (m *Maker) make(ctx context.Context, s Source, out string) error {
	var b []byte
	var err error
	if s.Size == Strip {
		b, err = m.strip(ctx, s)
	} else if s.Size == Sheet {
		b, err = m.frames(ctx, s)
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
	if err := os.Rename(tmp.Name(), out); err != nil {
		return err
	}
	if old, ok := strings.CutSuffix(out, "-u.jpg"); ok {
		os.Remove(old + "-t.jpg")
	}
	return nil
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

// drawn is an open photo.
type drawn struct {
	io.ReadSeeker // where its picture is: for RAW a part of the file
	image.Config
	format string    // as Go calls it, or heic
	heif   meta.HEIF // of a HEIC
	notes  *notes    // of a HEIC or RAW, to go in the JPEG that is made of it
}

func open(f *os.File) (d drawn, err error) {
	d.ReadSeeker = f
	fi, err := f.Stat()
	if err != nil {
		return d, err
	}
	switch {
	case meta.IsHEIC(f.Name()):
		d.format = "heic"
		if d.heif, err = meta.ReadHEIF(f, fi.Size()); err != nil {
			return d, err
		}
		d.Width, d.Height, _ = d.heif.Shown()
		d.notes = &notes{exif: d.heif.Exif, profile: d.heif.Profile}
	case meta.IsRAW(f.Name()):
		x, err := meta.ReadRAW(f, fi.Size())
		if err != nil {
			return d, err
		}
		part := io.NewSectionReader(f, x.At, x.Size)
		head := make([]byte, min(x.Size, 512<<10))
		if _, err := io.ReadFull(part, head); err != nil {
			return d, err
		}
		n := jpegNotes(head)
		if x.Exif != nil {
			n.exif = x.Exif
		}
		n.xmp, d.notes, d.ReadSeeker = nil, &n, part
	}
	if d.format == "" {
		if _, err = d.Seek(0, io.SeekStart); err == nil {
			d.Config, d.format, err = image.DecodeConfig(d)
		}
	}
	if err == nil && int64(d.Width)*int64(d.Height) > 200_000_000 {
		err = errors.New("picture is too large")
	}
	if err == nil {
		_, err = d.Seek(0, io.SeekStart)
	}
	return d, err
}

func photo(s Source) ([]byte, error) {
	f, err := os.Open(s.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c, err := open(f)
	if err != nil {
		return nil, err
	}
	format := c.format
	if format != "jpeg" && format != "heic" {
		defer unpacked.take(needs(c.Config))()
	}
	if s.Recipe != nil || s.Size == Full || s.Size == Large && format == "heic" {
		return edited(s, c)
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
		src, err = jpegscale.Decode(c, w, h)
	case "heic":
		src, err = decodeHEIC(s.Path, c.heif, w, h)
	default:
		src, _, err = image.Decode(c)
	}
	if err != nil {
		return nil, err
	}
	var dst *image.RGBA
	if format == "jpeg" || format == "heic" { // nearly the right size already
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	} else { // every pixel counts, or small text and thin lines fall apart
		dst = shrink(src, w, h, 2)
	}
	var b bytes.Buffer
	err = jpeg.Encode(&b, turn(dst, s.Orient), &jpeg.Options{Quality: 78})
	return b.Bytes(), err
}

func edited(s Source, c drawn) ([]byte, error) {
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
	switch c.format {
	case "jpeg":
		src, err = jpegscale.Decode(c, int(float64(c.Width)*k), int(float64(c.Height)*k))
	case "heic":
		src, err = decodeHEIC(s.Path, c.heif, max(1, int(float64(c.Width)*k)), max(1, int(float64(c.Height)*k)))
	default:
		if src, _, err = image.Decode(c); err == nil && k < 1 {
			src = shrink(src, max(1, int(float64(c.Width)*k)), max(1, int(float64(c.Height)*k)), 2)
		}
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
	case c.notes != nil && s.Size != Grid:
		quality := 93
		if s.Size == Large { // visitors of share links see these, and are not told where a photo was taken
			quality, c.notes.exif = 78, nil
		}
		if err = jpeg.Encode(&b, out, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		edit.Upright(c.notes.exif)
		if c.format == "heic" {
			if b, ok := bright(s, b.Bytes(), *c.notes, fw, fh, w, h); ok {
				return b, nil
			}
		}
		return noted(b.Bytes(), *c.notes), nil
	case s.Size == Full:
		if _, err = c.Seek(0, io.SeekStart); err == nil {
			err = edit.WriteJPEG(&b, out, 93, c)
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
	return m.lay(ctx, Frames, Frames, 70, func(ctx context.Context, i int) ([]byte, error) {
		return m.frame(ctx, s.Path, s.Duration*time.Duration(2*i+1)/(2*Frames), "112")
	})
}

// readWhole is the largest video that is read from start to end for its Sheet.
var readWhole int64 = 1 << 30

// frames puts pictures from the whole length of a video in rows, each showing the
// middle of its share.
func (m *Maker) frames(ctx context.Context, s Source) ([]byte, error) {
	side := sheetSide(s.Duration)
	n := side * side
	// Pixels that are not square are made so.
	size := fmt.Sprintf("scale=w='if(gt(dar,1),%[1]d,max(2,2*round(%[1]d*dar/2)))':h='if(gt(dar,1),max(2,2*round(%[1]d/dar/2)),%[1]d)':flags=bilinear,setsar=1", sheetBox)
	// As with strips, one read of the file is quickest unless it is a big one. A short
	// clip may have only a complete picture or two, so a light one gets all of them.
	f, err := os.Stat(s.Path)
	if err != nil {
		return nil, err
	}
	skip := "nokey"
	if s.Duration <= 30*time.Second && f.Size() < 64<<20 {
		skip = "noref"
	}
	if s.Duration > 0 && f.Size() <= readWhole {
		b, err := m.run(ctx, "-skip_frame", skip, "-threads", "2", "-i", "file:"+s.Path, "-frames:v", "1", "-an",
			"-vf", fmt.Sprintf("fps=%d/%.3f:start_time=0,%s,tpad=stop=%[1]d:stop_mode=clone,tile=%[4]dx%[4]d", n, s.Duration.Seconds(), size, side), "-q:v", "5", "-f", "mjpeg", "pipe:1")
		if err == nil {
			return b, nil
		}
	}
	at := func(i int) time.Duration { return s.Duration * time.Duration(2*i+1) / time.Duration(2*n) }
	rows := make([][][]byte, side)
	if c, err := (clip.Tool{FFmpeg: m.FFmpeg, FFprobe: clip.Find().FFprobe}).Probe(ctx, s.Path); err == nil {
		var wg sync.WaitGroup
		slots := make(chan struct{}, max(1, runtime.NumCPU()/2))
		for y := range rows {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				rows[y] = m.visit(ctx, s.Path, c.Stream(), side, size, func(x int) float64 { return c.Start + at(y*side+x).Seconds() })
			})
		}
		wg.Wait()
	}
	return m.lay(ctx, n, side, 72, func(ctx context.Context, i int) ([]byte, error) {
		if l := rows[i/side]; l != nil {
			return l[i%side], nil
		}
		return m.run(ctx, "-skip_frame", "nokey", "-threads", "1", "-noaccurate_seek", "-ss", fmt.Sprintf("%.3f", at(i).Seconds()), "-i", "file:"+s.Path, "-frames:v", "1", "-an",
			"-fps_mode", "passthrough", "-vf", size, "-q:v", "4", "-f", "mjpeg", "pipe:1")
	})
}

// visit gives the complete pictures at or before n moments, or nil if any is missing. One
// ffmpeg goes to all of them, as starting it for each takes several times longer.
func (m *Maker) visit(ctx context.Context, path string, stream, n int, look string, at func(int) float64) [][]byte {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil
	}
	var list strings.Builder
	list.WriteString("ffconcat version 1.0\n")
	for i := range n { // the long duration keeps them in order, as each picture is from before its moment
		fmt.Fprintf(&list, "file 'file:%s'\ninpoint %.3f\noutpoint %.3f\nduration 1000\n", strings.ReplaceAll(filepath.ToSlash(path), "'", `'\''`), at(i), at(i)+0.001)
	}
	b, err := m.feed(ctx, []byte(list.String()), "-skip_frame", "nokey", "-threads", "1", "-protocol_whitelist", "file,pipe", "-f", "concat", "-safe", "0", "-i", "pipe:0", "-map", "0:"+strconv.Itoa(stream),
		"-fps_mode", "passthrough", "-vf", look, "-q:v", "4", "-c:v", "mjpeg", "-f", "image2pipe", "pipe:1")
	if err != nil {
		return nil
	}
	start := []byte{0xff, 0xd8, 0xff} // of a JPEG, and nowhere else in one
	l := bytes.Split(b, start)[1:]
	if len(l) != n {
		return nil
	}
	for i := range l {
		l[i] = slices.Concat(start, l[i])
	}
	return l
}

// lay makes n pictures of the same size and puts them in rows.
func (m *Maker) lay(ctx context.Context, n, across, quality int, get func(context.Context, int) ([]byte, error)) ([]byte, error) {
	frames := make([]image.Image, n)
	var failed error
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(1, runtime.NumCPU()/2))
	for i := range frames {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			b, err := get(ctx, i)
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
	out := image.NewRGBA(image.Rect(0, 0, w*across, h*((n+across-1)/across)))
	for i, f := range frames {
		if f != nil { // one missing frame leaves a gap
			x, y := i%across*w, i/across*h
			draw.Draw(out, image.Rect(x, y, x+w, y+h), f, f.Bounds().Min, draw.Src)
		}
	}
	var b bytes.Buffer
	err := jpeg.Encode(&b, out, &jpeg.Options{Quality: quality})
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
