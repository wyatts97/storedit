package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSearchTakesWordsAndDates(t *testing.T) {
	h, s, pic := start(t)
	at := func(y, m, d int) int64 { return time.Date(y, time.Month(m), d, 23, 30, 0, 0, time.UTC).Unix() }
	add := func(n byte, dir, name string, taken int64) int64 {
		id := put(t, s, dir, name, append(pic, n))
		if _, err := s.Store.W.Exec(`UPDATE files SET taken = ? WHERE id = ?`, taken, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := add(1, "Drone/2021", "hill top.jpg", at(2021, 3, 12))
	b := add(2, "Drone/2019", "hill.jpg", at(2019, 3, 31))
	c := add(3, "Phone", "march 12.jpg", at(2020, 7, 1))
	if _, err := s.Store.W.Exec(`UPDATE files SET taken = ? WHERE id = 1`, at(2000, 1, 1)); err != nil {
		t.Fatal(err)
	}
	do(t, "POST", h.URL+"/api/tags", fmt.Sprintf(`{"name":"Holiday","ids":[%d]}`, a))
	for q, want := range map[string][]int64{
		"2021 drone": {a}, "drone hill": {a, b}, "hill holiday": {a}, "hill phone": {}, "top hill": {a}, `"top hill"`: {}, `"hill top" drone`: {a}, `"hill to`: {a},
		"2021": {a}, "2020": {c}, "march 2021": {a}, "Mar 2021 drone": {a}, "2021 march": {a}, "12 march 2021": {a}, "march 12, 2021": {a}, "march 12": {c, a},
		"march": {c, a, b}, "mar": {c}, "may": {}, "2021-03": {a}, "2021-03-12": {a}, "2021-03-13": {}, "2021-13": {}, "31 march 2019": {b}, "1 april 2019": {}, "31 february": {},
		"hill 12 march 2021": {a}, "march 2020": {}, "a b c d e f g h i j k": {},
	} {
		text := strings.ReplaceAll(fmt.Sprint(want), " ", ",")
		if _, got, _ := do(t, "GET", h.URL+"/api/search?q="+url.QueryEscape(q), ""); strings.TrimSpace(got) != text {
			t.Errorf("%q gave %s, not %s", q, strings.TrimSpace(got), text)
		}
	}
}

func TestAlbumsHaveTheirNewestFileAsCover(t *testing.T) {
	h, s, pic := start(t)
	old, late := put(t, s, "", "old.jpg", append(pic, 1)), put(t, s, "", "late.jpg", append(pic, 2))
	for id, taken := range map[int64]int64{old: 1000, late: 2000} {
		if _, err := s.Store.W.Exec(`UPDATE files SET taken = ? WHERE id = ?`, taken, id); err != nil {
			t.Fatal(err)
		}
	}
	do(t, "POST", h.URL+"/api/albums", fmt.Sprintf(`{"name":"Full","ids":[%d,%d]}`, late, old))
	do(t, "POST", h.URL+"/api/albums", `{"name":"Empty","ids":[]}`)
	covers := func() string {
		_, b, _ := do(t, "GET", h.URL+"/api/albums", "")
		var l []group
		if err := json.Unmarshal([]byte(b), &l); err != nil || len(l) != 2 || l[0].Name != "Empty" {
			t.Fatalf("albums: %s", b)
		}
		return fmt.Sprint(l[0].Cover, l[0].Count, l[1].Cover, l[1].Count)
	}
	if got, want := covers(), fmt.Sprint(0, 0, late, 2); got != want {
		t.Errorf("covers and counts are %s, not %s", got, want)
	}
	do(t, "POST", h.URL+"/api/trash", fmt.Sprintf(`{"ids":[%d]}`, late))
	if got, want := covers(), fmt.Sprint(0, 0, old, 1); got != want {
		t.Errorf("with the newest in the trash they are %s, not %s", got, want)
	}
}
