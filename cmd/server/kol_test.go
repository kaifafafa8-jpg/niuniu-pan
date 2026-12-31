package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// refused is a call with something wrong in this field.
func (e *env) refused(c call, field string) {
	e.t.Helper()
	out := e.must(c, http.StatusBadRequest)
	if errCode(out) != "INVALID_ARGUMENT" || out["error"].(map[string]any)["field"] != field {
		e.t.Fatalf("%s %s %v: %v, want %s", c.method, c.path, c.body, out, field)
	}
}

func (e *env) kolRefused(k kolAccount, method, path string, body any, field string) {
	e.t.Helper()
	e.refused(call{method: method, path: "/api/v1/kol" + path, token: k.token, body: body}, field)
}

func TestAC17_KolEditsProfileAndSeesFans(t *testing.T) {
	e := newEnv(t)
	k := e.newKol() // fans_base 7
	for range 3 {
		e.follow(e.createUser(), k)
	}
	me := e.kolDo(k, "PATCH", "/me", map[string]string{"name": "  新名字 ", "bio": " 简介 "}, http.StatusOK)
	want := map[string]any{"id": k.id, "account": k.account, "name": "新名字", "bio": "简介", "avatar_url": nil,
		"fans_base": 7.0, "fans": 10.0, "find": "https://" + findHost}
	if fmt.Sprint(me) != fmt.Sprint(want) || fmt.Sprint(e.kolDo(k, "GET", "/me", nil, http.StatusOK)) != fmt.Sprint(want) {
		t.Fatalf("me = %v, want %v", me, want)
	}
	// What is left out stays; a bio may be empty, a name may not.
	if me = e.kolDo(k, "PATCH", "/me", map[string]string{"bio": ""}, http.StatusOK); me["name"] != "新名字" || me["bio"] != "" {
		t.Fatalf("bio cleared = %v", me)
	}
	e.kolDo(k, "PATCH", "/me", map[string]string{"name": strings.Repeat("名", 32), "bio": strings.Repeat("介", 500)}, http.StatusOK)
	for field, bad := range map[string][]string{"name": {" ", strings.Repeat("名", 33)}, "bio": {strings.Repeat("介", 501)}} {
		for _, value := range bad {
			e.kolRefused(k, "PATCH", "/me", map[string]string{field: value}, field)
		}
	}

	up := e.kolDo(k, "POST", "/me/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)
	if up["url"] != "https://upload."+backendHost+"/files/" || up["max_bytes"] != float64(2<<20) || up["expires_at"] != at(e.now.Add(24*time.Hour)) {
		t.Fatalf("avatar upload = %v", up)
	}
	c, err := sign.ParseUploadToken(sign.Key(testSignMaster, "upload"), up["token"].(string), e.now)
	if want := (sign.UploadClaims{Kind: sign.KindAvatar, TargetID: k.id, MaxBytes: 2 << 20, Exp: e.now.Add(24 * time.Hour).Unix()}); err != nil || c != want {
		t.Fatalf("avatar token = %+v %v, want %+v", c, err, want)
	}
}

func TestAC19_KolSeesOnlyOwnResources(t *testing.T) {
	e := newEnv(t)
	owner, other := e.newKol(), e.newKol()
	id := e.kolFolder(owner, "mine")
	v := e.addVideo(owner, id, "v", post.VideoFresh)
	theirs := e.kolFolder(other, "theirs")
	if got := ids(e.list(other.token, "/api/v1/kol/posts?list=draft"), "id"); got != theirs {
		t.Fatalf("the other one lists %s", got)
	}
	if n := e.kolDo(other, "GET", "/posts/counts", nil, http.StatusOK)["draft"].(map[string]any)["count"]; n != 1.0 {
		t.Fatalf("the other one counts %v", n)
	}
	mine := func() string {
		return fmt.Sprint(e.post(owner, id), e.list(owner.token, "/api/v1/kol/posts/"+id+"/videos"))
	}
	before, version := mine(), e.post(owner, id)["version"]
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/posts/" + id, nil},
		{"PUT", "/posts/" + id, map[string]any{"from": version, "text": "x", "media_type": 0, "keep": []any{}}},
		{"PATCH", "/posts/" + id, map[string]string{"folder_name": "x"}},
		{"PUT", "/posts/" + id + "/sent", map[string]any{"sent": true, "from": version}},
		{"PUT", "/posts/" + id + "/sent", map[string]any{"sent": false}},
		{"PUT", "/posts/" + id + "/hidden", map[string]bool{"hidden": true}},
		{"PUT", "/posts/" + id + "/pinned", map[string]bool{"pinned": true}},
		{"DELETE", "/posts/" + id + "/draft", nil},
		{"DELETE", "/posts/" + id, nil},
		{"GET", "/posts/" + id + "/videos", nil},
		{"POST", "/posts/" + id + "/videos", map[string]any{"key": newKey(), "title": "x", "size_bytes": 1}},
		{"PUT", "/posts/" + id + "/video-order", map[string]any{"video_ids": []string{v}}},
		{"PATCH", "/videos/" + v, map[string]string{"title": "x"}},
		{"DELETE", "/videos/" + v, nil},
		{"POST", "/videos/" + v + "/cover-upload", nil},
	} {
		// What is another KOL's is told like what is not there.
		for _, name := range []string{"", "999999999", "abc"} {
			path := c.path
			if name != "" {
				path = strings.NewReplacer("/"+id, "/"+name, "/"+v, "/"+name).Replace(path)
			}
			e.kolDo(other, c.method, path, c.body, http.StatusNotFound)
		}
	}
	if after := mine(); after != before {
		t.Fatalf("the owner has %s, before %s", after, before)
	}
}

