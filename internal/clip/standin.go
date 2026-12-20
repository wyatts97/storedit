package clip

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strconv"
)

// Heavy says whether a browser would have trouble showing this video in the
// studio, where several play at once and people jump around in them.
func (c Clip) Heavy() bool {
	return c.Codec != "h264" || c.Pix != "yuv420p" || min(c.W, c.H) > 1080 || c.Length > 0 && float64(c.Size*8)/c.Length > 30e6
}

// Standin makes a light copy to work with in the studio. It has many complete
// pictures, so that jumping to any moment is quick. The finished video is always
// made from the file itself.
func (t Tool) Standin(ctx context.Context, path, out string, done func(float64)) error {
	c, err := t.Probe(ctx, path)
	if err != nil {
		return err
	}
	return t.render(ctx, resize(c, 720, 60, Spec{Codec: "h264", Level: Good, Cap: 6_000_000, Keys: 15}), out, done)
}

// Length is how long a sound lasts, in seconds.
func (t Tool) Length(ctx context.Context, path string) (float64, error) {
	b, err := t.output(ctx, t.FFprobe, "-v", "error", "-select_streams", "a:0", "-show_entries", "format=duration:stream=index", "-of", "json", "file:"+path)
	if err != nil {
		return 0, err
	}
	var in struct {
		Format  struct{ Duration string }
		Streams []struct{ Index int }
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return 0, err
	}
	if len(in.Streams) == 0 {
		return 0, errors.New("there is no sound in this file")
	}
	return strconv.ParseFloat(in.Format.Duration, 64)
}

// Waves is how many heights Wave gives for each second.
const Waves = 40

// Wave gives the height of the sound through the file, 0 to 255.
func (t Tool) Wave(ctx context.Context, path string) ([]byte, error) {
	const rate = 8000
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.FFmpeg, "-v", "error", "-nostdin", "-i", "file:"+path, "-map", "0:a:0", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	in, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := startQuietly(cmd); err != nil {
		return nil, err
	}
	out, buf := []byte{}, make([]byte, 2*rate/Waves)
	for len(out) < 6*3600*Waves {
		n, err := io.ReadFull(in, buf)
		top := 0
		for k := 0; k+1 < n; k += 2 {
			v := int(int16(binary.LittleEndian.Uint16(buf[k:])))
			top = max(top, v, -v)
		}
		if n > 1 {
			out = append(out, byte(min(255, top>>7)))
		}
		if err != nil {
			break
		}
	}
	if len(out) == 0 { // nothing in it can be heard
		if err := cmd.Wait(); err != nil {
			return nil, err
		}
		return out, nil
	}
	cancel()
	cmd.Wait()
	return out, nil
}
