package server

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"storedit/internal/cutout"
)

// Browsers remove the background of a photo in a design themselves, with a model
// that the server downloads when someone first asks for it. Like other working
// files, it goes when no one has used it for a month.

type fetching struct {
	sync.Mutex
	busy  bool
	bytes int64
	err   string
}

func (s *Server) cutoutPath() string { return filepath.Join(s.Uploads, ".studio", "cutout-1.onnx") }

// cutout tells whether the model is here and how far its download is. A POST starts that.
func (s *Server) cutout(w http.ResponseWriter, r *http.Request) {
	c := &s.cutouts
	c.Lock()
	defer c.Unlock()
	ready := there(s.cutoutPath())
	if r.Method == http.MethodPost && !ready && !c.busy {
		c.busy, c.bytes, c.err = true, 0, ""
		s.going.Go(s.fetchCutout)
	}
	reply(w, map[string]any{"ready": ready, "busy": c.busy, "bytes": c.bytes, "size": cutout.Model.Size, "error": c.err})
}

func (s *Server) fetchCutout() {
	c, tmp := &s.cutouts, s.partial("cutout-1")
	err := os.MkdirAll(filepath.Dir(tmp), 0o755)
	if err == nil {
		err = cutout.Fetch(s.life(), cutout.Model, tmp, func(n int64) { c.Lock(); c.bytes = n; c.Unlock() })
	}
	if err == nil {
		err = place(tmp, s.cutoutPath())
	}
	c.Lock()
	defer c.Unlock()
	c.busy = false
	if err != nil {
		log.Printf("the model for removing backgrounds: %v", err)
		c.err = "The model could not be downloaded. The server needs to reach huggingface.co for that, once."
	}
}

func (s *Server) cutoutModel(w http.ResponseWriter, r *http.Request) {
	p := s.cutoutPath()
	os.Chtimes(p, time.Time{}, time.Now()) // still in use, so tidyStudio keeps it
	s.send(w, r, p, "", "application/octet-stream")
}
