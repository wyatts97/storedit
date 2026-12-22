package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDateInName(t *testing.T) {
	for name, want := range map[string]string{
		"IMG-20240512-WA0003.jpg":                          "2024-05-12",
		"WhatsApp Image 2024-05-12 at 14.30.15.jpeg":       "2024-05-12 14:30:15",
		"WhatsApp Image 2024-05-12 at 2.30.15 PM (1).jpeg": "2024-05-12 14:30:15",
		"Screenshot 2024-05-12 at 12.00.01\u202fAM.png":    "2024-05-12 00:00:01",
		"Screenshot_20240512-143015_Chrome.jpg":            "2024-05-12 14:30:15",
		"Screenshot_2024-05-12-14-30-15-123_com.app.jpg":   "2024-05-12 14:30:15",
		"PXL_20240512_143015123.jpg":                       "2024-05-12 14:30:15",
		"20240512143015.jpg":                               "2024-05-12 14:30:15",
		"VID_20240512_143015.mp4":                          "2024-05-12 14:30:15",
		"signal-2024-05-12-143015.jpg":                     "2024-05-12 14:30:15",
		"2024.05.12 birthday.jpg":                          "2024-05-12",
		"Scan 1999-12-31.jpg":                              "1999-12-31",
		"20240512_1.jpg":                                   "2024-05-12",
		"2024-05-12 256060.jpg":                            "2024-05-12",
		"photo 20240231.jpg":                               "",
		"IMG_1234.jpg":                                     "",
		"120240512.jpg":                                    "",
		"202405123.jpg":                                    "",
		"2024-0512.jpg":                                    "",
		"29990101.jpg":                                     "",
		"received_1202405121234567.jpeg":                   "",
		"":                                                 "",
	} {
		at, clock, ok := dateIn(name)
		got := ""
		if ok {
			got = at.Format(map[bool]string{false: time.DateOnly, true: time.DateTime}[clock])
		}
		if got != want {
			t.Errorf("%q: %q, not %q", name, got, want)
		}
	}
}

func TestDates(t *testing.T) {
	h, s, pic := start(t)
	ctx := context.Background()
	a, b := put(t, s, "", "IMG-20240512-WA0003.jpg", pic), put(t, s, "", "scan.jpg", pic)
	set := func(how string, value int64, ids ...int64) map[string]any {
		t.Helper()
		return must(t, "POST", h.URL+"/api/dates", fmt.Sprintf(`{"ids":%s,"how":%q,"value":%d}`, pack(ids), how, value))
	}
	taken := func(id int64) (at int64) {
		t.Helper()
		if err := s.Store.R.QueryRow(`SELECT taken FROM files WHERE id = ?`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return
	}
	at := func(text string) int64 {
		x, err := time.Parse(time.DateTime, text)
		if err != nil {
			t.Fatal(err)
		}
		return x.Unix()
	}
	was, wasB := taken(a), taken(b)

	first := set("name", 0, a, b)
	if first["changed"].(float64) != 1 || first["missed"].(float64) != 1 || taken(a) != at("2024-05-12 12:00:00") || taken(b) != wasB {
		t.Fatalf("from names: %v, %d", first, taken(a))
	}
	if set("name", 0, a)["changed"].(float64) != 0 {
		t.Fatal("changed though it was right")
	}
	set("at", at("1935-02-03 04:05:06"), b)
	set("day", at("1960-06-07 00:00:00"), a, b)
	if taken(a) != at("1960-06-07 12:00:00") || taken(b) != at("1960-06-07 04:05:06") {
		t.Fatalf("one day: %d, %d", taken(a), taken(b))
	}
	last := set("by", -3600, a, b)
	if taken(a) != at("1960-06-07 11:00:00") || taken(b) != at("1960-06-07 03:05:06") {
		t.Fatal("moved wrong")
	}
	if i := must(t, "GET", fmt.Sprintf("%s/api/items/%d", h.URL, a), ""); i["dated"] != true || int64(i["taken"].(float64)) != taken(a) {
		t.Fatalf("item: %v", i)
	}

	// A scan reads the file again, but the date someone set stays.
	p := filepath.Join(s.Root, "scan.jpg")
	touched := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(p, touched, touched)
	if err := s.Rescan(ctx); err != nil {
		t.Fatal(err)
	}
	if taken(b) != at("1960-06-07 03:05:06") {
		t.Fatalf("the scan put it at %d", taken(b))
	}
	back, _ := json.Marshal(last["before"])
	if c, body, _ := do(t, "PUT", h.URL+"/api/dates", `{"before":`+string(back)+`}`); c != 204 || taken(a) != at("1960-06-07 12:00:00") {
		t.Fatalf("undo: %d %s", c, body)
	}
	if n := set("own", 0, a, b)["changed"].(float64); n != 2 || taken(a) != was || taken(b) == at("1960-06-07 04:05:06") {
		t.Fatalf("back to their own: %v, %d %d", n, taken(a), taken(b))
	}
	if i := must(t, "GET", fmt.Sprintf("%s/api/items/%d", h.URL, a), ""); i["dated"] != false {
		t.Fatal("still counts as set")
	}
	if err := s.Rescan(ctx); err != nil || taken(a) != was {
		t.Fatalf("a scan after that: %v, %d", err, taken(a))
	}
	for _, bad := range []string{`"at","value":-9999999999`, `"by","value":99999999999`, `"by","value":9223372036854775807`, `"other"`} {
		if c, _, _ := do(t, "POST", h.URL+"/api/dates", fmt.Sprintf(`{"ids":[%d],"how":%s}`, a, bad)); c != 422 || taken(a) != was {
			t.Errorf("%s gave %d", bad, c)
		}
	}
}
