package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// M4/transcoder do not exist yet, so a transcoded video is written straight into the table: a stored
// playlist of segs segments of 2s each and a sealed content key.
var testHLSKey = []byte("0123456789abcdef")

func (e *env) addPlayableVideo(folderID string, segs int) string {
	e.t.Helper()
	pl := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n"
	for i := range segs {
		pl += fmt.Sprintf("#EXTINF:2.000000,\n%d.ts\n", i)
	}
	pl += "#EXT-X-ENDLIST\n"
	id := e.exec(`INSERT INTO videos (folder_id, title, status, size_bytes, duration_sec, playlist, created_at, ready_at, published_at)
		VALUES (?, 'v', 3, 1, ?, ?, ?, ?, ?)`, folderID, segs*2, pl, e.now, e.now, e.now)
	sealed, err := media.SealContentKey(testContentKey, id, testHLSKey)
	if err != nil {
		e.t.Fatal(err)
	}
	e.exec(`UPDATE videos SET enc_key = ? WHERE id = ?`, sealed, id)
	return fmt.Sprint(id)
}

func (e *env) setExpiry(userID string, at time.Time) {
	e.t.Helper()
	e.exec(`UPDATE users SET member_expires_at = ? WHERE id = ?`, at, userID)
}

// savedVideo is a member who saved a published folder holding one playable video of segs segments.
func (e *env) savedVideo(segs int) (account, string) {
	e.t.Helper()
	u := e.createUser()
	e.setExpiry(u.id, e.now.Add(24*time.Hour))
	_, folder := e.folderWithPost(5)
	v := e.addPlayableVideo(folder, segs)
	if st, out := e.save(u.token, folder); st != http.StatusNoContent {
		e.t.Fatalf("save %d %v", st, out)
	}
	return u, v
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

func TestAC13_MemberPlaysFullVideo(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(30)

	if w := e.raw(call{method: "GET", path: "/api/v1/videos/" + v + "/play", token: u.token}); w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("/play Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
	st, out := e.play(u.token, v)
	exp := e.now.Add(6 * time.Hour)
	if st != http.StatusOK || len(out) != 2 || out["expires_at"] != exp.Format(time.RFC3339) { // url and expires_at only
		t.Fatalf("play = %d %v", st, out)
	}
	m3u8 := expectM3u8(t, e.fetch(out["url"].(string)), 30)
	keyURL := keyURLOf(t, m3u8)
	expectKey(t, e.fetch(keyURL))
	if got := mustQuery(t, keyURL, "exp"); got != strconv.FormatInt(exp.Unix(), 10) {
		t.Fatalf("key URL exp %s, want the play window's %d", got, exp.Unix())
	}

	// Fetching the m3u8 again later renews nothing (v1.2): the key URL and every CDN signature keep the
	// window /play issued.
	start := e.now
	e.now = start.Add(5 * time.Hour)
	if again := expectM3u8(t, e.fetch(out["url"].(string)), 30); again != m3u8 {
		t.Fatalf("m3u8 fetched 5h later differs:\n%s\nfirst:\n%s", again, m3u8)
	}

	// One second before expiry everything still works; at expiry nothing does.
	e.now = start.Add(6*time.Hour - time.Second)
	expectM3u8(t, e.fetch(out["url"].(string)), 30)
	expectKey(t, e.fetch(keyURL))
	e.now = e.now.Add(time.Second)
	expectHLSErr(t, e.fetch(out["url"].(string)), http.StatusForbidden, "SIGNATURE_INVALID")
	expectHLSErr(t, e.fetch(keyURL), http.StatusForbidden, "SIGNATURE_INVALID")
}

// A non-member gets no play URL at all. NOT_FOUND comes first: nobody is asked to buy a membership for a
// video that is gone, or told that one they never saved exists.
func TestAC14_NonMemberIsRefused(t *testing.T) {
	e := newEnv(t)
	_, v := e.savedVideo(3)
	u := e.createUser() // never a member
	st, out := e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")

	if st, out := e.save(u.token, fmt.Sprint(e.folderOf(v))); st != http.StatusNoContent {
		t.Fatalf("save %d %v", st, out)
	}
	st, out = e.play(u.token, v)
	expectErr(t, st, out, http.StatusForbidden, "MEMBER_REQUIRED")
	e.setExpiry(u.id, e.now) // a membership that ends this second is over
	w := e.raw(call{method: "GET", path: "/api/v1/videos/" + v + "/play", token: u.token})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "MEMBER_REQUIRED") ||
		strings.Contains(w.Body.String(), "/hls/") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expired member /play = %d %v %s", w.Code, w.Header(), w.Body.String())
	}

	e.exec(`DELETE FROM videos WHERE id = ?`, v)
	st, out = e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

// Membership is read live at every /play (AC15), and only there: a URL issued to a member keeps working
// for its 6h after the membership ends (the accepted grace).
func TestAC15_PlayReadsExpiryEveryTime(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(3)
	issued := e.playURL(u.token, v)
	e.setExpiry(u.id, e.now.Add(-time.Hour))
	st, out := e.play(u.token, v)
	expectErr(t, st, out, http.StatusForbidden, "MEMBER_REQUIRED")
	expectKey(t, e.fetch(keyURLOf(t, expectM3u8(t, e.fetch(issued), 3))))
	e.setExpiry(u.id, e.now.Add(time.Hour))
	e.playURL(u.token, v)
}

// Ban takes effect at once, on URLs already issued too.
func TestRule_BanOnHLS(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(30)
	m3u8URL := e.playURL(u.token, v)
	keyURL := keyURLOf(t, expectM3u8(t, e.fetch(m3u8URL), 30))
	e.exec(`UPDATE users SET status = 2 WHERE id = ?`, u.id)
	expectHLSErr(t, e.fetch(m3u8URL), http.StatusForbidden, "USER_BANNED")
	expectHLSErr(t, e.fetch(keyURL), http.StatusForbidden, "USER_BANNED")
	w := e.raw(call{method: "GET", path: "/api/v1/videos/" + v + "/play", token: u.token})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "USER_BANNED") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("banned /play = %d %v %s", w.Code, w.Header(), w.Body.String())
	}
}

