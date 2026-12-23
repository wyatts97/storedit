package server

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"time"

	"storedit/internal/meta"
	"storedit/internal/scan"
	"storedit/internal/store"
)

// The time zone of files that have no date of their own, such as screenshots: see store/zone.go.
// The page of the first admin sets it. When it changes, those that are there already move along.
//
//	PUT /api/zone {zone, first}  first only sets it if there is none yet
//
// The setting "zoned" is the zone their dates had before, until all have moved. "phones" is there
// until the videos of phones from before version 15 of the database no longer show UTC.

func (s *Server) zoneName(ctx context.Context) (name string) {
	s.Store.R.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = 'zone'`).Scan(&name)
	return
}

func (s *Server) setZone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Zone  string
		First bool
	}
	if !read(w, r, &in) {
		return
	}
	to, err := time.LoadLocation(in.Zone)
	if err != nil || in.Zone == "" || in.Zone == "Local" {
		refuse(w, problem("Storedit does not know this time zone."))
		return
	}
	if !s.zoning.TryLock() {
		if in.First {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		refuse(w, problem("Dates are still being corrected. Try again in a moment."))
		return
	}
	was := s.zoneName(r.Context())
	if was == in.Zone || was != "" && in.First {
		s.zoning.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	err = s.tx(r.Context(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO settings (name, value) VALUES ('zone', ?), ('zoned', ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value`, in.Zone, was)
		return err
	})
	if err != nil {
		s.zoning.Unlock()
		fail(w, err)
		return
	}
	s.Store.UseZone(to)
	s.going.Add(1)
	go func() {
		defer s.going.Done()
		defer s.zoning.Unlock()
		s.scanMu.Lock() // a scan may still have dates from before in its hands
		s.scanMu.Unlock()
		s.rezone(s.life())
	}()
	w.WriteHeader(http.StatusNoContent)
}

// finishZone goes on with what a restart cut short.
func (s *Server) finishZone(ctx context.Context) {
	if s.zoning.TryLock() {
		defer s.zoning.Unlock()
		s.rezone(ctx)
	}
}

type undated struct {
	Item
	mtime, source, was, to int64
}

// rezone moves the dates that depend on the time zone. Going over them twice does no
// harm: one that has moved is no longer at its old date.
func (s *Server) rezone(ctx context.Context) {
	now := s.zoneName(ctx)
	var before, phones sql.NullString
	if err := s.Store.R.QueryRowContext(ctx, `SELECT (SELECT value FROM settings WHERE name = 'zoned'), (SELECT value FROM settings WHERE name = 'phones')`).Scan(&before, &phones); err != nil || !before.Valid && !phones.Valid {
		return // there is nothing to do
	}
	if !before.Valid {
		before.String = now
	}
	from, err := time.LoadLocation(before.String)
	to, err2 := time.LoadLocation(now)
	if err != nil || err2 != nil {
		return
	}
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (u undated, err error) {
		err = rows.Scan(&u.ID, &u.Root, &u.Dir, &u.disk, &u.Size, &u.Kind, &u.mtime, &u.source, &u.was)
		u.Name = u.disk
		return
	}, `SELECT id, root, dir, name, size, kind, mtime, source, coalesce(own, taken) FROM files WHERE gone = 0 AND (source = 0 OR kind = 2)`)
	if err != nil {
		log.Printf("time zone: %v", err)
		return
	}
	// Those made from other files got their date from them, so they go along with them.
	made := map[int64][][2]int64{} // by what they were made from
	kids, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (k [3]int64, err error) { return k, rows.Scan(&k[0], &k[1], &k[2]) },
		`SELECT source, id, coalesce(own, taken) FROM files WHERE source > 0`)
	if err != nil {
		log.Printf("time zone: %v", err)
		return
	}
	for _, k := range kids {
		made[k[0]] = append(made[k[0]], [2]int64{k[1], k[2]})
	}
	moved, missed := 0, 0
	flush := func(l []undated) error {
		return s.tx(ctx, func(tx *sql.Tx) error {
			q, err := tx.PrepareContext(ctx, `UPDATE files SET taken = CASE WHEN own IS NULL THEN ?1 ELSE taken END, own = CASE WHEN own IS NULL THEN NULL ELSE ?1 END WHERE id = ?2 AND coalesce(own, taken) = ?3`)
			if err != nil {
				return err
			}
			defer q.Close()
			for _, u := range l {
				for todo := []int64{u.ID}; len(todo) > 0; todo = todo[1:] {
					res, err := q.ExecContext(ctx, u.to, todo[0], u.was)
					if err != nil {
						return err
					}
					n, _ := res.RowsAffected()
					moved += int(n)
					for _, k := range made[todo[0]] {
						if k[1] == u.was {
							todo = append(todo, k[0])
						}
					}
					delete(made, todo[0])
				}
			}
			return nil
		})
	}
	var batch []undated
	for _, u := range l {
		if ctx.Err() != nil {
			return
		}
		written := time.Unix(0, u.mtime)
		u.to = store.Wall(written, to).Unix()
		same := u.source == 0 && store.Wall(written, from).Unix() == u.was && u.to != u.was
		if !same && u.Kind != meta.Video {
			continue
		}
		info, err := scan.Info(s.path(u.Item), u.disk, u.Size)
		if unread(err) {
			missed++
			continue
		}
		if !info.Moment.IsZero() { // a phone's video. It was shown in UTC once
			if u.was != info.Moment.Unix() && u.was != store.Wall(info.Moment, from).Unix() {
				continue
			}
			if u.to = info.Taken.Unix(); info.Taken.IsZero() {
				u.to = store.Wall(info.Moment, to).Unix()
			}
			if u.to == u.was {
				continue
			}
		} else if !same || !info.Taken.IsZero() { // a camera's date can be the same as when the file was written
			continue
		}
		if batch = append(batch, u); len(batch) == 500 {
			if err := flush(batch); err != nil {
				log.Printf("time zone: %v", err)
				return
			}
			batch = batch[:0]
		}
	}
	if err := flush(batch); err != nil {
		log.Printf("time zone: %v", err)
		return
	}
	if missed == 0 { // otherwise the disk may be away, and the next start tries again
		if _, err := s.Store.W.ExecContext(ctx, `DELETE FROM settings WHERE name IN ('zoned', 'phones')`); err != nil {
			log.Printf("time zone: %v", err)
		}
	}
	log.Printf("Dates in the time zone %s: %d corrected, %d files could not be read", cmp.Or(now, "UTC"), moved, missed)
	if moved > 0 {
		s.changed()
	}
}

// unread says the file itself could not be opened, not that its header says nothing.
func unread(err error) bool {
	var p *fs.PathError
	return errors.As(err, &p)
}
