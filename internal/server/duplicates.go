package server

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"hash/maphash"
	"log"
	"net/http"
	"runtime"
	"slices"
	"sync"
	"time"

	"storedit/internal/alike"
	"storedit/internal/meta"
	"storedit/internal/store"
)

// Finding files the library has twice. There are two kinds: the same file, by
// size and sample as for backups, and pictures that look the same, such as a
// smaller copy that came back from a chat.
//
//	GET  /api/duplicates                                ->  {checking, groups: [{files, sets, sizes}]}
//	POST /api/duplicates/keep {keep, drop, identical}   ->  {trashed: [ids]}
//	POST /api/duplicates/apart, /together {ids}
//
// It runs after every scan and a little after uploads. What was read of a file is
// kept until the file changes, so a run reads only what is new.

// duplicates is what the last run found. The groups may name files that have
// been trashed since; found leaves those out.
type duplicates struct {
	run     sync.Mutex // one run at a time
	mu      sync.Mutex
	groups  [][]twin
	seen    uint64 // what the groups were made from
	ready   bool
	running int
	timer   *time.Timer
}

type twin struct {
	id, size, mtime, taken, dur, edit, source int64
	root, kind, w, h                          int
	name, key                                 string // key is the size and sample, where another file has the same size
	look                                      alike.Look
	looks                                     bool // whether look says anything
	sum                                       int  // of look
}

const quiet = 30 * time.Second // without an upload, before looking again

// soon looks at new files, and for duplicates, once uploads have been quiet for a while.
func (s *Server) soon() {
	d := &s.twins
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(quiet, func() {
		d.mu.Lock()
		d.timer = nil
		d.mu.Unlock()
		s.going.Go(func() {
			s.learn(s.life())
			s.seek(s.life(), true)
		})
	})
}

// seek looks for duplicates. Without pictures it finds only the same files, which is quick.
func (s *Server) seek(ctx context.Context, pictures bool) {
	d := &s.twins
	d.mu.Lock()
	d.running++
	d.mu.Unlock()
	d.run.Lock()
	start := time.Now()
	n, err := s.compare(ctx, pictures)
	d.run.Unlock()
	d.mu.Lock()
	d.running--
	d.ready = d.ready || pictures && err == nil
	d.mu.Unlock()
	if err != nil && ctx.Err() == nil {
		log.Printf("duplicates: %v", err)
	} else if n > 0 {
		log.Printf("looked for duplicates in %v: %d found", time.Since(start).Round(time.Millisecond), n)
	}
}

// compare gives the number of groups when there was anything new to compare.
func (s *Server) compare(ctx context.Context, pictures bool) (int, error) {
	sizes, err := collect(ctx, s.Store.R, one[int64], `SELECT f.size FROM files f WHERE f.gone = 0 AND f.hidden = 0 AND f.kind < 3 AND f.size > 0 GROUP BY f.size HAVING count(*) > 1`)
	if err != nil {
		return 0, err
	}
	shared := make(map[int64]bool, len(sizes))
	for _, n := range sizes {
		shared[n] = true
	}
	if len(shared) > 0 {
		if _, err := s.sampled(ctx, shared, 0); err != nil {
			return 0, err
		}
	}
	if pictures {
		if err := s.lookAll(ctx); err != nil {
			return 0, err
		}
	}
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (t twin, err error) {
		var sample string
		var look []byte
		var sampled, looked int64
		err = rows.Scan(&t.id, &t.root, &t.name, &t.size, &t.mtime, &t.kind, &t.w, &t.h, &t.dur, &t.taken, &t.edit, &t.source, &sample, &sampled, &look, &looked)
		if sample != "" && sampled == t.mtime && shared[t.size] {
			t.key = fmt.Sprintf("%d %s", t.size, sample)
		}
		if looked == stamp(t.mtime, t.edit) {
			t.look, t.looks = alike.Unpack(look)
		}
		return
	}, `SELECT f.id, f.root, f.name, f.size, f.mtime, f.kind, coalesce(e.w, f.w), coalesce(e.h, f.h), coalesce(nullif(e.dur, 0), f.dur), f.taken, f.edit, f.source,
		f.sample, f.sampled, coalesce(f.look, x''), f.looked
		FROM files f LEFT JOIN edits e ON e.id = f.edit WHERE f.gone = 0 AND f.hidden = 0 AND f.kind < 3 ORDER BY f.id`)
	if err != nil {
		return 0, err
	}
	var sum maphash.Hash
	sum.SetSeed(hashSeed)
	for _, t := range l {
		maphash.WriteComparable(&sum, [7]int64{t.id, t.mtime, t.edit, t.source, int64(t.w), int64(t.h), int64(t.dur)})
		maphash.WriteComparable(&sum, t.key)
		maphash.WriteComparable(&sum, t.looks)
	}
	d, seen := &s.twins, sum.Sum64()
	d.mu.Lock()
	same := d.seen == seen && d.groups != nil
	d.mu.Unlock()
	if same {
		return 0, nil
	}
	groups := grouped(l)
	d.mu.Lock()
	d.groups, d.seen = groups, seen
	d.mu.Unlock()
	return len(groups), ctx.Err()
}

