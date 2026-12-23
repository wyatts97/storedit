package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// backUp runs one and gives how it went, by disk and cloud.
func backUp(t *testing.T, api string) map[string]mirrorLast {
	t.Helper()
	must(t, "POST", api+"mirror", "")
	for range 500 {
		var out struct {
			Now  any
			Last map[string]mirrorLast
		}
		_, b, _ := do(t, "GET", api+"mirror", "")
		if err := json.Unmarshal([]byte(b), &out); err != nil {
			t.Fatal(err)
		}
		if out.Now == nil {
			return out.Last
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the backup did not end")
	return nil
}

func filesIn(t *testing.T, dir string) (l []string) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			l = append(l, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(l)
	return l
}

func TestLibraryBackup(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	if c, b, _ := do(t, "POST", api+"mirror", ""); c != 422 || !strings.Contains(b, "Choose a disk or a cloud") {
		t.Fatalf("without a place for it: %d %s", c, b)
	}
	if c, _, _ := do(t, "PUT", api+"mirror", `{"disk":true}`); c != 422 {
		t.Fatalf("a disk that is not there gave %d", c)
	}
	s.Backup = t.TempDir()
	day := "database/storedit-" + strings.ToLower(time.Now().UTC().Weekday().String()) + ".db"

	// An upload, a locked file and what can be made again.
	must(t, "POST", api+"items/1/copy", `{"turn":1}`)
	must(t, "POST", api+"items/1/copy", `{"turn":2}`)
	must(t, "PUT", api+"locked/pin", `{"pin":"0000"}`)
	must(t, "POST", api+"locked/add", `{"ids":[3]}`)
	s.settle(t.Context())
	i, err := s.findItem(t.Context(), 3)
	if err != nil || !strings.HasPrefix(s.path(i), s.lockedRoot()) {
		t.Fatal("the file is not locked")
	}
	up, _ := s.findItem(t.Context(), 2)
	for p, b := range map[string]string{".edited/2-5.mp4": "video", ".edited/3-6.mp4": "locked video", ".partial/x": "half", ".shared/y.mp4": "light", ".studio/z.mp4": "stand-in"} {
		p = filepath.Join(s.Uploads, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(b), 0o644)
	}
	os.WriteFile(filepath.Join(s.Root, "notes.txt"), []byte("also mine"), 0o644)

	must(t, "PUT", api+"mirror", `{"disk":true,"locked":false}`)
	free := []string{".storedit-backup", day, "media/100% sun_set.jpg", "media/notes.txt", "uploads/.edited/2-5.mp4", "uploads/" + up.Dir + "/" + up.disk}
	r := backUp(t, api)["disk"]
	if got := filesIn(t, s.Backup); !slices.Equal(got, free) {
		t.Fatalf("without locked files it has %v", got)
	}
	if r.Copied != 5 || r.Files != 5 || r.Failed != 0 || r.Error != "" || r.Good == 0 {
		t.Errorf("%+v", r)
	}
	must(t, "PUT", api+"mirror", `{"locked":true}`)
	backUp(t, api)
	if got := filesIn(t, s.Backup); len(got) != len(free)+2 || !slices.Contains(got, "uploads/.edited/3-6.mp4") || !slices.Contains(got, "uploads/.locked/"+i.Dir+"/"+i.disk) {
		t.Errorf("with them it has %v", got)
	}

	// Nothing changed, so nothing is copied. A deleted file stays in the backup.
	os.Remove(filepath.Join(s.Root, "notes.txt"))
	if r := backUp(t, api)["disk"]; r.Copied != 0 || r.Failed != 0 {
		t.Errorf("again: %+v", r)
	}
	if !there(filepath.Join(s.Backup, "media", "notes.txt")) {
		t.Error("the backup lost a file")
	}

	// A media folder that went away is said, and so is another disk in the place of this one.
	root := s.Root
	s.Root = t.TempDir()
	if r := backUp(t, api)["disk"]; r.Failed != 1 || !strings.Contains(r.Failures[0], "media folder is empty") || r.Good == r.At && r.At > time.Now().Unix() {
		t.Errorf("without the media folder: %+v", r)
	}
	s.Root = root
	s.Backup = t.TempDir()
	if r := backUp(t, api)["disk"]; !strings.Contains(r.Error, "not connected") || len(filesIn(t, s.Backup)) != 0 {
		t.Errorf("on another disk: %+v", r)
	}
	if b := must(t, "GET", api+"mirror", ""); b["away"] != true || b["folder"] != true {
		t.Errorf("%v", b)
	}
}

func TestLibraryBackupToACloud(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	names := make(chan string, 100)
	c := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { // that it is signed right is tested in package mirror
		if r.Method == "PUT" {
			names <- r.URL.Path
			return
		}
		fmt.Fprint(w, `<ListBucketResult></ListBucketResult>`)
	}))
	defer c.Close()
	b := must(t, "PUT", api+"mirror/cloud", `{"endpoint":"`+c.URL+`/","bucket":"pics","key":"id","secret":"made up"}`)
	if got, _ := json.Marshal(b); strings.Contains(string(got), "made up") || b["cloud"].(map[string]any)["region"] != "us-east-1" {
		t.Fatalf("the page got %s", got)
	}
	if r := backUp(t, api)["cloud"]; r.Copied != 2 || r.Failed != 0 || r.Error != "" {
		t.Errorf("%+v", r)
	}
	close(names)
	var l []string
	for n := range names {
		l = append(l, n)
	}
	if len(l) != 3 || l[0] != "/pics/storedit/.storedit-backup" || l[2] != "/pics/storedit/media/100% sun_set.jpg" {
		t.Errorf("it got %q", l)
	}

	// The secret is kept, only not in the database, and stays if the key does.
	kept, err := os.ReadFile(s.mirrorFile())
	if err != nil || !strings.Contains(string(kept), "made up") {
		t.Fatal(err)
	}
	c.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `<ListBucketResult></ListBucketResult>`)
		}
	})
	must(t, "PUT", api+"mirror/cloud", `{"endpoint":"`+c.URL+`","bucket":"other","key":"id","secret":""}`)
	if c, _, _ := do(t, "PUT", api+"mirror/cloud", `{"endpoint":"`+c.URL+`","bucket":"other","key":"another","secret":""}`); c != 422 {
		t.Errorf("another key without a secret gave %d", c)
	}
	s.mirror = mirroring{} // as after a restart
	if x := must(t, "GET", api+"mirror", "")["cloud"].(map[string]any); x["bucket"] != "other" || x["key"] != "id" || x["secret"] != nil {
		t.Errorf("after a restart: %v", x)
	}
	if x := must(t, "DELETE", api+"mirror/cloud", ""); x["cloud"] != nil {
		t.Errorf("%v", x)
	}
}

