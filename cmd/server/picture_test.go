package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// Pictures: their sizes, what is left of what was uploaded, and that nobody but us can look at what is stored.

func (e *env) avatarToken(k kolAccount) string {
	e.t.Helper()
	return e.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
}

// sizesOf is Post.media_sizes, or versions.media, as "WxH WxH" with "-" for a file that is not there yet.
func sizesOf(t *testing.T, list any) string {
	t.Helper()
	b, err := json.Marshal(list)
	var files media.Files
	if err == nil {
		err = json.Unmarshal(b, &files)
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		if f == nil {
			out = append(out, "-")
		} else {
			out = append(out, fmt.Sprintf("%dx%d", f.Width, f.Height))
		}
	}
	return strings.Join(out, " ")
}

// makeImage writes a black picture; the end of the name says in what format.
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

const (
	exifDescription = 0x010E
	exifOrientation = 0x0112
)

// withExif puts an EXIF segment with one entry, a text or a small number, right after the jpeg's SOI.
func withExif(t *testing.T, jpg []byte, tag uint16, value any) []byte {
	t.Helper()
	if !bytes.HasPrefix(jpg, []byte{0xFF, 0xD8}) {
		t.Fatal("not a jpeg")
	}
	be := binary.BigEndian
	tiff := []byte("MM\x00\x2A")
	tiff = be.AppendUint32(tiff, 8) // IFD0 offset
	tiff = be.AppendUint16(tiff, 1) // one entry
	tiff = be.AppendUint16(tiff, tag)
	switch v := value.(type) {
	case string:
		tiff = be.AppendUint16(tiff, 2) // ASCII
		tiff = be.AppendUint32(tiff, uint32(len(v)+1))
		tiff = be.AppendUint32(tiff, 26) // value offset: 8 + 2 + 12 + 4
		tiff = be.AppendUint32(tiff, 0)  // no next IFD
		tiff = append(append(tiff, v...), 0)
	case int:
		tiff = be.AppendUint16(tiff, 3) // SHORT, held in the entry itself
		tiff = be.AppendUint32(tiff, 1)
		tiff = be.AppendUint32(tiff, uint32(v)<<16)
		tiff = be.AppendUint32(tiff, 0)
	}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := be.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(payload)+2))
	return append(append(append([]byte{0xFF, 0xD8}, segment...), payload...), jpg[2:]...)
}

func imageSize(t *testing.T, img []byte) (int, int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "img")
	if err := os.WriteFile(path, img, 0o600); err != nil {
		t.Fatal(err)
	}
	var size [2]int
	for i, field := range []string{"width", "height"} {
		out, err := exec.Command("vipsheader", "-f", field, path).Output()
		if err == nil {
			size[i], err = strconv.Atoi(strings.TrimSpace(string(out)))
		}
		if err != nil {
			t.Fatalf("vipsheader of %d bytes: %v", len(img), err)
		}
	}
	return size[0], size[1]
}

// storedSizes opens the pictures at these addresses and measures them, like sizesOf.
func (e *env) storedSizes(addresses any) string {
	e.t.Helper()
	var out []string
	for _, address := range addresses.([]any) {
		w, h := imageSize(e.t, e.picture(address))
		out = append(out, fmt.Sprintf("%dx%d", w, h))
	}
	return strings.Join(out, " ")
}

