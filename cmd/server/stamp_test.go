package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// submission is a paid post that is online and waits with an edit. In its folder there is a video of every kind that a reviewer
// sees, and one that failed.
type submission struct {
	id, passed, fresh, refused, failed string
}

func (e *env) submission(k kolAccount) submission {
	e.t.Helper()
	s := submission{id: e.paidPost(k, "video", "f")}
	s.passed, s.refused = e.addVideo(k, s.id, "passed", post.VideoFresh), e.addVideo(k, s.id, "refused", post.VideoFresh)
	e.pass(k, s.id)
	e.judgeVideo(s.refused, "模糊", http.StatusNoContent)
	s.fresh, s.failed = e.addVideo(k, s.id, "fresh", post.VideoFresh), e.addVideo(k, s.id, "failed", post.VideoFailed)
	e.edit(k, s.id, "edited", 0, []any{})
	e.send(k, s.id)
	return s
}

// What a reviewer says holds for what he had before him, and for nothing else (rule 21).
func TestRule_Stamp(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	later := func(s submission, happens func(s submission), want int) {
		t.Helper()
		stamp := e.item(s.id)["stamp"].(string)
		e.now = e.now.Add(time.Second)
		happens(s)
		before := e.stored(testDB, s.id)
		e.tryJudge(s.id, stamp, 2, nil, want)
		if after := e.stored(testDB, s.id); (after == before) != (want == http.StatusConflict) {
			t.Fatalf("before\n%s after\n%s", before, after)
		}
	}
	for name, happens := range map[string]func(s submission){
		"cancelled and sent in as it is": func(s submission) { e.cancel(k, s.id); e.send(k, s.id) },
		"changed and sent in":            func(s submission) { e.cancel(k, s.id); e.edit(k, s.id, "again", 0, []any{}); e.send(k, s.id) },
		"a passed video deleted":         func(s submission) { e.kolDo(k, "DELETE", "/videos/"+s.passed, nil, http.StatusNoContent) },
		"a refused video deleted":        func(s submission) { e.kolDo(k, "DELETE", "/videos/"+s.refused, nil, http.StatusNoContent) },
		"judged by somebody else":        func(s submission) { e.judge(s.id, 0, nil) },
		"taken down":                     func(s submission) { e.takeDown(s.id) },
	} {
		t.Log(name)
		later(e.submission(k), happens, http.StatusConflict)
	}
	down := e.submission(k)
	e.takeDown(down.id)
	t.Log("put back")
	later(down, func(s submission) { e.putBack(s.id) }, http.StatusConflict)

	for name, happens := range map[string]func(s submission){
		"nothing": func(s submission) {},
		"folder renamed": func(s submission) {
			e.kolDo(k, "PATCH", "/posts/"+s.id, map[string]any{"folder_name": "x"}, http.StatusOK)
		},
		"video renamed": func(s submission) {
			e.kolDo(k, "PATCH", "/videos/"+s.fresh, map[string]any{"title": "x"}, http.StatusOK)
		},
		"another price": func(s submission) {
			e.kolDo(k, "PATCH", "/posts/"+s.id, map[string]any{"price": 60}, http.StatusOK)
		},
		"another cover":        func(s submission) { e.exec(`UPDATE videos SET cover_key = 'c' WHERE id = ?`, s.fresh) },
		"another folder cover": func(s submission) { e.exec(`UPDATE posts SET front_key = 'c' WHERE id = ?`, s.id) },
		"another order": func(s submission) {
			e.must(orderCall(k, s.id, s.failed, s.fresh, s.refused, s.passed), http.StatusNoContent)
		},
		"pinned":             func(s submission) { e.pin(k, s.id, true) },
		"hidden":             func(s submission) { e.hide(k, s.id, true) },
		"another grade":      func(s submission) { e.regrade(s.id, 1, http.StatusNoContent) },
		"passed one refused": func(s submission) { e.judgeVideo(s.passed, "抖动", http.StatusNoContent) },
		"refused one passed": func(s submission) { e.judgeVideo(s.refused, nil, http.StatusNoContent) },
		"failed one deleted": func(s submission) { e.kolDo(k, "DELETE", "/videos/"+s.failed, nil, http.StatusNoContent) },
	} {
		t.Log(name)
		later(e.submission(k), happens, http.StatusNoContent)
	}
}
