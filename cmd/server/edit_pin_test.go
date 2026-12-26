package main

import (
	"context"
	"database/sql/driver"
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

// Contract v1.8: editing and pinning posts.

// livePost makes a published post whose media are seeded, each file's content being "<post id>:<n>", that of a
// small image the same and "s", and its size (100+n)x10.
func (e *env) livePost(k kolAccount, folderID string, mediaType, count int) string {
	e.t.Helper()
	text := ""
	if mediaType == 0 {
		text = "text"
	}
	p, _ := e.kolPost(k, folderID, text, mediaType, count)
	id := p["id"].(string)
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
		e.exec(`UPDATE posts SET media_sizes = JSON_SET(media_sizes, ?, JSON_OBJECT('width', ?, 'height', 10)) WHERE id = ?`,
			fmt.Sprintf("$[%d]", n), 100+n, id)
	}
	if mediaType == 2 {
		picture(media.PostPosterObject(prefix), "poster")
	}
	e.exec(`UPDATE posts SET status = 5, published_at = ? WHERE id = ?`, e.now, id)
	return id
}

func (e *env) tryEdit(k kolAccount, id, text string, mediaType, count int, keep any) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + id, token: k.token,
		body: map[string]any{"text": text, "media_type": mediaType, "media_count": count, "keep": keep}})
}

// edit must succeed; it returns the post and the upload tokens of the files still missing.
func (e *env) edit(k kolAccount, id, text string, mediaType, count int, keep ...int) (map[string]any, []string) {
	e.t.Helper()
	if keep == nil {
		keep = []int{}
	}
	st, out := e.tryEdit(k, id, text, mediaType, count, keep)
	if st != http.StatusOK {
		e.t.Fatalf("edit = %d %v", st, out)
	}
	tokens := []string{}
	for _, u := range out["uploads"].([]any) {
		tokens = append(tokens, u.(map[string]any)["token"].(string))
	}
	return out["post"].(map[string]any), tokens
}

func (e *env) pin(k kolAccount, id string, pinned bool) map[string]any {
	e.t.Helper()
	e.now = e.now.Add(time.Millisecond)
	return e.kolDo(k, "PUT", "/posts/"+id+"/pinned", map[string]bool{"pinned": pinned}, http.StatusOK)
}