func TestAC20_OnePostPerFolderWithValidMedia(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	p, tokens := e.kolPost(k, "  f ", "  只有文字  ", 0, 0)
	draft := map[string]any{"status": 4, "text": "只有文字", "media_type": 0, "image_urls": []any{}, "image_small_urls": []any{}, "video_url": nil}
	want := map[string]any{"id": p["id"], "kind": "resource", "media": "video", "price": nil, "folder_name": "f", "cover_url": nil, "grade": nil, "list": "draft", "version": p["version"], "live": nil, "draft": draft, "reason": nil, "down_reason": nil,
		"sent_at": nil, "uploading": false, "own_failed": false, "processing": false, "nothing": true, "hidden": false, "pinned": false,
		"saved_at": at(e.now), "published_at": nil,
		"videos": map[string]any{"uploading": 0, "processing": 0, "failed": 0, "fresh": 0, "live": 0, "refused": 0}}
	if fmt.Sprint(p) != fmt.Sprint(want) || len(tokens) != 0 || fmt.Sprint(e.post(k, p["id"].(string))) != fmt.Sprint(want) {
		t.Fatalf("post = %v, want %v; %d uploads", p, want, len(tokens))
	}

	// Pictures and films may do without words. What has not arrived has no address.
	for _, c := range []struct{ mediaType, count int }{{1, 1}, {1, 9}, {2, 1}} {
		p, tokens := e.kolPost(k, "g", "", c.mediaType, c.count)
		draft := p["draft"].(map[string]any)
		if len(tokens) != c.count || draft["status"] != 1.0 || draft["video_url"] != nil || p["uploading"] != true {
			t.Fatalf("%v: %v, %d uploads", c, p, len(tokens))
		}
		if urls := draft["image_urls"].([]any); c.mediaType == 1 && (len(urls) != c.count || slices.ContainsFunc(urls, func(u any) bool { return u != nil })) {
			t.Fatalf("%v: %v", c, urls)
		}
	}
	e.kolPost(k, strings.Repeat("字", 64), strings.Repeat("\U0001F600", 2000), 0, 0) // as JSON, 24 KB of \u escapes

	for _, c := range []struct {
		field string
		value any // nil: left out
	}{
		{"key", nil}, {"key", ""}, {"key", strings.Repeat("a", 31)}, {"key", strings.Repeat("a", 33)},
		{"key", strings.Repeat("A", 32)}, {"key", strings.Repeat("g", 32)},
		{"kind", nil}, {"kind", ""}, {"kind", "free"}, {"media", nil}, {"media", "picture"}, {"media", "x"}, {"price", 50},
		{"folder_name", nil}, {"folder_name", " "}, {"folder_name", strings.Repeat("字", 65)},
		{"text", " "}, {"text", strings.Repeat("字", 2001)},
		{"media_type", nil}, {"media_type", -1}, {"media_type", 3},
		{"media_count", nil}, {"media_count", 1}, {"media_count", -1},
	} {
		body := map[string]any{"key": newKey(), "kind": "resource", "media": "video", "folder_name": "g", "text": "x", "media_type": 0, "media_count": 0}
		if body[c.field] = c.value; c.value == nil {
			delete(body, c.field)
		}
		e.kolRefused(k, "POST", "/posts", body, c.field)
	}
	for _, c := range []struct{ mediaType, count int }{{1, 0}, {1, 10}, {2, 0}, {2, 2}} {
		body := map[string]any{"key": newKey(), "kind": "resource", "media": "video", "folder_name": "g", "text": "x", "media_type": c.mediaType, "media_count": c.count}
		e.kolRefused(k, "POST", "/posts", body, "media_count")
	}
	e.kolRefused(k, "POST", "/posts", map[string]any{"key": 1}, "body")
	if n := e.rows(`SELECT 1 FROM posts WHERE kol_id = ?`, k.id); n != 5 {
		t.Fatalf("%d posts, want the 5 that were right", n)
	}
}

