package httpx

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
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

// MaxDatetimeUnix is 9999-12-31T23:59:59Z, the end of MySQL's DATETIME. A cursor time outside 0..this is
// a bad argument: no server-issued cursor holds one, and past this end the driver fails, which would
// surface as 500.
const MaxDatetimeUnix = 253402300799

// ParseTimeCursor reads the two cursor fields of a list sorted by (time, id); times are Unix seconds.
func ParseTimeCursor(sec, id string) (time.Time, uint64, error) {
	t, err1 := strconv.ParseInt(sec, 10, 64)
	n, err2 := strconv.ParseUint(id, 10, 64)
	if err1 != nil || err2 != nil || t < 0 || t > MaxDatetimeUnix {
		return time.Time{}, 0, InvalidArgument("cursor")
	}
	return time.Unix(t, 0).UTC(), n, nil
}

// TimeCursor is the cursor fields that ParseTimeCursor reads.
func TimeCursor(t time.Time, id uint64) []string {
	return []string{strconv.FormatInt(t.Unix(), 10), strconv.FormatUint(id, 10)}
}

// Cursor encodes the sort key of the last item; clients must treat it as opaque.
func Cursor(fields ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(fields, "|")))
}

// List is the response body of every paginated endpoint.
type List[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}
