package server

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"storedit/internal/clip"
)

// lanes gives a server with a video that takes a while to compress, called long.mp4, and others that do not.
func lanes(t *testing.T) (api string, s *Server, id func(string) int64) {
	tool := clip.Find()
	if !tool.Ready() {
		t.Skip("ffmpeg is not installed")
	}
	h, s, _ := start(t)
	s.Clips, s.Thumbs.FFmpeg, s.Live = tool, tool.FFmpeg, true
	for name, size := range map[string]string{"long.mp4": "s=640x360:r=30:d=10", "b.mp4": "s=480x270:r=30:d=12", "c.mp4": "s=320x180:r=30:d=4"} {
		if b, err := exec.Command(tool.FFmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2="+size, "-vf", "noise=alls=8:allf=t", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "12", "-g", "30", "-pix_fmt", "yuv420p", filepath.Join(s.Root, name)).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	if err := s.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	return h.URL + "/api/", s, func(name string) (n int64) {
		t.Helper()
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE coalesce(nullif(label, ''), name) = ? AND trashed = 0`, name).Scan(&n); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return n
	}
}

const slow = `{"ids":[%d],"video":{"codec":"hevc","crf":30,"audio":"copy","processor":true,"preset":"medium"}}`

// until waits for the queue to look some way, and gives the jobs by kind and file.
func until(t *testing.T, api, what string, ok func(l map[string]map[string]any) bool) map[string]map[string]any {
	t.Helper()
	var l map[string]map[string]any
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(15 * time.Millisecond) {
		l = map[string]map[string]any{}
		for _, x := range must(t, "GET", api+"jobs", "")["jobs"].([]any) {
			j := x.(map[string]any)
			if j["error"] != nil {
				t.Fatalf("%s: a job failed: %v", what, j)
			}
			l[fmt.Sprintf("%v %v", j["kind"], j["name"])] = j
		}
		if ok(l) {
			return l
		}
	}
	t.Fatalf("never happened: %s. The queue: %v", what, l)
	return nil
}

func running(j map[string]any, over float64) bool { return j != nil && j["progress"].(float64) > over }

func halfMade(s *Server) []string {
	l, _ := filepath.Glob(filepath.Join(s.Uploads, ".partial", "job-*"))
	return l
}

func TestQuickJobsGoFirst(t *testing.T) {
	t.Parallel()
	api, s, id := lanes(t)
	work(t, s)
	long, b, c := id("long.mp4"), id("b.mp4"), id("c.mp4")
	must(t, "POST", api+"compress", fmt.Sprintf(slow, long))
	big := "compress long.mp4"
	until(t, api, "the compression starts", func(l map[string]map[string]any) bool { return running(l[big], 0.02) })

	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, long), `{"parts":[[0,3]]}`) // waits for its own video
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, b), `{"speed":1.5}`)
	l := until(t, api, "the big job is frozen", func(l map[string]map[string]any) bool {
		return running(l["edit b.mp4"], 0.01) && l[big]["held"] == "quick"
	})
	if x := l["edit long.mp4"]; x["held"] != "same" || x["progress"].(float64) >= 0 {
		t.Errorf("the edit of the video being compressed is %v", x)
	}
	// What was on its way when it froze has been told by now.
	time.Sleep(200 * time.Millisecond)
	at := -1.0
	until(t, api, "the quick job ends", func(l map[string]map[string]any) bool {
		if l[big] == nil {
			t.Fatal("the big job did not wait")
		}
		if l["edit b.mp4"] == nil {
			return true
		}
		if p := l[big]["progress"].(float64); at < 0 {
			at = p
		} else if p != at {
			t.Fatalf("the big job went on from %v to %v", at, p)
		}
		return false
	})
	if must(t, "GET", fmt.Sprintf("%sitems/%d", api, b), "")["edit"].(float64) == 0 {
		t.Error("the quick edit is not shown")
	}
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, c), `{"parts":[[1,3]]}`) // and once more
	until(t, api, "a second quick job ends", func(l map[string]map[string]any) bool {
		if l[big] == nil {
			t.Fatal("the big job did not wait")
		}
		return l["edit c.mp4"] == nil
	})
	// It goes on, however busy the computer is: what counts is that it does not stand still.
	last, moved := "", time.Now()
	for {
		q := fmt.Sprint(must(t, "GET", api+"jobs", ""))
		if strings.Contains(q, "error") {
			t.Fatalf("a job failed: %s", q)
		}
		if strings.Contains(q, "waiting:0") {
			break
		}
		if q != last {
			last, moved = q, time.Now()
		} else if time.Since(moved) > 45*time.Second {
			t.Fatalf("it stands still: %s", q)
		}
		time.Sleep(50 * time.Millisecond)
	}
	now := id("long.mp4")
	if now == long {
		t.Fatal("the compressed file did not take the place of the original")
	}
	if x := must(t, "GET", fmt.Sprintf("%sitems/%d", api, now), ""); x["edit"].(float64) == 0 || x["durationMs"].(float64) > 4500 {
		t.Errorf("the edit that waited was not made from the new file: %v", x)
	}
	if l := halfMade(s); len(l) > 0 {
		t.Errorf("left behind: %v", l)
	}
}

// A stop, a pause and a cancel find both jobs, also the frozen one.
func TestStoppingFrozenJobs(t *testing.T) {
	t.Parallel()
	api, s, id := lanes(t)
	big, quick := "compress long.mp4", "edit b.mp4"
	run := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		end := make(chan struct{})
		go func() { defer close(end); s.Work(ctx) }()
		return func() {
			t.Helper()
			cancel()
			select {
			case <-end:
			case <-time.After(10 * time.Second):
				t.Error("it did not stop")
			}
		}
	}
	frozen := func(l map[string]map[string]any) bool { return running(l[quick], 0.01) && running(l[big], 0) }
	stop := run()
	must(t, "POST", api+"compress", fmt.Sprintf(slow, id("long.mp4")))
	until(t, api, "the compression starts", func(l map[string]map[string]any) bool { return running(l[big], 0.02) })
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, id("b.mp4")), `{"speed":1.5}`)
	until(t, api, "both run", frozen)

	stop() // a restart
	if l := must(t, "GET", api+"jobs", ""); l["waiting"].(float64) != 2 {
		t.Fatalf("after a stop the queue holds %v", l)
	}
	stop = run()
	defer func() { stop() }()
	until(t, api, "the quick job goes first after a restart", func(l map[string]map[string]any) bool { return running(l[quick], 0.01) })
	if l := must(t, "GET", api+"jobs", "")["jobs"].([]any); len(l) == 2 && l[1].(map[string]any)["progress"].(float64) >= 0 {
		t.Errorf("a big job began beside a quick one: %v", l)
	}

	do(t, "PUT", api+"jobs/pause", `{"paused":true}`)
	time.Sleep(200 * time.Millisecond)
	was := must(t, "GET", api+"jobs", "")["jobs"].([]any)[0].(map[string]any)["progress"]
	time.Sleep(700 * time.Millisecond)
	if now := must(t, "GET", api+"jobs", "")["jobs"].([]any)[0].(map[string]any)["progress"]; now != was {
		t.Errorf("paused, the quick job went from %v to %v", was, now)
	}
	do(t, "PUT", api+"jobs/pause", `{"paused":false}`)
	until(t, api, "the big job has its turn", func(l map[string]map[string]any) bool { return l[quick] == nil && running(l[big], 0.02) })

	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, id("b.mp4")), `{"speed":2}`)
	until(t, api, "both run again", frozen)
	cancel := func() {
		t.Helper()
		do(t, "DELETE", api+"jobs", "")
		for end := time.Now().Add(10 * time.Second); len(halfMade(s)) > 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("cancelled, but left behind: %v", halfMade(s))
			}
		}
	}
	cancel()
	must(t, "POST", api+"compress", fmt.Sprintf(slow, id("long.mp4")))
	until(t, api, "a big job runs alone", func(l map[string]map[string]any) bool { return running(l[big], 0.02) })
	start := time.Now()
	cancel()
	t.Logf("cancelled and cleared away in %v", time.Since(start))
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, id("c.mp4")), `{"parts":[[1,3]]}`)
	idle(t, api) // it still works
}

// Edits that only copy the video go before those that encode it, and exports before compressions.
func TestOrderOfJobs(t *testing.T) {
	t.Parallel()
	api, s, id := lanes(t)
	do(t, "PUT", api+"jobs/pause", `{"paused":true}`)
	b, c, long := id("b.mp4"), id("c.mp4"), id("long.mp4")
	must(t, "POST", api+"compress", fmt.Sprintf(slow, long))
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, b), `{"speed":2}`)
	must(t, "POST", fmt.Sprintf("%sitems/%d/edits", api, c), `{"parts":[[1,3]]}`)
	var photo int64
	s.Store.R.QueryRow(`SELECT id FROM files WHERE kind = 1 LIMIT 1`).Scan(&photo)
	must(t, "POST", api+"convert", fmt.Sprintf(`{"ids":[%d,%d],"photo":{"format":"png"},"video":{"format":"h264"}}`, photo, c))
	l, err := collect(context.Background(), s.Store.R, scanJob, jobs+` ORDER BY j.id`)
	if err != nil || len(l) != 5 {
		t.Fatalf("%v %v", l, err)
	}
	got := ""
	for _, j := range l {
		got += fmt.Sprintf("%s %v %d, ", j.Kind, j.quick, j.rank())
	}
	if want := "compress false 1, edit true 1, edit true 0, convert true 1, convert false 1, "; got != want && !strings.Contains(got, "convert false 1, convert true 1") {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	do(t, "PUT", api+"jobs/pause", `{"paused":false}`)
	work(t, s)
	until(t, api, "the trim is first", func(l map[string]map[string]any) bool {
		if l["edit b.mp4"] == nil && l["edit c.mp4"] != nil {
			t.Fatal("the slow edit went first")
		}
		return l["edit c.mp4"] == nil
	})
	do(t, "DELETE", api+"jobs", "")
}