// Nobody sees a post or a new video before it has passed, and then each picture is where the feed says.
func TestAC22_ImagePostWaitsForItsKolAndAReviewer(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	p, _ := e.kolPost(k, "图", "两张图", 1, 2)
	id := p["id"].(string)
	e.addVideo(k, id, "v", post.VideoFresh)
	unseen := func(when string) {
		t.Helper()
		if len(e.kolFeed(k)) != 0 || e.recommended(id) != "" {
			t.Fatalf("%s, it is in discover", when)
		}
		e.preview(u, id, http.StatusNotFound)
	}
	unseen("without its pictures")
	e.fill(id)
	unseen("complete")
	e.now = e.now.Add(time.Minute)
	sent := e.now
	e.send(k, id)
	unseen("sent in")
	e.now = e.now.Add(time.Minute)
	e.judge(id, 3, nil)
	feed := e.kolFeed(k)
	if len(feed) != 1 {
		t.Fatalf("feed = %v", feed)
	}
	got := feed[0]
	images, small := got["image_urls"].([]any), got["image_small_urls"].([]any)
	want := map[string]any{"id": id, "kol": map[string]any{"id": k.id, "name": "KOL " + k.account, "avatar_url": nil}, "kind": "resource", "media": "video",
		"count": 1, "price": nil, "owned": false, "text": "两张图", "media_type": 1.0,
		"image_urls": images, "image_small_urls": small, "video_url": nil, "video_poster_url": nil,
		"media_sizes": []any{map[string]any{"width": 100, "height": 10}, map[string]any{"width": 101, "height": 10}},
		"folder_name": "图", "published_at": at(sent), "pinned": false, "badge": nil}
	if fmt.Sprint(got) != fmt.Sprint(want) || len(images) != 2 || len(small) != 2 {
		t.Fatalf("post %v, want %v", got, want)
	}
	for n := range images {
		if large := e.picture(images[n]); len(large) == 0 || string(e.picture(small[n])) != string(large)+"s" {
			t.Fatalf("picture %d: %q and small %q", n, large, e.picture(small[n]))
		}
	}
	e.save(u, id)
	e.addVideo(k, id, "new", post.VideoFresh)
	e.send(k, id)
	if v := e.open(u, id); len(v) != 1 {
		t.Fatalf("a saver sees what waits: %v", v)
	}
}

