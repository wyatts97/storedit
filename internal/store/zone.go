package store

import (
	"database/sql"
	"errors"
	"time"
	_ "time/tzdata" // small containers have none
)

// Dates in the index are what a clock showed, kept as if it were UTC. A camera writes that in
// its photos. Of a file without a date only the moment it was written is known, and what the
// clock showed then depends on the time zone. The same goes for videos of phones that only say UTC. The setting "zone" has its name. Without it, it is UTC.

func (s *Store) loadZone() error {
	var name string
	err := s.R.QueryRow(`SELECT value FROM settings WHERE name = 'zone'`).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	at, err := time.LoadLocation(name)
	if err != nil { // not one this version knows
		at = time.UTC
	}
	s.zone.Store(at)
	return nil
}

// UseZone is for the files that come from now on.
func (s *Store) UseZone(at *time.Location) { s.zone.Store(at) }

// Wall is what the clock on the wall showed at a moment.
func (s *Store) Wall(t time.Time) time.Time { return Wall(t, s.zone.Load()) }

func Wall(t time.Time, at *time.Location) time.Time {
	t = t.In(at)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// Moment is when the clock on the wall showed this.
func (s *Store) Moment(wall time.Time) time.Time {
	t := wall.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, s.zone.Load())
}
