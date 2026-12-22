package thumb

import (
	"image"
	"image/color"
	"runtime/debug"
	"sync"
)

// A JPEG or HEIC is made smaller while it is read, but a PNG, WebP or GIF has to be in
// memory whole. room keeps a few large ones from filling it together.
type room struct {
	mu   sync.Mutex
	free sync.Cond
	size int64
	used int64
}

func newRoom(size int64) *room {
	r := &room{size: size}
	r.free.L = &r.mu
	return r
}

// take waits until n bytes fit. Something larger than the room gets it to itself.
func (r *room) take(n int64) (leave func()) {
	n = min(n, r.size)
	r.mu.Lock()
	for r.used+n > r.size {
		r.free.Wait()
	}
	r.used += n
	r.mu.Unlock()
	return func() {
		if n >= large { // or the memory stays taken long after
			debug.FreeOSMemory()
		}
		r.mu.Lock()
		r.used -= n
		r.mu.Unlock()
		r.free.Broadcast()
	}
}

const large = 64 << 20

var unpacked = newRoom(400 << 20)

// needs is the memory a picture takes once it is read.
func needs(c image.Config) int64 {
	n := int64(c.Width) * int64(c.Height)
	switch c.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model:
		return 8 * n
	}
	return 4 * n
}
