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

// find is a GET in discover; token may be "".
func find(path, token string) call {
	return call{host: findHost, method: "GET", path: "/api/v1" + path, token: token}
}

func (e *env) unfollow(u account, k kolAccount) {
	e.t.Helper()
	e.must(call{host: findHost, method: "DELETE", path: "/api/v1/kols/" + k.id + "/follow", token: e.discoverToken(u)}, http.StatusNoContent)
}

// graded makes a post that has passed with this grade.
func (e *env) graded(k kolAccount, grade int) string {
	e.t.Helper()
	id := e.kolFolder(k, "f")
	e.addVideo(k, id, "v", post.VideoFresh)
	e.send(k, id)
	e.judge(id, grade, nil)
	return id
}

// stop is 停用 in the admin office, and 恢复.
func (e *env) stop(k kolAccount, stopped, hidePosts bool) {
	e.t.Helper()
	e.staffDo("admin", e.newStaff("admin"), "PUT", "/kols/"+k.id+"/stopped", map[string]any{"stopped": stopped, "hide_posts": hidePosts}, http.StatusNoContent)
}

func TestAC23_FeedListsPublishedPostsNewestFirst(t *testing.T) {
	e := newEnv(t)
	a, b := e.newKol(), e.newKol()
	late, _ := e.published(a, "v") // the first of all, until it gets the newest video
	var all, ofA []string
	for i := range 5 {
		k := []kolAccount{a, b}[i%2]
		id, _ := e.published(k, "v")
		all = append([]string{id}, all...)
		if k == a {
			ofA = append([]string{id}, ofA...)
		}
		if i != 2 {
			e.now = e.now.Add(time.Second) // two share a second: the later id goes first
		}
	}
	e.addVideo(a, late, "newest", post.VideoFresh)
	e.pass(a, late)
	all, ofA = append([]string{late}, all...), append([]string{late}, ofA...)

	draft, waiting, refused := e.kolFolder(a, "draft"), e.kolFolder(a, "waiting"), e.kolFolder(a, "refused")
	for _, id := range []string{waiting, refused} {
		e.addVideo(a, id, "v", post.VideoFresh)
		e.send(a, id)
	}
	e.judge(refused, 0, nil)
	hidden, _ := e.published(a, "v")
	e.hide(a, hidden, true)
	down, _ := e.published(a, "v")
	e.takeDown(down)
	stopped := e.newKol()
	ofStopped, _ := e.published(stopped, "v")
	e.stop(stopped, true, true)
	if got := e.recommended(append(slices.Clone(all), draft, waiting, refused, hidden, down, ofStopped)...); got != strings.Join(all, ",") {
		t.Fatalf("推荐 %s, want %v", got, all)
	}
	if got := ids(e.kolFeed(a), "id"); got != strings.Join(ofA, ",") {
		t.Fatalf("the KOL's page %s, want %v", got, ofA)
	}
	if got := e.kolFeed(stopped); len(got) != 0 {
		t.Fatalf("a stopped KOL, his posts hidden: %v", got)
	}
	if got := e.feed("&kol_id=999999999", ""); len(got) != 0 {
		t.Fatalf("a KOL who is not there: %v", got)
	}
	for _, bad := range []string{"abc", "0", "", "-1"} {
		e.refused(find("/feed?kol_id="+bad, ""), "kol_id")
	}

	// A film has its picture in front and no others.
	p, _ := e.kolPost(b, "f", "", 2, 1)
	id := p["id"].(string)
	e.addVideo(b, id, "v", post.VideoFresh)
	e.fill(id)
	e.pass(b, id)
	film := e.kolFeed(b)[0]
	object := objectOf(film["video_url"])
	if film["id"] != id || film["media_type"] != 2.0 || object != "posts/"+id+"/"+string(e.static.Get(object))+".mp4" ||
		string(e.picture(film["video_poster_url"])) != "poster" ||
		fmt.Sprint(film["image_urls"], film["image_small_urls"], film["media_sizes"]) != "[] [] [map[height:10 width:100]]" {
		t.Fatalf("film = %v", film)
	}
}

