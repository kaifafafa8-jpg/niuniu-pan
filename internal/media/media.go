// Package media derives object-storage locations from ids (the database stores no paths) and
// seals or opens per-video content keys.
package media

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// AvatarURL is the public avatar of a KOL, or nil when none was uploaded yet.
func AvatarURL(staticHost string, kolID uint64, avatarKey *string) *string {
	if avatarKey == nil {
		return nil
	}
	u := "https://" + staticHost + "/kols/" + strconv.FormatUint(kolID, 10) + "/" + *avatarKey + ".webp"
	return &u
}

// SegmentURL is the CDN-signed address of HLS segment n of a paid video: videos/{id}/{n}.ts on domain3.
//
// UNVERIFIED until spike T9. It implements Tencent CDN type-A auth as documented
// (sign=timestamp-rand-uid-md5("/path-timestamp-rand-uid-key")), where timestamp is when the URL was
// issued and the CDN console's validity window decides expiry, so that window must be set to the play
// URL lifetime (6h). rand and uid are fixed to "0": the key, not randomness, is what prevents forgery,
// and fixed values keep one segment's URL identical within a play window. T9 must confirm the formula,
// the timestamp/expiry semantics and "ignore query string when caching" before M3 integration acceptance.
func SegmentURL(cdnHost, cdnKey string, videoID uint64, n int, issuedAt time.Time) string {
	path := "/videos/" + strconv.FormatUint(videoID, 10) + "/" + strconv.Itoa(n) + ".ts"
	ts := strconv.FormatInt(issuedAt.Unix(), 10)
	sum := md5.Sum([]byte(path + "-" + ts + "-0-0-" + cdnKey))
	return "https://" + cdnHost + path + "?sign=" + ts + "-0-0-" + hex.EncodeToString(sum[:])
}

// contentKeyVersion is the only content master key so far; the version byte exists so a key rotation
// can add a second one without rewriting stored keys.
const contentKeyVersion = 1

var ErrContentKey = errors.New("content key cannot be opened")

// SealContentKey encrypts a video's 16-byte HLS key for videos.enc_key:
// 1 byte master-key version + 12 byte nonce + AES-256-GCM ciphertext and tag, AAD = decimal video id.
// The transcoder seals; the API opens.
func SealContentKey(master []byte, videoID uint64, key []byte) ([]byte, error) {
	aead, err := newGCM(master)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{contentKeyVersion}, nonce...)
	return aead.Seal(out, nonce, key, aad(videoID)), nil
}

// OpenContentKey reverses SealContentKey. The AAD binds the key to its video, so a stored key copied
// onto another row does not open.
func OpenContentKey(master []byte, videoID uint64, sealed []byte) ([]byte, error) {
	aead, err := newGCM(master)
	if err != nil {
		return nil, err
	}
	if len(sealed) < 1+aead.NonceSize() || sealed[0] != contentKeyVersion {
		return nil, ErrContentKey
	}
	nonce, ct := sealed[1:1+aead.NonceSize()], sealed[1+aead.NonceSize():]
	key, err := aead.Open(nil, nonce, ct, aad(videoID))
	if err != nil || len(key) != 16 {
		return nil, ErrContentKey
	}
	return key, nil
}

func newGCM(master []byte) (cipher.AEAD, error) {
	if len(master) != 32 {
		return nil, errors.New("content master key must be 32 bytes")
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func aad(videoID uint64) []byte { return []byte(strconv.FormatUint(videoID, 10)) }
