package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// waiting is what the queue holds of these posts, as "id:label", in its order.
func (e *env) waiting(mine ...string) string {
	e.t.Helper()
	var out []string
	for _, it := range items(e.desk("GET", "/queue", nil, http.StatusOK)) {
		if id := it["id"].(string); slices.Contains(mine, id) {
			out = append(out, id+":"+e.item(id)["label"].(string))
		}
	}
	return strings.Join(out, " ")
}

func TestAC98_QueueRules(t *testing.T) {
	e := newEnv(t)
	k, stopped := e.newKol(), e.newKol()
	var mine, want []string
	send := func(k kolAccount, id, label string) {
		t.Helper()
		e.now = e.now.Add(time.Minute)
		e.send(k, id)
		mine, want = append(mine, id), append(want, id+":"+label)
	}
	made := func(k kolAccount) (id, video string) {
		id = e.kolFolder(k, "f")
		return id, e.addVideo(k, id, "v", post.VideoFresh)
	}
	last, _ := made(k) // made first, sent in last
	fresh, video := made(k)
	refused, _ := made(k)
	undone, _ := made(k)
	e.send(k, refused)
	e.judge(refused, 0, nil)
	send(k, undone, "new") // 撤回 puts it back where it was, as if it had not been judged
	e.judge(undone, 0, nil)

	send(k, fresh, "new")
	send(k, refused, "again")
	withVideo, _ := e.published(k, "v")
	e.addVideo(k, withVideo, "v2", post.VideoFresh)
	send(k, withVideo, "change")
	edited, _ := e.published(k, "v")
	e.edit(k, edited, "x", 0, []any{})
	send(k, edited, "change")
	hidden, _ := e.published(k, "v")
	e.hide(k, hidden, true)
	e.edit(k, hidden, "x", 0, []any{})
	send(k, hidden, "change")
	down, _ := e.published(k, "v")
	e.takeDown(down)
	send(k, down, "change")
	ofStopped, _ := made(stopped)
	send(stopped, ofStopped, "new")
	film, _ := e.kolPost(k, "f", "", 2, 1)
	filmID := film["id"].(string)
	e.fill(filmID)
	e.addVideo(k, filmID, "v", post.VideoFresh)
	send(k, filmID, "new")
	send(k, last, "new")
	e.undo(undone, http.StatusNoContent)

	// Never sent in, and nothing new since it passed.
	draft, _ := made(k)
	unsent, _ := e.published(k, "v")
	e.edit(k, unsent, "x", 0, []any{})
	quiet, _ := e.published(k, "v")
	called, _ := made(k)
	e.send(k, called)
	was := e.item(called)["stamp"].(string)
	e.cancel(k, called)
	outside := []string{draft, unsent, quiet, called}
	expect := func(when string, want []string, absent map[string]string) {
		t.Helper()
		if got := e.waiting(append(slices.Clone(mine), outside...)...); got != strings.Join(want, " ") {
			t.Fatalf("%s: queue\n%s, want\n%s", when, got, strings.Join(want, " "))
		}
		for id, stamp := range absent {
			e.desk("GET", "/queue/"+id, nil, http.StatusNotFound)
			if stamp != "" { // its own, from when it was there
				e.tryJudge(id, stamp, 3, nil, http.StatusConflict)
			}
		}
	}
	expect("all sent in", want, map[string]string{draft: "", unsent: "", quiet: "", called: was})
	if since := e.item(fresh)["waiting_since"]; since == nil || since != e.post(k, fresh)["sent_at"] {
		t.Fatalf("it waits since %v, sent in at %v", since, e.post(k, fresh)["sent_at"])
	}

	// For as long as nobody can judge it, it is not there; then it is back in its place.
	version := func(status int) func() {
		return func() { e.exec(`UPDATE versions SET status = ? WHERE id = ?`, status, film["version"]) }
	}
	for _, c := range []struct {
		name, id  string
		out, back func()
	}{
		{"a video in the works", fresh, func() { e.becomes(video, post.VideoProcessing) }, func() { e.becomes(video, post.VideoFresh) }},
		{"its only video failed", fresh, func() { e.becomes(video, post.VideoFailed) }, func() { e.becomes(video, post.VideoFresh) }},
		{"its own film in the works", filmID, version(post.Processing), version(post.Complete)},
		{"its own film failed", filmID, version(post.Failed), version(post.Complete)},
		{"its KOL stopped", ofStopped, func() { e.stop(stopped, true, false) }, func() { e.stop(stopped, false, false) }},
	} {
		stamp := e.item(c.id)["stamp"].(string)
		c.out()
		without := slices.DeleteFunc(slices.Clone(want), func(s string) bool { return strings.HasPrefix(s, c.id+":") })
		expect(c.name, without, map[string]string{c.id: stamp})
		c.back()
		expect("back after "+c.name, want, nil)
	}
	e.desk("GET", "/queue/999999999", nil, http.StatusNotFound)
	e.desk("GET", "/queue/x", nil, http.StatusNotFound)
	e.tryJudge("999999999", was, 3, nil, http.StatusNotFound)
}