// kolPostByFolder is the back office's view of a folder's post.
func (e *env) kolPostByFolder(k kolAccount, folderID string) map[string]any {
	e.t.Helper()
	for _, it := range e.kolDo(k, "GET", "/posts?limit=100", nil, http.StatusOK)["items"].([]any) {
		if p := it.(map[string]any); p["folder"].(map[string]any)["id"] == folderID {
			return p
		}
	}
	return nil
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

// editRow is the id of a post's edit row, "" when there is none.
func (e *env) editRow(postID string) string {
	e.t.Helper()
	var id string
	if err := testDB.QueryRow(`SELECT COALESCE(MAX(id), '') FROM posts WHERE edit_of = ?`, postID).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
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

// expectUntouched checks that the folder still shows this version of its post, whole.
func (e *env) expectUntouched(k kolAccount, folderID string, before map[string]any, editStatus any) {
	e.t.Helper()
	p := e.kolPostByFolder(k, folderID)
	if fmt.Sprint(p["edit_status"]) != fmt.Sprint(editStatus) {
		e.t.Fatalf("edit_status = %v, want %v", p["edit_status"], editStatus)
	}
	want := map[string]any{}
	for key, v := range before {
		want[key] = v
	}
	want["edit_status"] = p["edit_status"]
	if fmt.Sprint(p) != fmt.Sprint(want) {
		e.t.Fatalf("post = %v, want %v", p, want)
	}
	e.media(p)
}

func TestAC42_EditKeepingMediaIsInPlace(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	id := e.livePost(k, f, 1, 2)
	before := e.media(e.kolPostByFolder(k, f))

	e.now = e.now.Add(time.Hour)
	p, tokens := e.edit(k, id, " new text ", 1, 2, 0, 1)
	if p["id"] != id || p["status"] != 5.0 || p["text"] != "new text" || p["published_at"] != rfc(e.now) ||
		p["edit_status"] != nil || len(tokens) != 0 || e.media(p) != before {
		t.Fatalf("edited = %v, %d uploads", p, len(tokens))
	}
	// Nothing changed at all is still a republication, and it ends an edit begun before.
	_, tokens = e.edit(k, id, "never finished", 1, 3, 0, 1)
	abandoned := e.editRow(id)
	if len(tokens) != 1 || abandoned == "" {
		t.Fatalf("%d uploads, edit row %q", len(tokens), abandoned)
	}
	e.now = e.now.Add(time.Hour)
	p, _ = e.edit(k, id, "new text", 1, 2, 0, 1)
	if p["id"] != id || p["published_at"] != rfc(e.now) || p["edit_status"] != nil || e.editRow(id) != "" {
		t.Fatalf("republished = %v", p)
	}
	e.waitNoFiles(e.postPrefix(abandoned))
	// A hidden post is shown again; a video and a text stay in place too.
	e.kolDo(k, "PUT", "/posts/"+id+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
	e.now = e.now.Add(time.Hour)
	if p, _ = e.edit(k, id, "", 1, 2, 0, 1); p["status"] != 5.0 || p["text"] != "" || p["published_at"] != rfc(e.now) || e.feedIDs("?kol_id="+k.id) != id {
		t.Fatalf("edited while hidden = %v", p)
	}
	video := e.livePost(k, e.kolFolder(k, "v"), 2, 1)
	if p, tokens = e.edit(k, video, "v2", 2, 1, 0); p["id"] != video || len(tokens) != 0 || e.media(p) != video+":0 poster" || sizesOf(p) != "100x10" {
		t.Fatalf("video post = %v", p)
	}
	text := e.livePost(k, e.kolFolder(k, "t"), 0, 0)
	if p, tokens = e.edit(k, text, "t2", 0, 0); p["id"] != text || len(tokens) != 0 || p["text"] != "t2" {
		t.Fatalf("text post = %v", p)
	}
}

func TestRule_EditValidation(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	images := e.livePost(k, e.kolFolder(k, "i"), 1, 3)
	video := e.livePost(k, e.kolFolder(k, "v"), 2, 1)
	text := e.livePost(k, e.kolFolder(k, "t"), 0, 0)
	for _, c := range []struct {
		id         string
		text       string
		typ, count int
		keep       any
		field      string
	}{
		{images, "", 1, 3, nil, "keep"},
		{images, "", 1, 3, []int{1, 0}, "keep"},
		{images, "", 1, 3, []int{1, 1}, "keep"},
		{images, "", 1, 3, []int{-1}, "keep"},
		{images, "", 1, 9, []int{0, 3}, "keep"},
		{images, "", 1, 2, []int{0, 1, 2}, "keep"},
		{images, "", 2, 1, []int{0}, "keep"},
		{video, "", 1, 2, []int{0}, "keep"},
		{video, "", 2, 1, []int{1}, "keep"},
		{text, "", 1, 1, []int{0}, "keep"},
		{images, "", 1, 0, []int{}, "media_count"},
		{images, "", 1, 10, []int{0, 1, 2}, "media_count"},
		{images, "", 3, 1, []int{}, "media_type"},
		{images, " ", 0, 0, []int{}, "text"},
		{images, strings.Repeat("字", 2001), 1, 3, []int{0, 1, 2}, "text"},
		{images, "", 1, 3, "0", "body"},
	} {
		st, out := e.tryEdit(k, c.id, c.text, c.typ, c.count, c.keep)
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if f := out["error"].(map[string]any)["field"]; f != c.field {
			t.Fatalf("%+v: field %v", c, f)
		}
	}
	// 2000 characters escaped to 24KB still fit.
	if st, out := e.tryEdit(k, text, strings.Repeat("\U0001F600", 2000), 0, 0, []int{}); st != http.StatusOK {
		t.Fatalf("2000 characters = %d %v", st, out)
	}
	// Only published and hidden posts can be edited, in place or not.
	uploading, _ := e.kolPost(k, e.kolFolder(k, "u"), "", 1, 1)
	for _, st := range []int{1, 2, 3} {
		e.exec(`UPDATE posts SET status = ? WHERE id = ?`, st, uploading["id"])
		for _, keep := range [][]int{{0}, {}} {
			st, out := e.tryEdit(k, uploading["id"].(string), "", 1, 1, keep)
			expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
		}
	}
	st, out := e.tryEdit(other, images, "", 1, 3, []int{0, 1, 2})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	st, out = e.tryEdit(k, "x", "", 1, 3, []int{0, 1, 2})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	if n := e.rows(`edit_of IN (?, ?, ?)`, images, video, uploading["id"]); n != 0 {
		t.Fatalf("%d edit rows left by refused edits", n)
	}
}

// AC43: readers see and save the whole old version until the new one takes its place in one step.
func TestAC43_ReadersSeeOldVersionUntilSwap(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 1, 2)
	before := we.kolPostByFolder(k, f)
	same := func(editStatus int) {
		t.Helper()
		we.expectUntouched(k, f, before, editStatus)
		if got := we.feedIDs("?kol_id=" + k.id); got != id {
			t.Fatalf("feed = %s, want %s", got, id)
		}
		if st, out := we.save(we.createUser().token, f); st != http.StatusNoContent {
			t.Fatalf("save during the edit = %d %v", st, out)
		}
	}
	swapped := func(p map[string]any, text string) string {
		t.Helper()
		if p["id"] == id || p["status"] != 5.0 || p["edit_status"] != nil || p["text"] != text || p["published_at"] != rfc(we.now) {
			t.Fatalf("after the edit: %v", p)
		}
		if we.rows(`folder_id = ?`, f) != 1 || we.rows(`id = ? OR edit_of = ?`, id, id) != 0 {
			t.Fatal("the old version is still there")
		}
		we.waitNoFiles(we.postPrefix(id))
		return p["id"].(string)
	}

	we.now = we.now.Add(time.Hour)
	p, tokens := we.edit(k, id, "images", 1, 3, 1)
	if len(tokens) != 2 || p["id"] != id {
		t.Fatalf("edit = %v, %d uploads", p, len(tokens))
	}
	same(1)
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("image = %d %s", w.Code, w.Body)
	}
	same(1)
	we.now = we.now.Add(time.Minute)
	if w := we.upload(tokens[1], png); w.Code != http.StatusNoContent {
		t.Fatalf("last image = %d %s", w.Code, w.Body)
	}
	p = we.kolPostByFolder(k, f)
	if m := strings.Fields(we.media(p)); len(p["image_urls"].([]any)) != 3 || m[0] != id+":1" {
		t.Fatalf("the kept image is not first: %v", p)
	}
	id = swapped(p, "images")

	before = we.kolPostByFolder(k, f)
	we.now = we.now.Add(time.Hour)
	_, tokens = we.edit(k, id, "video", 2, 1)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("video = %d %s", w.Code, w.Body)
	}
	same(2)
	we.now = we.now.Add(time.Minute)
	we.w.ProcessPost(context.Background(), we.parseUint(we.editRow(id)))
	p = we.kolPostByFolder(k, f)
	we.media(p)
	swapped(p, "video")
	we.expectLocalEmpty("tus", "originals", "work", "starts")
}

