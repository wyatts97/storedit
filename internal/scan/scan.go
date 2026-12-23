// Package scan finds media under a folder and records it in the index.
// It only ever opens files for reading.
package scan

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"storedit/internal/meta"
	"storedit/internal/store"
)

// ErrEmpty means the folder had no media although the index does. Nothing is removed.
var ErrEmpty = errors.New("the media folder is empty; keeping the index in case the drive is not connected")

type Result struct {
	Files, Added, Changed, Moved, Removed, Unreadable int
	Took                                              time.Duration
}

type known struct {
	id, size, mtime, gone int64
	unread                bool // its header has to be read again
}

type found struct {
	dir, name string
	id        int64 // 0 for a new file
	instead   bool  // another file had this name, and is gone
	size      int64
	mtime     int64
	kind      meta.Kind
	info      meta.Info
}

// Run brings the index in line with the folder. Unchanged files cost one
// directory entry each; only new or changed files are opened.
// place is store.Media or store.Uploads. files, if given, counts up as files are found.
func Run(ctx context.Context, st *store.Store, place int, root string, files *atomic.Int64) (Result, error) {
	if files == nil {
		files = new(atomic.Int64)
	}
	before := files.Load()
	start := time.Now()
	var res Result

	var last int64 // new files get higher ids than this
	if err := st.R.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM files`).Scan(&last); err != nil {
		return res, err
	}
	old := map[string]map[string]known{}
	present := 0
	rows, err := st.R.QueryContext(ctx, `SELECT id, dir, name, size, mtime, gone, orient = 0 FROM files WHERE root = ?`, place)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var k known
		var dir, name string
		if err := rows.Scan(&k.id, &dir, &name, &k.size, &k.mtime, &k.gone, &k.unread); err != nil {
			rows.Close()
			return res, err
		}
		if old[dir] == nil {
			old[dir] = map[string]known{}
		}
		old[dir][name] = k
		if k.gone == 0 {
			present++
		}
	}
	if err := rows.Err(); err != nil {
		return res, err
	}

	// Reads wait on the disk more than the processor, so run more than one per core.
	workers := runtime.NumCPU() * 2
	var bad atomic.Int64
	todo := make(chan found, 1024)
	done := make(chan found, 1024)
	keep := make(chan []int64, 64)
	var failedMu sync.Mutex
	var failed []string // folders we could not list: their files are not "removed"

	// Walk folders in parallel.
	var walk sync.WaitGroup
	slots := make(chan struct{}, workers)
	var visit func(rel string)
	visit = func(rel string) {
		defer walk.Done()
		slots <- struct{}{}
		entries, err := readDir(filepath.Join(root, filepath.FromSlash(rel)))
		<-slots
		if err != nil {
			log.Printf("scan: cannot list %q: %v", rel, err)
			failedMu.Lock()
			failed = append(failed, rel)
			failedMu.Unlock()
			return
		}
		was := old[rel] // read only from here on
		var same []int64
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || ctx.Err() != nil {
				continue
			}
			if e.IsDir() {
				walk.Add(1)
				go visit(strings.TrimPrefix(rel+"/"+name, "/"))
				continue
			}
			kind := meta.KindOf(name)
			if kind == meta.None || !e.Type().IsRegular() {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			files.Add(1)
			k, ok := was[name]
			if ok && !k.unread && k.size == fi.Size() && k.mtime == fi.ModTime().UnixNano() {
				same = append(same, k.id)
				continue
			}
			f := found{dir: rel, name: name, id: k.id, size: fi.Size(), mtime: fi.ModTime().UnixNano(), kind: kind}
			if k.gone != 0 && k.size != f.size { // not the file that went, only its name
				f.id, f.instead = 0, true
			}
			todo <- f
		}
		if len(same) > 0 {
			keep <- same
		}
	}

	var readers sync.WaitGroup
	for range workers {
		readers.Go(func() {
			for f := range todo {
				info, err := Info(filepath.Join(root, filepath.FromSlash(f.dir), f.name), f.name, f.size)
				if err != nil {
					bad.Add(1)
				}
				f.info = info
				done <- f
			}
		})
	}
	walk.Add(1)
	go visit("")
	go func() {
		walk.Wait()
		close(todo)
		close(keep)
		readers.Wait()
		close(done)
	}()

	// Unchanged files are counted in memory; writing a row for each would make
	// the everyday rescan as slow as the first one.
	alive := map[int64]struct{}{}
	var keeping sync.WaitGroup
	keeping.Go(func() {
		for ids := range keep {
			for _, id := range ids {
				alive[id] = struct{}{}
			}
		}
	})
	touched, werr := write(ctx, st, place, done, &res)
	if werr != nil {
		for range done { // let the readers finish
		}
	}
	keeping.Wait()
	if werr == nil {
		werr = ctx.Err() // a cancelled scan has not seen everything: remove nothing
	}
	if werr != nil {
		return res, werr
	}

	res.Files, res.Unreadable = int(files.Load()-before), int(bad.Load())
	if res.Files == 0 && present > 0 {
		// An unplugged drive often looks like an empty folder.
		return res, ErrEmpty
	}
	tx, err := st.W.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	type print struct{ size, mtime int64 }
	missing := map[print][]known{}
	now := time.Now().Unix()
	for dir, names := range old {
		if under(dir, failed) {
			continue
		}
		for _, k := range names {
			_, a := alive[k.id]
			_, b := touched[k.id]
			switch {
			case !a && !b:
				missing[print{k.size, k.mtime}] = append(missing[print{k.size, k.mtime}], k)
				if k.gone == 0 {
					_, err = tx.ExecContext(ctx, `UPDATE files SET gone = ? WHERE id = ?`, now, k.id)
					res.Removed++
				}
			case k.gone != 0: // it is back
				_, err = tx.ExecContext(ctx, `UPDATE files SET gone = 0 WHERE id = ?`, k.id)
			}
			if err != nil {
				return res, err
			}
		}
	}
	// A file that vanished in one place and appeared in another was moved or
	// renamed: give it back its old id, and with it its tags and albums.
	if len(missing) > 0 && res.Added > 0 {
		fresh := map[print][]found{}
		rows, err := tx.QueryContext(ctx, `SELECT id, dir, name, size, mtime FROM files WHERE root = ? AND id > ?`, place, last)
		if err != nil {
			return res, err
		}
		for rows.Next() {
			var f found
			if err := rows.Scan(&f.id, &f.dir, &f.name, &f.size, &f.mtime); err != nil {
				rows.Close()
				return res, err
			}
			p := print{f.size, f.mtime}
			fresh[p] = append(fresh[p], f)
		}
		if err := rows.Err(); err != nil {
			return res, err
		}
		for p, was := range missing {
			is := fresh[p]
			if len(was) != 1 || len(is) != 1 { // copies: no way to tell which is which
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE id = ?`, is[0].id); err != nil {
				return res, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE files SET dir = ?, name = ?, gone = 0 WHERE id = ?`, is[0].dir, is[0].name, was[0].id); err != nil {
				return res, err
			}
			res.Moved++
			res.Added--
			if was[0].gone == 0 {
				res.Removed--
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM files WHERE gone > 0 AND gone < ?`, now-forget); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.Took = time.Since(start)
	return res, nil
}

