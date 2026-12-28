package main

import (
	"fmt"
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
	return e.do(call{host: findHost, method: method, path: "/api/v1/kols/" + kolID + "/follow", token: token})
}

func (e *env) kolPage(kolID, token string) map[string]any {
	e.t.Helper()
	st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/kols/" + kolID, token: token})
	if st != http.StatusOK {
		e.t.Fatalf("kol page = %d %v", st, out)
	}
	return out
}

// feedOf returns which of the folders mine the feed lists, over all pages. Every test in the database shares it.
func (e *env) feedOf(mine []string, query string) string {
	e.t.Helper()
	var got []string
	for cursor := ""; ; {
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?limit=2" + query + cursor})
		if st != http.StatusOK {
			e.t.Fatalf("feed%s = %d %v", query, st, out)
		}
		for _, id := range folderIDs(out) {
			if slices.Contains(mine, id) {
				got = append(got, id)
			}
		}
		if out["next_cursor"] == nil {
			return strings.Join(got, ",")
		}
		cursor = "&cursor=" + out["next_cursor"].(string)
	}
}

func TestAC23_FeedListsPublishedPostsNewestFirst(t *testing.T) {
	e := newEnv(t)
	a, b := e.newKol(), e.newKol()
	// Created first, published last because its folder gets the newest video: the feed sorts by published_at, not by id.
	late := e.published(a)
	var all, ofA []string
	for i := range 5 {
		k := a
		if i%2 == 1 {
			k = b
		}
		p := e.published(k)
		all = append([]string{p}, all...)
		if k == a {
			ofA = append([]string{p}, ofA...)
		}
		if i != 2 {
			e.now = e.now.Add(time.Second) // posts 2 and 3 share a second: the id breaks the tie
		}
	}
	e.addVideo(late, "newest", 5)
	e.pass(a, late)
	all, ofA = append([]string{late}, all...), append([]string{late}, ofA...)

	// Every other status stays out of both feeds.
	hidden := e.published(a)
	e.hide(a, hidden, true)
	uploading, _ := e.kolPost(a, "u", "", 1, 1)
	processing, _ := e.kolPost(a, "p", "", 2, 1)
	failed, _ := e.kolPost(a, "x", "", 1, 1)
	draft, _ := e.kolPost(a, "d", "t", 0, 0)
	e.exec(`UPDATE posts SET status = 2 WHERE folder_id = ?`, processing["id"])
	e.exec(`UPDATE posts SET status = 3 WHERE folder_id = ?`, failed["id"])
	waiting, refused := e.kolFolder(a, "w"), e.kolFolder(a, "r")
	for _, f := range []string{waiting, refused} {
		e.addVideo(f, "v", 5)
		e.send(a, f)
	}
	e.judge(refused, 0)
	mine := append(slices.Clone(all), hidden, waiting, refused)
	for _, p := range []map[string]any{uploading, processing, failed, draft} {
		mine = append(mine, p["id"].(string))
	}
	if got := e.feedOf(mine, ""); got != strings.Join(all, ",") {
		t.Fatalf("feed %s, want %s", got, strings.Join(all, ","))
	}
	if got := e.feedOf(mine, "&kol_id="+a.id); got != strings.Join(ofA, ",") {
		t.Fatalf("kol feed %s, want %s", got, strings.Join(ofA, ","))
	}
	if got := e.feedIDs("?kol_id=999999999"); got != "" {
		t.Fatalf("unknown kol feed = %s", got)
	}
	for _, q := range []string{"?kol_id=abc", "?kol_id=0", "?cursor=!!", "?cursor=YQ", "?limit=0"} {
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed" + q})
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
	st, out = e.do(call{host: findHost, method: "GET", path: "/api/v1/kols/999999999"})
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
			st, out := e.do(call{host: findHost, method: "GET", path: path, token: bad})
			expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
		}
	}
	// Each user reads their own.
	k2, otherTok := e.newKol(), e.discoverToken(other)
	e.follow("PUT", k.id, tok)
	e.follow("PUT", k2.id, otherTok)
	for token, k := range map[string]kolAccount{tok: k, otherTok: k2} {
		f := e.published(k)
		_, kols := e.do(call{host: findHost, method: "GET", path: reads[0], token: token})
		_, feed := e.do(call{host: findHost, method: "GET", path: reads[1], token: token})
		if fmt.Sprint(rowIDs(kols), folderIDs(feed)) != fmt.Sprint([]string{k.id}, []string{f}) {
			t.Fatalf("follows %v and their posts %v, want %s and %s", rowIDs(kols), folderIDs(feed), k.id, f)
		}
	}
	// A banned user cannot follow or unfollow (rule 5) and reads the KOL page as anonymous.
	e.exec(`UPDATE users SET status = 2 WHERE id = ?`, u.id)
	for _, m := range []string{"PUT", "DELETE"} {
		st, out := e.follow(m, k.id, tok)
		expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	}
	for _, path := range reads {
		st, out := e.do(call{host: findHost, method: "GET", path: path, token: tok})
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
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?cursor=" + cur})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
}

