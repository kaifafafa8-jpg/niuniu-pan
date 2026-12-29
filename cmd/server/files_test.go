package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// The files of posts: how each gets into its place in a version, how long it is kept, and that nothing else is.

func (e *env) files(version string) media.Files {
	e.t.Helper()
	var files media.Files
	if err := files.Scan([]byte(e.text(`SELECT media FROM versions WHERE id = ?`, version))); err != nil {
		e.t.Fatal(err)
	}
	return files
}

// addressesOf are the files of a version as its KOL sees it, or of a post in the feed, in their order; nil is one still to come.
func addressesOf(v any) []any {
	version := v.(map[string]any)
	if version["video_url"] != nil {
		return []any{version["video_url"]}
	}
	return version["image_urls"].([]any)
}

// expectOnlyNamed waits for the deletes after a write. What is stored of a post is then what its versions name, all of it: each
// picture in two sizes, each film with its poster.
func (e *env) expectOnlyNamed(id string) {
	e.t.Helper()
	var versions []media.Files
	if err := json.Unmarshal([]byte(e.text(`SELECT COALESCE(JSON_ARRAYAGG(media), '[]') FROM versions WHERE post_id = ?`, id)), &versions); err != nil {
		e.t.Fatal(err)
	}
	named := map[string]bool{}
	for _, files := range versions {
		for _, key := range files.Keys() {
			named[key] = true
		}
	}
	prefix := media.PostPrefix(e.parseUint(id))
	waitGone(e.t, func() []string {
		return slices.DeleteFunc(e.static.Keys(prefix), func(object string) bool {
			name := strings.TrimPrefix(object, prefix)
			return named[name[:strings.IndexAny(name, "-.")]]
		})
	})
	if stored := e.static.Keys(prefix); len(stored) != 2*len(named) {
		e.t.Fatalf("stored %v, the versions name %v", stored, named)
	}
}

// AC44: whatever changes in the files of a post, it is one save. What stays keeps its address and is not uploaded again; the
// folder, its videos and the post in it are the same ones; readers keep the old version until the new one has passed.
func TestAC44_EveryMediaChange(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	for _, c := range []struct {
		name          string
		before, count int
		after         int
		keep          []any // nil is a file that is new
		sizes         string
	}{
		{"one picture less", media.PostImages, 3, media.PostImages, []any{0, 2}, "100x10 102x10"},
		{"one more", media.PostImages, 2, media.PostImages, []any{0, 1, nil}, "100x10 101x10 64x48"},
		{"another one in the middle", media.PostImages, 3, media.PostImages, []any{0, nil, 2}, "100x10 64x48 102x10"},
		{"another order", media.PostImages, 3, media.PostImages, []any{2, 0, 1}, "102x10 100x10 101x10"},
		{"less, more and another order", media.PostImages, 4, media.PostImages, []any{3, nil, 0, nil}, "103x10 64x48 100x10 64x48"},
		{"all others", media.PostImages, 2, media.PostImages, []any{nil}, "64x48"},
		{"another film", media.PostVideo, 1, media.PostVideo, []any{nil}, "320x240"},
		{"only other words for a film", media.PostVideo, 1, media.PostVideo, []any{0}, "100x10"},
		{"pictures to a film", media.PostImages, 2, media.PostVideo, []any{nil}, "320x240"},
		{"a film to pictures", media.PostVideo, 1, media.PostImages, []any{nil, nil}, "64x48 64x48"},
		{"pictures to words", media.PostImages, 2, media.PostText, []any{}, ""},
		{"words to pictures", media.PostText, 0, media.PostImages, []any{nil}, "64x48"},
	} {
		for _, online := range []bool{false, true} {
			p, _ := we.kolPost(k, "folder", "before", c.before, c.count)
			id := p["id"].(string)
			if c.count > 0 {
				we.fill(id)
			}
			we.addVideo(k, id, "v", post.VideoFresh)
			if online {
				we.pass(k, id)
			}
			videos := we.text(`SELECT GROUP_CONCAT(id) FROM videos WHERE post_id = ?`, id)
			p = we.post(k, id)
			version := map[bool]any{false: p["draft"], true: p["live"]}[online]
			old := addressesOf(version)

			st, out := we.tryEdit(k, id, p["version"].(string), c.name, c.after, c.keep)
			if st != http.StatusOK {
				t.Fatalf("%s: %d %v", c.name, st, out)
			}
			saved := out["post"].(map[string]any)["version"].(string)
			for i, u := range out["uploads"].([]any) {
				if (u == nil) != (c.keep[i] != nil) {
					t.Fatalf("%s: upload %d is %v", c.name, i, u)
				}
				if u == nil {
					continue
				}
				file := map[int][]byte{media.PostImages: png, media.PostVideo: mp4}[c.after]
				we.mustUpload(u.(map[string]any)["token"].(string), file)
			}
			if we.versionStatus(saved) == post.Processing {
				we.w.ProcessPost(context.Background(), we.parseUint(saved))
			}
			if online {
				if now := we.kolFeed(k)[0]; now["text"] != "before" || !slices.Equal(addressesOf(now), old) {
					t.Fatalf("%s: readers see %v before it has passed", c.name, now)
				}
				we.expectOnlyNamed(id)
			}
			we.pass(k, id)

			now := we.kolFeed(k)[0]
			if now["id"] != id || now["text"] != c.name || now["media_type"] != float64(c.after) || sizesOf(t, now["media_sizes"]) != c.sizes {
				t.Fatalf("%s: readers see %v", c.name, now)
			}
			for i, address := range addressesOf(now) {
				if n, stays := c.keep[i].(int); stays && address != old[n] || !stays && slices.Contains(old, address) {
					t.Fatalf("%s: file %d is %v, before it %v", c.name, i, address, old)
				}
			}
			we.expectOnlyNamed(id)
			if got := we.text(`SELECT GROUP_CONCAT(id) FROM videos WHERE post_id = ?`, id); got != videos {
				t.Fatalf("%s: the videos were %s, are %s", c.name, videos, got)
			}
		}
	}
}

