package main

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media/mediatest"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

// Paid posts: who gets their folders and who does not, folders of pictures, and what belongs to a kind of post alone.

// onSale is a paid post of the KOL that is online.
func (e *env) onSale(k kolAccount, videos ...string) (id string, videoIDs []string) {
	e.t.Helper()
	id = e.paidPost(k, "video", "title")
	for _, title := range videos {
		videoIDs = append(videoIDs, e.addVideo(k, id, title, post.VideoFresh))
	}
	e.pass(k, id)
	return id, videoIDs
}

// has says how many times the folder is in 已购买: 0 or 1.
func (e *env) has(u account, id string) int {
	e.t.Helper()
	return e.rows(`SELECT 1 FROM purchases WHERE user_id = ? AND post_id = ?`, u.id, id)
}

// Money that comes in gives the folder of a post that is online, once; else it is to be refunded, and somebody is told.
func TestRule_SettleResource(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	logs := captureLog(t)
	alerts := func() int { return strings.Count(logs.String(), "ALERT order") }
	for name, c := range map[string]struct {
		meanwhile   func(k kolAccount, id, video string)
		fen, status int
	}{
		"online":  {func(kolAccount, string, string) {}, 5000, 2},
		"hidden":  {func(k kolAccount, id, _ string) { e.hide(k, id, true) }, 5000, 2},
		"stopped": {func(k kolAccount, _, _ string) { e.stop(k, true, true) }, 5000, 2},
		"emptied": {func(k kolAccount, _, video string) {
			e.kolDo(k, "DELETE", "/videos/"+video, nil, http.StatusNoContent)
		}, 5000, 2},
		"down":   {func(_ kolAccount, id, _ string) { e.takeDown(id) }, 5000, 4},
		"bought": {func(_ kolAccount, id, _ string) { e.buy(u, id) }, 5000, 4},
		"less":   {func(kolAccount, string, string) {}, 4999, 3},
		"more":   {func(kolAccount, string, string) {}, 5001, 3},
	} {
		k := e.newKol()
		id, videos := e.onSale(k, "v")
		order := e.ordered(u, id)
		c.meanwhile(k, id, videos[0])
		before, told := e.has(u, id), alerts()
		e.mustSettle(order, c.fen)
		e.mustSettle(order, c.fen) // told twice of one payment
		e.expectOrder(order, c.status)
		given := e.has(u, id) - before
		if (given == 1) != (c.status == 2) || (alerts()-told == 1) != (c.status != 2) {
			t.Fatalf("%s: given %d times, %d alerts", name, given, alerts()-told)
		}
	}
	e.expectUntil(u, time.Time{}) // a folder is not a membership

	settle := func(order uint64) func() {
		return func() {
			if err := e.settle(order, 5000); err != nil {
				t.Error(err)
			}
		}
	}
	together := func(all ...func()) {
		var wg sync.WaitGroup
		for _, one := range all {
			wg.Go(one)
		}
		wg.Wait()
	}
	// Whoever takes it down, or puts it back, while the money comes in is first: what counts is what he left.
	for _, c := range []struct {
		first  string
		status int
	}{{`UPDATE posts SET down_reason = 'x' WHERE id = ?`, 4}, {`UPDATE posts SET down_reason = NULL WHERE id = ?`, 2}} {
		id, _ := e.onSale(k, "v")
		if c.status == 2 {
			e.takeDown(id)
		}
		order := e.ordered(u, id)
		e.behind(id, "FOR UPDATE", settle(order), func(tx *sql.Tx) {
			if _, err := tx.Exec(c.first, id); err != nil {
				t.Fatal(err)
			}
		})
		e.expectOrder(order, c.status)
		if got := e.has(u, id); (got == 1) != (c.status == 2) {
			t.Fatalf("%s: he has it %d times", c.first, got)
		}
	}

	reviewer := e.anyReviewer()
	for range 20 {
		id, _ := e.onSale(k, "v")
		a, b, c := e.createUser(), e.createUser(), e.createUser()
		// While it is taken down he either gets it or is refunded.
		order := e.ordered(a, id)
		together(settle(order), func() {
			e.do(call{method: "PUT", path: "/api/v1/review/posts/" + id + "/down", token: reviewer.token, body: map[string]any{"reason": "x"}})
		})
		e.putBack(id)
		e.expectOrder(order, map[int]int{1: 2, 0: 4}[e.has(a, id)])

		// Two orders of one user.
		first, second := e.ordered(b, id), e.ordered(b, id)
		together(settle(first), settle(second))
		if n := e.rows(`SELECT 1 FROM orders WHERE id IN (?, ?) AND status = 2`, first, second); n != 1 || e.has(b, id) != 1 {
			t.Fatalf("%d of 2 orders are paid, and he has it %d times", n, e.has(b, id))
		}
		if n := e.rows(`SELECT 1 FROM orders WHERE id IN (?, ?) AND status = 4`, first, second); n != 1 {
			t.Fatalf("%d of 2 orders are to be refunded", n)
		}

		// The admin gives it at the same moment.
		order = e.ordered(c, id)
		var given error
		together(settle(order), func() { given = e.give(c, id) })
		if given != nil && !errors.Is(given, user.ErrHas) || e.has(c, id) != 1 {
			t.Fatalf("given: %v; he has it %d times", given, e.has(c, id))
		}
		e.expectOrder(order, map[bool]int{true: 4, false: 2}[given == nil])
	}
}

