package server

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// A search is cut into words, and a file has to have all of them, each one anywhere: in
// its name, description, folder or tags. Words in "quotes" stay together. A date, such as
// 2021, march 2021, 12 march 2021 or 2021-03-12, also finds what was taken then.

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	ids, err := s.finding(r.Context(), r.FormValue("q"), `SELECT id, name || char(10) || label || char(10) || dir || char(10) || note FROM files
		WHERE locked = 0 AND (name LIKE ?1 ESCAPE '\' OR label LIKE ?1 ESCAPE '\' OR dir LIKE ?1 ESCAPE '\' OR note LIKE ?1 ESCAPE '\')
		UNION ALL SELECT x.file, t.name FROM tags t JOIN tag_files x ON x.tag = t.id WHERE t.name LIKE ?1 ESCAPE '\' AND x.file NOT IN `+inLocked,
		`f.locked = 0`, true)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, ids)
}

// sought is one thing a file has to have: every one of the words, or the date they make.
type sought struct {
	words []string
	when  string // for SQL, on f.taken; empty when they are no date
}

const mostWords = 8 // each is looked for by itself; what follows is taken as one

var (
	pieces  = regexp.MustCompile(`"[^"]*"?|[^\s"]+`)
	isoDay  = regexp.MustCompile(`^((?:19|20)\d\d)-(\d\d)(?:-(\d\d))?$`)
	oneYear = regexp.MustCompile(`^(?:19|20)\d\d$`)
	oneDay  = regexp.MustCompile(`^(\d{1,2})(?:st|nd|rd|th)?,?$`)
	months  = []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"}
)

func monthOf(word string) int {
	if word == "sept" {
		return 9
	}
	return 1 + slices.IndexFunc(months, func(m string) bool { return word == m || word == m[:3] })
}

// between is for a time on the clock of the camera, which is kept as if it were UTC.
func between(from, to time.Time) string {
	return `f.taken >= ` + strconv.FormatInt(from.Unix(), 10) + ` AND f.taken < ` + strconv.FormatInt(to.Unix(), 10)
}

// moment says when something was taken, for SQL. A month without a year is in any year.
func moment(year, month, day int) string {
	if day > 0 && (day > 31 || time.Date(2000, time.Month(month), day, 0, 0, 0, 0, time.UTC).Day() != day) {
		return ""
	}
	at := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }
	switch {
	case year > 0 && day > 0:
		if at(year, month, day).Day() != day { // 29 February
			return ""
		}
		return between(at(year, month, day), at(year, month, day+1))
	case year > 0 && month > 0:
		return between(at(year, month, 1), at(year, month+1, 1))
	case year > 0:
		return between(at(year, 1, 1), at(year+1, 1, 1))
	case day > 0:
		return `strftime('%m-%d', f.taken, 'unixepoch') = '` + at(2000, month, day).Format("01-02") + `'`
	}
	return `strftime('%m', f.taken, 'unixepoch') = '` + at(2000, month, 1).Format("01") + `'`
}

