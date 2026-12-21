package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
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
