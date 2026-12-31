package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
)

// The library is one list of every file. A page that already has it asks only for what is
// different since then. The server remembers which files the last changes were about, and not
// what they looked like. When it cannot say what is different, it sends the whole list, so a
// page never depends on it.
//
//	GET /api/library             ->  a Library, with an etag
//	GET /api/library?since=etag  ->  {"tag", "gone": [ids], "set": Library}, or a Library as above

// Library is column-shaped: one array per field. For 50,000 files that is
// several times smaller and faster to parse than an array of objects.
type Library struct {
	ID    []int64  `json:"id"`
	Taken []int64  `json:"t"` // unix seconds, newest first
	Ratio []int    `json:"r"` // width / height * 1000
	Kind  []int    `json:"k"` // 1 photo, 2 video
	Dur   []int64  `json:"d"` // tenths of a second
	Dir   []int    `json:"f"` // index into Dirs
	Ver   []int64  `json:"v"` // changes when the file does
	Dirs  []string `json:"dirs"`
}

// listed is the library as it was put together at one moment.
type listed struct {
	Library
	etag  string
	once  sync.Once // most changes are asked for as a step, so the whole answer is only made when needed
	whole pressed
	err   error
}

// step is one change of the library. had: whether the file was in it before.
type step struct {
	from string // the etag from before
	had  map[int64]bool
}

const mostSteps = 20_000 // files in all steps together. Beyond that, the whole list is not much more

func (s *Server) tag() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.library == nil {
		return ""
	}
	return s.library.etag
}

// news is which files changed since the library was put together.
type news struct {
	mu  sync.Mutex
	all bool // or it is not known which
	ids map[int64]bool
}

const mostNews = 500 // files that are looked up one by one. Beyond that, reading them all is as quick

func (n *news) add(ids []int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.all = n.all || len(ids) == 0 || len(n.ids)+len(ids) > mostNews; n.all {
		n.ids = nil
		return
	}
	if n.ids == nil {
		n.ids = map[int64]bool{}
	}
	for _, id := range ids {
		n.ids[id] = true
	}
}

func (n *news) take() (ids map[int64]bool, all bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	ids, all = n.ids, n.all
	n.ids, n.all = nil, false
	return
}

// Reload puts the library together again for the next visitor.
func (s *Server) Reload(ctx context.Context) error { return s.reload(ctx, true) }