// Pictures that are ready at the same moment each take their own place, and one of them, only one, completes the version. One
// that is stored but could not be written into its version is not forgotten.
func TestRule_PostComplete(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	_, version, tokens := we.pictures(k, 6)
	var stored, answered sync.WaitGroup
	stored.Add(len(tokens))
	we.static.OnPut = func(key string) {
		if strings.HasSuffix(key, "-small.bin") {
			stored.Done()
			stored.Wait()
		}
	}
	var completed atomic.Int32
	we.db.setFault(func(q string, args []driver.NamedValue) (bool, error) {
		if statusUpdate("versions", post.Complete)(q, args) {
			completed.Add(1)
		}
		return true, nil
	})
	answers := make([]*httptest.ResponseRecorder, len(tokens))
	for i, token := range tokens {
		img := makeImage(t, "p.png", 10+i, 20)
		loc := we.begin(token, len(img))
		answered.Go(func() { answers[i] = we.patch(loc, 0, img) })
	}
	answered.Wait()
	for i, w := range answers {
		if w.Code != http.StatusNoContent {
			t.Fatalf("picture %d = %d %s", i, w.Code, w.Body)
		}
	}
	if got := sizesOf(t, we.files(version)); got != "10x20 11x20 12x20 13x20 14x20 15x20" || we.versionStatus(version) != post.Complete || completed.Load() != 1 {
		t.Fatalf("status %d, %s, completed %d times", we.versionStatus(version), got, completed.Load())
	}

	we.static.OnPut = nil
	_, version, tokens = we.pictures(k, 1)
	we.db.setFault(failOnce(statusUpdate("versions", post.Complete), false))
	expectTusErr(t, we.upload(tokens[0], makeImage(t, "p.png", 10, 20)), http.StatusInternalServerError, "INTERNAL")
	if got := sizesOf(t, we.files(version)); got != "-" || we.versionStatus(version) != post.Uploading {
		t.Fatalf("status %d, %s", we.versionStatus(version), got)
	}
	we.runQueue(we.w, func() bool { return we.versionStatus(version) == post.Complete })
	if got := sizesOf(t, we.files(version)); got != "10x20" {
		t.Fatalf("finished later: %s", got)
	}
}