func TestAC27_FollowChangesFans(t *testing.T) {
	e := newEnv(t)
	k := e.newKol() // fans_base 7
	u, v := e.createUser(), e.createUser()
	want := map[string]any{"id": k.id, "name": "KOL " + k.account, "avatar_url": nil, "bio": "", "fans": 7.0, "followed": false, "kinds": []any{}}
	expect := func(u account, fans float64, followed bool) {
		t.Helper()
		want["fans"], want["followed"] = fans, followed
		if p := e.kolPage(u, k); fmt.Sprint(p) != fmt.Sprint(want) {
			t.Fatalf("page %v, want %v", p, want)
		}
	}
	expect(account{}, 7, false)
	e.follow(u, k)
	e.follow(u, k) // twice is still one follow
	e.follow(v, k)
	expect(u, 9, true)
	expect(account{}, 9, false)
	if me := e.kolDo(k, "GET", "/me", nil, http.StatusOK); me["fans"] != 9.0 {
		t.Fatalf("the KOL sees %v fans", me["fans"])
	}
	e.unfollow(u, k)
	e.unfollow(u, k)
	expect(u, 8, false)
	for _, id := range []string{"999999999", "abc"} {
		e.must(find("/kols/"+id, ""), http.StatusNotFound)
		e.must(call{host: findHost, method: "PUT", path: "/api/v1/kols/" + id + "/follow", token: e.discoverToken(u)}, http.StatusNotFound)
	}
	e.unfollow(u, kolAccount{id: "999999999"})
}