func TestAC44_EveryMediaChange(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	for _, c := range []struct {
		name       string
		typ, count int // before
		newTyp, n  int // after
		keep       []int
		want       string // contents after, "%" for the post's old id, "new" for an uploaded file
		sizes      string
	}{
		{"drop one image", 1, 3, 1, 2, []int{0, 2}, "%:0 %:2", "100x10 102x10"},
		{"drop and add", 1, 3, 1, 3, []int{1}, "%:1 new new", "101x10 64x48 64x48"},
		{"add", 1, 1, 1, 2, []int{0}, "%:0 new", "100x10 64x48"},
		{"replace all", 1, 2, 1, 1, nil, "new", "64x48"},
		{"another video", 2, 1, 2, 1, nil, "new", "320x240"},
		{"images to text", 1, 2, 0, 0, nil, "", ""},
		{"video to images", 2, 1, 1, 2, nil, "new new", "64x48 64x48"},
		{"text to video", 0, 0, 2, 1, nil, "new", "320x240"},
	} {
		f := we.kolFolder(k, c.name)
		id := we.livePost(k, f, c.typ, c.count)
		we.kolDo(k, "PUT", "/posts/"+id+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
		we.now = we.now.Add(time.Hour)
		p, tokens := we.edit(k, id, c.name, c.newTyp, c.n, c.keep...)
		for _, tok := range tokens {
			data := png
			if c.newTyp == 2 {
				data = mp4
			}
			if w := we.upload(tok, data); w.Code != http.StatusNoContent {
				t.Fatalf("%s: upload = %d %s", c.name, w.Code, w.Body)
			}
		}
		if c.newTyp == 2 {
			we.w.ProcessPost(context.Background(), we.parseUint(we.editRow(id)))
		}
		if len(tokens) > 0 {
			p = we.kolPostByFolder(k, f)
		}
		if p["id"] == id || p["status"] != 5.0 || p["media_type"] != float64(c.newTyp) || p["text"] != c.name || p["folder"].(map[string]any)["id"] != f {
			t.Fatalf("%s: %v", c.name, p)
		}
		// Hidden before, it is published again, now, and is the first of the feed.
		if p["published_at"] != rfc(we.now) || !strings.HasPrefix(we.feedIDs("?kol_id="+k.id)+",", p["id"].(string)+",") {
			t.Fatalf("%s: published at %v, not first at %v", c.name, p["published_at"], rfc(we.now))
		}
		got := strings.Split(we.media(p), " ")
		want := strings.Split(c.want, " ")
		if c.want == "" {
			got, want = nil, nil
			if len(we.static.Keys(we.postPrefix(p["id"].(string)))) != 0 {
				t.Fatalf("%s: a text post has files", c.name)
			}
		}
		// Uploaded files are binary and may hold spaces, so only the seeded ones are compared by content.
		for i, w := range want {
			if w != "new" && got[i] != strings.ReplaceAll(w, "%", id) {
				t.Fatalf("%s: media %d = %q, want %q", c.name, i, got[i], w)
			}
		}
		if got := sizesOf(p); got != c.sizes {
			t.Fatalf("%s: sizes %q, want %q", c.name, got, c.sizes)
		}
		if n := len(p["image_urls"].([]any)); c.newTyp == 1 && n != c.n || c.newTyp != 1 && n != 0 {
			t.Fatalf("%s: %d images", c.name, n)
		}
		we.waitNoFiles(we.postPrefix(id))
	}
}

// AC45: an edit that fails, or is never finished, leaves the post as it was and says so.
func TestAC45_FailedEditLeavesPost(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, _ := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 1, 2)
	before := we.kolPostByFolder(k, f)

	_, tokens := we.edit(k, id, "bad image", 1, 3, 0, 1)
	failed := we.editRow(id)
	expectTusErr(t, we.upload(tokens[0], []byte("not an image at all")), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	we.expectUntouched(k, f, before, 3)
	we.waitNoFiles(we.postPrefix(failed)) // the copies too

	_, tokens = we.edit(k, id, "bad video", 2, 1)
	if we.rows(`id = ?`, failed) != 0 {
		t.Fatal("the failed edit outlived the next one")
	}
	we.expectUntouched(k, f, before, 1)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("video = %d %s", w.Code, w.Body)
	}
	failed = we.editRow(id)
	os.Remove(filepath.Join(we.w.Dir, "originals", "p"+failed))
	we.w.ProcessPost(context.Background(), we.parseUint(failed))
	we.expectUntouched(k, f, before, 3)

	we.edit(k, id, "never uploaded", 1, 3, 0, 1)
	we.now = we.now.Add(24*time.Hour + time.Second)
	we.w.Cleanup(context.Background())
	we.expectUntouched(k, f, before, 3)
	we.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
	if n := we.rows(`kol_id = ?`, k.id); n != 0 {
		t.Fatalf("%d rows left after the delete", n)
	}
}

