package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/review"
)

// beijing sets the clock.
func (e *env) beijing(s string) {
	e.t.Helper()
	now, err := time.ParseInLocation(time.DateTime, s, review.Beijing)
	if err != nil {
		e.t.Fatal(err)
	}
	e.now = now.UTC()
}

// periodsOf is the periods that are not empty: "from: posts passed rejected [grades] fans saves".
func periodsOf(figures []map[string]any) string {
	var out []string
	for _, f := range figures {
		if s := fmt.Sprint(f["posts"], f["passed"], f["rejected"], f["grades"], f["fans"], f["saves"]); s != "0 0 0 [0 0 0] 0 0" {
			out = append(out, fmt.Sprint(f["from"], ": ", s))
		}
	}
	return strings.Join(out, "; ")
}

// stats are the figures of one KOL, by day, week or month.
func (e *env) stats(k kolAccount, by string) string {
	e.t.Helper()
	return periodsOf(items(e.staffDo("admin", e.newStaff("admin"), "GET", "/kols/"+k.id+"/stats?by="+by, nil, http.StatusOK)))
}

// A post counts once, for the day it was first sent in, as what it is now.
func TestAC105_StatsCountPostOnce(t *testing.T) {
	e := newEnv(t)
	boss, k, u := e.newStaff("admin"), e.newKol(), e.createUser()
	expect := func(when, by, want string) {
		t.Helper()
		if got := e.stats(k, by); got != want {
			t.Fatalf("%s, by %s:\n%s, want\n%s", when, by, got, want)
		}
	}
	made := func() string {
		id := e.kolFolder(k, "f")
		e.addVideo(k, id, "v", post.VideoFresh)
		e.send(k, id)
		return id
	}
	e.beijing("2026-12-27 23:59:59") // a Sunday
	a, b, wrong := made(), made(), made()
	e.judge(wrong, 0, nil)
	expect("sent in, one judged", "day", "2026-12-27: 3 0 1 [0 0 0] 0 0")
	e.beijing("2026-12-28 00:00:00")
	e.undo(wrong, http.StatusNoContent)
	expect("the refusal taken back", "day", "2026-12-27: 3 0 0 [0 0 0] 0 0")
	c := made()
	e.follow(u, k)
	e.judge(a, 1, nil)
	e.judge(b, 0, nil)
	e.judge(c, 2, nil)
	e.save(u, a)
	expect("judged", "day", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-27: 3 1 1 [1 0 0] 0 0")

	e.beijing("2026-12-29 10:00:00")
	e.edit(k, a, "x", 0, []any{})
	e.send(k, a)
	e.judge(a, 0, nil) // what is online stays as it is
	e.addVideo(k, a, "v2", post.VideoFresh)
	e.send(k, a)
	e.judge(a, 0, nil)
	e.edit(k, b, "x", 0, []any{})
	e.send(k, b)
	e.cancel(k, b)
	expect("edits, videos and submissions since", "day", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-27: 3 1 1 [1 0 0] 0 0")
	e.send(k, b)
	e.judge(b, 3, nil)
	expect("passed the second time", "day", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-27: 3 2 0 [1 0 1] 0 0")
	e.regrade(b, 1, http.StatusNoContent)
	e.takeDown(a)
	expect("another grade, and one taken down", "day", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-27: 3 1 1 [1 0 0] 0 0")
	e.hide(k, b, true) // which is up to the KOL and no verdict
	e.judge(wrong, 0, nil)
	expect("hidden, and refused again", "day", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-27: 3 1 2 [1 0 0] 0 0")

	expect("weeks begin on Monday", "week", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-21: 3 1 2 [1 0 0] 0 0")
	expect("one month", "month", "2026-12-01: 4 2 2 [1 1 0] 1 1")
	// Everything of these days goes into the next year's first week, and none into its first month.
	e.beijing("2027-01-01 00:00:00")
	expect("the week goes on", "week", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-21: 3 1 2 [1 0 0] 0 0")
	last := map[string]string{"day": "2026-12-19", "week": "2026-10-12", "month": "2026-02-01"}
	for by, n := range map[string]int{"day": 14, "week": 12, "month": 12} {
		out := e.staffDo("admin", boss, "GET", "/kols/"+k.id+"/stats?by="+by, nil, http.StatusOK)
		if all := items(out); len(all) != n || all[n-1]["from"] != last[by] || out["name"] != "KOL "+k.account {
			t.Fatalf("by %s: %v", by, out)
		}
	}

	// All KOLs in one period, but for those who have never logged in.
	all := func(query string) (from, mine string) {
		t.Helper()
		out := e.staffDo("admin", boss, "GET", "/stats?"+query, nil, http.StatusOK)
		rows := items(out)
		n := slices.IndexFunc(rows, func(r map[string]any) bool { return r["id"] == k.id })
		if n < 0 {
			return out["from"].(string), "not there"
		}
		if rows[n]["name"] != "KOL "+k.account || rows[n]["from"] != out["from"] {
			t.Fatalf("%v of %v", rows[n], out["from"])
		}
		return out["from"].(string), periodsOf(rows[n : n+1])
	}
	if _, mine := all("by=day"); mine != "not there" {
		t.Fatalf("never logged in: %s", mine)
	}
	e.exec(`UPDATE kols SET last_login_at = ? WHERE id = ?`, e.now, k.id)
	for _, c := range [][3]string{{"by=day", "2027-01-01", ""}, {"by=day&back=4", "2026-12-28", "2026-12-28: 1 1 0 [0 1 0] 1 1"},
		{"by=week&back=1", "2026-12-21", "2026-12-21: 3 1 2 [1 0 0] 0 0"},
		{"by=month&back=0", "2027-01-01", ""}, {"by=month&back=1", "2026-12-01", "2026-12-01: 4 2 2 [1 1 0] 1 1"}, {"by=month&back=999", "1943-10-01", ""}} {
		if from, mine := all(c[0]); from != c[1] || mine != c[2] {
			t.Errorf("%s: from %s: %s, want %s: %s", c[0], from, mine, c[1], c[2])
		}
	}
	for query, field := range map[string]string{"": "by", "by=year": "by", "by=day&back=x": "back", "by=day&back=-1": "back", "by=day&back=1000": "back"} {
		e.refused(call{method: "GET", path: "/api/v1/admin/stats?" + query, token: boss.token}, field)
	}
	e.refused(call{method: "GET", path: "/api/v1/admin/kols/" + k.id + "/stats?by=year", token: boss.token}, "by")
}

func TestAC123_DraftsAreNotPosts(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	expect := func(when, want string) {
		t.Helper()
		if got := e.stats(k, "day"); got != want {
			t.Fatalf("%s: %q, want %q", when, got, want)
		}
	}
	e.beijing("2026-12-27 12:00:00")
	id := e.kolFolder(k, "f")
	e.addVideo(k, id, "v", post.VideoFresh)
	expect("a draft", "")
	e.send(k, id)
	expect("sent in", "2026-12-27: 1 0 0 [0 0 0] 0 0")
	e.cancel(k, id)
	expect("called back before anybody has judged it", "")
	e.beijing("2026-12-28 12:00:00")
	e.send(k, id)
	e.judge(id, 0, nil)
	e.beijing("2026-12-29 12:00:00")
	e.send(k, id)
	e.cancel(k, id)
	expect("judged, sent in once more and called back", "2026-12-28: 1 0 1 [0 0 0] 0 0")
}

// No KOL gets rid of a refusal by deleting the post.
func TestRule_VerdictsOutlivePost(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	id := e.kolFolder(k, "gone")
	e.addVideo(k, id, "v", post.VideoFresh)
	e.send(k, id)
	e.judge(id, 0, nil)
	history := func() map[string]any {
		return items(e.desk("GET", "/verdicts?q="+k.account, nil, http.StatusOK))[0]
	}
	stats, want := e.stats(k, "month"), history()
	if stats != "2026-12-01: 1 0 1 [0 0 0] 0 0" || want["post_id"] != id || want["folder"] != "gone" {
		t.Fatalf("before: %s, %v", stats, want)
	}
	e.kolDo(k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
	want["post_id"], want["folder"] = nil, nil
	if got := history(); e.stats(k, "month") != stats || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("after: %s, %v, want %s, %v", e.stats(k, "month"), got, stats, want)
	}
	e.desk("GET", "/posts/"+id, nil, http.StatusNotFound)
	e.desk("POST", "/verdicts/"+want["id"].(string)+"/undo", nil, http.StatusNotFound)
}

// How many verdicts everybody together gave at the desk today, in Beijing.
func TestAC128_TodayFigures(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	made := func() string {
		id := e.kolFolder(k, "f")
		e.addVideo(k, id, "v", post.VideoFresh)
		e.send(k, id)
		return id
	}
	const evening, tomorrow = "2028-02-29 23:59:59", "2028-03-01 00:00:00"
	today := func(when string) (n [4]float64) {
		t.Helper()
		now := e.now
		e.beijing(when)
		for grade, count := range e.desk("GET", "/queue", nil, http.StatusOK)["today"].([]any) {
			n[grade] = count.(float64)
		}
		e.now = now
		return n
	}
	others, othersTomorrow := today(evening), today(tomorrow) // of tests whose clocks are later than this one
	expect := func(when string, want ...float64) {
		t.Helper()
		got := today(evening)
		for grade := range got {
			got[grade] -= others[grade]
		}
		if !slices.Equal(got[:], want) {
			t.Fatalf("%s: %v, want %v", when, got, want)
		}
	}
	e.beijing("2028-02-28 12:00:00")
	yesterday, a, b := made(), made(), made()
	e.beijing("2028-02-28 23:59:59")
	e.judge(yesterday, 1, nil)
	expect("a second before midnight", 0, 0, 0, 0)
	e.beijing("2028-02-29 00:00:00")
	e.judge(a, 0, nil)
	expect("at midnight", 1, 0, 0, 0)
	e.send(k, a)
	e.judge(a, 1, nil)
	expect("the same post again", 1, 1, 0, 0)
	e.staffDo("review", e.newStaff("review"), "PUT", "/queue/"+b, map[string]any{"stamp": e.item(b)["stamp"], "grade": 2}, http.StatusNoContent)
	expect("somebody else", 1, 1, 1, 0)
	e.edit(k, b, "x", 0, []any{})
	e.pass(k, b)
	e.addVideo(k, b, "v2", post.VideoFresh)
	e.pass(k, b)
	expect("an edit, and a video", 1, 1, 1, 2)
	e.edit(k, b, "y", 0, []any{})
	e.send(k, b)
	e.judge(b, 0, nil)
	expect("one more refusal", 2, 1, 1, 2)
	e.undo(b, http.StatusNoContent)
	expect("taken back", 1, 1, 1, 2)
	video := strings.Split(ids(e.list(k.token, "/api/v1/kol/posts/"+a+"/videos"), "id"), ",")[0]
	e.regrade(a, 2, http.StatusNoContent)
	e.judgeVideo(video, "x", http.StatusNoContent)
	e.judgeVideo(video, nil, http.StatusNoContent)
	e.takeDown(a)
	e.putBack(a)
	expect("the corrections in 已审记录", 1, 1, 1, 2)
	if got := today(tomorrow); got != othersTomorrow {
		t.Fatalf("the next day: %v, want %v", got, othersTomorrow)
	}
}
