package media

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"testing"
)

// One key per KOL and one per video cover, even where their ids are equal. The expected keys are computed from the
// contract's words only: openssl kdf -keylen 16 -kdfopt digest:SHA256 -kdfopt hexkey:0101...01 -kdfopt
// "info:picture|kol|7" HKDF. A change makes every stored picture unreadable.
func TestRule_PictureKeysDiffer(t *testing.T) {
	master := bytes.Repeat([]byte{1}, 32)
	keys := map[string]bool{}
	for _, c := range []struct {
		got  []byte
		want string
	}{
		{KolPictureKey(master, 7), "436c94f9047412c308287291494a844e"},
		{KolPictureKey(master, 8), "1d03b3eaac34c26a346a3edf68f809fd"},
		{CoverKey(master, 7), "9a30d47bc786a8719d64553b38a72121"},
		{CoverKey(master, 8), "92bf8dcf4e79f3bf8f45471a1dfd4516"},
	} {
		got := hex.EncodeToString(c.got)
		if got != c.want || keys[got] {
			t.Errorf("key %s, want %s, and one of its own", got, c.want)
		}
		keys[got] = true
	}
}

// What is stored is what web/picture.ts takes apart: 12 bytes of nonce, ciphertext, 16 bytes of tag. The same
// picture sealed again comes out different.
func TestSealPicture(t *testing.T) {
	key, webp := bytes.Repeat([]byte{3}, 16), []byte("RIFF....WEBP")
	a, err := SealPicture(key, webp)
	if err != nil {
		t.Fatal(err)
	}
	b, err := SealPicture(key, webp)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 12+len(webp)+16 || bytes.Contains(a, []byte("RIFF")) || bytes.Equal(a[:12], b[:12]) {
		t.Fatalf("sealed %x and %x", a, b)
	}
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	if got, err := aead.Open(nil, a[:12], a[12:], nil); err != nil || !bytes.Equal(got, webp) {
		t.Fatalf("open = %q %v", got, err)
	}
}
