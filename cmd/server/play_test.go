package main

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

func TestAC13_MemberPlaysFullVideo(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(30)

	if w := e.raw(call{method: "GET", path: "/api/v1/videos/" + v + "/play", token: u.token}); w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("/play Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
	st, out := e.play(u.token, v)
	exp := e.now.Add(6 * time.Hour)
	if st != http.StatusOK || len(out) != 2 || out["expires_at"] != at(exp) { // url and expires_at only
		t.Fatalf("play = %d %v", st, out)
	}
	m3u8 := expectM3u8(t, e.fetch(out["url"].(string)), 30)
	keyURL := keyURLOf(t, m3u8)
	expectKey(t, e.fetch(keyURL))

	// Fetched again later, the playlist renews nothing: its key and its segments end with the window that /play opened.
	start := e.now
	e.now = start.Add(5 * time.Hour)
	if again := expectM3u8(t, e.fetch(out["url"].(string)), 30); again != m3u8 {
		t.Fatalf("m3u8 fetched 5h later differs:\n%s\nfirst:\n%s", again, m3u8)
	}
	e.now = exp.Add(-time.Second)
	expectM3u8(t, e.fetch(out["url"].(string)), 30)
	expectKey(t, e.fetch(keyURL))
	e.now = exp
	expectHLSErr(t, e.fetch(out["url"].(string)), http.StatusForbidden, "SIGNATURE_INVALID")
	expectHLSErr(t, e.fetch(keyURL), http.StatusForbidden, "SIGNATURE_INVALID")
}

// NOT_FOUND comes first: nobody is asked to buy a membership for a video that is gone, or told that one he never saved exists.
func TestAC14_NonMemberIsRefused(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser() // never a member
	id, videos := e.published(k, "v")
	st, out := e.play(u.token, videos[0])
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	e.save(u, id)
	st, out = e.play(u.token, videos[0])
	expectErr(t, st, out, http.StatusForbidden, "MEMBER_REQUIRED")
	e.setExpiry(u.id, e.now) // a membership that ends this second is over
	w := e.raw(call{method: "GET", path: "/api/v1/videos/" + videos[0] + "/play", token: u.token})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "MEMBER_REQUIRED") || strings.Contains(w.Body.String(), "/hls/") {
		t.Fatalf("expired member /play = %d %s", w.Code, w.Body)
	}
	e.kolDo(k, "DELETE", "/videos/"+videos[0], nil, http.StatusNoContent)
	st, out = e.play(u.token, videos[0])
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

// Membership is asked for only when a URL is issued: what is playing already goes on, a ban ends it at once.
func TestRule_BanOnHLS(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(2)
	m3u8URL := e.playURL(u.token, v)
	e.setExpiry(u.id, e.now)
	keyURL := keyURLOf(t, expectM3u8(t, e.fetch(m3u8URL), 2))
	expectKey(t, e.fetch(keyURL))
	e.exec(`UPDATE users SET status = 2 WHERE id = ?`, u.id)
	expectHLSErr(t, e.fetch(m3u8URL), http.StatusForbidden, "USER_BANNED")
	expectHLSErr(t, e.fetch(keyURL), http.StatusForbidden, "USER_BANNED")
	st, out := e.play(u.token, v)
	expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
}

// A video is played only from a folder that the user has saved.
func TestRule_PlayRequiresSavedPlayableVideo(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.setExpiry(u.id, e.now.Add(time.Hour))
	saved, videos := e.published(k, "v", "deleted later")
	_, elsewhere := e.published(k, "not saved")
	e.save(u, saved)
	names := []string{elsewhere[0], "999999999", "abc"}
	for status := post.VideoUploading; status <= post.VideoRefused; status++ {
		if status != post.VideoPassed {
			names = append(names, e.addVideo(k, saved, "v", status))
		}
	}
	for _, v := range names {
		st, out := e.play(u.token, v)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}

	m3u8URL, goneURL := e.playURL(u.token, videos[0]), e.playURL(u.token, videos[1])
	goneKey := keyURLOf(t, expectM3u8(t, e.fetch(goneURL), 2))
	e.kolDo(k, "DELETE", "/videos/"+videos[1], nil, http.StatusNoContent)
	expectHLSErr(t, e.fetch(goneURL), http.StatusNotFound, "NOT_FOUND")
	expectHLSErr(t, e.fetch(goneKey), http.StatusNotFound, "NOT_FOUND")
	// Out of the drive, the folder is not played from any more; a URL that was issued plays on, like any 6h URL.
	e.must(call{method: "DELETE", path: "/api/v1/saves/" + saved, token: u.token}, http.StatusNoContent)
	st, out := e.play(u.token, videos[0])
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	expectM3u8(t, e.fetch(m3u8URL), 2)
}

// Any change to a signed field, a missing field or a forged signature is SIGNATURE_INVALID.
func TestRule_HLSSignature(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(2)
	other, otherVideo := e.savedVideo(2)
	m3u8URL := e.playURL(u.token, v)
	keyURL := keyURLOf(t, expectM3u8(t, e.fetch(m3u8URL), 2))
	tomorrow := strconv.FormatInt(e.now.Add(24*time.Hour).Unix(), 10)
	for name, bad := range map[string]string{
		"uid":             setQuery(m3u8URL, "uid", other.id),
		"exp":             setQuery(m3u8URL, "exp", tomorrow),
		"sid":             setQuery(m3u8URL, "sid", "0000000000000000"),
		"no sig":          setQuery(m3u8URL, "sig", ""),
		"no uid":          setQuery(m3u8URL, "uid", ""),
		"other video":     strings.Replace(m3u8URL, "/hls/"+v, "/hls/"+otherVideo, 1),
		"key sig on m3u8": setQuery(m3u8URL, "sig", mustQuery(t, keyURL, "sig")),
		"key uid":         setQuery(keyURL, "uid", other.id),
		"key exp":         setQuery(keyURL, "exp", tomorrow),
		"key no sid":      setQuery(keyURL, "sid", ""),
		"key other video": strings.Replace(keyURL, "/hls/"+v, "/hls/"+otherVideo, 1),
		"m3u8 sig on key": setQuery(keyURL, "sig", mustQuery(t, m3u8URL, "sig")),
	} {
		t.Run(name, func(t *testing.T) { expectHLSErr(t, e.fetch(bad), http.StatusForbidden, "SIGNATURE_INVALID") })
	}
	// Signed the server's way for a user who does not exist: SIGNATURE_INVALID too, not NOT_FOUND.
	sid, exp := mustQuery(t, m3u8URL, "sid"), mustQuery(t, m3u8URL, "exp")
	for purpose, issued := range map[string]string{"m3u8": m3u8URL, "key": keyURL} {
		signed := func(uid string) string { return sign.Sign(sign.Key(testSignMaster, purpose), v, uid, sid, exp) }
		if signed(u.id) != mustQuery(t, issued, "sig") {
			t.Fatal("the test signs HLS URLs differently from the server")
		}
		ghost := setQuery(setQuery(issued, "uid", "999999999"), "sig", signed("999999999"))
		expectHLSErr(t, e.fetch(ghost), http.StatusForbidden, "SIGNATURE_INVALID")
	}
	for _, name := range []string{v, v + ".ts", v + ".m3u8x"} {
		expectHLSErr(t, e.fetch("https://"+driveHost+"/api/v1/hls/"+name), http.StatusNotFound, "NOT_FOUND")
	}
}

// Only /hls/ is open to every origin; fetch sends a foreign one.
func TestRule_PlayChecksOriginHLSDoesNot(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(2)
	st, out := e.do(call{method: "GET", path: "/api/v1/videos/" + v + "/play", token: u.token, origin: "https://player.example"})
	expectErr(t, st, out, http.StatusForbidden, "FORBIDDEN_ORIGIN")
	expectM3u8(t, e.fetch(e.playURL(u.token, v)), 2)
}

// A video that passed without its playlist or key is a broken transcode: 500 and in the log, not a silent 404.
func TestRule_BrokenPlayableVideoIsInternal(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(2)
	m3u8URL := e.playURL(u.token, v)
	keyURL := keyURLOf(t, expectM3u8(t, e.fetch(m3u8URL), 2))
	e.exec(`UPDATE videos SET playlist = NULL, enc_key = NULL WHERE id = ?`, v)
	expectHLSErr(t, e.fetch(m3u8URL), http.StatusInternalServerError, "INTERNAL")
	expectHLSErr(t, e.fetch(keyURL), http.StatusInternalServerError, "INTERNAL")
}

// officeFilm asks a back office for the playlist and the key of a video.
func (e *env) officeFilm(office, token, video string) (list, key *httptest.ResponseRecorder) {
	e.t.Helper()
	path := "/api/v1/" + office + "/hls/" + video
	return e.raw(call{method: "GET", path: path + ".m3u8", token: token}), e.raw(call{method: "GET", path: path + ".key", token: token})
}

// expectOfficePlays checks what a player gets there for a video of two segments.
func (e *env) expectOfficePlays(office, host, token, video string) {
	e.t.Helper()
	list, key := e.officeFilm(office, token, video)
	if list.Code != http.StatusOK || list.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" || list.Header().Get("Cache-Control") != "no-store" {
		e.t.Fatalf("m3u8 = %d %v %s", list.Code, list.Header(), list.Body)
	}
	if got, want := keyURLOf(e.t, list.Body.String()), "https://"+host+"/api/v1/"+office+"/hls/"+video+".key"; got != want {
		e.t.Fatalf("key at %s, want %s", got, want)
	}
	segments := segmentsOf(list.Body.String())
	if len(segments) != 2 {
		e.t.Fatalf("segments %v", segments)
	}
	for n, got := range segments {
		if want := media.SegmentURL(videoHost, "cdnkey", e.parseUint(video), n, e.now.Add(6*time.Hour)); got != want {
			e.t.Fatalf("segment %s, want %s", got, want)
		}
	}
	if key.Code != http.StatusOK || key.Body.String() != string(testHLSKey) || key.Header().Get("Cache-Control") != "no-store" {
		e.t.Fatalf("key = %d %v %q", key.Code, key.Header(), key.Body)
	}
}

