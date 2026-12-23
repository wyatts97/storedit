// Package store keeps the index, accounts and everything people add to their
// files in SQLite. Files can be found again by scanning; tags, albums and
// accounts cannot, so writes are made to survive a power cut.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	W, R *sql.DB
	Path string

	mu   sync.Mutex
	eye  *sql.Conn // only looks whether something changed
	eyes int64     // how many there were

	zone atomic.Pointer[time.Location] // see zone.go
}

// Version is another one after every change to the database.
type Version [2]int64

// Version does not wait for whoever is writing.
func (s *Store) Version() (v Version, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.eye == nil {
		if s.eye, err = s.R.Conn(context.Background()); err != nil {
			s.eye = nil
			return v, err
		}
		s.eyes++ // what two connections say cannot be compared
	}
	v[0] = s.eyes
	if err = s.eye.QueryRowContext(context.Background(), `PRAGMA data_version`).Scan(&v[1]); err != nil {
		s.eye.Close()
		s.eye = nil
	}
	return v, err
}

// Where a file lives.
const (
	Media   = 0 // the owner's folder, only ever read
	Uploads = 1 // Storedit's own folder
	Locked  = 2 // .locked in there: see files.locked
)

const files = `
CREATE TABLE files (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- never reused: saved projects point at files by id
  root INTEGER NOT NULL DEFAULT 0,
  dir TEXT NOT NULL, name TEXT NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL,
  kind INTEGER NOT NULL,
  w INTEGER NOT NULL DEFAULT 0, h INTEGER NOT NULL DEFAULT 0,
  orient INTEGER NOT NULL DEFAULT 1, dur INTEGER NOT NULL DEFAULT 0,
  taken INTEGER NOT NULL,
  trashed INTEGER NOT NULL DEFAULT 0, -- when it was moved to the trash
  gone INTEGER NOT NULL DEFAULT 0,    -- when a scan stopped finding it; kept a while so its tags survive
  UNIQUE (root, dir, name)
);`

const projects = `
CREATE TABLE IF NOT EXISTS projects (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, body BLOB NOT NULL, updated INTEGER NOT NULL
);`

const rest = `
CREATE INDEX files_taken ON files (taken DESC, id DESC);
CREATE TABLE users (
  id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  pass TEXT NOT NULL, admin INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL
);
CREATE TABLE sessions (
  hash BLOB PRIMARY KEY, user INTEGER NOT NULL REFERENCES users ON DELETE CASCADE, used INTEGER NOT NULL
) WITHOUT ROWID;
CREATE TABLE favourites (
  user INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
  file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE, PRIMARY KEY (user, file)
) WITHOUT ROWID;
CREATE INDEX favourites_file ON favourites (file);
CREATE TABLE albums (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE, created INTEGER NOT NULL);
CREATE TABLE album_files (
  album INTEGER NOT NULL REFERENCES albums ON DELETE CASCADE,
  file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE, PRIMARY KEY (album, file)
) WITHOUT ROWID;
CREATE INDEX album_files_file ON album_files (file);
CREATE TABLE tags (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE);
CREATE TABLE tag_files (
  tag INTEGER NOT NULL REFERENCES tags ON DELETE CASCADE,
  file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE, PRIMARY KEY (tag, file)
) WITHOUT ROWID;
CREATE INDEX tag_files_file ON tag_files (file);
CREATE TABLE uploads (
  id TEXT PRIMARY KEY, user INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
  name TEXT NOT NULL, size INTEGER NOT NULL, modified INTEGER NOT NULL, created INTEGER NOT NULL,
  UNIQUE (user, name, size, modified)
);`

// Version 2: edits. Each is a list of settings; the file itself stays as it was.
const editing = `
ALTER TABLE files ADD COLUMN edit INTEGER NOT NULL DEFAULT 0; -- the one shown, 0 for the original
CREATE TABLE edits (
  id INTEGER PRIMARY KEY AUTOINCREMENT, file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  body TEXT NOT NULL, by TEXT NOT NULL, made INTEGER NOT NULL,
  w INTEGER NOT NULL DEFAULT 0, h INTEGER NOT NULL DEFAULT 0, dur INTEGER NOT NULL DEFAULT 0, -- afterwards
  ext TEXT NOT NULL DEFAULT '' -- videos: the kind of file that was made
);
CREATE INDEX edits_file ON edits (file);
CREATE TABLE jobs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  edit INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL, name TEXT NOT NULL, error TEXT NOT NULL DEFAULT ''
);`

