package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fresh(t *testing.T) (string, *Store) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "my data", "storedit.db") // a space, as folders can have
	os.MkdirAll(filepath.Dir(p), 0o700)
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return p, st
}

func write(t *testing.T, db *sql.DB, q ...string) {
	t.Helper()
	for _, q := range q {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func number(t *testing.T, st *Store, q string) (n int64) {
	t.Helper()
	if err := st.R.QueryRow(q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return
}

func only(t *testing.T, db, why string) Copy {
	t.Helper()
	l, err := Copies(db)
	if err != nil {
		t.Fatal(err)
	}
	var found []Copy
	for _, c := range l {
		if c.Why == why {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		t.Fatalf("copies with %q: %v", why, l)
	}
	return found[0]
}

// A copy has everything written up to then, while Storedit goes on writing.
func TestCopyWhileWriting(t *testing.T) {
	p, st := fresh(t)
	write(t, st.W, `INSERT INTO tags (name) VALUES ('first')`)
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		for n := 0; ; n++ {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			if _, err := st.W.Exec(`INSERT INTO tags (name) VALUES (?)`, fmt.Sprint("t", n)); err != nil {
				done <- err
				return
			}
		}
	}()
	for range 5 {
		if err := MakeCopy(context.Background(), p, ""); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	c := only(t, p, "") // one for the day
	if v, err := check(context.Background(), filepath.Join(copiesOf(p), c.Name)); err != nil || v != version {
		t.Fatalf("version %d, %v", v, err)
	}
	if l, _ := os.ReadDir(copiesOf(p)); len(l) != 1 {
		t.Fatalf("left behind: %v", l)
	}
}

func TestOldCopiesGo(t *testing.T) {
	p, _ := fresh(t)
	os.MkdirAll(copiesOf(p), 0o700)
	put := func(ago int, why string) {
		n := "storedit-" + time.Now().UTC().AddDate(0, 0, -ago).Format(stamp) + why + ".db"
		if err := os.WriteFile(filepath.Join(copiesOf(p), n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for d := 1; d < 20; d++ {
		put(d*2, "") // days without a copy do not count
		put(d, "-before-update")
	}
	mine := filepath.Join(copiesOf(p), "my own notes.db")
	half := filepath.Join(copiesOf(p), "storedit-2026-01-01-000000.db.partial-journal")
	os.WriteFile(mine, nil, 0o600)
	os.WriteFile(half, nil, 0o600)
	if err := MakeCopy(context.Background(), p, ""); err != nil {
		t.Fatal(err)
	}
	l, _ := Copies(p)
	n := map[string]int{}
	for _, c := range l {
		n[c.Why]++
	}
	if n[""] != keptDays || n["update"] != keptOther || l[0].Why != "" || time.Since(time.Unix(l[0].Made, 0)) > time.Minute {
		t.Fatalf("kept %v", l)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatal("someone's own file was removed")
	}
	if _, err := os.Stat(half); err == nil {
		t.Fatal("half a copy was left")
	}
}

func older(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "storedit.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	write(t, db, files, projects, rest, editing, sharing, studio, hiding, `PRAGMA user_version = 5`, `INSERT INTO tags (name) VALUES ('kept')`)
	return p
}

func TestCopyBeforeUpdate(t *testing.T) {
	p := older(t)
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if v, err := check(context.Background(), filepath.Join(copiesOf(p), only(t, p, "update").Name)); err != nil || v != 5 {
		t.Fatalf("the copy has version %d, %v", v, err)
	}
	if st, err = Open(p); err != nil { // nothing to update, so no copy
		t.Fatal(err)
	}
	st.Close()
	only(t, p, "update")
}

// Without a copy there is no update, as there is no way back.
func TestNoUpdateWithoutCopy(t *testing.T) {
	p := older(t)
	if err := os.WriteFile(copiesOf(p), nil, 0o600); err != nil { // a file where the folder should be
		t.Fatal(err)
	}
	if st, err := Open(p); err == nil {
		st.Close()
		t.Fatal("it was updated")
	}
	if v, err := check(context.Background(), p); err != nil || v != 5 {
		t.Fatalf("version %d, %v", v, err)
	}
}

func TestRestore(t *testing.T) {
	ctx := context.Background()
	p, st := fresh(t)
	write(t, st.W, `INSERT INTO users (name, pass, created) VALUES ('a', 'x', 0)`, `INSERT INTO sessions (hash, user, used) VALUES (x'01', 1, 0)`,
		`INSERT INTO tags (name) VALUES ('old')`,
		`INSERT INTO files (dir, name, size, mtime, kind, taken, until) VALUES ('', 'a.mp4', 1, 1, 2, 1, 5), ('', 'b.mp4', 1, 1, 2, 1, 0)`,
		`INSERT INTO jobs (kind, file, body, name) VALUES ('compress', 1, '{}', 'a'), ('edit', 1, '{}', 'a')`)
	if err := MakeCopy(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	name := only(t, p, "").Name
	write(t, st.W, `DELETE FROM tags`, `INSERT INTO tags (name) VALUES ('new'), ('newer')`, `INSERT INTO albums (name, created) VALUES ('later', 0)`)

	if err := Restore(ctx, p, name); !errors.Is(err, ErrInUse) {
		t.Fatalf("restored under a running Storedit: %v", err)
	}
	if number(t, st, `SELECT count(*) FROM tags`) != 2 {
		t.Fatal("the running one lost something")
	}
	write(t, st.W, `INSERT INTO tags (name) VALUES ('still works')`)
	st.Close()

	bad := filepath.Join(t.TempDir(), "bad.db")
	os.WriteFile(bad, []byte(strings.Repeat("not a database ", 1000)), 0o600)
	empty := filepath.Join(t.TempDir(), "empty.db")
	os.WriteFile(empty, nil, 0o600)
	future := filepath.Join(t.TempDir(), "future.db")
	if err := clone(ctx, p, future); err != nil {
		t.Fatal(err)
	}
	db, _ := plain(future, time.Second)
	write(t, db, fmt.Sprintf(`PRAGMA user_version = %d`, version+1))
	db.Close()
	for _, from := range []string{bad, empty, future, "missing", filepath.Dir(p)} {
		if err := Restore(ctx, p, from); err == nil {
			t.Fatalf("%s was restored", from)
		}
	}

	if err := Restore(ctx, p, name); err != nil {
		t.Fatal(err)
	}
	now, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer now.Close()
	for q, want := range map[string]int64{
		`SELECT count(*) FROM tags WHERE name = 'old'`: 1, `SELECT count(*) FROM tags`: 1, `SELECT count(*) FROM albums`: 0,
		`SELECT count(*) FROM users`: 1, `SELECT count(*) FROM sessions`: 0, `SELECT count(*) FROM jobs WHERE kind = 'edit'`: 1, `SELECT count(*) FROM jobs`: 1,
		`SELECT count(*) FROM files WHERE until > unixepoch() + 29 * 86400`: 1, `SELECT until FROM files WHERE id = 2`: 0,
		`SELECT seq FROM sqlite_sequence WHERE name = 'tags'`: 4, `SELECT seq FROM sqlite_sequence WHERE name = 'albums'`: 1,
	} {
		if n := number(t, now, q); n != want {
			t.Errorf("%s: %d, not %d", q, n, want)
		}
	}
	was := filepath.Join(copiesOf(p), only(t, p, "restore").Name)
	db, _ = plain(was, time.Second)
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM tags WHERE name IN ('new', 'newer', 'still works')`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("what was replaced has %d, %v", n, err)
	}
	if l, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*")); len(l) > 4 { // the database, its log and index, and copies
		t.Fatalf("left behind: %v", l)
	}
}

// A copy is needed most when the database is damaged or gone.
func TestRestoreOverDamage(t *testing.T) {
	for _, how := range []string{"damaged", "gone"} {
		p, st := fresh(t)
		write(t, st.W, `INSERT INTO tags (name) VALUES ('old')`)
		if err := MakeCopy(context.Background(), p, ""); err != nil {
			t.Fatal(err)
		}
		st.Close()
		os.Remove(p)
		if how == "damaged" {
			os.WriteFile(p, []byte(strings.Repeat("damaged ", 4096)), 0o600)
		}
		if err := Restore(context.Background(), p, only(t, p, "").Name); err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		now, err := Open(p)
		if err != nil {
			t.Fatal(err)
		}
		if number(t, now, `SELECT count(*) FROM tags WHERE name = 'old'`) != 1 || number(t, now, `SELECT seq FROM sqlite_sequence WHERE name = 'tags'`) <= 1000 {
			t.Errorf("%s: not as it was", how)
		}
		now.Close()
	}
}