// A video id is only playable through a folder the user saved; everything else is NOT_FOUND.
func TestRule_PlayRequiresSavedPlayableVideo(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(3)
	other := e.createUser()
	e.setExpiry(other.id, e.now.Add(time.Hour))
	_, folder := e.folderWithPost(5)
	unsaved := e.addPlayableVideo(folder, 3)
	transcoding := e.addVideo(folder, "t", 2)
	if st, _ := e.save(other.token, folder); st != http.StatusNoContent {
		t.Fatal("save")
	}

	for _, c := range []struct{ token, video string }{
		{other.token, v},           // someone else's saved folder
		{u.token, unsaved},         // exists, not saved by u
		{other.token, transcoding}, // saved, not playable yet
		{u.token, "999999999"},
		{u.token, "abc"},
	} {
		st, out := e.play(c.token, c.video)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}

	m3u8URL := e.playURL(u.token, v)
	keyURL := keyURLOf(t, expectM3u8(t, e.fetch(m3u8URL), 3))
	// Unsaving stops new plays; the URL already issued plays on, like any 6h URL.
	e.do(call{method: "DELETE", path: "/api/v1/saves/" + fmt.Sprint(e.folderOf(v)), token: u.token})
	st, out := e.play(u.token, v)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	expectM3u8(t, e.fetch(m3u8URL), 3)
	// A deleted video is gone for issued URLs too.
	e.exec(`DELETE FROM videos WHERE id = ?`, v)
	expectHLSErr(t, e.fetch(m3u8URL), http.StatusNotFound, "NOT_FOUND")
	expectHLSErr(t, e.fetch(keyURL), http.StatusNotFound, "NOT_FOUND")
}

func (e *env) folderOf(videoID string) uint64 {
	e.t.Helper()
	var f uint64
	if err := testDB.QueryRow(`SELECT folder_id FROM videos WHERE id = ?`, videoID).Scan(&f); err != nil {
		e.t.Fatal(err)
	}
	return f
}