// Version 3: names people give files, converted copies, rules and share links.
const sharing = `
ALTER TABLE files ADD COLUMN label TEXT NOT NULL DEFAULT '';    -- the name people gave it; empty for its own
ALTER TABLE files ADD COLUMN source INTEGER NOT NULL DEFAULT 0; -- the file this was made from
CREATE INDEX files_source ON files (source) WHERE source > 0;
ALTER TABLE jobs ADD COLUMN low INTEGER NOT NULL DEFAULT 0;     -- higher comes later
CREATE TABLE settings (name TEXT PRIMARY KEY, value TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE rules (
  id INTEGER PRIMARY KEY AUTOINCREMENT, kind INTEGER NOT NULL, over INTEGER NOT NULL, -- files of this kind above this many bytes
  body TEXT NOT NULL, album TEXT NOT NULL DEFAULT '', since INTEGER NOT NULL -- only files with a higher id
);
CREATE TABLE rule_files ( -- what a rule has dealt with, so that a deleted copy is not made again
  rule INTEGER NOT NULL REFERENCES rules ON DELETE CASCADE,
  file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE, PRIMARY KEY (rule, file)
) WITHOUT ROWID;
CREATE INDEX rule_files_file ON rule_files (file);
CREATE TABLE shares (
  id INTEGER PRIMARY KEY AUTOINCREMENT, token TEXT NOT NULL UNIQUE, name TEXT NOT NULL DEFAULT '',
  album INTEGER REFERENCES albums ON DELETE CASCADE, -- shows whatever is in it; otherwise see share_files
  pass TEXT NOT NULL DEFAULT '', ends INTEGER NOT NULL DEFAULT 0, originals INTEGER NOT NULL DEFAULT 0,
  by TEXT NOT NULL, made INTEGER NOT NULL, views INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE share_files (
  share INTEGER NOT NULL REFERENCES shares ON DELETE CASCADE,
  file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE, pos INTEGER NOT NULL, PRIMARY KEY (share, file)
) WITHOUT ROWID;
CREATE INDEX share_files_file ON share_files (file);`

// studio is the kind of project: 1 a video, 2 a design. Those with 0 are from
// OpenReel, the editor before the studio: they are kept, but nothing opens them any more.
// rev goes up with every save, so that two windows cannot overwrite each other.
const studio = `
ALTER TABLE projects ADD COLUMN studio INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN rev INTEGER NOT NULL DEFAULT 0;`

// Version 5: files the library does not show, such as the moving part of a live photo,
// and which files were copied from another app. A file deleted later keeps its row, so
// importing again does not bring it back.
const hiding = `
ALTER TABLE files ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0; -- 1 part of a live photo
CREATE TABLE imported (source TEXT NOT NULL, ref TEXT NOT NULL, file INTEGER NOT NULL, PRIMARY KEY (source, ref)) WITHOUT ROWID;`

// Version 6: backing up phones. An upload is found again by a sample of its
// first and last bytes, or, from pages older than this, by its name and date.
// A file keeps the same sample, with the mtime it was taken at, so asking whether
// the library has a file reads it only once.
const backup = `
ALTER TABLE uploads RENAME TO uploads_old;
CREATE TABLE uploads (
  id TEXT PRIMARY KEY, user INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
  name TEXT NOT NULL, size INTEGER NOT NULL, modified INTEGER NOT NULL, created INTEGER NOT NULL,
  key TEXT NOT NULL,
  UNIQUE (user, size, key)
);
INSERT INTO uploads (id, user, name, size, modified, created, key)
  SELECT id, user, name, size, modified, created, 'n:' || name || ':' || modified FROM uploads_old;
DROP TABLE uploads_old;
ALTER TABLE files ADD COLUMN sample TEXT NOT NULL DEFAULT '';
ALTER TABLE files ADD COLUMN sampled INTEGER NOT NULL DEFAULT 0;
CREATE INDEX files_size ON files (size);`

