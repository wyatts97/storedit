// Package edit describes the changes made to a photo or video and applies them
// to photos. An edit is a short list of settings; the original is never written.
//
// web/src/edit/recipe.ts does the same sums for the picture on screen. Both are
// tested against testdata/looks.json, so what is saved is what was seen.
package edit

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// Recipe is what is kept of an edit. Everything left out means "unchanged".
type Recipe struct {
	// Light and colour, each -100 to 100.
	Exposure   float64 `json:"exposure,omitempty"`
	Contrast   float64 `json:"contrast,omitempty"`
	Highlights float64 `json:"highlights,omitempty"`
	Shadows    float64 `json:"shadows,omitempty"`
	Warmth     float64 `json:"warmth,omitempty"`
	Colour     float64 `json:"colour,omitempty"`
	Filter     string  `json:"filter,omitempty"`
	Strength   float64 `json:"strength,omitempty"` // of the filter, 0 to 100

	// Shape: mirrored first, then turned, tilted and cropped.
	Flip bool        `json:"flip,omitempty"`
	Turn int         `json:"turn,omitempty"` // quarter turns clockwise, 0 to 3
	Tilt float64     `json:"tilt,omitempty"` // degrees clockwise, -45 to 45. Photos only
	Crop *[4]float64 `json:"crop,omitempty"` // left, top, width, height as parts of the turned picture

	// Videos only.
	Parts [][2]float64 `json:"parts,omitempty"` // what is kept, in seconds of the original
	Mute  bool         `json:"mute,omitempty"`
	Speed float64      `json:"speed,omitempty"` // 0 means 1
	Exact bool         `json:"exact,omitempty"` // cut between keyframes, which means encoding again
}

// Look is the light and colour part of an edit.
func (r Recipe) Look() Recipe {
	return Recipe{Exposure: r.Exposure, Contrast: r.Contrast, Highlights: r.Highlights, Shadows: r.Shadows, Warmth: r.Warmth,
		Colour: r.Colour, Filter: r.Filter, Strength: r.Strength}
}

// Shape is the part that moves pixels around.
func (r Recipe) Shape() Recipe { return Recipe{Flip: r.Flip, Turn: r.Turn, Tilt: r.Tilt, Crop: r.Crop} }

// WithLook keeps the shape and takes the light and colour of another edit.
func (r Recipe) WithLook(l Recipe) Recipe {
	l = l.Look()
	l.Flip, l.Turn, l.Tilt, l.Crop, l.Parts, l.Mute, l.Speed, l.Exact = r.Flip, r.Turn, r.Tilt, r.Crop, r.Parts, r.Mute, r.Speed, r.Exact
	return l
}

// Turned adds quarter turns clockwise to what is seen, crop included.
func (r Recipe) Turned(quarters int) Recipe {
	for range (quarters%4 + 4) % 4 {
		r.Turn = (r.Turn + 1) % 4
		if c := r.Crop; c != nil {
			r.Crop = &[4]float64{max(0, 1-c[1]-c[3]), c[0], c[3], c[2]}
		}
	}
	return r
}

// String is the form kept in the database; an edit that changes nothing is "{}".
func (r Recipe) String() string { b, _ := json.Marshal(r); return string(b) }

func (r Recipe) Empty() bool { return r.String() == "{}" }

const MaxParts = 50

