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
	u := "https://" + staticHost + "/" + AvatarObject(kolID, *avatarKey)
	return &u
}

// AvatarObject is the public-bucket key of a KOL avatar.
func AvatarObject(kolID uint64, avatarKey string) string {
	return "kols/" + strconv.FormatUint(kolID, 10) + "/" + avatarKey + ".webp"
}

// CoverURL is the public cover of a folder video, or nil when none was uploaded.
func CoverURL(staticHost string, videoID uint64, coverKey *string) *string {
	if coverKey == nil {
		return nil
	}
	u := "https://" + staticHost + "/" + CoverObject(videoID, *coverKey)
	return &u
}

// CoverPrefix holds every cover file of one video: the current one, and a replaced one until it is removed.
func CoverPrefix(videoID uint64) string { return "covers/" + strconv.FormatUint(videoID, 10) + "/" }

// CoverObject is the public-bucket key of a video cover.
func CoverObject(videoID uint64, coverKey string) string {
	return CoverPrefix(videoID) + coverKey + ".webp"
}

// Post media types (posts.media_type).
const (
	PostText   = 0
	PostImages = 1
	PostVideo  = 2
)

// PostPrefix holds every public object of one post; dir is sign.PostDir of the post id.
func PostPrefix(postID uint64, dir string) string {
	return "posts/" + strconv.FormatUint(postID, 10) + "-" + dir + "/"
}

// PostImageObject is image n (0-based, the upload slot) of a post.
func PostImageObject(prefix string, n int) string { return prefix + "img/" + strconv.Itoa(n) + ".webp" }

// PostVideoObject is the faststart mp4 of a video post.
func PostVideoObject(prefix string) string { return prefix + "video.mp4" }

// PostPosterObject is the first frame of a video post, shown until the video plays.
func PostPosterObject(prefix string) string { return prefix + "poster.webp" }

// PostURLs derives the public URLs of a post's media; images is empty, never nil, when there are none.
func PostURLs(staticHost, prefix string, mediaType, count int) (images []string, video, poster *string) {
	images = []string{}
	base := "https://" + staticHost + "/"
	switch mediaType {
	case PostImages:
		for n := range count {
			images = append(images, base+PostImageObject(prefix, n))
		}
	case PostVideo:
		v, p := base+PostVideoObject(prefix), base+PostPosterObject(prefix)
		video, poster = &v, &p
	}
	return images, video, poster
}

// VideoPrefix holds every object of one paid video.
func VideoPrefix(videoID uint64) string { return "videos/" + strconv.FormatUint(videoID, 10) + "/" }

// SegmentObject is the private-bucket key of HLS segment n (0-based) of a paid video.
func SegmentObject(videoID uint64, n int) string {
	return VideoPrefix(videoID) + strconv.Itoa(n) + ".ts"
}

// cdnAuthWindow is the validity configured in the CDN console for type-A auth (assumption, T9).
const cdnAuthWindow = 6 * time.Hour

// SegmentURL is the CDN-signed address of HLS segment n of a paid video: videos/{id}/{n}.ts on domain3,
// valid until exp.
//
// UNVERIFIED until spike T9; everything T9 may change is inside this function. It implements Tencent CDN
// type-A auth as documented (sign=timestamp-rand-uid-md5("/path-timestamp-rand-uid-key")), where the
// timestamp is the signing time and the console's validity window (cdnAuthWindow) decides expiry, so the
// timestamp is exp - cdnAuthWindow. rand and uid are fixed to "0": the key, not randomness, prevents
// forgery, and fixed values keep a segment's URL identical within a play window. T9 must confirm the
// formula, the parameter name, the timestamp/expiry semantics and "ignore query string when caching".
func SegmentURL(cdnHost, cdnKey string, videoID uint64, n int, exp time.Time) string {
	path := "/" + SegmentObject(videoID, n)
	ts := strconv.FormatInt(exp.Add(-cdnAuthWindow).Unix(), 10)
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
