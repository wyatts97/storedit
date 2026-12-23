package mirror

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The examples of Amazon's own description of signatures, with its made-up keys.
func TestSignatures(t *testing.T) {
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	empty := sum(nil)
	for _, x := range []struct {
		method, url string
		head        map[string]string
		body, want  string
	}{
		{"GET", "/test.txt", map[string]string{"Range": "bytes=0-9"}, empty, "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"},
		{"PUT", "/test%24file.text", map[string]string{"Date": "Fri, 24 May 2013 00:00:00 GMT", "x-amz-storage-class": "REDUCED_REDUNDANCY"}, sum([]byte("Welcome to Amazon S3.")), "98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd"},
		{"GET", "/?" + queryOf(map[string]string{"lifecycle": ""}), nil, empty, "fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543"},
		{"GET", "/?" + queryOf(map[string]string{"prefix": "J", "max-keys": "2"}), nil, empty, "34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"},
	} {
		r, err := http.NewRequest(x.method, "https://examplebucket.s3.amazonaws.com"+x.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range x.head {
			r.Header.Set(k, v)
		}
		sign(r, "us-east-1", "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", x.body, at)
		if _, got, _ := strings.Cut(r.Header.Get("Authorization"), "Signature="); got != x.want {
			t.Errorf("%s %s: %s", x.method, x.url, got)
		}
	}
	if got := escape("a b/ü+(1)~.jpg", false); got != "a%20b/%C3%BC%2B%281%29~.jpg" {
		t.Errorf("escaped %s", got)
	}
}

func TestRegions(t *testing.T) {
	for at, want := range map[string]string{
		"https://s3.eu-central-1.amazonaws.com": "eu-central-1", "s3.us-east-005.backblazeb2.com": "us-east-005", "https://s3.wasabisys.com": "us-east-1",
		"https://abc123.r2.cloudflarestorage.com": "auto", "http://192.168.1.5:9000": "us-east-1", "https://s3.fr-par.scw.cloud": "fr-par",
		"https://pictures.s3.us-west-2.amazonaws.com/": "us-west-2",
	} {
		c, err := Cloud(at, "", "pictures", "", "k", "s")
		if err != nil {
			t.Fatal(err)
		}
		if c.region() != want || c.Folder != "storedit" || strings.Contains(c.Endpoint, "pictures") {
			t.Errorf("%s: %s in %s", at, c.region(), c.Endpoint)
		}
	}
	for _, x := range [][2]string{{"ftp://x", "b"}, {"", "b"}, {"https://s3.example/b", "b"}, {"https://s3.example", ""}, {"https://s3.example", "a/b"}} {
		if _, err := Cloud(x[0], "", x[1], "", "k", "s"); err == nil {
			t.Errorf("%v was taken", x)
		}
	}
}

// bucket is a small S3. It works the signatures out again from what arrives, and lists two at a time.
type bucket struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string]object
	ups   map[string]map[int][]byte
	fail  func(r *http.Request) (int, string) // an answer instead of the right one
	asked []string
}

type object struct {
	b     []byte
	at    time.Time
	mtime string
}

func fake(t *testing.T) (*bucket, *S3) {
	t.Helper()
	k := &bucket{files: map[string]object{}, ups: map[string]map[int][]byte{}}
	k.Server = httptest.NewServer(http.HandlerFunc(k.answer))
	t.Cleanup(k.Close)
	c, err := Cloud(k.URL, "", "pics", "my copy", "id", "hush")
	if err != nil {
		t.Fatal(err)
	}
	c.Wait = time.Millisecond
	return k, c
}

