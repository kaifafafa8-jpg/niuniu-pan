package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// What the tests need to act as a KOL, a reviewer, an admin and a user. A test goes through the API; the transcoder's part is
// written into the tables as the transcoder writes it, unless the test is about the transcoder (see workerEnv).

const (
	reviewHost = "review.backend.test"
	adminHost  = "admin.backend.test"
)

func (e *env) exec(query string, args ...any) uint64 {
	e.t.Helper()
	res, err := testDB.Exec(query, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return uint64(id)
}

// text is the only value of a query, "" for NULL.
func (e *env) text(query string, args ...any) string {
	e.t.Helper()
	var s sql.NullString
	if err := testDB.QueryRow(query, args...).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s.String
}

// rows is how many rows a query finds.
func (e *env) rows(query string, args ...any) int {
	e.t.Helper()
	n, _ := strconv.Atoi(e.text(`SELECT COUNT(*) FROM (`+query+`) t`, args...))
	return n
}

func (e *env) parseUint(s string) uint64 {
	e.t.Helper()
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

// at is how the API writes a time.
func at(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// list is the items of the first page of a list.
func (e *env) list(token, path string) []map[string]any {
	e.t.Helper()
	st, out := e.do(call{method: "GET", path: path, token: token})
	if st != http.StatusOK {
		e.t.Fatalf("GET %s = %d %v", path, st, out)
	}
	return items(out)
}

func items(page map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, it := range page["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

func ids(items []map[string]any, key string) string {
	var s []string
	for _, it := range items {
		s = append(s, it[key].(string))
	}
	return strings.Join(s, ",")
}

// Everybody who works in a back office is inserted logged in: a first login (see login_test.go) costs half a second of bcrypt.

var seq int

func (e *env) uniqueName(prefix string) string {
	seq++
	return fmt.Sprintf("%s_%d_%d", prefix, seq, time.Now().UnixNano())
}

type kolAccount struct {
	id, account, token string
}

func (e *env) newKol() kolAccount {
	e.t.Helper()
	k := kolAccount{account: e.uniqueName("kol")}
	k.token = "token of " + k.account
	hash := sha256.Sum256([]byte("kol:" + k.token))
	k.id = fmt.Sprint(e.exec(`INSERT INTO kols (account, password_hash, name, fans_base, token_hash, created_at) VALUES (?, 'x', ?, 7, ?, ?)`,
		k.account, "KOL "+k.account, hash[:], e.now))
	return k
}

type staffAccount struct {
	id, account, name, token string
}

// newStaff is somebody in one office, "review" or "admin".
func (e *env) newStaff(office string) staffAccount {
	e.t.Helper()
	s := staffAccount{account: e.uniqueName("s")}
	s.name = office + "-" + strconv.Itoa(seq)
	s.token = "token of " + s.account
	hash := sha256.Sum256([]byte(office + ":" + s.token))
	s.id = fmt.Sprint(e.exec(`INSERT INTO staff (account, password_hash, name, admin, token_hash, created_at) VALUES (?, 'x', ?, ?, ?, ?)`,
		s.account, s.name, office == "admin", hash[:], e.now))
	return s
}

// must is a call that has to answer want.
func (e *env) must(c call, want int) map[string]any {
	e.t.Helper()
	st, out := e.do(c)
	if st != want {
		e.t.Fatalf("%s %s = %d %v, want %d", c.method, c.path, st, out, want)
	}
	return out
}

func (e *env) kolDo(k kolAccount, method, path string, body any, want int) map[string]any {
	e.t.Helper()
	return e.must(call{method: method, path: "/api/v1/kol" + path, token: k.token, body: body}, want)
}

func (e *env) staffDo(office string, s staffAccount, method, path string, body any, want int) map[string]any {
	e.t.Helper()
	return e.must(call{method: method, path: "/api/v1/" + office + path, token: s.token, body: body}, want)
}

// anyReviewer is the one that most tests can do with.
func (e *env) anyReviewer() staffAccount {
	e.t.Helper()
	if e.reviewer.token == "" {
		e.reviewer = e.newStaff("review")
	}
	return e.reviewer
}

// desk is a call by that one.
func (e *env) desk(method, path string, body any, want int) map[string]any {
	e.t.Helper()
	return e.staffDo("review", e.anyReviewer(), method, path, body, want)
}

// The KOL.

// newKey is how a page names what it asks for, once.
func newKey() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// kolPost makes a resource post with its folder and returns it, and the upload tokens of its files.
func (e *env) kolPost(k kolAccount, folder, text string, mediaType, count int) (map[string]any, []string) {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/posts", map[string]any{"key": newKey(), "kind": "resource", "media": "video", "folder_name": folder,
		"text": text, "media_type": mediaType, "media_count": count}, http.StatusCreated)
	return out["post"].(map[string]any), tokensOf(out)
}

// plainPost makes a plain post, not sent in; paidPost one whose folder costs 50 yuan and holds "video" or "picture".
func (e *env) plainPost(k kolAccount, text string) string {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/posts", map[string]any{"key": newKey(), "kind": "plain", "text": text, "media_type": 0, "media_count": 0}, http.StatusCreated)
	return out["post"].(map[string]any)["id"].(string)
}

func (e *env) paidPost(k kolAccount, media, title string) string {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/posts", map[string]any{"key": newKey(), "kind": "paid", "media": media, "price": 50, "folder_name": title,
		"text": "text", "media_type": 0, "media_count": 0}, http.StatusCreated)
	return out["post"].(map[string]any)["id"].(string)
}

// tokensOf are the upload tokens in the answer to saving a post; the entries of files that are there already are null.
func tokensOf(saved map[string]any) []string {
	tokens := []string{}
	for _, u := range saved["uploads"].([]any) {
		if u != nil {
			tokens = append(tokens, u.(map[string]any)["token"].(string))
		}
	}
	return tokens
}

// kolFolder makes a folder with a text post, not sent in.
func (e *env) kolFolder(k kolAccount, name string) string {
	e.t.Helper()
	p, _ := e.kolPost(k, name, "text", 0, 0)
	return p["id"].(string)
}

// post is what its KOL sees of a post.
func (e *env) post(k kolAccount, id string) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "GET", "/posts/"+id, nil, http.StatusOK)
}

