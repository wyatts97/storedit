package server

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestParseURLs(t *testing.T) {
	got, err := ParseURLs(" https://Media.Example.com:443/, http://nas.lan:8420 ,")
	if want := []string{"https://media.example.com", "http://nas.lan:8420"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := ParseURLs(""); err != nil || len(got) != 0 {
		t.Fatalf("empty gave %v, %v", got, err)
	}
	for _, bad := range []string{"media.example.com", "ftp://a.example", "https://", "https://a.example/storedit", "https://a.example/?x=1", "https://me:pw@a.example"} {
		if got, err := ParseURLs(bad); err == nil {
			t.Errorf("%s was accepted as %v", bad, got)
		}
	}
}

// Nginx passes its own idea of the host on unless told otherwise, which makes a
// save from the public address look like it came from a different site.
func TestSavingBehindAnHTTPSProxy(t *testing.T) {
	plain, s, original := start(t)
	behind := func(h http.Handler) *httptest.Server {
		app := httptest.NewServer(h)
		t.Cleanup(app.Close)
		to, _ := url.Parse(app.URL)
		p := httptest.NewTLSServer(&httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(to) }})
		t.Cleanup(p.Close)
		return p
	}
	call := func(p *httptest.Server, method, path, origin, rng string) (int, string) {
		r, _ := http.NewRequest(method, p.URL+path, strings.NewReader(`{}`))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Cookie", cookies[plain.URL])
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		res, err := p.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b := make([]byte, 64)
		n, _ := res.Body.Read(b)
		return res.StatusCode, string(b[:n])
	}

	unset := behind(s.Handler())
	if c, _ := call(unset, "PUT", "/api/projects/a", unset.URL, ""); c != 403 {
		t.Fatalf("without the setting a save gave %d; this test no longer shows the problem", c)
	}
	// The proxy's address is only known once it is up, so fill the handler in after.
	var h http.Handler
	p := behind(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(w, r) }))
	urls, err := ParseURLs(p.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.URLs = urls
	h = s.Handler()
	if c, _ := call(p, "PUT", "/api/projects/a", p.URL, ""); c != 200 {
		t.Fatalf("a save from the public address gave %d", c)
	}
	if c, _ := call(p, "PUT", "/api/projects/a", "https://elsewhere.example", ""); c != 403 {
		t.Fatalf("a save from another site gave %d", c)
	}
	if c, b := call(p, "GET", "/api/file/1", "", "bytes=10-19"); c != 206 || b != string(original[10:20]) {
		t.Fatalf("part of a file gave %d", c)
	}
}
