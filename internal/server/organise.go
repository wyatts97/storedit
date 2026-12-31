package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"storedit/internal/store"
)

func number(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(r.PathValue(name), 10, 64) // 0 matches nothing
	return n
}

// list answers with one JSON value per row.
func list[T any](w http.ResponseWriter, r *http.Request, db *sql.DB, scan func(*sql.Rows) (T, error), q string, args ...any) {
	out, err := collect(r.Context(), db, scan, q, args...)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, out)
}

func collect[T any](ctx context.Context, db *sql.DB, scan func(*sql.Rows) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func one[T any](rows *sql.Rows) (v T, err error) { err = rows.Scan(&v); return }

// exec runs one change and answers 204.
func (s *Server) exec(w http.ResponseWriter, r *http.Request, q string, args ...any) {
	if _, err := s.Store.W.ExecContext(r.Context(), q, args...); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) tx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.Store.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ids reads {"ids": [...]} and returns the list as JSON, which SQLite unpacks
// itself: one statement however many files are picked. Locked files are left out.
func (s *Server) ids(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct{ IDs []int64 }
	if !read(w, r, &in) {
		return "", false
	}
	return pack(s.only(r, in.IDs, false)), true
}

func pack(ids []int64) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

func unpack(l string) (ids []int64) {
	json.Unmarshal([]byte(l), &ids)
	return ids
}

type group struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Mine  bool   `json:"mine"`            // whether this person can delete it
	Cover int64  `json:"cover,omitempty"` // the newest file of an album, for its picture
	Ver   int64  `json:"v,omitempty"`     // as in Library
}

func scanGroup(rows *sql.Rows) (g group, err error) {
	g.Mine = true // anyone can delete a tag
	err = rows.Scan(&g.ID, &g.Name, &g.Count)
	return
}

func label(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", problem("Enter a name of up to 80 characters.")
	}
	return name, nil
}

// scanAlbum also takes the newest file. The query has max(f.taken), and then SQLite gives
// the other columns of f from the same row.
func scanAlbum(rows *sql.Rows) (g group, err error) {
	var cover, taken, mtime, edit sql.NullInt64
	err = rows.Scan(&g.ID, &g.Name, &g.Count, &g.Mine, &taken, &cover, &mtime, &edit)
	if g.Cover = cover.Int64; g.Cover > 0 {
		g.Ver = stamp(mtime.Int64, edit.Int64)
	}
	return
}

const newest = `max(f.taken), f.id, f.mtime, f.edit`

const shown = `f.gone = 0 AND f.trashed = 0 AND f.kind < 3 AND f.hidden = 0`

func (s *Server) albums(w http.ResponseWriter, r *http.Request) {
	u := who(r)
	list(w, r, s.Store.R, scanAlbum, `SELECT a.id, a.name, count(f.id), ? OR a.owner = ?, `+newest+` FROM albums a LEFT JOIN album_files x ON x.album = a.id
		LEFT JOIN files f ON f.id = x.file AND `+shown+` GROUP BY a.id ORDER BY a.name COLLATE NOCASE`, u.Admin, u.ID)
}

func (s *Server) tags(w http.ResponseWriter, r *http.Request) {
	list(w, r, s.Store.R, scanGroup, `SELECT t.id, t.name, count(*) FROM tags t JOIN tag_files x ON x.tag = t.id
		JOIN files f ON f.id = x.file AND `+shown+` GROUP BY t.id ORDER BY t.name COLLATE NOCASE`)
}

func (s *Server) albumFiles(w http.ResponseWriter, r *http.Request) {
	s.listGroup(w, r, "albums", `SELECT file FROM album_files WHERE album = ? AND file NOT IN `+inLocked)
}

func (s *Server) tagFiles(w http.ResponseWriter, r *http.Request) {
	s.listGroup(w, r, "tags", `SELECT file FROM tag_files WHERE tag = ? AND file NOT IN `+inLocked)
}