func (e *env) expectOfficeRefuses(office, token, video string, want int) {
	e.t.Helper()
	if list, key := e.officeFilm(office, token, video); list.Code != want || key.Code != want {
		e.t.Fatalf("video %s in %s: m3u8 %d, key %d, want %d", video, office, list.Code, key.Code, want)
	}
}

// AC103: reviewers play what they judge without saving it and without a membership. Users play none of it before it passes.
func TestAC103_ReviewHls(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(2)
	reviewer := e.anyReviewer()
	for status := post.VideoUploading; status <= post.VideoRefused; status++ {
		e.becomes(v, status)
		if status == post.VideoPassed || status == post.VideoFresh || status == post.VideoRefused {
			e.expectOfficePlays("review", reviewHost, reviewer.token, v)
		} else {
			e.expectOfficeRefuses("review", reviewer.token, v, http.StatusNotFound)
		}
		want := http.StatusNotFound
		if status == post.VideoPassed {
			want = http.StatusOK
		}
		if st, out := e.play(u.token, v); st != want {
			t.Fatalf("status %d: a saver plays it: %d %v", status, st, out)
		}
	}
	for _, token := range []string{"", u.token, e.newKol().token, e.newStaff("admin").token} {
		e.expectOfficeRefuses("review", token, v, http.StatusUnauthorized)
	}
	for _, name := range []string{"x", "", "999999999"} {
		e.expectOfficeRefuses("review", reviewer.token, name, http.StatusNotFound)
	}
	for _, name := range []string{v, v + ".ts"} {
		e.desk("GET", "/hls/"+name, nil, http.StatusNotFound)
	}
}

func TestAC126_KolPlaysOnlyOwn(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	id := e.kolFolder(k, "f")
	v := e.addVideo(k, id, "v", post.VideoFresh)
	for status := post.VideoUploading; status <= post.VideoRefused; status++ {
		e.becomes(v, status)
		if status == post.VideoPassed || status == post.VideoFresh || status == post.VideoRefused {
			e.expectOfficePlays("kol", kolHost, k.token, v)
		} else {
			e.expectOfficeRefuses("kol", k.token, v, http.StatusNotFound)
		}
		e.expectOfficeRefuses("kol", other.token, v, http.StatusNotFound)
	}
	e.expectOfficeRefuses("kol", "", v, http.StatusUnauthorized)
	e.expectOfficeRefuses("kol", e.anyReviewer().token, v, http.StatusUnauthorized)
	e.staffDo("admin", e.newStaff("admin"), "PUT", "/kols/"+k.id+"/stopped", map[string]any{"stopped": true}, http.StatusNoContent)
	e.expectOfficeRefuses("kol", k.token, v, http.StatusUnauthorized)
}
