package review

import (
	"testing"
	"time"
)

// A period is of Beijing: its days end at 16:00 UTC, and its weeks begin on Monday.
func TestPeriods(t *testing.T) {
	for _, c := range []struct {
		by, now                   string
		back                      int
		end, latest, theOneBefore string
	}{
		{"day", "2027-01-01T15:59:59Z", 0, "2027-01-02", "2027-01-01", "2026-12-31"},
		{"day", "2027-01-01T16:00:00Z", 0, "2027-01-03", "2027-01-02", "2027-01-01"},
		{"day", "2027-03-01T00:00:00Z", 1, "2027-03-01", "2027-02-28", "2027-02-27"},
		{"week", "2027-01-01T00:00:00Z", 0, "2027-01-04", "2026-12-28", "2026-12-21"}, // a Friday
		{"week", "2027-01-03T15:59:59Z", 0, "2027-01-04", "2026-12-28", "2026-12-21"}, // the last second of Sunday
		{"week", "2027-01-03T16:00:00Z", 0, "2027-01-11", "2027-01-04", "2026-12-28"},
		{"month", "2027-01-31T00:00:00Z", 0, "2027-02-01", "2027-01-01", "2026-12-01"},
		{"month", "2027-01-31T00:00:00Z", 13, "2026-01-01", "2025-12-01", "2025-11-01"},
		{"month", "2027-03-31T00:00:00Z", 1, "2027-03-01", "2027-02-01", "2027-01-01"},
	} {
		now, err := time.Parse(time.RFC3339, c.now)
		if err != nil {
			t.Fatal(err)
		}
		starts, end, ok := Periods(c.by, now, c.back, 2)
		if !ok || len(starts) != 2 {
			t.Fatalf("%v: %v %v", c, starts, ok)
		}
		for i, got := range []time.Time{end, starts[0], starts[1]} {
			if want := []string{c.end, c.latest, c.theOneBefore}[i] + "T00:00:00+08:00"; got.In(Beijing).Format(time.RFC3339) != want {
				t.Errorf("%v: %v, want %s", c, got, want)
			}
		}
	}
	if _, _, ok := Periods("year", time.Now(), 0, 1); ok {
		t.Error("there are no years")
	}
}
