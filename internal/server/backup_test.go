package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleOf(b []byte) string {
	h := sha256.New()
	if len(b) <= 2*edge {
		h.Write(b)
	} else {
		h.Write(b[:edge])
		h.Write(b[len(b)-edge:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func sumOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// big is a photo with a tail, so its sample reads two parts.
func big(seed byte) []byte {
	b := photo(300, 200)
	tail := make([]byte, 3*edge)
	for i := range tail {
		tail[i] = byte(i*7) ^ seed
	}
	return append(b, tail...)
}

// The same files and answers as web/src/sample.test.ts.
func TestSampleMatchesThePage(t *testing.T) {
	made := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(i*7 + 3)
		}
		p := filepath.Join(t.TempDir(), "f")
		os.WriteFile(p, b, 0o644)
		return p
	}
	for n, want := range map[int64]string{
		200_000: "815eb19a8701490752a4b3b4bf4f1337932abc4cbab6abb8ccbf0e411bb1e941",
		1000:    "1e9bc38cbf860b9ec31918b065f9b52476c549a782e0e7990bed8ce3868d2371",
	} {
		if got, err := sample(made(int(n)), n); err != nil || got != want {
			t.Errorf("sample of %d bytes: %s %v", n, got, err)
		}
	}
}

func TestBackup(t *testing.T) {
	h, s, original := start(t)
	up := h.URL + "/api/uploads"
	have := func(files ...[]byte) (ids, offsets []float64) {
		t.Helper()
		var q []string
		for _, f := range files {
			q = append(q, fmt.Sprintf(`{"size":%d,"sample":%q}`, len(f), sampleOf(f)))
		}
		c, b, _ := do(t, "POST", up+"/have", "["+strings.Join(q, ",")+"]")
		if c != 200 {
			t.Fatalf("have: %d %s", c, b)
		}
		m := decode(t, b)
		for _, v := range m["file"].([]any) {
			ids = append(ids, v.(float64))
		}
		for _, v := range m["offset"].([]any) {
			offsets = append(offsets, v.(float64))
		}
		return
	}
	begin := func(name string, data []byte, modified int64) (string, int) {
		t.Helper()
		c, b, _ := do(t, "POST", up, fmt.Sprintf(`{"name":%q,"size":%d,"modified":%d,"sample":%q}`, name, len(data), modified, sampleOf(data)))
		if c != 200 {
			t.Fatalf("starting %s gave %d %s", name, c, b)
		}
		m := decode(t, b)
		return m["id"].(string), int(m["offset"].(float64))
	}
	piece := func(id string, at int, b []byte, hash string) (int, string) {
		t.Helper()
		u := fmt.Sprintf("%s/%s?at=%d", up, id, at)
		if hash != "" {
			u += "&hash=" + hash
		}
		c, body, _ := do(t, "PATCH", u, string(b))
		return c, body
	}

	data := big(1)
	if ids, _ := have(data, original); ids[0] != 0 || ids[1] != 1 {
		t.Fatalf("before sending: %v, want [0 1]", ids)
	}

	// Picked again, a phone may give another name and date. The sample still finds it.
	id, _ := begin("IMG_0001.jpg", data, 1700000000000)
	if c, b := piece(id, 0, data[:1000], ""); c != 200 {
		t.Fatalf("first piece: %d %s", c, b)
	}
	if _, offsets := have(data); offsets[0] != 1000 {
		t.Fatalf("partly sent: offset %v, want 1000", offsets[0])
	}
	if again, at := begin("image.jpg", data, 1800000000000); again != id || at != 1000 {
		t.Fatalf("picked again: %s at %d, want %s at 1000", again, at, id)
	}

	// The whole file is checked at the end. One that changed on the way is sent again.
	changed := append([]byte{}, data...)
	changed[2000] ^= 1
	if c, b := piece(id, 1000, changed[1000:], sumOf(data)); c != http.StatusPreconditionFailed {
		t.Fatalf("a changed file: %d %s", c, b)
	}
	if _, err := os.Stat(s.partial(id)); !os.IsNotExist(err) {
		t.Fatalf("what arrived of a changed file is still there: %v", err)
	}
	if _, offsets := have(data); offsets[0] != 0 {
		t.Fatalf("after a changed file: offset %v, want 0", offsets[0])
	}

	// The server's sum survives a restart, and is worked out again when its note is lost.
	id, at := begin("IMG_0001.jpg", data, 1700000000000)
	if at != 0 {
		t.Fatalf("starting again: at %d", at)
	}
	piece(id, 0, data[:5000], "")
	os.Remove(s.sumPath(id))
	piece(id, 5000, data[5000:9000], "")
	os.WriteFile(s.sumPath(id), []byte("not a sum at all"), 0o644)
	c, b := piece(id, 9000, data[9000:], sumOf(data))
	if m := decode(t, b); c != 200 || m["done"] != true {
		t.Fatalf("last piece: %d %s", c, b)
	}
	file := decode(t, b)["file"].(float64)
	if _, err := os.Stat(s.sumPath(id)); !os.IsNotExist(err) {
		t.Fatal("the sum is left behind")
	}
	var kept string
	s.Store.R.QueryRow(`SELECT sample FROM files WHERE id = ?`, file).Scan(&kept)
	if kept != sampleOf(data) {
		t.Fatalf("the upload's sample is %q", kept)
	}
	if ids, _ := have(data, big(2)); ids[0] != file || ids[1] != 0 {
		t.Fatalf("after sending: %v, want [%v 0]", ids, file)
	}

	// A sample from before the file changed is read again.
	s.Store.W.Exec(`UPDATE files SET sample = ?, sampled = 1 WHERE id = 1`, sampleOf(data))
	if ids, _ := have(original); ids[0] != 1 {
		t.Fatalf("a stale sample: %v", ids)
	}
	s.Store.R.QueryRow(`SELECT sample FROM files WHERE id = 1`).Scan(&kept)
	if kept != sampleOf(original) {
		t.Fatal("the stale sample was not replaced")
	}

	// Files in the trash count as kept: a backup does not bring them back.
	if c, b, _ := do(t, "POST", h.URL+"/api/trash", fmt.Sprintf(`{"ids":[%v]}`, file)); c != 204 {
		t.Fatalf("trash: %d %s", c, b)
	}
	if ids, _ := have(data); ids[0] != file {
		t.Fatalf("a file in the trash: %v", ids)
	}

	if c, _, _ := do(t, "POST", up+"/have", "["+strings.Repeat(`{"size":1,"sample":""},`, atOnce)+`{"size":1,"sample":""}]`); c != http.StatusRequestEntityTooLarge {
		t.Fatalf("too many at once: %d", c)
	}
	if c, _, _ := do(t, "POST", up, `{"name":"a.jpg","size":5,"modified":1,"sample":"../../x"}`); c != 400 {
		t.Fatalf("a sample that is not one: %d", c)
	}
	// Sharing from a gallery before the page's worker runs lands in the app.
	if a := exchange(t, h.URL+"/share", ""); a.code != http.StatusSeeOther || a.head.Get("Location") != "/" {
		t.Fatalf("share without the worker: %d %s", a.code, a.head.Get("Location"))
	}
}