// Read checks an edit that came from outside and tidies it.
func Read(b []byte) (r Recipe, err error) {
	if err = json.Unmarshal(b, &r); err != nil {
		return r, errors.New("this edit could not be read")
	}
	for _, v := range []float64{r.Exposure, r.Contrast, r.Highlights, r.Shadows, r.Warmth, r.Colour} {
		if math.Abs(v) > 100 {
			return r, errors.New("light and colour go from -100 to 100")
		}
	}
	if _, ok := filters[r.Filter]; !ok && r.Filter != "" {
		return r, fmt.Errorf("there is no filter called %q", r.Filter)
	}
	if r.Strength < 0 || r.Strength > 100 || r.Turn < 0 || r.Turn > 3 || math.Abs(r.Tilt) > 45 || r.Speed != 0 && (r.Speed < 0.25 || r.Speed > 4) || len(r.Parts) > MaxParts {
		return r, errors.New("part of this edit is out of range")
	}
	if r.Filter == "" || r.Strength == 0 {
		r.Filter, r.Strength = "", 0
	}
	if r.Speed == 1 {
		r.Speed = 0
	}
	if c := r.Crop; c != nil {
		const slack = 1e-3 // rounding in the browser
		if c[0] < -slack || c[1] < -slack || c[2] <= 0 || c[3] <= 0 || c[0]+c[2] > 1+slack || c[1]+c[3] > 1+slack {
			return r, errors.New("the crop does not fit the picture")
		}
		c[0], c[1] = max(0, c[0]), max(0, c[1])
		c[2], c[3] = min(c[2], 1-c[0]), min(c[3], 1-c[1])
		if c[0] < slack/10 && c[1] < slack/10 && c[2] > 1-slack/10 && c[3] > 1-slack/10 {
			r.Crop = nil
		}
	}
	for i, p := range r.Parts {
		if p[0] < 0 || p[1] <= p[0] || i > 0 && p[0] < r.Parts[i-1][1] {
			return r, errors.New("the parts of the video are out of order")
		}
	}
	return r, nil
}

// Size is how large the picture is after the edit, at full size.
func (r Recipe) Size(w, h int) (int, int) {
	if r.Turn%2 == 1 {
		w, h = h, w
	}
	if r.Crop != nil {
		w, h = int(math.Round(float64(w)*r.Crop[2])), int(math.Round(float64(h)*r.Crop[3]))
	}
	return max(1, w), max(1, h)
}

// tone is the sum of the sliders and the filter, each -1 to 1.
type tone struct{ Exposure, Contrast, Highlights, Shadows, Warmth, Colour, Fade, Split float64 }

// Fade lifts the darkest tones. Split makes dark tones cooler and light tones warmer.
var filters = map[string]tone{
	"vivid": {Contrast: 0.22, Colour: 0.35, Exposure: 0.04},
	"warm":  {Warmth: 0.45, Colour: 0.08, Exposure: 0.05},
	"cool":  {Warmth: -0.4, Contrast: 0.08},
	"film":  {Fade: 0.35, Split: 0.6, Contrast: 0.12, Colour: -0.12},
	"faded": {Fade: 0.75, Contrast: -0.15, Colour: -0.25, Warmth: 0.1},
	"drama": {Contrast: 0.55, Highlights: -0.45, Shadows: 0.2, Colour: -0.2},
	"mono":  {Colour: -1, Contrast: 0.12},
	"ink":   {Colour: -1, Contrast: 0.7, Shadows: -0.3},
}

func (r Recipe) tone() tone {
	f, k := filters[r.Filter], r.Strength/100
	one := func(slider, filter float64) float64 { return min(1, max(-1, slider/100+filter*k)) }
	return tone{one(r.Exposure, f.Exposure), one(r.Contrast, f.Contrast), one(r.Highlights, f.Highlights), one(r.Shadows, f.Shadows),
		one(r.Warmth, f.Warmth), one(r.Colour, f.Colour), one(0, f.Fade), one(0, f.Split)}
}

// curve is what happens to one channel's value, 0 to 1. warm is 1 for red,
// 0 for green and -1 for blue.
func (t tone) curve(v, warm float64) float64 {
	// Brightness is a gain on light, not on the stored value. Above 1 it bends
	// so that white stays white instead of cutting bright areas off.
	k := math.Pow(2, (1.6*t.Exposure+0.4*t.Warmth*warm)/2.2)
	if k > 1 {
		v = k * v / math.Sqrt(1+(k*k-1)*v*v)
	} else {
		v *= k
	}
	v += 0.13 * 6.75 * (t.Highlights*v*v*(1-v) + t.Shadows*v*(1-v)*(1-v))
	switch c := t.Contrast; {
	case c > 0.001:
		v = 0.5 + math.Tanh(4*c*(v-0.5))/(2*math.Tanh(2*c))
	case c < 0:
		v = 0.5 + (v-0.5)*(1+0.5*c)
	}
	v += 0.06 * t.Split * warm * (2*v - 1) * (1 - math.Abs(2*v-1)) * 2
	v += 0.16 * t.Fade * (1 - v) * (1 - v)
	return min(1, max(0, v))
}

