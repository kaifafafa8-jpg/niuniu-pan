package sign

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"
)

// The sample was made with Node's crypto, not with this package, and web/shell/e2e opens the same file: whoever
// changes the format or how the key is derived turns one of the two red. Phones in the field know only this form.
func TestRule_ListVector(t *testing.T) {
	file, err := os.ReadFile("../../web/shell/e2e/list-vector.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample struct{ Master, Key, List string }
	if err := json.Unmarshal(file, &sample); err != nil {
		t.Fatal(err)
	}
	master, _ := hex.DecodeString(sample.Master)
	key, err := ListKey(Key(master, "domains"))
	if err != nil {
		t.Fatal(err)
	}
	if got := ListPublicKey(key); got != sample.Key {
		t.Fatalf("public key %s, want %s", got, sample.Key)
	}
	raw, err := OpenList(&key.PublicKey, sample.List)
	if err != nil || !strings.HasPrefix(string(raw), `{"v":1798329600,"drive":"https://drive-b.test"`) {
		t.Fatalf("OpenList(sample) = %s, %v", raw, err)
	}

	// A list signed now, checked without this package's own verifier, against the sample's public key.
	text := []byte(`{"v":1,"drive":"https://a.test"}`)
	list, err := SignList(key, text)
	if err != nil {
		t.Fatal(err)
	}
	body, tail, _ := strings.Cut(list, ".")
	signed, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || string(signed) != string(text) {
		t.Fatalf("the list carries %q, %v; want the very bytes signed", signed, err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(tail)
	if err != nil || len(sig) != 64 {
		t.Fatalf("signature of %d bytes, %v; want r and s of 32 each", len(sig), err)
	}
	point, _ := base64.RawURLEncoding.DecodeString(sample.Key)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(signed)
	if !ecdsa.Verify(pub, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the signature does not verify against the sample's public key")
	}
}

func TestOpenListRefuses(t *testing.T) {
	key, err := ListKey(Key(make([]byte, 32), "domains"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := ListKey(Key([]byte("another master key of 32 bytes.."), "domains"))
	if err != nil {
		t.Fatal(err)
	}
	list, _ := SignList(key, []byte(`{"v":1}`))
	foreign, _ := SignList(other, []byte(`{"v":1}`))
	body, sig, _ := strings.Cut(list, ".")
	changed := base64.RawURLEncoding.EncodeToString([]byte(`{"v":2}`)) + "." + sig
	for name, s := range map[string]string{
		"empty": "", "no signature": body, "changed text": changed, "another key": foreign, "short signature": list[:len(list)-4], "not base64": "%." + sig,
	} {
		if raw, err := OpenList(&key.PublicKey, s); err == nil {
			t.Errorf("%s: opened as %s", name, raw)
		}
	}
}

func TestRule_ListVector_RefusesNoKey(t *testing.T) {
	order := elliptic.P256().Params().N.Bytes()
	for name, raw := range map[string][]byte{"zero": make([]byte, 32), "the order": order, "above the order": []byte(strings.Repeat("\xff", 32))} {
		if _, err := ListKey(raw); err == nil {
			t.Errorf("%s was taken as a private key", name)
		}
	}
}