func TestRule_QueueSaysWhoLooks(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	a, b := e.newStaff("review"), e.newStaff("review")
	var id []string
	for range 3 {
		one := e.kolFolder(k, "f")
		e.addVideo(k, one, "v", post.VideoFresh)
		e.send(k, one)
		id = append(id, one)
	}
	// A page asks for the queue with what it shows, nil from one without a desk, and must read these names.
	sees := func(when string, s staffAccount, at []string, want ...any) {
		t.Helper()
		path := "/queue"
		if at != nil {
			path += "?at=" + strings.Join(at, ",")
		}
		by := map[any]any{}
		for _, it := range items(e.staffDo("review", s, "GET", path, nil, http.StatusOK)) {
			by[it["id"]] = it["by"]
		}
		if got := []any{by[id[0]], by[id[1]], by[id[2]]}; !slices.Equal(got, want) {
			t.Fatalf("%s: %s sees %v, want %v", when, s.name, got, want)
		}
	}
	sees("nobody else is there", a, id[:2], nil, nil, nil)
	sees("a has two", b, id[2:], a.name, a.name, nil)
	sees("from another page", b, nil, a.name, a.name, nil)
	sees("which takes nothing back", a, id[1:2], nil, nil, b.name)
	// Both have the second on the screen: it is that of who was first, whoever asks again, until he leaves it.
	for range 2 {
		sees("b came second", b, id[1:2], nil, a.name, nil)
	}
	sees("a was first", a, id[1:2], nil, nil, nil)
	sees("a goes on", a, id[:1], nil, nil, nil)
	sees("b still shows it", b, id[1:2], a.name, nil, nil)
	sees("a comes back to it", a, id[1:2], nil, b.name, nil)
	e.now = e.now.Add(20 * time.Second)
	sees("b says so again", b, id[1:2], nil, nil, nil)
	e.now = e.now.Add(20 * time.Second)
	sees("40 s after b came, 20 after he last said so", a, nil, nil, b.name, nil)
	sees("a page without a desk does not make it last longer", b, nil, nil, nil, nil)
	e.now = e.now.Add(11 * time.Second)
	sees("31 s after that", a, nil, nil, nil, nil)
	// It keeps nobody out.
	sees("a has the first", a, id[:1], nil, nil, nil)
	stamp := e.item(id[0])["stamp"]
	e.staffDo("review", b, "PUT", "/queue/"+id[0], map[string]any{"stamp": stamp, "grade": 3, "videos": map[string]string{}}, http.StatusNoContent)
}