// A copy or a replacement that fails inside the request undoes the edit.
func TestRule_EditFailsInRequest(t *testing.T) {
	e := newEnv(t)
	db := newFaultDB(t)
	e.serve(db.DB)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	id := e.livePost(k, f, 1, 3)
	before := e.kolPostByFolder(k, f)
	fails := func(count int, keep []int) {
		t.Helper()
		st, out := e.tryEdit(k, id, "x", 1, count, keep)
		expectErr(t, st, out, http.StatusInternalServerError, "INTERNAL")
		db.setFault(nil)
		e.expectUntouched(k, f, before, nil)
		if n := e.rows(`kol_id = ?`, k.id); n != 1 {
			t.Fatalf("%d rows, want the post only", n)
		}
		for range 200 {
			if len(e.static.Keys("posts/")) == 6 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("objects left: %v", e.static.Keys("posts/"))
	}
	e.static.PutErr = func(key string) error {
		if strings.HasSuffix(key, "/1-small.bin") {
			return errors.New("cos: request timed out")
		}
		return nil
	}
	fails(3, []int{0, 2}) // with an upload to come
	fails(2, []int{0, 2}) // without
	e.static.PutErr = nil
	db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool {
		return strings.HasPrefix(q, "DELETE FROM posts WHERE id = ?")
	}, false))
	fails(2, []int{0, 2})
	// The read of the post for the answer, whose upload tokens the KOL then never gets.
	inserted := false
	db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool {
		inserted = inserted || strings.HasPrefix(q, "INSERT INTO posts")
		return inserted && strings.HasPrefix(q, "SELECT p.id")
	}, false))
	fails(3, []int{0, 2})

	// Another request deletes or replaces the post, and so its files, before they are copied: the edit is not
	// a failure, it has come too late.
	for name, other := range map[string]func(id string){
		"delete":  func(id string) { e.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent) },
		"replace": func(id string) { e.edit(k, id, "text only", 0, 0) },
	} {
		id := e.livePost(k, e.kolFolder(k, name), 1, 2)
		e.static.PutErr = func(string) error {
			e.static.PutErr = nil
			other(id)
			e.waitNoFiles(e.postPrefix(id))
			return nil
		}
		st, out := e.tryEdit(k, id, "late", 1, 1, []int{0})
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		if n := e.rows(`edit_of IS NOT NULL`); n != 0 {
			t.Fatalf("%s: %d edit rows left", name, n)
		}
	}
}

