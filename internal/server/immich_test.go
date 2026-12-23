package server

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeAsset struct {
	immichAsset
	body []byte
}

// fakeImmich answers as Immich's API does, two assets to a page.
func fakeImmich(t *testing.T, mu *sync.Mutex, assets *[]fakeAsset, albums, tags map[string][]string) *httptest.Server {
	t.Helper()
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "secret" {
			http.Error(w, `{"message":"Invalid API key"}`, http.StatusUnauthorized)
			return
		}
		mu.Lock()
		all := slices.Clone(*assets)
		mu.Unlock()
		if id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/api/assets/"), "/original"); ok && r.Method == "GET" {
			for _, a := range all {
				if a.ID == id {
					w.Write(a.body)
					return
				}
			}
			http.NotFound(w, r)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/server/version":
			w.Write([]byte(`{"major":2,"minor":4,"patch":1}`))
		case "GET /api/users/me":
			w.Write([]byte(`{"id":"u1"}`))
		case "GET /api/albums":
			w.Write([]byte(`[{"id":"al1","albumName":"Summer"},{"id":"al2","albumName":"Shared   trip"},{"id":"al3","albumName":"Empty"}]`))
		case "GET /api/tags":
			w.Write([]byte(`[{"id":"t0","name":"Travel","value":"Travel","parentId":null},{"id":"t1","name":"Spain","value":"Travel/Spain","parentId":"t0"}]`))
		case "POST /api/search/metadata":
			var in struct {
				Page        int
				Visibility  string
				AlbumIDs    []string `json:"albumIds"`
				TagIDs      []string `json:"tagIds"`
				WithDeleted bool
			}
			json.NewDecoder(r.Body).Decode(&in)
			var l []immichAsset
			for _, a := range all {
				switch {
				case len(in.AlbumIDs) > 0:
					if !slices.Contains(albums[in.AlbumIDs[0]], a.ID) {
						continue
					}
				case len(in.TagIDs) > 0:
					if !slices.Contains(tags[in.TagIDs[0]], a.ID) {
						continue
					}
				default:
					vis := a.Visibility
					if vis == "" {
						vis = "timeline"
					}
					if vis != in.Visibility || a.IsTrashed && !in.WithDeleted {
						continue
					}
				}
				l = append(l, a.immichAsset)
			}
			p := max(1, in.Page)
			end := min(len(l), p*2)
			var next *string
			if end < len(l) {
				n := strconv.Itoa(p + 1)
				next = &n
			}
			items := l[min(len(l), (p-1)*2):end]
			json.NewEncoder(w).Encode(map[string]any{"assets": map[string]any{"items": items, "nextPage": next, "count": len(items)}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.Close)
	return h
}

func asset(id, name, taken string, body []byte) fakeAsset {
	a := fakeAsset{immichAsset{ID: id, Type: "IMAGE", OriginalFileName: name, OriginalPath: "/data/upload/u1/aa/bb/" + id + extOf(name),
		FileCreatedAt: "2020-01-01T00:00:00.000Z"}, body}
	n := int64(len(body))
	sum := sha1.Sum(body)
	a.Checksum = base64.StdEncoding.EncodeToString(sum[:])
	a.ExifInfo = &immichExif{FileSizeInByte: &n, DateTimeOriginal: &taken}
	return a
}

func extOf(name string) string { return name[strings.LastIndex(name, "."):] }

func TestImportFromImmich(t *testing.T) {
	h, s, original := start(t) // the library has one photo already
	var mu sync.Mutex
	a1, a2, a3 := asset("A1", "Beach.JPG", "2023-07-04T10:00:00.000Z", photo(30, 20)), asset("A2", "IMG_0002.jpg", "2023-07-05T10:00:00.000Z", photo(31, 20)), asset("A3", "old.jpg", "2022-01-02T10:00:00.000Z", photo(32, 20))
	a4, v4 := asset("A4", "IMG_0004.jpg", "2023-08-01T10:00:00.000Z", photo(33, 20)), asset("V4", "IMG_0004.MOV", "2023-08-01T10:00:00.000Z", []byte("not really a video"))
	a5, a6, a7 := asset("A5", "copy of mine.jpg", "2021-01-01T00:00:00.000Z", original), asset("A6", "LAYERS.psd", "2023-01-01T00:00:00.000Z", []byte("layers")), asset("A7", "broken.jpg", "2023-01-01T00:00:00.000Z", photo(34, 20))
	a1.IsFavorite, a2.Visibility, a3.IsTrashed, v4.Visibility, v4.Type = true, "archive", true, "hidden", "VIDEO"
	live := "V4"
	a4.LivePhotoVideoID = &live
	a7.Checksum = base64.StdEncoding.EncodeToString(make([]byte, 20))
	sea, mine, layers := " The sea\r\nat noon ", "From Immich", "Not copied"
	a1.ExifInfo.Description, a5.ExifInfo.Description, a6.ExifInfo.Description = &sea, &mine, &layers
	assets := []fakeAsset{a1, a2, a3, a4, v4, a5, a6, a7}
	albums := map[string][]string{"al1": {"A1", "A5"}, "al2": {"A1"}}
	tags := map[string][]string{"t0": {"A1", "A2", "A6"}, "t1": {"A1", "A6"}}
	im := fakeImmich(t, &mu, &assets, albums, tags)

	run := func() importResult {
		t.Helper()
		if c, b, _ := do(t, "POST", h.URL+"/api/import/immich", `{"url":"`+im.URL+`/","key":"secret"}`); c != 202 {
			t.Fatalf("import gave %d: %s", c, b)
		}
		for range 300 {
			var st importStatus
			_, b, _ := do(t, "GET", h.URL+"/api/import/immich", "")
			json.Unmarshal([]byte(b), &st)
			if !st.Running {
				if st.Error != "" || st.Result == nil {
					t.Fatalf("import failed: %s", b)
				}
				return *st.Result
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the import did not finish")
		return importResult{}
	}
	summary := func(r importResult) string {
		return fmt.Sprintf("listed %d copied %d already %d before %d albums %d/%d tags %d/%d favourites %d trashed %d archived %d live %d skipped %v failed %d",
			r.Listed, r.Copied, r.Already, r.Before, r.Albums, r.InAlbums, r.Tags, r.Tagged, r.Favourites, r.Trashed, r.Archived, r.LiveParts, r.Skipped, len(r.Failed))
	}
	must(t, "PUT", h.URL+"/api/items/1/note", `{"note":"My own"}`)
	r := run()
	if got, want := summary(r), "listed 7 copied 4 already 1 before 0 albums 2/3 tags 3/3 favourites 1 trashed 1 archived 1 live 1 skipped [LAYERS.psd] failed 1"; got != want {
		t.Fatalf("first import:\n got %s\nwant %s\n%v", got, want, r.Failed)
	}
	if r.Version != "2.4.1" || !strings.Contains(r.Failed[0], "broken.jpg") {
		t.Errorf("version %q, failed %v", r.Version, r.Failed)
	}

	// The copies are filed by the date taken, under their names from the phone.
	for _, p := range []string{"2023/07/Beach.JPG", "2023/07/IMG_0002.jpg", "2022/01/old.jpg", "2023/08/IMG_0004.jpg", "2023/08/IMG_0004.MOV"} {
		if _, err := os.Stat(filepath.Join(s.Uploads, importFolder, filepath.FromSlash(p))); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if l, _ := filepath.Glob(filepath.Join(s.Uploads, ".partial", "*")); len(l) != 0 {
		t.Errorf("left behind: %v", l)
	}
	id := func(dir, name string) string {
		var n int64
		if err := s.Store.R.QueryRow(`SELECT id FROM files WHERE dir = ? AND name = ?`, dir, name).Scan(&n); err != nil {
			t.Fatalf("%s/%s: %v", dir, name, err)
		}
		return strconv.FormatInt(n, 10)
	}
	beach := id(importFolder+"/2023/07", "Beach.JPG")
	_, lib, _ := do(t, "GET", h.URL+"/api/library", "")
	var l Library
	json.Unmarshal([]byte(lib), &l)
	if len(l.ID) != 4 { // mine, Beach, IMG_0002, IMG_0004: not the trashed one or the moving part
		t.Errorf("library %v", l.ID)
	}
	if it := must(t, "GET", h.URL+"/api/items/"+beach, ""); it["note"] != "The sea\nat noon" || r.Described != 1 {
		t.Errorf("Beach is described as %q, %d in all", it["note"], r.Described)
	}
	if n := must(t, "GET", h.URL+"/api/items/1", "")["note"]; n != "My own" {
		t.Errorf("the import changed a description to %q", n)
	}
	if it := must(t, "GET", h.URL+"/api/items/"+beach, ""); it["taken"] != float64(time.Date(2023, 7, 4, 10, 0, 0, 0, time.UTC).Unix()) {
		t.Errorf("Beach was taken %v", it["taken"])
	}
	_, b, _ := do(t, "GET", h.URL+"/api/albums", "")
	if !strings.Contains(b, `"name":"Shared trip","count":1`) || !strings.Contains(b, `"name":"Summer","count":2`) || strings.Contains(b, "Empty") {
		t.Errorf("albums: %s", b)
	}
	var groups []group
	json.Unmarshal([]byte(b), &groups)
	for _, g := range groups {
		if _, f, _ := do(t, "GET", h.URL+"/api/albums/"+strconv.FormatInt(g.ID, 10)+"/files", ""); g.Name == "Summer" && !strings.Contains(f, "1") {
			t.Errorf("the photo the library had is not in Summer: %s", f)
		}
	}
	if _, b, _ := do(t, "GET", h.URL+"/api/tags", ""); !strings.Contains(b, `"name":"Archived","count":1`) || !strings.Contains(b, `"name":"Travel/Spain","count":1`) || !strings.Contains(b, `"name":"Travel","count":1`) {
		t.Errorf("tags: %s", b)
	}
	if _, b, _ := do(t, "GET", h.URL+"/api/favourites", ""); strings.TrimSpace(b) != "["+beach+"]" {
		t.Errorf("favourites: %s", b)
	}

	// A description that was emptied stays so. One added in Immich later is still brought over.
	must(t, "PUT", h.URL+"/api/items/"+beach+"/note", `{"note":""}`)
	later := "Added later"
	a2.ExifInfo.Description = &later

	// Importing again copies only what is new, into the layout chosen since, and leaves
	// alone what was changed in Storedit.
	if c, b, _ := do(t, "POST", h.URL+"/api/favourites/remove", `{"ids":[`+beach+`]}`); c != 204 {
		t.Fatalf("unfavourite: %d %s", c, b)
	}
	if c, b, _ := do(t, "PUT", h.URL+"/api/layout", `{"layout":"year"}`); c != 204 {
		t.Fatalf("layout: %d %s", c, b)
	}
	mu.Lock()
	assets = append(assets, asset("A8", "new.jpg", "2024-03-03T10:00:00.000Z", photo(35, 20)))
	albums["al1"] = append(albums["al1"], "A8")
	mu.Unlock()
	r = run()
	if got, want := summary(r), "listed 8 copied 1 already 0 before 5 albums 1/1 tags 0/0 favourites 0 trashed 0 archived 0 live 0 skipped [LAYERS.psd] failed 1"; got != want {
		t.Errorf("second import:\n got %s\nwant %s", got, want) // broken.jpg is tried again, and fails again
	}
	if _, err := os.Stat(filepath.Join(s.Uploads, importFolder, "2024", "new.jpg")); err != nil {
		t.Error(err)
	}
	if _, b, _ := do(t, "GET", h.URL+"/api/favourites", ""); strings.TrimSpace(b) != "[]" {
		t.Errorf("favourites came back: %s", b)
	}
	if n := must(t, "GET", h.URL+"/api/items/"+beach, "")["note"]; n != "" {
		t.Errorf("the description came back: %q", n)
	}
	if n := must(t, "GET", h.URL+"/api/items/"+id(importFolder+"/2023/07", "IMG_0002.jpg"), "")["note"]; n != later || r.Described != 1 {
		t.Errorf("the later description is %q, %d in all", n, r.Described)
	}
	if must(t, "GET", h.URL+"/api/status", "")["layout"] != "year" {
		t.Error("the layout is not in the status")
	}

	// A wrong key or address is said at once.
	if c, b, _ := do(t, "POST", h.URL+"/api/import/immich", `{"url":"`+im.URL+`","key":"wrong"}`); c != 422 || !strings.Contains(b, "did not accept") {
		t.Errorf("wrong key: %d %s", c, b)
	}
	if c, b, _ := do(t, "POST", h.URL+"/api/import/immich", `{"url":"ftp://x","key":"secret"}`); c != 422 {
		t.Errorf("wrong address: %d %s", c, b)
	}
	if c, _, _ := do(t, "PUT", h.URL+"/api/layout", `{"layout":"weekly"}`); c != 422 {
		t.Errorf("a made-up layout gave %d", c)
	}
}
