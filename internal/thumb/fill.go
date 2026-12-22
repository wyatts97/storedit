package thumb

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"storedit/internal/meta"
)

var ours = regexp.MustCompile(`^(\d+-[0-9a-f]+(?:-e\d+)?(?:-c)?)(?:-[pfst])?\.(?:jpg|png)$`)

// Fill makes every missing grid picture in the background, so that nobody has
// to wait for one, and deletes pictures of files that are no longer there.
// It uses half the processor at most and pauses while people are waiting.
func (m *Maker) Fill(ctx context.Context, all []Source) (made int) {
	want := make(map[string]struct{}, len(all))
	for _, s := range all {
		want[s.file()] = struct{}{}
		if s.Edit > 0 { // the original's pictures stay, for going back to it
			s.Edit = 0
			want[s.file()] = struct{}{}
		}
	}
	have := map[string]struct{}{}
	folders, _ := os.ReadDir(m.Dir)
	for _, d := range folders {
		list, _ := os.ReadDir(filepath.Join(m.Dir, d.Name()))
		for _, f := range list {
			name := filepath.Join(d.Name(), f.Name())
			part := ours.FindStringSubmatch(f.Name())
			if part == nil {
				continue
			}
			if _, ok := want[filepath.Join(d.Name(), part[1]+".jpg")]; ok {
				have[name] = struct{}{}
			} else {
				os.Remove(filepath.Join(m.Dir, name))
			}
		}
	}
	todo := make(chan Source)
	var n atomic.Int64
	var wg sync.WaitGroup
	for range max(1, runtime.NumCPU()/2) {
		wg.Go(func() {
			for s := range todo {
				for m.now.Load() > 0 && ctx.Err() == nil {
					time.Sleep(50 * time.Millisecond)
				}
				if _, err := m.get(ctx, s); err != nil {
					if ctx.Err() == nil {
						log.Printf("thumbnail of %s: %v", s.Path, err)
					}
					m.mu.Lock()
					m.failed[s.file()] = true
					m.mu.Unlock()
				} else {
					n.Add(1)
				}
			}
		})
	}
	for _, s := range all {
		if ctx.Err() != nil {
			break
		}
		if _, ok := have[s.file()]; ok || s.Kind == meta.Video && m.FFmpeg == "" {
			continue
		}
		m.mu.Lock()
		skip := m.failed[s.file()]
		m.mu.Unlock()
		if !skip {
			todo <- s
		}
	}
	close(todo)
	wg.Wait()
	return int(n.Load())
}
