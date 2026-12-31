package sign

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Upload kinds: a video of a folder, a picture of a folder of pictures (which goes by the id of a video too), a KOL's avatar,
// one file (slot) of a version of a post, a video's cover, or the cover of a folder, by the id of its post.
const (
	KindVideo   = "video"
	KindPicture = "picture"
	KindAvatar  = "avatar"
	KindVersion = "version"
	KindCover   = "cover"
	KindFront   = "front"
)

// UploadClaims is what an upload token grants: one file of at most MaxBytes for one target, until Exp.
type UploadClaims struct {
	Kind     string `json:"kind"`
	TargetID string `json:"target_id"`
	Slot     int    `json:"slot"`
	MaxBytes int64  `json:"max_bytes"`
	Exp      int64  `json:"exp"`
}

func (c UploadClaims) fields() []string {
	return []string{c.Kind, c.TargetID, strconv.Itoa(c.Slot), strconv.FormatInt(c.MaxBytes, 10), strconv.FormatInt(c.Exp, 10)}
}

// UploadToken is base64url(JSON claims) + "." + signature over the claims' fields, with the "upload" key.
func UploadToken(key []byte, c UploadClaims) string {
	b, _ := json.Marshal(c) // a struct of strings and ints always marshals
	return base64.RawURLEncoding.EncodeToString(b) + "." + Sign(key, c.fields()...)
}

var ErrUploadToken = errors.New("upload token invalid or expired")

// ParseUploadToken decodes the JSON, then verifies the signature over its fields before any of them is
// used, and rejects expired tokens. The signature covers the fields, not the JSON bytes (contract
// "签名": one formula for every purpose), so decoding has to come first; a forged payload still fails.
func ParseUploadToken(key []byte, token string, now time.Time) (UploadClaims, error) {
	var c UploadClaims
	payload, sig, ok := strings.Cut(token, ".")
	if !ok {
		return c, ErrUploadToken
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(b, &c) != nil || !Verify(key, sig, c.fields()...) {
		return UploadClaims{}, ErrUploadToken
	}
	if now.Unix() >= c.Exp {
		return UploadClaims{}, ErrUploadToken
	}
	return c, nil
}