// AC17: a new avatar gets a new name, so no CDN shows the old one, whose file goes. What is no picture changes nothing.
func TestAC17_AvatarUpload(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	avatar := func() any { return we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"] }
	we.mustUpload(we.avatarToken(k), makeImage(t, "a.png", 64, 48))
	first := avatar()
	if !strings.HasPrefix(objectOf(first), "kols/"+k.id+"/") || we.storedSizes([]any{first}) != "64x48" {
		t.Fatalf("the avatar is %v", first)
	}
	we.mustUpload(we.avatarToken(k), makeImage(t, "b.png", 48, 64))
	second := avatar()
	if second == first || we.picture(first) != nil || we.storedSizes([]any{second}) != "48x64" {
		t.Fatalf("the second avatar is %v after %v", second, first)
	}
	expectTusErr(t, we.upload(we.avatarToken(k), mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if avatar() != second || we.kolPage(account{}, k)["avatar_url"] != second {
		t.Fatalf("the KOL sees %v, users %v, want %v", avatar(), we.kolPage(account{}, k), second)
	}
}

// AC67: every picture of a post comes in two sizes, at the same place of two lists and in the same proportions.
func TestAC67_PostImagesComeInTwoSizes(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	id, _, tokens := we.pictures(k, 2)
	we.mustUpload(tokens[0], makeImage(t, "photo.jpg", 3000, 4000))
	we.mustUpload(tokens[1], makeImage(t, "wide.jpg", 4000, 2250))
	we.addVideo(k, id, "v", post.VideoFresh)
	we.pass(k, id)
	p := we.kolFeed(k)[0]
	large, small, sizes := we.storedSizes(p["image_urls"]), we.storedSizes(p["image_small_urls"]), sizesOf(t, p["media_sizes"])
	if large != "1536x2048 2048x1152" || small != "540x720 1280x720" || sizes != large {
		t.Fatalf("large %s, small %s, media_sizes %s", large, small, sizes)
	}
}

// everyPicture has a KOL upload one of each kind of picture there is. It returns the addresses that all our pages get for
// them, each with the key it has to carry.
func (we *workerEnv) everyPicture() map[string]string {
	we.t.Helper()
	mp4, png := samples(we.t)
	k, u := we.newKol(), we.createUser()
	we.mustUpload(we.avatarToken(k), png)
	images, _, tokens := we.pictures(k, 2)
	we.mustUpload(tokens[0], png)
	we.mustUpload(tokens[1], makeImage(we.t, "high.jpg", 900, 1800))
	film, j := we.filmJob(k, mp4)
	j.start()
	video := we.addVideo(k, images, "v", post.VideoFresh)
	we.addVideo(k, film, "v", post.VideoFresh)
	we.mustUpload(we.coverToken(k, video), makeImage(we.t, "cover.png", 320, 180))
	album := we.paidPost(k, "picture", "f")
	picture, up := we.kolVideo(k, album, "p", int64(len(png)))
	we.mustUpload(up["token"].(string), png)
	we.mustUpload(we.frontToken(k, album), png)
	ofPicture := media.CoverKey(testContentKey, we.parseUint(picture))
	keys := map[string][]byte{
		"kols/": media.AvatarKey(testContentKey, we.parseUint(k.id)), "covers/" + video + "/": media.CoverKey(testContentKey, we.parseUint(video)),
		"covers/" + picture + "/": ofPicture, "pictures/" + picture + "/": ofPicture, "fronts/" + album + "/": media.PostKey(testContentKey, we.parseUint(album)),
		"posts/" + images: media.PostKey(testContentKey, we.parseUint(images)), "posts/" + film: media.PostKey(testContentKey, we.parseUint(film)),
	}
	addresses := map[string]string{}
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			if strings.HasPrefix(v, "https://"+staticHost+"/") && !strings.HasSuffix(v, ".mp4") {
				for prefix, key := range keys {
					if strings.HasPrefix(objectOf(v), prefix) {
						addresses[v] = fmt.Sprintf("%x", key)
					}
				}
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
	we.send(k, album)
	walk(we.item(album))
	we.pass(k, album)
	we.buy(u, album)
	we.send(k, images)
	walk(we.item(images))
	we.pass(k, images)
	we.pass(k, film)
	we.save(u, images)
	for _, c := range []call{
		{host: findHost, path: "/api/v1/feed?kol_id=" + k.id}, {host: findHost, path: "/api/v1/kols/" + k.id},
		{path: "/api/v1/saves", token: u.token}, {path: "/api/v1/folders/" + images, token: u.token}, {path: "/api/v1/saves/" + images + "/videos", token: u.token},
		{path: "/api/v1/purchases", token: u.token}, {path: "/api/v1/purchases/" + album + "/videos", token: u.token},
		{path: "/api/v1/kol/posts/" + album + "/videos", token: k.token}, {path: "/api/v1/kol/paid", token: k.token},
		{path: "/api/v1/kol/me", token: k.token}, {path: "/api/v1/kol/posts?list=published", token: k.token},
		{path: "/api/v1/kol/posts/" + images + "/videos", token: k.token},
		{path: "/api/v1/review/posts/" + images, token: we.anyReviewer().token},
	} {
		c.method = "GET"
		walk(we.must(c, http.StatusOK))
	}
	// Avatar, two pictures in two sizes, poster, cover, a picture of a folder in two sizes, that folder's cover: whoever gives
	// one out, its address is the same.
	if len(addresses) != 10 {
		we.t.Fatalf("%d addresses, want 10: %v", len(addresses), addresses)
	}
	return addresses
}

// AC68: what the CDN is asked for does not hold the key, what it answers is no picture, and our address opens it.
func TestAC68_CDNSeesNoPictures(t *testing.T) {
	we := newWorkerEnv(t)
	for address, want := range we.everyPicture() {
		object := objectOf(address)
		if _, key, _ := strings.Cut(address, "#"); key != want || strings.Contains(object, key) {
			t.Errorf("%s: want the key %s, and only after the #", address, want)
		}
		if kind := http.DetectContentType(we.static.Get(object)); strings.HasPrefix(kind, "image/") || we.static.Type(object) != "application/octet-stream" {
			t.Errorf("%s is %s, stored as %s", object, kind, we.static.Type(object))
		}
		if img := we.picture(address); !bytes.HasPrefix(img, []byte("RIFF")) {
			t.Errorf("%s opens to %.8q", address, img)
		}
	}
}

// Nothing but the films is stored that these addresses do not account for, like a webp left behind.
func TestRule_StaticHoldsNoPicture(t *testing.T) {
	we := newWorkerEnv(t)
	var want []string
	for address := range we.everyPicture() {
		want = append(want, objectOf(address))
	}
	slices.Sort(want)
	stored := slices.DeleteFunc(we.static.Keys(""), func(key string) bool { return strings.HasSuffix(key, ".mp4") })
	if !slices.Equal(stored, want) {
		t.Fatalf("stored %v, want %v", stored, want)
	}
}

func TestRule_LogHasNoPictureKey(t *testing.T) {
	we := newWorkerEnv(t)
	logs := captureLog(t)
	keys := slices.Collect(maps.Values(we.everyPicture()))
	if !strings.Contains(logs.String(), "/api/v1/feed") || !strings.Contains(logs.String(), "/files/") {
		t.Fatalf("the log of both processes was not captured: %s", logs)
	}
	for _, key := range keys {
		if strings.Contains(logs.String(), key) {
			t.Fatalf("a picture's key is in the log: %s", logs)
		}
	}
}

// media_sizes are those of what is stored, for what KOLs really upload: a phone's sideways photo and video, a picture and a
// video over the limit, and a video whose pixels are not square, which plays in the shape of its poster.
func TestRule_MediaSizesMatchFiles(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	id, _, tokens := we.pictures(k, 2)
	we.mustUpload(tokens[0], withExif(t, makeImage(t, "s.jpg", 400, 300), exifOrientation, 6))
	we.mustUpload(tokens[1], makeImage(t, "wide.png", 4096, 1000))
	we.addVideo(k, id, "v", post.VideoFresh)
	we.pass(k, id)
	if p := we.kolFeed(k)[0]; sizesOf(t, p["media_sizes"]) != "300x400 2048x500" || we.storedSizes(p["image_urls"]) != "300x400 2048x500" {
		t.Fatalf("media_sizes %s, stored %s", sizesOf(t, p["media_sizes"]), we.storedSizes(p["image_urls"]))
	}

	for _, c := range []struct{ name, size, filter, rotation, want string }{
		{"upright", "320x180", "null", "0", "320x180"},
		{"sideways", "320x180", "null", "90", "180x320"},
		{"pixels twice as wide as high", "160x180", "setsar=2", "0", "320x180"},
		{"those sideways", "160x180", "setsar=2", "90", "90x160"},
		{"over the limit", "3000x200", "null", "0", "2048x137"},
	} {
		frames := filepath.Join(t.TempDir(), "frames.mp4")
		mp4 := makeVideo(t, "f.mp4", "-f", "lavfi", "-i", "testsrc=duration=1:rate=5:size="+c.size, "-vf", c.filter, "-pix_fmt", "yuv420p")
		if err := os.WriteFile(frames, mp4, 0o600); err != nil {
			t.Fatal(err)
		}
		id, j := we.filmJob(k, makeVideo(t, "v.mp4", "-display_rotation", c.rotation, "-i", frames, "-c", "copy")) // as a phone held upright writes it
		j.start()
		we.addVideo(k, id, "v", post.VideoFresh)
		we.pass(k, id)
		p := we.kolFeed(k)[0]
		if sizes, poster := sizesOf(t, p["media_sizes"]), we.storedSizes([]any{p["video_poster_url"]}); p["id"] != id || sizes != c.want || poster != c.want {
			t.Fatalf("%s: media_sizes %s, the poster is %s, want %s", c.name, sizes, poster, c.want)
		}
		film := filepath.Join(t.TempDir(), "film.mp4")
		if err := os.WriteFile(film, we.static.Get(objectOf(p["video_url"])), 0o600); err != nil {
			t.Fatal(err)
		}
		shape, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v", "-show_entries", "stream=display_aspect_ratio", "-of", "csv=p=0", film).Output()
		if err != nil {
			t.Fatal(err)
		}
		var w, h, across, down float64
		fmt.Sscanf(c.want, "%fx%f", &w, &h)
		fmt.Sscanf(string(shape), "%f:%f", &across, &down)
		if ratio := across / down * h / w; !(ratio > 0.98 && ratio < 1.02) {
			t.Fatalf("%s: a player shows the film at %s", c.name, shape)
		}
	}
}

// The poster is what the feed shows until the film plays: nobody must see the change to its first frame. HD video has other
// colour numbers than a webp. The film begins to play before all of it is there, and does not say where it was taken.
func TestRule_PosterHasColoursOfVideo(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	// Green in the first frame only: the poster must be that one.
	id, j := we.filmJob(k, makeVideo(t, "green.mp4", "-f", "lavfi", "-i", "testsrc=duration=1:rate=5:size=1280x720", "-vf",
		"drawbox=c=0xc00000:t=fill,drawbox=c=0x00c000:t=fill:enable='eq(n,0)',scale=out_color_matrix=bt709,format=yuv420p,setparams=colorspace=bt709",
		"-metadata", "comment=GPS-SECRET"))
	j.start()
	we.addVideo(k, id, "v", post.VideoFresh)
	we.pass(k, id)
	p := we.kolFeed(k)[0]
	mp4 := we.static.Get(objectOf(p["video_url"]))
	if moov, mdat := bytes.Index(mp4, []byte("moov")), bytes.Index(mp4, []byte("mdat")); moov < 0 || moov > mdat {
		t.Fatalf("moov at %d, mdat at %d: not a faststart mp4", moov, mdat)
	}
	if bytes.Contains(mp4, []byte("GPS-SECRET")) {
		t.Fatal("the film keeps its metadata")
	}
	colour := func(file []byte) []byte {
		t.Helper()
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, file, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("ffmpeg", "-loglevel", "error", "-i", path, "-frames:v", "1", "-vf", "scale=64:64,format=rgb24", "-f", "rawvideo", "-").Output()
		if err != nil || len(out) != 3*64*64 {
			t.Fatalf("ffmpeg: %v, %d bytes", err, len(out))
		}
		return out[:3]
	}
	video, poster := colour(mp4), colour(we.picture(p["video_poster_url"]))
	for i := range video {
		if d := int(video[i]) - int(poster[i]); d < -6 || d > 6 {
			t.Fatalf("the video is %v, its poster %v", video, poster)
		}
	}
}

// Pictures of posts are shrunk to a longest side of 2048, their small copies to a height of 720 or, a panorama's, a width of
// 2048, and avatars to 512. None is enlarged, and none keeps its metadata, which may say where it was taken.
func TestRule_ImagesResizedAndStripped(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	id, _, tokens := we.pictures(k, 3)
	we.mustUpload(tokens[0], makeImage(t, "wide.png", 3000, 1000))
	we.mustUpload(tokens[1], withExif(t, makeImage(t, "exif.jpg", 40, 30), exifDescription, "GPS-SECRET"))
	we.mustUpload(tokens[2], withExif(t, makeImage(t, "sideways.jpg", 3000, 1500), exifOrientation, 6))
	we.mustUpload(we.avatarToken(k), withExif(t, makeImage(t, "avatar.jpg", 1000, 600), exifDescription, "GPS-SECRET"))
	draft := we.post(k, id)["draft"].(map[string]any)
	avatar := []any{we.kolDo(k, "GET", "/me", nil, http.StatusOK)["avatar_url"]}
	for want, urls := range map[string]any{
		"2048x683 40x30 1024x2048": draft["image_urls"], "2048x683 40x30 360x720": draft["image_small_urls"], "512x307": avatar,
	} {
		if got := we.storedSizes(urls); got != want {
			t.Fatalf("stored as %s, want %s", got, want)
		}
		for _, url := range urls.([]any) {
			if bytes.Contains(we.picture(url), []byte("GPS-SECRET")) {
				t.Fatalf("%v keeps its EXIF", url)
			}
		}
	}
}

// A picture has at most 50 million pixels, and is a jpg, png, webp or heic.
func TestRule_ImageLimits(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	for _, c := range []struct {
		name         string
		w, h, answer int
	}{
		{"limit.png", 10000, 5000, http.StatusNoContent},
		{"over.png", 10000, 5001, http.StatusUnprocessableEntity},
		{"tiny.tif", 16, 16, http.StatusUnsupportedMediaType},
	} {
		_, version, tokens := we.pictures(k, 1)
		w, want := we.upload(tokens[0], makeImage(t, c.name, c.w, c.h)), post.Complete
		if c.answer != http.StatusNoContent {
			want = post.Failed
			expectTusErr(t, w, c.answer, "MEDIA_INVALID")
		}
		if st := we.versionStatus(version); w.Code != c.answer || st != want {
			t.Fatalf("%s = %d %s, the version has status %d", c.name, w.Code, w.Body, st)
		}
	}
}