// What an item says, at the desk and in 已审记录; docs/cases.md says when.
func TestAC101_ItemShowsChanges(t *testing.T) {
	e := newEnv(t)
	k, u := e.newKol(), e.createUser()
	id := e.kolFolder(k, "f")
	a, b := e.addVideo(k, id, "a", post.VideoFresh), e.addVideo(k, id, "b", post.VideoFresh)
	e.send(k, id)
	video := func(id, title string, status int, change any) map[string]any {
		return map[string]any{"id": id, "title": title, "status": status, "duration_sec": 4, "cover_url": nil, "picture_url": nil, "change": change, "reason": nil}
	}
	n := map[string]any{"resource": []any{1, 0, 0, 0, 0}, "plain": []any{0, 0, 0, 0, 0}, "paid": []any{0, 0, 0, 0, 0}}
	want := map[string]any{"id": id, "kind": "resource", "media": "video", "price": nil, "cover_url": nil, "day": map[string]any{"date": "2026-12-20", "n": n},
		"kol": map[string]any{"id": k.id, "name": "KOL " + k.account, "avatar_url": nil}, "folder": "f", "online": false, "grade": nil,
		"published_at": nil, "down_reason": nil, "hidden": nil, "saves": 0, "waiting_since": at(e.now), "text": "text", "pictures": []any{}, "film": nil,
		"videos": []any{video(a, "a", 5, nil), video(b, "b", 5, nil)}, "stamp": e.item(id)["stamp"], "label": "new", "rejected": nil, "text_before": nil,
		"pictures_gone": 0, "films_gone": 0, "videos_gone": []any{}, "refusal": nil}
	expect := func(when string, got map[string]any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s:\n got %v\nwant %v", when, got, want)
		}
	}
	record := func() map[string]any { return e.desk("GET", "/posts/"+id, nil, http.StatusOK) }
	expect("the first time", e.item(id))

	e.now = e.now.Add(time.Minute)
	e.judge(id, 0, nil)
	refused := at(e.now)
	e.kolDo(k, "DELETE", "/videos/"+b, nil, http.StatusNoContent)
	c := e.addVideo(k, id, "c", post.VideoFresh)
	e.addVideo(k, id, "failed", post.VideoFailed) // which reviewers are not told
	e.edit(k, id, "new words", 0, []any{})
	e.now = e.now.Add(time.Minute)
	e.send(k, id)
	want["waiting_since"], want["stamp"], want["label"], want["text"], want["text_before"] = at(e.now), e.item(id)["stamp"], "again", "new words", "text"
	want["rejected"] = map[string]any{"reason": "画质差", "at": refused, "by": e.reviewer.name}
	want["videos"], want["videos_gone"] = []any{video(a, "a", 5, "same"), video(c, "c", 5, "new")}, []any{"b"}
	expect("sent in again", e.item(id))

	// In the record it is what users see, with nothing to compare it to.
	want["published_at"], want["online"], want["grade"], want["saves"] = at(e.now), true, 3, 1
	e.judge(id, 3, nil)
	n["resource"] = []any{1, 0, 0, 0, 1}
	e.save(u, id)
	want["waiting_since"], want["stamp"], want["label"], want["text_before"], want["rejected"] = nil, nil, nil, nil, nil
	want["videos"], want["videos_gone"] = []any{video(a, "a", 3, nil), video(c, "c", 3, nil)}, []any{}
	expect("passed", record())
	e.edit(k, id, "newer words", 0, []any{})
	e.hide(k, id, true)
	want["hidden"] = "kol"
	expect("hidden, an edit begun", record())
	e.send(k, id)
	want["waiting_since"] = at(e.now)
	expect("the edit sent in", record())
	e.judge(id, 0, nil)
	want["waiting_since"] = nil
	want["refusal"] = map[string]any{"id": e.refusal(id)["id"], "reason": "画质差", "at": at(e.now), "by": e.reviewer.name, "undo": "yes"}
	expect("the edit refused", record())
	e.takeDown(id)
	want["online"], want["down_reason"] = false, "侵权"
	n["resource"] = []any{1, 1, 0, 0, 0}
	want["refusal"].(map[string]any)["undo"] = "changed"
	expect("taken down", record())
	e.hide(k, id, false)
	e.stop(k, true, true)
	want["hidden"] = "stopped"
	expect("his posts hidden with the account", record())
	e.desk("GET", "/posts/999999999", nil, http.StatusNotFound)
	e.desk("GET", "/posts/x", nil, http.StatusNotFound)
}

