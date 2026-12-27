package office

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

// Google Authenticator knows only this kind of code (RFC 6238): HMAC-SHA1, 6 digits, a new one every 30 seconds. It
// ignores other values in the QR code instead of refusing them.
const totpPeriod = 30

func totpStep(t time.Time) int64 { return t.Unix() / totpPeriod }

func totpCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[at:])&0x7fffffff%1000000)
}

// totpMatch returns the step whose code this is: the current one or a neighbour, because clocks differ and typing takes
// time. Only a step after last counts, so nobody can use a code again that he has seen being typed.
func totpMatch(secret []byte, code string, now time.Time, last int64) (step int64, ok bool) {
	for step = max(totpStep(now)-1, last+1); step <= totpStep(now)+1; step++ {
		if hmac.Equal([]byte(totpCode(secret, step)), []byte(code)) {
			return step, true
		}
	}
	return 0, false
}

// totpURL is what the QR code holds. The issuer stands in it twice because apps differ in which one they show.
func totpURL(issuer, account string, secret []byte) string {
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) +
		"?secret=" + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret) + "&issuer=" + url.PathEscape(issuer)
}
