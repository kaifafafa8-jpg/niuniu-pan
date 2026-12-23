package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// M5 discover domain: feed, KOL page, follows.

func (e *env) discoverToken(u account) string {
	e.t.Helper()
	_, me := e.me(u.token)
	return me["discover_token"].(string)
}

func (e *env) follow(method, kolID, token string) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{host: discoverHost, method: method, path: "/api/v1/kols/" + kolID + "/follow", token: token})
}

func (e *env) kolPage(kolID, token string) map[string]any {
	e.t.Helper()
	st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/kols/" + kolID, token: token})
	if st != http.StatusOK {
		e.t.Fatalf("kol page = %d %v", st, out)
	}
	return out
}

func TestAC23_FeedListsPublishedPostsNewestFirst(t *testing.T) {
	e := newEnv(t)
	a, b := e.newKol(), e.newKol()
	// Created first, published last (an image post whose last image arrives late): the feed sorts by
	// published_at, not by id.
	late, _ := e.kolPost(a, e.kolFolder(a, "late"), "", 1, 1)
	var all, ofA []string
	for i := range 5 {
		k := a
		if i%2 == 1 {
			k = b
		}
		p, _ := e.kolPost(k, e.kolFolder(k, "f"), "t", 0, 0)
		all = append([]string{p["id"].(string)}, all...)
		if k == a {
			ofA = append([]string{p["id"].(string)}, ofA...)
		}
		if i != 2 {
			e.now = e.now.Add(time.Second) // posts 2 and 3 share a second: the id breaks the tie
		}
	}
	e.exec(`UPDATE posts SET status = 5, published_at = ? WHERE id = ?`, e.now, late["id"]) // as the transcoder publishes
	all, ofA = append([]string{late["id"].(string)}, all...), append([]string{late["id"].(string)}, ofA...)

	// Every other status stays out of both feeds.
	hidden, _ := e.kolPost(a, e.kolFolder(a, "h"), "t", 0, 0)
	e.kolDo(a, "PUT", "/posts/"+hidden["id"].(string)+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
	uploading, _ := e.kolPost(a, e.kolFolder(a, "u"), "", 1, 1)
	processing, _ := e.kolPost(a, e.kolFolder(a, "p"), "", 2, 1)
	failed, _ := e.kolPost(a, e.kolFolder(a, "x"), "", 1, 1)
	e.exec(`UPDATE posts SET status = 2 WHERE id = ?`, processing["id"])
	e.exec(`UPDATE posts SET status = 3 WHERE id = ?`, failed["id"])
	excluded := map[string]bool{}
	for _, p := range []map[string]any{hidden, uploading, processing, failed} {
		excluded[p["id"].(string)] = true
	}

	// The feed is shared by every test in the database, so only this test's posts are compared, over
	// every page.
	mine := map[string]bool{}
	for _, id := range all {
		mine[id] = true
	}
	page := func(query string) string {
		var got []string
		cursor := ""
		for {
			st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/feed?limit=2" + query + cursor})
			if st != http.StatusOK {
				t.Fatalf("feed = %d %v", st, out)
			}
			for _, it := range out["items"].([]any) {
				id := it.(map[string]any)["id"].(string)
				if excluded[id] {
					t.Fatalf("feed%s lists post %s, which is not published", query, id)
				}
				if mine[id] {
					got = append(got, id)
				}
			}
			if out["next_cursor"] == nil {
				return strings.Join(got, ",")
			}
			cursor = "&cursor=" + out["next_cursor"].(string)
		}
	}
	if got := page(""); got != strings.Join(all, ",") {
		t.Fatalf("feed %s, want %s", got, strings.Join(all, ","))
	}
	if got := page("&kol_id=" + a.id); got != strings.Join(ofA, ",") {
		t.Fatalf("kol feed %s, want %s", got, strings.Join(ofA, ","))
	}
	if got := e.feedIDs("?kol_id=999999999"); got != "" {
		t.Fatalf("unknown kol feed = %s", got)
	}
	for _, q := range []string{"?kol_id=abc", "?kol_id=0", "?cursor=!!", "?cursor=YQ", "?limit=0"} {
		st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/feed" + q})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
}

func TestAC27_FollowChangesFans(t *testing.T) {
	e := newEnv(t)
	k := e.newKol() // fans_base 7
	u, v := e.createUser(), e.createUser()
	tu, tv := e.discoverToken(u), e.discoverToken(v)
	if p := e.kolPage(k.id, ""); p["fans"] != 7.0 || p["followed"] != false || p["name"] != "KOL "+k.account || p["bio"] != "" {
		t.Fatalf("anonymous page = %v", p)
	}
	for range 2 { // following twice is still one follow
		if st, out := e.follow("PUT", k.id, tu); st != http.StatusNoContent {
			t.Fatalf("follow = %d %v", st, out)
		}
	}
	e.follow("PUT", k.id, tv)
	if p := e.kolPage(k.id, tu); p["fans"] != 9.0 || p["followed"] != true {
		t.Fatalf("after follows = %v", p)
	}
	if me := e.kolDo(k, "GET", "/me", nil, http.StatusOK); me["fans"] != 9.0 {
		t.Fatalf("kol sees fans %v", me["fans"])
	}
	for range 2 {
		if st, out := e.follow("DELETE", k.id, tu); st != http.StatusNoContent {
			t.Fatalf("unfollow = %d %v", st, out)
		}
	}
	if p := e.kolPage(k.id, tu); p["fans"] != 8.0 || p["followed"] != false {
		t.Fatalf("after unfollow = %v", p)
	}
	st, out := e.follow("PUT", "999999999", tu)
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	st, out = e.do(call{host: discoverHost, method: "GET", path: "/api/v1/kols/999999999"})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	if st, _ := e.follow("DELETE", "999999999", tu); st != http.StatusNoContent {
		t.Fatalf("unfollow of nothing = %d", st)
	}
}

func TestRule_DiscoverTokenScope(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	u := e.createUser()
	tok := e.discoverToken(u)
	// On the drive domain a discover_token is no credential at all.
	st, out := e.me(tok)
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	st, out = e.save(tok, "1")
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	// On the discover domain only a valid discover_token follows; the session token does not.
	uid, sig, _ := strings.Cut(tok, ".")
	other := e.createUser()
	for _, bad := range []string{"", u.token, uid + ".", other.id + "." + sig, "x." + sign.Sign(sign.Key(testSignMaster, "discover"), "x"),
		uid + "." + sign.Sign(sign.Key(testSignMaster, "upload"), uid)} {
		st, out := e.follow("PUT", k.id, bad)
		expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	}
	// The two reads need it as well.
	reads := []string{"/api/v1/follows", "/api/v1/feed?following=1"}
	for _, path := range reads {
		for _, bad := range []string{"", u.token, uid + ".", other.id + "." + sig} {
			st, out := e.do(call{host: discoverHost, method: "GET", path: path, token: bad})
			expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
		}
	}
	// Each user reads their own.
	k2, otherTok := e.newKol(), e.discoverToken(other)
	e.follow("PUT", k.id, tok)
	e.follow("PUT", k2.id, otherTok)
	for token, k := range map[string]kolAccount{tok: k, otherTok: k2} {
		p, _ := e.kolPost(k, e.kolFolder(k, "f"), "t", 0, 0)
		for i, want := range []string{k.id, p["id"].(string)} {
			_, out := e.do(call{host: discoverHost, method: "GET", path: reads[i], token: token})
			if got := strings.Join(postIDs(out), ","); got != want {
				t.Fatalf("%s = %s, want %s", reads[i], got, want)
			}
		}
	}
	// A banned user cannot follow or unfollow (rule 5) and reads the KOL page as anonymous.
	e.exec(`UPDATE users SET status = 2 WHERE id = ?`, u.id)
	for _, m := range []string{"PUT", "DELETE"} {
		st, out := e.follow(m, k.id, tok)
		expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	}
	for _, path := range reads {
		st, out := e.do(call{host: discoverHost, method: "GET", path: path, token: tok})
		expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	}
	if p := e.kolPage(k.id, tok); p["followed"] != false || p["fans"] != 8.0 {
		t.Fatalf("banned user's page = %v", p)
	}
	if p := e.kolPage(k.id, "garbage"); p["followed"] != false {
		t.Fatalf("invalid token page = %v", p)
	}
}

// Bad discover tokens spend the IP's shared 401 budget like every other 401.
func TestRule_RateLimitBadDiscoverTokens(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for range 30 {
		e.follow("PUT", k.id, "bogus")
	}
	st, out := e.follow("PUT", k.id, "bogus")
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	u := e.createUser()
	if st, _ := e.follow("PUT", k.id, e.discoverToken(u)); st != http.StatusNoContent {
		t.Fatalf("valid token limited: %d", st)
	}
}

// A well-formed feed cursor outside DATETIME's range is a bad argument, as on /saves, not a 500.
func TestRule_FeedCursorOutOfRange(t *testing.T) {
	e := newEnv(t)
	// "99999999999999|1", "-1|1", "253402300800|1" (one second past 9999-12-31)
	for _, cur := range []string{"OTk5OTk5OTk5OTk5OTl8MQ", "LTF8MQ", "MjUzNDAyMzAwODAwfDE"} {
		st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/feed?cursor=" + cur})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
}

// AC48: 【推荐】 holds every KOL's posts, 【关注】 only those of the KOLs the user follows, both newest first.
func TestAC48_FollowingFeed(t *testing.T) {
	e := newEnv(t)
	e.now = e.now.Add(365 * 24 * time.Hour) // after the posts of all other tests, which share the database
	u := e.createUser()
	tok := e.discoverToken(u)
	a, b, c := e.newKol(), e.newKol(), e.newKol()
	post := func(k kolAccount) string {
		e.now = e.now.Add(time.Second)
		p, _ := e.kolPost(k, e.kolFolder(k, "f"), "t", 0, 0)
		return p["id"].(string)
	}
	a1, b1, c1, a2 := post(a), post(b), post(c), post(a)
	following := func() string {
		t.Helper()
		st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/feed?following=1", token: tok})
		if st != http.StatusOK {
			t.Fatalf("following = %d %v", st, out)
		}
		return strings.Join(postIDs(out), ",")
	}
	if got := following(); got != "" {
		t.Fatalf("follows nobody: %s", got)
	}
	e.follow("PUT", a.id, tok)
	e.follow("PUT", b.id, tok)
	if want := a2 + "," + b1 + "," + a1; following() != want {
		t.Fatalf("following = %s, want %s", following(), want)
	}
	if got := e.feedIDs("?limit=4"); got != a2+","+c1+","+b1+","+a1 {
		t.Fatalf("everything = %s", got)
	}
	e.follow("DELETE", a.id, tok)
	if got := following(); got != b1 {
		t.Fatalf("after unfollowing = %s, want %s", got, b1)
	}
}

func postIDs(page map[string]any) []string {
	var out []string
	for _, it := range page["items"].([]any) {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func TestRule_FollowingFeed(t *testing.T) {
	e := newEnv(t)
	tok := e.discoverToken(e.createUser())
	a, b := e.newKol(), e.newKol()
	e.follow("PUT", a.id, tok)
	e.follow("PUT", b.id, tok)
	var want []string
	for i := range 7 {
		k := []kolAccount{a, b}[i%2]
		p, _ := e.kolPost(k, e.kolFolder(k, "f"), "t", 0, 0)
		want = append([]string{p["id"].(string)}, want...)
		if i%3 == 2 {
			e.now = e.now.Add(time.Second) // three posts share each second: the id breaks the tie
		}
	}
	e.pin(a, want[len(want)-1], true) // the oldest; pins count on the KOL's page only
	hidden, _ := e.kolPost(a, e.kolFolder(a, "h"), "t", 0, 0)
	e.kolDo(a, "PUT", "/posts/"+hidden["id"].(string)+"/hidden", map[string]bool{"hidden": true}, http.StatusOK)
	e.kolPost(b, e.kolFolder(b, "u"), "", 1, 1)
	e.now = e.now.Add(time.Second)
	again := want[5] // edited, so published anew, under the id it had
	e.edit(b, again, "again", 0, 0)
	want = append([]string{again}, slices.Delete(want, 5, 6)...)

	var got []string
	cursor := ""
	for {
		st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/feed?following=1&limit=2" + cursor, token: tok})
		if st != http.StatusOK {
			t.Fatalf("following = %d %v", st, out)
		}
		got = append(got, postIDs(out)...)
		if out["next_cursor"] == nil {
			break
		}
		cursor = "&cursor=" + out["next_cursor"].(string)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("pages = %v, want %v", got, want)
	}
	for _, q := range []string{"following=0", "following=", "following=true", "following=1&kol_id=" + a.id} {
		st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/feed?" + q, token: tok})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if out["error"].(map[string]any)["field"] != "following" {
			t.Fatalf("%s: %v", q, out)
		}
	}
	st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/feed?following=1&cursor=MXwyfDM", token: tok}) // three fields
	expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
}

// AC49: the row of followed KOLs, last followed first.
func TestAC49_FollowedKols(t *testing.T) {
	e := newEnv(t)
	tok := e.discoverToken(e.createUser())
	follows := func() string {
		t.Helper()
		st, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/follows", token: tok})
		if st != http.StatusOK || len(out) != 1 {
			t.Fatalf("follows = %d %v", st, out)
		}
		return strings.Join(postIDs(out), ",")
	}
	if got := follows(); got != "" {
		t.Fatalf("nobody followed yet: %s", got)
	}
	a, b, c := e.newKol(), e.newKol(), e.newKol()
	for _, id := range []string{c.id, a.id, b.id, c.id} { // the second time c is followed already: it stays where it is
		e.now = e.now.Add(time.Second)
		e.follow("PUT", id, tok)
	}
	if want := b.id + "," + a.id + "," + c.id; follows() != want {
		t.Fatalf("follows = %s, want %s", follows(), want)
	}
	e.follow("DELETE", b.id, tok)
	e.exec(`UPDATE kols SET avatar_key = 'a1', name = '新名字' WHERE id = ?`, c.id)
	_, out := e.do(call{host: discoverHost, method: "GET", path: "/api/v1/follows", token: tok})
	if k := out["items"].([]any)[1].(map[string]any); len(k) != 3 || k["id"] != c.id || k["name"] != "新名字" ||
		k["avatar_url"] != "https://"+staticHost+"/kols/"+c.id+"/a1.webp" {
		t.Fatalf("kol = %v", k)
	}
}