func under(dir string, parents []string) bool {
	for _, p := range parents {
		if p == "" || dir == p || strings.HasPrefix(dir, p+"/") {
			return true
		}
	}
	return false
}

// readDir skips the sort that os.ReadDir does.
func readDir(p string) ([]fs.DirEntry, error) {
	d, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.ReadDir(-1)
}

// Info reads a file's header.
func Info(p, name string, size int64) (meta.Info, error) {
	f, err := os.Open(p)
	if err != nil {
		return meta.Info{}, err
	}
	defer f.Close()
	return meta.Read(f, size, name)
}

// forget is how long a file that went missing keeps its tags and albums.
const forget = 90 * 24 * 3600

// Add puts one file in the index, or updates it, and returns its id.
func Add(ctx context.Context, st *store.Store, place int, dir, name string, size, mtime int64, info meta.Info) (id int64, err error) {
	f := found{dir: dir, name: name, size: size, mtime: mtime, kind: meta.KindOf(name), info: info}
	if err := f.setAside(ctx, st.W, place); err != nil {
		return 0, err
	}
	err = st.W.QueryRowContext(ctx, upsert(1)+` RETURNING id`, f.row(st, place)...).Scan(&id)
	return id, err
}

// setAside takes the name from a file that is gone, so that a different one does not get
// its tags, edits and date. The old one keeps them, under a name no file has, and gets
// them back if it turns up somewhere else.
func (f found) setAside(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, place int) error {
	_, err := db.ExecContext(ctx, aside+` AND size <> ?`, place, f.dir, f.name, f.size)
	return err
}