// Any change to a signed field, a missing field or a forged signature is SIGNATURE_INVALID.
func TestRule_HLSSignature(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(30)
	other, _ := e.savedVideo(3)
	m3u8URL := e.playURL(u.token, v)
	keyURL := keyURLOf(t, expectM3u8(t, e.fetch(m3u8URL), 30))

	otherID := e.addPlayableVideo(fmt.Sprint(e.folderOf(v)), 3)
	otherVideo := strings.Replace(m3u8URL, "/hls/"+v+".m3u8", "/hls/"+otherID+".m3u8", 1)
	for name, bad := range map[string]string{
		"uid":         setQuery(m3u8URL, "uid", other.id),
		"exp":         setQuery(m3u8URL, "exp", strconv.FormatInt(e.now.Add(48*time.Hour).Unix(), 10)),
		"sid":         setQuery(m3u8URL, "sid", "0000000000000000"),
		"no sig":      setQuery(m3u8URL, "sig", ""),
		"no uid":      setQuery(m3u8URL, "uid", ""),
		"other video": otherVideo,
		// A key URL signature does not open the m3u8 of the same video, nor the reverse.
		"key sig on m3u8": setQuery(m3u8URL, "sig", mustQuery(t, keyURL, "sig")),
		"key uid":         setQuery(keyURL, "uid", other.id),
		"key exp":         setQuery(keyURL, "exp", strconv.FormatInt(e.now.Add(48*time.Hour).Unix(), 10)),
		"m3u8 sig on key": setQuery(keyURL, "sig", mustQuery(t, m3u8URL, "sig")),
		"key no sid":      setQuery(keyURL, "sid", ""),
		"key other video": strings.Replace(keyURL, "/hls/"+v+".key", "/hls/"+otherID+".key", 1),
	} {
		t.Run(name, func(t *testing.T) { expectHLSErr(t, e.fetch(bad), http.StatusForbidden, "SIGNATURE_INVALID") })
	}
	// Correctly signed for a uid that does not exist: SIGNATURE_INVALID as well, not NOT_FOUND (contract).
	ghost, sid, exp := "999999999", mustQuery(t, m3u8URL, "sid"), mustQuery(t, m3u8URL, "exp")
	m3u8Key, keyKey := sign.Key(testSignMaster, "m3u8"), sign.Key(testSignMaster, "key")
	// Signed the server's way, or the two checks below would pass on a bad signature alone.
	if uid := mustQuery(t, m3u8URL, "uid"); sign.Sign(m3u8Key, v, uid, sid, exp) != mustQuery(t, m3u8URL, "sig") ||
		sign.Sign(keyKey, v, uid, sid, exp) != mustQuery(t, keyURL, "sig") {
		t.Fatal("the test signs HLS URLs differently from the server")
	}
	q := url.Values{"uid": {ghost}, "sid": {sid}, "exp": {exp}, "sig": {sign.Sign(m3u8Key, v, ghost, sid, exp)}}
	expectHLSErr(t, e.fetch("https://"+driveHost+"/api/v1/hls/"+v+".m3u8?"+q.Encode()), http.StatusForbidden, "SIGNATURE_INVALID")
	q = url.Values{"uid": {ghost}, "sid": {sid}, "exp": {exp}, "sig": {sign.Sign(keyKey, v, ghost, sid, exp)}}
	expectHLSErr(t, e.fetch("https://"+driveHost+"/api/v1/hls/"+v+".key?"+q.Encode()), http.StatusForbidden, "SIGNATURE_INVALID")

	for _, p := range []string{"/api/v1/hls/" + v, "/api/v1/hls/" + v + ".ts", "/api/v1/hls/" + v + ".m3u8x"} {
		expectHLSErr(t, e.fetch("https://"+driveHost+p), http.StatusNotFound, "NOT_FOUND")
	}
}

// setQuery returns raw with one query parameter replaced, or removed when val is "".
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

// /play is an ordinary drive endpoint behind the Origin check; only /hls/ is open to every origin.
func TestRule_PlayChecksOriginHLSDoesNot(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(3)
	st, out := e.do(call{method: "GET", path: "/api/v1/videos/" + v + "/play", token: u.token, origin: "https://player.example"})
	expectErr(t, st, out, http.StatusForbidden, "FORBIDDEN_ORIGIN")
	expectM3u8(t, e.fetch(e.playURL(u.token, v)), 3) // fetch sends a foreign Origin
}

// A playable row without its playlist or key is a broken transcode: 500 (logged), not a silent 404.
func TestRule_BrokenPlayableVideoIsInternal(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(3)
	m3u8URL := e.playURL(u.token, v)
	keyURL := keyURLOf(t, expectM3u8(t, e.fetch(m3u8URL), 3))
	e.exec(`UPDATE videos SET playlist = NULL, enc_key = NULL WHERE id = ?`, v)
	expectHLSErr(t, e.fetch(m3u8URL), http.StatusInternalServerError, "INTERNAL")
	expectHLSErr(t, e.fetch(keyURL), http.StatusInternalServerError, "INTERNAL")
}
