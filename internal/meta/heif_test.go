package meta

import (
	"bytes"
	"testing"
	"time"

	"storedit/internal/heiftest"
)

func TestHEIF(t *testing.T) {
	for _, c := range []struct {
		turn, mirror     int
		w, h, orient int
	}{
		{0, 0, 64, 48, 1}, {1, 0, 48, 64, 8}, {2, 0, 64, 48, 3}, {3, 0, 48, 64, 6},
		{0, 1, 64, 48, 2}, {1, 1, 48, 64, 7}, {3, 1, 48, 64, 5}, {0, 2, 64, 48, 4}, {1, 2, 48, 64, 5},
	} {
		grid := c.turn%2 == 1
		b := heiftest.Header(heiftest.Picture{W: 64, H: 48, Turn: c.turn, Mirror: c.mirror, Taken: "2024:05:06 07:08:09", Grid: grid})
		h, err := ReadHEIF(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		if (h.Grid == 1) != grid || h.Grid > 1 {
			t.Errorf("turn %d mirror %d: grid item %d", c.turn, c.mirror, h.Grid)
		}
		if w, ht, o := h.Shown(); w != c.w || ht != c.h || o != c.orient {
			t.Errorf("turn %d mirror %d: %dx%d orientation %d, want %dx%d %d", c.turn, c.mirror, w, ht, o, c.w, c.h, c.orient)
		}
		in, err := Read(bytes.NewReader(b), int64(len(b)), "IMG_1.HEIC")
		if err != nil || in.Width != c.w || in.Height != c.h || in.Orientation != 1 || !in.Taken.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) {
			t.Errorf("turn %d mirror %d: read %+v, %v", c.turn, c.mirror, in, err)
		}
	}
	if KindOf("a.heic") != Photo || KindOf("b.HIF") != Photo || !IsHEIC("c.HEIF") || IsHEIC("d.jpg") {
		t.Error("HEIC names are not photos")
	}
	for _, bad := range [][]byte{nil, []byte("not a picture at all"), heiftest.Header(heiftest.Picture{W: 64, H: 48})[:60]} {
		if _, err := ReadHEIF(bytes.NewReader(bad), int64(len(bad))); err == nil {
			t.Errorf("%q was read as HEIF", bad)
		}
	}
}
