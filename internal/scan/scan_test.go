package scan

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"storedit/internal/meta"
	"storedit/internal/store"
)

func setup(t *testing.T) (*store.Store, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st, t.TempDir()
}

func put(t *testing.T, root, rel string, w, h int) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, st *store.Store) (n int) {
	t.Helper()
	if err := st.R.QueryRow(`SELECT count(*) FROM files WHERE gone = 0`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRescanFollowsTheFolder(t *testing.T) {
	ctx := context.Background()
	st, root := setup(t)
	put(t, root, "a.jpg", 40, 30)
	put(t, root, "trip/b.jpg", 30, 40)
	put(t, root, "trip/day 2/c.JPG", 20, 20)
	put(t, root, ".hidden/d.jpg", 20, 20)
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := Run(ctx, st, store.Media, root, nil)
	if err != nil || r.Added != 3 || r.Files != 3 || r.Unreadable != 0 {
		t.Fatalf("first scan: %+v, %v", r, err)
	}
	if r, err = Run(ctx, st, store.Media, root, nil); err != nil || r.Added+r.Changed+r.Removed != 0 {
		t.Fatalf("second scan should change nothing: %+v, %v", r, err)
	}

	var id, after int64
	st.R.QueryRow(`SELECT id FROM files WHERE name='a.jpg'`).Scan(&id)
	put(t, root, "a.jpg", 400, 100)
	os.Chtimes(filepath.Join(root, "a.jpg"), time.Now(), time.Now().Add(time.Minute))
	os.Remove(filepath.Join(root, "trip", "b.jpg"))
	if r, err = Run(ctx, st, store.Media, root, nil); err != nil || r.Changed != 1 || r.Removed != 1 || r.Added != 0 {
		t.Fatalf("third scan: %+v, %v", r, err)
	}
	var w int
	st.R.QueryRow(`SELECT id, w FROM files WHERE name='a.jpg'`).Scan(&after, &w)
	if after != id || w != 400 {
		t.Fatalf("a changed file must keep its id and get its new size: id %d then %d, width %d", id, after, w)
	}
}

func TestUnpluggedDriveKeepsTheIndex(t *testing.T) {
	ctx := context.Background()
	st, root := setup(t)
	put(t, root, "trip/a.jpg", 10, 10)
	if _, err := Run(ctx, st, store.Media, root, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, st, store.Media, t.TempDir(), nil); !errors.Is(err, ErrEmpty) {
		t.Fatalf("an empty folder gave %v", err)
	}
	if _, err := Run(ctx, st, store.Media, filepath.Join(root, "gone"), nil); err == nil {
		t.Fatal("a missing folder should be reported")
	}
	if n := count(t, st); n != 1 {
		t.Fatalf("the index has %d files, want 1", n)
	}
}

func TestBrokenFilesAreKeptAndCounted(t *testing.T) {
	st, root := setup(t)
	for name, b := range map[string]string{"cut.jpg": "\xff\xd8\xff", "junk.mp4": "\x00\x00\x00\x01ftyp", "empty.mov": "", "zero.jpg": ""} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Run(context.Background(), st, store.Media, root, nil)
	if err != nil || r.Unreadable != 4 || count(t, st) != 4 {
		t.Fatalf("%+v, %v, %d rows", r, err, count(t, st))
	}
}

func TestTagsFollowAFile(t *testing.T) {
	ctx := context.Background()
	st, root := setup(t)
	put(t, root, "a.jpg", 40, 30)
	put(t, root, "b.jpg", 41, 30)
	run := func() Result {
		t.Helper()
		r, err := Run(ctx, st, store.Media, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	run()
	var id int64
	st.R.QueryRow(`SELECT id FROM files WHERE name='a.jpg'`).Scan(&id)
	where := func() (dir, name string, gone bool) {
		st.R.QueryRow(`SELECT dir, name, gone > 0 FROM files WHERE id = ?`, id).Scan(&dir, &name, &gone)
		return
	}

	os.Mkdir(filepath.Join(root, "new"), 0o755)
	if err := os.Rename(filepath.Join(root, "a.jpg"), filepath.Join(root, "new", "c.jpg")); err != nil {
		t.Fatal(err)
	}
	if r := run(); r.Moved != 1 || r.Added != 0 || r.Removed != 0 {
		t.Fatalf("after a move: %+v", r)
	}
	if d, n, gone := where(); d != "new" || n != "c.jpg" || gone {
		t.Fatalf("the moved file is at %s/%s, gone %v", d, n, gone)
	}

	// A folder that disappears and comes back, such as a second drive.
	away := filepath.Join(t.TempDir(), "x")
	if err := os.Rename(filepath.Join(root, "new"), away); err != nil {
		t.Skip("the temp folders are on different drives")
	}
	if r := run(); r.Removed != 1 || count(t, st) != 1 {
		t.Fatalf("after it went: %+v", r)
	}
	if r := run(); r.Removed != 0 {
		t.Fatalf("it was counted twice: %+v", r)
	}
	os.Rename(away, filepath.Join(root, "new"))
	run()
	if _, _, gone := where(); gone || count(t, st) != 2 {
		t.Fatal("the file did not come back under its old id")
	}
}

// A different file under the name of one that is gone starts afresh. The old one keeps its
// tags for when it turns up again.
func TestAnotherFileUnderAnOldName(t *testing.T) {
	ctx := context.Background()
	st, root := setup(t)
	put(t, root, "a.jpg", 40, 30)
	put(t, root, "b.jpg", 41, 30)
	put(t, root, "c.jpg", 42, 30)
	run := func() Result {
		t.Helper()
		r, err := Run(ctx, st, store.Media, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	find := func(dir, name string) (id int64, tags int) {
		t.Helper()
		if err := st.R.QueryRow(`SELECT id, (SELECT count(*) FROM tag_files WHERE file = id) FROM files WHERE gone = 0 AND dir = ? AND name = ?`, dir, name).Scan(&id, &tags); err != nil {
			t.Fatalf("%s/%s: %v", dir, name, err)
		}
		return
	}
	run()
	if _, err := st.W.Exec(`INSERT INTO tags (name) VALUES ('Grandma'); INSERT INTO tag_files (tag, file) SELECT 1, id FROM files`); err != nil {
		t.Fatal(err)
	}
	a, _ := find("", "a.jpg")
	b, _ := find("", "b.jpg")
	c, _ := find("", "c.jpg")
	away := t.TempDir()
	move := func(from, to string) {
		t.Helper()
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		fi, _ := os.Stat(from)
		if err := errors.Join(os.WriteFile(to, data, 0o644), os.Chtimes(to, fi.ModTime(), fi.ModTime()), os.Remove(from)); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"a.jpg", "b.jpg"} {
		move(filepath.Join(root, n), filepath.Join(away, n))
	}
	run()

	put(t, root, "a.jpg", 900, 700)
	if r := run(); r.Added != 1 || r.Changed+r.Moved+r.Removed != 0 {
		t.Fatalf("a different file under the old name: %+v", r)
	}
	if id, tags := find("", "a.jpg"); id == a || tags != 0 {
		t.Fatalf("it got the id %d (the old one is %d) and %d tags", id, a, tags)
	}

	// The first one turns up in another folder, and is known again.
	os.Mkdir(filepath.Join(root, "old"), 0o755)
	move(filepath.Join(away, "a.jpg"), filepath.Join(root, "old", "a.jpg"))
	if r := run(); r.Moved != 1 || r.Added != 0 {
		t.Fatalf("after the first one came back: %+v", r)
	}
	if id, tags := find("old", "a.jpg"); id != a || tags != 1 {
		t.Fatalf("it came back as %d with %d tags, want %d with 1", id, tags, a)
	}

	// The same file put back by a backup often has another date.
	move(filepath.Join(away, "b.jpg"), filepath.Join(root, "b.jpg"))
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(root, "b.jpg"), later, later)
	run()
	if id, tags := find("", "b.jpg"); id != b || tags != 1 {
		t.Fatalf("the same file came back as %d with %d tags, want %d with 1", id, tags, b)
	}

	// An upload can get the name as well.
	os.Remove(filepath.Join(root, "c.jpg"))
	run()
	id, err := Add(ctx, st, store.Media, "", "c.jpg", 12345, 1, meta.Info{})
	if err != nil {
		t.Fatal(err)
	}
	if _, tags := find("", "c.jpg"); id == c || tags != 0 {
		t.Fatalf("an upload got the id %d (the old one is %d) and %d tags", id, c, tags)
	}
}

// Files indexed before their header could be read get their size and length once, and keep their date.
func TestReadAgainOnce(t *testing.T) {
	ctx := context.Background()
	st, root := setup(t)
	webm := "\x1A\x45\xDF\xA3\x80\x18\x53\x80\x67\xFF" + // all sizes here are under 127 bytes
		"\x15\x49\xA9\x66\x8B\x44\x89\x88\x40\xF1\x94\x00\x00\x00\x00\x00" + // 72000 ms
		"\x16\x54\xAE\x6B\x8F\xAE\x8D\x83\x81\x01\xE0\x88\xB0\x82\x02\x80\xBA\x82\x01\x68" // 640 × 360
	for name, b := range map[string]string{"plain.webm": webm, "dated.mkv": webm, "changed.mkv": webm, "broken.mkv": "\x1A\x45\xDF\xA3"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func() Result {
		t.Helper()
		r, err := Run(ctx, st, store.Media, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	run()
	if _, err := st.W.Exec(`UPDATE files SET w = 0, h = 0, dur = 0, orient = 0, taken = 1000; UPDATE files SET own = 500 WHERE name = 'dated.mkv'`); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour).Truncate(time.Second)
	os.Chtimes(filepath.Join(root, "changed.mkv"), later, later)
	if r := run(); r.Changed != 4 || r.Added+r.Removed != 0 || r.Unreadable != 1 {
		t.Fatalf("reading again: %+v", r)
	}
	for name, want := range map[string][5]int64{"plain.webm": {640, 360, 72000, 1000, 0}, "dated.mkv": {640, 360, 72000, 1000, 500},
		"changed.mkv": {640, 360, 72000, later.Unix(), 0}, "broken.mkv": {0, 0, 0, 1000, 0}} {
		var is [5]int64
		if err := st.R.QueryRow(`SELECT w, h, dur, taken, coalesce(own, 0) FROM files WHERE name = ?`, name).Scan(&is[0], &is[1], &is[2], &is[3], &is[4]); err != nil || is != want {
			t.Errorf("%s: %v, want %v, %v", name, is, want, err)
		}
	}
	if r := run(); r.Changed != 0 {
		t.Fatalf("read a second time: %+v", r)
	}
}