// trySend is the click on 提交审核, from what the page shows now.
func (e *env) trySend(k kolAccount, id string, want int) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "PUT", "/posts/"+id+"/sent", map[string]any{"sent": true, "from": e.post(k, id)["version"]}, want)
}

func (e *env) send(k kolAccount, id string) map[string]any {
	e.t.Helper()
	return e.trySend(k, id, http.StatusOK)
}

// cancel is the click on 取消送审.
func (e *env) cancel(k kolAccount, id string) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "PUT", "/posts/"+id+"/sent", map[string]any{"sent": false}, http.StatusOK)
}

func (e *env) hide(k kolAccount, id string, hidden bool) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "PUT", "/posts/"+id+"/hidden", map[string]any{"hidden": hidden}, http.StatusOK)
}

func (e *env) pin(k kolAccount, id string, pinned bool) map[string]any {
	e.t.Helper()
	return e.kolDo(k, "PUT", "/posts/"+id+"/pinned", map[string]any{"pinned": pinned}, http.StatusOK)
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
func (e *env) tryEdit(k kolAccount, id, from, text string, mediaType int, keep []any) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "PUT", path: "/api/v1/kol/posts/" + id, token: k.token, body: map[string]any{"from": from, "text": text, "media_type": mediaType, "keep": keep}})
}

