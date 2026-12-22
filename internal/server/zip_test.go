package server

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/meta"
	"storedit/internal/store"
)

func put(t *testing.T, s *Server, dir, name string, b []byte) int64 {
	t.Helper()
	p := filepath.Join(s.Root, dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE dir = ? AND name = ?`, dir, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestZip(t *testing.T) {
	h, s, pic := start(t)
	one := put(t, s, "a", "trip.jpg", pic)
	two := put(t, s, "b", "Trip.JPG", append(bytes.Clone(pic), "more"...))
	gone := put(t, s, "c", "gone.jpg", pic)
	os.Remove(filepath.Join(s.Root, "c", "gone.jpg"))
	if _, err := s.Store.W.Exec(`UPDATE files SET label = '..\up/"é".jpg', taken = -2000000000 WHERE dir = ''`); err != nil {
		t.Fatal(err)
	}
	get := func(ids, name string) (map[string][]byte, *zip.Reader, map[string]any) {
		t.Helper()
		b := must(t, "POST", h.URL+"/api/zip", `{"ids":[`+ids+`],"name":"`+name+`"}`)
		c, body, head := do(t, "GET", h.URL+b["url"].(string), "")
		if c != 200 {
			t.Fatalf("zip: %d %s", c, body)
		}
		if l := head.Get("Content-Length"); l != "" && l != fmt.Sprint(len(body)) {
			t.Fatalf("%s bytes promised, %d sent", l, len(body))
		}
		b["length"], b["name"] = head.Get("Content-Length"), head.Get("Content-Disposition")
		z, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]byte{}
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			if out[f.Name], err = io.ReadAll(r); err != nil { // checks the sum
				t.Fatalf("%s: %v", f.Name, err)
			}
			r.Close()
		}
		return out, z, b
	}
	files, z, b := get(fmt.Sprintf("%d,%d,%d,1,%d,99999", two, one, gone, one), "Été / 1")
	if len(files) != 3 || b["files"].(float64) != 3 || b["left"].(float64) != 2 || b["length"] == "" {
		t.Fatalf("%v in it, %v", z.File, b)
	}
	if b["size"].(float64) != float64(3*len(pic)+len("more")) || b["about"] != false {
		t.Fatalf("%v bytes of files, about: %v", b["size"], b["about"])
	}
	if !bytes.Equal(files["trip (2).jpg"], pic) || !strings.HasSuffix(string(files["Trip.JPG"]), "more") || !bytes.Equal(files["..\\up/\"é\".jpg"], nil) || !bytes.Equal(files[".._up__é_.jpg"], pic) {
		t.Fatalf("names: %v", z.File)
	}
	if y := z.File[2].Modified.Year(); y != 1980 {
		t.Fatalf("a date from before zips became %d", y)
	}
	if n := b["name"].(string); !strings.Contains(n, "%C3%89t%C3%A9%20_%201.zip") {
		t.Fatalf("called %s", n)
	}

	// An edited photo is sent as it looks. It may have to be drawn first.
	must(t, "POST", fmt.Sprintf("%s/api/items/%d/edits", h.URL, one), `{"turn":1}`)
	os.RemoveAll(s.Thumbs.Dir)
	for _, length := range []bool{false, true} {
		files, z, b = get(fmt.Sprint(one, ",", two), "")
		if len(files) != 2 || files["trip edited.jpg"] == nil || bytes.Equal(files["trip edited.jpg"], pic) || (b["length"] != "") != length || b["about"] != !length || b["size"].(float64) < float64(len(pic)) {
			t.Fatalf("edited: %v, %v", z.File, b["length"])
		}
		if !strings.Contains(b["name"].(string), "Storedit "+time.Now().Format("2006")) {
			t.Fatalf("called %v", b["name"])
		}
	}
	// One that cannot be drawn does not spoil the rest.
	os.RemoveAll(s.Thumbs.Dir)
	os.WriteFile(filepath.Join(s.Root, "a", "trip.jpg"), []byte("broken"), 0o644)
	if files, z, _ = get(fmt.Sprint(one, ",", two), ""); len(files) != 2 || !strings.Contains(string(files["Not included.txt"]), "trip edited.jpg") {
		t.Fatalf("broken: %v", z.File)
	}

	if c, _, _ := do(t, "POST", h.URL+"/api/zip", fmt.Sprintf(`{"ids":[%d]}`, gone)); c != 422 {
		t.Fatalf("nothing to pack gave %d", c)
	}
	must(t, "POST", h.URL+"/api/people", `{"name":"Sam","password":"sams password"}`)
	_, _, head := do(t, "POST", h.URL+"/api/session", `{"name":"Sam","password":"sams password"}`, "Cookie", "", "Origin", h.URL)
	url := must(t, "POST", h.URL+"/api/zip", `{"ids":[1]}`)["url"].(string)
	for _, cookie := range []string{cookieOf(head), ""} {
		if c, _, _ := do(t, "GET", h.URL+url, "", "Cookie", cookie); c == 200 {
			t.Fatal("someone else got the download")
		}
	}
	if c, _, _ := do(t, "GET", h.URL+"/api/zip/x", ""); c != 404 {
		t.Fatalf("no such download gave %d", c)
	}
}

// Past 4 GB a zip is written another way. The length has to be right there too.
func TestZipLength(t *testing.T) {
	s := &Server{}
	dir := t.TempDir()
	var l []packed
	for n, size := range []int64{0, 1, 3 << 20, 5 << 30, 10} {
		p := filepath.Join(dir, fmt.Sprint(n))
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		sparse(f)
		if err := f.Truncate(size); err != nil {
			t.Skip("no room: ", err)
		}
		f.Close()
		l = append(l, packed{Item: Item{Kind: meta.Video, Root: store.Media}, as: fmt.Sprint(n, ".mp4"), path: p, size: size})
	}
	var dry, wet length
	if err := s.writeZip(context.Background(), &dry, l, true); err != nil {
		t.Fatal(err)
	}
	if err := s.writeZip(context.Background(), &wet, l, false); err != nil {
		t.Fatal(err)
	}
	if dry != wet || dry < 5<<30 {
		t.Fatalf("%d promised, %d sent", dry, wet)
	}
	os.Truncate(l[2].path, 5)
	if err := s.writeZip(context.Background(), &wet, l, false); err == nil {
		t.Fatal("a file that got shorter went unnoticed")
	}
}
