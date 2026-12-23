// Package cutout fetches the model that finds what stands out in a photo, and
// makes it small enough for a browser to run. The browser does the finding.
package cutout

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// Source is a file on another server, and what it has to be.
type Source struct {
	URL  string
	Size int64
	Sum  string // SHA-256
}

// Model is BiRefNet lite (MIT licence), always the same version of it.
var Model = Source{
	URL:  "https://huggingface.co/onnx-community/BiRefNet_lite-ONNX/resolve/de15b22ba131738a16dff04aab8bdf8dc32e3ac1/onnx/model_fp16.onnx",
	Size: 114538221,
	Sum:  "d39b897ceb16ae654c1731f3dba0cf9b368d9cae74b5a57459b455cc8bfec402",
}

var client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: time.Minute}}

type counter struct {
	n    int64
	told func(int64)
}

func (c *counter) Write(b []byte) (int, error) {
	c.n += int64(len(b))
	c.told(c.n)
	return len(b), nil
}

// Fetch downloads the model, checks it, and writes the version for browsers to a file.
func Fetch(ctx context.Context, from Source, to string, told func(bytes int64)) error {
	ctx, stop := context.WithTimeout(ctx, time.Hour)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from.URL, nil)
	if err != nil {
		return err
	}
	r, err := client.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", req.URL.Host, r.Status)
	}
	b, sum := make([]byte, from.Size), sha256.New()
	body := io.TeeReader(r.Body, io.MultiWriter(sum, &counter{told: told}))
	if _, err := io.ReadFull(body, b); err != nil {
		return fmt.Errorf("the model did not arrive whole: %w", err)
	}
	if hex.EncodeToString(sum.Sum(nil)) != from.Sum {
		return errors.New("the model is not the one that was expected")
	}
	l, err := fold(b)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	for _, x := range l {
		if _, err = f.Write(x); err != nil {
			break
		}
	}
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(to)
	}
	return err
}
