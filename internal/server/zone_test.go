package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// shot is a small JPEG with a date taken, in the way cameras write it.
func shot(date string) []byte {
	le, b := binary.LittleEndian, []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00")
	b = le.AppendUint16(b, 0x0132)
	b = le.AppendUint16(b, 2)
	b = le.AppendUint32(b, 20)
	b = le.AppendUint32(b, 26)
	b = append(append(le.AppendUint32(b, 0), date...), 0)
	pic := photo(80, 60)
	out := append([]byte{0xff, 0xd8, 0xff, 0xe1}, byte((len(b)+2)>>8), byte(len(b)+2))
	return append(append(out, b...), pic[2:]...)
}

func TestTimeZone(t *testing.T) {
	h, s, _ := start(t)
	ctx := context.Background()
	evening := time.Date(2026, 12, 23, 1, 4, 0, 0, time.UTC) // 19:04 the day before in Chicago
	was, chicago := evening.Unix(), time.Date(2026, 12, 22, 19, 4, 0, 0, time.UTC).Unix()
	for name, b := range map[string][]byte{"screen.jpg": photo(50, 40), "moved.jpg": photo(51, 40), "camera.jpg": shot("2026:12:23 01:04:00")} {
		p := filepath.Join(s.Root, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, evening, evening)
	}
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	id := func(name string) (id int64) {
		t.Helper()
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatal(name, err)
		}
		return
	}
	taken := func(id int64) (at int64) {
		s.Store.R.QueryRow(`SELECT taken FROM files WHERE id = ?`, id).Scan(&at)
		return
	}
	screen, moved, camera := id("screen.jpg"), id("moved.jpg"), id("camera.jpg")
	if taken(screen) != was || taken(camera) != was {
		t.Fatal("before there is a time zone, it is UTC")
	}
	copied, err := s.keepBytes(ctx, photo(52, 40), "Converted", "copy.jpg", infoOf(52, 40), screen, was)
	if err != nil {
		t.Fatal(err)
	}
	fromCamera, err := s.keepBytes(ctx, photo(53, 40), "Converted", "camera copy.jpg", infoOf(53, 40), camera, was)
	if err != nil {
		t.Fatal(err)
	}
	must(t, "POST", h.URL+"/api/dates", fmt.Sprintf(`{"ids":[%d],"how":"at","value":1000000000}`, moved))

	zone := func(body string, want int) {
		t.Helper()
		if c, b, _ := do(t, "PUT", h.URL+"/api/zone", body); c != want {
			t.Fatalf("%s gave %d %s", body, c, b)
		}
		s.zoning.Lock() // until all have moved
		s.zoning.Unlock()
	}
	for _, bad := range []string{`{"zone":""}`, `{"zone":"Local"}`, `{"zone":"Mars/Base"}`, `{"zone":"../../etc/passwd"}`} {
		zone(bad, 422)
	}
	zone(`{"zone":"America/Chicago","first":true}`, 204)
	if must(t, "GET", h.URL+"/api/status", "")["zone"] != "America/Chicago" {
		t.Fatal("the page is not told")
	}
	if taken(screen) != chicago || taken(copied) != chicago {
		t.Fatalf("still on the next day: %d %d", taken(screen), taken(copied))
	}
	if taken(camera) != was || taken(fromCamera) != was {
		t.Fatal("a camera's own date moved")
	}
	if taken(moved) != 1000000000 {
		t.Fatal("a date someone set moved")
	}
	must(t, "POST", h.URL+"/api/dates", fmt.Sprintf(`{"ids":[%d],"how":"own"}`, moved))
	if taken(moved) != chicago {
		t.Fatal("its own date did not move")
	}

	// New ones, uploaded or found, and the folder they go in.
	b := photo(60, 40)
	x := must(t, "POST", h.URL+"/api/uploads", fmt.Sprintf(`{"name":"new.jpg","size":%d,"modified":%d}`, len(b), time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC).UnixMilli()))
	must(t, "PATCH", fmt.Sprintf("%s/api/uploads/%v?at=0", h.URL, x["id"]), string(b))
	var dir string
	s.Store.R.QueryRow(`SELECT dir FROM files WHERE name = 'new.jpg'`).Scan(&dir)
	if at := time.Unix(taken(id("new.jpg")), 0).UTC(); at.Format(time.DateTime) != "2026-12-31 21:00:00" || dir != "2026/12" {
		t.Fatalf("new year came early: %v in %s", at, dir)
	}
	// A new index would give what was made here the same date.
	at := time.Unix(chicago, 0).UTC()
	if !s.Store.Wall(s.Store.Moment(at)).Equal(at) {
		t.Fatal("there and back is not the same")
	}

	// The first zone stays until someone picks another. A restart goes on where it stopped.
	zone(`{"zone":"Europe/Paris","first":true}`, 204)
	if taken(screen) != chicago {
		t.Fatal("another page changed the zone by itself")
	}
	zone(`{"zone":"Europe/Paris"}`, 204)
	if taken(screen) != was+3600 || taken(camera) != was {
		t.Fatalf("Paris: %d", taken(screen))
	}
	s.Store.W.Exec(`INSERT INTO settings (name, value) VALUES ('zoned', 'Europe/Paris') ON CONFLICT DO UPDATE SET value = excluded.value`)
	s.Store.W.Exec(`UPDATE settings SET value = 'America/Chicago' WHERE name = 'zone'`)
	s.finishZone(ctx)
	s.finishZone(ctx)
	var left int
	s.Store.R.QueryRow(`SELECT count(*) FROM settings WHERE name = 'zoned'`).Scan(&left)
	if taken(screen) != chicago || taken(copied) != chicago || taken(camera) != was || left != 0 {
		t.Fatalf("after a restart: %d, %d left", taken(screen), left)
	}
}