func (k *bucket) answer(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.asked = append(k.asked, r.Method)
	no := func(code int, why string) {
		w.WriteHeader(code)
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>no</Message></Error>`, why)
	}
	if k.fail != nil {
		if code, why := k.fail(r); code > 0 {
			no(code, why)
			return
		}
	}
	// The same request again, with only the headers that were signed.
	_, names, _ := strings.Cut(r.Header.Get("Authorization"), "SignedHeaders=")
	names, _, _ = strings.Cut(names, ",")
	was, _ := http.NewRequest(r.Method, "http://"+r.Host+r.RequestURI, nil)
	for _, n := range strings.Split(names, ";") {
		if n != "host" && n != "x-amz-date" && n != "x-amz-content-sha256" {
			was.Header.Set(n, r.Header.Get(n))
		}
	}
	at, _ := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	sign(was, "us-east-1", "id", "hush", sum(b), at)
	if was.Header.Get("Authorization") != r.Header.Get("Authorization") {
		no(403, "SignatureDoesNotMatch")
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/pics")
	if !ok {
		no(404, "NoSuchBucket")
		return
	}
	name, q := strings.TrimPrefix(name, "/"), r.URL.Query()
	switch {
	case r.Method == "GET" && q.Has("uploads"):
		fmt.Fprint(w, `<ListMultipartUploadsResult>`)
		for id := range k.ups {
			fmt.Fprintf(w, `<Upload><Key>my copy/media/x</Key><UploadId>%s</UploadId></Upload>`, id)
		}
		fmt.Fprint(w, `</ListMultipartUploadsResult>`)
	case r.Method == "GET":
		all := slices.Sorted(maps.Keys(k.files))
		all = slices.DeleteFunc(all, func(n string) bool { return !strings.HasPrefix(n, q.Get("prefix")) || n <= q.Get("continuation-token") })
		more := len(all) > 2
		all = all[:min(2, len(all))]
		fmt.Fprintf(w, `<?xml version="1.0"?><ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><EncodingType>url</EncodingType><IsTruncated>%v</IsTruncated>`, more)
		if more {
			fmt.Fprintf(w, `<NextContinuationToken>%s</NextContinuationToken>`, all[1])
		}
		for _, n := range all {
			o := k.files[n]
			fmt.Fprintf(w, `<Contents><Key>%s</Key><LastModified>%s</LastModified><Size>%d</Size></Contents>`, strings.ReplaceAll(url.QueryEscape(n), "%2F", "/"), o.at.UTC().Format("2006-01-02T15:04:05.000Z"), len(o.b))
		}
		fmt.Fprint(w, `</ListBucketResult>`)
	case r.Method == "POST" && q.Has("uploads"):
		id := fmt.Sprintf("up-%d", len(k.asked))
		k.ups[id] = map[int][]byte{0: []byte(r.Header.Get("X-Amz-Meta-Mtime"))}
		fmt.Fprintf(w, `<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>`, id)
	case r.Method == "PUT" && q.Has("uploadId"):
		n, _ := strconv.Atoi(q.Get("partNumber"))
		k.ups[q.Get("uploadId")][n] = b
		h := md5.Sum(b)
		w.Header().Set("ETag", `"`+hex.EncodeToString(h[:])+`"`)
	case r.Method == "POST":
		var in struct{ Part []part }
		xml.Unmarshal(b, &in)
		up, all := k.ups[q.Get("uploadId")], []byte{}
		for n, p := range in.Part {
			h := md5.Sum(up[n+1])
			if p.PartNumber != n+1 || p.ETag != `"`+hex.EncodeToString(h[:])+`"` {
				no(200, "InvalidPart")
				return
			}
			all = append(all, up[n+1]...)
		}
		k.files[name] = object{all, time.Now(), string(up[0])}
		delete(k.ups, q.Get("uploadId"))
		fmt.Fprint(w, `<CompleteMultipartUploadResult/>`)
	case r.Method == "DELETE":
		delete(k.ups, q.Get("uploadId"))
		w.WriteHeader(204)
	case r.Method == "PUT":
		k.files[name] = object{b, time.Now(), r.Header.Get("X-Amz-Meta-Mtime")}
	}
}

func write(t *testing.T, at time.Time, dir, name string, b []byte) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, b, 0o644), os.Chtimes(p, at, at)); err != nil {
		t.Fatal(err)
	}
}

var long = time.Date(2020, 2, 3, 4, 5, 6, 700_000_000, time.UTC)

func library(t *testing.T) (string, Tree) {
	dir := t.TempDir()
	write(t, long, dir, "2020/ü + (1).jpg", []byte("one"))
	write(t, long, dir, "2020/empty.xmp", nil)
	write(t, long, dir, "b c.mp4", []byte("three"))
	write(t, long, dir, ".hidden/x.jpg", []byte("no"))
	return dir, Tree{From: dir, As: Media}
}

func run(t *testing.T, to Target, trees ...Tree) Progress {
	t.Helper()
	p, err := Run(t.Context(), nil, trees, to, func(Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCloud(t *testing.T) {
	k, c := fake(t)
	dir, tree := library(t)
	if err := c.Try(t.Context()); err != nil {
		t.Fatal(err)
	}
	k.ups["old"] = map[int][]byte{}
	if p := run(t, c, tree); p.Copied != 3 || p.Files != 3 || p.CopiedBytes != 8 || p.Bytes != p.TotalBytes || p.Failed != 0 {
		t.Fatalf("%+v", p)
	}
	if len(k.ups) != 0 {
		t.Error("parts of an old upload are still there")
	}
	if o := k.files["my copy/media/2020/ü + (1).jpg"]; string(o.b) != "one" || o.mtime != "1580702706.700000000" {
		t.Errorf("%+v", o)
	}
	if p := run(t, c, tree); p.Copied != 0 || p.Files != 3 {
		t.Errorf("again: %+v", p)
	}

	// A changed file goes again, also at the same size. What is deleted here stays there.
	write(t, time.Now().Add(time.Hour), dir, "2020/ü + (1).jpg", []byte("two")) // a wrong clock does not send it every time
	write(t, time.Now(), dir, "2020/empty.xmp", []byte("x"))
	os.Remove(filepath.Join(dir, "b c.mp4"))
	k.files["my copy/media/2020/empty.xmp"] = object{at: long}
	if p := run(t, c, tree); p.Copied != 1 || p.Files != 2 || k.files["my copy/media/b c.mp4"].b == nil {
		t.Errorf("after changes: %+v", p)
	}
}

func TestLargeFilesInACloud(t *testing.T) {
	k, c := fake(t)
	dir := t.TempDir()
	b := bytes.Repeat([]byte("0123456789abcdef"), (whole+5<<20)/16)
	write(t, long, dir, "film.mov", b)
	hiccups := 0
	k.fail = func(r *http.Request) (int, string) {
		if r.URL.Query().Get("partNumber") == "2" && hiccups < 2 {
			hiccups++
			return 503, "SlowDown"
		}
		return 0, ""
	}
	most := int64(0)
	p, err := Run(t.Context(), nil, []Tree{{From: dir, As: Media}}, c, func(p Progress) { most = max(most, p.Bytes) })
	if err != nil || p.Copied != 1 || hiccups != 2 || most != int64(len(b)) {
		t.Fatalf("%+v, %v, at most %d", p, err, most)
	}
	if o := k.files["my copy/media/film.mov"]; !bytes.Equal(o.b, b) || o.mtime != "1580702706.700000000" {
		t.Error("it did not arrive whole")
	}

	// Stopped halfway, nothing is left there.
	write(t, time.Now(), dir, "film.mov", b[:len(b)-1])
	ctx, stop := context.WithCancel(t.Context())
	k.fail = func(r *http.Request) (int, string) {
		if r.URL.Query().Get("partNumber") == "2" {
			stop()
		}
		return 0, ""
	}
	if _, err := Run(ctx, nil, []Tree{{From: dir, As: Media}}, c, func(Progress) {}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(k.ups) != 0 || len(k.files["my copy/media/film.mov"].b) != len(b) {
		t.Error("the parts are still there, or the copy from before is not")
	}
}

func TestWhatACloudSays(t *testing.T) {
	k, c := fake(t)
	for _, x := range []struct {
		code      int
		why, want string
		asks      int
	}{{403, "InvalidAccessKeyId", "did not accept", 1}, {404, "NoSuchBucket", "no bucket called pics", 1}, {403, "AccessDenied", "not allowed", 1}, {500, "InternalError", "Try again later", tries}} {
		k.fail, k.asked = func(*http.Request) (int, string) { return x.code, x.why }, nil
		if err := c.Try(t.Context()); err == nil || !strings.Contains(err.Error(), x.want) || len(k.asked) != x.asks {
			t.Errorf("%s: %v after %d", x.why, err, len(k.asked))
		}
	}
	// One file it does not want does not stop the others.
	_, tree := library(t)
	k.fail = func(r *http.Request) (int, string) {
		if strings.HasSuffix(r.URL.Path, "c.mp4") {
			return 400, "KeyTooLongError"
		}
		return 0, ""
	}
	if p := run(t, c, tree); p.Copied != 2 || p.Failed != 1 || !strings.Contains(p.Failures[0], "media/b c.mp4: its folder and name are too long") {
		t.Errorf("%+v", p)
	}
	k.Close()
	if _, err := Run(t.Context(), nil, []Tree{tree}, c, func(Progress) {}); err == nil || !strings.Contains(err.Error(), "could not be reached") {
		t.Errorf("without a cloud: %v", err)
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<html><body>Hello</body></html>") }))
	defer web.Close()
	c.Endpoint = web.URL
	if err := c.Try(t.Context()); err == nil || !strings.Contains(err.Error(), "does not look like") {
		t.Errorf("a web page: %v", err)
	}
}

func disk(t *testing.T) Disk {
	return Disk{Dir: t.TempDir(), Free: func(string) (uint64, error) { return 1 << 40, nil }, Full: func(error) bool { return false }}
}

func TestDisk(t *testing.T) {
	d := disk(t)
	dir, tree := library(t)
	if _, err := Run(t.Context(), nil, []Tree{tree}, d, func(Progress) {}); err != ErrAway {
		t.Fatalf("a disk nobody chose gave %v", err)
	}
	if l, _ := os.ReadDir(d.Dir); len(l) != 0 {
		t.Fatal("something was written to it")
	}
	if err := d.Mark(); err != nil {
		t.Fatal(err)
	}
	write(t, long, d.Dir, "my own/notes.txt", []byte("not ours"))
	write(t, long, d.Dir, halfway, []byte("left over"))
	if p := run(t, d, tree); p.Copied != 3 || p.Failed != 0 {
		t.Fatalf("%+v", p)
	}
	at := filepath.Join(d.Dir, "media", "2020", "ü + (1).jpg")
	if b, _ := os.ReadFile(at); string(b) != "one" {
		t.Errorf("it holds %q", b)
	}
	if i, _ := os.Stat(at); !i.ModTime().Equal(long) {
		t.Errorf("its date is %v", i.ModTime())
	}
	if p := run(t, d, tree); p.Copied != 0 {
		t.Errorf("again: %+v", p)
	}
	write(t, time.Now(), dir, "2020/ü + (1).jpg", []byte("two"))
	os.Remove(filepath.Join(dir, "b c.mp4"))
	if p := run(t, d, tree); p.Copied != 1 {
		t.Errorf("after a change: %+v", p)
	}
	if b, _ := os.ReadFile(at); string(b) != "two" {
		t.Errorf("then it holds %q", b)
	}
	for _, p := range []string{"media/b c.mp4", "my own/notes.txt"} {
		if _, err := os.Stat(filepath.Join(d.Dir, p)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(d.Dir, halfway)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the half file is still there")
	}

	d.Free = func(string) (uint64, error) { return 1000, nil }
	write(t, time.Now(), dir, "new.jpg", []byte("new"))
	if _, err := Run(t.Context(), nil, []Tree{tree}, d, func(Progress) {}); err == nil || !strings.Contains(err.Error(), "too full") {
		t.Errorf("without room: %v", err)
	}
	d.Free = func(string) (uint64, error) { return 1 << 40, nil }

	// A file the disk already has under a name it takes for the same.
	write(t, long, d.Dir, "media/new.jpg", []byte("another"))
	f, _ := os.Open(filepath.Join(dir, "new.jpg"))
	defer f.Close()
	var why Trouble
	if err := d.Put(t.Context(), "media/new.jpg", f, 3, long, false, func(int64) {}); !errors.As(err, &why) {
		t.Errorf("it was written over: %v", err)
	}
	os.Remove(filepath.Join(d.Dir, mark)) // taken out halfway
	if err := d.Put(t.Context(), "media/other.jpg", f, 3, long, false, func(int64) {}); err != ErrAway {
		t.Errorf("a disk that went away gave %v", err)
	}
}

// What is wrong with a locked file is told without its name.
func TestQuietFiles(t *testing.T) {
	d := disk(t)
	d.Mark()
	dir, tree := library(t)
	tree.Take = func(string) bool { return true }
	tree.Quiet = func(rel string) bool { return strings.HasPrefix(rel, ".hidden") }
	write(t, long, d.Dir, "media/.hidden", []byte("in the way"))
	p := run(t, d, tree)
	if p.Copied != 3 || p.Failed != 1 || !strings.HasPrefix(p.Failures[0], "A locked file: ") || strings.Contains(fmt.Sprint(p.Failures), "x.jpg") || strings.Contains(fmt.Sprint(p.Failures), dir) {
		t.Errorf("%+v", p)
	}
}
