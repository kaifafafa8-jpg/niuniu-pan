// Package media derives object-storage locations from ids and the random names of files (the database stores no paths)
// and seals or opens per-video content keys.
package media

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// AvatarObject is the static bucket's key of a KOL avatar.
func AvatarObject(kolID uint64, avatarKey string) string {
	return "kols/" + strconv.FormatUint(kolID, 10) + "/" + avatarKey + ".bin"
}

// CoverPrefix holds every cover file of one video: the current one, and a replaced one until it is removed.
func CoverPrefix(videoID uint64) string { return "covers/" + strconv.FormatUint(videoID, 10) + "/" }

// CoverObject is the static bucket's key of a video cover.
func CoverObject(videoID uint64, coverKey string) string {
	return CoverPrefix(videoID) + coverKey + ".bin"
}

// PicturePrefix holds the picture that a video of a folder of pictures is, PictureObject is its key.
func PicturePrefix(videoID uint64) string { return "pictures/" + strconv.FormatUint(videoID, 10) + "/" }
func PictureObject(videoID uint64, key string) string {
	return PicturePrefix(videoID) + key + ".bin"
}

// FrontObject is the static bucket's key of the cover that a KOL has given a folder.
func FrontObject(postID uint64, frontKey string) string {
	return "fronts/" + strconv.FormatUint(postID, 10) + "/" + frontKey + ".bin"
}

// Media types of a post (versions.media_type).
const (
	PostText   = 0
	PostImages = 1
	PostVideo  = 2
)

// File is a file of a post, or a picture of a folder, that has arrived. Key is its random name: nothing stored under one is ever
// changed, so a file that stays is only named again. Width and Height are those of the picture, or of the film's poster.
type File struct {
	Key    string `json:"key"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (f File) Value() (driver.Value, error) {
	b, err := json.Marshal(f)
	return string(b), err
}

// Files is versions.media: an entry for each upload slot, nil while its file has not arrived.
type Files []*File

func (f *Files) Scan(src any) error {
	b, ok := src.([]byte)
	if !ok { // NULL: there is no such version
		*f = nil
		return nil
	}
	return json.Unmarshal(b, f)
}

func (f Files) Value() (driver.Value, error) {
	if f == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]*File(f))
	return string(b), err
}

// Keys are the names of the files that have arrived, in their order.
func (f Files) Keys() []string {
	keys := []string{}
	for _, file := range f {
		if file != nil {
			keys = append(keys, file.Key)
		}
	}
	return keys
}

// PostPrefix holds every object of one post.
func PostPrefix(postID uint64) string { return "posts/" + strconv.FormatUint(postID, 10) + "/" }

// PostImageObject is an image of a post in full size, PostSmallImageObject in the size the lists show.
func PostImageObject(postID uint64, key string) string {
	return PostPrefix(postID) + key + "-large.bin"
}
func PostSmallImageObject(postID uint64, key string) string {
	return PostPrefix(postID) + key + "-small.bin"
}

// PostVideoObject is the faststart mp4 of a video post, PostPosterObject its first frame, shown until it plays.
func PostVideoObject(postID uint64, key string) string { return PostPrefix(postID) + key + ".mp4" }
func PostPosterObject(postID uint64, key string) string {
	return PostPrefix(postID) + key + "-poster.bin"
}

// PostObjects are all objects that a file of a post can have; which of them it has goes by the media type.
func PostObjects(postID uint64, key string) []string {
	return []string{PostImageObject(postID, key), PostSmallImageObject(postID, key), PostVideoObject(postID, key), PostPosterObject(postID, key)}
}

// VideoPrefix holds every object of one paid video.
func VideoPrefix(videoID uint64) string { return "videos/" + strconv.FormatUint(videoID, 10) + "/" }

// SegmentObject is the video bucket's key of HLS segment n (0-based) of a paid video.
func SegmentObject(videoID uint64, n int) string {
	return VideoPrefix(videoID) + strconv.Itoa(n) + ".ts"
}

// cdnAuthWindow is the validity configured in the CDN console for type-A auth (assumption, T9).
const cdnAuthWindow = 6 * time.Hour

// SegmentURL is the CDN-signed address of HLS segment n of a paid video: videos/{id}/{n}.ts on the video
// domain, valid until exp.
//
// UNVERIFIED until spike T9; everything T9 may change is inside this function. It implements Tencent CDN
// type-A auth as documented (sign=timestamp-rand-uid-md5("/path-timestamp-rand-uid-key")), where the
// timestamp is the signing time and the console's validity window (cdnAuthWindow) decides expiry, so the
// timestamp is exp - cdnAuthWindow. rand and uid are fixed to "0": the key, not randomness, prevents
// forgery, and fixed values keep a segment's URL identical within a play window. T9 must confirm the
// formula, the parameter name, the timestamp/expiry semantics and "ignore query string when caching".
func SegmentURL(host, authKey string, videoID uint64, n int, exp time.Time) string {
	path := "/" + SegmentObject(videoID, n)
	ts := strconv.FormatInt(exp.Add(-cdnAuthWindow).Unix(), 10)
	sum := md5.Sum([]byte(path + "-" + ts + "-0-0-" + authKey))
	return "https://" + host + path + "?sign=" + ts + "-0-0-" + hex.EncodeToString(sum[:])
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