func TestWhenTheNextBackupIs(t *testing.T) {
	at, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	day := func(d, h, m int) time.Time { return time.Date(2026, 5, d, h, m, 0, 0, at) }
	for _, x := range []struct {
		every             string
		began, now, wants time.Time
	}{
		{"day", time.Time{}, day(4, 20, 0), day(5, 3, 0)},
		{"day", time.Time{}, day(4, 1, 0), day(4, 3, 0)},
		{"day", day(4, 3, 0), day(4, 3, 20), day(5, 3, 0)},
		{"day", day(4, 21, 0), day(4, 21, 5), day(6, 3, 0)},
		{"day", day(1, 3, 0), day(4, 12, 0), day(4, 12, 5)}, // the server was off
		{"week", day(4, 3, 0), day(4, 4, 0), day(11, 3, 0)},
	} {
		began := int64(0)
		if !x.began.IsZero() {
			began = x.began.Unix()
		}
		if got := nextMirror(x.every, began, x.now, at); !got.Equal(x.wants) {
			t.Errorf("every %s, last %v, now %v: %v", x.every, x.began, x.now, got)
		}
	}

	// It is only planned once someone chose a time and a place.
	h, s, _ := start(t)
	api := h.URL + "/api/"
	s.Backup = t.TempDir()
	if b := must(t, "PUT", api+"mirror", `{"every":"day"}`); b["next"] != float64(0) {
		t.Errorf("planned without a place: %v", b)
	}
	if b := must(t, "PUT", api+"mirror", `{"disk":true}`); b["next"].(float64) < float64(time.Now().Unix()) {
		t.Errorf("not planned: %v", b)
	}
	if b := must(t, "PUT", api+"mirror", `{"every":""}`); b["next"] != float64(0) || s.mirror.timer != nil {
		t.Errorf("still planned: %v", b)
	}
	if c, _, _ := do(t, "PUT", api+"mirror", `{"every":"hour"}`); c != 422 {
		t.Errorf("every hour gave %d", c)
	}
}
