package httpx

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
)

// Page is a parsed cursor-pagination request. Cursor is nil on the first page.
type Page struct {
	Cursor []string
	Limit  int
}

// ParsePage reads ?cursor=&limit=. limit defaults to 20 and is capped at 50; below 1 or not a number is
// INVALID_ARGUMENT. want is the number of fields a cursor of this list carries.
func ParsePage(r *http.Request, want int) (Page, error) {
	p := Page{Limit: 20}
	q := r.URL.Query()
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return p, InvalidArgument("limit")
		}
		p.Limit = min(n, 50)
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

// Cursor encodes the sort key of the last item; clients must treat it as opaque.
func Cursor(fields ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(fields, "|")))
}

// List is the response body of every paginated endpoint.
type List[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}
