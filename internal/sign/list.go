package sign

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"math/big"
	"strings"
)

// The domain list is the one thing signed with a key pair instead of Sign: the phone verifies it, and an HMAC key
// inside a web page would be public. ECDSA P-256 is what WebCrypto has on iOS 15 (Ed25519 needs 17).

// ListKey takes the 32 bytes of the "domains" sub-key as the private key itself. About one master key in four
// billion gives bytes that are none; the API service then refuses to start.
func ListKey(sub []byte) (*ecdsa.PrivateKey, error) {
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), sub)
}

// ListPublicKey is base64url of the uncompressed point, 65 bytes, the form WebCrypto imports as "raw".
func ListPublicKey(key *ecdsa.PrivateKey) string {
	point, err := key.PublicKey.Bytes()
	if err != nil {
		panic(err) // only for a point off the curve, which ListKey cannot give
	}
	return base64.RawURLEncoding.EncodeToString(point)
}

// SignList returns base64url(raw) + "." + base64url(r‖s, 64 bytes), the only form WebCrypto verifies.
func SignList(key *ecdsa.PrivateKey, raw []byte) (string, error) {
	hash := sha256.Sum256(raw)
	r, s, err := ecdsa.Sign(rand.Reader, key, hash[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

var errList = errors.New("the domain list does not verify under this service's own key")

// OpenList returns the bytes that were signed, or an error when list was not signed by pub's key.
func OpenList(pub *ecdsa.PublicKey, list string) ([]byte, error) {
	body, tail, _ := strings.Cut(list, ".")
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return nil, errList
	}
	sig, err := base64.RawURLEncoding.DecodeString(tail)
	hash := sha256.Sum256(raw)
	if err != nil || len(sig) != 64 || !ecdsa.Verify(pub, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return nil, errList
	}
	return raw, nil
}