// Who has not paid gets nothing of a paid folder, a member neither; who has, keeps it.
func TestRule_PaidOnlyByPaying(t *testing.T) {
	e := newEnv(t)
	k, buyer, member := e.newKol(), e.createUser(), e.createUser()
	e.follow(member, k)
	e.setExpiry(member.id, e.now.Add(24*time.Hour))
	id, videos := e.onSale(k, "secret")
	e.exec(`UPDATE videos SET cover_key = 'secret' WHERE id = ?`, videos[0])
	album := e.paidPost(k, "picture", "title")
	picture := e.addVideo(k, album, "secret", post.VideoFresh)
	e.exec(`UPDATE videos SET cover_key = 'secret', picture = JSON_SET(picture, '$.key', 'secret') WHERE id = ?`, picture)
	e.pass(k, album)
	e.buy(buyer, id)

	for _, u := range []account{member, e.createUser()} {
		for _, folder := range []string{id, album} {
			st, out := e.trySave(u, folder)
			expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
			for _, path := range []string{"/purchases/" + folder + "/videos", "/saves/" + folder + "/videos"} {
				e.must(call{method: "GET", path: "/api/v1" + path, token: u.token}, http.StatusNotFound)
			}
		}
		for _, video := range []string{videos[0], picture} {
			st, out := e.play(u.token, video)
			expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		}
		token := e.discoverToken(u)
		reads := []call{find("/feed", token), find("/feed?kol_id="+k.id, token), find("/feed?kol_id="+k.id+"&kind=paid", token), find("/kols/"+k.id, token), find("/follows", token),
			{path: "/api/v1/me"}, {path: "/api/v1/saves"}, {path: "/api/v1/purchases"}, {path: "/api/v1/folders/" + id}, {path: "/api/v1/folders/" + album}}
		for _, c := range reads {
			if c.method = "GET"; c.token == "" {
				c.token = u.token
			}
			if w := e.raw(c); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("%s tells %d %s", c.path, w.Code, w.Body)
			}
		}
	}

	// He who has paid is no member, and whatever he and the KOL do, he keeps it, with what comes later.
	later := e.addVideo(k, id, "later", post.VideoFresh)
	e.pass(k, id)
	e.follow(buyer, k)
	e.unfollow(buyer, k)
	for _, path := range []string{"/purchases/", "/saves/"} {
		e.do(call{method: "DELETE", path: "/api/v1" + path + id, token: buyer.token})
	}
	_, out := e.login(buyer.code)
	token := out["session_token"].(string)
	if got := ids(e.list(token, "/api/v1/purchases/"+id+"/videos"), "title"); got != "secret,later" {
		t.Fatalf("he has %s", got)
	}
	for _, video := range []string{videos[0], later} {
		if st, out := e.play(token, video); st != http.StatusOK {
			t.Fatalf("he plays: %d %v", st, out)
		}
	}
}