const aside = `UPDATE files SET dir = '.gone', name = id || ' ' || name WHERE gone > 0 AND root = ? AND dir = ? AND name = ?`

// Free makes sure no file that is gone still holds a name another is about to get.
func Free(ctx context.Context, st *store.Store, place int, dir, name string) error {
	_, err := st.W.ExecContext(ctx, aside, place, dir, name)
	return err
}

func (f found) row(st *store.Store, place int) []any {
	return []any{place, f.dir, f.name, f.size, f.mtime, int64(f.kind), f.info.Width, f.info.Height,
		max(1, f.info.Orientation), f.info.Duration.Milliseconds(), Taken(st, f.info, time.Unix(0, f.mtime)).Unix()}
}

// Taken is the date to show a file under. written is for those that do not say.
func Taken(st *store.Store, info meta.Info, written time.Time) time.Time {
	switch {
	case !info.Taken.IsZero():
		return info.Taken
	case !info.Moment.IsZero():
		return st.Wall(info.Moment)
	}
	return st.Wall(written)
}

const (
	perRow  = 11  // values in one row
	perStmt = 100 // rows in one statement; SQLite spends most of its time starting statements
	perTx   = 5000
)

// again is true for a file that did not change, but whose header is read once more. It
// keeps its date, which may have come from elsewhere, such as the file it was made from.
const again = `(files.orient = 0 AND files.mtime = excluded.mtime)`

func upsert(rows int) string {
	return "INSERT INTO files (root, dir, name, size, mtime, kind, w, h, orient, dur, taken) VALUES " +
		strings.TrimSuffix(strings.Repeat("(?,?,?,?,?,?,?,?,?,?,?),", rows), ",") +
		` ON CONFLICT (root, dir, name) DO UPDATE SET gone=0, size=excluded.size, mtime=excluded.mtime, kind=excluded.kind,
		w=excluded.w, h=excluded.h, orient=excluded.orient, dur=excluded.dur,
		taken=CASE WHEN own IS NULL AND NOT ` + again + ` THEN excluded.taken ELSE taken END,
		own=CASE WHEN own IS NULL OR ` + again + ` THEN own ELSE excluded.taken END`
}

// write saves files as they arrive and returns the ids that already existed.
func write(ctx context.Context, st *store.Store, place int, in <-chan found, res *Result) (map[int64]struct{}, error) {
	touched := map[int64]struct{}{}
	for more := true; more; {
		tx, err := st.W.BeginTx(ctx, nil)
		if err != nil {
			return touched, err
		}
		if more, err = writeTx(ctx, st, tx, place, in, touched, res); err != nil {
			tx.Rollback()
			return touched, err
		}
		if err := tx.Commit(); err != nil {
			return touched, err
		}
	}
	return touched, nil
}

func writeTx(ctx context.Context, st *store.Store, tx *sql.Tx, place int, in <-chan found, touched map[int64]struct{}, res *Result) (more bool, err error) {
	full, err := tx.PrepareContext(ctx, upsert(perStmt))
	if err != nil {
		return false, err
	}
	defer full.Close()
	args := make([]any, 0, perStmt*perRow)
	for n := 0; n < perTx; n++ {
		f, ok := <-in
		if !ok {
			if len(args) > 0 {
				_, err = tx.ExecContext(ctx, upsert(len(args)/perRow), args...)
			}
			return false, err
		}
		if f.instead {
			if err := f.setAside(ctx, tx, place); err != nil {
				return false, err
			}
		}
		args = append(args, f.row(st, place)...)
		if f.id == 0 {
			res.Added++
		} else {
			res.Changed++
			touched[f.id] = struct{}{}
		}
		if len(args) == cap(args) { // perTx is a multiple of perStmt, so nothing is left over
			if _, err := full.ExecContext(ctx, args...); err != nil {
				return false, err
			}
			args = args[:0]
		}
	}
	return true, nil
}