var hashSeed = maphash.MakeSeed()

// lookAll describes every picture that is new, has changed or got another edit, from its thumbnail.
func (s *Server) lookAll(ctx context.Context) error {
	type state struct{ id, looked, mtime, edit int64 }
	all, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (x state, err error) {
		err = rows.Scan(&x.id, &x.looked, &x.mtime, &x.edit)
		return
	}, `SELECT id, looked, mtime, edit FROM files WHERE gone = 0 AND hidden = 0 AND kind < 3`)
	if err != nil {
		return err
	}
	var ids []int64
	for _, x := range all {
		if x.looked != stamp(x.mtime, x.edit) {
			ids = append(ids, x.id)
		}
	}
	for part := range slices.Chunk(ids, 500) {
		todo, err := collect(ctx, s.Store.R, scanItem, items+` WHERE f.id IN (SELECT value FROM json_each(?))`, pack(part))
		if err != nil {
			return err
		}
		looks := make([][]byte, len(todo))
		var wg sync.WaitGroup
		slots := make(chan struct{}, max(1, runtime.NumCPU()/2)) // leave some for people
		for n, i := range todo {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				if ctx.Err() != nil {
					return
				}
				looks[n] = []byte{} // plain or unreadable: not tried again until it changes
				if p, err := s.Thumbs.Get(ctx, s.source(i)); err == nil {
					if l, err := alike.Of(p); err == nil {
						looks[n] = l.Pack()
					}
				}
			})
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.tx(ctx, func(tx *sql.Tx) error {
			for n, i := range todo {
				if _, err := tx.ExecContext(ctx, `UPDATE files SET look = ?, looked = ? WHERE id = ? AND mtime = ? AND edit = ?`, looks[n], stamp(i.MTime, i.Edit), i.ID, i.MTime, i.Edit); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// looksLike says whether two files show the same picture.
func (t *twin) looksLike(o *twin) bool {
	if !t.looks || !o.looks || t.kind != o.kind {
		return false
	}
	if t.source > 0 && (t.source == o.id || t.source == o.source) || o.source > 0 && o.source == t.id {
		return false // converted on purpose
	}
	if t.kind == int(meta.Video) {
		if d := t.dur - o.dur; max(d, -d) > max(500, t.dur/100) {
			return false
		}
	} else if d := t.taken - o.taken; d != 0 && max(d, -d) < 3600 && t.w == o.w && t.h == o.h {
		return false // photos taken in a row look alike too, but are of one size and moments apart
	}
	return t.look.Same(&o.look)
}

func (t *twin) shape() float64 { return float64(max(t.w, 1)) / float64(max(t.h, 1)) }

// grouped puts files together with those that are the same or look it. Each
// member is like the first of its group, so a row of slowly changing pictures
// does not become one large group.
func grouped(l []twin) [][]twin {
	for n := range l {
		l[n].sum = l[n].look.Sum()
	}
	slices.SortStableFunc(l, func(a, b twin) int { return cmp.Compare(a.sum, b.sum) })
	// What decides most pairs, close together in memory: a large library has very many.
	type quick struct {
		sum   int
		shape float64
		look  alike.Look
	}
	all := make([]quick, len(l))
	for n := range l {
		all[n] = quick{l[n].sum, l[n].shape(), l[n].look}
	}
	same := map[string][]int{}
	for n, t := range l {
		if t.key != "" {
			same[t.key] = append(same[t.key], n)
		}
	}
	taken := make([]bool, len(l))
	out := [][]twin{}
	for n := range l {
		if taken[n] {
			continue
		}
		var g []twin
		add := func(k int) {
			taken[k] = true
			g = append(g, l[k])
			for _, o := range same[l[k].key] {
				if !taken[o] {
					taken[o] = true
					g = append(g, l[o])
				}
			}
		}
		add(n)
		if l[n].looks {
			a := &all[n]
			for k := n + 1; k < len(l) && all[k].sum <= a.sum+alike.Drift; k++ {
				b := &all[k]
				if b.shape < a.shape*1.015 && a.shape < b.shape*1.015 && a.look.Same(&b.look) && !taken[k] && l[n].looksLike(&l[k]) {
					add(k)
				}
			}
		}
		if len(g) > 1 {
			slices.SortStableFunc(g, better)
			out = append(out, g)
		}
	}
	return out
}

// better puts the file most worth keeping first.
func better(a, b twin) int {
	yes := func(a, b bool) int {
		if a == b {
			return 0
		} else if a {
			return -1
		}
		return 1
	}
	return cmp.Or(
		yes(a.edit > 0, b.edit > 0),
		yes(meta.IsRAW(a.name), meta.IsRAW(b.name)), // has more in it than its picture shows
		cmp.Compare(b.w*b.h, a.w*a.h),
		yes(meta.IsHEIC(a.name), meta.IsHEIC(b.name)), // smaller than a JPEG made from it, but the original
		cmp.Compare(b.size, a.size),
		yes(a.root == store.Media, b.root == store.Media),
		cmp.Compare(len(a.name), len(b.name)), // before "IMG_1 (2).jpg"
		cmp.Compare(a.id, b.id),
	)
}

func pair(a, b int64) [2]int64 { return [2]int64{min(a, b), max(a, b)} }

type duplicateGroup struct {
	Files []int64 `json:"files"` // the one most worth keeping first
	Sets  []int   `json:"sets"`  // files with the same number are the same file
	Sizes []int64 `json:"sizes"`
}

func (s *Server) listDuplicates(w http.ResponseWriter, r *http.Request) {
	d := &s.twins
	d.mu.Lock()
	groups, checking := d.groups, !d.ready || d.running > 0 || d.timer != nil
	d.mu.Unlock()
	var all []int64
	for _, g := range groups {
		for _, t := range g {
			all = append(all, t.id)
		}
	}
	ctx, db := r.Context(), s.Store.R
	here, err := collect(ctx, db, one[int64], `SELECT f.id FROM json_each(?) j JOIN files f ON f.id = j.value WHERE `+shown, pack(all))
	if err != nil {
		fail(w, err)
		return
	}
	apart, err := collect(ctx, db, func(rows *sql.Rows) (p [2]int64, err error) { err = rows.Scan(&p[0], &p[1]); return }, `SELECT a, b FROM apart`)
	if err != nil {
		fail(w, err)
		return
	}
	shows, no := map[int64]bool{}, map[[2]int64]bool{}
	for _, id := range here {
		shows[id] = true
	}
	for _, p := range apart {
		no[p] = true
	}
	out := []duplicateGroup{}
	for _, g := range groups {
		x := duplicateGroup{}
		sets := map[string]int{}
		for n, t := range g {
			if !shows[t.id] || slices.ContainsFunc(x.Files, func(o int64) bool { return no[pair(o, t.id)] }) {
				continue
			}
			key := cmp.Or(t.key, fmt.Sprint("alone ", n))
			if _, ok := sets[key]; !ok {
				sets[key] = len(sets)
			}
			x.Files, x.Sets, x.Sizes = append(x.Files, t.id), append(x.Sets, sets[key]), append(x.Sizes, t.size)
		}
		if len(x.Files) > 1 {
			out = append(out, x)
		}
	}
	// Those sure to be the same come first, then the newest.
	slices.SortStableFunc(out, func(a, b duplicateGroup) int {
		return cmp.Or(cmp.Compare(min(slices.Max(a.Sets), 1), min(slices.Max(b.Sets), 1)), cmp.Compare(slices.Max(b.Files), slices.Max(a.Files)))
	})
	reply(w, map[string]any{"checking": checking, "groups": out})
}

// takeOver moves files to the trash and gives another one their place in albums,
// tags, favourites and share links. It also gets a description, if it has none.
func takeOver(ctx context.Context, tx *sql.Tx, keep int64, list string) error {
	for _, q := range []string{
		`INSERT OR IGNORE INTO favourites (user, file) SELECT user, ?1 FROM favourites WHERE file IN (SELECT value FROM json_each(?2))`,
		`INSERT OR IGNORE INTO album_files (album, file) SELECT album, ?1 FROM album_files WHERE file IN (SELECT value FROM json_each(?2))`,
		`INSERT OR IGNORE INTO tag_files (tag, file) SELECT tag, ?1 FROM tag_files WHERE file IN (SELECT value FROM json_each(?2))`,
		`UPDATE files SET note = coalesce((SELECT note FROM files WHERE note <> '' AND id IN (SELECT value FROM json_each(?2)) ORDER BY id LIMIT 1), '') WHERE id = ?1 AND note = ''`,
		`INSERT OR IGNORE INTO share_files (share, file, pos) SELECT share, ?1, min(pos) FROM share_files WHERE file IN (SELECT value FROM json_each(?2)) GROUP BY share`,
		`UPDATE files SET trashed = unixepoch() WHERE trashed = 0 AND id <> ?1 AND id IN (SELECT value FROM json_each(?2))`,
	} {
		if _, err := tx.ExecContext(ctx, q, keep, list); err != nil {
			return err
		}
	}
	return nil
}

// keepOne moves the others to the trash. The one kept takes over their albums,
// tags, favourites and places in share links.
func (s *Server) keepOne(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep      int64
		Drop      []int64
		Identical bool // only those that are the same to the last byte, and were not edited
	}
	if !read(w, r, &in) {
		return
	}
	if slices.Contains(in.Drop, in.Keep) || len(in.Drop) == 0 {
		refuse(w, problem("Pick one file to keep and at least one other."))
		return
	}
	ctx := context.WithoutCancel(r.Context()) // not halfway
	find := func(ids ...int64) ([]Item, error) {
		return collect(ctx, s.Store.R, scanItem, items+` WHERE `+shown+` AND f.id IN (SELECT value FROM json_each(?))`, pack(ids))
	}
	keep, err := find(in.Keep)
	if err != nil {
		fail(w, err)
		return
	}
	if len(keep) == 0 {
		http.Error(w, "The file to keep is no longer in the library.", http.StatusConflict)
		return
	}
	drop, err := find(in.Drop...)
	if err != nil {
		fail(w, err)
		return
	}
	ids := []int64{}
	for _, i := range drop {
		if !in.Identical || i.Edit == 0 && i.Size == keep[0].Size && equal(s.path(keep[0]), s.path(i)) {
			ids = append(ids, i.ID)
		}
	}
	list := pack(ids)
	err = s.tx(ctx, func(tx *sql.Tx) error { return takeOver(ctx, tx, in.Keep, list) })
	if err != nil {
		fail(w, err)
		return
	}
	s.changed(ids...)
	reply(w, map[string]any{"trashed": ids})
}

// apart remembers that files are not duplicates of each other, or forgets it.
func (s *Server) apart(on bool) http.HandlerFunc {
	q := `DELETE FROM apart WHERE a IN (SELECT value FROM json_each(?1)) AND b IN (SELECT value FROM json_each(?1))`
	if on {
		q = `INSERT OR IGNORE INTO apart (a, b) SELECT x.id, y.id FROM files x JOIN files y ON x.id < y.id
			WHERE x.id IN (SELECT value FROM json_each(?1)) AND y.id IN (SELECT value FROM json_each(?1))`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if l, ok := s.ids(w, r); ok {
			s.exec(w, r, q, l)
		}
	}
}