func TestRule_GiveAddsPurchase(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id, _ := e.onSale(k, "v")
	order := e.ordered(u, id)
	free, _ := e.published(k, "v")
	plain := e.plainPost(k, "text")
	e.pass(k, plain)
	down, _ := e.onSale(k, "v")
	e.takeDown(down)
	draft := e.paidPost(k, "video", "title")
	for _, no := range []string{free, plain, down, draft, "999999999"} {
		if err := e.give(u, no); !errors.Is(err, user.ErrNotForSale) || e.has(u, no) != 0 {
			t.Fatalf("post %s: %v", no, err)
		}
	}
	if err := e.give(account{id: "999999999"}, id); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("to nobody: %v", err)
	}
	if err := e.give(u, id); err != nil {
		t.Fatal(err)
	}
	row := func() string {
		return e.text(`SELECT CONCAT(bought_at, seen_at) FROM purchases WHERE user_id = ? AND post_id = ?`, u.id, id)
	}
	before := row()
	e.now = e.now.Add(time.Minute)
	e.addVideo(k, id, "more", post.VideoFresh)
	e.pass(k, id)
	if err := e.give(u, id); !errors.Is(err, user.ErrHas) || row() != before {
		t.Fatalf("given again: %v, %s, before it %s", err, row(), before)
	}
	e.expectOrder(order, 1)
}

func TestRule_KindNeverChanges(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	for name, fields := range map[string]map[string]any{
		"kind":  {"kind": "other"},
		"media": {"kind": "resource", "folder_name": "f", "media": "picture"},
		"price": {"kind": "resource", "folder_name": "f", "media": "video", "price": 1},
	} {
		body := map[string]any{"key": newKey(), "text": "t", "media_type": 0, "media_count": 0}
		for field, v := range fields {
			body[field] = v
		}
		e.kolRefused(k, "POST", "/posts", body, name)
	}
	for field, v := range map[string]any{"folder_name": "f", "media": "video", "price": 1} { // a plain post has none of them
		e.kolRefused(k, "POST", "/posts", map[string]any{"key": newKey(), "kind": "plain", "text": "t", "media_type": 0, "media_count": 0, field: v}, field)
	}

	free, plain, paid := e.kolFolder(k, "f"), e.plainPost(k, "text"), e.paidPost(k, "video", "f")
	for _, id := range []string{free, plain, paid} {
		before := e.stored(testDB, id)
		for _, body := range []map[string]any{{"kind": "paid"}, {"kind": "resource"}, {"media": "picture"}} {
			e.kolDo(k, "PATCH", "/posts/"+id, body, http.StatusBadRequest)
		}
		if after := e.stored(testDB, id); after != before {
			t.Fatalf("before\n%s after\n%s", before, after)
		}
	}
	state := func(id, method, path string, body any) {
		t.Helper()
		before := e.stored(testDB, id)
		if out := e.kolDo(k, method, "/posts/"+id+path, body, http.StatusConflict); out["error"].(map[string]any)["code"] != "INVALID_STATE" || e.stored(testDB, id) != before {
			t.Fatalf("%s %s: %v", method, path, out)
		}
	}
	state(plain, "PATCH", "", map[string]any{"folder_name": "f"})
	state(plain, "PATCH", "", map[string]any{"price": 1})
	state(plain, "POST", "/videos", map[string]any{"key": newKey(), "title": "v", "size_bytes": 1})
	state(plain, "POST", "/cover-upload", nil)
	state(free, "PATCH", "", map[string]any{"price": 1})
}

