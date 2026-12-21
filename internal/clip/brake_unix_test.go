//go:build unix

package clip

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// A script stands in for ffmpeg, so this needs none. Two tools with a brake each
// are frozen apart, and one that is frozen can be stopped.
func TestBrakesApart(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ffmpeg")
	os.WriteFile(p, []byte("#!/bin/sh\ni=0\nwhile [ $i -lt 2000 ]; do i=$((i+1)); echo out_time_us=$i; sleep 0.01; done\n"), 0o755)
	type run struct {
		Tool
		at  atomic.Int64
		end chan error
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	begin := func() *run {
		r := &run{Tool: Tool{FFmpeg: p, Brake: &Brake{}}, end: make(chan error, 1)}
		go func() { r.end <- r.run(ctx, nil, 1, func(v float64) { r.at.Store(int64(v*1e6 + 0.5)) }) }()
		return r
	}
	moves := func(r *run) bool {
		time.Sleep(150 * time.Millisecond) // for what was said just before
		was := r.at.Load()
		time.Sleep(300 * time.Millisecond)
		return r.at.Load() != was
	}
	big, quick := begin(), begin()
	big.Brake.Set(true)
	if moves(big) || !moves(quick) {
		t.Error("only the big one should have stopped")
	}
	big.Brake.Set(false)
	if !moves(big) {
		t.Error("it did not go on")
	}
	big.Brake.Set(true)
	stop()
	for _, r := range []*run{big, quick} {
		select {
		case err := <-r.end:
			if err != context.Canceled {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("it could not be stopped while frozen")
		}
	}
}
