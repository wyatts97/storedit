package server

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
)

func TestDetails(t *testing.T) {
	h, s, photo := start(t) // has "100% sun_set.jpg"
	for _, n := range []string{"IMG_10.jpg", "img_9.jpeg", "_x.jpg"} {
		if err := os.WriteFile(filepath.Join(s.Root, n), append(slices.Clone(photo), n...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	c, b, _ := do(t, "GET", h.URL+"/api/library/details", "")
	var d Details
	if err := json.Unmarshal([]byte(b), &d); c != 200 || err != nil {
		t.Fatalf("%d %s", c, b)
	}
	names := make([]string, len(d.ID))
	for n, id := range d.ID {
		var size int64
		if err := s.Store.R.QueryRow(`SELECT name, size FROM files WHERE id = ?`, id).Scan(&names[d.Name[n]], &size); err != nil {
			t.Fatal(err)
		}
		if d.Size[n] != (size+999)/1000 || d.Types[d.Type[n]] != "JPEG" {
			t.Errorf("file %d: %d kB, %s", id, d.Size[n], d.Types[d.Type[n]])
		}
	}
	if want := []string{"100% sun_set.jpg", "_x.jpg", "img_9.jpeg", "IMG_10.jpg"}; !slices.Equal(names, want) {
		t.Errorf("order %q", names)
	}
	if want := []initial{{"0–9", 0}, {"#", 1}, {"I", 2}}; !slices.Equal(d.Starts, want) {
		t.Errorf("letters %v", d.Starts)
	}
	delete(cookies, h.URL)
	if c, _, _ := do(t, "GET", h.URL+"/api/library/details", ""); c != 401 {
		t.Errorf("a stranger got %d", c)
	}
}

func TestNatural(t *testing.T) {
	l := []string{"", "a", "a1", "a01", "a2", "a10", "a10b", "a10c", "b", "é"}
	for i := range l {
		for k := range l {
			got := natural(l[i], l[k])
			if l[i] == "a1" && l[k] == "a01" || l[i] == "a01" && l[k] == "a1" {
				continue // the same number: any order will do, as long as it stays
			}
			if (got < 0) != (i < k) || (got == 0) != (i == k) {
				t.Errorf("%q and %q: %d", l[i], l[k], got)
			}
		}
	}
}

func TestFacts(t *testing.T) {
	h, s, _ := start(t)
	if s.Clips = clip.Find(); !s.Clips.Ready() {
		t.Skip("needs ffmpeg")
	}
	if b, err := exec.Command(s.Clips.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=s=320x240:r=30:d=2", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "use_metadata_tags",
		"-metadata", "com.apple.quicktime.make=Apple", "-metadata", "com.apple.quicktime.model=iPhone 14 Pro", "-metadata", "com.apple.quicktime.creationdate=2024-05-07T00:30:00+0200",
		filepath.Join(s.Root, "a.mov")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	ask := func(name string) (id, body string) {
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		c, b, _ := do(t, "GET", h.URL+"/api/items/"+id+"/facts", "")
		if c != 200 {
			t.Fatalf("%s: %d %s", name, c, b)
		}
		return id, b
	}
	id, b := ask("a.mov")
	var taken int64
	if s.Store.R.QueryRow(`SELECT taken FROM files WHERE name = 'a.mov'`).Scan(&taken); taken != 1715041800 {
		t.Errorf("shown at %v", time.Unix(taken, 0).UTC())
	}
	for _, want := range []string{`"size":0`, `"codec":"h264"`, `"fps":30`, `"hdr":false`, `"camera":"iPhone 14 Pro"`, `"taken":1715041800`} { // 00:30 there
		if !strings.Contains(b, want) {
			t.Errorf("%s is not in %s", want, b)
		}
	}
	if strings.Contains(b, `"bits":0`) {
		t.Errorf("no bitrate in %s", b)
	}
	if err := os.Remove(filepath.Join(s.Root, "a.mov")); err != nil {
		t.Fatal(err)
	}
	if _, b := ask("a.mov"); !strings.Contains(b, `"codec":""`) {
		t.Errorf("a missing file says %s", b)
	}
	ask("100% sun_set.jpg")
	delete(cookies, h.URL)
	if c, _, _ := do(t, "GET", h.URL+"/api/items/"+id+"/facts", ""); c != 401 {
		t.Errorf("a stranger got %d", c)
	}
}
