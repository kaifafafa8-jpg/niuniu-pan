package user

import (
	"regexp"
	"testing"
	"time"
)

func TestMemberDaysLeft(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { x := now.Add(d); return &x }
	cases := []struct {
		exp  *time.Time
		want int
	}{
		{nil, 0},
		{at(-time.Second), 0},
		{at(0), 0},
		{at(time.Second), 1},
		{at(24 * time.Hour), 1},
		{at(24*time.Hour + time.Second), 2},
		{at(30 * 24 * time.Hour), 30},
	}
	for _, c := range cases {
		if got := memberDaysLeft(c.exp, now); got != c.want {
			t.Errorf("memberDaysLeft(%v) = %d, want %d", c.exp, got, c.want)
		}
	}
}

func TestNormalizeRecoveryCode(t *testing.T) {
	cases := map[string]string{
		"7K3Q-M9XD-2HTW-B4NP":   "7K3QM9XD2HTWB4NP",
		"7k3q m9xd 2htw b4np":   "7K3QM9XD2HTWB4NP",
		"OIL0-oil0-0000-0000":   "0110011000000000",
		" 7K3Q - M9XD-2HTWB4NP": "7K3QM9XD2HTWB4NP",
	}
	for in, want := range cases {
		if got := normalizeRecoveryCode(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewRecoveryCodeFormat(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}$`)
	for range 100 {
		c := newRecoveryCode()
		if !re.MatchString(c) {
			t.Fatalf("bad code %q", c)
		}
		if normalizeRecoveryCode(c) != c[0:4]+c[5:9]+c[10:14]+c[15:19] {
			t.Fatalf("generated code %q is not stable under normalization", c)
		}
	}
}