// AC48: 【推荐】 holds every KOL's posts, 【关注】 only those of the KOLs the user follows, both newest first.
func TestAC48_FollowingFeed(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	tok := e.discoverToken(u)
	a, b, c := e.newKol(), e.newKol(), e.newKol()
	post := func(k kolAccount) string {
		e.now = e.now.Add(time.Second)
		return e.published(k)
	}
	a1, b1, c1, a2 := post(a), post(b), post(c), post(a)
	following := func() string {
		t.Helper()
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?following=1", token: tok})
		if st != http.StatusOK {
			t.Fatalf("following = %d %v", st, out)
		}
		return strings.Join(folderIDs(out), ",")
	}
	if got := following(); got != "" {
		t.Fatalf("follows nobody: %s", got)
	}
	e.follow("PUT", a.id, tok)
	e.follow("PUT", b.id, tok)
	if want := a2 + "," + b1 + "," + a1; following() != want {
		t.Fatalf("following = %s, want %s", following(), want)
	}
	if got := e.feedOf([]string{a1, b1, c1, a2}, ""); got != a2+","+c1+","+b1+","+a1 {
		t.Fatalf("everything = %s", got)
	}
	e.follow("DELETE", a.id, tok)
	if got := following(); got != b1 {
		t.Fatalf("after unfollowing = %s, want %s", got, b1)
	}
}

func rowIDs(page map[string]any) []string {
	var out []string
	for _, it := range page["items"].([]any) {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

// folderIDs is what a page of posts is compared by: a post has another id after every edit.
func folderIDs(page map[string]any) []string {
	var out []string
	for _, it := range page["items"].([]any) {
		out = append(out, it.(map[string]any)["folder"].(map[string]any)["id"].(string))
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
		want = append([]string{e.published(k)}, want...)
		if i%3 == 2 {
			e.now = e.now.Add(time.Second) // three posts share each second: the id breaks the tie
		}
	}
	e.pin(a, want[len(want)-1], true) // the oldest; pins count on the KOL's page only
	e.hide(a, e.published(a), true)
	e.kolPost(b, "u", "", 1, 1)
	e.now = e.now.Add(time.Second)
	// A new video brings a post to the top; editing one leaves it where it is.
	top := want[5]
	e.addVideo(top, "new", 5)
	e.pass(b, top)
	e.edit(a, want[0], "again", 0, 0)
	e.pass(a, want[0])
	want = append([]string{top}, slices.Delete(want, 5, 6)...)

	var got []string
	cursor := ""
	for {
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?following=1&limit=2" + cursor, token: tok})
		if st != http.StatusOK {
			t.Fatalf("following = %d %v", st, out)
		}
		got = append(got, folderIDs(out)...)
		if out["next_cursor"] == nil {
			break
		}
		cursor = "&cursor=" + out["next_cursor"].(string)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("pages = %v, want %v", got, want)
	}
	for _, q := range []string{"following=0", "following=", "following=true", "following=1&kol_id=" + a.id} {
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?" + q, token: tok})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if out["error"].(map[string]any)["field"] != "following" {
			t.Fatalf("%s: %v", q, out)
		}
	}
	st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/feed?following=1&cursor=MXwyfDM", token: tok}) // three fields
	expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
}

// AC49: the row of followed KOLs, last followed first.
func TestAC49_FollowedKols(t *testing.T) {
	e := newEnv(t)
	tok := e.discoverToken(e.createUser())
	follows := func() string {
		t.Helper()
		st, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/follows", token: tok})
		if st != http.StatusOK || len(out) != 1 {
			t.Fatalf("follows = %d %v", st, out)
		}
		return strings.Join(rowIDs(out), ",")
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
	_, out := e.do(call{host: findHost, method: "GET", path: "/api/v1/follows", token: tok})
	if k := out["items"].([]any)[1].(map[string]any); len(k) != 4 || k["has_new"] != false || k["id"] != c.id || k["name"] != "新名字" ||
		objectOf(k["avatar_url"]) != "kols/"+c.id+"/a1.bin" {
		t.Fatalf("kol = %v", k)
	}
}
