package staff

import (
	"net/url"
	"testing"
	"time"
)

// The vectors of RFC 6238, appendix B, for SHA-1; it gives 8 digits, the last 6 of which are the 6-digit code.
func TestRule_TotpVector(t *testing.T) {
	for at, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got := totpCode([]byte("12345678901234567890"), totpStep(time.Unix(at, 0))); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}

func TestTOTPMatch(t *testing.T) {
	secret, now := []byte("12345678901234567890"), time.Unix(1111111111, 0)
	cur := totpStep(now)
	for d, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		step, ok := totpMatch(secret, totpCode(secret, cur+d), now, 0)
		if ok != want || ok && step != cur+d {
			t.Errorf("a code %d steps away: %d, %v", d, step-cur, ok)
		}
	}
	code := totpCode(secret, cur)
	if _, ok := totpMatch(secret, code, now, cur-1); !ok {
		t.Error("the code after the last one used was refused")
	}
	for _, last := range []int64{cur, cur + 1} {
		if _, ok := totpMatch(secret, code, now, last); ok {
			t.Errorf("a code used already counts again (last %d)", last-cur)
		}
	}
	for _, bad := range []string{"", code[:5], code + "0", " " + code} {
		if _, ok := totpMatch(secret, bad, now, 0); ok {
			t.Errorf("%q counts as %q", bad, code)
		}
	}
}

func TestTOTPURL(t *testing.T) {
	u, err := url.Parse(totpURL("牛牛网盘", "a b/c?d", []byte("12345678901234567890")))
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != "/牛牛网盘:a b/c?d" || u.Host != "totp" || u.Query().Get("issuer") != "牛牛网盘" || u.Query().Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" {
		t.Fatalf("%s", u)
	}
}