// AC143: the tabs of a KOL's page are the kinds that he has there now. Paid posts have an order of their own, the others that
// of the page.
func TestAC143_TabsOfKolPage(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	var free, paid []string
	for range 3 {
		e.now = e.now.Add(time.Second)
		one, _ := e.published(k, "v")
		two, _ := e.onSale(k, "v")
		free, paid = append(free, one), append(paid, two)
	}
	e.now = e.now.Add(time.Second)
	plain := e.plainPost(k, "text")
	e.pass(k, plain)
	e.pin(k, free[0], true)
	e.pin(k, paid[0], true)
	expect := func(when, kinds string, all, ofFree, ofPaid []string) {
		t.Helper()
		tabs := e.kolPage(account{}, k)["kinds"].([]any) // in no order
		slices.SortFunc(tabs, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		if got := fmt.Sprint(tabs); got != kinds {
			t.Fatalf("%s: the page has %s, want %s", when, got, kinds)
		}
		for query, want := range map[string][]string{"": all, "&kind=resource": ofFree, "&kind=paid": ofPaid} {
			if got := ids(e.feed("&kol_id="+k.id+query, ""), "id"); got != strings.Join(want, ",") {
				t.Fatalf("%s, %q: %s, want %v", when, query, got, want)
			}
		}
	}
	shelf := []string{paid[2], paid[1], paid[0]}
	expect("all kinds", "[paid plain resource]", []string{paid[0], free[0], plain, paid[2], free[2], paid[1], free[1]}, []string{free[0], free[2], free[1]}, shelf)
	for _, id := range append(free, plain) {
		e.hide(k, id, true)
	}
	expect("only paid ones", "[paid]", []string{paid[0], paid[2], paid[1]}, nil, shelf)
	for _, id := range paid {
		e.takeDown(id)
	}
	e.hide(k, plain, false)
	expect("only a plain one", "[plain]", []string{plain}, nil, nil)
	for _, query := range []string{"?kind=paid", "?kol_id=" + k.id + "&kind=plain", "?kol_id=" + k.id + "&kind=x", "?kol_id=" + k.id + "&kind="} {
		e.refused(find("/feed"+query, ""), "kind")
	}
}

func TestRule_DiscoverTokenScope(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.createUser()
	u := e.createUser()
	token := e.discoverToken(u)
	// On the drive domain it is no credential at all.
	for _, c := range []call{{method: "GET", path: "/api/v1/me"}, {method: "GET", path: "/api/v1/saves"},
		{method: "POST", path: "/api/v1/saves", body: map[string]string{"folder_id": "1"}}} {
		c.token = token
		st, out := e.do(c)
		expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	}
	// In discover four calls need one, and nothing else is one.
	needs := []call{find("/follows", ""), find("/feed?following=1", ""),
		{host: findHost, method: "PUT", path: "/api/v1/kols/" + k.id + "/follow"}, {host: findHost, method: "DELETE", path: "/api/v1/kols/" + k.id + "/follow"}}
	uid, sig, _ := strings.Cut(token, ".")
	for n, c := range needs {
		c.ip = fmt.Sprint("10.40.0.", n) // 401s are counted by address
		for _, bad := range []string{"", u.token, uid + ".", other.id + "." + sig, "x." + sign.Sign(sign.Key(testSignMaster, "discover"), "x"),
			"999999999." + sign.Sign(sign.Key(testSignMaster, "discover"), "999999999"), uid + "." + sign.Sign(sign.Key(testSignMaster, "upload"), uid)} {
			c.token = bad
			st, out := e.do(c)
			expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
		}
	}
	// Everybody reads his own.
	e.follow(u, k)
	mine, _ := e.published(k, "v")
	theirs := e.newKol()
	e.follow(other, theirs)
	e.published(theirs, "v")
	if kols, posts := ids(items(e.must(find("/follows", token), http.StatusOK)), "id"), ids(e.feed("&following=1", token), "id"); kols != k.id || posts != mine {
		t.Fatalf("follows %s and sees %s, want %s and %s", kols, posts, k.id, mine)
	}
	e.save(u, mine)
	owned := func(token string, want bool) {
		t.Helper()
		if p := e.feed("&kol_id="+k.id, token)[0]; p["owned"] != want {
			t.Fatalf("with the token %q it says %v", token, p)
		}
	}
	owned(token, true)
	owned(e.discoverToken(other), false)
	// A banned user does nothing with it, and reads a KOL's page as anybody else, like somebody whose token is broken.
	e.exec(`UPDATE users SET status = 2 WHERE id = ?`, u.id)
	for _, c := range needs {
		c.token = token
		st, out := e.do(c)
		expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	}
	for _, token := range []string{token, "garbage", u.token} {
		if p := e.must(find("/kols/"+k.id, token), http.StatusOK); p["followed"] != false || p["fans"] != 8.0 {
			t.Fatalf("with the token %q the page is %v", token, p)
		}
		owned(token, false)
	}
}

// Bad discover tokens spend the address's budget of 401s, like all others; a good one is never held up by it.
func TestRule_RateLimitBadDiscoverTokens(t *testing.T) {
	e := newEnv(t)
	for range 30 {
		e.must(find("/follows", "bogus"), http.StatusUnauthorized)
	}
	st, out := e.do(find("/follows", "bogus"))
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	e.follow(e.createUser(), e.newKol())
}

func TestAC48_FollowingFeed(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	token := e.discoverToken(u)
	a, b, c := e.newKol(), e.newKol(), e.newKol()
	var id []string
	for _, k := range []kolAccount{a, b, c, a} {
		e.now = e.now.Add(time.Second)
		one, _ := e.published(k, "v")
		id = append(id, one)
	}
	following := func(want ...string) {
		t.Helper()
		if got := ids(e.feed("&following=1", token), "id"); got != strings.Join(want, ",") {
			t.Fatalf("关注 %s, want %v", got, want)
		}
	}
	following()
	e.follow(u, a)
	e.follow(u, b)
	following(id[3], id[1], id[0])
	if got := e.recommended(id...); got != id[3]+","+id[2]+","+id[1]+","+id[0] {
		t.Fatalf("推荐 %s, want the four of %v", got, id)
	}
	e.unfollow(u, a)
	following(id[1])
}

// The row of followed KOLs is not paged: the page needs all of them for its buttons.
func TestAC49_FollowedKols(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	follows := func(want ...kolAccount) {
		t.Helper()
		out := e.must(find("/follows", e.discoverToken(u)), http.StatusOK)
		var names []string
		for _, k := range want {
			names = append(names, k.id)
		}
		if got := ids(items(out), "id"); got != strings.Join(names, ",") || len(out) != 1 {
			t.Fatalf("follows %v, want %v", out, names)
		}
	}
	follows()
	a, b, c := e.newKol(), e.newKol(), e.newKol()
	for _, k := range []kolAccount{c, a, b, c} { // c is followed already the second time: it stays where it is
		e.now = e.now.Add(time.Second)
		e.follow(u, k)
	}
	follows(b, a, c)
	e.unfollow(u, b)
	follows(a, c)
	e.exec(`UPDATE kols SET avatar_key = 'a1', name = '新名字' WHERE id = ?`, c.id)
	k := items(e.must(find("/follows", e.discoverToken(u)), http.StatusOK))[1]
	want := map[string]any{"id": c.id, "name": "新名字", "avatar_url": k["avatar_url"], "has_new": false}
	if fmt.Sprint(k) != fmt.Sprint(want) || objectOf(k["avatar_url"]) != "kols/"+c.id+"/a1.bin" {
		t.Fatalf("kol = %v", k)
	}
}

// Neither pins nor grades count here, only when a post was published.
func TestRule_FollowingFeed(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	token := e.discoverToken(u)
	a, b, stopped := e.newKol(), e.newKol(), e.newKol()
	for _, k := range []kolAccount{a, b, stopped} {
		e.follow(u, k)
	}
	var want []string
	for i := range 7 {
		want = append([]string{e.graded([]kolAccount{a, b}[i%2], 1+i%3)}, want...)
		e.graded(stopped, 1)
		if i%3 == 2 {
			e.now = e.now.Add(time.Hour)
		}
	}
	e.stop(stopped, true, true)
	e.pin(a, want[len(want)-1], true) // the oldest
	e.hide(a, e.graded(a, 3), true)
	e.kolFolder(b, "draft")
	for limit := range 8 {
		if got := ids(e.walk(find("/feed?following=1", token), limit+1), "id"); got != strings.Join(want, ",") {
			t.Fatalf("%d to a page: %s, want %v", limit+1, got, want)
		}
	}
	for _, q := range []string{"following=0", "following=", "following=true", "following=1&kol_id=" + a.id} {
		e.refused(find("/feed?"+q, token), "following")
	}
}

// A KOL's page read in parts of any size is the page read at once: every post once, in the same order.
func TestRule_PinnedFeedPaging(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	var id []string
	for i := range 7 {
		if i%2 == 0 {
			e.now = e.now.Add(time.Minute) // some posts share their publish time
		}
		one, _ := e.published(k, "v")
		id = append(id, one)
	}
	check := func(when string, order ...int) {
		t.Helper()
		var want []string
		for _, n := range order {
			want = append(want, id[n])
		}
		for limit := 1; limit <= 8; limit++ {
			if got := ids(e.walk(find("/feed?kol_id="+k.id, ""), limit), "id"); got != strings.Join(want, ",") {
				t.Fatalf("%s, %d to a page: %s, want %v", when, limit, got, want)
			}
		}
	}
	check("no pins", 6, 5, 4, 3, 2, 1, 0)
	for _, n := range []int{5, 0, 3} {
		e.now = e.now.Add(time.Second)
		e.pin(k, id[n], true)
	}
	check("three pins", 3, 0, 5, 6, 4, 2, 1)
	e.hide(k, id[0], true)
	check("one of them hidden", 3, 5, 6, 4, 2, 1)
	e.now = e.now.Add(time.Second)
	for _, n := range []int{1, 2, 4, 6} {
		e.pin(k, id[n], true) // in one moment: the publish time decides
	}
	check("nothing but pins", 6, 4, 2, 1, 3, 5)
}

func TestAC96_RankFeedPaging(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.follow(u, k)
	e.now = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) // later than all other tests, so that these posts are the first pages
	start := e.now
	id := map[int]string{} // by the hour they were published in
	for _, c := range []struct{ hour, grade int }{{0, 2}, {1, 1}, {2, 3}, {3, 2}, {6, 2}, {9, 1}, {11, 2}, {13, 2}} {
		e.now = start.Add(time.Duration(c.hour) * time.Hour)
		id[c.hour] = e.graded(k, c.grade)
	}
	order := func(hours ...int) string {
		var out []string
		for _, hour := range hours {
			out = append(out, id[hour])
		}
		return strings.Join(out, ",")
	}
	mine := func(posts []map[string]any) string {
		return ids(slices.DeleteFunc(posts, func(p map[string]any) bool { return p["published_at"].(string) < "2030" }), "id")
	}
	// 顶级 is worth 12 hours: those of 1 and 9 o'clock rank at 13 and 21. The one of 2 o'clock is NPC.
	ranked := order(9, 13, 1, 11, 6, 3, 0)
	for limit := 1; limit <= 9; limit++ {
		if got := mine(e.walk(find("/feed", ""), limit)); got != ranked {
			t.Fatalf("推荐, %d to a page: %s, want %s", limit, got, ranked)
		}
	}
	if got := mine(e.walk(call{path: "/api/v1/review/live", token: e.anyReviewer().token}, 3)); got != ranked {
		t.Fatalf("线上内容 %s, want %s", got, ranked)
	}
	for _, query := range []string{"&following=1", "&kol_id=" + k.id} {
		if got := ids(e.feed(query, e.discoverToken(u)), "id"); got != order(13, 11, 9, 6, 3, 2, 1, 0) {
			t.Fatalf("%s: %s, want the newest first", query, got)
		}
	}

	// A post that gets another grade while somebody pages may be missed or seen twice, no other.
	page := e.must(find("/feed?limit=3", ""), http.StatusOK)
	e.regrade(id[3], 1, http.StatusNoContent)  // from the last page to the first
	e.regrade(id[13], 1, http.StatusNoContent) // from the middle of the first page to its head
	e.regrade(id[1], 2, http.StatusNoContent)  // from the end of the first page to the last
	e.regrade(id[2], 2, http.StatusNoContent)  // in, on the last page
	e.regrade(id[6], 3, http.StatusNoContent)  // out
	cursor := page["next_cursor"].(string)
	rest := e.walk(find("/feed", "").with("cursor", cursor), 2)
	if got := mine(append(items(page), rest...)); got != order(9, 13, 1, 11, 2, 1, 0) {
		t.Fatalf("with five grades changed on the way: %s", got)
	}
}

