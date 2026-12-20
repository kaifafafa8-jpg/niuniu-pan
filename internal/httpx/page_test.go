package httpx

import (
	"net/http/httptest"
	"slices"
	"testing"
)

func TestParsePage(t *testing.T) {
	parse := func(query string, want int) (Page, error) {
		return ParsePage(httptest.NewRequest("GET", "/x?"+query, nil), want)
	}
	for query, limit := range map[string]int{
		"": 20, "limit=1": 1, "limit=100": 100, "limit=101": 100, "limit=99999999999999999999999": 100,
	} {
		if p, err := parse(query, 1); err != nil || p.Limit != limit || p.Cursor != nil {
			t.Errorf("%q: %+v %v, want limit %d", query, p, err, limit)
		}
	}
	for _, query := range []string{"limit=", "limit=0", "limit=-1", "limit=+5", "limit=abc", "limit=1.5",
		"cursor=!!", "cursor=" + Cursor("1", "2"), "cursor=" + Cursor("1") + "=="} {
		if _, err := parse(query, 1); err == nil {
			t.Errorf("%q must be INVALID_ARGUMENT", query)
		}
	}
	p, err := parse("cursor="+Cursor("1700000000", "42"), 2)
	if err != nil || !slices.Equal(p.Cursor, []string{"1700000000", "42"}) {
		t.Fatalf("round trip: %+v %v", p, err)
	}
}