func TestRule_ChangedPictures(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	online := func(mediaType, count int) string {
		p, _ := e.kolPost(k, "f", "", mediaType, count)
		id := p["id"].(string)
		e.addVideo(k, id, "v", post.VideoFresh)
		e.fill(id)
		e.pass(k, id)
		return id
	}
	changes := func(id string) string {
		it := e.item(id)
		out := []string{}
		for _, p := range it["pictures"].([]any) {
			p := p.(map[string]any)
			if large := e.picture(p["url"]); len(large) == 0 || string(e.picture(p["small_url"])) != string(large)+"s" {
				t.Fatalf("picture %v", p)
			}
			out = append(out, p["change"].(string))
		}
		if f, ok := it["film"].(map[string]any); ok {
			if e.static.Get(objectOf(f["url"])) == nil || string(e.picture(f["poster_url"])) != "poster" {
				t.Fatalf("film %v", f)
			}
			out = append(out, "film", f["change"].(string))
		}
		return fmt.Sprint(out, " gone ", it["pictures_gone"], " and ", it["films_gone"])
	}
	expect := func(when, id, want string) {
		t.Helper()
		if got := changes(id); got != want {
			t.Fatalf("%s: %s, want %s", when, got, want)
		}
	}
	id := online(1, 3)
	e.edit(k, id, "", 1, []any{2, nil, 0})
	e.fill(id)
	e.send(k, id)
	expect("one taken out, one put in", id, "[same new same] gone 1 and 0")
	e.judge(id, 0, nil)
	e.edit(k, id, "", 1, []any{0, 1, nil})
	e.fill(id)
	e.send(k, id)
	expect("against what the last reviewer saw, though it did not pass", id, "[same same new] gone 1 and 0")
	e.judge(id, 0, nil)
	e.undo(id, http.StatusNoContent)
	expect("a refusal that was taken back is none", id, "[same same new] gone 1 and 0")
	e.judge(id, 0, nil)
	e.edit(k, id, "now a film", 2, keep(1))
	e.fill(id)
	e.send(k, id)
	expect("a film for the pictures", id, "[film new] gone 3 and 0")

	film := online(2, 1)
	e.edit(k, film, "words", 2, []any{0})
	e.send(k, film)
	expect("new words under a film", film, "[film same] gone 0 and 0")
	e.cancel(k, film)
	e.edit(k, film, "words", 0, []any{})
	e.send(k, film)
	expect("the film taken out", film, "[] gone 0 and 1")
	e.cancel(k, film)
	e.edit(k, film, "words", 2, keep(1))
	e.fill(film)
	e.send(k, film)
	expect("another film", film, "[film new] gone 0 and 1")
}

