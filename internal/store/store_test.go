package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// Uploads that were partly sent before version 6 are still found by their name and date.
func TestUploadsKeptOverVersion6(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{files, projects, rest, editing, sharing, studio, hiding, `PRAGMA user_version = 5`,
		`INSERT INTO users (name, pass, created) VALUES ('a', 'x', 0)`,
		`INSERT INTO uploads (id, user, name, size, modified, created) VALUES ('up', 1, 'trip.jpg', 10, 1700, 5)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var key string
	if err := st.R.QueryRow(`SELECT key FROM uploads WHERE id = 'up'`).Scan(&key); err != nil || key != "n:trip.jpg:1700" {
		t.Fatalf("key %q, %v", key, err)
	}
	var v int
	st.R.QueryRow(`PRAGMA user_version`).Scan(&v)
	if v != version {
		t.Fatalf("version %d", v)
	}
}

// Only the videos whose header could not be read before version 11 are read again.
func TestVersion11MarksVideos(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{files, projects, rest, editing, sharing, studio, hiding, backup, alike, compressed, automatic, dating, `PRAGMA user_version = 10`,
		`INSERT INTO files (dir, name, size, mtime, kind, w, taken) VALUES ('', 'a.MKV', 1, 1, 2, 0, 1), ('', 'b.webm', 1, 1, 2, 0, 1),
			('', 'known.mkv', 1, 1, 2, 640, 1), ('', 'broken.mp4', 1, 1, 2, 0, 1), ('', 'c.jpg', 1, 1, 1, 0, 1)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var names string
	if err := st.R.QueryRow(`SELECT group_concat(name, ' ') FROM (SELECT name FROM files WHERE orient = 0 ORDER BY name)`).Scan(&names); err != nil || names != "a.MKV b.webm" {
		t.Fatalf("%q, %v", names, err)
	}
}
