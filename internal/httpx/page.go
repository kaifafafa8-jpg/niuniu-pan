package httpx

import (
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Page is a parsed cursor-pagination request. Cursor is nil on the first page.
type Page struct {
	Cursor []string
	Limit  int
}

// ParsePage reads ?cursor=&limit=. limit defaults to 20 and is capped at 100; below 1 or not a number is
// INVALID_ARGUMENT. want is the number of fields a cursor of this list carries.
func ParsePage(r *http.Request, want int) (Page, error) {
	p := Page{Limit: 20}
	q := r.URL.Query()
	if q.Has("limit") {
		n, err := strconv.ParseUint(q.Get("limit"), 10, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) || n < 1 {
			return p, InvalidArgument("limit")
		}
		p.Limit = int(min(n, 100)) // an overflowing number is still "over 100"
	}
	if s := q.Get("cursor"); s != "" {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			return p, InvalidArgument("cursor")
		}
		p.Cursor = strings.Split(string(b), "|")
		if len(p.Cursor) != want {
			return p, InvalidArgument("cursor")
		}
	}
	return p, nil
}

// maxDatetime is 9999-12-31T23:59:59.999999Z in microseconds, the end of MySQL's DATETIME. A cursor time outside 0..this is
// a bad argument: no server-issued cursor holds one, and past this end the driver fails, which would surface as 500.
const maxDatetime = 253402300799_999999

// ParseTimeCursor reads the two cursor fields of a list sorted by (time, id); times are Unix microseconds.
func ParseTimeCursor(micros, id string) (time.Time, uint64, error) {
	t, err1 := strconv.ParseInt(micros, 10, 64)
	n, err2 := strconv.ParseUint(id, 10, 64)
	if err1 != nil || err2 != nil || t < 0 || t > maxDatetime {
		return time.Time{}, 0, InvalidArgument("cursor")
	}
	return time.UnixMicro(t).UTC(), n, nil
}

// TimeCursor is the cursor fields that ParseTimeCursor reads.
func TimeCursor(t time.Time, id uint64) []string {
	return []string{strconv.FormatInt(t.UnixMicro(), 10), strconv.FormatUint(id, 10)}
}

// Cursor encodes the sort key of the last item; clients must treat it as opaque.
func Cursor(fields ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(fields, "|")))
}

// IDPage parses a page whose cursor is a single id; before is the highest there can be on the first page.
func IDPage(r *http.Request) (p Page, before uint64, err error) {
	if p, err = ParsePage(r, 1); err != nil || p.Cursor == nil {
		return p, math.MaxUint64, err
	}
	if before, err = strconv.ParseUint(p.Cursor[0], 10, 64); err != nil {
		err = InvalidArgument("cursor")
	}
	return p, before, err
}

// Like finds q anywhere, for a MySQL LIKE.
func Like(q string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}

// List is the response body of every paginated endpoint.
type List[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// Cut turns the rows of a page, read with one more than its limit, into its body.
func Cut[R, T any](rows []R, p Page, cursor func(R) []string, item func(R) T) List[T] {
	out := List[T]{Items: []T{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		c := Cursor(cursor(rows[len(rows)-1])...)
		out.NextCursor = &c
	}
	for _, row := range rows {
		out.Items = append(out.Items, item(row))
	}
	return out
}

// Text trims surrounding whitespace, then requires min to max characters, which is how MySQL counts a VARCHAR.
func Text(s, field string, min, max int) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < min || n > max || !utf8.ValidString(s) {
		return "", InvalidArgument(field)
	}
	return s, nil
}
