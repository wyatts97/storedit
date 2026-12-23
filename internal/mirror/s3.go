package mirror

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// S3 keeps the copies in a bucket of Amazon S3 or of the many that speak like it, such as
// Backblaze B2, Cloudflare R2, Wasabi and MinIO. The bucket goes in the path of the address, which
// all of them take. Requests are signed as in
// https://docs.aws.amazon.com/AmazonS3/latest/developerguide/sig-v4-header-based-auth.html
type S3 struct {
	Endpoint string // https://s3.eu-central-1.amazonaws.com
	Region   string // may be empty: see region
	Bucket   string
	Folder   string
	Key      string
	Secret   string

	Client *http.Client
	Wait   time.Duration // before the second try; each one after it waits twice as long

	found string // the region that the cloud said it is
}

const (
	tries     = 5
	whole     = 32 << 20 // up to here a file goes in one request
	smallest  = 16 << 20 // of a part
	mostParts = 9000     // they take 10,000
	stalled   = 2 * time.Minute
)

// Cloud makes an S3 that is ready for use.
func Cloud(endpoint, region, bucket, folder, key, secret string) (*S3, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint != "" && !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return nil, Trouble("Enter the address of the cloud, such as https://s3.eu-central-1.amazonaws.com.")
	}
	bucket, folder = strings.TrimSpace(bucket), strings.Trim(path.Clean("/"+strings.TrimSpace(folder)), "/")
	if strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
		return nil, Trouble("Enter the address without the bucket or anything else after it.")
	}
	if bucket == "" || strings.ContainsAny(bucket, "/ ") {
		return nil, Trouble("Enter the name of the bucket.")
	}
	if rest, ok := strings.CutPrefix(u.Host, bucket+"."); ok {
		u.Host = rest
	}
	if folder == "" {
		folder = "storedit"
	}
	if key, secret = strings.TrimSpace(key), strings.TrimSpace(secret); key == "" || secret == "" {
		return nil, Trouble("Enter the key ID and the secret key.")
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 5 * time.Minute // putting a large file together takes a while
	return &S3{Endpoint: u.Scheme + "://" + u.Host, Region: strings.TrimSpace(region), Bucket: bucket, Folder: folder, Key: key, Secret: secret, Wait: time.Second,
		Client: &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

var inHost = regexp.MustCompile(`(?:^|[./])s3[.-]([a-z]{2}(?:-[a-z]+)+(?:-\d+)?)\.`)

// region is part of the signature. Most addresses have it in them, and some clouds take any.
func (s *S3) region() string {
	switch m := inHost.FindStringSubmatch(s.Endpoint); {
	case s.found != "":
		return s.found
	case s.Region != "":
		return s.Region
	case m != nil:
		return m[1]
	case strings.HasSuffix(s.Endpoint, ".r2.cloudflarestorage.com"):
		return "auto"
	}
	return "us-east-1"
}

// InRegion is the region that works, also if the cloud had to say it.
func (s *S3) InRegion() string { return s.region() }

// escape writes a name the way signatures want it, which is not quite how net/url does.
func escape(v string, slashes bool) string {
	var b strings.Builder
	for i := range len(v) {
		c := v[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 || c == '/' && !slashes {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func queryOf(q map[string]string) string {
	l := make([]string, 0, len(q))
	for k, v := range q {
		l = append(l, escape(k, true)+"="+escape(v, true))
	}
	slices.Sort(l)
	return strings.Join(l, "&")
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func mac(key []byte, v string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(v))
	return h.Sum(nil)
}

// sign adds the headers that prove who is asking, and that nothing was changed on the way.
func sign(r *http.Request, region, key, secret, body string, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	r.Header.Set("X-Amz-Date", stamp)
	r.Header.Set("X-Amz-Content-Sha256", body)
	names := []string{"host"}
	for k := range r.Header {
		names = append(names, strings.ToLower(k))
	}
	slices.Sort(names)
	var heads strings.Builder
	for _, k := range names {
		v := r.Header.Get(k)
		if k == "host" {
			v = r.URL.Host
		}
		heads.WriteString(k + ":" + strings.TrimSpace(v) + "\n")
	}
	signed := strings.Join(names, ";")
	ask := strings.Join([]string{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, heads.String(), signed, body}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	k := mac(mac(mac(mac([]byte("AWS4"+secret), day), region), "s3"), "aws4_request")
	proof := mac(k, "AWS4-HMAC-SHA256\n"+stamp+"\n"+scope+"\n"+sum([]byte(ask)))
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+key+"/"+scope+",SignedHeaders="+signed+",Signature="+hex.EncodeToString(proof))
}

type cloudError struct {
	XMLName xml.Name
	Status  int `xml:"-"`
	Code    string
	Message string
	Region  string
}

func (e cloudError) Error() string {
	return fmt.Sprintf("the cloud answered %d %s: %s", e.Status, e.Code, e.Message)
}

// again says whether the same request may work a moment later.
func (e cloudError) again() bool {
	return e.Status >= 500 || e.Status == http.StatusTooManyRequests || e.Status == http.StatusRequestTimeout || e.Code == "RequestTimeout" || e.Code == "SlowDown"
}

// people says it so that someone can do something about it. Most mean that no file will work.
func (s *S3) people(e cloudError) error {
	switch e.Code {
	case "NoSuchBucket":
		return Stop(fmt.Sprintf("There is no bucket called %s at this address.", s.Bucket))
	case "InvalidAccessKeyId", "SignatureDoesNotMatch", "Unauthorized", "InvalidArgument":
		if e.Code != "InvalidArgument" || strings.Contains(strings.ToLower(e.Message), "key") {
			return Stop("The cloud did not accept the key ID and secret key.")
		}
	case "AccessDenied", "AllAccessDisabled", "NotEntitled":
		return Stop("The key is not allowed to list and write files in this bucket.")
	case "RequestTimeTooSkewed":
		return Stop("The clock of Storedit's server is wrong, so the cloud refuses what it sends.")
	case "PermanentRedirect", "TemporaryRedirect", "AuthorizationHeaderMalformed", "IllegalLocationConstraintException":
		if e.Region != "" {
			return Stop(fmt.Sprintf("This bucket is in the region %s. Use the address and region for that.", e.Region))
		}
		return Stop("This bucket is in another region. Use the address and region for that.")
	case "KeyTooLongError":
		return Trouble("its folder and name are too long for the cloud")
	case "QuotaExceeded", "StorageLimitExceeded", "storage_cap_exceeded":
		return Stop("The cloud says there is no more room.")
	}
	switch {
	case e.again():
		return Down("The cloud has a problem at the moment. Try again later.")
	case e.Status == http.StatusUnauthorized:
		return Stop("The cloud did not accept the key ID and secret key.")
	case e.Status == http.StatusForbidden:
		return Stop("The key is not allowed to do this, or the cloud's limit was reached. " + e.Message)
	case e.Code == "": // not how S3 answers
		return Stop(fmt.Sprintf("This does not look like the address of an S3 cloud. It answered %d.", e.Status))
	}
	return Trouble(e.Error())
}

type ask struct {
	method, name string // name is empty for the bucket itself
	query        map[string]string
	head         map[string]string
	body         []byte
	file         *io.SectionReader // instead of body
	sent         func(int64)
}

// do sends a request, and again if there is hope. The answer is read into out, if there is one.
func (s *S3) do(ctx context.Context, a ask, out any) (http.Header, error) {
	hash := ""
	if a.file == nil {
		hash = sum(a.body)
	} else { // read once more to be sent, so that no large part has to be kept in memory
		h := sha256.New()
		n, err := io.CopyBuffer(h, &meter{r: a.file, ctx: ctx, sent: func(int64) {}}, make([]byte, 256<<10))
		if err != nil {
			return nil, err
		}
		if n != a.file.Size() {
			return nil, io.ErrUnexpectedEOF
		}
		hash = hex.EncodeToString(h.Sum(nil))
	}
	for wait, n := s.Wait, 1; ; n++ {
		head, sent, err := s.once(ctx, a, hash, out)
		if err == nil || ctx.Err() != nil {
			return head, errors.Join(ctx.Err(), err)
		}
		if a.sent != nil && sent > 0 {
			a.sent(-sent)
		}
		var e cloudError
		var p *fs.PathError
		known := errors.As(err, &e)
		switch {
		case errors.As(err, &p): // the file here, not the cloud
			return nil, err
		case known && e.Code == "AuthorizationHeaderMalformed" && e.Region != "" && e.Region != s.region():
			s.found = e.Region
			continue
		case known && (!e.again() || n == tries):
			return nil, s.people(e)
		case n == tries:
			return nil, Down("The cloud could not be reached. Check the address and the server's connection.")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
			wait *= 2
		}
	}
}

func (s *S3) once(ctx context.Context, a ask, hash string, out any) (http.Header, int64, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	at := "/" + s.Bucket
	if a.name != "" {
		at += "/" + a.name
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil {
		return nil, 0, err
	}
	u.Path, u.RawPath, u.RawQuery = at, escape(at, false), queryOf(a.query)
	r, err := http.NewRequestWithContext(ctx, a.method, u.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	r.URL = u // as it is signed
	for k, v := range a.head {
		r.Header.Set(k, v)
	}
	var sent int64
	var send *body
	still := time.AfterFunc(stalled, stop) // a connection that went away can take very long to say so
	defer still.Stop()
	if a.file != nil {
		if _, err := a.file.Seek(0, io.SeekStart); err != nil {
			return nil, 0, err
		}
		if r.ContentLength = a.file.Size(); r.ContentLength > 0 {
			send = &body{closed: make(chan struct{}), r: &meter{r: a.file, ctx: ctx, sent: func(n int64) {
				still.Reset(stalled)
				sent += n
				if a.sent != nil {
					a.sent(n)
				}
			}}}
			r.Body = send
		}
	} else if len(a.body) > 0 {
		r.ContentLength, r.Body = int64(len(a.body)), io.NopCloser(bytes.NewReader(a.body))
	}
	sign(r, s.region(), s.Key, s.Secret, hash, time.Now())
	r.Header.Set("User-Agent", "Storedit")
	res, err := s.Client.Do(r)
	var b []byte
	if err == nil {
		still.Reset(5 * time.Minute) // putting parts together sends spaces meanwhile
		b, err = io.ReadAll(io.LimitReader(res.Body, 32<<20))
		res.Body.Close()
	}
	if send != nil { // an answer can come before all is sent. Nothing may read the file after this
		stop()
		<-send.closed
	}
	if err != nil {
		return nil, sent, err
	}
	e := cloudError{Status: res.StatusCode}
	if res.StatusCode >= 300 || out == nil {
		xml.Unmarshal(b, &e)
	}
	if res.StatusCode >= 300 || e.XMLName.Local == "Error" { // putting parts together can fail after a 200
		if e.XMLName.Local != "Error" {
			e.Code = ""
		} else if res.StatusCode < 300 {
			e.Status = http.StatusInternalServerError
		}
		if v := res.Header.Get("X-Amz-Bucket-Region"); v != "" && e.Region == "" {
			e.Region = v
		}
		return nil, sent, e
	}
	if out != nil {
		if err := xml.Unmarshal(b, out); err != nil {
			return nil, sent, cloudError{Status: http.StatusOK}
		}
	}
	return res.Header, sent, nil
}

// body is a file on its way. Once it is closed it is not read any more.
type body struct {
	mu     sync.Mutex
	r      io.Reader
	over   bool
	closed chan struct{}
}

func (b *body) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.over {
		return 0, fs.ErrClosed
	}
	return b.r.Read(p)
}

func (b *body) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.over {
		b.over = true
		close(b.closed)
	}
	return nil
}

type listing struct {
	XMLName               xml.Name `xml:"ListBucketResult"`
	EncodingType          string
	IsTruncated           bool
	NextContinuationToken string
	Contents              []struct {
		Key          string
		Size         int64
		LastModified time.Time
	}
}

func (s *S3) List(ctx context.Context, each func(string, Copy)) error {
	s.tidy(ctx)
	for next := ""; ; {
		q := map[string]string{"list-type": "2", "prefix": s.Folder + "/", "encoding-type": "url"}
		if next != "" {
			q["continuation-token"] = next
		}
		var l listing
		if _, err := s.do(ctx, ask{method: "GET", query: q}, &l); err != nil {
			return err
		}
		for _, c := range l.Contents {
			key := c.Key
			if l.EncodingType == "url" {
				if v, err := url.QueryUnescape(key); err == nil {
					key = v
				}
			}
			if name, ok := strings.CutPrefix(key, s.Folder+"/"); ok {
				each(name, Copy{c.Size, c.LastModified})
			}
		}
		if !l.IsTruncated {
			return nil
		}
		if l.NextContinuationToken == "" || l.NextContinuationToken == next {
			return Stop("The cloud did not list all files, so nothing was copied.")
		}
		next = l.NextContinuationToken
	}
}

// tidy clears away parts of large files from backups that were cut short. They cost money and do
// not show in lists. Not every cloud or key can do this, and nothing depends on it.
func (s *S3) tidy(ctx context.Context) {
	var l struct {
		Upload []struct{ Key, UploadId string }
	}
	if _, err := s.do(ctx, ask{method: "GET", query: map[string]string{"uploads": "", "prefix": s.Folder + "/"}}, &l); err != nil {
		return
	}
	for _, u := range l.Upload {
		if strings.HasPrefix(u.Key, s.Folder+"/") {
			s.do(ctx, ask{method: "DELETE", name: u.Key, query: map[string]string{"uploadId": u.UploadId}}, nil)
		}
	}
}

// Room is not known of a cloud.
func (s *S3) Room(int64) error { return nil }

// Try finds out whether files can be listed and written.
func (s *S3) Try(ctx context.Context) error {
	var l listing
	if _, err := s.do(ctx, ask{method: "GET", query: map[string]string{"list-type": "2", "prefix": s.Folder + "/", "max-keys": "1"}}, &l); err != nil {
		return err
	}
	_, err := s.do(ctx, ask{method: "PUT", name: s.Folder + "/" + mark, body: []byte(about)}, nil)
	return err
}

func (s *S3) Put(ctx context.Context, name string, f *os.File, size int64, at time.Time, _ bool, sent func(int64)) error {
	if !utf8.ValidString(name) {
		return Trouble("its name has letters that the cloud does not take")
	}
	name = s.Folder + "/" + name
	// The date of the file, as rclone keeps it, so that rclone also brings it back.
	head := map[string]string{"X-Amz-Meta-Mtime": fmt.Sprintf("%d.%09d", at.Unix(), at.Nanosecond())}
	if size <= whole {
		_, err := s.do(ctx, ask{method: "PUT", name: name, head: head, file: io.NewSectionReader(f, 0, size), sent: sent}, nil)
		return shorter(err)
	}
	var up struct{ UploadId string }
	if _, err := s.do(ctx, ask{method: "POST", name: name, query: map[string]string{"uploads": ""}, head: head}, &up); err != nil {
		return err
	}
	if up.UploadId == "" {
		return Stop("The cloud does not take large files the way S3 does.")
	}
	err := s.parts(ctx, name, up.UploadId, f, size, sent)
	if err != nil { // also when it was stopped
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		s.do(c, ask{method: "DELETE", name: name, query: map[string]string{"uploadId": up.UploadId}}, nil)
	}
	return shorter(err)
}

// shorter tells of a file that lost its end while it was read.
func shorter(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return Trouble("it changed while it was copied. The next backup copies it again")
	}
	return err
}

type part struct {
	PartNumber int
	ETag       string
}

func (s *S3) parts(ctx context.Context, name, id string, f *os.File, size int64, sent func(int64)) error {
	each := max(smallest, (size/mostParts>>20+1)<<20) // R2 wants all but the last to be as large
	var done struct {
		XMLName xml.Name `xml:"CompleteMultipartUpload"`
		Part    []part
	}
	for at := int64(0); at < size; at += each {
		n := len(done.Part) + 1
		h, err := s.do(ctx, ask{method: "PUT", name: name, query: map[string]string{"partNumber": fmt.Sprint(n), "uploadId": id}, file: io.NewSectionReader(f, at, min(each, size-at)), sent: sent}, nil)
		if err != nil {
			return err
		}
		done.Part = append(done.Part, part{n, h.Get("ETag")})
	}
	b, err := xml.Marshal(done)
	if err != nil {
		return err
	}
	_, err = s.do(ctx, ask{method: "POST", name: name, query: map[string]string{"uploadId": id}, head: map[string]string{"Content-Type": "application/xml"}, body: b}, nil)
	return err
}
