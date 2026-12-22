package server

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Sandboxed, the media folder is never changed: deleting there only hides a
// file, renaming changes only the shown name, and new files go to uploads.
func TestSandboxedLeavesTheMediaFolder(t *testing.T) {
	h, s, original := start(t)
	api := h.URL + "/api/"
	if m := must(t, "GET", api+"status", ""); m["mode"] != "sandboxed" {
		t.Fatalf("mode: %v", m["mode"])
	}
	must(t, "PATCH", api+"items/1", `{"name":"Beach"}`)
	if _, err := os.Stat(filepath.Join(s.Root, "100% sun_set.jpg")); err != nil {
		t.Fatalf("renamed on disk: %v", err)
	}
	if n := must(t, "GET", api+"items/1", "")["name"]; n != "Beach.jpg" {
		t.Fatalf("shown name: %v", n)
	}

	if c, b, _ := do(t, "POST", api+"studio/picture?name=new.png", string(picture(t, 4, 4))); c != 200 {
		t.Fatalf("new file: %d %s", c, b)
	}
	if _, err := os.Stat(filepath.Join(s.Uploads, "Designs", "new.png")); err != nil {
		t.Fatalf("a new file is not in uploads: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "Designs")); !os.IsNotExist(err) {
		t.Fatalf("the media folder got a new folder: %v", err)
	}
	if c, _, _ := do(t, "PUT", api+"save-to", `{"saveTo":"media"}`); c != 422 {
		t.Fatalf("saving to the media folder while sandboxed gave %d", c)
	}

	do(t, "POST", api+"trash", `{"ids":[1]}`)
	if c, b, _ := do(t, "POST", api+"trash/delete", `{"ids":[1]}`); c != 200 || strings.TrimSpace(b) != `{"deleted":[],"removed":[1]}` {
		t.Fatalf("deleting gave %d %s", c, b)
	}
	if b, err := os.ReadFile(filepath.Join(s.Root, "100% sun_set.jpg")); err != nil || !bytes.Equal(b, original) {
		t.Fatalf("the file in the media folder was touched: %v", err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"library", "trash"} {
		if _, b, _ := do(t, "GET", api+at, ""); strings.Contains(b, `"id":[1`) || strings.Contains(b, `,1]`) {
			t.Fatalf("the removed file is back in the %s: %s", at, b)
		}
	}

	// Sent again, it comes back, and before that a phone is told it is not there. The
	// second time it is as older versions left it, out of the trash but still hidden.
	for n := range 2 {
		ask := fmt.Sprintf(`[{"size":%d,"sample":%q}]`, len(original), sampleOf(original))
		if c, b, _ := do(t, "POST", api+"uploads/have", ask); c != 200 || !strings.Contains(b, `"file":[0]`) {
			t.Fatalf("time %d: a deleted file counts as there: %d %s", n, c, b)
		}
		m := must(t, "POST", api+"uploads", fmt.Sprintf(`{"name":"again.jpg","size":%d,"modified":1700000000000}`, len(original)))
		m = must(t, "PATCH", api+fmt.Sprintf("uploads/%v?at=0", m["id"]), string(original))
		if m["file"] != 1.0 || m["duplicate"] != true {
			t.Fatalf("time %d: sending it again gave %v", n, m)
		}
		if _, b, _ := do(t, "GET", api+"library", ""); !strings.Contains(b, `"id":[1`) && !strings.Contains(b, `,1]`) {
			t.Fatalf("time %d: it is not in the library: %s", n, b)
		}
		if _, err := s.Store.W.Exec(`UPDATE files SET hidden = 1 WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
	}
}

// Live, Storedit changes the media folder: renaming and deleting reach the
// files, and new files go there once an admin chooses it.
func TestLiveChangesTheMediaFolder(t *testing.T) {
	h, s, _ := start(t)
	s.Live = true
	api := h.URL + "/api/"
	if m := must(t, "GET", api+"status", ""); m["mode"] != "live" {
		t.Fatalf("mode: %v", m["mode"])
	}
	must(t, "PATCH", api+"items/1", `{"name":"Beach"}`)
	if _, err := os.Stat(filepath.Join(s.Root, "Beach.jpg")); err != nil {
		t.Fatalf("not renamed on disk: %v", err)
	}

	if m := must(t, "GET", api+"status", ""); m["saveTo"] != "data" {
		t.Fatalf("new files go to %v at first", m["saveTo"])
	}
	must(t, "POST", api+"studio/picture?name=first.png", string(picture(t, 4, 4)))
	if _, err := os.Stat(filepath.Join(s.Uploads, "Designs", "first.png")); err != nil {
		t.Fatalf("at first a new file is not in the data folder: %v", err)
	}
	if c, b, _ := do(t, "PUT", api+"save-to", `{"saveTo":"media"}`); c != 204 {
		t.Fatalf("choosing the media folder gave %d %s", c, b)
	}
	m := must(t, "POST", api+"studio/picture?name=new.png", string(picture(t, 5, 5)))
	if _, err := os.Stat(filepath.Join(s.Root, "Designs", "new.png")); err != nil {
		t.Fatalf("a new file is not in the media folder: %v", err)
	}
	if u := must(t, "GET", api+fmt.Sprintf("items/%v", m["file"]), "")["uploaded"]; u != false {
		t.Fatalf("the new file counts as an upload: %v", u)
	}
	if err := s.Rescan(context.Background()); err != nil { // the scan must not see it twice
		t.Fatal(err)
	}
	if _, b, _ := do(t, "GET", api+"library", ""); len(decode(t, b)["id"].([]any)) != 3 {
		t.Fatalf("library: %s", b)
	}

	do(t, "POST", api+"trash", `{"ids":[1]}`)
	if c, b, _ := do(t, "POST", api+"trash/delete", `{"ids":[1]}`); c != 200 || strings.TrimSpace(b) != `{"deleted":[1],"removed":[]}` {
		t.Fatalf("deleting gave %d %s", c, b)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "Beach.jpg")); !os.IsNotExist(err) {
		t.Fatalf("still in the media folder: %v", err)
	}
}

// copyOver is what move does when a rename cannot be done, as across disks.
func TestCopyOver(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "sub", "b")
	os.WriteFile(from, []byte("hello"), 0o644)
	os.MkdirAll(filepath.Dir(to), 0o755)
	os.WriteFile(to, nil, 0o644)
	if err := copyOver(from, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != "hello" {
		t.Fatalf("moved %q", b)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatalf("the first copy is left: %v", err)
	}
}