// Look is ready to be applied to pixels: one table per channel, then how far
// each channel moves away from (or towards) the pixel's brightness.
type Look struct {
	table  [3][256]float32 // 0 to 255
	colour float32         // 1 leaves colours as they are
	plain  bool            // changes nothing
}

func (r Recipe) look() *Look {
	t := r.tone()
	l := &Look{colour: float32(1 + t.Colour), plain: t == tone{}}
	for c := range 3 {
		for i := range 256 {
			l.table[c][i] = float32(255 * t.curve(float64(i)/255, float64(1-c)))
		}
	}
	return l
}

// Cube writes the light and colour as a table that ffmpeg's lut1d reads, and how
// strong colours should be after it. It is nil if nothing changes.
func (r Recipe) Cube() ([]byte, float64) {
	l := r.look()
	if l.plain {
		return nil, 1
	}
	b := []byte("LUT_1D_SIZE 256\n")
	for i := range 256 {
		b = fmt.Appendf(b, "%.6f %.6f %.6f\n", l.table[0][i]/255, l.table[1][i]/255, l.table[2][i]/255)
	}
	return b, float64(l.colour)
}

// HDR videos also store what is brighter than white, on one of two scales: HLG, and
// PQ, which says it in nits. Light and colour work on HLG's. White is at 0.75 there
// and dark tones are about where other videos have them, so an edit does the same.
const (
	hdrSteps = 4096
	hdrTop   = 1.35 // where 10000 nits, the most that PQ knows, would be in HLG
)

// nits and pq turn PQ into brightness and back.
func nits(v float64) float64 {
	p := math.Pow(v, 1/78.84375)
	return 10000 * math.Pow(max(0, p-0.8359375)/(18.8515625-18.6875*p), 1/0.1593017578125)
}

func pq(n float64) float64 {
	p := math.Pow(max(0, n)/10000, 0.1593017578125)
	return math.Pow((0.8359375+18.8515625*p)/(1+18.6875*p), 78.84375)
}

// hlg and lit do that for HLG, on a screen of 1000 nits.
func hlg(n float64) float64 {
	e := math.Pow(n/1000, 1/1.2)
	if e <= 1.0/12 {
		return math.Sqrt(3 * e)
	}
	return 0.17883277*math.Log(12*e-0.28466892) + 0.55991073
}

func lit(v float64) float64 {
	e := v * v / 3
	if v > 0.5 {
		e = (math.Exp((v-0.55991073)/0.17883277) + 0.28466892) / 12
	}
	return 1000 * math.Pow(e, 1.2)
}

// CubeHDR is Cube for HDR videos. isPQ says which scale they use. If back is not
// nil, it has to be applied after the colours.
func (r Recipe) CubeHDR(isPQ bool) (table, back []byte, colour float64) {
	t := r.tone()
	if t == (tone{}) {
		return nil, nil, 1
	}
	write := func(f func(v, warm float64) float64) []byte {
		b := fmt.Appendf(nil, "LUT_1D_SIZE %d\n", hdrSteps)
		for i := range hdrSteps {
			v := float64(i) / (hdrSteps - 1)
			b = fmt.Appendf(b, "%.6f %.6f %.6f\n", f(v, 1), f(v, 0), f(v, -1))
		}
		return b
	}
	colour = 1 + t.Colour
	if !isPQ {
		return write(t.curve), nil, colour
	}
	bend := func(v, warm float64) float64 {
		h := hlg(nits(v))
		return t.curve(min(1, h), warm) * max(1, h)
	}
	if colour == 1 {
		return write(func(v, warm float64) float64 { return pq(lit(bend(v, warm))) }), nil, 1
	}
	return write(func(v, warm float64) float64 { return bend(v, warm) / hdrTop }), write(func(v, _ float64) float64 { return pq(lit(v * hdrTop)) }), colour
}

func (l *Look) apply(p []byte) {
	r, g, b := l.table[0][p[0]], l.table[1][p[1]], l.table[2][p[2]]
	if l.colour != 1 {
		y := 0.2126*r + 0.7152*g + 0.0722*b
		r, g, b = y+(r-y)*l.colour, y+(g-y)*l.colour, y+(b-y)*l.colour
	}
	p[0], p[1], p[2] = byte8(r), byte8(g), byte8(b)
}

func byte8(v float32) byte { return byte(min(255, max(0, v)) + 0.5) }