func TestAC102_History(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	word := fmt.Sprint("w", k.id, "%") // which is no wildcard in a search
	p, _ := e.kolPost(k, "folder "+word, "text "+word+" in it", 0, 0)
	id := p["id"].(string)
	v := e.addVideo(k, id, "片", post.VideoFresh)
	reviewer := e.anyReviewer()
	want := []map[string]any{} // the last first
	row := func(action int, text string, more map[string]any) {
		r := map[string]any{"id": nil, "post_id": id, "kind": "resource", "at": at(e.now), "by": reviewer.name, "kol": "KOL " + k.account, "text": text, "folder": "folder " + word,
			"action": action, "label": nil, "video": nil, "grade": nil, "reason": nil, "undone": nil}
		for key, value := range more {
			r[key] = value
		}
		want = append([]map[string]any{r}, want...)
	}
	judge := func(text string, grade int, reason any) {
		t.Helper()
		e.now = e.now.Add(time.Minute)
		label := e.item(id)["label"] // the record keeps the one that the reviewer saw
		e.judge(id, grade, nil)
		row(1, text, map[string]any{"label": label, "grade": grade, "reason": reason})
	}
	first, second := "text "+word+" in it", "other words"
	e.send(k, id)
	judge(first, 0, "画质差")
	e.now = e.now.Add(time.Minute)
	e.undo(id, http.StatusNoContent)
	want[0]["undone"] = map[string]any{"at": at(e.now), "by": reviewer.name}
	judge(first, 0, "画质差")
	e.edit(k, id, second, 0, []any{})
	e.send(k, id)
	judge(second, 1, nil)
	e.regrade(id, 2, http.StatusNoContent)
	row(4, second, map[string]any{"grade": 2})
	e.judgeVideo(v, "模糊", http.StatusNoContent)
	row(5, second, map[string]any{"grade": 0, "reason": "模糊", "video": "片"})
	e.judgeVideo(v, nil, http.StatusNoContent)
	row(5, second, map[string]any{"video": "片"})
	e.takeDown(id)
	row(2, second, map[string]any{"grade": 0, "reason": "侵权"})
	e.putBack(id)
	row(3, second, map[string]any{"grade": 2})
	e.edit(k, id, "third words", 0, []any{})
	e.send(k, id)
	judge("third words", 3, nil)
	if labels := []any{want[8]["label"], want[7]["label"], want[6]["label"], want[0]["label"]}; !slices.Equal(labels, []any{"new", "new", "again", "change"}) {
		t.Fatalf("labels at the desk: %v", labels)
	}

	find := func(query string) []map[string]any {
		t.Helper()
		return items(e.desk("GET", "/verdicts?"+query, nil, http.StatusOK))
	}
	all := find("q=" + k.account)
	for n, r := range all {
		want[n]["id"] = r["id"]
		if fmt.Sprint(r) != fmt.Sprint(want[n]) {
			t.Errorf("row %d\n%v, want\n%v", n, r, want[n])
		}
	}
	if len(all) != len(want) {
		t.Fatalf("%d rows, want %d", len(all), len(want))
	}
	numbers := func(rows []map[string]any) (out []int) {
		for _, r := range rows {
			out = append(out, slices.IndexFunc(all, func(a map[string]any) bool { return a["id"] == r["id"] }))
		}
		return out
	}
	everything := []int{0, 1, 2, 3, 4, 5, 6, 7, 8}
	for _, c := range []struct {
		q, grade string
		want     []int
	}{
		{"folder " + word, "", everything}, {" " + reviewer.name + " ", "", everything}, {first, "", []int{7, 8}}, {word, "", everything},
		{"folder%" + k.id, "", nil}, {k.account, "0", []int{2, 4, 7, 8}}, {k.account, "1", []int{6}}, {k.account, "2", []int{1, 5}}, {k.account, "3", []int{0}},
		{"folder " + word, "1", []int{6}}, {strings.Replace(k.account, "l", "_", 1), "", nil},
	} {
		query := url.Values{"q": {c.q}}
		if c.grade != "" {
			query.Set("grade", c.grade)
		}
		if got := numbers(find(query.Encode())); !slices.Equal(got, c.want) {
			t.Errorf("%q with the grade %q finds %v, want %v", c.q, c.grade, got, c.want)
		}
	}
	for _, bad := range []string{"4", "-1", "x", ""} {
		e.refused(call{method: "GET", path: "/api/v1/review/verdicts?grade=" + bad, token: reviewer.token}, "grade")
	}
	// Names are those of today.
	e.kolDo(k, "PATCH", "/posts/"+id, map[string]string{"folder_name": "renamed " + k.id}, http.StatusOK)
	if got := find("q=renamed+" + k.id); len(got) != len(want) || got[8]["folder"] != "renamed "+k.id {
		t.Fatalf("by the new name: %v", got)
	}
}