// reload reads only the files that changed, unless whole is set or nobody said which those are.
func (s *Server) reload(ctx context.Context, whole bool) error {
	s.making.Lock()
	defer s.making.Unlock()
	s.stale.Store(false) // before the news is taken, so that what comes in now is for the next time
	ids, all := s.news.take()
	s.mu.RLock()
	was := s.library
	s.mu.RUnlock()
	whole = whole || all || was == nil
	if !whole && len(ids) == 0 { // someone else was first
		return nil
	}
	var l Library
	var err error
	if whole {
		l, err = s.list(ctx, shown)
	} else if l, err = s.list(ctx, shown+` AND f.id IN (SELECT value FROM json_each(?))`, pack(slices.Collect(maps.Keys(ids)))); err == nil {
		l = was.with(ids, l)
	}
	if err != nil {
		s.news.add(nil)
		s.stale.Store(true)
		return err
	}
	now := &listed{Library: l, etag: l.hash()}
	if was != nil && was.etag == now.etag {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.library = now
	if was == nil {
		return nil
	}
	s.steps = append(s.steps, step{was.etag, was.differs(&now.Library)})
	n := 0
	for i := len(s.steps) - 1; i >= 0; i-- {
		if n += len(s.steps[i].had) + 1; n > mostSteps {
			s.steps = slices.Clone(s.steps[i+1:])
			break
		}
	}
	return nil
}

func (s *Server) getLibrary(w http.ResponseWriter, r *http.Request) {
	if s.stale.Load() || s.tag() == "" {
		if err := s.reload(context.WithoutCancel(r.Context()), false); err != nil {
			fail(w, err)
			return
		}
	}
	s.mu.RLock()
	l, steps := s.library, s.steps
	s.mu.RUnlock()
	since := r.URL.Query().Get("since")
	had, ok := map[int64]bool{}, since == l.etag
	// The library can have been the same twice. The shortest way is enough.
	for i := len(steps) - 1; i >= 0 && !ok; i-- {
		maps.Copy(had, steps[i].had) // the oldest has the last word on what the page has
		ok = steps[i].from == since
	}
	if !ok {
		l.send(w, r)
		return
	}
	gone, set := l.only(had)
	b, err := press(struct {
		Tag  string  `json:"tag"`
		Gone []int64 `json:"gone"`
		Set  Library `json:"set"`
	}{l.etag, gone, set})
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	b.write(w)
}

// with gives the list with the files of ids taken out, and those of set put in.
func (l *Library) with(ids map[int64]bool, set Library) Library {
	out, seen := none(), map[string]int{}
	out.grow(len(l.ID) + len(set.ID))
	put := func(from *Library, folders []int, i int) {
		d := folders[from.Dir[i]]
		if d < 0 { // folders are numbered in the order they come up, as in a list that was read
			name := from.Dirs[from.Dir[i]]
			var ok bool
			if d, ok = seen[name]; !ok {
				d = len(out.Dirs)
				seen[name] = d
				out.Dirs = append(out.Dirs, name)
			}
			folders[from.Dir[i]] = d
		}
		out.add(from.ID[i], from.Taken[i], from.Ratio[i], from.Kind[i], from.Dur[i], d, from.Ver[i])
	}
	old, fresh := slices.Repeat([]int{-1}, len(l.Dirs)), slices.Repeat([]int{-1}, len(set.Dirs))
	n := 0
	for i, id := range l.ID {
		if ids[id] {
			continue
		}
		for ; n < len(set.ID) && cmp.Or(cmp.Compare(set.Taken[n], l.Taken[i]), cmp.Compare(set.ID[n], id)) > 0; n++ {
			put(&set, fresh, n)
		}
		put(l, old, i)
	}
	for ; n < len(set.ID); n++ {
		put(&set, fresh, n)
	}
	return out
}

func (l *listed) send(w http.ResponseWriter, r *http.Request) {
	l.once.Do(func() {
		l.whole, l.err = press(l.Library)
		l.whole.etag = l.etag
	})
	if l.err != nil {
		fail(w, l.err)
		return
	}
	l.whole.send(w, r)
}

// hash says what is in the list, so that it is the same after a restart.
func (l *Library) hash() string {
	h := sha256.New()
	fmt.Fprint(h, "library 1 ", len(l.ID), " ") // another number when what is sent looks different
	b := make([]byte, 0, len(l.ID)*49)
	for i := range l.ID {
		b = binary.LittleEndian.AppendUint64(b, uint64(l.ID[i]))
		b = binary.LittleEndian.AppendUint64(b, uint64(l.Taken[i]))
		b = binary.LittleEndian.AppendUint64(b, uint64(l.Ratio[i]))
		b = binary.LittleEndian.AppendUint64(b, uint64(l.Dur[i]))
		b = binary.LittleEndian.AppendUint64(b, uint64(l.Dir[i]))
		b = binary.LittleEndian.AppendUint64(b, uint64(l.Ver[i]))
		b = append(b, byte(l.Kind[i]))
	}
	h.Write(b)
	json.NewEncoder(h).Encode(l.Dirs)
	return fmt.Sprintf(`"%x"`, h.Sum(nil))
}

// differs gives the files that are not the same in both, and whether each was in l.
func (l *Library) differs(now *Library) map[int64]bool {
	had, dirs := map[int64]bool{}, make(map[string]int, len(now.Dirs))
	for i, d := range now.Dirs {
		dirs[d] = i
	}
	same := make([]int, len(l.Dirs)) // where each folder is now
	for i, d := range l.Dirs {
		if n, ok := dirs[d]; ok {
			same[i] = n
		} else {
			same[i] = -1
		}
	}
	a, b := 0, 0
	for a < len(l.ID) || b < len(now.ID) {
		first := 1 // over 0 if the next one of l comes first, as both are in the same order
		if a == len(l.ID) {
			first = -1
		} else if b < len(now.ID) {
			first = cmp.Or(cmp.Compare(l.Taken[a], now.Taken[b]), cmp.Compare(l.ID[a], now.ID[b]))
		}
		switch {
		case first > 0:
			had[l.ID[a]] = true
			a++
		case first < 0:
			if !had[now.ID[b]] { // with another date it was seen already, or will be
				had[now.ID[b]] = false
			}
			b++
		default:
			if l.Ratio[a] != now.Ratio[b] || l.Kind[a] != now.Kind[b] || l.Dur[a] != now.Dur[b] || l.Ver[a] != now.Ver[b] || same[l.Dir[a]] != now.Dir[b] {
				had[l.ID[a]] = true
			}
			a, b = a+1, b+1
		}
	}
	return had
}

// only gives the files of had as they are now, and the ones that went.
func (l *Library) only(had map[int64]bool) (gone []int64, set Library) {
	gone, set = []int64{}, none()
	if len(had) == 0 {
		return gone, set
	}
	left, seen := maps.Clone(had), map[int]int{}
	for i, id := range l.ID {
		if _, ok := had[id]; !ok {
			continue
		}
		delete(left, id)
		d, ok := seen[l.Dir[i]]
		if !ok {
			d = len(set.Dirs)
			seen[l.Dir[i]] = d
			set.Dirs = append(set.Dirs, l.Dirs[l.Dir[i]])
		}
		set.add(id, l.Taken[i], l.Ratio[i], l.Kind[i], l.Dur[i], d, l.Ver[i])
	}
	for id, was := range left {
		if was { // or it came and went since
			gone = append(gone, id)
		}
	}
	slices.Sort(gone)
	return gone, set
}

func none() Library {
	return Library{ID: []int64{}, Taken: []int64{}, Ratio: []int{}, Kind: []int{}, Dur: []int64{}, Dir: []int{}, Ver: []int64{}, Dirs: []string{}}
}

func (l *Library) add(id, taken int64, ratio, kind int, dur int64, dir int, ver int64) {
	l.ID, l.Taken, l.Ratio = append(l.ID, id), append(l.Taken, taken), append(l.Ratio, ratio)
	l.Kind, l.Dur, l.Dir, l.Ver = append(l.Kind, kind), append(l.Dur, dur), append(l.Dir, dir), append(l.Ver, ver)
}

func (l *Library) grow(n int) {
	l.ID, l.Taken, l.Ratio = slices.Grow(l.ID, n), slices.Grow(l.Taken, n), slices.Grow(l.Ratio, n)
	l.Kind, l.Dur, l.Dir, l.Ver = slices.Grow(l.Kind, n), slices.Grow(l.Dur, n), slices.Grow(l.Dir, n), slices.Grow(l.Ver, n)
}

func (s *Server) build(ctx context.Context, which string) (pressed, error) {
	l, err := s.list(ctx, which)
	if err != nil {
		return pressed{}, err
	}
	return press(l)
}

func (s *Server) list(ctx context.Context, which string, args ...any) (Library, error) {
	l := none()
	rows, err := s.Store.R.QueryContext(ctx, `SELECT f.id, f.root, f.taken, coalesce(e.w, f.w), coalesce(e.h, f.h), f.kind,
		coalesce(nullif(e.dur, 0), f.dur), CASE WHEN f.locked > 0 THEN '' ELSE f.dir END, f.mtime, f.edit, f.locked FROM files f LEFT JOIN edits e ON e.id = f.edit WHERE `+which+` ORDER BY f.taken DESC, f.id DESC`, args...)
	if err != nil {
		return l, err
	}
	defer rows.Close()
	seen := map[string]int{}
	for rows.Next() {
		var id, taken, dur, mtime, edit, locked int64
		var w, h, root, kind int
		var dir string
		if err := rows.Scan(&id, &root, &taken, &w, &h, &kind, &dur, &dir, &mtime, &edit, &locked); err != nil {
			return l, err
		}
		if locked == 0 {
			dir = shownDir(root, dir)
		}
		ratio := 1500
		if w > 0 && h > 0 {
			ratio = min(max(w*1000/h, 300), 4000)
		}
		d, ok := seen[dir]
		if !ok {
			d = len(l.Dirs)
			seen[dir] = d
			l.Dirs = append(l.Dirs, dir)
		}
		l.add(id, taken, ratio, kind, dur/100, d, stamp(mtime, edit))
	}
	return l, rows.Err()
}
