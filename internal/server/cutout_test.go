package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"storedit/internal/cutout"
)

func TestCutoutModel(t *testing.T) {
	h, s, _ := start(t)
	asked := 0
	from := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; http.Error(w, "gone", 404) }))
	defer from.Close()
	was := cutout.Model
	defer func() { cutout.Model = was }()
	cutout.Model.URL = from.URL

	if c, b, _ := do(t, "GET", h.URL+"/api/cutout", ""); c != 200 || !strings.Contains(b, `"ready":false`) || asked != 0 {
		t.Fatal("looking gave", c, b, asked)
	}
	if c, _, _ := do(t, "GET", h.URL+"/api/cutout/model", ""); c != 404 {
		t.Error("a missing model gave", c)
	}
	if c, b, _ := do(t, "POST", h.URL+"/api/cutout", ""); c != 200 || !strings.Contains(b, `"busy":true`) {
		t.Error("asking gave", c, b)
	}
	s.going.Wait()
	if _, b, _ := do(t, "GET", h.URL+"/api/cutout", ""); !strings.Contains(b, "huggingface.co") || !strings.Contains(b, `"busy":false`) || asked != 1 {
		t.Error("after it failed", b, asked)
	}

	os.MkdirAll(filepath.Dir(s.cutoutPath()), 0o755)
	if err := os.WriteFile(s.cutoutPath(), []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, b, _ := do(t, "POST", h.URL+"/api/cutout", ""); !strings.Contains(b, `"ready":true`) || !strings.Contains(b, `"busy":false`) || asked != 1 {
		t.Error("with the model", b, asked)
	}
	if c, b, head := do(t, "GET", h.URL+"/api/cutout/model", ""); c != 200 || b != "model" || head.Get("Etag") == "" {
		t.Error("the model gave", c, b, head)
	}
}