// edit is tryEdit on top of the newest version; it must do. It returns the post and the upload tokens of the files it lacks.
func (e *env) edit(k kolAccount, id, text string, mediaType int, keep []any) (map[string]any, []string) {
	e.t.Helper()
	st, out := e.tryEdit(k, id, e.post(k, id)["version"].(string), text, mediaType, keep)
	if st != http.StatusOK {
		e.t.Fatalf("edit = %d %v", st, out)
	}
	return out["post"].(map[string]any), tokensOf(out)
}

// kolVideo makes a video that is still to be uploaded and returns its id and its upload.
func (e *env) kolVideo(k kolAccount, id, title string, size int64) (string, map[string]any) {
	e.t.Helper()
	out := e.kolDo(k, "POST", "/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": title, "size_bytes": size}, http.StatusCreated)
	return out["video"].(map[string]any)["id"].(string), out["upload"].(map[string]any)
}

// The transcoder, as it writes the tables.

// becomes gives a video another status. A picture has its file and its small one from then on that it is fresh.
func (e *env) becomes(video string, status int) {
	e.t.Helper()
	picture := e.text(`SELECT p.folder_media FROM posts p JOIN videos v ON v.post_id = p.id WHERE v.id = ?`, video) == "2"
	if status == post.VideoFresh && picture {
		e.exec(`UPDATE videos SET picture = ?, cover_key = 'small' WHERE id = ?`, media.File{Key: "large", Width: 1080, Height: 1920}, video)
	} else if status == post.VideoFresh {
		sealed, err := media.SealContentKey(testContentKey, e.parseUint(video), testHLSKey)
		if err != nil {
			e.t.Fatal(err)
		}
		e.exec(`UPDATE videos SET duration_sec = 4, playlist = ?, enc_key = ? WHERE id = ?`, playlist(2), sealed, video)
	}
	e.exec(`UPDATE videos SET status = ? WHERE id = ?`, status, video)
}

var testHLSKey = []byte("0123456789abcdef")

// playlist is a stored playlist of so many segments of 2s each.
func playlist(segments int) string {
	pl := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n"
	for i := range segments {
		pl += fmt.Sprintf("#EXTINF:2.000000,\n%d.ts\n", i)
	}
	return pl + "#EXT-X-ENDLIST\n"
}

// addVideo adds a video that has come as far as this status, but not through a reviewer.
func (e *env) addVideo(k kolAccount, id, title string, status int) string {
	e.t.Helper()
	video, _ := e.kolVideo(k, id, title, 1)
	if status != post.VideoUploading {
		e.becomes(video, status)
	}
	return video
}

// fill lets the files that the post's last version lacks arrive. The content of each is "<its name>", that of a small image
// "<its name>s", that of the picture in front of a film "poster"; its size is (100+place)x10.
func (e *env) fill(id string) {
	e.t.Helper()
	version := e.text(`SELECT COALESCE(draft_id, live_id) FROM posts WHERE id = ?`, id)
	var files media.Files
	if err := files.Scan([]byte(e.text(`SELECT media FROM versions WHERE id = ?`, version))); err != nil {
		e.t.Fatal(err)
	}
	postID := e.parseUint(id)
	picture := func(object, content string) {
		sealed, err := media.SealPicture(media.PostKey(testContentKey, postID), []byte(content))
		if err != nil {
			e.t.Fatal(err)
		}
		e.static.Seed(object, sealed, e.now)
	}
	film := e.text(`SELECT media_type FROM versions WHERE id = ?`, version) == "2"
	for n, f := range files {
		if f != nil {
			continue
		}
		key := newKey()[:16]
		files[n] = &media.File{Key: key, Width: 100 + n, Height: 10}
		if film {
			e.static.Seed(media.PostVideoObject(postID, key), []byte(key), e.now)
			picture(media.PostPosterObject(postID, key), "poster")
		} else {
			picture(media.PostImageObject(postID, key), key)
			picture(media.PostSmallImageObject(postID, key), key+"s")
		}
	}
	e.exec(`UPDATE versions SET media = ?, status = ? WHERE id = ?`, files, post.Complete, version)
}

