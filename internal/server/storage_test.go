package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStorage(t *testing.T) {
	h, s, photo := start(t)
	made := filepath.Join(s.Uploads, ".edited")
	if err := os.MkdirAll(made, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(made, "1-1.mp4"), make([]byte, 5_000_000), 0o644); err != nil {
		t.Fatal(err)
	}
	c, b, _ := do(t, "GET", h.URL+"/api/storage", "")
	var l []Disk
	if err := json.Unmarshal([]byte(b), &l); c != 200 || err != nil {
		t.Fatalf("%d %s", c, b)
	}
	if len(l) != 1 || !l[0].Media {
		t.Fatalf("everything is on one disk here: %s", b)
	}
	if d := l[0]; d.Used < int64(len(photo))+5_000_000 || d.Free == 0 || d.Total <= d.Free {
		t.Fatalf("sizes: %s", b)
	}
}

func TestDisksAddUp(t *testing.T) {
	look := func(dir string) (disk, error) { return disk{id: dir[:1], free: 10, total: 100}, nil }
	l, err := disks([]holding{{dir: "a/new"}, {"b/media", 40, true}, {dir: "a/uploads", used: 5}, {dir: "a/thumbs", used: 2}}, look)
	if err != nil || len(l) != 2 {
		t.Fatalf("%v %v", l, err)
	}
	if l[0].Used != 7 || l[0].Media || l[1].Used != 40 || !l[1].Media {
		t.Fatalf("%+v", l)
	}
}
