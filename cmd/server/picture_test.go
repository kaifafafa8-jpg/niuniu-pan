package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// Contract v1.11: pictures in two sizes, encrypted for the bucket and its CDN.

// uploadEveryPicture has a KOL upload one of each picture there is. It returns every picture address the three
// APIs give out for them, and the keys of the two scopes in hex.
func (we *workerEnv) uploadEveryPicture() (addresses []string, keys [2]string) {
	we.t.Helper()
	mp4, png := samples(we.t)
	k := we.newKol()
	images, videos := we.kolFolder(k, "images"), we.kolFolder(k, "videos")
	up := func(token string, file []byte) {
		we.t.Helper()
		if w := we.upload(token, file); w.Code != http.StatusNoContent {
			we.t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
	}
	up(we.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string), png)
	_, tokens := we.kolPost(k, images, "", 1, 2)
	up(tokens[0], png)
	up(tokens[1], makeImage(we.t, "high.jpg", 900, 1800))
	post, tokens := we.kolPost(k, videos, "", 2, 1)
	up(tokens[0], mp4)
	we.w.ProcessPost(context.Background(), we.parseUint(post["id"].(string)))
	vid := we.addPlayableVideo(images, 1)
	up(we.coverToken(k, vid), makeImage(we.t, "cover.png", 320, 180))
	we.pass(images)
	we.pass(videos)

	u := we.createUser()
	st, out := we.save(u.token, images)
	expectSaved(we.t, st, out)
	seen := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			if strings.HasPrefix(v, "https://"+staticHost+"/") && !strings.HasSuffix(v, ".mp4") && !seen[v] {
				seen[v] = true
				addresses = append(addresses, v)
			}
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			for _, e := range v {
				walk(e)
			}
		}
	}
	for _, c := range []call{
		{host: findHost, path: "/api/v1/feed?kol_id=" + k.id}, {host: findHost, path: "/api/v1/kols/" + k.id},
		{path: "/api/v1/saves", token: u.token}, {path: "/api/v1/folders/" + images, token: u.token},
		{path: "/api/v1/saves/" + images + "/videos", token: u.token},
		{path: "/api/v1/kol/me", token: k.token}, {path: "/api/v1/kol/posts", token: k.token},
		{path: "/api/v1/kol/folders/" + images + "/videos", token: k.token},
	} {
		c.method = "GET"
		st, out := we.do(c)
		if st != http.StatusOK {
			we.t.Fatalf("%s = %d %v", c.path, st, out)
		}
		walk(out)
	}
	// Avatar, two images in two sizes, poster, cover: whichever API gives a picture out, its address is the same.
	if len(addresses) != 7 {
		we.t.Fatalf("%d picture addresses, want 7: %v", len(addresses), addresses)
	}
	return addresses, [2]string{
		fmt.Sprintf("%x", media.KolPictureKey(testContentKey, we.parseUint(k.id))),
		fmt.Sprintf("%x", media.CoverKey(testContentKey, we.parseUint(vid))),
	}
}

// AC67: every image comes in both sizes, at the same place of the two lists and in the same proportions.
func TestAC67_PostImagesComeInTwoSizes(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	_, tokens := we.kolPost(k, f, "", 1, 2)
	for i, img := range [][]byte{makeImage(t, "photo.jpg", 3000, 4000), makeImage(t, "wide.jpg", 4000, 2250)} {
		if w := we.upload(tokens[i], img); w.Code != http.StatusNoContent {
			t.Fatalf("image %d = %d %s", i, w.Code, w.Body)
		}
	}
	we.pass(f)
	st, out := we.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
	if st != http.StatusOK {
		t.Fatalf("feed = %d %v", st, out)
	}
	p := out["items"].([]any)[0].(map[string]any)
	for field, want := range map[string]string{"image_urls": "1536x2048 2048x1152", "image_small_urls": "540x720 1280x720"} {
		var got []string
		for _, url := range p[field].([]any) {
			w, h := imageSize(t, we.picture(url))
			got = append(got, strconv.Itoa(w)+"x"+strconv.Itoa(h))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s are %v, want %s", field, got, want)
		}
	}
	if got := sizesOf(p); got != "1536x2048 2048x1152" {
		t.Errorf("media_sizes = %s, want those of the large images", got)
	}
}