// The reviewer.

// item is what waits, as the desk shows it.
func (e *env) item(id string) map[string]any {
	e.t.Helper()
	return e.desk("GET", "/queue/"+id, nil, http.StatusOK)
}

// tryJudge gives a verdict on what waits; grade 0 refuses it. marks are the videos refused each for its own reason.
func (e *env) tryJudge(id, stamp string, grade int, marks map[string]string, want int) map[string]any {
	e.t.Helper()
	body := map[string]any{"stamp": stamp, "grade": grade, "videos": marks}
	if grade == 0 {
		body["reason"] = "画质差"
	}
	return e.desk("PUT", "/queue/"+id, body, want)
}

func (e *env) judge(id string, grade int, marks map[string]string) {
	e.t.Helper()
	e.tryJudge(id, e.item(id)["stamp"].(string), grade, marks, http.StatusNoContent)
}

// pass sends a post in, unless its KOL has, and lets it through as 人上人: in 推荐, by its time alone.
func (e *env) pass(k kolAccount, id string) {
	e.t.Helper()
	if e.post(k, id)["sent_at"] == nil {
		e.send(k, id)
	}
	e.judge(id, 2, nil)
}

// published makes a post that is online, with these videos in its folder; it needs one.
func (e *env) published(k kolAccount, videos ...string) (id string, videoIDs []string) {
	e.t.Helper()
	id = e.kolFolder(k, "folder")
	for _, title := range videos {
		videoIDs = append(videoIDs, e.addVideo(k, id, title, post.VideoFresh))
	}
	e.pass(k, id)
	return id, videoIDs
}

func (e *env) regrade(id string, grade, want int) {
	e.t.Helper()
	e.desk("PUT", "/posts/"+id+"/grade", map[string]any{"grade": grade}, want)
}

// takeDown and putBack are 下架 and 恢复.
func (e *env) takeDown(id string) {
	e.t.Helper()
	e.desk("PUT", "/posts/"+id+"/down", map[string]any{"reason": "侵权"}, http.StatusNoContent)
}

func (e *env) putBack(id string) {
	e.t.Helper()
	e.desk("PUT", "/posts/"+id+"/down", map[string]any{"reason": nil}, http.StatusNoContent)
}

// judgeVideo refuses a video on its own, or, with nil for a reason, lets it through again.
func (e *env) judgeVideo(video string, reason any, want int) {
	e.t.Helper()
	e.desk("PUT", "/videos/"+video+"/verdict", map[string]any{"reason": reason}, want)
}

// refusal is the last verdict of the desk on a post when it was a refusal, else nil.
func (e *env) refusal(id string) map[string]any {
	e.t.Helper()
	r, _ := e.desk("GET", "/posts/"+id, nil, http.StatusOK)["refusal"].(map[string]any)
	return r
}

// undo is 撤回不通过.
func (e *env) undo(id string, want int) {
	e.t.Helper()
	e.desk("POST", "/verdicts/"+e.refusal(id)["id"].(string)+"/undo", nil, want)
}

// cancelDead is the timer that runs every minute.
func (e *env) cancelDead() {
	e.t.Helper()
	if err := e.posts.CancelDead(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

// Users.

func (e *env) trySave(u account, id string) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "POST", path: "/api/v1/saves", token: u.token, body: map[string]string{"folder_id": id}})
}

func (e *env) save(u account, id string) {
	e.t.Helper()
	if st, out := e.trySave(u, id); st != http.StatusNoContent {
		e.t.Fatalf("save = %d %v, want 204", st, out)
	}
}

// open is a tap on a saved folder.
func (e *env) open(u account, id string) []map[string]any {
	e.t.Helper()
	return e.list(u.token, "/api/v1/saves/"+id+"/videos")
}

// openBought is a tap on a bought one.
func (e *env) openBought(u account, id string) []map[string]any {
	e.t.Helper()
	return e.list(u.token, "/api/v1/purchases/"+id+"/videos?limit=50")
}

