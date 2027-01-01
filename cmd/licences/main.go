// Command licences writes down the licences of the Go code inside Storedit, which the build of
// the web app adds to its own. Run it after changing go.mod:
//
//	go run ./cmd/licences > web/licences/go.txt
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

func main() {
	log.SetFlags(0)
	b, err := collect(".")
	if err != nil {
		log.Fatal(err)
	}
	os.Stdout.Write(b)
}

var legal = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)`)

// collect reads the licence files of Go and of every module the server is built from. root is
// the folder of go.mod.
func collect(root string) ([]byte, error) {
	var mods []string
	for _, system := range []string{"linux", "windows", "darwin"} { // each needs other ones
		c := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}", "./cmd/storedit")
		c.Dir, c.Env, c.Stderr = root, append(os.Environ(), "GOOS="+system, "CGO_ENABLED=0"), os.Stderr
		b, err := c.Output()
		if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		mods = append(mods, strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")...)
	}
	slices.Sort(mods)
	b, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return nil, err
	}
	all := append([]string{"Go|" + strings.TrimSpace(string(b)), "internal/jpegscale, adapted from Go|" + filepath.Join(root, "internal/jpegscale")}, slices.Compact(mods)...)
	var out bytes.Buffer
	for _, m := range all {
		name, dir, ok := strings.Cut(m, "|")
		if !ok {
			continue
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&out, "%s\n%s\n\n", strings.Repeat("=", 80), name)
		found := false
		for _, f := range files {
			if f.IsDir() || !legal.MatchString(f.Name()) {
				continue
			}
			text, err := os.ReadFile(filepath.Join(dir, f.Name()))
			if err != nil {
				return nil, err
			}
			found = true
			fmt.Fprintf(&out, "%s\n\n", strings.TrimSpace(strings.ReplaceAll(string(text), "\r", "")))
		}
		if !found {
			return nil, fmt.Errorf("%s has no licence file (%s)", name, runtime.GOOS)
		}
	}
	return out.Bytes(), nil
}
