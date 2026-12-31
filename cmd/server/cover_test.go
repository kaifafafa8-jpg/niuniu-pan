package main

import (
	"bytes"
	"database/sql/driver"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// The covers of videos.

func (e *env) coverToken(k kolAccount, video string) string {
	e.t.Helper()
	return e.kolDo(k, "POST", "/videos/"+video+"/cover-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
}

// kolCover is a video's cover_url as its KOL sees it.
func (e *env) kolCover(k kolAccount, id, video string) any {
	e.t.Helper()
	return coverIn(e.t, e.list(k.token, "/api/v1/kol/posts/"+id+"/videos"), video)
}

// coverIn is the cover_url of a video in a list.
func coverIn(t *testing.T, videos []map[string]any, id string) any {
	t.Helper()
	i := slices.IndexFunc(videos, func(v map[string]any) bool { return v["id"] == id })
	if i < 0 {
		t.Fatalf("video %s is not in %v", id, videos)
	}
	return videos[i]["cover_url"]
}

// AC38: a cover is 960x540 whatever was uploaded, without its metadata. Both the KOL and those who saved the folder see it at
// once, and null where there is none.
func TestAC38_KolCoverShowsForSavers(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k, u := we.newKol(), we.createUser()
	id, videos := we.published(k, "with", "without")
	we.save(u, id)
	with, without := videos[0], videos[1]
	for name, file := range map[string][]byte{
		"portrait": withExif(t, makeImage(t, "portrait.jpg", 1080, 1920), exifDescription, "GPS-SECRET"),
		"small":    makeImage(t, "small.png", 64, 48),
		"wide":     makeImage(t, "wide.png", 3000, 1000),
	} {
		we.mustUpload(we.coverToken(k, with), file)
		url := we.kolCover(k, id, with)
		if s, _ := url.(string); !strings.HasPrefix(s, "https://"+staticHost+"/covers/"+with+"/") || coverIn(t, we.open(u, id), with) != url {
			t.Fatalf("%s: the KOL sees %v, the saver %v", name, url, coverIn(t, we.open(u, id), with))
		}
		img := we.picture(url)
		if w, h := imageSize(t, img); w != 960 || h != 540 || bytes.Contains(img, []byte("GPS-SECRET")) {
			t.Fatalf("%s: stored as %dx%d", name, w, h)
		}
	}
	if url := coverIn(t, we.open(u, id), without); url != nil {
		t.Fatalf("the video without a cover has %v", url)
	}
	uploading := we.addVideo(k, id, "v", post.VideoUploading)
	we.mustUpload(we.coverToken(k, uploading), makeImage(t, "c.png", 32, 32))
	if we.kolCover(k, id, uploading) == nil {
		t.Fatal("a video that is still being uploaded takes no cover")
	}

	// What is refused leaves the cover as it was.
	before := we.kolCover(k, id, with)
	expectTusErr(t, we.upload(we.coverToken(k, with), mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	// Enlarged to fill 960x540 it would have 5.4 billion pixels: that has to be seen before vips begins.
	start := time.Now()
	expectTusErr(t, we.upload(we.coverToken(k, with), makeImage(t, "thin.png", 20000, 2)), http.StatusUnprocessableEntity, "MEDIA_INVALID")
	if took := time.Since(start); took > 5*time.Second || we.kolCover(k, id, with) != before {
		t.Fatalf("the thin one took %v, the cover is %v, was %v", took, we.kolCover(k, id, with), before)
	}
}

// A cover's file goes when another takes its place, and with the video or the post, that of a folder too. One that is ready only after its video has
// been deleted or refused goes too, and the video keeps what it had.
func TestRule_CoverObjectsFollowVideo(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	id := we.kolFolder(k, "f")
	img := makeImage(t, "c.png", 32, 18)
	covers := func(video string) []string { return we.static.Keys(media.CoverPrefix(we.parseUint(video))) }
	covered := func() string {
		t.Helper()
		video := we.addVideo(k, id, "v", post.VideoFresh)
		we.mustUpload(we.coverToken(k, video), img)
		return video
	}
	video := covered()
	we.mustUpload(we.coverToken(k, video), img)
	if got, want := covers(video), objectOf(we.kolCover(k, id, video)); fmt.Sprint(got) != fmt.Sprint([]string{want}) {
		t.Fatalf("stored %v, the cover is %s", got, want)
	}

	for _, change := range []string{`DELETE FROM videos WHERE id = ?`, `UPDATE videos SET status = 6 WHERE id = ?`} {
		late := covered()
		before, token := covers(late), we.coverToken(k, late)
		we.db.setFault(func(q string, _ []driver.NamedValue) (bool, error) { // the new file is stored by then
			if strings.HasPrefix(q, "UPDATE videos SET cover_key") {
				we.exec(change, late)
			}
			return true, nil
		})
		expectTusErr(t, we.upload(token, img), http.StatusNotFound, "NOT_FOUND")
		we.db.setFault(nil)
		if got := covers(late); !slices.Equal(got, before) {
			t.Fatalf("%s: stored %v, before it %v", change, got, before)
		}
	}

	fronts := func() []string { return we.static.Keys("fronts/" + id + "/") }
	we.mustUpload(we.frontToken(k, id), img)
	we.mustUpload(we.frontToken(k, id), img)
	if got, want := fronts(), objectOf(we.post(k, id)["cover_url"]); fmt.Sprint(got) != fmt.Sprint([]string{want}) {
		t.Fatalf("stored %v, the cover of the folder is %s", got, want)
	}

	we.kolDo(k, "DELETE", "/videos/"+video, nil, http.StatusNoContent)
	waitGone(t, func() []string { return covers(video) })
	video = covered()
	we.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
	waitGone(t, func() []string { return append(covers(video), fronts()...) })
}