// The order of 付费精品 is the KOL's own (rule 32).
func TestRule_ShelfOrder(t *testing.T) {
	e := newEnv(t)
	k, other := e.newKol(), e.newKol()
	var shelf []string
	for range 5 {
		e.now = e.now.Add(time.Second)
		id, _ := e.onSale(k, "v")
		shelf = append([]string{id}, shelf...)
	}
	expect := func(when string) {
		t.Helper()
		want := strings.Join(shelf, ",")
		if got := ids(items(e.kolDo(k, "GET", "/paid", nil, http.StatusOK)), "id"); got != want {
			t.Fatalf("%s: the KOL has %s, want %s", when, got, want)
		}
		var pages []map[string]any
		for path := "/feed?limit=2&kind=paid&kol_id=" + k.id; path != ""; {
			page := e.must(find(path, ""), http.StatusOK)
			pages, path = append(pages, items(page)...), ""
			if next, ok := page["next_cursor"].(string); ok {
				path = "/feed?limit=2&kind=paid&kol_id=" + k.id + "&cursor=" + next
			}
		}
		if got := ids(pages, "id"); got != want {
			t.Fatalf("%s: over the pages users have %s, want %s", when, got, want)
		}
	}
	order := func(ids []string, want int) {
		t.Helper()
		e.kolDo(k, "PUT", "/paid-order", map[string]any{"post_ids": ids}, want)
	}
	expect("the new ones on top")
	shelf = []string{shelf[3], shelf[0], shelf[4], shelf[2], shelf[1]}
	order(shelf, http.StatusNoContent)
	expect("his order")
	order(shelf, http.StatusNoContent)
	expect("the same again")

	id := shelf[2]
	for name, happens := range map[string]func(){
		"an edit":             func() { e.edit(k, id, "x", 0, []any{}); e.pass(k, id) },
		"another grade":       func() { e.regrade(id, 1, http.StatusNoContent) },
		"down and put back":   func() { e.takeDown(id); e.putBack(id) },
		"down and passed":     func() { e.takeDown(id); e.pass(k, id) },
		"hidden and shown":    func() { e.hide(k, id, true); e.hide(k, id, false) },
		"pinned":              func() { e.pin(k, id, true) },
		"one that is no paid": func() { e.published(k, "v") },
	} {
		e.now = e.now.Add(time.Second)
		happens()
		expect(name)
	}

	free, _ := e.published(k, "v")
	his, _ := e.onSale(other, "v")
	hidden, _ := e.onSale(k, "v")
	e.hide(k, hidden, true)
	draft := e.paidPost(k, "video", "f")
	for name, wrong := range map[string][]string{
		"one less": shelf[1:], "none": {}, "one twice": append(slices.Clone(shelf[1:]), shelf[1]), "one twice more": append(slices.Clone(shelf), shelf[0]),
		"of another KOL": append(slices.Clone(shelf), his), "not paid": append(slices.Clone(shelf), free), "in place of one": append(slices.Clone(shelf[1:]), free),
		"hidden": append(slices.Clone(shelf), hidden), "never online": append(slices.Clone(shelf), draft), "nothing": append(slices.Clone(shelf), "999999999"),
	} {
		order(wrong, http.StatusConflict)
		expect(name)
	}

	// While another one goes online both are done, or the order is refused: it was one without it.
	for range 20 {
		e.now = e.now.Add(time.Second)
		late := e.paidPost(k, "video", "f")
		e.addVideo(k, late, "v", post.VideoFresh)
		e.send(k, late)
		turned := slices.Clone(shelf)
		slices.Reverse(turned)
		statuses, answers := e.atOnce(e.judgeCall(late, 2), kolCall(k, "PUT", "/paid-order", map[string]any{"post_ids": turned}))
		if statuses[0] != http.StatusNoContent || statuses[1] != http.StatusNoContent && statuses[1] != http.StatusConflict {
			t.Fatalf("at the same moment: %v %v", statuses, answers)
		}
		if statuses[1] == http.StatusNoContent {
			shelf = turned
		}
		shelf = append([]string{late}, shelf...)
		expect("one more at the same moment")
		e.hide(k, late, true)
		shelf = shelf[1:]
	}
}