// The first file in a place stays. A bad picture fails its version, which takes the others chosen with it all the same: the KOL
// only has to choose the bad one again. A version that is complete takes nothing, and nor does a film's that has had its file.
func TestRule_FillSlot(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	_, version, tokens := we.pictures(k, 2)
	onFirstPut(we.static, func() {
		we.exec(`UPDATE versions SET media = '[{"key":"first","width":1,"height":2},null]' WHERE id = ?`, version)
	})
	expectTusErr(t, we.upload(tokens[0], png), http.StatusConflict, "INVALID_STATE")
	we.static.OnPut = nil
	if got := sizesOf(t, we.files(version)); got != "1x2 -" || we.versionStatus(version) != post.Uploading {
		t.Fatalf("status %d, %s", we.versionStatus(version), got)
	}

	// The second try of a picture that is in its place, only that the answer to it was lost.
	we.db.setFault(failOnce(commit, true))
	expectTusErr(t, we.upload(tokens[1], png), http.StatusInternalServerError, "INTERNAL")
	we.db.setFault(nil)
	before := we.files(version).Keys()
	we.runQueue(we.w, func() bool { left, _ := os.ReadDir(filepath.Join(we.w.Dir, "tus")); return len(left) == 0 })
	if after := we.files(version).Keys(); len(before) != 2 || !slices.Equal(after, before) || we.versionStatus(version) != post.Complete {
		t.Fatalf("status %d, files %v, before %v", we.versionStatus(version), after, before)
	}
	for _, token := range tokens {
		expectTusErr(t, we.create(token, len(png)), http.StatusConflict, "INVALID_STATE")
	}

	id, version, tokens := we.pictures(k, 3)
	we.mustUpload(tokens[0], png)
	expectTusErr(t, we.upload(tokens[1], []byte("not a picture")), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	expectFailed := func(sizes string) {
		t.Helper()
		if got := sizesOf(t, we.files(version)); got != sizes || we.versionStatus(version) != post.Failed || we.post(k, id)["own_failed"] != true {
			t.Fatalf("status %d, %s", we.versionStatus(version), got)
		}
	}
	expectFailed("64x48 - -")
	we.mustUpload(tokens[2], png)
	expectFailed("64x48 - 64x48")
	first := we.files(version)
	p, again := we.edit(k, id, "", media.PostImages, []any{0, nil, 2})
	if len(again) != 1 {
		t.Fatalf("%d pictures to upload again", len(again))
	}
	we.mustUpload(again[0], makeImage(t, "p.png", 10, 20))
	version = p["version"].(string)
	if got := we.files(version); sizesOf(t, got) != "64x48 10x20 64x48" || *got[0] != *first[0] || *got[2] != *first[2] || we.versionStatus(version) != post.Complete {
		t.Fatalf("status %d, %s", we.versionStatus(version), sizesOf(t, got))
	}

	// Even with all its files a failed version stays one: the page has told the KOL so.
	id, version, tokens = we.pictures(k, 1)
	expectTusErr(t, we.upload(tokens[0], []byte("not a picture")), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	we.mustUpload(tokens[0], png)
	expectFailed("64x48")

	film, tokens := we.kolPost(k, "f", "", media.PostVideo, 1)
	for _, status := range []int{post.Processing, post.Failed, post.Complete} {
		we.exec(`UPDATE versions SET status = ? WHERE id = ?`, status, film["version"])
		expectTusErr(t, we.create(tokens[0], 100), http.StatusConflict, "INVALID_STATE")
	}
}

// A file belongs to the versions that name it: it stays as long as one does, at the same address, and is deleted at once when
// none does any more. A new file gets a name that no other had: the CDN keeps what it has under a name.
func TestRule_VersionFiles(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	var names []any // of all files so far, in the order they came
	// expect: the files of this version are those with these numbers in names; -1 is a new one.
	expect := func(version any, want ...int) {
		t.Helper()
		got := addressesOf(version)
		if len(got) != len(want) {
			t.Fatalf("%d files, want %v", len(got), want)
		}
		for i, n := range want {
			if n == -1 && !slices.Contains(names, got[i]) {
				names = append(names, got[i])
			} else if n == -1 || got[i] != names[n] {
				t.Fatalf("file %d is %v, want number %d of %v", i, got[i], n, names)
			}
			if we.picture(got[i]) == nil {
				t.Fatalf("file %d is not there", i)
			}
		}
	}
	save := func(id string, uploads int, keep ...any) map[string]any {
		t.Helper()
		_, tokens := we.edit(k, id, "", media.PostImages, keep)
		if len(tokens) != uploads {
			t.Fatalf("%d uploads, want %d", len(tokens), uploads)
		}
		for _, token := range tokens {
			we.mustUpload(token, png)
		}
		return we.post(k, id)
	}

	id, _, tokens := we.pictures(k, 3)
	for _, token := range tokens {
		we.mustUpload(token, png)
	}
	we.addVideo(k, id, "v", post.VideoFresh)
	we.pass(k, id)
	expect(we.post(k, id)["live"], -1, -1, -1)
	p := save(id, 2, 2, nil, 0, nil)
	expect(p["draft"], 2, -1, 0, -1)
	expect(p["live"], 0, 1, 2)
	we.expectOnlyNamed(id)

	p = save(id, 0, 3, 0) // number 3 goes, number 2 is still online
	expect(p["draft"], 4, 2)
	expect(p["live"], 0, 1, 2)
	we.expectOnlyNamed(id)
	we.kolDo(k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusOK)
	expect(we.post(k, id)["live"], 0, 1, 2)
	we.expectOnlyNamed(id)

	p = save(id, 1, 1, nil)
	expect(p["draft"], 1, -1)
	we.pass(k, id)
	expect(we.kolFeed(k)[0], 1, 5)
	we.expectOnlyNamed(id)

	id, _, tokens = we.pictures(k, 1)
	we.mustUpload(tokens[0], png)
	expect(we.post(k, id)["draft"], -1)
	we.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
	we.expectOnlyNamed(id)
}

// Saved once more, a draft is gone, and what was on its way to it comes too late.
func TestRule_NewerVersionWins(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	never, _, _ := we.pictures(k, 1)
	online, _ := we.published(k, "v")
	for _, id := range []string{never, online} {
		p, old := we.edit(k, id, "old", media.PostImages, keep(2))
		var newer []string
		onFirstPut(we.static, func() { _, newer = we.edit(k, id, "newer", media.PostImages, keep(1)) })
		expectTusErr(t, we.upload(old[0], png), http.StatusNotFound, "NOT_FOUND")
		we.static.OnPut = nil
		expectTusErr(t, we.create(old[1], len(png)), http.StatusNotFound, "NOT_FOUND")
		if we.rows(`SELECT id FROM versions WHERE id = ?`, p["version"]) != 0 {
			t.Fatal("the version before is still there")
		}
		we.mustUpload(newer[0], png)
		draft := we.post(k, id)["draft"].(map[string]any)
		if files := addressesOf(draft); draft["text"] != "newer" || draft["status"] != float64(post.Complete) || len(files) != 1 || we.picture(files[0]) == nil {
			t.Fatalf("the draft is %v", draft)
		}
	}
}

// A post that nobody has seen is deleted with all that is in it, whatever is on its way at that moment. What the transcoder has
// stored by then it takes back, if it is a video of the folder, or leaves to the daily sweep. The verdict stays on record.
func TestRule_DeleteCascade(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	del := func(id string) func() {
		return func() {
			if w := we.raw(call{method: "DELETE", path: "/api/v1/kol/posts/" + id, token: k.token}); w.Code != http.StatusNoContent {
				t.Errorf("delete = %d %s", w.Code, w.Body)
			}
		}
	}
	gone := func(when, id string) {
		t.Helper()
		if n := we.rows(`SELECT id FROM posts WHERE id = ? UNION ALL SELECT id FROM versions WHERE post_id = ?
			UNION ALL SELECT id FROM videos WHERE post_id = ?`, id, id, id); n != 0 {
			t.Fatalf("%s: %d rows left", when, n)
		}
		waitGone(t, func() []string { return append(we.videos.Keys(""), we.static.Keys("covers/")...) })
		we.expectLocalEmpty("tus", "originals", "work", "starts")
		we.now = we.now.Add(25 * time.Hour)
		we.w.Cleanup(context.Background())
		if left := we.static.Keys(""); len(left) != 0 {
			t.Fatalf("%s: stored %v", when, left)
		}
	}

	id, film := we.filmJob(k, mp4)
	onFirstPut(we.static, del(id))
	film.start()
	gone("its film in the works", id)

	id, _, tokens := we.pictures(k, 2)
	onFirstPut(we.static, del(id))
	expectTusErr(t, we.upload(tokens[0], png), http.StatusNotFound, "NOT_FOUND")
	gone("a picture on its way", id)

	id, _, tokens = we.pictures(k, 1)
	we.mustUpload(tokens[0], png)
	done := we.addVideo(k, id, "done", post.VideoFresh)
	we.videos.Seed(media.SegmentObject(we.parseUint(done), 0), []byte("ts"), we.now)
	we.mustUpload(we.coverToken(k, done), png)
	we.send(k, id)
	we.judge(id, 0, nil)
	we.edit(k, id, "better", media.PostImages, keep(2, 0))
	inTheWorks := we.videoJob(k, id, mp4)
	onFirstPut(we.videos, del(id))
	inTheWorks.start()
	gone("a refused post with a draft and a video in the works", id)
	if n := we.rows(`SELECT id FROM verdicts WHERE post_id = ?`, id); n != 1 {
		t.Fatalf("%d verdicts on record", n)
	}

	for range 10 {
		p, _ := we.kolPost(k, "f", "", media.PostImages, 2)
		id := p["id"].(string)
		we.fill(id)
		var both sync.WaitGroup
		both.Go(del(id))
		var saved *httptest.ResponseRecorder
		both.Go(func() {
			saved = we.raw(call{method: "PUT", path: "/api/v1/kol/posts/" + id, token: k.token,
				body: map[string]any{"from": p["version"], "text": "x", "media_type": media.PostImages, "keep": keep(3, 1)}})
		})
		both.Wait()
		if saved.Code != http.StatusOK && saved.Code != http.StatusNotFound {
			t.Fatalf("save = %d %s", saved.Code, saved.Body)
		}
		gone("saved at the same moment", id)
	}
}

// The daily sweep keeps every file that a version names, whatever became of the version, and deletes the others once they are a
// day old.
func TestRule_SweepKeepsNamedFiles(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	var id string
	for _, online := range []bool{false, true} {
		for _, status := range []int{post.Uploading, post.Processing, post.Failed, post.Complete} {
			id, _, _ = we.pictures(k, 2)
			we.fill(id)
			if online {
				we.addVideo(k, id, "v", post.VideoFresh)
				we.pass(k, id)
				we.edit(k, id, "", media.PostImages, keep(2, 1))
				we.fill(id)
			}
			we.exec(`UPDATE versions SET status = ? WHERE post_id = ? ORDER BY id DESC LIMIT 1`, status, id)
		}
	}
	film, _ := we.kolPost(k, "f", "", media.PostVideo, 1)
	we.fill(film["id"].(string))
	want := we.static.Keys("posts/")
	if len(want) != 2*(4*2+4*3+1) {
		t.Fatalf("%d files", len(want))
	}
	for _, key := range media.PostObjects(we.parseUint(id), "unnamed") {
		we.static.Seed(key, []byte("x"), we.now)
	}
	we.static.Seed(media.PostImageObject(999_000_001, "x"), []byte("its post is gone"), we.now)
	we.static.Seed("posts/junk", []byte("x"), we.now)
	we.now = we.now.Add(24*time.Hour + time.Second)
	young := media.PostImageObject(999_000_001, "young")
	we.static.Seed(young, []byte("x"), we.now.Add(-24*time.Hour))
	want = append(want, young)
	slices.Sort(want)

	we.w.Cleanup(context.Background())
	if got := we.static.Keys("posts/"); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("after the sweep: %v\nwant %v", got, want)
	}
}
