package server

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"storedit/internal/store"
	"storedit/internal/thumb"
)

const ownerPassword = "only for tests"

var (
	cookies = map[string]string{} // by server, sent unless a test says otherwise
	baking  sync.Mutex            // some tests run side by side
)

func start(t *testing.T) (*httptest.Server, *Server, []byte) {
	t.Helper()
	root, data := t.TempDir(), t.TempDir()
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 900, 600)), nil)
	if err := os.WriteFile(filepath.Join(root, "100% sun_set.jpg"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(data, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Root: root, Uploads: filepath.Join(data, "uploads"), Thumbs: thumb.New(filepath.Join(data, "thumbs"), ""), Web: fstest.MapFS{}}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(func() { h.Close(); st.Close() })
	code, err := s.SetupCode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c, _, _ := do(t, "POST", h.URL+"/api/setup", `{"code":"wrong","name":"Owner","password":"`+ownerPassword+`"}`); c != 403 {
		t.Fatalf("a wrong setup code gave %d", c)
	}
	c, body, head := do(t, "POST", h.URL+"/api/setup", `{"code":"`+code+`","name":"Owner","password":"`+ownerPassword+`"}`)
	if c != 200 {
		t.Fatalf("setup gave %d: %s", c, body)
	}
	baking.Lock()
	cookies[h.URL] = cookieOf(head)
	baking.Unlock()
	return h, s, b.Bytes()
}

func do(t *testing.T, method, url, body string, head ...string) (int, string, http.Header) {
	t.Helper()
	r, _ := http.NewRequest(method, url, strings.NewReader(body))
	baking.Lock()
	for at, c := range cookies {
		if strings.HasPrefix(url, at+"/") {
			r.Header.Set("Cookie", c)
		}
	}
	baking.Unlock()
	for i := 0; i+1 < len(head); i += 2 {
		r.Header.Set(head[i], head[i+1])
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

type answer struct {
	code int
	head http.Header
}

// exchange sends a form and does not follow where the answer points.
func exchange(t *testing.T, url, form string) answer {
	t.Helper()
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Post(url, "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return answer{res.StatusCode, res.Header}
}

func TestFilesAndThumbnails(t *testing.T) {
	h, _, original := start(t)
	if c, b, _ := do(t, "GET", h.URL+"/api/file/1", "", "Range", "bytes=10-19"); c != 206 || b != string(original[10:20]) {
		t.Fatalf("range request: %d, %d bytes", c, len(b))
	}
	c, b, _ := do(t, "GET", h.URL+"/api/thumb/1", "")
	im, err := jpeg.DecodeConfig(strings.NewReader(b))
	if c != 200 || err != nil || im.Height != thumb.Height || im.Width != 480 {
		t.Fatalf("thumbnail: %d %+v %v", c, im, err)
	}
	if c, _, _ := do(t, "GET", h.URL+"/api/file/2", ""); c != 404 {
		t.Fatalf("missing file gave %d", c)
	}
	if _, b, _ := do(t, "GET", h.URL+"/api/library", ""); !strings.Contains(b, `"id":[1]`) || !strings.Contains(b, `"r":[1500]`) {
		t.Fatalf("library: %s", b)
	}
	// % and _ are ordinary letters to the person searching.
	for q, want := range map[string]string{"100%25": "[1]", "n_s": "[1]", "1%25sun": "[]", "u_s": "[]"} {
		if _, b, _ := do(t, "GET", h.URL+"/api/search?q="+q, ""); strings.TrimSpace(b) != want {
			t.Errorf("search %s = %s, want %s", q, b, want)
		}
	}
}

func TestProjectsFromOtherSites(t *testing.T) {
	h, _, _ := start(t)
	if c, _, _ := do(t, "PUT", h.URL+"/api/projects/p-1?name=Trip", `{"a":1}`); c != 200 {
		t.Fatalf("save gave %d", c)
	}
	if _, b, _ := do(t, "GET", h.URL+"/api/projects/p-1", ""); b != `{"a":1}` {
		t.Fatalf("read back %q", b)
	}
	if c, _, _ := do(t, "PUT", h.URL+"/api/projects/p-1", `{"a":2}`, "Origin", "https://elsewhere.example", "Sec-Fetch-Site", "cross-site"); c != 403 {
		t.Fatalf("a write from another site gave %d", c)
	}
}
