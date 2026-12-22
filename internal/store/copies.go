package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Copies of the database are kept beside it, in the folder copies. SQLite makes
// each one in one piece while Storedit goes on, which copying the file by hand
// does not. A copy gets its name only once it was read back without a fault.

type Copy struct {
	Name string `json:"name"`
	Made int64  `json:"made"` // unix seconds
	Size int64  `json:"size"`
	Why  string `json:"why"` // update: before the database was updated; restore: what a restored copy took the place of; or empty
}

const (
	keptDays  = 7 // days that have a copy
	keptOther = 3 // of each other kind
	stamp     = "2006-01-02-150405"
)

var copyName = regexp.MustCompile(`^storedit-(\d{4}-\d\d-\d\d-\d{6})(?:-before-(update|restore))?\.db$`)

func copiesOf(db string) string { return filepath.Join(filepath.Dir(db), "copies") }

// Copies lists them, newest first.
func Copies(db string) ([]Copy, error) {
	l, err := os.ReadDir(copiesOf(db))
	if errors.Is(err, os.ErrNotExist) {
		return []Copy{}, nil
	}
	out := []Copy{}
	for _, f := range l {
		m := copyName.FindStringSubmatch(f.Name())
		if m == nil {
			continue
		}
		at, e := time.Parse(stamp, m[1])
		fi, e2 := f.Info()
		if e == nil && e2 == nil && fi.Mode().IsRegular() {
			out = append(out, Copy{Name: f.Name(), Made: at.Unix(), Size: fi.Size(), Why: m[2]})
		}
	}
	slices.SortFunc(out, func(a, b Copy) int { return cmp.Or(cmp.Compare(b.Made, a.Made), cmp.Compare(a.Name, b.Name)) })
	return out, err
}

func nameNow(why string) string {
	if why != "" {
		why = "-before-" + why
	}
	return "storedit-" + time.Now().UTC().Format(stamp) + why + ".db"
}

// MakeCopy adds a copy, and removes those that are too old.
func MakeCopy(ctx context.Context, db, why string) error {
	dir := copiesOf(db)
	if err := os.MkdirAll(dir, 0o700); err != nil { // holds accounts
		return err
	}
	left, _ := os.ReadDir(dir)
	for _, f := range left {
		if strings.HasPrefix(f.Name(), "storedit-") && strings.Contains(f.Name(), ".db.partial") { // from one that was cut short
			os.Remove(filepath.Join(dir, f.Name()))
		}
	}
	to := filepath.Join(dir, nameNow(why))
	if err := clone(ctx, db, to+".partial"); err != nil {
		return err
	}
	if err := os.Rename(to+".partial", to); err != nil {
		return err
	}
	prune(db)
	return nil
}

// prune removes copies that are too old. One that cannot be removed, such as
// while someone downloads it, goes the next time.
func prune(db string) {
	l, _ := Copies(db)
	days, others := map[string]bool{}, map[string]int{}
	for _, c := range l {
		old := false
		if c.Why == "" {
			day := time.Unix(c.Made, 0).UTC().Format(time.DateOnly)
			old = days[day] || len(days) == keptDays
			if !old {
				days[day] = true
			}
		} else if others[c.Why]++; others[c.Why] > keptOther {
			old = true
		}
		if old {
			for _, end := range []string{"-wal", "-shm", ""} { // a damaged one that was replaced can have these
				os.Remove(filepath.Join(copiesOf(db), c.Name) + end)
			}
		}
	}
}

// plain opens a database as it is, without updating it.
func plain(p string, wait time.Duration) (*sql.DB, error) {
	q := url.Values{"_pragma": {fmt.Sprintf("busy_timeout(%d)", wait.Milliseconds())}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: filepath.ToSlash(p)}).EscapedPath(), RawQuery: q.Encode()}).String())
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

// clone writes a whole and checked copy of a database that may be in use.
func clone(ctx context.Context, from, to string) (err error) {
	if _, err := os.Stat(from); err != nil {
		return err
	}
	os.Remove(to)
	defer func() {
		if err != nil {
			os.Remove(to)
		}
	}()
	db, err := plain(from, 5*time.Second)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `VACUUM INTO ?`, to)
	db.Close()
	if err != nil {
		return err
	}
	if err := os.Chmod(to, 0o600); err != nil {
		return err
	}
	if _, err := check(ctx, to); err != nil {
		return err
	}
	return settle(to)
}