// The cover of a video is the KOL's, or else the one from its middle; that of a folder is the KOL's, or else that of the first
// video that has passed, and none when that one has none (rule 33).
func TestRule_CoverFallback(t *testing.T) {
	we := newWorkerEnv(t)
	k, u := we.newKol(), we.createUser()
	mp4, png := samples(t)
	id := we.kolFolder(k, "f")
	// The KOL gives his while the transcoder is at work: whichever of the two is first, his stays.
	early := we.videoJob(k, id, mp4)
	var given any
	onFirstPut(we.videos, func() {
		token := we.coverToken(k, early.id)
		if w := we.upload(token, png); w.Code != http.StatusNoContent {
			t.Errorf("cover = %d %s", w.Code, w.Body)
		}
		given = we.kolCover(k, id, early.id)
	})
	early.start()
	early.expectDone()
	if now := we.kolCover(k, id, early.id); given == nil || now != given {
		t.Fatalf("he gave %v, now it is %v", given, now)
	}
	taken := we.videoJob(k, id, mp4)
	taken.start()
	if we.kolCover(k, id, taken.id) == nil {
		t.Fatal("none from the middle of it")
	}
	bare := we.addVideo(k, id, "without", post.VideoFresh)

	front := func(when, video string) { // "" is none
		t.Helper()
		var want any
		if video != "" {
			want = we.kolCover(k, id, video)
		}
		if got := we.saved(u, id)["cover_url"]; got != want || we.post(k, id)["cover_url"] != want {
			t.Fatalf("%s: the user sees %v, the KOL %v, want %v", when, got, we.post(k, id)["cover_url"], want)
		}
	}
	order := func(videos ...string) { we.must(orderCall(k, id, videos...), http.StatusNoContent) }
	we.pass(k, id)
	we.save(u, id)
	front("the first", early.id)
	order(taken.id, bare, early.id)
	front("another is the first", taken.id)
	we.judgeVideo(taken.id, "x", http.StatusNoContent)
	front("the first that has passed has none", "")
	order(early.id, taken.id, bare)
	front("one with a cover before it", early.id)
	we.kolDo(k, "DELETE", "/videos/"+early.id, nil, http.StatusNoContent)
	we.judgeVideo(taken.id, nil, http.StatusNoContent)
	front("the first is gone, the next is back", taken.id)

	for range 2 {
		we.mustUpload(we.frontToken(k, id), makeImage(t, "f.jpg", 1000, 400))
		url := we.saved(u, id)["cover_url"]
		if s, _ := url.(string); !strings.HasPrefix(s, "https://"+staticHost+"/fronts/"+id+"/") || we.post(k, id)["cover_url"] != url {
			t.Fatalf("his own: the user sees %v, the KOL %v", url, we.post(k, id)["cover_url"])
		}
		if w, h := imageSize(t, we.picture(url)); w != h {
			t.Fatalf("stored as %dx%d", w, h)
		}
	}
	we.kolDo(k, "DELETE", "/videos/"+taken.id, nil, http.StatusNoContent)
	if we.saved(u, id)["cover_url"] == nil {
		t.Fatal("his own went with the first video")
	}
}

func (e *env) frontToken(k kolAccount, id string) string {
	e.t.Helper()
	return e.kolDo(k, "POST", "/posts/"+id+"/cover-upload", nil, http.StatusOK)["upload"].(map[string]any)["token"].(string)
}

