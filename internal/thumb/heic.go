package thumb

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"storedit/internal/meta"
)

// heicFFmpeg draws HEIC photos: Go has no HEVC decoder of its own.
var heicFFmpeg string

// heicConfig reads the size of a HEIC photo as it is shown, from its header alone.
func heicConfig(f *os.File) (image.Config, meta.HEIF, error) {
	st, err := f.Stat()
	if err != nil {
		return image.Config{}, meta.HEIF{}, err
	}
	h, err := meta.ReadHEIF(f, st.Size())
	if err != nil {
		return image.Config{}, h, err
	}
	w, ht, _ := h.Shown()
	return image.Config{Width: w, Height: ht}, h, nil
}

// decodeHEIC has ffmpeg draw a HEIC photo the way up it is shown, at w by h or within it.
// ffmpeg joins the tiles that phones store a photo in, and turns it.
func decodeHEIC(path string, h meta.HEIF, w, ht int) (*image.RGBA, error) {
	if heicFFmpeg == "" {
		return nil, errors.New("HEIC photos need ffmpeg, which is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	sw, sh, orient := h.Shown()
	args := []string{"-v", "error", "-nostdin", "-i", "file:" + path, "-frames:v", "1"}
	scale := "null"
	if w < sw || ht < sh {
		scale = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:flags=bicubic", w, ht)
	}
	switch {
	case h.Grid != 0: // the tiles come joined as a group of streams, which takes a filter of its own
		args = append(args, "-filter_complex", fmt.Sprintf("[0:g:%d]%s", h.Grid-1, scale))
	case scale != "null":
		args = append(args, "-vf", scale)
	}
	cmd := exec.CommandContext(ctx, heicFFmpeg, append(args, "-pix_fmt", "rgba", "-c:v", "pam", "-f", "image2pipe", "pipe:1")...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, bytes.TrimSpace(errb.Bytes()))
	}
	m, err := readPAM(&out)
	if err != nil {
		return nil, err
	}
	// An ffmpeg that does not turn HEIC photos gives one the wrong way round.
	if orient > 1 && sw != sh && (m.Rect.Dx() > m.Rect.Dy()) != (sw > sh) {
		m = turn(m, orient)
	}
	return m, nil
}

// readPAM reads the raw picture ffmpeg writes: a short text header, then the pixels.
func readPAM(r io.Reader) (*image.RGBA, error) {
	br := bufio.NewReader(r)
	w, h, depth := 0, 0, 0
	for range 16 {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, errors.New("ffmpeg returned no picture")
		}
		k, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		n, _ := strconv.Atoi(v)
		switch k {
		case "WIDTH":
			w = n
		case "HEIGHT":
			h = n
		case "DEPTH":
			depth = n
		case "ENDHDR":
			if w <= 0 || h <= 0 || depth != 4 || int64(w)*int64(h) > 200_000_000 {
				return nil, errors.New("ffmpeg returned a picture of the wrong kind")
			}
			m := image.NewRGBA(image.Rect(0, 0, w, h))
			if _, err := io.ReadFull(br, m.Pix); err != nil {
				return nil, errors.New("ffmpeg returned part of a picture")
			}
			return m, nil
		}
	}
	return nil, errors.New("ffmpeg returned no picture")
}
