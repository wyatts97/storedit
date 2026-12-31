package server

import (
	"context"
	"database/sql"
	"net/http"
)

// Private albums: files that only the person who put them there sees, without a PIN. They are
// kept like those in the locked album, in locked.go, which also does what the two have in common.
// Their names are apart from those of the albums everyone sees, so nobody finds out about one by
// trying its name.
//
//	GET    /api/private               ->  [{id, name, count, mine}]
//	POST   /api/private               {name or id, ids}: moves files there. One that has no album yet is made
//	PATCH  /api/private/{id}          {name}
//	DELETE /api/private/{id}          its files go back in the library
//	/api/private/{id}/files, details, search, remove and delete are as for the locked album

// privateOf finds a private album of someone. Those of others are not there.
func (s *Server) privateOf(ctx context.Context, id, owner int64) (int64, error) {
	err := s.Store.R.QueryRowContext(ctx, `SELECT id FROM private WHERE id = ? AND owner = ?`, id, owner).Scan(&id)
	return id, err
}

func (s *Server) privateAlbums(w http.ResponseWriter, r *http.Request) {
	list(w, r, s.Store.R, scanAlbum, `SELECT p.id, p.name, count(f.id), 1, `+newest+` FROM private p LEFT JOIN files f ON f.locked = p.owner AND f.private = p.id
		AND f.gone = 0 AND f.trashed = 0 AND f.hidden = ? AND f.kind < 3 WHERE p.owner = ? GROUP BY p.id ORDER BY p.name COLLATE NOCASE`, apartFrom, who(r).ID)
}

func (s *Server) putPrivate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string
		ID   int64
		IDs  []int64
	}
	if !read(w, r, &in) {
		return
	}
	u, ctx, moved := who(r).ID, context.WithoutCancel(r.Context()), 0
	if in.ID != 0 {
		if err := s.Store.R.QueryRowContext(ctx, `SELECT name FROM private WHERE id = ? AND owner = ?`, in.ID, u).Scan(&in.Name); err != nil {
			fail(w, err)
			return
		}
	}
	name, err := label(in.Name)
	if err != nil {
		refuse(w, err)
		return
	}
	g := group{Mine: true}
	err = s.Store.W.QueryRowContext(ctx, `INSERT INTO private (owner, name, created) VALUES (?, ?, unixepoch()) ON CONFLICT (owner, name) DO UPDATE SET name = name RETURNING id, name`, u, name).Scan(&g.ID, &g.Name)
	if err == nil && len(in.IDs) > 0 {
		moved, err = s.lock(ctx, u, g.ID, s.only(r, in.IDs, true))
	}
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, struct {
		group
		Moved int `json:"moved"`
	}{g, moved})
}

func (s *Server) renamePrivate(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !read(w, r, &in) {
		return
	}
	name, err := label(in.Name)
	if err == nil {
		_, err = s.privateOf(r.Context(), number(r, "id"), who(r).ID)
	}
	if err != nil {
		refuse(w, err)
		return
	}
	res, err := s.Store.W.ExecContext(r.Context(), `UPDATE private SET name = ?1 WHERE id = ?2 AND NOT EXISTS (SELECT 1 FROM private WHERE name = ?1 AND owner = ?3 AND id <> ?2)`, name, number(r, "id"), who(r).ID)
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

// removePrivate also ends the upload links that lead to the album.
func (s *Server) removePrivate(w http.ResponseWriter, r *http.Request) {
	u, ctx := who(r).ID, context.WithoutCancel(r.Context())
	id, err := s.privateOf(ctx, number(r, "id"), u)
	if err == nil {
		err = s.dropUploads(ctx, `inlet IN (SELECT id FROM inlets WHERE private = ?)`, id)
	}
	if err == nil {
		err = s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := s.unlock(tx, u, `f.locked = ? AND f.private = ?`, u, id); err != nil {
				return err
			}
			_, err := tx.Exec(`DELETE FROM private WHERE id = ?`, id)
			return err
		})
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.afterLocking(ctx)
	s.soon()
	w.WriteHeader(http.StatusNoContent)
}
