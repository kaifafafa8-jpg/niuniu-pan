package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// New versions of posts, and pins.

// draft makes a folder with a post, not sent in, whose media are seeded, each file's content being "<id of the post's
// row>:<n>", that of a small image the same and "s", and its size (100+n)x10.
func (e *env) draft(k kolAccount, mediaType, count int) string {
	e.t.Helper()
	text := ""
	if mediaType == 0 {
		text = "text"
	}
	p, _ := e.kolPost(k, "f", text, mediaType, count)
	folderID := p["id"].(string)
	id := e.postOf(folderID)
	prefix := e.postPrefix(id)
	picture := func(object, content string) {
		sealed, err := media.SealPicture(media.KolPictureKey(testContentKey, e.parseUint(k.id)), []byte(content))
		if err != nil {
			e.t.Fatal(err)
		}
		e.static.Seed(object, sealed, e.now)
	}
	for n := range count {
		content := id + ":" + strconv.Itoa(n)
		if mediaType == 1 {
			picture(media.PostImageObject(prefix, n), content)
			picture(media.PostSmallImageObject(prefix, n), content+"s")
		} else {
			e.static.Seed(media.PostVideoObject(prefix), []byte(content), e.now)
		}
		e.exec(`UPDATE posts SET media_sizes = JSON_SET(media_sizes, ?, JSON_OBJECT('width', ?, 'height', 10, 'hash', SHA2(?, 256))) WHERE id = ?`,
			fmt.Sprintf("$[%d]", n), 100+n, content, id)
	}
	if mediaType == 2 {
		picture(media.PostPosterObject(prefix), "poster")
	}
	e.exec(`UPDATE posts SET status = 4 WHERE id = ?`, id)
	return folderID
}

// livePost is a draft that has passed.
func (e *env) livePost(k kolAccount, mediaType, count int) string {
	e.t.Helper()
	folderID := e.draft(k, mediaType, count)
	e.pass(k, folderID)
	return folderID
}

// keep is the files of a new version: first those that stay, by their places in the last one, then those still to come.
func keep(count int, places ...int) []any {
	out := make([]any, count)
	for i, n := range places {
		out[i] = n
	}
	return out
}

// tryEdit saves a new version on top of the version from.
func (e *env) tryEdit(k kolAccount, folderID, from, text string, mediaType int, keep any) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + folderID, token: k.token,
		body: map[string]any{"from": from, "text": text, "media_type": mediaType, "keep": keep}})
}

// edit saves a new version of count files and must succeed; it returns the post and the upload tokens of those it does not
// keep.
func (e *env) edit(k kolAccount, folderID, text string, mediaType, count int, places ...int) (map[string]any, []string) {
	e.t.Helper()
	st, out := e.tryEdit(k, folderID, e.post(k, folderID)["version"].(string), text, mediaType, keep(count, places...))
	if st != http.StatusOK {
		e.t.Fatalf("edit = %d %v", st, out)
	}
	tokens := []string{}
	for _, u := range out["uploads"].([]any) {
		tokens = append(tokens, u.(map[string]any)["token"].(string))
	}
	return out["post"].(map[string]any), tokens
}