// Users never learn that there are grades: one of them has a badge. A KOL reads those of his own posts.
func TestAC104_GradeNeverLeaves(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.follow(u, k)
	token := e.discoverToken(u)
	draft := e.kolFolder(k, "draft")
	for grade := 1; grade <= 3; grade++ {
		id := e.graded(k, grade)
		e.save(u, id)
		if got := e.post(k, id)["grade"]; got != float64(grade) || e.post(k, draft)["grade"] != nil {
			t.Fatalf("the KOL reads the grade %v, want %d and none of a draft", got, grade)
		}
		for _, c := range []call{
			find("/feed", ""), find("/feed?kol_id="+k.id, ""), find("/feed?following=1", token), find("/kols/"+k.id, token), find("/follows", token),
			{path: "/api/v1/saves", token: u.token}, {path: "/api/v1/folders/" + id, token: u.token}, {path: "/api/v1/saves/" + id + "/videos", token: u.token},
			{path: "/api/v1/purchases", token: u.token},
		} {
			c.method = "GET"
			w := e.raw(c)
			body := w.Body.String()
			if w.Code != http.StatusOK || strings.Contains(body, "grade") || strings.Contains(body, "rank") {
				t.Fatalf("%s %s = %d %s", c.method, c.path, w.Code, body)
			}
			if strings.Contains(body, "badge") != strings.HasPrefix(c.path, "/api/v1/feed") {
				t.Fatalf("%s: a badge belongs in the feeds alone: %s", c.path, body)
			}
		}
	}
	if feed := e.kolFeed(k); feed[0]["badge"] != nil || feed[1]["badge"] != nil || feed[2]["badge"] != "top" {
		t.Fatalf("NPC, 人上人 and 顶级 look like %v", feed)
	}
}