// listGroup tells an album or tag that was deleted from an empty one, as an old address may lead to it.
func (s *Server) listGroup(w http.ResponseWriter, r *http.Request, groups, q string) {
	id := number(r, "id")
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT id FROM `+groups+` WHERE id = ?`, id).Scan(&id); err != nil {
		fail(w, err)
		return
	}
	list(w, r, s.Store.R, one[int64], q, id)
}

func (s *Server) favourites(w http.ResponseWriter, r *http.Request) {
	list(w, r, s.Store.R, one[int64], `SELECT file FROM favourites WHERE user = ? AND file NOT IN `+inLocked, who(r).ID)
}

// putAlbum and putTag add files to the one with this name, making it if needed.
func (s *Server) putAlbum(w http.ResponseWriter, r *http.Request) {
	s.put(w, r, `INSERT INTO albums (name, owner, created) VALUES (?, ?, unixepoch()) ON CONFLICT (name) DO UPDATE SET name = name RETURNING id, name`,
		`INSERT OR IGNORE INTO album_files (album, file) SELECT ?, f.id FROM json_each(?) j JOIN files f ON f.id = j.value`)
}

func (s *Server) putTag(w http.ResponseWriter, r *http.Request) {
	s.put(w, r, `INSERT INTO tags (name) VALUES (?1) ON CONFLICT (name) DO UPDATE SET name = name RETURNING id, name`,
		`INSERT OR IGNORE INTO tag_files (tag, file) SELECT ?, f.id FROM json_each(?) j JOIN files f ON f.id = j.value`)
}

func (s *Server) put(w http.ResponseWriter, r *http.Request, find, add string) {
	var in struct {
		Name string
		IDs  []int64
	}
	if !read(w, r, &in) {
		return
	}
	name, err := label(in.Name)
	if err != nil {
		refuse(w, err)
		return
	}
	var g group
	list := pack(s.only(r, in.IDs, false))
	err = s.tx(r.Context(), func(tx *sql.Tx) error {
		if err := tx.QueryRow(find, name, who(r).ID).Scan(&g.ID, &g.Name); err != nil {
			return err
		}
		_, err := tx.Exec(add, g.ID, list)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, g)
}

// take removes files from an album or tag.
func (s *Server) take(q string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if l, ok := s.ids(w, r); ok {
			s.exec(w, r, q, number(r, "id"), l)
		}
	}
}

func (s *Server) rename(groups string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if !read(w, r, &in) {
			return
		}
		name, err := label(in.Name)
		if err != nil {
			refuse(w, err)
			return
		}
		id := number(r, "id")
		res, err := s.Store.W.ExecContext(r.Context(), `UPDATE `+groups+` SET name = ? WHERE id = ? AND NOT EXISTS (SELECT 1 FROM `+groups+` WHERE name = ? AND id <> ?)`, name, id, name, id)
		if err != nil {
			fail(w, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, "That name is already used.", http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// made says whether this person made the album, link or project the address names, or
// is an admin. Otherwise it answers that they cannot do this.
func (s *Server) made(w http.ResponseWriter, r *http.Request, table string) bool {
	u := who(r)
	if u.Admin {
		return true
	}
	var owner int64
	if err := s.Store.R.QueryRowContext(r.Context(), `SELECT owner FROM `+table+` WHERE id = ?`, r.PathValue("id")).Scan(&owner); err != nil {
		fail(w, err)
		return false
	}
	if owner != u.ID {
		http.Error(w, "Only an admin or whoever made this can do that.", http.StatusForbidden)
	}
	return owner == u.ID
}

// remove deletes an album or tag. The files in it stay.
func (s *Server) remove(groups string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if groups == "tags" || s.made(w, r, groups) {
			s.exec(w, r, `DELETE FROM `+groups+` WHERE id = ?`, number(r, "id"))
		}
	}
}

func (s *Server) favourite(on bool) http.HandlerFunc {
	q := `DELETE FROM favourites WHERE user = ? AND file IN (SELECT value FROM json_each(?))`
	if on {
		q = `INSERT OR IGNORE INTO favourites (user, file) SELECT ?, f.id FROM json_each(?) j JOIN files f ON f.id = j.value`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if l, ok := s.ids(w, r); ok {
			s.exec(w, r, q, who(r).ID, l)
		}
	}
}

// trash hides files; the files themselves are not touched.
func (s *Server) trash(on bool) http.HandlerFunc {
	q := `UPDATE files SET trashed = 0, until = 0 WHERE id IN (SELECT value FROM json_each(?))`
	if on {
		q = `UPDATE files SET trashed = unixepoch() WHERE trashed = 0 AND id IN (SELECT value FROM json_each(?))`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if l, ok := s.ids(w, r); ok {
			s.exec(w, r, q, l)
			s.changed(unpack(l)...)
		}
	}
}

// erase deletes trashed files for good, but only ones Storedit stored itself.
// Files in the owner's media folder are left where they are.
func (s *Server) erase(w http.ResponseWriter, r *http.Request) {
	l, ok := s.ids(w, r)
	if !ok {
		return
	}
	found, err := collect(r.Context(), s.Store.R, scanPlace,
		`SELECT id, root, dir, name FROM files WHERE trashed > 0 AND id IN (SELECT value FROM json_each(?))`, l)
	if err != nil {
		fail(w, err)
		return
	}
	done, removed, err := s.eraseAll(context.WithoutCancel(r.Context()), found)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"deleted": done, "removed": removed})
}

// eraseAll says which files were deleted and which were only hidden. Sandboxed, a
// file in the media folder stays there and is hidden, so a scan does not bring it back.
func (s *Server) eraseAll(ctx context.Context, found []Item) (done, removed []int64, err error) {
	done, removed = []int64{}, []int64{}
	for _, i := range found {
		if i.Root == store.Media && !s.Live {
			removed = append(removed, i.ID)
			continue
		}
		if err := os.Remove(s.path(i)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("deleting %s: %v", s.path(i), err)
			continue
		}
		if i.Root == store.Locked {
			os.Remove(filepath.Dir(s.path(i)))
		}
		done = append(done, i.ID)
	}
	if _, err := s.Store.W.ExecContext(ctx, `DELETE FROM files WHERE id IN (SELECT value FROM json_each(?))`, pack(done)); err != nil {
		return nil, nil, err
	}
	if _, err := s.Store.W.ExecContext(ctx, `UPDATE files SET hidden = 1, locked = 0, private = 0 WHERE id IN (SELECT value FROM json_each(?))`, pack(removed)); err != nil {
		return nil, nil, err
	}
	s.dropEdited(done)
	s.changed(slices.Concat(done, removed)...)
	return done, removed, nil
}

func scanPlace(rows *sql.Rows) (i Item, err error) {
	err = rows.Scan(&i.ID, &i.Root, &i.Dir, &i.disk)
	return
}
