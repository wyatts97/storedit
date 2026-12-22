package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	digest "hash"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Backing up a phone. A phone picks thousands of files at once, and picks them
// all again after it was interrupted, so it first asks which ones are here.
//
//	POST /api/uploads/have [{size, sample}]  ->  {file: [id or 0], offset: [bytes]}
//
// A sample is the SHA-256 of a file's first and last 64 KB, or of all of it when
// it is smaller than that. The same size and sample is taken as the same file.

const edge = 64 << 10

// AtOnce is how many files one question may ask about.
const atOnce = 2000

var isSample = regexp.MustCompile(`^[0-9a-f]{64}$`)

// sample reads the start and end of a file.
func sample(p string, size int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if size <= 2*edge {
		_, err = io.Copy(h, io.NewSectionReader(f, 0, size))
	} else if _, err = io.Copy(h, io.NewSectionReader(f, 0, edge)); err == nil {
		_, err = io.Copy(h, io.NewSectionReader(f, size-edge, edge))
	}
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// keyOf is how an upload is found again: by its sample, or, from pages that
// send none, by its name and date.
func keyOf(sample, name string, modified int64) string {
	if sample != "" {
		return "s:" + sample
	}
	return fmt.Sprintf("n:%s:%d", name, modified)
}

func (s *Server) haveUploads(w http.ResponseWriter, r *http.Request) {
	var in []struct {
		Size   int64
		Sample string
	}
	if !read(w, r, &in) {
		return
	}
	if len(in) > atOnce {
		http.Error(w, fmt.Sprintf("Ask about at most %d files at a time.", atOnce), http.StatusRequestEntityTooLarge)
		return
	}
	ctx := r.Context()
	sizes := map[int64]bool{}
	for _, x := range in {
		if x.Size > 0 && isSample.MatchString(x.Sample) {
			sizes[x.Size] = true
		}
	}
	have, err := s.sampled(ctx, sizes, who(r).ID)
	if err == nil {
		err = s.compressedFrom(ctx, sizes, who(r).ID, have)
	}
	if err != nil {
		fail(w, err)
		return
	}
	sent := map[string]string{} // size and sample: upload id
	type part struct {
		id, key string
		size    int64
	}
	parts, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (p part, err error) { err = rows.Scan(&p.id, &p.key, &p.size); return },
		`SELECT id, key, size FROM uploads WHERE user = ? AND key LIKE 's:%'`, who(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	for _, p := range parts {
		sent[fmt.Sprintf("%d %s", p.size, p.key[2:])] = p.id
	}
	out := struct {
		File   []int64 `json:"file"`
		Offset []int64 `json:"offset"`
	}{make([]int64, len(in)), make([]int64, len(in))}
	for n, x := range in {
		k := fmt.Sprintf("%d %s", x.Size, x.Sample)
		if out.File[n] = have[k]; out.File[n] > 0 {
			continue
		}
		if id, ok := sent[k]; ok {
			if fi, err := os.Stat(s.partial(id)); err == nil {
				out.Offset[n] = fi.Size()
			}
		}
	}
	reply(w, out)
}

// sampled finds the samples of every file of these sizes, reading those not
// read since they last changed. The answer goes from size and sample to file. Files
// deleted for good are left out, even if the media folder still has them, and so are
// those that someone else than user has locked.
func (s *Server) sampled(ctx context.Context, sizes map[int64]bool, user int64) (map[string]int64, error) {
	type candidate struct {
		Item
		size, mtime, sampled int64
		sample               string
	}
	list := make([]int64, 0, len(sizes))
	for n := range sizes {
		list = append(list, n)
	}
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (c candidate, err error) {
		err = rows.Scan(&c.ID, &c.Root, &c.Dir, &c.disk, &c.size, &c.mtime, &c.sample, &c.sampled)
		return
	}, `SELECT id, root, dir, name, size, mtime, sample, sampled FROM files
		WHERE gone = 0 AND NOT (`+erased+`) AND locked IN (0, ?) AND size IN (SELECT value FROM json_each(?)) ORDER BY id`, user, pack(list))
	if err != nil {
		return nil, err
	}
	// Reading waits on the disk, so a few at once.
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for n := range l {
		c := &l[n]
		if c.sample != "" && c.sampled == c.mtime {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			v, err := sample(s.path(c.Item), c.size)
			if err != nil {
				log.Printf("sample of %s: %v", s.path(c.Item), err)
				return
			}
			c.sample, c.sampled = v, -1 // -1: to be kept
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, c := range l {
			if c.sample == "" {
				continue
			}
			if c.sampled == -1 {
				if _, err := tx.ExecContext(ctx, `UPDATE files SET sample = ?, sampled = ? WHERE id = ? AND mtime = ?`, c.sample, c.mtime, c.ID, c.mtime); err != nil {
					return err
				}
			}
			k := fmt.Sprintf("%d %s", c.size, c.sample)
			if out[k] == 0 {
				out[k] = c.ID
			}
		}
		return nil
	})
	return out, err
}

// The whole file is checked too. The server works out its SHA-256 as pieces
// arrive and keeps how far it got beside the partial file, so a restart only
// reads it again when that went wrong. The page sends its own with the last piece.

func (s *Server) sumPath(id string) string { return s.partial(id) + ".sum" }

// counted is a hash that knows how much it has read.
type counted struct {
	digest.Hash
	n int64
}

func (c *counted) Write(b []byte) (int, error) {
	n, err := c.Hash.Write(b)
	c.n += int64(n)
	return n, err
}

// resume picks up the sum of the first offset bytes of a partial file.
func (s *Server) resume(id string, f *os.File, offset int64) (*counted, error) {
	c := &counted{Hash: sha256.New()}
	if b, err := os.ReadFile(s.sumPath(id)); err == nil && len(b) > 8 && int64(binary.BigEndian.Uint64(b)) == offset {
		if c.Hash.(encoding.BinaryUnmarshaler).UnmarshalBinary(b[8:]) == nil {
			c.n = offset
			return c, nil
		}
		c.Hash.Reset()
	}
	_, err := io.Copy(c, io.NewSectionReader(f, 0, offset))
	return c, err
}

// keepSum writes down how far the sum got. Failing to only means reading it again.
func (s *Server) keepSum(id string, c *counted) {
	state, err := c.Hash.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return
	}
	b := binary.BigEndian.AppendUint64(nil, uint64(c.n))
	if err := os.WriteFile(s.sumPath(id), append(b, state...), 0o644); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("upload %s: %v", id, err)
	}
}

// matches says whether the page's sum, if it sent one, is the server's.
func sumMatches(c *counted, want string) bool {
	return want == "" || strings.EqualFold(hex.EncodeToString(c.Sum(nil)), want)
}

// drop forgets an upload and what arrived of it.
func (s *Server) drop(ctx context.Context, id string) {
	if _, err := s.Store.W.ExecContext(ctx, `DELETE FROM uploads WHERE id = ?`, id); err != nil {
		log.Printf("upload %s: %v", id, err)
	}
	os.Remove(s.partial(id))
	os.Remove(s.sumPath(id))
}
