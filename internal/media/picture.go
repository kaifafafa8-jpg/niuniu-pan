package media

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// PictureType is the content type of a stored picture: encrypted, so no image any more.
const PictureType = "application/octet-stream"

// Each key goes by an id that the transcoder, which seals the pictures, has at hand: AvatarKey opens every avatar of one
// KOL, PostKey the images and posters of one post and the cover of its folder, CoverKey the covers of one video, or, in a folder
// of pictures, one picture and its cover.
func AvatarKey(master []byte, kolID uint64) []byte  { return pictureKey(master, "kol", kolID) }
func PostKey(master []byte, postID uint64) []byte   { return pictureKey(master, "post", postID) }
func CoverKey(master []byte, videoID uint64) []byte { return pictureKey(master, "video", videoID) }

func pictureKey(master []byte, kind string, id uint64) []byte {
	k, err := hkdf.Key(sha256.New, master, nil, "picture|"+kind+"|"+strconv.FormatUint(id, 10), 16)
	if err != nil {
		panic(err) // only for a key longer than HKDF can give
	}
	return k
}

// SealPicture encrypts a picture for the bucket and its CDN: 12 random bytes of nonce, then AES-128-GCM
// ciphertext and tag. web/picture.ts opens it.
func SealPicture(key, webp []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return aead.Seal(nil, nil, webp, nil), nil
}

// StaticURLs derives the addresses of what the static domain serves. A picture's address carries its key
// behind a "#": browsers never send that part to a server, so the CDN does not get it.
type StaticURLs struct {
	// Host is asked every time: the static domain can be switched while the service runs.
	Host func() string
	// ContentKey is CONTENT_MASTER_KEY.
	ContentKey []byte
}

func (s StaticURLs) url(object string) string { return "https://" + s.Host() + "/" + object }

func (s StaticURLs) picture(object string, key []byte) *string {
	u := s.url(object) + "#" + hex.EncodeToString(key)
	return &u
}

// Avatar is nil when the KOL has uploaded none yet.
func (s StaticURLs) Avatar(kolID uint64, avatarKey *string) *string {
	if avatarKey == nil {
		return nil
	}
	return s.picture(AvatarObject(kolID, *avatarKey), AvatarKey(s.ContentKey, kolID))
}

// Cover is nil when the video has none.
func (s StaticURLs) Cover(videoID uint64, coverKey *string) *string {
	if coverKey == nil {
		return nil
	}
	return s.picture(CoverObject(videoID, *coverKey), CoverKey(s.ContentKey, videoID))
}

// Folder is the cover of a folder (rule 33): the KOL's own, else that of its first video, else nil.
func (s StaticURLs) Folder(postID uint64, frontKey *string, first uint64, coverKey *string) *string {
	if frontKey == nil {
		return s.Cover(first, coverKey)
	}
	return s.picture(FrontObject(postID, *frontKey), PostKey(s.ContentKey, postID))
}

// Picture is one of a folder of pictures, nil while it has not arrived.
func (s StaticURLs) Picture(videoID uint64, file *File) *string {
	if file == nil {
		return nil
	}
	return s.picture(PictureObject(videoID, file.Key), CoverKey(s.ContentKey, videoID))
}

// PostMedia are the addresses of a version's files, nil where a file has not arrived. Images and SmallImages go by the same
// order and are empty, never nil, when there are none.
type PostMedia struct {
	Images, SmallImages []*string
	Video, Poster       *string
}

func (s StaticURLs) Post(postID uint64, mediaType int, files Files) PostMedia {
	m, key := PostMedia{Images: []*string{}, SmallImages: []*string{}}, PostKey(s.ContentKey, postID)
	for _, f := range files {
		var a, b *string
		if f != nil && mediaType == PostVideo {
			film := s.url(PostVideoObject(postID, f.Key))
			a, b = &film, s.picture(PostPosterObject(postID, f.Key), key)
		} else if f != nil {
			a, b = s.picture(PostImageObject(postID, f.Key), key), s.picture(PostSmallImageObject(postID, f.Key), key)
		}
		if mediaType == PostVideo {
			m.Video, m.Poster = a, b
		} else {
			m.Images, m.SmallImages = append(m.Images, a), append(m.SmallImages, b)
		}
	}
	return m
}
