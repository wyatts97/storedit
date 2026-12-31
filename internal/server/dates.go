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
)

// The date a file is shown under can be set, for scans, screenshots and pictures
// from chats. Only the library changes, never the file. Dates have no time zone:
// they are what the clock showed, kept as if it were UTC.
//
//	POST /api/dates {ids, how, value}  ->  {changed, missed, before}
//	  at    value is the date and time
//	  day   value is midnight of a day; each file keeps its time
//	  by    value is how many seconds to move
//	  name  the date in the file's name; missed counts names without one
//	  own   the date the file itself gives
//	PUT  /api/dates {before}  puts them back

type dated struct {
	ID    int64  `json:"id"`
	Taken int64  `json:"taken"`
	Own   *int64 `json:"own"` // as in the table files
	name  string
	disk  string
}

const day = 24 * 3600

// Photography is younger than this, and few cameras are set further ahead.
var firstDate, lastDate = time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC).Unix(), time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

const farAway = problem("Pick a date between 1800 and 2199.")

func (s *Server) setDates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs   []int64
		How   string
		Value int64
	}
	if !read(w, r, &in) {
		return
	}
	before, missed, ids := []dated{}, 0, pack(s.only(r, in.IDs, true))
	err := s.tx(r.Context(), func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT id, taken, own, coalesce(nullif(label, ''), name), name FROM files WHERE id IN (SELECT value FROM json_each(?))`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		after := []dated{}
		for rows.Next() {
			var d dated
			if err := rows.Scan(&d.ID, &d.Taken, &d.Own, &d.name, &d.disk); err != nil {
				return err
			}
			to := d.Taken
			switch in.How {
			case "at":
				to = in.Value
			case "day":
				to = in.Value + ((d.Taken%day)+day)%day
			case "by":
				to = d.Taken + in.Value
			case "name":
				t, clock, ok := dateIn(d.name)
				if !ok {
					t, clock, ok = dateIn(d.disk)
				}
				if !ok {
					missed++
					continue
				}
				if clock {
					to = t.Unix()
				} else if on := t.Unix(); d.Taken < on || d.Taken >= on+day { // a time that is known on that day is better than none
					to = on + day/2
				}
			case "own":
				if d.Own == nil {
					continue
				}
				before = append(before, d)
				after = append(after, dated{ID: d.ID, Taken: *d.Own})
				continue
			default:
				return problem("Pick how to change the date.")
			}
			if to < firstDate || to >= lastDate {
				return farAway
			}
			if to == d.Taken {
				continue
			}
			before = append(before, d)
			own := d.Own
			if own == nil {
				own = &d.Taken
			}
			after = append(after, dated{ID: d.ID, Taken: to, Own: own})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return writeDates(r.Context(), tx, after)
	})
	if err != nil {
		refuse(w, err)
		return
	}
	other := make([]int64, len(before))
	for n, d := range before {
		other[n] = d.ID
	}
	s.changed(other...)
	reply(w, map[string]any{"changed": len(before), "missed": missed, "before": before})
}

func (s *Server) putDatesBack(w http.ResponseWriter, r *http.Request) {
	var in struct{ Before []dated }
	if !read(w, r, &in) {
		return
	}
	ids := make([]int64, len(in.Before))
	for n, d := range in.Before {
		ids[n] = d.ID
	}
	may := map[int64]bool{}
	for _, id := range s.only(r, ids, true) {
		may[id] = true
	}
	in.Before = slices.DeleteFunc(in.Before, func(d dated) bool { return !may[d.ID] })
	for _, d := range in.Before {
		if d.Taken < firstDate || d.Taken >= lastDate { // a camera's own date can be further off
			if d.Own != nil {
				refuse(w, farAway)
				return
			}
		}
	}
	if err := s.tx(r.Context(), func(tx *sql.Tx) error { return writeDates(r.Context(), tx, in.Before) }); err != nil {
		fail(w, err)
		return
	}
	s.changed(ids...)
	w.WriteHeader(http.StatusNoContent)
}

func writeDates(ctx context.Context, tx *sql.Tx, l []dated) error {
	q, err := tx.PrepareContext(ctx, `UPDATE files SET taken = ?, own = ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer q.Close()
	for _, d := range l {
		if _, err := q.ExecContext(ctx, d.Taken, d.Own, d.ID); err != nil {
			return err
		}
	}
	return nil
}

var (
	dateName = regexp.MustCompile(`((?:19|20)\d\d)([-_. ]?)(0[1-9]|1[0-2])([-_. ]?)(0[1-9]|[12]\d|3[01])`)
	// 143015, with thousandths or not, or 14-30-15 and 2.30.15 PM
	timeName = regexp.MustCompile(`(?i)^(?:[-_. T]|,? ?at )?(?:([01]\d|2[0-3])([0-5]\d)([0-5]\d)(?:\d{3})?|(\d{1,2})[-_.:h]([0-5]\d)[-_.:m]([0-5]\d)[\s\x{202f}]*(am|pm)?)(?:\D|$)`)
)

// dateIn finds the date in a name such as IMG-20240512-WA0003.jpg or
// Screenshot 2024-05-12 at 14.30.15.png, and the time if it is there too.
func dateIn(name string) (t time.Time, clock, ok bool) {
	for _, m := range dateName.FindAllStringSubmatchIndex(name, -1) {
		part := func(n int) string { return name[m[2*n]:m[2*n+1]] }
		if part(2) != part(4) || m[0] > 0 && digit(name[m[0]-1]) {
			continue
		}
		y, _ := strconv.Atoi(part(1))
		mo, _ := strconv.Atoi(part(3))
		d, _ := strconv.Atoi(part(5))
		t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
		if t.Day() != d || t.After(time.Now().Add(48*time.Hour)) { // 31 February, or a number that only looks like a date
			continue
		}
		rest := name[m[1]:]
		if c := timeName.FindStringSubmatch(rest); c != nil {
			at := c[1:4]
			if c[4] != "" {
				at = c[4:7]
			}
			h, _ := strconv.Atoi(at[0])
			min, _ := strconv.Atoi(at[1])
			sec, _ := strconv.Atoi(at[2])
			if half := strings.ToLower(c[7]); half != "" && h >= 1 && h <= 12 {
				h %= 12
				if half == "pm" {
					h += 12
				}
			}
			if h < 24 {
				return t.Add(time.Duration(h)*time.Hour + time.Duration(min)*time.Minute + time.Duration(sec)*time.Second), true, true
			}
		}
		if rest != "" && digit(rest[0]) { // part of a longer number
			continue
		}
		return t, false, true
	}
	return time.Time{}, false, false
}

func digit(b byte) bool { return b >= '0' && b <= '9' }