// AC68: what the CDN is asked for does not hold the key, what it answers is no picture, and the address our API
// gave out opens it.
func TestAC68_CDNSeesNoPictures(t *testing.T) {
	we := newWorkerEnv(t)
	addresses, keys := we.uploadEveryPicture()
	for _, a := range addresses {
		want := keys[0]
		if strings.HasPrefix(objectOf(a), "covers/") {
			want = keys[1]
		}
		if _, key, _ := strings.Cut(a, "#"); key != want || strings.Contains(objectOf(a), key) {
			t.Errorf("%s: want the key %s, and only after the #", a, want)
		}
		if kind := http.DetectContentType(we.static.Get(objectOf(a))); strings.HasPrefix(kind, "image/") {
			t.Errorf("%s is stored as %s", objectOf(a), kind)
		}
		if typ := we.static.Type(objectOf(a)); typ != "application/octet-stream" {
			t.Errorf("%s is stored with the type %s", objectOf(a), typ)
		}
		if img := we.picture(a); !bytes.HasPrefix(img, []byte("RIFF")) {
			t.Errorf("%s opens to %.8q", a, img)
		}
	}
}

// Nothing but post videos is stored that the addresses above do not account for, e.g. a leftover webp.
func TestRule_StaticHoldsNoPicture(t *testing.T) {
	we := newWorkerEnv(t)
	addresses, _ := we.uploadEveryPicture()
	var want []string
	for _, a := range addresses {
		want = append(want, objectOf(a))
	}
	slices.Sort(want)
	stored := slices.DeleteFunc(we.static.Keys(""), func(key string) bool { return strings.HasSuffix(key, "/video.mp4") })
	if !slices.Equal(stored, want) {
		t.Fatalf("stored %v, want %v", stored, want)
	}
	for _, a := range addresses {
		we.picture(a) // fails unless the stored file opens with the key of the address
	}
}

// An edit copies the files of the images it keeps as they are: in the new post's directory, at another place, both
// sizes open with the new post's addresses.
func TestRule_KeptPictureOpensAfterEdit(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	post, tokens := we.kolPost(k, f, "", 1, 2)
	for i, img := range [][]byte{png, makeImage(t, "kept.png", 100, 1000)} {
		if w := we.upload(tokens[i], img); w.Code != http.StatusNoContent {
			t.Fatalf("image %d = %d %s", i, w.Code, w.Body)
		}
	}
	we.pass(f)
	we.edit(k, post["id"].(string), "只留第二张", 1, 1, 1)
	we.pass(f)
	we.waitNoFiles(we.postPrefix(post["id"].(string)))
	edited := we.kolPostByFolder(k, f)
	if edited["id"] == post["id"] {
		t.Fatal("the edit kept the post's id, so nothing was copied")
	}
	for field, want := range map[string]string{"image_urls": "100x1000", "image_small_urls": "72x720"} {
		if w, h := imageSize(t, we.picture(edited[field].([]any)[0])); fmt.Sprintf("%dx%d", w, h) != want {
			t.Errorf("%s is %dx%d, want %s", field, w, h, want)
		}
	}
}

func TestRule_LogHasNoPictureKey(t *testing.T) {
	we := newWorkerEnv(t)
	logs := captureLog(t)
	_, keys := we.uploadEveryPicture()
	if !strings.Contains(logs.String(), "/api/v1/feed") {
		t.Fatalf("the log was not captured: %s", logs)
	}
	for _, key := range keys {
		if strings.Contains(logs.String(), key) {
			t.Fatalf("a picture's key is in the log: %s", logs)
		}
	}
}