func (e *env) discoverToken(u account) string {
	e.t.Helper()
	_, me := e.me(u.token)
	return me["discover_token"].(string)
}

func (e *env) follow(u account, k kolAccount) {
	e.t.Helper()
	e.must(call{host: findHost, method: "PUT", path: "/api/v1/kols/" + k.id + "/follow", token: e.discoverToken(u)}, http.StatusNoContent)
}

// kolPage is a tap on the head of a KOL; u may be nobody.
func (e *env) kolPage(u account, k kolAccount) map[string]any {
	e.t.Helper()
	c := call{host: findHost, method: "GET", path: "/api/v1/kols/" + k.id}
	if u.token != "" {
		c.token = e.discoverToken(u)
	}
	return e.must(c, http.StatusOK)
}

// feed is all posts of a feed, over all its pages.
func (e *env) feed(query, token string) []map[string]any {
	e.t.Helper()
	out := []map[string]any{}
	for cursor := ""; ; {
		page := e.must(call{host: findHost, method: "GET", path: "/api/v1/feed?limit=50" + query + cursor, token: token}, http.StatusOK)
		out = append(out, items(page)...)
		if page["next_cursor"] == nil {
			return out
		}
		cursor = "&cursor=" + page["next_cursor"].(string)
	}
}

// kolFeed is the posts on the page of a KOL.
func (e *env) kolFeed(k kolAccount) []map[string]any {
	e.t.Helper()
	return e.feed("&kol_id="+k.id, "")
}

// recommended is the order of these posts in 推荐, which every test in the database shares.
func (e *env) recommended(mine ...string) string {
	e.t.Helper()
	return ids(slices.DeleteFunc(e.feed("", ""), func(p map[string]any) bool { return !slices.Contains(mine, p["id"].(string)) }), "id")
}

func (e *env) setExpiry(userID string, at time.Time) {
	e.t.Helper()
	e.exec(`UPDATE users SET member_expires_at = ? WHERE id = ?`, at, userID)
}

// savedVideo is a member who has saved a folder with one video of so many segments.
func (e *env) savedVideo(segments int) (account, string) {
	e.t.Helper()
	u := e.createUser()
	e.setExpiry(u.id, e.now.Add(24*time.Hour))
	id, videos := e.published(e.newKol(), "v")
	e.exec(`UPDATE videos SET playlist = ?, duration_sec = ? WHERE id = ?`, playlist(segments), 2*segments, videos[0])
	e.save(u, id)
	return u, videos[0]
}

func (e *env) play(token, videoID string) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "GET", path: "/api/v1/videos/" + videoID + "/play", token: token})
}

// playURL plays and returns the signed m3u8 URL.
func (e *env) playURL(token, videoID string) string {
	e.t.Helper()
	st, out := e.play(token, videoID)
	if st != http.StatusOK {
		e.t.Fatalf("play = %d %v", st, out)
	}
	return out["url"].(string)
}

// fetch GETs an absolute URL on the drive host, as a player would (Origin of some third-party page).
func (e *env) fetch(rawURL string) *httptest.ResponseRecorder {
	e.t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil || u.Host != driveHost || u.Scheme != "https" {
		e.t.Fatalf("unexpected URL %q", rawURL)
	}
	r := httptest.NewRequest("GET", "http://"+u.Host+u.RequestURI(), nil)
	r.Header.Set("X-Real-IP", "10.0.0.9")
	r.Header.Set("Origin", "https://player.example")
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func expectHLSErr(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if w.Code != wantStatus || !strings.Contains(w.Body.String(), `"code":"`+wantCode+`"`) {
		t.Fatalf("got %d %s, want %d %s", w.Code, w.Body.String(), wantStatus, wantCode)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("HLS error without CORS header: a player could not read it")
	}
}

// keyURLOf and segmentsOf read a served m3u8.
func keyURLOf(t *testing.T, m3u8 string) string {
	t.Helper()
	for _, l := range strings.Split(m3u8, "\n") {
		if rest, ok := strings.CutPrefix(l, `#EXT-X-KEY:METHOD=AES-128,URI="`); ok {
			return strings.TrimSuffix(rest, `"`)
		}
	}
	t.Fatalf("no key line in %s", m3u8)
	return ""
}

func segmentsOf(m3u8 string) []string {
	var segs []string
	for _, l := range strings.Split(m3u8, "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			segs = append(segs, l)
		}
	}
	return segs
}