// understand cuts a search into what each file has to have.
func understand(q string) (out []sought) {
	type word struct {
		text   string
		quoted bool
	}
	var l []word
	for _, p := range pieces.FindAllString(strings.ToLower(q), -1) {
		text := strings.TrimSpace(strings.Trim(p, `"`))
		if text != "" {
			l = append(l, word{text, p[0] == '"'})
		}
	}
	number := func(i int, of *regexp.Regexp) int {
		if i < 0 || i >= len(l) || l[i].quoted {
			return 0
		}
		m := of.FindStringSubmatch(l[i].text)
		if m == nil {
			return 0
		}
		n, _ := strconv.Atoi(m[len(m)-1])
		return n
	}
	add := func(when string, n int) {
		x := sought{when: when}
		for _, w := range l[:n] {
			x.words = append(x.words, w.text)
		}
		out, l = append(out, x), l[n:]
	}
	month := func(i int) int {
		if i >= len(l) || l[i].quoted {
			return 0
		}
		return monthOf(strings.TrimRight(l[i].text, ",."))
	}
	for len(l) > 0 {
		if len(out) == mostWords-1 && len(l) > 1 {
			rest := make([]string, len(l))
			for i, w := range l {
				rest[i] = w.text
			}
			return append(out, sought{words: []string{strings.Join(rest, " ")}})
		}
		if m := isoDay.FindStringSubmatch(l[0].text); m != nil && !l[0].quoted {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])
			when := ""
			if mo >= 1 && mo <= 12 && (m[3] == "" || d > 0) {
				when = moment(y, mo, d)
			}
			add(when, 1)
			continue
		}
		// 12 march 2021, march 12 2021, march 2021, 2021 march, 12 march, march
		at, day, year := 0, 0, 0
		if month(0) == 0 && month(1) > 0 {
			if day = number(0, oneDay); day == 0 {
				year = number(0, oneYear)
			}
			if day > 0 || year > 0 {
				at = 1
			}
		}
		if mo := month(at); mo > 0 {
			n := at + 1
			if day == 0 {
				if day = number(n, oneDay); day > 0 {
					n++
				}
			}
			if year == 0 {
				if year = number(n, oneYear); year > 0 {
					n++
				}
			}
			// Alone, jan and may are more likely someone's name.
			alone := n == 1 && len(l[0].text) == 3
			if when := moment(year, mo, day); when != "" && !alone {
				add(when, n)
				continue
			}
		}
		if y := number(0, oneYear); y > 0 {
			add(moment(y, 0, 0), 1)
			continue
		}
		add("", 1)
	}
	return out
}

// finding gives the files that have all that q asks for. The query finds one word: see
// matching. Dates are looked for among the files that fit in, and names of automatic
// tags count when auto is set.
func (s *Server) finding(ctx context.Context, q, query, in string, auto bool) ([]int64, error) {
	all := understand(q)
	if len(all) == 0 {
		return s.matching(ctx, "", query)
	}
	var out []int64
	for n, x := range all {
		var ids []int64
		for k, word := range x.words {
			l, err := s.matching(ctx, word, query)
			if err != nil {
				return nil, err
			}
			if auto {
				tagged, err := s.withAutomatic(ctx, word)
				if err != nil {
					return nil, err
				}
				l = join(l, tagged)
			}
			if k == 0 {
				ids = l
			} else {
				ids = both(ids, l)
			}
		}
		if x.when != "" {
			l, err := collect(ctx, s.Store.R, one[int64], `SELECT f.id FROM files f WHERE `+in+` AND `+x.when)
			if err != nil {
				return nil, err
			}
			ids = join(ids, l)
		}
		if n == 0 {
			out = ids
		} else {
			out = both(out, ids)
		}
		if len(out) == 0 {
			break
		}
	}
	return out, nil
}

func setOf(l []int64) map[int64]bool {
	m := make(map[int64]bool, len(l))
	for _, id := range l {
		m[id] = true
	}
	return m
}

// both keeps what is in a and in b, and join adds to a what only b has.
func both(a, b []int64) []int64 {
	in := setOf(b)
	return slices.DeleteFunc(a, func(id int64) bool { return !in[id] })
}

func join(a, b []int64) []int64 {
	if len(b) == 0 {
		return a
	}
	in := setOf(a)
	for _, id := range b {
		if !in[id] {
			a = append(a, id)
		}
	}
	return a
}

// matching gives the files with q in the text that a query has for them. The query has ?1 for it.
func (s *Server) matching(ctx context.Context, q, query string) ([]int64, error) {
	// The database knows å and Å only as two different letters. It takes any letter in
	// the place of one like that, and what it finds is looked at again below.
	want, plain := strings.ToLower(q), true
	like := []byte("%")
	for _, c := range want {
		switch {
		case c >= utf8.RuneSelf:
			like, plain = append(like, '_'), false
		case c == '\\' || c == '%' || c == '_':
			like = append(like, '\\', byte(c))
		default:
			like = append(like, byte(c))
		}
	}
	rows, err := s.Store.R.QueryContext(ctx, query, string(append(like, '%')))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids, seen := []int64{}, map[int64]bool{}
	for rows.Next() {
		var id int64
		var text sql.RawBytes
		if err := rows.Scan(&id, &text); err != nil {
			return nil, err
		}
		if !seen[id] && (plain || strings.Contains(strings.ToLower(string(text)), want)) {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}