// What users see in 推荐, with what only the staff may know.
func TestRule_LiveRows(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	id := e.graded(k, 2)
	bare := e.graded(k, 1)
	for range 2 {
		e.save(e.createUser(), id)
	}
	want := map[string]map[string]any{}
	for post, c := range map[string][2]int{id: {2, 2}, bare: {1, 0}} {
		want[post] = map[string]any{"id": post, "kind": "resource", "price": nil, "kol": "KOL " + k.account, "text": "text", "folder": "f", "published_at": at(e.now), "grade": c[0], "saves": c[1]}
	}
	for _, row := range e.walk(call{path: "/api/v1/review/live", token: e.anyReviewer().token}, 50) {
		if w := want[row["id"].(string)]; w != nil {
			delete(want, row["id"].(string))
			if fmt.Sprint(row) != fmt.Sprint(w) {
				t.Fatalf("row %v, want %v", row, w)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing: %v", want)
	}
}

func TestRule_VerdictValidation(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	id := e.kolFolder(k, "f")
	v := e.addVideo(k, id, "v", post.VideoFresh)
	e.addVideo(k, id, "v2", post.VideoFresh)
	e.send(k, id)
	online, videos := e.published(k, "v")
	stamp := e.item(id)["stamp"]
	long := strings.Repeat("字", 51)
	for _, c := range []struct {
		path  string
		body  map[string]any
		field string
	}{
		{"/queue/" + id, map[string]any{"stamp": stamp}, "grade"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": 4}, "grade"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": -1}, "grade"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": 0}, "reason"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": 0, "reason": " "}, "reason"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": 0, "reason": long}, "reason"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": 1, "videos": map[string]string{v: " "}}, "reason"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": 1, "videos": map[string]string{v: long}}, "reason"},
		{"/queue/" + id, map[string]any{"stamp": stamp, "grade": 1, "videos": map[string]string{"x": "y"}}, "videos"},
		{"/posts/" + online + "/grade", map[string]any{}, "grade"},
		{"/posts/" + online + "/grade", map[string]any{"grade": 4}, "grade"},
		{"/posts/" + online + "/down", map[string]any{"reason": " "}, "reason"},
		{"/posts/" + online + "/down", map[string]any{"reason": long}, "reason"},
		{"/videos/" + videos[0] + "/verdict", map[string]any{"reason": long}, "reason"},
	} {
		e.refused(call{method: "PUT", path: "/api/v1/review" + c.path, token: e.anyReviewer().token, body: c.body}, c.field)
	}
	// A mark on a video that is not before the reviewer, whether it is somewhere else or nowhere.
	for _, stranger := range []string{videos[0], "999999999"} {
		e.tryJudge(id, stamp.(string), 1, map[string]string{stranger: "x"}, http.StatusConflict)
	}
	for _, other := range []string{"", "x", e.item(id)["stamp"].(string)[1:]} {
		e.tryJudge(id, other, 1, nil, http.StatusConflict)
	}
	for _, path := range []string{"/posts/999999999/grade", "/posts/999999999/down", "/videos/999999999/verdict", "/posts/x/grade"} {
		e.desk("PUT", path, map[string]any{"grade": 1, "reason": "x"}, http.StatusNotFound)
	}
	e.desk("POST", "/verdicts/999999999/undo", nil, http.StatusNotFound)
	if n := e.rows(`SELECT 1 FROM verdicts WHERE kol_id = ?`, k.id); n != 1 {
		t.Fatalf("%d verdicts, want the one that put a post online", n)
	}
	trimmed := map[string]any{"stamp": stamp, "grade": 0, "reason": " " + strings.Repeat("字", 50) + " ", "videos": map[string]string{v: " y "}}
	e.desk("PUT", "/queue/"+id, trimmed, http.StatusNoContent)
	videoReason := e.list(k.token, "/api/v1/kol/posts/"+id+"/videos")[0]["reason"]
	if p := e.post(k, id); p["reason"] != strings.Repeat("字", 50) || videoReason != "y" {
		t.Fatalf("the KOL reads %v and %v", p["reason"], videoReason)
	}
}