func TestRule_EditValidation(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	make := func(mediaType, count int) string {
		p, _ := e.kolPost(k, "f", "words", mediaType, count)
		e.fill(p["id"].(string))
		return p["id"].(string)
	}
	images, film, text := make(1, 3), make(2, 1), make(0, 0)
	broken, _ := e.kolPost(k, "f", "", 1, 2)
	e.fill(broken["id"].(string))
	e.exec(`UPDATE versions SET status = 3, media = JSON_SET(media, '$[1]', NULL) WHERE id = ?`, broken["version"])
	for _, c := range []struct {
		id        string
		text      string
		mediaType any
		keep      any
		field     string
	}{
		{images, "", 1, nil, "keep"},
		{images, "", 1, []any{}, "keep"},
		{images, "", 1, keep(10), "keep"},
		{images, "", 1, []any{0, 3}, "keep"},
		{images, "", 1, []any{-1}, "keep"},
		{images, "", 2, []any{0}, "keep"}, // a picture is no film
		{images, "", 2, keep(2), "keep"},
		{images, "x", 0, keep(1), "keep"},
		{film, "", 1, []any{0}, "keep"},
		{film, "", 2, []any{1}, "keep"},
		{text, "", 1, []any{0}, "keep"},
		{broken["id"].(string), "", 1, []any{0, 1}, "keep"}, // the second has not come
		{images, "", 3, keep(1), "media_type"},
		{images, "", nil, keep(1), "media_type"},
		{images, " ", 0, []any{}, "text"},
		{images, strings.Repeat("字", 2001), 1, []any{0, 1, 2}, "text"},
		{images, "", 1, "0", "body"},
	} {
		before := e.post(k, c.id)
		e.kolRefused(k, "PUT", "/posts/"+c.id, map[string]any{"from": before["version"], "text": c.text, "media_type": c.mediaType, "keep": c.keep}, c.field)
		if after := e.post(k, c.id); fmt.Sprint(after) != fmt.Sprint(before) {
			t.Fatalf("%v was refused and became %v", c, after)
		}
	}

	// Files stay in the order that keep gives them; only the ones it lacks are to be uploaded.
	was := e.post(k, images)["draft"].(map[string]any)["image_urls"].([]any)
	p, tokens := e.edit(k, images, " newer ", 1, []any{2, nil, 0})
	draft := p["draft"].(map[string]any)
	if urls := draft["image_urls"].([]any); draft["text"] != "newer" || len(tokens) != 1 || !slices.Equal(urls, []any{was[2], nil, was[0]}) {
		t.Fatalf("saved %v, %d uploads; the files before %v", p, len(tokens), was)
	}
	// Nobody saves on top of what he has not seen, nor while it waits.
	e.fill(images)
	stale := func(from string) {
		t.Helper()
		st, out := e.tryEdit(k, images, from, "", 1, keep(1))
		expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
	}
	for _, from := range []string{broken["version"].(string), fmt.Sprint(e.parseUint(p["version"].(string)) - 1), "", "x"} {
		stale(from)
	}
	e.addVideo(k, images, "v", post.VideoFresh)
	e.send(k, images)
	stale(p["version"].(string))
	if now := e.post(k, images); now["version"] != p["version"] || now["draft"].(map[string]any)["text"] != "newer" {
		t.Fatalf("after refused saves: %v", now)
	}
}

