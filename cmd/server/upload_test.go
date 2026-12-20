package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// v1.2-5: a tus creation that already carries data is refused, so every byte goes through the PATCH checks.
func TestRule_UploadCreationWithDataRefused(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	_, tokens := we.kolPost(k, we.kolFolder(k, "f"), "", 1, 1)
	expectTusErr(t, we.tus("POST", "/files/", map[string]string{
		"Upload-Length":   strconv.Itoa(len(png)),
		"Upload-Metadata": "token " + base64.StdEncoding.EncodeToString([]byte(tokens[0])),
		"Content-Type":    "application/offset+octet-stream",
	}, png), http.StatusBadRequest, "INVALID_ARGUMENT")
}

// v1.2-7: post images are shrunk to a longest side of 2048 and avatars to 512, never enlarged, and every
// image loses its metadata (EXIF may carry the shooter's GPS position).
func TestRule_ImagesResizedAndStripped(t *testing.T) {
	we := newWorkerEnv(t)
	_, small := samples(t) // 64x48
	wide := makeImage(t, "wide.png", 3000, 1000)
	exif := withExif(t, makeImage(t, "exif.jpg", 40, 30), "GPS-SECRET")
	k := we.newKol()
	f := we.kolFolder(k, "f")
	post, tokens := we.kolPost(k, f, "", 1, 3)
	for i, img := range [][]byte{wide, exif, small} {
		if w := we.upload(tokens[i], img); w.Code != http.StatusNoContent {
			t.Fatalf("image %d = %d %s", i, w.Code, w.Body)
		}
	}
	prefix := we.postPrefix(post["id"].(string))
	stored := func(n int) []byte { return we.public.Get(media.PostImageObject(prefix, n)) }
	if w, h := imageSize(t, stored(0)); w != 2048 || h != 683 {
		t.Fatalf("3000x1000 stored as %dx%d, want 2048x683", w, h)
	}
	if bytes.Contains(stored(1), []byte("GPS-SECRET")) {
		t.Fatal("stored image keeps the source's EXIF")
	}
	if w, h := imageSize(t, stored(2)); w != 64 || h != 48 {
		t.Fatalf("64x48 stored as %dx%d, want it unchanged", w, h)
	}

	avatar := we.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
	if w := we.upload(avatar, makeImage(t, "avatar.png", 1000, 600)); w.Code != http.StatusNoContent {
		t.Fatalf("avatar = %d %s", w.Code, w.Body)
	}
	url := we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"].(string)
	if w, h := imageSize(t, we.public.Get(strings.TrimPrefix(url, "https://"+staticHost+"/"))); w != 512 || h != 307 {
		t.Fatalf("1000x600 avatar stored as %dx%d, want 512x307", w, h)
	}
}

// Images over 50 megapixels (422) and formats outside jpg/png/webp/heic (415) are refused, failing the post.
func TestRule_ImageLimits(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	for _, c := range []struct {
		name   string
		img    []byte
		status int
	}{
		{"huge.png", makeImage(t, "huge.png", 7072, 7071), http.StatusUnprocessableEntity}, // 50,006,112 px
		{"tiny.tif", makeImage(t, "tiny.tif", 16, 16), http.StatusUnsupportedMediaType},
	} {
		post, tokens := we.kolPost(k, we.kolFolder(k, c.name), "", 1, 1)
		expectTusErr(t, we.upload(tokens[0], c.img), c.status, "MEDIA_INVALID")
		if st := we.postStatus(post["id"].(string)); st != 3 {
			t.Fatalf("%s: post status %d, want 3", c.name, st)
		}
	}
}

// makeImage writes a black image of the given size; the file extension picks the format.
func makeImage(t *testing.T, name string, w, h int) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("vips", "black", path, strconv.Itoa(w), strconv.Itoa(h)).CombinedOutput(); err != nil {
		t.Fatalf("vips black: %v %s", err, out)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// withExif puts an EXIF segment whose image description is marker right after the jpeg's SOI.
func withExif(t *testing.T, jpg []byte, marker string) []byte {
	t.Helper()
	if !bytes.HasPrefix(jpg, []byte{0xFF, 0xD8}) {
		t.Fatal("not a jpeg")
	}
	be := binary.BigEndian
	tiff := []byte("MM\x00\x2A")
	tiff = be.AppendUint32(tiff, 8)      // IFD0 offset
	tiff = be.AppendUint16(tiff, 1)      // one entry
	tiff = be.AppendUint16(tiff, 0x010E) // ImageDescription
	tiff = be.AppendUint16(tiff, 2)      // ASCII
	tiff = be.AppendUint32(tiff, uint32(len(marker)+1))
	tiff = be.AppendUint32(tiff, 26) // value offset: 8 + 2 + 12 + 4
	tiff = be.AppendUint32(tiff, 0)  // no next IFD
	tiff = append(append(tiff, marker...), 0)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := be.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(payload)+2))
	// vips copies this EXIF into the webp unless told to strip it, so the marker check is not vacuous.
	return append(append(append([]byte{0xFF, 0xD8}, seg...), payload...), jpg[2:]...)
}

func imageSize(t *testing.T, img []byte) (int, int) {
	t.Helper()
	if img == nil {
		t.Fatal("image not stored")
	}
	path := filepath.Join(t.TempDir(), "img")
	if err := os.WriteFile(path, img, 0o600); err != nil {
		t.Fatal(err)
	}
	dim := func(field string) int {
		out, err := exec.Command("vipsheader", "-f", field, path).Output()
		if err != nil {
			t.Fatalf("vipsheader: %v", err)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	return dim("width"), dim("height")
}