// A picture of a folder is one of its videos in all but how it is made and shown.
func TestRule_PictureFolder(t *testing.T) {
	we := newWorkerEnv(t)
	k, u := we.newKol(), we.createUser()
	id := we.paidPost(k, "picture", "title")
	upload := func(file []byte) string {
		t.Helper()
		picture, up := we.kolVideo(k, id, "p", int64(len(file)+1)) // what the KOL's page said
		we.mustUpload(up["token"].(string), file)
		if size := we.text(`SELECT size_bytes FROM videos WHERE id = ?`, picture); size != fmt.Sprint(len(file)) {
			t.Fatalf("size_bytes = %s of %d bytes", size, len(file))
		}
		return picture
	}
	var pictures []string
	sizes := map[string]string{} // by picture
	for _, c := range []struct {
		name string
		w, h int
		want string
	}{{"a.jpg", 300, 200, "300x200"}, {"b.png", 200, 300, "200x300"}, {"c.webp", 64, 48, "64x48"},
		{"wide.png", 4096, 1000, "2048x500"}, {"long.png", 1000, 20000, "819x16383"}} {
		picture := upload(makeImage(t, c.name, c.w, c.h))
		pictures, sizes[picture] = append(pictures, picture), c.want
	}
	for size, file := range map[string][]byte{"32x32": mediatest.HEIC(), "100x50": withExif(t, makeImage(t, "e.jpg", 100, 50), exifDescription, "GPS-SECRET")} {
		picture := upload(file)
		pictures, sizes[picture] = append(pictures, picture), size
	}

	// What is no picture fails, like a video that cannot be processed.
	mp4, _ := samples(t)
	broken, up := we.kolVideo(k, id, "p", int64(len(mp4)))
	expectTusErr(t, we.upload(up["token"].(string), mp4), http.StatusUnsupportedMediaType, "MEDIA_INVALID")
	if we.videoStatus(broken) != post.VideoFailed {
		t.Fatalf("no picture, and has the status %d", we.videoStatus(broken))
	}
	we.kolRefused(k, "POST", "/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": "p", "size_bytes": 20<<20 + 1}, "size_bytes")
	we.kolDo(k, "POST", "/videos/"+pictures[0]+"/cover-upload", nil, http.StatusConflict)

	we.send(k, id)
	refused := pictures[1]
	we.judge(id, 2, map[string]string{refused: "模糊"})
	we.buy(u, id)
	got := we.openBought(u, id)
	if want := append([]string{pictures[0]}, pictures[2:]...); ids(got, "id") != strings.Join(want, ",") {
		t.Fatalf("he has %s, want %v", ids(got, "id"), want)
	}
	for _, p := range got {
		video := p["id"].(string)
		img := we.picture(p["url"])
		w, h := imageSize(t, img)
		if is, said := fmt.Sprintf("%dx%d", w, h), fmt.Sprintf("%vx%v", p["width"], p["height"]); is != sizes[video] || said != is {
			t.Errorf("stored as %s, it says %s, want %s", is, said, sizes[video])
		}
		if !bytes.HasPrefix(img, []byte("RIFF")) || bytes.Contains(img, []byte("GPS-SECRET")) {
			t.Errorf("stored as %.8q", img)
		}
		if kind := http.DetectContentType(we.static.Get(objectOf(p["url"]))); strings.HasPrefix(kind, "image/") {
			t.Errorf("the CDN holds %s", kind)
		}
	}
	if n := len(we.videos.Keys("")); n != 0 {
		t.Fatalf("%d segments of pictures", n)
	}

	// It plays nowhere.
	reviewer := we.anyReviewer()
	for _, picture := range pictures[:2] {
		st, out := we.play(u.token, picture)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
		for _, c := range []call{{path: "/api/v1/kol/hls/" + picture, token: k.token}, {path: "/api/v1/review/hls/" + picture, token: reviewer.token}} {
			for _, file := range []string{".m3u8", ".key"} {
				we.must(call{method: "GET", path: c.path + file, token: c.token}, http.StatusNotFound)
			}
		}
	}

	// And new ones, single verdicts and deletes are those of videos.
	we.now = we.now.Add(time.Minute)
	upload(makeImage(t, "new.png", 10, 10))
	we.pass(k, id)
	update := func(want bool, count float64) {
		t.Helper()
		if f := we.list(u.token, "/api/v1/purchases")[0]; f["has_update"] != want || f["count"] != count {
			t.Fatalf("%v, want %v with %v", f, want, count)
		}
	}
	update(true, 7)
	we.openBought(u, id)
	we.now = we.now.Add(time.Second)
	we.judgeVideo(refused, nil, http.StatusNoContent)
	update(true, 8)
	we.openBought(u, id)
	we.judgeVideo(pictures[2], "x", http.StatusNoContent)
	files := func(picture string) []string {
		n := we.parseUint(picture)
		return append(we.static.Keys(media.PicturePrefix(n)), we.static.Keys(media.CoverPrefix(n))...)
	}
	if n := len(files(pictures[0])); n != 2 {
		t.Fatalf("%d files of a picture", n)
	}
	we.kolDo(k, "DELETE", "/videos/"+pictures[0], nil, http.StatusNoContent)
	update(false, 6)
	waitGone(t, func() []string { return files(pictures[0]) })

	// Deleted when both are stored, but not yet named: they go too.
	file := makeImage(t, "late.png", 10, 10)
	late, up := we.kolVideo(k, id, "p", int64(len(file)))
	stored := 0
	we.db.setFault(func(q string, _ []driver.NamedValue) (bool, error) {
		if strings.HasPrefix(q, "UPDATE videos SET status = ?") {
			stored = len(files(late))
			we.exec(`DELETE FROM videos WHERE id = ?`, late)
		}
		return true, nil
	})
	expectTusErr(t, we.upload(up["token"].(string), file), http.StatusNotFound, "NOT_FOUND")
	we.db.setFault(nil)
	if left := files(late); stored != 2 || len(left) != 0 {
		t.Fatalf("%d were stored, left are %v", stored, left)
	}
}