func TestAC127_Badge(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	e.follow(u, k)
	token := e.discoverToken(u)
	id := []string{e.graded(k, 1), e.graded(k, 2), e.graded(k, 3)}
	// expect also has the posts that are NPC, by their place in id: they are not in 推荐.
	expect := func(when string, npc []int, want ...any) {
		t.Helper()
		for _, query := range []string{"", "&following=1", "&kol_id=" + k.id} {
			badges := map[any]any{}
			for _, p := range e.feed(query, token) {
				badges[p["id"]] = p["badge"]
			}
			for n := range id {
				if got, ok := badges[id[n]]; ok == (query == "" && slices.Contains(npc, n)) || got != want[n] {
					t.Fatalf("%s, %q: badges %v of %v, want %v without %v", when, query, badges, id, want, npc)
				}
			}
		}
	}
	expect("judged", []int{2}, "top", nil, nil)
	e.regrade(id[0], 3, http.StatusNoContent)
	expect("another grade", []int{0, 2}, nil, nil, nil)
	e.regrade(id[0], 1, http.StatusNoContent)
	expect("and the old one", []int{2}, "top", nil, nil)
	for n, grade := range []int{2, 1} { // an edit is judged anew
		e.edit(k, id[n], "x", 0, []any{})
		e.send(k, id[n])
		e.judge(id[n], grade, nil)
	}
	expect("edited", []int{2}, nil, "top", nil)
}

