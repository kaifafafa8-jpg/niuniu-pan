package sign

import (
	"encoding/hex"
	"testing"
)

// Expected values computed independently with Python's hmac/hashlib (RFC 5869 HKDF, empty salt).
func TestKeyAndSign(t *testing.T) {
	master := make([]byte, 32)
	for i := range master {
		master[i] = byte(i)
	}
	k := Key(master, "discover")
	if got := hex.EncodeToString(k); got != "c3bcd3cf1a43dc6ce8c4fc05b7359a5cee0eaa24c5d6dcf56512218ebfb9b18a" {
		t.Fatalf("Key = %s", got)
	}
	if got := Sign(k, "42", "x"); got != "pX2RO3eaz6N3H8cPhNnVGAKXM6biiy7I_4IKQA6hirc" {
		t.Fatalf("Sign = %s", got)
	}
}
