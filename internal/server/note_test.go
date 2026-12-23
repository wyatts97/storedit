package server

import (
	"strings"
	"testing"
)

func TestDescriptions(t *testing.T) {
	h, s, _ := start(t)
	api := h.URL + "/api/"
	if n := must(t, "PUT", api+"items/1/note", `{"note":"  Åsa at 100%\r\nby the_lake\u0007 "}`)["note"]; n != "Åsa at 100%\nby the_lake" {
		t.Fatalf("kept as %q", n)
	}
	if n := must(t, "GET", api+"items/1", "")["note"]; n != "Åsa at 100%\nby the_lake" {
		t.Fatalf("read back %q", n)
	}
	find := func(q string) string {
		t.Helper()
		_, b, _ := do(t, "GET", api+"search?q="+q, "")
		return strings.TrimSpace(b)
	}
	for q, want := range map[string]string{"%C3%A5sa": "[1]", "100%25": "[1]", "THE_LAKE": "[1]", "thexlake": "[]", "asa": "[]"} {
		if got := find(q); got != want {
			t.Errorf("searching %s gave %s", q, got)
		}
	}
	if c, _, _ := do(t, "PUT", api+"items/1/note", `{"note":"`+strings.Repeat("é", longest+1)+`"}`); c != 422 {
		t.Errorf("one that is too long gave %d", c)
	}
	if c, _, _ := do(t, "PUT", api+"items/99/note", `{"note":"x"}`); c != 404 {
		t.Errorf("a file that is not there gave %d", c)
	}

	// A copy that takes the file's place gets the description, unless it has its own.
	copied := must(t, "POST", api+"items/1/copy", `{"turn":1}`)["file"]
	if n := must(t, "GET", api+"items/2", "")["note"]; copied != float64(2) || n != "" {
		t.Fatalf("the copy is %v, described as %q", copied, n)
	}
	must(t, "POST", api+"duplicates/keep", `{"keep":2,"drop":[1]}`)
	if n := must(t, "GET", api+"items/2", "")["note"]; n != "Åsa at 100%\nby the_lake" {
		t.Errorf("the one that was kept is described as %q", n)
	}
	must(t, "PUT", api+"items/2/note", `{"note":"Mine"}`)
	if err := s.Rescan(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := must(t, "GET", api+"items/2", "")["note"]; n != "Mine" {
		t.Errorf("after a scan it is %q", n)
	}
}

// Only whoever has a locked file finds it by its description.
func TestDescriptionsOfLockedFiles(t *testing.T) {
	h, _, _ := start(t)
	api := h.URL + "/api/"
	must(t, "PUT", api+"items/1/note", `{"note":"a surprise"}`)
	must(t, "PUT", api+"locked/pin", `{"pin":"0000"}`)
	must(t, "POST", api+"locked/open", `{"pin":"0000"}`)
	must(t, "POST", api+"locked/add", `{"ids":[1]}`)
	for at, want := range map[string]string{"search?q=surprise": "[]", "locked/search?q=surprise": "[1]"} {
		if _, b, _ := do(t, "GET", api+at, ""); strings.TrimSpace(b) != want {
			t.Errorf("%s gave %s", at, b)
		}
	}
	if n := must(t, "GET", api+"items/1", "")["note"]; n != "a surprise" {
		t.Errorf("its owner reads %q", n)
	}
	do(t, "DELETE", api+"locked/open", "")
	if c, b, _ := do(t, "PUT", api+"items/1/note", `{"note":"x"}`); c != 404 {
		t.Errorf("closed, it gave %d %s", c, b)
	}
}