// phoneVideo is the header of a video made at 1:04 UTC on 23 December 2026, with one tag.
func phoneVideo(tag, value string) []byte {
	be := binary.BigEndian
	box := func(kind string, l ...[]byte) []byte {
		b := bytes.Join(l, nil)
		return append(append(be.AppendUint32(nil, uint32(len(b)+8)), kind...), b...)
	}
	mvhd, tkhd := make([]byte, 100), make([]byte, 84)
	be.PutUint32(mvhd[4:], uint32(2082844800+time.Date(2026, 12, 23, 1, 4, 0, 0, time.UTC).Unix()))
	be.PutUint32(tkhd[40:], 1<<16)
	be.PutUint32(tkhd[76:], 1920<<16)
	be.PutUint32(tkhd[80:], 1080<<16)
	return append(box("ftyp", []byte("qt  ")), box("moov", box("mvhd", mvhd), box("trak", box("tkhd", tkhd)), box("meta", box("hdlr", make([]byte, 24)),
		box("keys", []byte{0, 0, 0, 0, 0, 0, 0, 1}, box("mdta", []byte(tag))), box("ilst", box("\x00\x00\x00\x01", box("data", []byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte(value))))))...)
}

func TestPhoneVideoDates(t *testing.T) {
	h, s, _ := start(t)
	ctx := context.Background()
	utc, chicago := time.Date(2026, 12, 23, 1, 4, 0, 0, time.UTC).Unix(), time.Date(2026, 12, 22, 19, 4, 0, 0, time.UTC).Unix()
	for name, b := range map[string][]byte{
		"iphone.mov": phoneVideo("com.apple.quicktime.creationdate", "2026-12-22T19:04:00-0600"), "set.mov": phoneVideo("com.apple.quicktime.creationdate", "2026-12-22T19:04:00-0600"),
		"android.mp4": phoneVideo("com.android.version", "16"), "camera.mp4": phoneVideo("com.example.other", "x"),
	} {
		if err := os.WriteFile(filepath.Join(s.Root, name), append(b, name...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	want := func(when string, l map[string]int64) {
		t.Helper()
		for name, at := range l {
			var got int64
			if err := s.Store.R.QueryRow(`SELECT coalesce(own, taken) FROM files WHERE name = ?`, name).Scan(&got); err != nil || got != at {
				t.Errorf("%s: %s is at %v, %v", when, name, time.Unix(got, 0).UTC(), err)
			}
		}
	}
	want("new", map[string]int64{"iphone.mov": chicago, "android.mp4": utc, "camera.mp4": utc})

	// A library from before this showed all of them in UTC. One was compressed since.
	if _, err := s.Store.W.Exec(`UPDATE files SET taken = ? WHERE kind = 2; UPDATE files SET own = taken, taken = 1000 WHERE name = 'set.mov';
		UPDATE files SET source = 999 WHERE name = 'iphone.mov'; INSERT INTO settings (name, value) VALUES ('phones', 'due')`, utc); err != nil {
		t.Fatal(err)
	}
	s.finishZone(ctx)
	want("corrected", map[string]int64{"iphone.mov": chicago, "set.mov": chicago, "android.mp4": utc, "camera.mp4": utc})
	var set, left int64
	s.Store.R.QueryRow(`SELECT taken, (SELECT count(*) FROM settings WHERE name = 'phones') FROM files WHERE name = 'set.mov'`).Scan(&set, &left)
	if set != 1000 || left != 0 {
		t.Fatalf("a date someone set: %d, %d left", set, left)
	}
	for _, x := range []struct {
		zone    string
		android int64
	}{{"America/Chicago", chicago}, {"Europe/Paris", utc + 3600}, {"UTC", utc}, {"America/Chicago", chicago}} {
		if c, b, _ := do(t, "PUT", h.URL+"/api/zone", `{"zone":"`+x.zone+`"}`); c != 204 {
			t.Fatal(c, b)
		}
		s.zoning.Lock() // until all have moved
		s.zoning.Unlock()
		want(x.zone, map[string]int64{"iphone.mov": chicago, "set.mov": chicago, "android.mp4": x.android, "camera.mp4": utc})
	}
	b := append(phoneVideo("com.android.version", "16"), "new"...)
	x := must(t, "POST", h.URL+"/api/uploads", fmt.Sprintf(`{"name":"new.mp4","size":%d,"modified":%d}`, len(b), time.Now().UnixMilli()))
	must(t, "PATCH", fmt.Sprintf("%s/api/uploads/%v?at=0", h.URL, x["id"]), string(b))
	want("uploaded", map[string]int64{"new.mp4": chicago})
}
