package server

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Descriptions: what people wrote about a file. Like tags they are only in the database, so the
// file stays as it is. Links do not show them.
//
//	PUT /api/items/{id}/note {note}  ->  {note}, as it was kept

const longest = 5000 // letters

// tidyNote takes out what cannot be seen, except new lines.
func tidyNote(v string) string {
	v = strings.ReplaceAll(strings.ToValidUTF8(v, ""), "\r\n", "\n")
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\n' && c != '\t' {
			return -1
		}
		return c
	}, v))
}

func (s *Server) putNote(w http.ResponseWriter, r *http.Request) {
	var in struct{ Note string }
	if !read(w, r, &in) {
		return
	}
	i, err := s.load(w, r)
	if err != nil {
		fail(w, err)
		return
	}
	note := tidyNote(in.Note)
	if utf8.RuneCountInString(note) > longest {
		refuse(w, problem("Enter a description of up to 5,000 characters."))
		return
	}
	if _, err := s.Store.W.ExecContext(context.WithoutCancel(r.Context()), `UPDATE files SET note = ? WHERE id = ?`, note, i.ID); err != nil {
		fail(w, err)
		return
	}
	reply(w, map[string]any{"note": note})
}

// bringNotes gives files the descriptions they have in Immich, each only once. A file that has one
// keeps its own. files says which file an asset is.
func (s *Server) bringNotes(ctx context.Context, assets map[string]immichAsset, files map[string]int64) (n int, err error) {
	done, err := collect(ctx, s.Store.R, one[string], `SELECT ref FROM imported WHERE source = 'immich' AND noted = 1`)
	if err != nil {
		return 0, err
	}
	before := make(map[string]bool, len(done))
	for _, ref := range done {
		before[ref] = true
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for ref, file := range files {
			note := tidyNote(assets[ref].description())
			if note == "" || before[ref] {
				continue
			}
			if l := []rune(note); len(l) > longest {
				note = string(l[:longest])
			}
			res, err := tx.Exec(`UPDATE files SET note = ? WHERE id = ? AND note = '' AND locked = 0`, note, file)
			if err != nil {
				return err
			}
			if k, _ := res.RowsAffected(); k > 0 {
				n++
			}
			if _, err := tx.Exec(`UPDATE imported SET noted = 1 WHERE source = 'immich' AND ref = ?`, ref); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}
