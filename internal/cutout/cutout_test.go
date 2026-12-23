package cutout

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const at = "/a/atrous_conv/"

// small is a model with one deformable convolution, written out the way BiRefNet has them.
func small() []byte {
	conv := func(name, out string, k uint64, in ...string) []byte {
		return step("Conv", name, out, in, attribute(nil, "kernel_shape", 7, k, k)).whole
	}
	one := func(op, name string, in ...string) []byte {
		return step(op, at+name, at+name+"_output_0", in, nil).whole
	}
	g := slices.Concat(
		conv("first", "x", 3, "input_image", "w0"),
		conv(at+"offset_conv/Conv", at+"offset_conv/Conv_output_0", 7, "x", "w1"),
		one("Mul", "Mul", "x", "two"),
		one("Floor", "Floor", at+"offset_conv/Conv_output_0"),
		one("Pad", "Pad", "x", "around"),
		one("GatherND", "GatherND", at+"Pad_output_0", at+"Floor_output_0"),
		one("Sum", "Sum", at+"GatherND_output_0", at+"Mul_output_0"),
		conv(at+"Conv", at+"Conv_output_0", 7, at+"Sum_output_0", "w2"),
		step("Relu", "end", "output_image", []string{at + "Conv_output_0"}, nil).whole,
		bytesOf(nil, 2, "graph"),
		bytesOf(nil, 5, bytesOf(nil, 8, "w2")),
		bytesOf(nil, 11, bytesOf(nil, 1, "input_image")),
		bytesOf(nil, 12, bytesOf(nil, 1, "output_image")),
		bytesOf(nil, 13, bytesOf(nil, 1, "x")),
	)
	return slices.Concat(number(nil, 1, 8), bytesOf(nil, 2, "pytorch"), bytesOf(nil, 7, g), bytesOf(nil, 8, number(bytesOf(nil, 1, ""), 2, 17)))
}

func TestFold(t *testing.T) {
	l, err := fold(small())
	if err != nil {
		t.Fatal(err)
	}
	top, err := fields(bytes.Join(l, nil))
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	others := map[uint64]int{}
	for _, f := range top {
		switch f.num {
		case 1:
			if f.n != 9 {
				t.Error("file format", f.n)
			}
		case 8:
			if o, _ := fields(f.val); o[1].n != 19 {
				t.Error("version", o[1].n)
			}
		case 7:
			g, err := fields(f.val)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range g {
				if x.num != 1 {
					others[x.num]++
					continue
				}
				n, err := readNode(x)
				if err != nil {
					t.Fatal(err)
				}
				ops = append(ops, n.op)
				if n.op == "DeformConv" && (n.kernel != 7 || n.in[3] != "" || len(n.in) != 5) {
					t.Errorf("%+v", n)
				}
				if n.op == "Cast" && n.out[0] == at+"weights" && n.in[0] != "w2" {
					t.Errorf("%+v", n)
				}
			}
		}
	}
	if got := strings.Join(ops, " "); got != "Conv Conv Mul Cast Cast Cast Cast DeformConv Cast Relu" {
		t.Error(got)
	}
	if others[13] != 0 || others[5] != 1 || others[11] != 1 || others[12] != 1 {
		t.Error("other parts", others)
	}
	if _, err := fold([]byte("not a model")); err == nil {
		t.Error("nonsense was read")
	}
}

func FuzzFold(f *testing.F) {
	f.Add(small())
	f.Fuzz(func(t *testing.T, b []byte) { fold(b) })
}

func TestFetch(t *testing.T) {
	b := small()
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(b) }))
	defer h.Close()
	from := Source{URL: h.URL, Size: int64(len(b)), Sum: fmt.Sprintf("%x", sha256.Sum256(b))}
	to, seen := filepath.Join(t.TempDir(), "m"), int64(0)
	if err := Fetch(context.Background(), from, to, func(n int64) { seen = n }); err != nil || seen != from.Size {
		t.Fatal(err, seen)
	}
	got, _ := os.ReadFile(to)
	if l, _ := fold(b); !bytes.Equal(got, bytes.Join(l, nil)) {
		t.Error("another file was written")
	}
	os.Remove(to)
	for name, bad := range map[string]Source{"longer": {h.URL, from.Size + 1, from.Sum}, "other": {h.URL, from.Size, strings.Repeat("0", 64)}} {
		if err := Fetch(context.Background(), bad, to, func(int64) {}); err == nil {
			t.Error(name, "was taken")
		}
		if _, err := os.Stat(to); err == nil {
			t.Error(name, "left a file")
		}
	}
}

// TestReal makes the real model smaller, for trying it out: MODEL=in OUT=out go test ./internal/cutout -run Real
func TestReal(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("MODEL"))
	if err != nil {
		t.Skip("no model given")
	}
	l, err := fold(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("OUT"), bytes.Join(l, nil), 0o644); err != nil {
		t.Fatal(err)
	}
}
