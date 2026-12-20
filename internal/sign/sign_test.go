package sign

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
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

// The transcoder is given only its sub-keys, derived on the server with this documented command:
//
//	openssl kdf -keylen 32 -kdfopt digest:SHA256 -kdfopt hexkey:$SIGN_MASTER_KEY -kdfopt info:upload HKDF
//
// Its output for a master of 32 bytes 0x07 is pinned here, so the README recipe and Key cannot drift apart.
func TestKeyMatchesOpenSSLRecipe(t *testing.T) {
	master := make([]byte, 32)
	for i := range master {
		master[i] = 7
	}
	if got := hex.EncodeToString(Key(master, "upload")); got != "f9c4c76b5d3b25215c00d58dcda565acfc85bd446f7d172b7cdc1b580d60bb07" {
		t.Fatalf("Key(upload) = %s", got)
	}
}

func TestUploadToken(t *testing.T) {
	key := []byte("k")
	now := time.Unix(1_000_000, 0)
	c := UploadClaims{Kind: KindVideo, TargetID: "42", Slot: 0, MaxBytes: 100, Exp: now.Unix() + 60}
	tok := UploadToken(key, c)
	if got, err := ParseUploadToken(key, tok, now); err != nil || got != c {
		t.Fatalf("round trip = %+v %v", got, err)
	}
	payload, sig, _ := strings.Cut(tok, ".")
	forged := c
	forged.MaxBytes = 1 << 40
	b, _ := json.Marshal(forged)
	for name, bad := range map[string]string{
		"other key":      UploadToken([]byte("x"), c),
		"raised limit":   base64.RawURLEncoding.EncodeToString(b) + "." + sig,
		"no signature":   payload,
		"garbage":        "!!." + sig,
		"empty":          "",
		"signature only": "." + sig,
	} {
		if _, err := ParseUploadToken(key, bad, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParseUploadToken(key, tok, time.Unix(c.Exp, 0)); err == nil {
		t.Error("accepted at exp")
	}
}

// Expected value computed independently: python3 -c "import hmac,hashlib;print(hmac.new(b'k',b'42',hashlib.sha256).hexdigest()[:16])"
func TestPostDir(t *testing.T) {
	if got := PostDir([]byte("k"), 42); got != "7955074f51169f1f" {
		t.Fatalf("PostDir = %s", got)
	}
}