// upload stores a file for each token of an edit or a post, and ends the transcoding of a video.
func (we *workerEnv) uploadAll(tokens []string, file []byte, videoOf string) {
	we.t.Helper()
	for _, tok := range tokens {
		if w := we.upload(tok, file); w.Code != http.StatusNoContent {
			we.t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
	}
	if videoOf != "" {
		we.w.ProcessPost(context.Background(), we.parseUint(videoOf))
	}
}

func (e *env) pin(k kolAccount, id string, pinned bool) map[string]any {
	e.t.Helper()
	e.now = e.now.Add(time.Millisecond)
	return e.kolDo(k, "PUT", "/posts/"+id+"/pinned", map[string]bool{"pinned": pinned}, http.StatusOK)
}

// media returns the stored contents behind a post's URLs, in order; of an image, that of the large one, after
// checking that the small one at its place belongs to it (real images, told by their "RIFF", are not compared).
func (e *env) media(p map[string]any) string {
	e.t.Helper()
	var out []string
	add := func(url any, data []byte) {
		if data == nil {
			e.t.Fatalf("%s is not stored", url)
		}
		out = append(out, string(data))
	}
	small := p["image_small_urls"].([]any)
	for i, url := range p["image_urls"].([]any) {
		add(url, e.picture(url))
		if s := string(e.picture(small[i])); s != out[i]+"s" && !(strings.HasPrefix(s, "RIFF") && strings.HasPrefix(out[i], "RIFF")) {
			e.t.Fatalf("small image %d is %q, the large one %q", i, s, out[i])
		}
	}
	if len(small) != len(out) {
		e.t.Fatalf("%d small images, %d large", len(small), len(out))
	}
	if url := p["video_url"]; url != nil {
		add(url, e.static.Get(objectOf(url)))
		add(p["video_poster_url"], e.picture(p["video_poster_url"]))
	}
	return strings.Join(out, " ")
}

// draftOf is the id of the draft row of a folder's post, "" when there is none.
func (e *env) draftOf(folderID string) string {
	e.t.Helper()
	return e.text(`SELECT COALESCE(MAX(d.id), '') FROM posts p JOIN posts d ON d.edit_of = p.id WHERE p.folder_id = ?`, folderID)
}

func (e *env) text(query string, args ...any) string {
	e.t.Helper()
	var s string
	if err := testDB.QueryRow(query, args...).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

// postOf is the id of the row of a folder's post: that of what was judged last, or never.
func (e *env) postOf(folderID string) string {
	e.t.Helper()
	return e.text(`SELECT id FROM posts WHERE folder_id = ?`, folderID)
}

func (e *env) rows(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := testDB.QueryRow(`SELECT COUNT(*) FROM posts WHERE `+query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func rfc(t time.Time) string { return t.UTC().Truncate(time.Second).Format(time.RFC3339) }

// expectUntouched checks that the folder still shows this version of its post, whole, with a draft in this status (nil:
// none).
func (e *env) expectUntouched(k kolAccount, folderID string, before map[string]any, draft any) {
	e.t.Helper()
	p := e.post(k, folderID)
	var status any
	if d, ok := p["draft"].(map[string]any); ok {
		status = d["status"]
	}
	if fmt.Sprint(status) != fmt.Sprint(draft) {
		e.t.Fatalf("the draft is %v, want %v", status, draft)
	}
	for _, key := range []string{"id", "list", "status", "reason", "text", "media_type", "image_urls", "image_small_urls", "video_url", "video_poster_url",
		"media_sizes", "published_at", "pinned"} {
		if fmt.Sprint(p[key]) != fmt.Sprint(before[key]) {
			e.t.Fatalf("%s = %v, was %v", key, p[key], before[key])
		}
	}
	e.media(p)
}

// AC42: a new version that changes nothing but the text waits for its review like every other, and keeps the publish time.
func TestAC42_TextEditWaitsForReview(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.livePost(k, 1, 2)
	id := e.postOf(f)
	published := rfc(e.now)
	before := e.post(k, f)
	files := e.media(before)

	e.now = e.now.Add(time.Hour)
	p, tokens := e.edit(k, f, " new text ", 1, 2, 0, 1)
	if len(tokens) != 0 || p["draft"].(map[string]any)["text"] != "new text" || p["version"] != e.draftOf(f) || p["saved_at"] != rfc(e.now) {
		t.Fatalf("edited = %v, %d uploads", p, len(tokens))
	}
	e.expectUntouched(k, f, before, 4)
	e.send(k, f)
	e.expectUntouched(k, f, before, 4)
	if feed := e.feedIDs("?kol_id=" + k.id); feed != f || e.postOf(f) != id {
		t.Fatalf("feed %s while it waits", feed)
	}
	e.pass(k, f)
	p = e.post(k, f)
	if e.postOf(f) == id || p["status"] != 5.0 || p["text"] != "new text" || p["published_at"] != published || p["draft"] != nil || e.media(p) != files {
		t.Fatalf("passed = %v", p)
	}
	e.waitNoFiles(e.postPrefix(id))
	// A hidden post is shown again by a new version that passes; a video and a text go the same way.
	e.hide(k, f, true)
	e.edit(k, f, "", 1, 2, 0, 1)
	e.send(k, f)
	if got := e.feedIDs("?kol_id=" + k.id); got != "" {
		t.Fatalf("shown before the review: %s", got)
	}
	e.pass(k, f)
	if p = e.post(k, f); p["status"] != 5.0 || p["text"] != "" || p["published_at"] != published || e.feedIDs("?kol_id="+k.id) != f {
		t.Fatalf("edited while hidden = %v", p)
	}
	f = e.livePost(k, 2, 1)
	video := e.postOf(f)
	e.edit(k, f, "v2", 2, 1, 0)
	e.pass(k, f)
	if p = e.post(k, f); p["text"] != "v2" || e.media(p) != video+":0 poster" || sizesOf(p) != "100x10" {
		t.Fatalf("video post = %v", p)
	}
	f = e.published(k)
	e.edit(k, f, "t2", 0, 0)
	e.pass(k, f)
	if p = e.post(k, f); p["text"] != "t2" || p["status"] != 5.0 {
		t.Fatalf("text post = %v", p)
	}
}

func TestRule_EditValidation(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	images, video, text := e.livePost(k, 1, 3), e.livePost(k, 2, 1), e.published(k)
	broken := e.draft(k, 1, 2)
	e.exec(`UPDATE posts SET status = 3, media_sizes = JSON_SET(media_sizes, '$[1]', NULL) WHERE folder_id = ?`, broken)
	for _, c := range []struct {
		folder string
		text   string
		typ    int
		keep   any
		field  string
	}{
		{images, "", 1, nil, "keep"},
		{images, "", 1, []any{}, "keep"},
		{images, "", 1, keep(10), "keep"},
		{images, "", 1, []int{1, 0, 2}, "keep"},
		{images, "", 1, []any{1, nil, 1}, "keep"},
		{images, "", 1, []int{-1}, "keep"},
		{images, "", 1, []int{0, 3}, "keep"},
		{images, "", 2, []int{0}, "keep"},
		{images, "", 2, keep(2), "keep"},
		{images, "x", 0, keep(1), "keep"},
		{video, "", 1, []int{0}, "keep"},
		{video, "", 2, []int{1}, "keep"},
		{text, "", 1, []int{0}, "keep"},
		{broken, "", 1, []int{0, 1}, "keep"}, // the second has not come
		{images, "", 3, keep(1), "media_type"},
		{images, " ", 0, []any{}, "text"},
		{images, strings.Repeat("字", 2001), 1, []int{0, 1, 2}, "text"},
		{images, "", 1, "0", "body"},
	} {
		st, out := e.tryEdit(k, c.folder, e.post(k, c.folder)["version"].(string), c.text, c.typ, c.keep)
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if f := out["error"].(map[string]any)["field"]; f != c.field {
			t.Fatalf("%+v: field %v", c, f)
		}
	}
	// 2000 characters escaped to 24KB still fit.
	e.edit(k, text, strings.Repeat("\U0001F600", 2000), 0, 0)
	// Nobody saves on top of what he has not seen, nor while it waits.
	version := e.post(k, images)["version"].(string)
	e.edit(k, images, "newer", 1, 3, 0, 1, 2)
	for _, from := range []string{version, "", "x"} {
		st, out := e.tryEdit(k, images, from, "", 1, []int{0, 1, 2})
		expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	}
	newer := e.send(k, images)["version"].(string)
	st, out := e.tryEdit(k, images, newer, "", 1, []int{0, 1, 2})
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	if p := e.post(k, images); p["version"] != newer || p["draft"].(map[string]any)["text"] != "newer" {
		t.Fatalf("after refused saves: %v", p)
	}
	// A version still on its way, in the works or failed gives way to the next one.
	for _, status := range []int{1, 2, 3} {
		e.exec(`UPDATE posts SET status = ? WHERE folder_id = ?`, status, broken)
		e.edit(k, broken, "", 1, 2, 0)
	}
	if n := e.rows(`kol_id = ?`, k.id); n != 6 { // four posts, two drafts
		t.Fatalf("%d rows", n)
	}
}

// AC43: readers see and save the whole old version while the new one is uploaded, transcoded, waits for its KOL and then
// for a reviewer, until it takes the old one's place in one step.
func TestAC43_ReadersSeeOldVersionUntilItPasses(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	f := we.livePost(k, 1, 2)
	id := we.postOf(f)
	published := rfc(we.now)
	before := we.post(k, f)
	same := func(draft int) {
		t.Helper()
		we.expectUntouched(k, f, before, draft)
		if got := we.feedIDs("?kol_id=" + k.id); got != f {
			t.Fatalf("feed = %s, want %s", got, f)
		}
		if st, out := we.save(we.createUser().token, f); st != http.StatusNoContent {
			t.Fatalf("save during the edit = %d %v", st, out)
		}
	}
	swapped := func(text string) map[string]any {
		t.Helper()
		p := we.post(k, f)
		if we.postOf(f) == id || p["status"] != 5.0 || p["draft"] != nil || p["text"] != text || p["published_at"] != published {
			t.Fatalf("after the edit: %v", p)
		}
		if we.rows(`id = ? OR edit_of = ?`, id, id) != 0 {
			t.Fatal("the old version is still there")
		}
		we.waitNoFiles(we.postPrefix(id))
		return p
	}

	we.now = we.now.Add(time.Hour)
	_, tokens := we.edit(k, f, "images", 1, 3, 1)
	if len(tokens) != 2 {
		t.Fatalf("%d uploads", len(tokens))
	}
	same(1)
	we.uploadAll(tokens[:1], png, "")
	same(1)
	we.uploadAll(tokens[1:], png, "")
	same(4)
	we.send(k, f)
	same(4)
	we.judge(f, 3)
	p := swapped("images")
	if m := strings.Fields(we.media(p)); len(p["image_urls"].([]any)) != 3 || m[0] != id+":1" {
		t.Fatalf("the kept image is not first: %v", p)
	}

	id = we.postOf(f)
	before = we.post(k, f)
	we.now = we.now.Add(time.Hour)
	_, tokens = we.edit(k, f, "video", 2, 1)
	we.uploadAll(tokens, mp4, "")
	same(2)
	we.send(k, f)
	same(2)
	we.w.ProcessPost(context.Background(), we.parseUint(we.draftOf(f)))
	same(4)
	we.judge(f, 3)
	we.media(swapped("video"))
	we.expectLocalEmpty("tus", "originals", "work", "starts")
}

func TestAC44_EveryMediaChange(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	for _, c := range []struct {
		name       string
		typ, count int // before
		newTyp     int // after
		keep       []any
		want       string // contents after, "%" for the post's old id, "new" for an uploaded file
		sizes      string
	}{
		{"drop one image", 1, 3, 1, []any{0, 2}, "%:0 %:2", "100x10 102x10"},
		{"drop and add", 1, 3, 1, []any{1, nil, nil}, "%:1 new new", "101x10 64x48 64x48"},
		{"another one in the middle", 1, 3, 1, []any{0, nil, 2}, "%:0 new %:2", "100x10 64x48 102x10"},
		{"another first one", 1, 2, 1, []any{nil, 1}, "new %:1", "64x48 101x10"},
		{"add", 1, 1, 1, []any{0, nil}, "%:0 new", "100x10 64x48"},
		{"replace all", 1, 2, 1, []any{nil}, "new", "64x48"},
		{"another video", 2, 1, 2, []any{nil}, "new", "320x240"},
		{"images to text", 1, 2, 0, []any{}, "", ""},
		{"video to images", 2, 1, 1, []any{nil, nil}, "new new", "64x48 64x48"},
		{"text to video", 0, 0, 2, []any{nil}, "new", "320x240"},
	} {
		// A post that nobody has judged has one version only; one that is online keeps the old one until this has passed.
		for _, online := range []bool{false, true} {
			f := we.draft(k, c.typ, c.count)
			if online {
				we.pass(k, f)
			}
			id := we.postOf(f)
			st, out := we.tryEdit(k, f, id, c.name, c.newTyp, c.keep)
			if st != http.StatusOK {
				t.Fatalf("%s: %d %v", c.name, st, out)
			}
			file, videoOf := png, ""
			if c.newTyp == 2 {
				file, videoOf = mp4, out["post"].(map[string]any)["version"].(string)
			}
			for _, u := range out["uploads"].([]any) {
				we.uploadAll([]string{u.(map[string]any)["token"].(string)}, file, videoOf)
			}
			if online {
				if we.postOf(f) != id {
					t.Fatalf("%s: the post has changed without a verdict", c.name)
				}
				we.pass(k, f)
			}
			p := we.post(k, f)
			if we.postOf(f) == id || p["draft"] != nil || p["status"] != map[bool]float64{true: 5, false: 4}[online] || p["media_type"] != float64(c.newTyp) || p["text"] != c.name {
				t.Fatalf("%s: %v", c.name, p)
			}
			got := strings.Split(we.media(p), " ")
			want := strings.Split(c.want, " ")
			if c.want == "" {
				got, want = nil, nil
				if len(we.static.Keys(we.postPrefix(we.postOf(f)))) != 0 {
					t.Fatalf("%s: a text post has files", c.name)
				}
			}
			// Uploaded files are binary and may hold spaces, so only the seeded ones are compared by content.
			for i, w := range want {
				if w == "new" {
					break
				}
				if got[i] != strings.ReplaceAll(w, "%", id) {
					t.Fatalf("%s: media %d = %q, want %q", c.name, i, got[i], w)
				}
			}
			if got := sizesOf(p); got != c.sizes {
				t.Fatalf("%s: sizes %q, want %q", c.name, got, c.sizes)
			}
			we.waitNoFiles(we.postPrefix(id))
		}
	}
}

// AC45: a version whose files fail, or never come, leaves the post as it was and says so.
func TestAC45_FailedEditLeavesPost(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	f := we.livePost(k, 1, 2)
	id := we.postOf(f)
	before := we.post(k, f)
	alert := func(want bool) {
		t.Helper()
		if got := we.kolDo(k, "GET", "/posts/counts", nil, http.StatusOK)["published_alert"]; got != want {
			t.Fatalf("alert %v, want %v", got, want)
		}
	}

	_, tokens := we.edit(k, f, "bad image", 1, 3, 0, 1)
	failed := we.draftOf(f)
	expectTusErr(t, we.upload(tokens[0], []byte("not an image at all")), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	we.expectUntouched(k, f, before, 3)
	alert(true)

	_, tokens = we.edit(k, f, "bad video", 2, 1)
	if we.rows(`id = ?`, failed) != 0 {
		t.Fatal("the failed version outlived the next one")
	}
	we.waitNoFiles(we.postPrefix(failed))
	we.expectUntouched(k, f, before, 1)
	alert(false)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("video = %d %s", w.Code, w.Body)
	}
	failed = we.draftOf(f)
	os.Remove(filepath.Join(we.w.Dir, "originals", "p"+failed))
	we.w.ProcessPost(context.Background(), we.parseUint(failed))
	we.expectUntouched(k, f, before, 3)

	we.edit(k, f, "never uploaded", 2, 1)
	we.now = we.now.Add(24*time.Hour + time.Second)
	we.w.Cleanup(context.Background())
	we.expectUntouched(k, f, before, 3)
	if p := we.post(k, f); p["todo"] != "media" {
		t.Fatalf("it can be sent in: %v", p)
	}
	// He gives it up: the post is as if he had never begun.
	failed = we.draftOf(f)
	if p := we.kolDo(k, "DELETE", "/posts/"+f+"/draft", nil, http.StatusOK); p["version"] != id || p["todo"] != "nothing" {
		t.Fatalf("given up: %v", p)
	}
	we.expectUntouched(k, f, before, nil)
	we.waitNoFiles(we.postPrefix(failed))
	st, out := we.do(call{method: "DELETE", path: "/api/v1/kol/posts/" + f + "/draft", token: k.token})
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	we.edit(k, f, "the same pictures", 1, 2, 0, 1)
	kept := we.postPrefix(we.draftOf(f))
	if n := len(we.static.Keys(kept)); n != 4 {
		t.Fatalf("a draft that keeps 2 pictures has %d files", n)
	}
	we.kolDo(k, "DELETE", "/posts/"+f+"/draft", nil, http.StatusOK)
	we.waitNoFiles(kept)
	we.expectUntouched(k, f, before, nil)
}

// AC119: a post whose files failed stays with its KOL, who chooses only the bad one again; the others keep their places.
func TestAC119_OnlyTheBadFileAgain(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	for _, judged := range []bool{false, true} {
		post, tokens := we.kolPost(k, "f", "", 1, 3)
		f := post["id"].(string)
		v := we.addVideo(f, "v", 5)
		list := "draft"
		if judged { // turned down, and rewritten with three new images
			we.uploadAll(tokens, png, "")
			we.send(k, f)
			we.judge(f, 0)
			_, tokens = we.edit(k, f, "", 1, 3)
			list = "rejected"
		}
		we.uploadAll(tokens[:1], png, "")
		we.uploadAll(tokens[2:], makeImage(t, "third.png", 30, 20), "")
		expectTusErr(t, we.upload(tokens[1], mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
		p := we.post(k, f)
		newest := p
		if judged {
			newest = p["draft"].(map[string]any)
		}
		if p["list"] != list || p["todo"] != "media" || newest["status"] != 3.0 || sizesOf(newest) != "64x48 - 30x20" {
			t.Fatalf("the KOL sees %v", p)
		}
		st, out := we.do(call{method: "PUT", path: "/api/v1/kol/posts/" + f + "/sent", token: k.token, body: map[string]any{"sent": true, "from": p["version"]}})
		expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
		version := p["version"].(string)
		st, out = we.tryEdit(k, f, version, "", 1, []any{0, nil, 2})
		if st != http.StatusOK || len(out["uploads"].([]any)) != 1 {
			t.Fatalf("save = %d %v", st, out)
		}
		we.waitNoFiles(we.postPrefix(version))
		we.uploadAll([]string{out["uploads"].([]any)[0].(map[string]any)["token"].(string)}, makeImage(t, "second.png", 40, 20), "")
		if p = we.post(k, f); p["list"] != list || p["todo"] != nil || we.videoRow(v) != "5" {
			t.Fatalf("the KOL sees %v", p)
		}
		we.pass(k, f)
		if p = we.post(k, f); p["status"] != 5.0 || sizesOf(p) != "64x48 40x20 30x20" {
			t.Fatalf("passed: %v", p)
		}
		we.media(p)
	}
}

// Whatever goes wrong on the way of a new version, what the KOL had before is there, whole.
func TestRule_SaveDraftKeepsOldOnFailure(t *testing.T) {
	e := newEnv(t)
	db := newFaultDB(t)
	e.serve(db.DB)
	k := e.newKol()
	draft := e.draft(k, 1, 3)
	live := e.livePost(k, 1, 3)
	e.edit(k, live, "draft", 1, 3, 0, 1, 2)
	view := func(f string) (string, []string) {
		p := e.post(k, f)
		files := append(e.static.Keys(e.postPrefix(e.postOf(f))), e.static.Keys(e.postPrefix(p["version"].(string)))...)
		return fmt.Sprint(p), files
	}
	for _, f := range []string{draft, live} {
		version := e.post(k, f)["version"].(string)
		before, files := view(f)
		rows := e.rows(`kol_id = ?`, k.id)
		same := func(when string) {
			t.Helper()
			db.setFault(nil)
			e.static.PutErr = nil
			after, _ := view(f)
			if after != before {
				t.Fatalf("%s: %s, before %s", when, after, before)
			}
			if n := e.rows(`kol_id = ?`, k.id); n != rows {
				t.Fatalf("%s: %d rows, before %d", when, n, rows)
			}
			for try := 0; ; try++ {
				if _, now := view(f); slices.Equal(now, files) && len(e.static.Keys("posts/")) == 6*3 {
					break
				}
				if time.Sleep(10 * time.Millisecond); try == 200 {
					t.Fatalf("%s: objects %v", when, e.static.Keys("posts/"))
				}
			}
		}
		fails := func(when string, keep []any) {
			t.Helper()
			st, out := e.tryEdit(k, f, version, "x", 1, keep)
			expectErr(t, st, out, http.StatusInternalServerError, "INTERNAL")
			same(when)
		}
		for _, keep := range [][]any{{0, 2, nil}, {0, 2}} { // with an upload to come, and without
			e.static.PutErr = func(key string) error {
				if strings.HasSuffix(key, "/1-small.bin") {
					return errors.New("cos: request timed out")
				}
				return nil
			}
			fails("a copy fails", keep)
			db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool { return strings.HasPrefix(q, "UPDATE posts SET status = ?") }, false))
			fails("the last write fails", keep)
			db.setFault(failOnce(commit, false))
			fails("the commit fails", keep)
		}

		// Between the copy and the end somebody has been quicker: it is not a failure, it has come too late.
		late := func(when string) {
			t.Helper()
			st, out := e.tryEdit(k, f, version, "late", 1, []any{0, 1, 2})
			expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
			before, _ = view(f)
			same(when)
		}
		v := e.addVideo(f, "v", 5)
		db.setFault(beforeLock(func() { e.send(k, f) }))
		late("sent in")
		e.cancel(k, f)
		db.setFault(beforeLock(func() {
			e.exec(`UPDATE posts SET media_sizes = JSON_SET(media_sizes, '$[1].hash', 'other') WHERE id = ?`, version)
		}))
		late("a file sent once more")
		e.exec(`DELETE FROM videos WHERE id = ?`, v)
		save := func() {
			p, _ := e.edit(k, f, "sooner", 1, 3, 0, 1, 2)
			e.waitNoFiles(e.postPrefix(version))
			version = p["version"].(string)
			_, files = view(f)
		}
		db.setFault(beforeLock(save))
		late("saved in another tab")
		e.static.PutErr = func(string) error { e.static.PutErr = nil; save(); return nil }
		late("saved in another tab, and the files to copy are gone")

		// The save has gone through, only its answer is lost.
		db.setFault(failOnce(commit, true))
		st, out := e.tryEdit(k, f, version, "saved", 1, []any{0, 1, 2})
		expectErr(t, st, out, http.StatusInternalServerError, "INTERNAL")
		db.setFault(nil)
		time.Sleep(50 * time.Millisecond) // a wrong clean-up runs in the background
		p := e.post(k, f)
		newest, _ := p["draft"].(map[string]any)
		if newest == nil {
			newest = p
		}
		if p["version"] == version || newest["text"] != "saved" || newest["status"] != 4.0 {
			t.Fatalf("saved after all: %v", p)
		}
		e.media(newest)
		media.DeletePrefix(context.Background(), e.static, e.postPrefix(version)) // as the daily sweep does
	}
	// The API was killed before the end: a row that belongs to nothing, which nobody sees.
	before, _ := view(live)
	e.exec(`INSERT INTO posts (kol_id, text, media_type, media_count, media_sizes, status, created_at) VALUES (?, 'lost', 1, 1, '[null]', 1, ?)`, k.id, e.now)
	if after, _ := view(live); after != before || e.kolDo(k, "GET", "/posts/counts", nil, http.StatusOK)["draft"] != 1.0 {
		t.Fatalf("after a crash: %s", after)
	}
}

func TestAC46_SeveralPins(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	var id []string
	for range 5 {
		e.now = e.now.Add(time.Minute)
		id = append(id, e.published(k))
	}
	feed := func(want ...int) {
		t.Helper()
		var s []string
		for _, n := range want {
			s = append(s, id[n])
		}
		if got := e.feedIDs("?kol_id=" + k.id); got != strings.Join(s, ",") {
			t.Fatalf("feed %s, want %s", got, strings.Join(s, ","))
		}
	}
	const list = "/api/v1/kol/posts?list=published"
	everyone, backOffice := e.feedIDs("?limit=5"), ids(e.list(k.token, list), "id")
	feed(4, 3, 2, 1, 0)
	if p := e.pin(k, id[1], true); p["pinned"] != true || p["id"] != id[1] || p["status"] != 5.0 {
		t.Fatalf("pinned = %v", p)
	}
	feed(1, 4, 3, 2, 0)
	e.pin(k, id[3], true)
	e.pin(k, id[0], true)
	feed(0, 3, 1, 4, 2)
	e.pin(k, id[1], true) // already pinned: keeps its place
	feed(0, 3, 1, 4, 2)
	if got := e.feedIDs("?limit=5"); got != everyone {
		t.Fatalf("feed of everyone %s, want %s", got, everyone)
	}
	if got := ids(e.list(k.token, list), "id"); got != backOffice {
		t.Fatalf("back office %s, want %s", got, backOffice)
	}
	// Unpinned it goes back to its place by time; pinned again it goes on top.
	if p := e.pin(k, id[3], false); p["pinned"] != false {
		t.Fatalf("unpinned = %v", p)
	}
	feed(0, 1, 4, 3, 2)
	e.pin(k, id[3], false)
	feed(0, 1, 4, 3, 2)
	e.pin(k, id[3], true)
	feed(3, 0, 1, 4, 2)
	var flags []string
	_, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?kol_id=" + k.id})
	for _, it := range out["items"].([]any) {
		flags = append(flags, fmt.Sprint(it.(map[string]any)["pinned"]))
	}
	if strings.Join(flags, ",") != "true,true,true,false,false" {
		t.Fatalf("pinned flags %v", flags)
	}

	for _, body := range []any{map[string]any{}, map[string]any{"pinned": nil}, map[string]any{"pinned": 1}} {
		st, out := e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + id[0] + "/pinned", token: k.token, body: body})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	feed(3, 0, 1, 4, 2)
}

func TestAC47_PinSurvivesHideAndEdit(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	var f []string
	for range 4 {
		we.now = we.now.Add(time.Minute)
		f = append(f, we.livePost(k, 1, 2))
	}
	feed := func(want ...int) {
		t.Helper()
		var s []string
		for _, n := range want {
			s = append(s, f[n])
		}
		if got := we.feedIDs("?kol_id=" + k.id); got != strings.Join(s, ",") {
			t.Fatalf("feed %s, want %s", got, strings.Join(s, ","))
		}
	}
	for n := range 3 {
		we.pin(k, f[n], true)
	}
	feed(2, 1, 0, 3)
	we.hide(k, f[1], true)
	feed(2, 0, 3)
	we.hide(k, f[1], false)
	feed(2, 1, 0, 3)

	we.now = we.now.Add(time.Hour)
	old := we.postOf(f[1])
	we.edit(k, f[1], "one image less", 1, 1, 0)
	we.pass(k, f[1])
	if we.postOf(f[1]) == old {
		t.Fatal("same id after an edit")
	}
	feed(2, 1, 0, 3)
	// What counts is the pin at the moment of the replacement, not when the new version was begun or sent in.
	_, up1 := we.edit(k, f[3], "pinned meanwhile", 1, 3, 0, 1)
	_, up2 := we.edit(k, f[2], "unpinned meanwhile", 1, 3, 0, 1)
	we.uploadAll([]string{up1[0], up2[0]}, png, "")
	we.send(k, f[2])
	we.pin(k, f[3], true)
	we.pin(k, f[2], false)
	we.pass(k, f[3])
	we.pass(k, f[2])
	if p := we.post(k, f[2]); p["pinned"] != false || p["text"] != "unpinned meanwhile" {
		t.Fatalf("unpinned meanwhile: %v", p)
	}
	feed(3, 1, 0, 2)
	// Taken down and back it is where it was.
	we.change(f[3], 0)
	feed(1, 0, 2)
	we.change(f[3], 3)
	feed(3, 1, 0, 2)

	// A post can be pinned in any status, keeps that with every save, and is on top once it is online.
	post, tokens := we.kolPost(k, "new", "", 1, 1)
	if post["pinned"] != false {
		t.Fatalf("a new post is pinned: %v", post)
	}
	f = append(f, post["id"].(string))
	if p := we.pin(k, f[4], true); p["pinned"] != true || p["status"] != 1.0 {
		t.Fatalf("pinned while uploading: %v", p)
	}
	feed(3, 1, 0, 2)
	we.uploadAll(tokens, png, "")
	we.edit(k, f[4], "saved again", 1, 1, 0)
	we.pass(k, f[4])
	feed(4, 3, 1, 0, 2)
}

// Several images of a draft finishing together complete it once; two reviewers who pass it together replace the post once;
// and the folder has exactly one post, a published one, all the while.
func TestRule_EditSwapOnce(t *testing.T) {
	we := newWorkerEnv(t)
	we.statusLog()
	_, png := samples(t)
	k := we.newKol()
	f := we.livePost(k, 1, 2)
	_, tokens := we.edit(k, f, "", 1, 6, 0)
	draft := we.draftOf(f)
	var stored sync.WaitGroup
	stored.Add(len(tokens))
	we.static.OnPut = func(key string) {
		if strings.HasSuffix(key, "-small.bin") { // each image's last file
			stored.Done()
			stored.Wait() // all five then count six images at once
		}
	}
	stop, watched := make(chan struct{}), make(chan int)
	go func() {
		n := 0
		for {
			select {
			case <-stop:
				watched <- n
				return
			default:
			}
			if live := we.rows(`folder_id = ? AND status = 5`, f); live != 1 {
				t.Errorf("%d published posts on the folder", live)
			}
			n++
		}
	}()
	var wg sync.WaitGroup
	codes := make([]int, len(tokens))
	for i, tok := range tokens {
		wg.Go(func() { codes[i] = we.upload(tok, png).Code })
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusNoContent {
			t.Fatalf("image %d = %d", i, c)
		}
	}
	if got := we.entered(draft, 4); got != 1 {
		t.Fatalf("the draft was completed %d times, want once", got)
	}
	we.send(k, f)
	body := we.verdict(f, 3, nil)
	for i := range 2 {
		s := we.newStaff("review")
		wg.Go(func() {
			codes[i], _ = we.do(call{method: "PUT", path: "/api/v1/review/queue/" + f, token: s.token, body: body})
		})
	}
	wg.Wait()
	close(stop)
	if n := <-watched; n < 10 {
		t.Fatalf("looked only %d times", n)
	}
	if codes[0]+codes[1] != http.StatusNoContent+http.StatusConflict {
		t.Fatalf("two verdicts = %v", codes[:2])
	}
	p := we.post(k, f)
	if we.postOf(f) != draft || p["status"] != 5.0 || len(p["image_urls"].([]any)) != 6 {
		t.Fatalf("after the edit: %v", p)
	}
	we.media(p)
	if n := we.text(`SELECT COUNT(*) FROM verdicts WHERE folder_id = ? AND kind = 3`, f); n != "1" {
		t.Fatalf("%s verdicts on the edit, want one", n)
	}
}

func TestRule_NewerEditWins(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	for _, f := range []string{we.livePost(k, 1, 1), we.draft(k, 1, 1)} {
		online := we.post(k, f)["list"] == "published"
		_, first := we.edit(k, f, "first", 1, 3, 0)
		old := we.post(k, f)["version"].(string)
		if w := we.upload(first[0], png); w.Code != http.StatusNoContent {
			t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
		// The first version's last image has just been stored when the second is saved.
		var second []string
		we.static.OnPut = func(string) {
			we.static.OnPut = nil
			_, second = we.edit(k, f, "second", 1, 2, 0)
		}
		expectTusErr(t, we.upload(first[1], png), http.StatusNotFound, "NOT_FOUND")
		if p := we.post(k, f); we.rows(`id = ?`, old) != 0 || p["todo"] != "media" || (p["draft"] != nil) != online {
			t.Fatalf("the first version's row is still there: %v", p)
		}
		we.waitNoFiles(we.postPrefix(old))
		expectTusErr(t, we.create(first[1], len(png)), http.StatusNotFound, "NOT_FOUND")
		if w := we.upload(second[0], png); w.Code != http.StatusNoContent {
			t.Fatalf("second version = %d %s", w.Code, w.Body)
		}
		we.edit(k, f, "third", 1, 1, 0) // nor does a complete one outlive the next
		if n := we.rows(`folder_id = ? OR edit_of = ?`, f, we.postOf(f)); n != map[bool]int{true: 2, false: 1}[online] {
			t.Fatalf("%d rows", n)
		}
	}
	// One that was turned down gives the next its reason, which stands until the next verdict.
	f := we.published(k)
	we.edit(k, f, "refused", 0, 0)
	we.send(k, f)
	we.judge(f, 0)
	for _, text := range []string{"fourth", "fifth"} {
		p, _ := we.edit(k, f, text, 0, 0)
		if d := p["draft"].(map[string]any); d["reason"] != "画质差" || d["status"] != 4.0 || we.rows(`edit_of = ?`, we.postOf(f)) != 1 {
			t.Fatalf("the KOL sees %v", p)
		}
	}
	we.pass(k, f)
	if p := we.post(k, f); p["text"] != "fifth" || p["draft"] != nil || p["reason"] != nil {
		t.Fatalf("after the last one: %v", p)
	}
}

// Concurrency rules 2, 4 and 6: saves by users, new versions, submissions, the four transactions of a review, pins, hides,
// deletes of posts and videos and a KOL being stopped run into each other on a few folders, and none is a deadlock's
// victim. Posts that nobody touches lie before, between and after these folders, for the two accepted exceptions (known
// concessions): the folder with the lowest id of all, and new posts made right beside a folder that is changing.
func TestRule_SaveDuringSwap(t *testing.T) {
	e := newEnv(t)
	k, boss := e.newKol(), e.newStaff("admin")
	token := e.text(`SELECT token_hash FROM kols WHERE id = ?`, k.id)
	e.published(k)
	const folders = 4
	var f [folders]string
	for i := range f {
		f[i] = e.livePost(k, 1, 3)
		e.addVideo(f[i], "v", 5)
		e.published(k)
	}
	idOf := func(query string, args ...any) (id string) {
		testDB.QueryRow(query, args...).Scan(&id)
		return id
	}
	var mu sync.Mutex
	count := map[string]int{}
	run := func(name string, c call, ok ...int) {
		st, out := e.do(c)
		mu.Lock()
		defer mu.Unlock()
		if !slices.Contains(ok, st) {
			t.Errorf("%s = %d %v", name, st, out)
		}
		if st < 300 {
			count[name]++
		}
	}
	// The KOL is logged out while stopped.
	byKol := func(name string, c call, ok ...int) {
		c.path, c.token = "/api/v1/kol"+c.path, k.token
		run(name, c, append(ok, 401, 429)...)
	}
	var users []account
	var reviewers []staffAccount
	for range 4 {
		users = append(users, e.createUser())
		reviewers = append(reviewers, e.newStaff("review"))
	}
	// crowd goes on for the time d, and on a slow machine until each of these has gone through once.
	crowd := func(d time.Duration, names string, do func(w int, r *rand.Rand)) {
		start := time.Now()
		missing := func() (out []string) {
			mu.Lock()
			defer mu.Unlock()
			for _, name := range strings.Split(names, ",") {
				if count[name] == 0 {
					out = append(out, name)
				}
			}
			return out
		}
		var wg sync.WaitGroup
		for w := range 16 {
			wg.Go(func() {
				for r := rand.New(rand.NewPCG(1, uint64(w))); !t.Failed() && time.Since(start) < time.Minute && (time.Since(start) < d || missing() != nil); {
					do(w, r)
				}
			})
		}
		wg.Wait()
		if m := missing(); m != nil {
			t.Errorf("no %q went through: %v", m, count)
		}
	}
	version := func(folder string) string {
		return idOf(`SELECT COALESCE(MAX(d.id), MAX(p.id)) FROM posts p LEFT JOIN posts d ON d.edit_of = p.id WHERE p.folder_id = ?`, folder)
	}
	edit := func(name, folder, text string, mediaType int, keep []any) {
		byKol(name, call{method: "PUT", path: "/posts/" + folder, body: map[string]any{"from": version(folder), "text": text, "media_type": mediaType, "keep": keep}},
			200, 409)
	}
	send := func(folder string) {
		byKol("send", call{method: "PUT", path: "/posts/" + folder + "/sent", body: map[string]any{"sent": true, "from": version(folder)}}, 200, 409)
	}

	// Every new version throws the last one's row away and inserts one with the same edit_of: with a UNIQUE index on edit_of
	// this often deadlocks. All of them keep the first two images, so there always are files to copy.
	whole, unfinished := keep(2, 0, 1), keep(3, 0, 1)
	crowd(3*time.Second, "edit,whole edit", func(_ int, r *rand.Rand) {
		folder := f[r.IntN(folders)]
		if r.IntN(2) == 0 {
			edit("edit", folder, "e", 1, unfinished)
		} else {
			edit("whole edit", folder, "s", 1, whole)
		}
	})
	clear(count)

	crowd(6*time.Second, "save,unsave,stop,edit,whole edit,send,cancel,drop,pin,hide,new,delete,add video,delete video,judge,change,again,video", func(w int, r *rand.Rand) {
		folder := f[r.IntN(folders)]
		switch {
		case w == 0:
			for _, stopped := range []bool{true, false} {
				run("stop", call{method: "PUT", path: "/api/v1/admin/kols/" + k.id + "/stopped", token: boss.token,
					body: map[string]bool{"stopped": stopped, "hide_posts": stopped}}, 204)
			}
			testDB.Exec(`UPDATE kols SET token_hash = ? WHERE id = ?`, token, k.id)
			time.Sleep(100 * time.Millisecond) // each stop changes what the reviewers see
			return
		case w == 1: // a post that never comes online, in a folder of its own
			out := e.raw(call{method: "POST", path: "/api/v1/kol/posts", token: k.token, body: map[string]any{"folder_name": "new", "text": "t", "media_type": 0, "media_count": 0}})
			var made struct{ Post struct{ ID string } }
			if json.Unmarshal(out.Body.Bytes(), &made); out.Code == http.StatusCreated {
				mu.Lock()
				count["new"]++
				mu.Unlock()
				id := made.Post.ID
				testDB.Exec(`INSERT INTO videos (folder_id, title, status, size_bytes, duration_sec, created_at) VALUES (?, 'v', 5, 1, 60, ?)`, id, e.now)
				edit("save the new one", id, "e", 0, []any{})
				send(id)
				byKol("take the new one back", call{method: "PUT", path: "/posts/" + id + "/sent", body: map[string]any{"sent": false}}, 200, 409)
				byKol("delete", call{method: "DELETE", path: "/posts/" + id}, 204, 409)
			}
			time.Sleep(20 * time.Millisecond)
			return
		case w < 5: // a save finds the post published or hidden, or taken down
			u := users[r.IntN(len(users))]
			run("save", call{method: "POST", path: "/api/v1/saves", token: u.token, body: map[string]string{"folder_id": folder}}, 204, 409)
			run("unsave", call{method: "DELETE", path: "/api/v1/saves/" + folder, token: u.token}, 204)
			return
		case w < 10:
			s := reviewers[r.IntN(len(reviewers))]
			desk := func(name, method, path string, body any) {
				run(name, call{method: method, path: "/api/v1/review" + path, token: s.token, body: body}, 204, 404, 409)
			}
			version := func() any {
				_, item := e.do(call{method: "GET", path: "/api/v1/review/folders/" + folder, token: s.token})
				return item["version"]
			}
			body := map[string]any{"version": version(), "grade": []int{0, 3}[r.IntN(2)], "reason": "x"}
			switch r.IntN(6) {
			case 0, 1, 2, 3:
				desk("judge", "PUT", "/queue/"+folder, body)
				if body["grade"] == 0 { // and changes their mind
					desk("again", "POST", "/folders/"+folder+"/again", map[string]any{"version": version()})
				}
			case 4:
				desk("change", "PUT", "/folders/"+folder+"/verdict", body)
			case 5:
				video := idOf(`SELECT COALESCE(MAX(id), 0) FROM videos WHERE folder_id = ? AND status IN (3, 6)`, folder)
				desk("video", "PUT", "/videos/"+video+"/verdict", map[string]any{"reason": []any{nil, "x"}[r.IntN(2)]})
			}
			return
		}
		switch r.IntN(10) {
		case 0, 1, 2: // complete within the request
			edit("whole edit", folder, "s", 1, whole)
			send(folder)
		case 3:
			send(folder)
		case 4:
			byKol("cancel", call{method: "PUT", path: "/posts/" + folder + "/sent", body: map[string]any{"sent": false}}, 200, 409)
		case 5:
			edit("edit", folder, "e", 1, unfinished)
			byKol("drop", call{method: "DELETE", path: "/posts/" + folder + "/draft"}, 200, 409)
		case 6:
			byKol("pin", call{method: "PUT", path: "/posts/" + folder + "/pinned", body: map[string]any{"pinned": r.IntN(2) == 0}}, 200)
		case 7:
			byKol("hide", call{method: "PUT", path: "/posts/" + folder + "/hidden", body: map[string]any{"hidden": r.IntN(2) == 0}}, 200, 409)
		case 8:
			video := idOf(`SELECT COALESCE(MIN(id), 0) FROM videos WHERE folder_id = ?`, folder)
			byKol("delete video", call{method: "DELETE", path: "/videos/" + video}, 204, 404, 409)
		case 9:
			byKol("add video", call{method: "POST", path: "/folders/" + folder + "/videos", body: map[string]any{"title": "v", "size_bytes": 1}}, 201, 409)
			testDB.Exec(`UPDATE videos SET status = 5, duration_sec = 60 WHERE folder_id = ? AND status = 1`, folder)
		}
	})
	for _, folder := range f {
		if n := e.rows(`folder_id = ?`, folder); n != 1 {
			t.Errorf("%d posts on one folder", n)
		}
	}
	if n := e.rows(`kol_id = ? AND folder_id IS NULL AND (edit_of IS NULL OR edit_of NOT IN (SELECT id FROM (SELECT id FROM posts WHERE folder_id IS NOT NULL) p))`, k.id); n != 0 {
		t.Errorf("%d rows that belong to no post", n)
	}
	if n := e.rows(`kol_id = ? AND (published_at IS NOT NULL) != (status IN (5, 6, 8))`, k.id); n != 0 {
		t.Errorf("%d posts whose publish time and status disagree", n)
	}
	var wrong int
	if testDB.QueryRow(`SELECT COUNT(*) FROM (SELECT edit_of FROM posts WHERE kol_id = ? AND edit_of IS NOT NULL GROUP BY edit_of HAVING COUNT(*) > 1) d`, k.id).Scan(&wrong); wrong != 0 {
		t.Errorf("%d posts with two drafts", wrong)
	}
	// Nobody who has saved a folder loses it while its post is online.
	if testDB.QueryRow(`SELECT COUNT(*) FROM videos v JOIN posts p ON p.folder_id = v.folder_id WHERE p.kol_id = ? AND p.status IN (5, 6, 8) AND v.status = 5 AND v.ready_at IS NOT NULL`, k.id).Scan(&wrong); wrong != 0 {
		t.Errorf("%d videos that read as taken down in a folder that is online", wrong)
	}
}

func TestRule_EditNeverOverwrites(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.livePost(k, 1, 3)
	first := we.postOf(f)
	seen := map[string]bool{}
	look := func(p map[string]any) {
		t.Helper()
		for _, u := range p["image_urls"].([]any) {
			if seen[u.(string)] {
				t.Fatalf("%s was used by an earlier version", u)
			}
			seen[u.(string)] = true
		}
		we.media(p)
	}
	look(we.post(k, f))
	for _, c := range []struct {
		count int
		keep  []int
	}{{2, []int{1, 2}}, {3, []int{0, 1}}, {3, []int{0, 1, 2}}, {2, []int{0, 2}}, {1, []int{0}}} {
		_, tokens := we.edit(k, f, "", 1, c.count, c.keep...)
		we.uploadAll(tokens, png, "")
		look(we.post(k, f)["draft"].(map[string]any))
		we.pass(k, f)
	}
	// Image 1 of the first version came through five copies.
	if got := we.media(we.post(k, f)); got != first+":1" {
		t.Fatalf("kept image = %q, want %q", got, first+":1")
	}
	we.waitNoFiles(we.postPrefix(first))
}

// A verdict that committed although its answer was lost stands: the new version is out, with all its files.
func TestRule_LostSwapAnswer(t *testing.T) {
	e := newEnv(t)
	db := newFaultDB(t)
	e.serve(db.DB)
	k := e.newKol()
	f := e.livePost(k, 1, 3)
	before := e.post(k, f)
	e.edit(k, f, "", 1, 2, 0, 1)
	draft := e.draftOf(f)
	e.send(k, f)
	body := e.verdict(f, 3, nil)

	// It fails after the new version has taken the old one's place: neither that nor anything else has happened.
	records := e.verdictRows(f) + e.text(`SELECT COUNT(*) FROM logs`)
	db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool { return strings.HasPrefix(q, "INSERT INTO verdicts") }, false))
	st, out := e.do(call{method: "PUT", path: "/api/v1/review/queue/" + f, token: e.reviewer.token, body: body})
	expectErr(t, st, out, http.StatusInternalServerError, "INTERNAL")
	db.setFault(nil)
	time.Sleep(50 * time.Millisecond) // a wrong clean-up runs in the background
	e.expectUntouched(k, f, before, 4.0)
	if e.queue(k) != f+":edit" {
		t.Fatalf("queue %q", e.queue(k))
	}
	if after := e.verdictRows(f) + e.text(`SELECT COUNT(*) FROM logs`); after != records || len(e.static.Keys(e.postPrefix(draft))) != 4 {
		t.Fatalf("records %s, before %s; %d files of the draft", after, records, len(e.static.Keys(e.postPrefix(draft))))
	}

	db.setFault(failOnce(commit, true))
	st, out = e.do(call{method: "PUT", path: "/api/v1/review/queue/" + f, token: e.reviewer.token, body: body})
	expectErr(t, st, out, http.StatusInternalServerError, "INTERNAL")
	db.setFault(nil)
	time.Sleep(50 * time.Millisecond) // a wrong clean-up runs in the background
	p := e.post(k, f)
	if e.postOf(f) != draft || p["status"] != 5.0 || p["draft"] != nil || len(e.static.Keys(e.postPrefix(draft))) != 4 {
		t.Fatalf("post %v with %d files, want %s with 4", p, len(e.static.Keys(e.postPrefix(draft))), draft)
	}
	e.media(p)
	// Sent again, as the desk does, it finds nothing left to judge.
	st, out = e.do(call{method: "PUT", path: "/api/v1/review/queue/" + f, token: e.reviewer.token, body: body})
	expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
}

func TestRule_SweepKeepsEditMedia(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	old := we.now.Add(-48 * time.Hour)
	var kept, gone []string
	seed := func(id, name string, keep bool) {
		key := we.postPrefix(id) + name
		we.static.Seed(key, []byte("x"), old)
		if keep {
			kept = append(kept, key)
		} else {
			gone = append(gone, key)
		}
	}
	for st := 1; st <= 8; st++ { // a failed one too: its KOL may keep the files that did arrive
		_, f := we.folderWithPost(st)
		seed(we.postOf(f), "img/0-large.bin", true)
	}
	for _, st := range []int{1, 2, 3, 4, 7} {
		f := we.published(k)
		we.edit(k, f, "", 1, 2)
		we.exec(`UPDATE posts SET status = ? WHERE id = ?`, st, we.draftOf(f))
		seed(we.draftOf(f), "img/0-large.bin", true)
	}
	f := we.livePost(k, 1, 2)
	replaced := we.postOf(f)
	we.edit(k, f, "", 1, 1, 0)
	we.pass(k, f)
	we.waitNoFiles(we.postPrefix(replaced))
	seed(replaced, "img/0-large.bin", false) // as if that delete had failed
	seed(we.postOf(f), "img/0-large.bin", true)
	seed(we.postOf(f), "img/0-small.bin", true)
	// A row left when the API was killed while it was saving; young files may belong to a save that is still running.
	lost := fmt.Sprint(we.exec(`INSERT INTO posts (kol_id, text, media_type, media_count, media_sizes, status, created_at) VALUES (?, '', 1, 1, '[null]', 1, ?)`, k.id, old))
	seed(lost, "img/0-large.bin", false)
	running := fmt.Sprint(we.exec(`INSERT INTO posts (kol_id, text, media_type, media_count, media_sizes, status, created_at) VALUES (?, '', 1, 1, '[null]', 1, ?)`, k.id, we.now))
	young := we.postPrefix(running) + "img/0-large.bin"
	we.static.Seed(young, []byte("x"), we.now)
	kept = append(kept, young)

	we.w.Cleanup(context.Background())
	slices.Sort(kept)
	if got := we.static.Keys("posts/"); strings.Join(got, " ") != strings.Join(kept, " ") {
		t.Fatalf("after the sweep: %v\nwant %v\nwithout %v", got, kept, gone)
	}
}

// Neither a draft nor a version still being saved is a post: they are in no list.
func TestRule_EditRowInvisible(t *testing.T) {
	e := newEnv(t)
	k, boss := e.newKol(), e.newStaff("admin")
	f := e.livePost(k, 1, 1)
	e.edit(k, f, "draft", 1, 2, 0)
	draft := e.draftOf(f)
	e.exec(`INSERT INTO posts (kol_id, text, media_type, media_count, media_sizes, status, created_at) VALUES (?, 'lost', 0, 0, '[]', 4, ?)`, k.id, e.now)
	for _, st := range []int{1, 2, 3, 4, 7} {
		e.exec(`UPDATE posts SET status = ? WHERE id = ?`, st, draft)
		counts := e.kolDo(k, "GET", "/posts/counts", nil, http.StatusOK)
		for _, list := range []string{"draft", "waiting", "rejected", "published", "hidden"} {
			want := map[bool]string{true: f}[list == "published"]
			if got := ids(e.list(k.token, "/api/v1/kol/posts?list="+list), "id"); got != want || counts[list] != float64(len(want)/max(len(f), 1)) {
				t.Fatalf("status %d: %s lists %q, counts %v", st, list, got, counts)
			}
		}
		if got := e.feedIDs("?kol_id=" + k.id); got != f {
			t.Fatalf("status %d: feed %s", st, got)
		}
		if out := e.staffDo("admin", boss, "GET", "/kols/"+k.id, nil, http.StatusOK); out["posts"] != 1.0 {
			t.Fatalf("status %d: the admins see %v", st, out)
		}
	}
}

// A KOL's feed in pages of any size is the feed in one: every post once, in the same order.
func TestRule_PinnedFeedPaging(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	var posts []string
	for i := range 7 {
		if i%2 == 0 {
			e.now = e.now.Add(time.Minute) // some posts share their publish time
		}
		posts = append(posts, e.published(k))
	}
	pinned := 0
	check := func() {
		t.Helper()
		whole := e.feedIDs("?kol_id=" + k.id + "&limit=100")
		for limit := 1; limit <= 8; limit++ {
			var got []string
			cursor := ""
			for {
				_, out := e.do(call{host: findHost, method: "GET", path: fmt.Sprintf("/api/v1/feed?kol_id=%s&limit=%d%s", k.id, limit, cursor)})
				items := out["items"].([]any)
				if len(items) > limit {
					t.Fatalf("%d posts on a page of %d", len(items), limit)
				}
				for _, it := range items {
					got = append(got, it.(map[string]any)["folder"].(map[string]any)["id"].(string))
				}
				if out["next_cursor"] == nil {
					break
				}
				cursor = "&cursor=" + out["next_cursor"].(string)
			}
			if strings.Join(got, ",") != whole {
				t.Fatalf("%d pinned, limit %d: %v, want %s", pinned, limit, got, whole)
			}
		}
	}
	check()
	for _, n := range []int{5, 0, 3, 6, 2} {
		e.pin(k, posts[n], true)
		pinned++
		check()
	}
	e.hide(k, posts[3], true)
	check()
	if got, want := e.feedIDs("?kol_id="+k.id), strings.Join([]string{posts[2], posts[6], posts[0], posts[5], posts[4], posts[1]}, ","); got != want {
		t.Fatalf("feed %s, want %s", got, want)
	}
	// The two feeds' cursors are not interchangeable, and a KOL's needs a number first.
	_, all := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?limit=1"})
	_, one := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?limit=1&kol_id=" + k.id})
	for _, q := range []string{"?kol_id=" + k.id + "&cursor=" + all["next_cursor"].(string), "?cursor=" + one["next_cursor"].(string),
		"?kol_id=" + k.id + "&cursor=eHwxfDE"} { // x|1|1
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed" + q})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
}
