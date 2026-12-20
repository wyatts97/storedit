package thumb

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strconv"

	"golang.org/x/image/draw"

	"storedit/internal/clip"
)

// PhotoExt says what kind of file a converted photo is, or "" for a wish that
// cannot be met. Side counts the long side here, as people do for photos.
func PhotoExt(w clip.Want) string {
	if w.Level < 0 || w.Level > clip.Small || w.Side < 0 || w.Side > 0 && w.Side < 16 || w.Side > 30000 || w.Fit != 0 && w.Fit < 20_000 {
		return ""
	}
	if w.Format == "png" && w.Fit != 0 { // nothing in it can be traded for size
		return ""
	}
	return map[string]string{"jpeg": ".jpg", "webp": ".webp", "png": ".png"}[w.Format]
}

// Convert makes a changed copy of a photo, with its edits in it and without
// what the camera wrote into the file.
func (m *Maker) Convert(ctx context.Context, s Source, want clip.Want) ([]byte, int, int, error) {
	m.big <- struct{}{}
	defer func() { <-m.big }()
	s.Size = Full
	src, err := whole(s)
	if err != nil {
		return nil, 0, 0, err
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if long := max(w, h); want.Side > 0 && long > want.Side {
		w, h = max(1, w*want.Side/long), max(1, h*want.Side/long)
	}
	if want.Format == "jpeg" && !src.Opaque() {
		under := image.NewRGBA(src.Rect)
		draw.Draw(under, under.Rect, image.White, image.Point{}, draw.Src)
		draw.Draw(under, under.Rect, src, src.Rect.Min, draw.Over)
		src = under
	}
	for range 12 {
		small := src
		if w != src.Rect.Dx() || h != src.Rect.Dy() {
			small = resize(src, w, h)
		}
		if want.Fit == 0 {
			b, err := m.write(ctx, small, want.Format, [...]int{82, 92, 82, 68}[want.Level])
			return b, w, h, err
		}
		// The best quality that fits, if a decent one does. Otherwise fewer pixels.
		var best []byte
		for lo, hi := 50, 92; lo <= hi; {
			q := (lo + hi) / 2
			b, err := m.write(ctx, small, want.Format, q)
			if err != nil {
				return nil, 0, 0, err
			}
			if int64(len(b)) <= want.Fit {
				best, lo = b, q+1
			} else {
				hi = q - 1
			}
		}
		if best != nil {
			return best, w, h, nil
		}
		w, h = max(1, w*3/4), max(1, h*3/4)
	}
	return nil, 0, 0, clip.Message("This photo cannot be made that small.")
}

func whole(s Source) (*image.RGBA, error) {
	var out *image.RGBA
	s.raw = &out // edits and the way up are in it
	_, err := photo(s)
	return out, err
}

func (m *Maker) write(ctx context.Context, p *image.RGBA, format string, quality int) ([]byte, error) {
	var b bytes.Buffer
	switch format {
	case "jpeg":
		err := jpeg.Encode(&b, p, &jpeg.Options{Quality: quality})
		return b.Bytes(), err
	case "png":
		err := png.Encode(&b, p)
		return b.Bytes(), err
	}
	raw := make([]byte, 0, len(p.Pix))
	for i := 0; i+3 < len(p.Pix); i += 4 {
		c := color.RGBA{p.Pix[i], p.Pix[i+1], p.Pix[i+2], p.Pix[i+3]}
		if c.A != 255 && c.A != 0 { // stored darkened, which WebP does not expect
			n := color.NRGBAModel.Convert(c).(color.NRGBA)
			c = color.RGBA(n)
		}
		raw = append(raw, c.R, c.G, c.B, c.A)
	}
	pix := "yuva420p"
	if p.Opaque() {
		pix = "yuv420p"
	}
	return m.feed(ctx, raw, "-f", "rawvideo", "-pix_fmt", "rgba", "-s", fmt.Sprintf("%dx%d", p.Rect.Dx(), p.Rect.Dy()), "-i", "pipe:0",
		"-c:v", "libwebp", "-pix_fmt", pix, "-quality", strconv.Itoa(quality), "-f", "image2pipe", "pipe:1")
}
