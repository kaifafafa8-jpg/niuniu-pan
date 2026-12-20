// Package sign derives per-purpose sub-keys and produces the contract's single signature format.
package sign

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
)

// Key derives the sub-key for one purpose: HKDF-SHA256(master, info=purpose).
func Key(master []byte, purpose string) []byte {
	k, err := hkdf.Key(sha256.New, master, nil, purpose, 32)
	if err != nil {
		panic(err) // Only fails for output lengths above 255*32 bytes.
	}
	return k
}

// Sign returns base64url(HMAC-SHA256(key, f1|f2|...)).
func Sign(key []byte, fields ...string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(strings.Join(fields, "|")))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Verify checks sig against the fields in constant time.
func Verify(key []byte, sig string, fields ...string) bool {
	return hmac.Equal([]byte(sig), []byte(Sign(key, fields...)))
}

// Equal compares two secrets-derived strings in constant time.
func Equal(a, b string) bool { return hmac.Equal([]byte(a), []byte(b)) }

// PostDir is the public directory name of a post: the first 16 hex digits of HMAC-SHA256(post-dir key,
// post id). Without the key, ids cannot be turned into URLs of posts still processing or hidden.
func PostDir(key []byte, postID uint64) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(strconv.FormatUint(postID, 10)))
	return hex.EncodeToString(m.Sum(nil))[:16]
}
