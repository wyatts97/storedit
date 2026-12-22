package server

import (
	"fmt"
	"strings"
	"testing"
)

// An address can lead to an album that was deleted since. That is not the same as an empty one.
func TestDeletedAlbum(t *testing.T) {
	h, _, _ := start(t)
	api := h.URL + "/api/"
	for _, kind := range []string{"albums", "tags"} {
		id := must(t, "POST", api+kind, `{"name":"Beach","ids":[]}`)["id"]
		at := fmt.Sprintf("%s%s/%v", api, kind, id)
		if c, b, _ := do(t, "GET", at+"/files", ""); c != 200 || strings.TrimSpace(b) != "[]" {
			t.Errorf("empty %s: %d %s", kind, c, b)
		}
		must(t, "DELETE", at, "")
		if c, _, _ := do(t, "GET", at+"/files", ""); c != 404 {
			t.Errorf("deleted %s: %d", kind, c)
		}
	}
}