func TestRule_KolFolderAndVideoEdits(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	id := e.kolFolder(k, "first")
	if p := e.kolDo(k, "PATCH", "/posts/"+id, map[string]string{"folder_name": " renamed "}, http.StatusOK); p["folder_name"] != "renamed" || p["id"] != id {
		t.Fatalf("renamed = %v", p)
	}
	e.kolDo(k, "PATCH", "/posts/"+id, map[string]string{"folder_name": "renamed"}, http.StatusOK) // the name it has is no error

	v, up := e.kolVideo(k, id, " IMG_2033.mp4 ", 4<<30)
	c, err := sign.ParseUploadToken(sign.Key(testSignMaster, "upload"), up["token"].(string), e.now)
	claims := sign.UploadClaims{Kind: sign.KindVideo, TargetID: v, MaxBytes: 4 << 30, Exp: e.now.Add(24 * time.Hour).Unix()}
	if err != nil || c != claims || up["max_bytes"] != float64(4<<30) {
		t.Fatalf("upload = %v: %+v %v, want %+v", up, c, err, claims)
	}
	want := map[string]any{"id": v, "title": "IMG_2033.mp4", "duration_sec": nil, "cover_url": nil, "picture_url": nil, "status": 1.0,
		"size_bytes": float64(4 << 30), "created_at": at(e.now), "reason": nil}
	if got := e.list(k.token, "/api/v1/kol/posts/"+id+"/videos"); fmt.Sprint(got) != fmt.Sprint([]any{want}) {
		t.Fatalf("videos = %v, want %v", got, want)
	}
	want["title"] = strings.Repeat("集", 128)
	if got := e.kolDo(k, "PATCH", "/videos/"+v, map[string]any{"title": want["title"]}, http.StatusOK); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("video = %v, want %v", got, want)
	}
	cover := e.kolDo(k, "POST", "/videos/"+v+"/cover-upload", nil, http.StatusOK)["upload"].(map[string]any)
	c, err = sign.ParseUploadToken(sign.Key(testSignMaster, "upload"), cover["token"].(string), e.now)
	if err != nil || c.Kind != sign.KindCover || c.TargetID != v || c.MaxBytes != 20<<20 {
		t.Fatalf("cover token = %+v %v", c, err)
	}

	video := func(field string, value any) map[string]any {
		body := map[string]any{"key": newKey(), "title": "t", "size_bytes": 1}
		body[field] = value
		return body
	}
	for _, c := range []struct {
		method, path string
		body         any
		field        string
	}{
		{"PATCH", "/posts/" + id, map[string]string{"folder_name": " "}, "folder_name"},
		{"PATCH", "/posts/" + id, map[string]string{"folder_name": strings.Repeat("x", 65)}, "folder_name"},
		{"PATCH", "/posts/" + id, map[string]string{}, "body"},
		{"PATCH", "/posts/" + id, map[string]any{"folder_name": 3}, "body"},
		{"POST", "/posts/" + id + "/videos", video("key", "x"), "key"},
		{"POST", "/posts/" + id + "/videos", video("title", " "), "title"},
		{"POST", "/posts/" + id + "/videos", video("title", strings.Repeat("x", 129)), "title"},
		{"POST", "/posts/" + id + "/videos", video("size_bytes", 0), "size_bytes"},
		{"POST", "/posts/" + id + "/videos", video("size_bytes", 4<<30+1), "size_bytes"},
		{"PATCH", "/videos/" + v, map[string]string{"title": strings.Repeat("x", 129)}, "title"},
		{"PATCH", "/videos/" + v, map[string]string{}, "title"},
		{"PUT", "/posts/" + id + "/sent", map[string]any{"from": "1"}, "sent"},
		{"PUT", "/posts/" + id + "/hidden", map[string]any{"hidden": 1}, "hidden"},
		{"PUT", "/posts/" + id + "/pinned", map[string]any{"pinned": nil}, "pinned"},
		{"GET", "/posts", nil, "list"},
		{"GET", "/posts?list=all", nil, "list"},
	} {
		e.kolRefused(k, c.method, c.path, c.body, c.field)
	}
}

