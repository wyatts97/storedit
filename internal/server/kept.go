package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"

	"storedit/internal/store"
)

// kept is an answer that takes a while to work out, kept until the database changes.
type kept[T any] struct {
	mu sync.Mutex // others who ask at the same time wait for the one answer
	at store.Version
	ok bool
	v  T
}

func (k *kept[T]) get(ctx context.Context, st *store.Store, work func(context.Context) (T, error)) (T, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	at, seen := st.Version() // from before the work, so a change during it counts
	if seen == nil && k.ok && k.at == at {
		return k.v, nil
	}
	v, err := work(context.WithoutCancel(ctx))
	k.at, k.ok, k.v = at, err == nil && seen == nil, v
	return v, err
}

// pressed is an answer in gzipped JSON. Its etag says what is in it, so whoever
// has the same already, also from before a restart, is not sent it again.
type pressed struct {
	b    []byte
	etag string
}

func press(v any) (pressed, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := json.NewEncoder(z).Encode(v); err != nil {
		return pressed{}, err
	}
	err := z.Close()
	return pressed{b.Bytes(), fmt.Sprintf(`"%x"`, sha256.Sum256(b.Bytes()))}, err
}

func (p pressed) send(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("ETag", p.etag)
	cached(w, "no-cache")
	if r.Header.Get("If-None-Match") == p.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	p.write(w)
}

func (p pressed) write(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Encoding", "gzip")
	h.Set("Content-Length", strconv.Itoa(len(p.b)))
	w.Write(p.b)
}