// Version 7: finding duplicates. A file keeps what its picture looks like (see package
// alike), with the version of the file and edit it was taken from. apart holds pairs that
// someone said are not duplicates, with the lower id first.
const alike = `
ALTER TABLE files ADD COLUMN look BLOB;
ALTER TABLE files ADD COLUMN looked INTEGER NOT NULL DEFAULT -1;
CREATE TABLE apart (
  a INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  b INTEGER NOT NULL REFERENCES files ON DELETE CASCADE, PRIMARY KEY (a, b)
) WITHOUT ROWID;
CREATE INDEX apart_b ON apart (b);`

// Version 8: compressed files that took the place of their originals. until is when
// such an original, waiting in the trash, is deleted for good. replaced remembers it
// after that: projects still point at its id, and a phone still has the same file.
const compressed = `
ALTER TABLE files ADD COLUMN until INTEGER NOT NULL DEFAULT 0;
CREATE TABLE replaced (
  was INTEGER PRIMARY KEY, file INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  size INTEGER NOT NULL, sample TEXT NOT NULL
);
CREATE INDEX replaced_file ON replaced (file);
CREATE INDEX replaced_size ON replaced (size);`

// Version 9: automatic tags. made says what Storedit did to make the file, as bits: 1 its
// edit was finalized, 2 compressed, 4 a copy with an edit. hdr was read when the file and
// its edit had the stamp hdrat.
const automatic = `
ALTER TABLE files ADD COLUMN made INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN hdr INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN hdrat INTEGER NOT NULL DEFAULT -1;
UPDATE files SET made = 4 WHERE source > 0 AND dir = 'Edited';`

// taken is the date a file is shown under. When someone sets another, own keeps the
// one the file itself gives, to go back to, and scans leave taken alone.
const dating = `ALTER TABLE files ADD COLUMN own INTEGER;`

// Version 11: the size and length of .mkv and .webm files are read from their headers.
// An orient of 0 makes the next scan read a file again, once.
const matroska = `UPDATE files SET orient = 0 WHERE kind = 2 AND w = 0 AND (name LIKE '%.mkv' OR name LIKE '%.webm');`

// Version 12: who made an album, link or project, as only they and admins can delete it.
// 0 if that is not known. device is what someone is signed in on.
const owning = `
ALTER TABLE albums ADD COLUMN owner INTEGER NOT NULL DEFAULT 0;
ALTER TABLE shares ADD COLUMN owner INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN owner INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN device TEXT NOT NULL DEFAULT '';
UPDATE shares SET owner = coalesce((SELECT id FROM users WHERE name = shares.by), 0);`

// Version 13: locked albums. locked is whose album a file is in, and back the place it came
// from. pin is kept like a password, and empty until someone chooses one.
const locking = `
ALTER TABLE files ADD COLUMN locked INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN back TEXT NOT NULL DEFAULT '';
CREATE INDEX files_locked ON files (locked) WHERE locked > 0;
ALTER TABLE users ADD COLUMN pin TEXT NOT NULL DEFAULT '';
ALTER TABLE uploads ADD COLUMN locked INTEGER NOT NULL DEFAULT 0;`