func TestAC46_SeveralPins(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	var id []string
	for range 5 {
		e.now = e.now.Add(time.Minute)
		id = append(id, e.livePost(k, e.kolFolder(k, "f"), 0, 0))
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
	everyone, backOffice := e.feedIDs("?limit=5"), ids(e.list(k.token, "/api/v1/kol/posts"), "id")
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
	if got := ids(e.list(k.token, "/api/v1/kol/posts"), "id"); got != backOffice {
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
	for _, c := range []call{
		{path: "/api/v1/kol/posts/" + id[2] + "/pinned", token: other.token},
		{path: "/api/v1/kol/posts/" + id[0] + "/pinned", token: other.token},
		{path: "/api/v1/kol/posts/x/pinned", token: k.token},
	} {
		for _, pinned := range []bool{true, false} {
			c.method, c.body = "PUT", map[string]bool{"pinned": pinned}
			st, out := e.do(c)
			expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		}
	}
	feed(3, 0, 1, 4, 2)
}

func TestAC47_PinSurvivesHideAndEdit(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	folders := []string{we.kolFolder(k, "a"), we.kolFolder(k, "b"), we.kolFolder(k, "c"), we.kolFolder(k, "d")}
	for _, f := range folders {
		we.now = we.now.Add(time.Minute)
		we.livePost(k, f, 1, 2)
	}
	id := func(n int) string { return we.kolPostByFolder(k, folders[n])["id"].(string) }
	feed := func(want ...int) {
		t.Helper()
		var s []string
		for _, n := range want {
			s = append(s, id(n))
		}
		if got := we.feedIDs("?kol_id=" + k.id); got != strings.Join(s, ",") {
			t.Fatalf("feed %s, want %s", got, strings.Join(s, ","))
		}
	}
	for n := range 3 {
		we.pin(k, id(n), true)
	}
	feed(2, 1, 0, 3)
	we.kolDo(k, "PUT", "/posts/"+id(1)+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
	feed(2, 0, 3)
	we.kolDo(k, "PUT", "/posts/"+id(1)+"/hidden", map[string]bool{"hidden": false}, http.StatusOK)
	feed(2, 1, 0, 3)

	we.now = we.now.Add(time.Hour)
	we.edit(k, id(0), "text only", 1, 2, 0, 1)
	feed(2, 1, 0, 3)
	old := id(1)
	we.edit(k, old, "one image less", 1, 1, 0)
	if id(1) == old {
		t.Fatal("same id after a media edit")
	}
	feed(2, 1, 0, 3)
	// What counts is the pin at the moment of the replacement, not at the start of the edit.
	_, up1 := we.edit(k, id(3), "pinned meanwhile", 1, 3, 0, 1)
	_, up2 := we.edit(k, id(2), "unpinned meanwhile", 1, 3, 0, 1)
	we.pin(k, id(3), true)
	we.pin(k, id(2), false)
	we.now = we.now.Add(time.Second)
	for _, tok := range []string{up1[0], up2[0]} {
		if w := we.upload(tok, png); w.Code != http.StatusNoContent {
			t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
	}
	if p := we.kolPostByFolder(k, folders[2]); p["pinned"] != false || p["text"] != "unpinned meanwhile" {
		t.Fatalf("unpinned meanwhile: %v", p)
	}
	feed(3, 1, 0, 2)

	we.kolDo(k, "DELETE", "/posts/"+id(3), nil, http.StatusNoContent)
	p, tokens := we.kolPost(k, folders[3], "again", 1, 1)
	if p["pinned"] != false {
		t.Fatalf("a new post of the folder is pinned: %v", p)
	}
	// A post can be pinned in any status, and is on top once it is published.
	if p = we.pin(k, p["id"].(string), true); p["pinned"] != true || p["status"] != 1.0 {
		t.Fatalf("pinned while uploading: %v", p)
	}
	feed(1, 0, 2)
	if w := we.upload(tokens[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	feed(3, 1, 0, 2)
}

// Several images of an edit finishing together replace the post once, and the folder has exactly one
// published post all the while.
func TestRule_EditSwapOnce(t *testing.T) {
	we := newWorkerEnv(t)
	we.publishLog()
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 1, 2)
	_, tokens := we.edit(k, id, "", 1, 6, 0)
	edit := we.editRow(id)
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
	close(stop)
	if n := <-watched; n < 10 {
		t.Fatalf("looked only %d times", n)
	}
	for i, c := range codes {
		if c != http.StatusNoContent {
			t.Fatalf("image %d = %d", i, c)
		}
	}
	p := we.kolPostByFolder(k, f)
	if p["id"] != edit || p["status"] != 5.0 || len(p["image_urls"].([]any)) != 6 {
		t.Fatalf("after the edit: %v", p)
	}
	we.media(p)
	var publishes int
	if err := testDB.QueryRow(`SELECT COUNT(*) FROM test_publish_log WHERE post_id = ?`, edit).Scan(&publishes); err != nil || publishes != 1 {
		t.Fatalf("the edit was published %d times (%v), want once", publishes, err)
	}
}

func TestRule_NewerEditWins(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 1, 1)
	before := we.kolPostByFolder(k, f)
	_, first := we.edit(k, id, "first", 1, 3, 0)
	old := we.editRow(id)
	if w := we.upload(first[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	// The first edit's last image has just been stored when the second edit begins.
	var second []string
	we.static.OnPut = func(string) {
		we.static.OnPut = nil
		_, second = we.edit(k, id, "second", 1, 2, 0)
	}
	expectTusErr(t, we.upload(first[1], png), http.StatusNotFound, "NOT_FOUND")
	we.expectUntouched(k, f, before, 1)
	if we.rows(`id = ?`, old) != 0 || we.rows(`edit_of = ?`, id) != 1 {
		t.Fatal("the first edit's row is still there")
	}
	we.waitNoFiles(we.postPrefix(old))
	expectTusErr(t, we.create(first[1], len(png)), http.StatusNotFound, "NOT_FOUND")
	if w := we.upload(second[0], png); w.Code != http.StatusNoContent {
		t.Fatalf("second edit = %d %s", w.Code, w.Body)
	}
	if p := we.kolPostByFolder(k, f); p["text"] != "second" || p["edit_status"] != nil {
		t.Fatalf("after the second edit: %v", p)
	}
}

func TestRule_DeleteDuringEdit(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 2, 1)
	_, tokens := we.edit(k, id, "", 2, 1)
	edit := we.editRow(id)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	del := func(string) {
		we.static.OnPut = nil
		we.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
	}
	we.static.OnPut = del
	we.w.ProcessPost(context.Background(), we.parseUint(edit))
	if n := we.rows(`kol_id = ?`, k.id); n != 0 {
		t.Fatalf("%d rows left", n)
	}
	we.waitNoFiles("posts/")
	we.expectLocalEmpty("originals", "work", "starts")

	// The same with the last image of a picture edit.
	id = we.livePost(k, f, 1, 1)
	_, tokens = we.edit(k, id, "", 1, 2, 0)
	we.static.OnPut = del
	expectTusErr(t, we.upload(tokens[0], png), http.StatusNotFound, "NOT_FOUND")
	we.waitNoFiles("posts/")
}

// Concurrency rule 4: saves, edits of both kinds, replacements, pins, hides and deletes running into each
// other on a few folders all succeed; none is a deadlock's victim. Posts that nobody touches lie before,
// between and after these folders, for the two accepted exceptions (known concessions): the folder with the
// lowest id of all, and a folder posted to again right after a delete while its neighbour changes.
func TestRule_SaveDuringSwap(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	untouched := func() { e.livePost(k, e.kolFolder(k, "untouched"), 0, 0) }
	untouched()
	const folders = 4
	var f [folders]string
	for i := range f {
		f[i] = e.kolFolder(k, "f")
		e.livePost(k, f[i], 1, 3)
		untouched()
	}
	postOf := func(folder string) string {
		var id string
		testDB.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM posts WHERE folder_id = ?`, folder).Scan(&id)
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
	var users []account
	for range 4 {
		users = append(users, e.createUser())
	}
	start := time.Now()
	onlyEdits, stop := start.Add(3*time.Second), start.Add(7*time.Second)
	var wg sync.WaitGroup
	for w := range 16 {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(1, uint64(w)))
			for time.Now().Before(stop) && !t.Failed() {
				folder := f[r.IntN(folders)]
				id := postOf(folder)
				put := func(path string, body map[string]any) call {
					return call{method: "PUT", path: "/api/v1/kol/posts/" + id + path, token: k.token, body: body}
				}
				if time.Now().After(onlyEdits) {
					// Every new version throws the last one's row away and inserts one with the same edit_of,
					// next to edits in place: with a UNIQUE index on edit_of this often deadlocks.
					if r.IntN(2) == 0 {
						run("edit", put("", map[string]any{"text": "e", "media_type": 1, "media_count": 1, "keep": []int{}}), 200, 404, 409)
					} else {
						run("text", put("", map[string]any{"text": "t", "media_type": 0, "media_count": 0, "keep": []int{}}), 200, 404, 409)
					}
					continue
				}
				if w < 6 {
					// A save finds the post published, hidden, or the folder between two posts.
					u := users[r.IntN(len(users))]
					run("save", call{method: "POST", path: "/api/v1/saves", token: u.token, body: map[string]string{"folder_id": folder}}, 204, 409)
					run("unsave", call{method: "DELETE", path: "/api/v1/saves/" + folder, token: u.token}, 204)
					continue
				}
				switch r.IntN(8) {
				case 0, 1: // replaced within the request
					var n int
					testDB.QueryRow(`SELECT media_count FROM posts WHERE id = ?`, id).Scan(&n)
					if n > 1 {
						keep := make([]int, n-1)
						for i := range keep {
							keep[i] = i
						}
						run("swap", put("", map[string]any{"text": "s", "media_type": 1, "media_count": n - 1, "keep": keep}), 200, 404, 409)
					}
				case 2, 3: // an edit row that the next edit, or the delete, throws away
					run("edit", put("", map[string]any{"text": "e", "media_type": 1, "media_count": 1, "keep": []int{}}), 200, 404, 409)
				case 4: // in place, for a post with one image left
					run("text", put("", map[string]any{"text": "t", "media_type": 1, "media_count": 1, "keep": []int{0}}), 200, 400, 404, 409)
				case 5:
					run("pin", put("/pinned", map[string]any{"pinned": r.IntN(2) == 0}), 200, 404)
				case 6:
					run("hide", put("/hidden", map[string]any{"hidden": r.IntN(2) == 0}), 200, 404, 409)
				case 7:
					run("delete", call{method: "DELETE", path: "/api/v1/kol/posts/" + id, token: k.token}, 204, 404)
					st, out := e.do(call{method: "POST", path: "/api/v1/kol/posts", token: k.token,
						body: map[string]any{"folder_id": folder, "text": "", "media_type": 1, "media_count": 3}})
					if st == http.StatusCreated {
						pid := out["post"].(map[string]any)["id"].(string)
						for n := range 3 {
							e.static.Seed(media.PostImageObject(e.postPrefix(pid), n), []byte("x"), e.now)
							e.static.Seed(media.PostSmallImageObject(e.postPrefix(pid), n), []byte("x"), e.now)
						}
						testDB.Exec(`UPDATE posts SET status = 5, published_at = ? WHERE id = ?`, e.now, pid)
					} else if st != http.StatusConflict {
						t.Errorf("post = %d %v", st, out)
					}
				}
			}
		})
	}
	wg.Wait()
	for _, name := range []string{"save", "swap", "edit", "text", "pin", "hide", "delete"} {
		if count[name] == 0 {
			t.Errorf("no %q went through: %v", name, count)
		}
	}
	for _, folder := range f {
		if n := e.rows(`folder_id = ?`, folder); n > 1 {
			t.Errorf("%d posts on one folder", n)
		}
	}
	if n := e.rows(`kol_id = ? AND edit_of IS NOT NULL AND edit_of NOT IN (SELECT id FROM (SELECT id FROM posts) p)`, k.id); n != 0 {
		t.Errorf("%d edit rows without a post", n)
	}
	var twice int
	if testDB.QueryRow(`SELECT COUNT(*) FROM (SELECT edit_of FROM posts WHERE kol_id = ? AND edit_of IS NOT NULL GROUP BY edit_of HAVING COUNT(*) > 1) d`, k.id).Scan(&twice); twice != 0 {
		t.Errorf("%d posts with two edit rows", twice)
	}
}

func TestRule_EditNeverOverwrites(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	first := we.livePost(k, f, 1, 3)
	seen := map[string]bool{}
	look := func() map[string]any {
		t.Helper()
		p := we.kolPostByFolder(k, f)
		for _, u := range p["image_urls"].([]any) {
			if seen[u.(string)] {
				t.Fatalf("%s was used by an earlier version", u)
			}
			seen[u.(string)] = true
		}
		we.media(p)
		return p
	}
	id := look()["id"].(string)
	for _, c := range []struct {
		count int
		keep  []int
	}{{2, []int{1, 2}}, {3, []int{0, 1}}, {2, []int{0, 2}}, {1, []int{0}}} {
		_, tokens := we.edit(k, id, "", 1, c.count, c.keep...)
		for _, tok := range tokens {
			if w := we.upload(tok, png); w.Code != http.StatusNoContent {
				t.Fatalf("upload = %d %s", w.Code, w.Body)
			}
		}
		id = look()["id"].(string)
	}
	// Image 1 of the first version came through four copies.
	if got := we.media(we.kolPostByFolder(k, f)); got != first+":1" {
		t.Fatalf("kept image = %q, want %q", got, first+":1")
	}
	we.waitNoFiles(we.postPrefix(first))
}

// A replacement that committed although its answer was lost stands, with all its files.
func TestRule_LostSwapAnswer(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	check := func(edit string, files int) map[string]any {
		t.Helper()
		p := we.kolPostByFolder(k, f)
		if p["id"] != edit || p["status"] != 5.0 || p["edit_status"] != nil || len(we.static.Keys(we.postPrefix(edit))) != files {
			t.Fatalf("post %v with %d files, want %s with %d", p, len(we.static.Keys(we.postPrefix(edit))), edit, files)
		}
		we.media(p)
		return p
	}
	// secondCommit loses the answer of the replacement's commit; the first one is the edit row's own.
	secondCommit := func() sqlFault {
		commits := 0
		return func(q string, args []driver.NamedValue) (bool, error) {
			if commit(q, args) {
				if commits++; commits == 2 {
					return true, errConnLost
				}
			}
			return true, nil
		}
	}
	id := we.livePost(k, f, 1, 1)
	_, tokens := we.edit(k, id, "", 1, 2, 0)
	edit := we.editRow(id)
	we.db.setFault(secondCommit())
	expectTusErr(t, we.upload(tokens[0], png), http.StatusInternalServerError, "INTERNAL")
	we.db.setFault(nil)
	check(edit, 4)
	we.runQueue(we.w, func() bool { left, _ := os.ReadDir(filepath.Join(we.w.Dir, "tus")); return len(left) == 0 })
	check(edit, 4)

	id = edit
	_, tokens = we.edit(k, id, "", 2, 1)
	edit = we.editRow(id)
	if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
		t.Fatalf("upload = %d %s", w.Code, w.Body)
	}
	we.db.setFault(failOnce(commit, true))
	we.w.ProcessPost(context.Background(), we.parseUint(edit))
	we.db.setFault(nil)
	check(edit, 2)
	we.w.ProcessPost(context.Background(), we.parseUint(edit))
	check(edit, 2)
	we.expectLocalEmpty("originals", "work", "starts")

	// The API's own replacement: the request answers 500, the new version is out.
	we.serve(we.db.DB)
	we.kolDo(k, "DELETE", "/posts/"+edit, nil, http.StatusNoContent)
	id = we.livePost(k, f, 1, 3)
	we.db.setFault(secondCommit())
	st, out := we.tryEdit(k, id, "", 1, 2, []int{0, 1})
	we.db.setFault(nil)
	expectErr(t, st, out, http.StatusInternalServerError, "INTERNAL")
	p := we.kolPostByFolder(k, f)
	if p["id"] == id {
		t.Fatal("not replaced")
	}
	time.Sleep(50 * time.Millisecond) // a wrong clean-up runs in the background
	check(p["id"].(string), 4)
}

// A replacement that finds the edit row failed or gone, or fails half way, changes nothing.
func TestRule_SwapRollsBack(t *testing.T) {
	we := newWorkerEnv(t)
	mp4, png := samples(t)
	k := we.newKol()
	f := we.kolFolder(k, "f")
	id := we.livePost(k, f, 1, 2)
	before := we.kolPostByFolder(k, f)

	_, tokens := we.edit(k, id, "", 1, 1)
	edit := we.editRow(id)
	we.static.OnPut = func(string) { we.exec(`UPDATE posts SET status = 3 WHERE id = ?`, edit) }
	expectTusErr(t, we.upload(tokens[0], png), http.StatusConflict, "INVALID_STATE")
	we.expectUntouched(k, f, before, 3)
	we.waitNoFiles(we.postPrefix(edit))

	for _, change := range []string{`DELETE FROM posts WHERE id = ?`, `UPDATE posts SET status = 3 WHERE id = ?`} {
		we.static.OnPut = nil
		_, tokens = we.edit(k, id, "", 2, 1)
		edit = we.editRow(id)
		if w := we.upload(tokens[0], mp4); w.Code != http.StatusNoContent {
			t.Fatalf("upload = %d %s", w.Code, w.Body)
		}
		we.static.OnPut = func(string) { we.exec(change, edit) }
		we.w.ProcessPost(context.Background(), we.parseUint(edit))
		if we.editRow(id) == "" {
			we.expectUntouched(k, f, before, nil)
		} else {
			we.expectUntouched(k, f, before, 3)
		}
		we.waitNoFiles(we.postPrefix(edit))
	}
	we.static.OnPut = nil

	// The database fails between the delete and the update; the next poll does the whole replacement.
	_, tokens = we.edit(k, id, "", 1, 3, 0, 1)
	edit = we.editRow(id)
	we.db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool {
		return strings.HasPrefix(q, "UPDATE posts SET status = ?") && strings.Contains(q, "edit_of = NULL")
	}, false))
	expectTusErr(t, we.upload(tokens[0], png), http.StatusInternalServerError, "INTERNAL")
	we.expectUntouched(k, f, before, 1)
	we.runQueue(we.w, func() bool { return we.rows(`id = ? AND status = 5`, edit) == 1 })
	we.media(we.kolPostByFolder(k, f))
	we.waitNoFiles(we.postPrefix(id))
}

func TestRule_SweepKeepsEditMedia(t *testing.T) {
	we := newWorkerEnv(t)
	k := we.newKol()
	old := we.now.Add(-48 * time.Hour)
	var keep, gone []string
	seed := func(id, name string, kept bool) {
		key := we.postPrefix(id) + name
		we.static.Seed(key, []byte("x"), old)
		if kept {
			keep = append(keep, key)
		} else {
			gone = append(gone, key)
		}
	}
	live := func(name string) string {
		p, _ := we.kolPost(k, we.kolFolder(k, name), "t", 0, 0)
		return p["id"].(string)
	}
	uploading, processing, failed := live("uploading"), live("processing"), live("failed")
	we.edit(k, uploading, "", 1, 2)
	seed(we.editRow(uploading), "img/0-large.bin", true)
	we.edit(k, processing, "", 2, 1)
	we.exec(`UPDATE posts SET status = 2 WHERE edit_of = ?`, processing)
	seed(we.editRow(processing), "video.mp4", true)
	we.edit(k, failed, "", 1, 2)
	we.exec(`UPDATE posts SET status = 3 WHERE edit_of = ?`, failed)
	seed(we.editRow(failed), "img/0-large.bin", false)
	replaced := we.livePost(k, we.kolFolder(k, "replaced"), 1, 2)
	p, _ := we.edit(k, replaced, "", 1, 1, 0)
	we.waitNoFiles(we.postPrefix(replaced))
	seed(replaced, "img/0-large.bin", false) // as if that delete had failed
	seed(p["id"].(string), "img/0-large.bin", true)
	seed(p["id"].(string), "img/0-small.bin", true)

	we.w.Cleanup(context.Background())
	slices.Sort(keep)
	if got := we.static.Keys("posts/"); strings.Join(got, " ") != strings.Join(keep, " ") {
		t.Fatalf("after the sweep: %v\nwant %v\nwithout %v", got, keep, gone)
	}
}

// An edit row is not a post: it is in no list, and its id names nothing.
func TestRule_EditRowInvisible(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	f := e.kolFolder(k, "f")
	id := e.livePost(k, f, 1, 1)
	e.edit(k, id, "", 1, 2, 0)
	edit := e.editRow(id)
	for _, st0 := range []int{1, 2, 3} {
		e.exec(`UPDATE posts SET status = ? WHERE id = ?`, st0, edit)
		for _, got := range []string{ids(e.list(k.token, "/api/v1/kol/posts"), "id"), e.feedIDs("?kol_id=" + k.id),
			ids(e.list(k.token, "/api/v1/kol/folders"), "post_id")} {
			if got != id {
				t.Fatalf("status %d: listed %s, want %s", st0, got, id)
			}
		}
		for _, c := range []call{
			{method: "PUT", path: "/hidden", body: map[string]bool{"hidden": true}},
			{method: "PUT", path: "/hidden", body: map[string]bool{"hidden": false}},
			{method: "PUT", path: "/pinned", body: map[string]bool{"pinned": true}},
			{method: "PUT", path: "/pinned", body: map[string]bool{"pinned": false}},
			{method: "PUT", body: map[string]any{"text": "", "media_type": 1, "media_count": 2, "keep": []int{0, 1}}},
			{method: "PUT", body: map[string]any{"text": "", "media_type": 1, "media_count": 1, "keep": []int{}}},
			{method: "DELETE"},
		} {
			c.path, c.token = "/api/v1/kol/posts/"+edit+c.path, k.token
			st, out := e.do(c)
			expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
			if e.rows(`id = ? AND pinned_at = 0 AND status = ?`, edit, st0) != 1 {
				t.Fatalf("%s %s changed the edit row", c.method, c.path)
			}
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
		posts = append(posts, e.livePost(k, e.kolFolder(k, "f"), 0, 0))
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
					got = append(got, it.(map[string]any)["id"].(string))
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
	e.kolDo(k, "PUT", "/posts/"+posts[3]+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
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
