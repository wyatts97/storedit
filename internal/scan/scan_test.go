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