// settle returns once the file is on the disk, and not only on its way there.
func settle(p string) error {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// check reads a database through and gives its version.
func check(ctx context.Context, p string) (have int, err error) {
	db, err := plain(p, 5*time.Second)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var said string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&said); err != nil {
		return 0, err
	}
	if said != "ok" {
		return 0, fmt.Errorf("the database is damaged: %s", said)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'files'`).Scan(&n); err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, errors.New("this is not a Storedit database")
	}
	return have, db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&have)
}

// ErrInUse says that Storedit is running.
var ErrInUse = errors.New("Storedit is still running. Stop it first, then restore")

// Restore puts a copy in the place of the database, which is kept as a copy too.
// from is the name of a copy, or the path of a file.
func Restore(ctx context.Context, db, from string) error {
	src := from
	if copyName.MatchString(from) {
		src = filepath.Join(copiesOf(db), from)
	}
	if fi, err := os.Stat(src); err != nil {
		return fmt.Errorf("there is no copy called %q", from)
	} else if !fi.Mode().IsRegular() {
		return fmt.Errorf("%q is not a file", from)
	}
	last, err := release(ctx, db)
	if err != nil {
		return err
	}
	next := db + ".restored"
	if err := clone(ctx, src, next); err != nil {
		return fmt.Errorf("this copy cannot be used: %w", err)
	}
	defer os.Remove(next)
	if v, err := check(ctx, next); err != nil {
		return err
	} else if v > version {
		return fmt.Errorf("this copy is from a newer version of Storedit (%d, this one knows %d)", v, version)
	}
	if err := freshen(ctx, next, last); err != nil {
		return err
	}
	// The write-ahead log belongs to the old database and would spoil another.
	if err := os.MkdirAll(copiesOf(db), 0o700); err != nil {
		return err
	}
	kept := filepath.Join(copiesOf(db), nameNow("restore"))
	moved := []string{}
	back := func(err error) error {
		for _, end := range moved {
			err = errors.Join(err, os.Rename(kept+end, db+end))
		}
		return err
	}
	for _, end := range []string{"-wal", "-shm", ""} {
		if _, err := os.Lstat(db + end); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.Rename(db+end, kept+end); err != nil {
			return back(err)
		}
		moved = append(moved, end)
	}
	if err := os.Rename(next, db); err != nil {
		return back(err)
	}
	prune(db)
	return nil
}

// release makes sure that nothing else has the database open and writes what is
// in its log to it. It gives the highest numbers used so far, or none if the
// database is missing or too damaged to tell.
func release(ctx context.Context, p string) (map[string]int64, error) {
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	db, err := plain(p, 500*time.Millisecond)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var mode string
	err = db.QueryRowContext(ctx, `PRAGMA journal_mode = DELETE`).Scan(&mode) // only possible for the only one there
	if err == nil && mode == "wal" || err != nil && (strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "busy")) {
		return nil, ErrInUse
	}
	if err != nil {
		return nil, nil // damaged, which may be why someone is here
	}
	last := map[string]int64{}
	rows, err := db.QueryContext(ctx, `SELECT name, seq FROM sqlite_sequence`)
	if err != nil {
		return nil, nil
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var n int64
		if rows.Scan(&name, &n) != nil {
			return nil, nil
		}
		last[name] = n
	}
	if rows.Err() != nil {
		return nil, nil
	}
	return last, nil
}

// freshen makes an old copy fit for use again.
//   - Numbers given out since are not given out again: made videos are named after them.
//   - Everyone signs in again, or a session that was ended would be back.
//   - Big jobs that waited then may be long done.
//   - Originals of compressed files get their 30 days in the trash again, as
//     someone may have taken them back since.
func freshen(ctx context.Context, p string, last map[string]int64) error {
	db, err := plain(p, 5*time.Second)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if last == nil {
		_, err = tx.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = seq + 1000000`)
	}
	for name, n := range last {
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = max(seq, ?) WHERE name = ?`, n, name)
		}
		if err == nil { // nothing had been added to it yet
			_, err = tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) SELECT ?1, ?2 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = ?1)
				AND EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?1)`, name, n)
		}
	}
	if err != nil {
		return err
	}
	for _, q := range []struct{ table, column, q string }{ // old copies do not have them all
		{"sessions", "hash", `DELETE FROM sessions`},
		{"jobs", "kind", `DELETE FROM jobs WHERE kind <> 'edit'`},
		{"files", "until", `UPDATE files SET until = unixepoch() + 30 * 86400 WHERE until > 0`},
	} {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, q.table, q.column).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			if _, err := tx.ExecContext(ctx, q.q); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	db.Close()
	return settle(p)
}

// Changes goes up with every row that is written.
func (s *Store) Changes(ctx context.Context) (n int64) {
	s.W.QueryRowContext(ctx, `SELECT total_changes()`).Scan(&n)
	return
}