// A post says whether its folder is in the 网盘 of who asks, and it costs two statements for a whole page.
func TestRule_Owned(t *testing.T) {
	e := newEnv(t)
	db := newFaultDB(t)
	e.serve(db.DB)
	k, u := e.newKol(), e.createUser()
	free, _ := e.published(k, "v")
	paid, _ := e.onSale(k, "v")
	plain := e.plainPost(k, "text")
	e.pass(k, plain)
	for range 10 {
		e.published(k, "v")
	}
	token := e.discoverToken(u)
	statements := 0
	db.setFault(func(string, []driver.NamedValue) (bool, error) { statements++; return true, nil })
	expect := func(when, token string, want ...string) (n int) {
		t.Helper()
		statements = 0
		page := items(e.must(find("/feed?limit=50&kol_id="+k.id, token), http.StatusOK))
		n = statements
		owned := []string{}
		for _, p := range page {
			if p["owned"] == true {
				owned = append(owned, p["id"].(string))
			}
		}
		slices.Sort(owned)
		slices.Sort(want)
		if len(page) != 13 || !slices.Equal(owned, want) {
			t.Fatalf("%s: %v of %d are his, want %v", when, owned, len(page), want)
		}
		return n
	}
	alone := expect("nobody", "")
	expect("nothing yet", token)
	e.save(u, free)
	e.buy(u, paid)
	if n := expect("one saved, one bought", token, free, paid); n > alone+2 {
		t.Fatalf("%d statements for him, %d for nobody", n, alone)
	}
	for _, query := range []string{"", "&following=1", "&kind=paid&kol_id=" + k.id} {
		e.follow(u, k)
		for _, p := range e.feed(query, token) {
			if p["id"] == paid && p["owned"] != true {
				t.Fatalf("%q: %v", query, p)
			}
		}
	}
	expect("another user", e.discoverToken(e.createUser()))
	expect("a broken token", token+"x")
	e.must(call{method: "DELETE", path: "/api/v1/saves/" + free, token: u.token}, http.StatusNoContent)
	expect("the saved one deleted", token, paid)
	if err := (&user.Store{DB: testDB}).SetBanned(context.Background(), e.parseUint(u.id), true); err != nil {
		t.Fatal(err)
	}
	expect("banned", token)
}