func TestAC108_FollowDot(t *testing.T) {
	e := newEnv(t)
	k, quiet, u := e.newKol(), e.newKol(), e.createUser()
	old, videos := e.published(k, "v")
	e.published(quiet, "v")
	e.follow(u, quiet)
	e.now = e.now.Add(time.Second)
	e.follow(u, k)
	expect := func(when string, ofK, ofQuiet bool) {
		t.Helper()
		e.now = e.now.Add(time.Minute)
		got := items(e.must(find("/follows", e.discoverToken(u)), http.StatusOK))
		if got[0]["id"] != k.id || got[0]["has_new"] != ofK || got[1]["id"] != quiet.id || got[1]["has_new"] != ofQuiet {
			t.Fatalf("%s: %v, want %v and %v", when, got, ofK, ofQuiet)
		}
	}
	expect("just followed", false, false)
	e.edit(k, old, "x", 0, []any{})
	e.pass(k, old)
	expect("nothing but an edit", false, false)
	added := e.addVideo(k, old, "v2", post.VideoFresh)
	expect("a video added", false, false)
	e.pass(k, old)
	expect("and passed", true, false)

	// Only the user himself puts it out, on this KOL's page.
	e.kolPage(account{}, k)
	e.kolPage(u, quiet)
	stranger := e.createUser()
	e.kolPage(stranger, k)
	if n := e.rows(`SELECT 1 FROM follows WHERE user_id = ?`, stranger.id); n != 0 {
		t.Fatal("looking made a follower")
	}
	e.follow(u, k) // he does already
	expect("others looked, and he somewhere else", true, false)

	// What he cannot watch is not new; it is again when he can.
	e.hide(k, old, true)
	expect("hidden", false, false)
	e.hide(k, old, false)
	expect("shown again", true, false)
	e.stop(k, true, true)
	expect("his posts hidden with the account", false, false)
	e.stop(k, true, false)
	expect("stopped, his posts there", true, false)
	e.stop(k, false, false)
	e.judgeVideo(added, "x", http.StatusNoContent)
	expect("the video turned down", false, false)
	e.judgeVideo(added, nil, http.StatusNoContent)
	expect("and let through", true, false)

	e.kolPage(u, k)
	expect("he looked", false, false)
	e.judgeVideo(videos[0], "x", http.StatusNoContent)
	e.judgeVideo(videos[0], nil, http.StatusNoContent)
	expect("an old video back", false, false)
	other, _ := e.published(quiet, "v")
	expect("a post of the other one", false, true)

	e.kolPage(u, quiet)
	expect("he looked there too", false, false)

	// One time is kept, that of the newest video he has seen here.
	whileHidden := func() {
		e.hide(quiet, other, true)
		e.addVideo(quiet, other, "more", post.VideoFresh)
		e.pass(quiet, other)
	}
	whileHidden()
	e.kolPage(u, quiet)
	e.hide(quiet, other, false)
	expect("shown again, with one that was not to be seen when he looked", false, true)
	whileHidden()
	e.now = e.now.Add(time.Second)
	e.published(quiet, "v")
	e.kolPage(u, quiet)
	e.hide(quiet, other, false)
	expect("the same, after he has seen a newer one", false, false)

	// A post without a folder has nothing new in it; a paid one has, bought or not, and pictures as well.
	e.kolPage(u, quiet)
	plain := e.plainPost(quiet, "text")
	e.pass(quiet, plain)
	expect("a plain post", false, false)
	e.onSale(quiet, "v")
	expect("a paid one", false, true)
	e.kolPage(u, quiet)
	album := e.paidPost(quiet, "picture", "title")
	e.addVideo(quiet, album, "p", post.VideoFresh)
	e.pass(quiet, album)
	expect("a paid one with pictures", false, true)
}