// Version 14: private albums, upload links and passkeys. files.private is which of their owner's
// private albums a locked file is in, or 0 for the one behind a PIN.
const receiving = `
CREATE TABLE private (
  id INTEGER PRIMARY KEY AUTOINCREMENT, owner INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
  name TEXT NOT NULL COLLATE NOCASE, created INTEGER NOT NULL, UNIQUE (owner, name)
);
ALTER TABLE files ADD COLUMN private INTEGER NOT NULL DEFAULT 0;
CREATE TABLE inlets ( -- links that others send files with
  id INTEGER PRIMARY KEY AUTOINCREMENT, token TEXT NOT NULL UNIQUE, name TEXT NOT NULL DEFAULT '',
  owner INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
  album INTEGER REFERENCES albums ON DELETE SET NULL, -- where the files go besides the library
  private INTEGER REFERENCES private ON DELETE CASCADE, -- where they go instead of it
  pass TEXT NOT NULL DEFAULT '', ends INTEGER NOT NULL DEFAULT 0, made INTEGER NOT NULL,
  most INTEGER NOT NULL DEFAULT 0, -- bytes in all, 0 for no limit
  files INTEGER NOT NULL DEFAULT 0, bytes INTEGER NOT NULL DEFAULT 0, last INTEGER NOT NULL DEFAULT 0 -- what arrived, and when
);
ALTER TABLE uploads ADD COLUMN private INTEGER NOT NULL DEFAULT 0;
ALTER TABLE uploads ADD COLUMN inlet INTEGER REFERENCES inlets ON DELETE CASCADE;
CREATE TABLE passkeys (
  id INTEGER PRIMARY KEY AUTOINCREMENT, user INTEGER NOT NULL REFERENCES users ON DELETE CASCADE,
  cred BLOB NOT NULL UNIQUE, key BLOB NOT NULL, site TEXT NOT NULL, -- the host name it works on
  count INTEGER NOT NULL, name TEXT NOT NULL, made INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX passkeys_user ON passkeys (user);`

// Version 15: videos of phones show the time where they were made, not UTC. The files that are
// there already are looked at once: see server/zone.go. In a new database there is nothing to do.
const phones = `
INSERT OR REPLACE INTO settings (name, value) SELECT 'phones', 'due' WHERE EXISTS (SELECT 1 FROM files);`

// Version 16: what people wrote about a file. noted says that Immich's description was brought over
// already, so that importing again leaves alone what was changed or emptied since.
const describing = `
ALTER TABLE files ADD COLUMN note TEXT NOT NULL DEFAULT '';
ALTER TABLE imported ADD COLUMN noted INTEGER NOT NULL DEFAULT 0;`

const version = 16

// migrate brings an older database up to date, or fills a new one.
func migrate(ctx context.Context, db *sql.DB, path string) error {
	var have, old int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&have); err != nil {
		return err
	}
	if have > version {
		return fmt.Errorf("the database is from a newer version of Storedit (%d, this one knows %d)", have, version)
	}
	if have == version {
		return nil
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'files'`).Scan(&old); err != nil {
		return err
	}
	if old > 0 { // there is no way back from an update
		if err := MakeCopy(ctx, path, "update"); err != nil {
			return fmt.Errorf("the database has to be updated, but could not be copied first, so nothing was changed: %w", err)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	later := []string{editing, sharing, studio, hiding, backup, alike, compressed, automatic, dating, matroska, owning, locking, receiving, phones, describing} // versions 2 to 16
	steps := append([]string{files, projects, rest}, later...)
	if have > 0 {
		steps = later[have-1:]
	} else if old > 0 {
		steps = append([]string{`ALTER TABLE files RENAME TO files_old`, files,
			`INSERT INTO files (id, dir, name, size, mtime, kind, w, h, orient, dur, taken)
				SELECT id, dir, name, size, mtime, kind, w, h, orient, dur, taken FROM files_old`,
			`DROP TABLE files_old`, projects, rest}, later...)
	}
	for _, q := range append(steps, fmt.Sprintf(`PRAGMA user_version = %d`, version)) {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("updating the database: %w", err)
		}
	}
	return tx.Commit()
}

func Open(path string) (*Store, error) {
	q := url.Values{"_pragma": {
		"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(FULL)", "foreign_keys(1)",
		"cache_size(-32000)", "mmap_size(268435456)", "temp_store(MEMORY)",
	}}
	dsn := "file:" + filepath.ToSlash(path) + "?" + q.Encode()
	w, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1) // SQLite has one writer; queue here rather than retry there
	if err := migrate(context.Background(), w, path); err != nil {
		w.Close()
		return nil, err
	}
	r, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(runtime.NumCPU() + 1) // one is the eye
	r.SetMaxIdleConns(runtime.NumCPU())
	s := &Store{W: w, R: r, Path: path}
	return s, s.loadZone()
}

func (s *Store) Close() {
	s.mu.Lock()
	if s.eye != nil {
		s.eye.Close()
		s.eye = nil
	}
	s.mu.Unlock()
	s.R.Close()
	s.W.Close()
}
