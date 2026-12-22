package server

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Details is what sorting and filtering need beyond the library. It is a
// separate answer, asked for only then, so that opening the page stays light.
// Like the library it has one array per field.
type Details struct {
	ID     []int64   `json:"id"`
	Size   []int64   `json:"s"` // thousands of bytes, rounded up
	Type   []int     `json:"x"` // index into Types
	Name   []int     `json:"n"` // place among all names in alphabetical order
	Types  []string  `json:"types"`
	Starts []initial `json:"starts"`
	Auto   []int     `json:"a"`     // automatic tags, a bit for each of Autos
	Autos  []string  `json:"autos"` // none when they are off
}

// initial is a first letter and the place of the first name that has it.
type initial struct {
	Letter string `json:"letter"`
	At     int    `json:"at"`
}

func (s *Server) details(w http.ResponseWriter, r *http.Request) {
	b, err := s.allDetails.get(r.Context(), s.Store, s.makeDetails)
	if err != nil {
		fail(w, err)
		return
	}
	b.send(w, r)
}

func (s *Server) makeDetails(ctx context.Context) (pressed, error) {
	return s.detailsOf(ctx, `f.gone = 0 AND f.kind < 3 AND f.hidden = 0`)
}

func (s *Server) detailsOf(ctx context.Context, where string) (out pressed, err error) {
	type row struct {
		id, size  int64
		name, ext string
	}
	l, err := collect(ctx, s.Store.R, func(rows *sql.Rows) (x row, err error) {
		var disk string
		var i Item
		err = rows.Scan(&x.id, &x.size, &disk, &x.name, &i.Kind, &i.Edit, &i.ext)
		if i.Edit > 0 { // the size of what is shown
			i.ID, i.Size = x.id, x.size
			x.size = s.sizeOf(i)
		}
		x.ext, x.name = typeName(disk), strings.ToLower(x.name)
		return
	}, `SELECT f.id, f.size, f.name, coalesce(nullif(f.label, ''), f.name), f.kind, f.edit, coalesce(e.ext, '') FROM files f LEFT JOIN edits e ON e.id = f.edit
		WHERE `+where+` ORDER BY f.id`)
	if err != nil {
		return out, err
	}
	auto, err := s.automatics(ctx, where)
	if err != nil {
		return out, err
	}
	d := Details{ID: make([]int64, len(l)), Size: make([]int64, len(l)), Type: make([]int, len(l)), Name: make([]int, len(l)), Types: []string{}, Starts: []initial{}, Auto: []int{}, Autos: []string{}}
	if s.automaticOn(ctx) {
		d.Autos, d.Auto = automatic, make([]int, len(l))
		for n, x := range l { // both are in order of id
			for len(auto) > 0 && auto[0].id < x.id {
				auto = auto[1:]
			}
			if len(auto) > 0 && auto[0].id == x.id {
				d.Auto[n] = auto[0].tags
			}
		}
	}
	seen := map[string]int{}
	for _, x := range l {
		if _, ok := seen[x.ext]; !ok {
			seen[x.ext] = 0
			d.Types = append(d.Types, x.ext)
		}
	}
	slices.Sort(d.Types)
	for n, t := range d.Types {
		seen[t] = n
	}
	order := make([]int, len(l))
	for n, x := range l {
		d.ID[n], d.Size[n], d.Type[n], order[n] = x.id, (x.size+999)/1000, seen[x.ext], n
	}
	slices.SortStableFunc(order, func(a, b int) int { return natural(l[a].name, l[b].name) })
	for at, n := range order {
		d.Name[n] = at
		if c := letter(l[n].name); len(d.Starts) == 0 || d.Starts[len(d.Starts)-1].Letter != c {
			d.Starts = append(d.Starts, initial{c, at})
		}
	}
	return press(d)
}

// typeName is what people call this kind of file.
func typeName(name string) string {
	switch e := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), ".")); e {
	case "JPG":
		return "JPEG"
	case "HEIF", "HIF":
		return "HEIC"
	default:
		return e
	}
}

// letter is the heading a name goes under.
func letter(name string) string {
	c, _ := utf8.DecodeRuneInString(name)
	switch {
	case unicode.IsDigit(c):
		return "0–9"
	case unicode.IsLetter(c):
		return string(unicode.ToUpper(c))
	}
	return "#"
}

// natural compares names the way people count: IMG_9 comes before IMG_10.
func natural(a, b string) int {
	digits := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	x, y := a, b
	for x != "" && y != "" {
		if n, m := digits(x), digits(y); n > 0 && m > 0 {
			p, q := strings.TrimLeft(x[:n], "0"), strings.TrimLeft(y[:m], "0")
			if len(p) != len(q) {
				return len(p) - len(q)
			}
			if c := strings.Compare(p, q); c != 0 {
				return c
			}
			x, y = x[n:], y[m:]
			continue
		}
		if x[0] != y[0] {
			return int(x[0]) - int(y[0])
		}
		x, y = x[1:], y[1:]
	}
	if len(x) != len(y) {
		return len(x) - len(y)
	}
	return strings.Compare(a, b)
}