// The KOL's order is the one that savers see, a new video goes last, and other folders keep their own.
func TestAC39_KolOrderShowsForSavers(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id, v := e.published(k, "a", "b", "c")
	other, w := e.published(k, "x", "y")
	e.save(u, id)
	e.save(u, other)
	expect := func(when, id string, kol, saver []string) {
		t.Helper()
		if got := ids(e.list(k.token, "/api/v1/kol/posts/"+id+"/videos"), "id"); got != strings.Join(kol, ",") {
			t.Fatalf("%s, the KOL sees %s, want %v", when, got, kol)
		}
		if got := ids(e.open(u, id), "id"); got != strings.Join(saver, ",") {
			t.Fatalf("%s, a saver sees %s, want %v", when, got, saver)
		}
	}
	order := func(id string, videos ...string) {
		t.Helper()
		e.kolDo(k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": videos}, http.StatusNoContent)
	}
	expect("untouched", id, v, v)
	order(id, v[2], v[0], v[1])
	order(other, w[1], w[0])
	expect("ordered", id, []string{v[2], v[0], v[1]}, []string{v[2], v[0], v[1]})
	expect("ordered", other, []string{w[1], w[0]}, []string{w[1], w[0]})
	fresh := e.addVideo(k, id, "d", post.VideoFresh)
	expect("one more", id, []string{v[2], v[0], v[1], fresh}, []string{v[2], v[0], v[1]})
	order(id, v[2], fresh, v[0], v[1])
	e.pass(k, id)
	expect("ordered before it passed", id, []string{v[2], fresh, v[0], v[1]}, []string{v[2], fresh, v[0], v[1]})
}

func TestAC46_SeveralPins(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	var id []string
	for range 5 {
		e.now = e.now.Add(time.Minute)
		one, _ := e.published(k, "v")
		id = append(id, one)
	}
	office := func() string { return ids(e.list(k.token, "/api/v1/kol/posts?list=published"), "id") }
	everyone, before := e.recommended(id...), office()
	feed := func(pinned int, order ...int) {
		t.Helper()
		var got, want []string
		for _, p := range e.kolFeed(k) {
			got = append(got, fmt.Sprint(p["id"], p["pinned"]))
		}
		for n, i := range order {
			want = append(want, fmt.Sprint(id[i], n < pinned))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("feed %v, want %v", got, want)
		}
		if e.recommended(id...) != everyone || office() != before {
			t.Fatalf("推荐 is %s, before %s; the office %s, before %s", e.recommended(id...), everyone, office(), before)
		}
	}
	feed(0, 4, 3, 2, 1, 0)
	pin := func(n int, pinned bool) {
		t.Helper()
		e.now = e.now.Add(time.Second)
		if p := e.pin(k, id[n], pinned); p["pinned"] != pinned || p["id"] != id[n] {
			t.Fatalf("pinned: %v, the post is %v", pinned, p)
		}
	}
	pin(1, true)
	feed(1, 1, 4, 3, 2, 0)
	pin(3, true)
	pin(0, true)
	feed(3, 0, 3, 1, 4, 2)
	pin(1, true) // pinned already: it keeps its place
	feed(3, 0, 3, 1, 4, 2)
	pin(3, false)
	feed(2, 0, 1, 4, 3, 2)
	pin(3, false)
	feed(2, 0, 1, 4, 3, 2)
	pin(3, true) // pinned anew: on top
	feed(3, 3, 0, 1, 4, 2)
}

// Folders come and go with their posts, and the figures are for admins.
func TestAC110_RemovedRoutes(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	id := e.kolFolder(k, "f")
	for _, c := range [][2]string{{"GET", "/stats?by=day"}, {"GET", "/folders"}, {"POST", "/folders"}, {"PATCH", "/folders/" + id}, {"DELETE", "/folders/" + id},
		{"GET", "/folders/" + id + "/videos"}, {"POST", "/folders/" + id + "/videos"}, {"PUT", "/folders/" + id + "/video-order"}} {
		st, out := e.do(call{method: c[0], path: "/api/v1/kol" + c[1], token: k.token, body: map[string]string{"name": "x"}})
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	if p := e.post(k, id); p["folder_name"] != "f" {
		t.Fatalf("post = %v", p)
	}
	e.staffDo("admin", e.newStaff("admin"), "GET", "/kols/"+k.id+"/stats?by=day", nil, http.StatusOK)
}