func expectM3u8(t *testing.T, w *httptest.ResponseRecorder, wantSegs int) string {
	t.Helper()
	body := w.Body.String()
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("m3u8 = %d %v %s", w.Code, w.Header(), body)
	}
	segs := segmentsOf(body)
	if len(segs) != wantSegs || !strings.HasSuffix(body, "#EXT-X-ENDLIST\n") {
		t.Fatalf("m3u8 has %d segments, want %d, ending in ENDLIST:\n%s", len(segs), wantSegs, body)
	}
	// Only host and path here: the signature's shape belongs to media.SegmentURL and spike T9.
	for i, s := range segs {
		if u, err := url.Parse(s); err != nil || u.Host != videoHost || !strings.HasPrefix(u.Path, "/videos/") ||
			!strings.HasSuffix(u.Path, "/"+strconv.Itoa(i)+".ts") || u.RawQuery == "" {
			t.Fatalf("segment %d = %q, want a signed URL on the video domain for %d.ts", i, s, i)
		}
	}
	return body
}

func expectKey(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), testHLSKey) ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("key = %d %v %q", w.Code, w.Header(), w.Body.String())
	}
}

func setQuery(raw, key, val string) string {
	p, _ := url.Parse(raw)
	q := p.Query()
	if val == "" {
		q.Del(key)
	} else {
		q.Set(key, val)
	}
	p.RawQuery = q.Encode()
	return p.String()
}

func mustQuery(t *testing.T, raw, key string) string {
	t.Helper()
	p, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p.Query().Get(key)
}

// race holds the row of a post with lock, checks that the call waits for it, lets competitor (if any) write in the same
// transaction, commits and returns the answer to the call.
func (e *env) race(id, lock string, c call, competitor func(tx *sql.Tx)) (int, map[string]any) {
	e.t.Helper()
	var w *httptest.ResponseRecorder
	e.behind(id, lock, func() { w = e.raw(c) }, competitor)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// behind does something that has to wait for the post, which somebody else holds and may change first.
func (e *env) behind(id, lock string, do func(), competitor func(tx *sql.Tx)) {
	e.t.Helper()
	tx, err := testDB.Begin()
	if err != nil {
		e.t.Fatal(err)
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRow(`SELECT 1 FROM posts WHERE id = ? `+lock, id).Scan(&one); err != nil {
		e.t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { do(); close(done) }()
	select {
	case <-done:
		e.t.Fatal("it did not wait for the post")
	case <-time.After(300 * time.Millisecond):
	}
	if competitor != nil {
		competitor(tx)
	}
	if err := tx.Commit(); err != nil {
		e.t.Fatal(err)
	}
	<-done
}

// waitGone waits for the deletes that run after a commit, off the request.
func waitGone(t *testing.T, keys func() []string) {
	t.Helper()
	for range 500 {
		if len(keys()) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("not deleted: %v", keys())
}

// captureLog sends slog's output to the returned buffer until the test ends; read it once the goroutines
// that log are done (slog's handler serialises its own writes).
func captureLog(t *testing.T) *bytes.Buffer {
	var logs bytes.Buffer
	// SetDefault also points the log package at the new handler, and setting prev back does not undo that.
	prev, out, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev); log.SetOutput(out); log.SetFlags(flags) })
	return &logs
}
