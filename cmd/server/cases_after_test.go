package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// What the cases of chapters 9 to 13 are built from, besides the scene itself.

// draft makes a new post with one video that can be sent in; the post, its folder and the video go by this name.
func (s *scene) draft(name string) (id, video string) {
	s.t.Helper()
	p, _ := s.kolPost(s.k, name, name, 0, 0)
	id = p["id"].(string)
	return id, s.addVideo(s.k, id, name, post.VideoFresh)
}

// online is a draft that has passed, a minute after what came before, and is saved.
func (s *scene) online(name string) (id, video string) {
	s.t.Helper()
	s.wait()
	id, video = s.draft(name)
	s.pass(s.k, id)
	s.save(s.saver, id)
	return id, video
}

// look is the saver in the folder and the fan on the KOL's page: nothing is new to them any more, but what comes later.
func (s *scene) look(id string) {
	s.t.Helper()
	s.open(s.saver, id)
	s.kolPage(s.fan, s.k)
	s.wait()
}

// watched is a post with these videos that is online and saved, and nothing is new.
func (s *scene) watched(videos ...string) (id string, videoIDs []string) {
	s.t.Helper()
	s.wait()
	id, videoIDs = s.published(s.k, videos...)
	s.save(s.saver, id)
	s.look(id)
	return id, videoIDs
}

// amid is watched for a post that is neither the KOL's first nor his last, so that places shows when it moves.
func (s *scene) amid(videos ...string) (id string, videoIDs []string) {
	s.t.Helper()
	s.online("old")
	id, videoIDs = s.watched(videos...)
	s.online("new")
	s.look(id)
	return id, videoIDs
}

// orders is how the folders of the KOL's posts follow each other in 推荐, in 关注 and on his page: "a,b | b,a | b,a".
func (s *scene) orders() string {
	s.t.Helper()
	var out []string
	for _, feed := range [][]map[string]any{s.feed("", ""), s.feed("&following=1", s.discoverToken(s.fan)), s.kolFeed(s.k)} {
		var names []string
		for _, p := range feed {
			if p["kol"].(map[string]any)["id"] == s.k.id {
				names = append(names, p["folder_name"].(string))
			}
		}
		out = append(out, strings.Join(names, ","))
	}
	return strings.Join(out, " | ")
}

// folders is the 网盘 of the saver, the last saved first: "b pinned update, a".
func (s *scene) folders() string {
	s.t.Helper()
	var out []string
	for _, f := range s.list(s.saver.token, "/api/v1/saves?limit=50") {
		words := f["name"].(string)
		if f["pinned"] == true {
			words += " pinned"
		}
		if f["has_update"] == true {
			words += " update"
		}
		out = append(out, words)
	}
	return strings.Join(out, ", ")
}

// places is where a post stands: its publish time, the orders and the folders.
func (s *scene) places(id string) string {
	s.t.Helper()
	return s.publishedAt(id) + " / " + s.orders() + " / " + s.folders()
}

// pinFolder is the pin of the saver, not that of the KOL.
func (s *scene) pinFolder(id string) {
	s.t.Helper()
	s.must(call{method: "PUT", path: "/api/v1/saves/" + id + "/pin", token: s.saver.token}, http.StatusNoContent)
}

// write saves another text; it is not sent in.
func (s *scene) write(id, text string) {
	s.t.Helper()
	s.edit(s.k, id, text, 0, keep(0))
}

func (s *scene) deleteVideo(video string, want int) {
	s.t.Helper()
	s.kolDo(s.k, "DELETE", "/videos/"+video, nil, want)
}

// stamp is what the page of a reviewer who has the post before him sends along with the verdict.
func (s *scene) stamp(id string) string {
	s.t.Helper()
	return s.item(id)["stamp"].(string)
}

// expectPlay is what the saver gets who taps a video; he is a member for as long as he plays.
func (s *scene) expectPlay(video string, want int) {
	s.t.Helper()
	s.setExpiry(s.saver.id, s.now.Add(time.Hour))
	s.must(call{method: "GET", path: "/api/v1/videos/" + video + "/play", token: s.saver.token}, want)
}

// clock sets the time, in December 2026. A scene begins on the 20th.
func (s *scene) clock(day, hour int) { s.now = time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }

// stop and restore are the admin's. The KOL who is back has logged in again.
func (s *scene) stop(hidePosts bool) {
	s.t.Helper()
	s.setStopped(map[string]bool{"stopped": true, "hide_posts": hidePosts})
}

func (s *scene) restore() {
	s.t.Helper()
	s.setStopped(map[string]bool{"stopped": false})
	hash := sha256.Sum256([]byte("kol:" + s.k.token))
	s.exec(`UPDATE kols SET token_hash = ? WHERE id = ?`, hash[:], s.k.id)
}

func (s *scene) setStopped(body map[string]bool) {
	s.t.Helper()
	s.staffDo("admin", s.newStaff("admin"), "PUT", "/kols/"+s.k.id+"/stopped", body, http.StatusNoContent)
}

// Chapters 9 and 10: reviewers who change their mind, and times and order.
var casesAfter = map[string]func(s *scene){
	"9.1": func(s *scene) {
		a, _ := s.online("a")
		s.online("b")
		s.look(a)
		s.is("orders", s.orders(), "b,a | b,a | b,a")
		kol := fmt.Sprint(s.post(s.k, a))
		s.regrade(a, 1, http.StatusNoContent)
		s.expect(a, "published nothing live=a a:passed", "-", "card=a top folder=a")
		s.is("the KOL's answer", fmt.Sprint(s.post(s.k, a)), kol)
		s.is("orders", s.orders(), "a,b | b,a | b,a")
		s.is("records", s.records(), "judge=3, judge=3, grade=1")
		last := s.list(s.reviewer.token, "/api/v1/review/verdicts?limit=1&q="+s.k.account)[0]
		s.is("record", fmt.Sprint(last["by"], last["at"]), s.reviewer.name+at(s.now))
		s.is("today", s.today(), "0 0 0 2")

		s.write(a, "new")
		s.send(s.k, a)
		s.regrade(a, 2, http.StatusNoContent)
		s.expect(a, "published waiting live=a draft=new a:passed", "change new was=a a:passed", "card=a folder=a")
		s.is("orders", s.orders(), "a,b | b,a | b,a")
		s.judge(a, 3, nil)
		s.expect(a, "published nothing live=new a:passed", "-", "card=new folder=a")
		s.is("orders", s.orders(), "b,a | b,a | b,a")
	},
	"9.2": func(s *scene) {
		hidden, _ := s.online("hidden")
		down, _ := s.online("down")
		s.online("last")
		s.look(hidden)
		s.hide(s.k, hidden, true)
		s.takeDown(down)
		for _, id := range []string{hidden, down} {
			s.regrade(id, 1, http.StatusNoContent)
			s.is("grade", fmt.Sprint(s.desk("GET", "/posts/"+id, nil, http.StatusOK)["grade"]), "1")
		}
		s.expect(hidden, "hidden nothing hidden live=hidden hidden:passed", "-", "no card folder=hidden")
		s.expect(down, "rejected red live=down down=侵权 down:passed", "-", "no card no folder")
		s.is("orders", s.orders(), "last | last | last")
		s.hide(s.k, hidden, false)
		s.putBack(down)
		s.expect(hidden, "published nothing live=hidden hidden:passed", "-", "card=hidden top folder=hidden")
		s.expect(down, "published nothing live=down down:passed", "-", "card=down top folder=down")
		s.is("orders", s.orders(), "down,hidden,last | last,down,hidden | last,down,hidden")

		id, _ := s.draft("never online")
		s.regrade(id, 1, http.StatusConflict)
		s.send(s.k, id)
		s.regrade(id, 1, http.StatusConflict)
		s.judge(id, 0, nil)
		s.regrade(id, 1, http.StatusConflict)
		s.is("records", s.records(), "judge=3, judge=3, judge=3, down(侵权), grade=1, grade=1, back, judge=0(画质差)")
	},
	// A stopped KOL's video: see 12.7.
	"9.3": func(s *scene) {
		id, v := s.watched("a")
		s.judgeVideo(v[0], "模糊", http.StatusNoContent)
		s.expect(id, "published red nothing live=text a:refused(模糊)", "-", "card=text folder=")
		s.is("records", s.records(), "judge=3, refuse a(模糊)")
		s.is("today", s.today(), "0 0 0 1")
		s.kolDo(s.k, "PATCH", "/videos/"+v[0], map[string]any{"title": "x"}, http.StatusConflict)
		s.kolDo(s.k, "POST", "/videos/"+v[0]+"/cover-upload", nil, http.StatusConflict)
		if w := s.raw(call{method: "GET", path: "/api/v1/kol/hls/" + v[0] + ".m3u8", token: s.k.token}); w.Code != http.StatusOK {
			s.t.Fatalf("the KOL plays it: %d %s", w.Code, w.Body)
		}
		s.deleteVideo(v[0], http.StatusNoContent)

		fresh := s.addVideo(s.k, id, "fresh", post.VideoFresh)
		failed := s.addVideo(s.k, id, "failed", post.VideoFailed)
		s.judgeVideo(fresh, "模糊", http.StatusConflict)
		s.send(s.k, id)
		s.judgeVideo(fresh, "模糊", http.StatusConflict)
		s.judgeVideo(failed, "模糊", http.StatusConflict)
		s.expect(id, "published red waiting live=text fresh:fresh failed:failed", "change text gone=a fresh:fresh*", "card=text folder=")

		for _, c := range []struct {
			enter            func(s *scene, id string)
			kol, desk, users string
		}{
			{func(*scene, string) {}, "published red nothing live=text a:refused(模糊) b:passed", "-", "card=text folder=b"},
			{func(s *scene, id string) { s.hide(s.k, id, true) }, "hidden red nothing hidden live=text a:refused(模糊) b:passed", "-", "no card folder=b"},
			{func(s *scene, id string) { s.takeDown(id) }, "rejected red live=text down=侵权 a:refused(模糊) b:passed", "-", "no card no folder"},
			{func(s *scene, id string) { s.write(id, "new"); s.send(s.k, id) },
				"published red waiting live=text draft=new a:refused(模糊) b:passed", "change new was=text a:refused(模糊) b:passed", "card=text folder=b"},
		} {
			s := newScene(s.t)
			id, v := s.amid("a", "b")
			s.expectPlay(v[0], http.StatusOK)
			c.enter(s, id)
			was := s.places(id)
			s.judgeVideo(v[0], "模糊", http.StatusNoContent)
			s.expect(id, c.kol, c.desk, c.users)
			s.expectPlay(v[0], http.StatusNotFound)
			s.is("places", s.places(id), was)
		}
	},
	"9.4": func(s *scene) {
		id, v := s.watched("a", "b")
		s.write(id, "new")
		s.send(s.k, id)
		page := s.stamp(id)
		s.judgeVideo(v[0], "模糊", http.StatusNoContent)
		refused := func() {
			s.t.Helper()
			s.expect(id, "published red waiting live=text draft=new a:refused(模糊) b:passed",
				"change new was=text a:refused(模糊) b:passed", "card=text folder=b")
		}
		refused()
		s.tryJudge(id, page, 3, map[string]string{v[0]: "侵权"}, http.StatusConflict)
		refused()
		s.judgeVideo(v[0], nil, http.StatusNoContent)
		s.expect(id, "published waiting live=text draft=new a:passed b:passed", "change new was=text a:passed b:passed", "card=text folder=a,b")
		s.judgeVideo(v[0], "模糊", http.StatusNoContent)
		s.tryJudge(id, page, 3, nil, http.StatusNoContent)
		s.expect(id, "published red nothing live=new a:refused(模糊) b:passed", "-", "card=new folder=b")
		s.is("records", s.records(), "judge=3, refuse a(模糊), allow a, refuse a(模糊), judge=3")
	},
	"9.5": func(s *scene) {
		id, v := s.amid("a")
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": []string{b, v[0]}}, http.StatusNoContent)
		s.pass(s.k, id)
		s.expect(id, "published nothing live=text b:passed a:passed", "-", "card=text folder=b,a update dot")
		was := s.places(id)
		s.judgeVideo(b, "模糊", http.StatusNoContent)
		s.expect(id, "published red nothing live=text b:refused(模糊) a:passed", "-", "card=text folder=a")
		s.judgeVideo(b, nil, http.StatusNoContent)
		s.expect(id, "published nothing live=text b:passed a:passed", "-", "card=text folder=b,a update dot")
		s.is("places", s.places(id), was)

		s.look(id)
		s.takeDown(id)
		s.judgeVideo(b, "模糊", http.StatusNoContent)
		s.expect(id, "rejected red live=text down=侵权 b:refused(模糊) a:passed", "-", "no card no folder")
		s.judgeVideo(b, nil, http.StatusNoContent)
		s.expect(id, "rejected red live=text down=侵权 b:passed a:passed", "-", "no card no folder")
		s.putBack(id)
		s.expect(id, "published nothing live=text b:passed a:passed", "-", "card=text folder=b,a")
		s.is("records", s.records(), "judge=3, judge=3, judge=3, judge=3, refuse b(模糊), allow b, down(侵权), refuse b(模糊), allow b, back")
	},
	"9.6": func(s *scene) {
		id, v := s.watched("a", "b")
		s.expectPlay(v[0], http.StatusOK)
		s.takeDown(id)
		down := func() {
			s.t.Helper()
			s.expect(id, "rejected red live=text down=侵权 a:passed b:passed", "-", "no card no folder")
		}
		down()
		s.expectPlay(v[0], http.StatusNotFound)
		s.is("records", s.records(), "judge=3, down(侵权)")
		s.is("today", s.today(), "0 0 0 1")
		it := s.desk("GET", "/posts/"+id, nil, http.StatusOK)
		s.is("down_reason and refusal", fmt.Sprint(it["down_reason"], it["refusal"]), "侵权<nil>")
		s.send(s.k, id)
		s.cancel(s.k, id)
		down()
		s.write(id, "new")
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.deleteVideo(v[0], http.StatusNoContent)
		s.expect(id, "rejected red live=text draft=new down=侵权 b:passed c:fresh", "-", "no card no folder")
		s.send(s.k, id)

		never, _ := s.draft("never online")
		for _, id := range []string{id, never} {
			s.desk("PUT", "/posts/"+id+"/down", map[string]any{"reason": "侵权"}, http.StatusConflict)
		}
		s.putBack(id)
		s.expect(id, "published waiting live=text draft=new b:passed c:fresh", "change new was=text gone=a b:passed c:fresh*", "card=text folder=b")
	},
	"9.7": func(s *scene) {
		id, _ := s.amid("a")
		s.regrade(id, 1, http.StatusNoContent)
		s.pinFolder(id)
		was := s.places(id)
		s.takeDown(id)
		s.expect(id, "rejected red live=text down=侵权 a:passed", "-", "no card no folder")
		s.wait()
		s.putBack(id)
		s.expect(id, "published nothing live=text a:passed", "-", "card=text top folder=a")
		s.is("places", s.places(id), was)
		s.is("records", s.records(), "judge=3, judge=3, judge=3, grade=1, down(侵权), back")
		s.is("today", s.today(), "0 0 0 3")

		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.takeDown(id)
		s.putBack(id)
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
	},
	"9.8": func(s *scene) {
		id, v := s.amid("a", "b")
		was := s.places(id)
		s.write(id, "new")
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.takeDown(id)
		s.expect(id, "rejected red live=text draft=new down=侵权 a:passed b:passed c:fresh", "-", "no card no folder")
		s.putBack(id)
		s.expect(id, "published live=text draft=new a:passed b:passed c:fresh", "-", "card=text folder=a,b")
		s.is("places", s.places(id), was)

		s.send(s.k, id)
		s.judge(id, 0, nil)
		s.takeDown(id)
		s.expect(id, "rejected red live=text draft=new reason=画质差 down=侵权 a:passed b:passed c:fresh", "-", "no card no folder")
		s.write(id, "newer")
		s.deleteVideo(v[0], http.StatusNoContent)
		s.addVideo(s.k, id, "d", post.VideoFresh)
		s.putBack(id)
		s.expect(id, "published red live=text draft=newer reason=画质差 b:passed c:fresh d:fresh", "-", "card=text folder=b")
		s.is("places", s.places(id), was)
		s.pass(s.k, id)
		s.expect(id, "published nothing live=newer b:passed c:passed d:passed", "-", "card=newer folder=b,c,d update dot")
	},
	"9.9": func(s *scene) {
		id, _ := s.amid("a")
		was := s.places(id)
		s.write(id, "new")
		s.addVideo(s.k, id, "b", post.VideoFresh)
		sent := at(s.now)
		s.send(s.k, id)
		s.wait()
		later, _ := s.draft("later")
		s.send(s.k, later)
		page := s.stamp(id)
		s.takeDown(id)
		s.expect(id, "waiting red waiting live=text draft=new down=侵权 a:passed b:fresh",
			"change new was=text down=侵权 a:passed b:fresh*", "no card no folder")
		s.is("queue", s.queue(), id+","+later)
		s.tryJudge(id, page, 3, nil, http.StatusConflict)
		page = s.stamp(id)
		s.putBack(id)
		s.expect(id, "published waiting live=text draft=new a:passed b:fresh", "change new was=text a:passed b:fresh*", "card=text folder=a")
		s.is("places", s.places(id), was)
		s.is("queue", s.queue(), id+","+later)
		s.tryJudge(id, page, 3, nil, http.StatusConflict)
		s.wait()
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=new a:passed b:passed", "-", "card=new folder=a,b update dot")
		s.is("publish time", s.publishedAt(id), sent)

		// It passes while it is down: what the reviewer does not mark is back with it.
		c := s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		s.takeDown(id)
		s.judge(id, 3, map[string]string{c: "模糊"})
		s.expect(id, "published red nothing live=new a:passed b:passed c:refused(模糊)", "-", "card=new folder=a,b update dot")

		s.write(id, "newer")
		s.send(s.k, id)
		s.takeDown(id)
		s.cancel(s.k, id)
		s.expect(id, "rejected red live=new draft=newer down=侵权 a:passed b:passed c:refused(模糊)", "-", "no card no folder")
		s.write(id, "newest")
		s.send(s.k, id)
	},
	"9.10": func(s *scene) {
		for _, back := range []func(s *scene, id string){
			func(s *scene, id string) { s.putBack(id) },
			func(s *scene, id string) {
				s.send(s.k, id)
				s.expect(id, "waiting red waiting live=text down=侵权", "change text down=侵权 gone=a", "no card no folder")
				s.judge(id, 3, nil)
			},
		} {
			s := newScene(s.t)
			id, v := s.amid("a")
			was := s.places(id)
			s.takeDown(id)
			s.deleteVideo(v[0], http.StatusNoContent)
			s.expect(id, "rejected red live=text down=侵权", "-", "no card no folder")
			back(s, id)
			s.expect(id, "published nothing live=text", "-", "card=text folder=")
			s.is("places", s.places(id), was)
		}
	},
	"9.11": func(s *scene) {
		id, v := s.amid("a", "b")
		s.takeDown(id)
		s.write(id, "new")
		s.send(s.k, id)
		s.judge(id, 0, nil)
		s.kolDo(s.k, "PATCH", "/posts/"+id, map[string]any{"folder_name": "renamed"}, http.StatusOK)
		s.kolDo(s.k, "PATCH", "/videos/"+v[0], map[string]any{"title": "A"}, http.StatusOK)
		s.kolDo(s.k, "POST", "/videos/"+v[0]+"/cover-upload", nil, http.StatusOK)
		s.exec(`UPDATE videos SET cover_key = 'newcover' WHERE id = ?`, v[0])
		s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": []string{v[1], v[0]}}, http.StatusNoContent)
		s.pin(s.k, id, true)
		s.expect(id, "rejected red pinned live=text draft=new reason=画质差 down=侵权 b:passed A:passed", "-", "no card no folder")
		s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusOK)
		s.expect(id, "rejected red pinned live=text reason=画质差 down=侵权 b:passed A:passed", "-", "no card no folder")
		s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusConflict)
		s.hide(s.k, id, true)
		s.expect(id, "rejected red hidden pinned live=text reason=画质差 down=侵权 b:passed A:passed", "-", "no card no folder")
		s.putBack(id)
		s.expect(id, "hidden nothing hidden pinned live=text b:passed A:passed", "-", "no card folder=b,A")
		s.is("orders", s.orders(), "new,old | new,old | new,old")

		s.takeDown(id)
		s.hide(s.k, id, false)
		s.putBack(id)
		s.expect(id, "published nothing pinned live=text b:passed A:passed", "-", "card=text folder=b,A")
		s.is("orders", s.orders(), "new,renamed,old | new,renamed,old | renamed,new,old")
		if cover := s.open(s.saver, id)[1]["cover_url"].(string); !strings.Contains(cover, "newcover") {
			s.t.Fatalf("cover %s", cover)
		}
	},
	"9.12": func(s *scene) {
		for _, c := range []struct {
			change                    func(s *scene, id string, v []string)
			waits, desk, after, users string
		}{
			{func(*scene, string, []string) {}, "a:passed b:passed", "a:passed b:passed", "nothing live=text a:passed b:passed", "folder=a,b"},
			{func(s *scene, _ string, v []string) { s.deleteVideo(v[1], http.StatusNoContent) },
				"a:passed", "gone=b a:passed", "nothing live=text a:passed", "folder=a"},
			{func(s *scene, id string, _ []string) { s.addVideo(s.k, id, "c", post.VideoFailed) },
				"a:passed b:passed c:failed", "a:passed b:passed", "red nothing live=text a:passed b:passed c:failed", "folder=a,b"},
		} {
			s := newScene(s.t)
			id, v := s.amid("a", "b")
			s.pinFolder(id)
			was := s.places(id)
			s.takeDown(id)
			c.change(s, id, v)
			s.wait()
			s.send(s.k, id)
			s.expect(id, "waiting red waiting live=text down=侵权 "+c.waits, "change text down=侵权 "+c.desk, "no card no folder")
			s.judge(id, 3, nil)
			s.expect(id, "published "+c.after, "-", "card=text "+c.users)
			s.is("places", s.places(id), was)
		}

		id, v := s.watched("a", "b")
		s.hide(s.k, id, true)
		s.takeDown(id)
		s.send(s.k, id)
		s.judge(id, 3, map[string]string{v[1]: "侵权"})
		s.expect(id, "hidden red nothing hidden live=text a:passed b:refused(侵权)", "-", "no card folder=a")
	},
	"9.13": func(s *scene) {
		id, v := s.watched("a", "b")
		s.takeDown(id)
		s.send(s.k, id)
		s.wait()
		later, _ := s.draft("later")
		s.send(s.k, later)
		for _, c := range []struct {
			marks  map[string]string
			videos string
		}{
			{nil, "a:passed b:passed"},
			{map[string]string{v[0]: "模糊", v[1]: "侵权"}, "a:refused(模糊) b:refused(侵权)"},
		} {
			s.judge(id, 0, c.marks)
			s.expect(id, "rejected red live=text reason=画质差 down=侵权 "+c.videos, "-", "no card no folder")
			s.is("undo", s.canUndo(id), "yes")
			s.undo(id, http.StatusNoContent)
			s.expect(id, "waiting red waiting live=text reason=画质差 down=侵权 a:passed b:passed",
				"change text down=侵权 a:passed b:passed", "no card no folder")
			s.is("queue", s.queue(), id+","+later)
		}
		s.judge(id, 0, nil)
		s.write(id, "new")
		s.is("undo", s.canUndo(id), "changed")
		s.undo(id, http.StatusConflict)
		s.send(s.k, id)
		s.expect(id, "waiting red waiting live=text draft=new reason=画质差 down=侵权 a:passed b:passed",
			"change new was=text rejected=画质差 down=侵权 a:passed b:passed", "no card no folder")
		s.is("records", s.records(), "judge=3, down(侵权), judge=0(画质差)~, judge=0(画质差)~, judge=0(画质差)")
	},
	"9.14": func(s *scene) {
		id, _ := s.amid("a")
		was := s.places(id)
		s.takeDown(id)
		s.send(s.k, id)
		page := s.stamp(id)
		s.wait()
		s.putBack(id)
		s.expect(id, "published waiting nothing live=text a:passed", "-", "card=text folder=a")
		s.tryJudge(id, page, 3, nil, http.StatusConflict)
		st, out := s.tryEdit(s.k, id, s.post(s.k, id)["version"].(string), "new", 0, keep(0))
		expectErr(s.t, st, out, http.StatusConflict, "INVALID_STATE")
		s.cancelDead()
		s.expect(id, "published nothing live=text a:passed", "-", "card=text folder=a")
		s.is("places", s.places(id), was)
	},
	"9.15": func(s *scene) {
		for _, c := range []struct {
			change                  func(s *scene, id string)
			kol, desk, after, users string
		}{
			{func(s *scene, id string) { s.write(id, "new") },
				"live=text draft=new a:passed", "change new was=text a:passed", "live=new a:passed", "card=new folder=a"},
			{func(s *scene, id string) { s.addVideo(s.k, id, "b", post.VideoFresh) },
				"live=text a:passed b:fresh", "change text a:passed b:fresh*", "live=text a:passed b:passed", "card=text folder=a,b update dot"},
		} {
			s := newScene(s.t)
			id, _ := s.amid("a")
			was := s.places(id)
			s.takeDown(id)
			c.change(s, id)
			s.send(s.k, id)
			page := s.stamp(id)
			s.wait()
			s.putBack(id)
			s.expect(id, "published waiting "+c.kol, c.desk, "card=text folder=a")
			s.is("places", s.places(id), was)
			s.tryJudge(id, page, 3, nil, http.StatusConflict)
			s.judge(id, 3, nil)
			s.expect(id, "published nothing "+c.after, "-", c.users)
		}
	},
	"9.16": func(s *scene) {
		for _, c := range []struct {
			change             func(s *scene, id string)
			down, after, users string
		}{
			{func(*scene, string) {}, "live=text reason=画质差 down=侵权 a:passed", "published nothing live=text a:passed", "card=text folder=a"},
			{func(s *scene, id string) { s.hide(s.k, id, true) },
				"hidden live=text reason=画质差 down=侵权 a:passed", "hidden nothing hidden live=text a:passed", "no card folder=a"},
			{func(s *scene, id string) { s.write(id, "new") },
				"live=text draft=new reason=画质差 down=侵权 a:passed", "published red live=text draft=new reason=画质差 a:passed", "card=text folder=a"},
			{func(s *scene, id string) { s.addVideo(s.k, id, "b", post.VideoFresh) },
				"live=text reason=画质差 down=侵权 a:passed b:fresh", "published red live=text reason=画质差 a:passed b:fresh", "card=text folder=a"},
			{func(s *scene, id string) { s.addVideo(s.k, id, "b", post.VideoFailed) },
				"live=text reason=画质差 down=侵权 a:passed b:failed", "published red nothing live=text reason=画质差 a:passed b:failed", "card=text folder=a"},
		} {
			s := newScene(s.t)
			id, _ := s.amid("a")
			was := s.places(id)
			s.takeDown(id)
			c.change(s, id)
			s.send(s.k, id)
			s.judge(id, 0, nil)
			s.expect(id, "rejected red "+c.down, "-", "no card no folder")
			s.is("undo", s.canUndo(id), "yes")
			s.putBack(id)
			s.expect(id, c.after, "-", c.users)
			s.is("undo", s.canUndo(id), "changed")
			s.undo(id, http.StatusConflict)
			s.hide(s.k, id, false)
			s.is("places", s.places(id), was)
		}
	},
	"9.17": func(s *scene) {
		for _, text := range []string{"text", "new"} {
			s := newScene(s.t)
			id, _ := s.amid("a")
			s.is("before", s.orders()+" / "+s.folders(), "new,folder,old | new,folder,old | new,folder,old / new, folder, old")
			s.takeDown(id)
			s.addVideo(s.k, id, "b", post.VideoFresh)
			words := text
			if text == "new" {
				s.write(id, text)
				words = "new was=text"
			}
			s.wait()
			sent := at(s.now)
			s.send(s.k, id)
			s.expect(id, "", "change "+words+" down=侵权 a:passed b:fresh*", "no card no folder")
			s.wait()
			s.judge(id, 3, nil)
			s.expect(id, "published nothing live="+text+" a:passed b:passed", "-", "card="+text+" folder=a,b update dot")
			s.is("places", s.places(id), sent+" / folder,new,old | folder,new,old | folder,new,old / new, folder update, old")
		}
	},
	"9.18": func(s *scene) {
		id, _ := s.watched("a")
		s.write(id, "new")
		s.pass(s.k, id)
		s.expect(id, "published nothing live=new a:passed", "-", "card=new folder=a")
		passed := s.list(s.reviewer.token, "/api/v1/review/verdicts?limit=1&q="+s.k.account)[0]["id"].(string)
		s.desk("POST", "/verdicts/"+passed+"/undo", nil, http.StatusConflict)
		if n := s.rows(`SELECT id FROM versions WHERE post_id = ?`, id); n != 1 {
			s.t.Fatalf("%d versions are left", n)
		}
		s.takeDown(id)
		s.expect(id, "rejected red live=new down=侵权 a:passed", "-", "no card no folder")
		s.putBack(id)
		s.write(id, "newest")
		s.send(s.k, id)
		s.expect(id, "published waiting live=new draft=newest a:passed", "change newest was=new a:passed", "card=new folder=a")
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=newest a:passed", "-", "card=newest folder=a")
	},
	"9.19": func(s *scene) {
		id, v := s.watched("a", "b")
		s.online("c")
		s.look(id)
		first, second := s.newStaff("review"), s.newStaff("review")
		down, video := "/posts/"+id+"/down", "/videos/"+v[0]+"/verdict"
		for _, c := range []struct {
			path       string
			reason     any
			kol, users string
		}{
			{down, "侵权", "rejected red live=text down=侵权 a:passed b:passed", "no card no folder"},
			{down, nil, "published nothing live=text a:passed b:passed", "card=text folder=a,b"},
			{video, "模糊", "published red nothing live=text a:refused(模糊) b:passed", "card=text folder=b"},
			{video, nil, "published nothing live=text a:passed b:passed", "card=text folder=a,b"},
		} {
			s.staffDo("review", first, "PUT", c.path, map[string]any{"reason": c.reason}, http.StatusNoContent)
			s.expect(id, c.kol, "-", c.users)
			s.staffDo("review", second, "PUT", c.path, map[string]any{"reason": c.reason}, http.StatusConflict)
			s.expect(id, c.kol, "-", c.users)
		}
		s.staffDo("review", first, "PUT", down, map[string]any{"reason": "侵权"}, http.StatusNoContent)
		s.staffDo("review", second, "PUT", video, map[string]any{"reason": "模糊"}, http.StatusNoContent)
		s.expect(id, "rejected red live=text down=侵权 a:refused(模糊) b:passed", "-", "no card no folder")
		s.putBack(id)

		s.staffDo("review", first, "PUT", "/posts/"+id+"/grade", map[string]any{"grade": 1}, http.StatusNoContent)
		s.is("orders", s.orders(), "folder,c | c,folder | c,folder")
		s.staffDo("review", second, "PUT", "/posts/"+id+"/grade", map[string]any{"grade": 3}, http.StatusNoContent)
		s.is("orders", s.orders(), "c,folder | c,folder | c,folder")
		s.is("records", s.records(), "judge=3, judge=3, down(侵权), back, refuse a(模糊), allow a, down(侵权), refuse a(模糊), back, grade=1, grade=3")
	},
	"9.20": func(s *scene) {
		for _, c := range []struct {
			hidden, again bool
			after, users  string
		}{
			{false, false, "published nothing live=text a:passed b:passed", "card=text folder=a,b update dot"},
			{false, true, "published nothing live=text a:passed b:passed", "card=text folder=a,b update dot"},
			{true, false, "hidden nothing hidden live=text a:passed b:passed", "no card folder=a,b update"},
			{true, true, "hidden nothing hidden live=text a:passed b:passed", "no card folder=a,b update"},
		} {
			s := newScene(s.t)
			id, _ := s.amid("a")
			was := s.publishedAt(id) + s.orders()
			b := s.addVideo(s.k, id, "b", post.VideoFresh)
			s.send(s.k, id)
			s.judge(id, 3, map[string]string{b: "模糊"})
			s.hide(s.k, id, c.hidden)
			s.takeDown(id)
			s.wait()
			s.judgeVideo(b, nil, http.StatusNoContent)
			s.is("list", s.post(s.k, id)["list"].(string), "rejected")
			s.expect(id, "", "-", "no card no folder")
			if c.again {
				s.send(s.k, id)
				s.judge(id, 3, nil)
			} else {
				s.putBack(id)
			}
			s.expect(id, c.after, "-", c.users)
			s.hide(s.k, id, false)
			s.is("publish time and orders", s.publishedAt(id)+s.orders(), was)
		}
	},
	"10.1": func(s *scene) {
		s.clock(21, 10)
		a, video := s.draft("a")
		s.becomes(video, post.VideoProcessing)
		s.send(s.k, a)
		s.expect(a, "waiting waiting processing draft=a a:processing", "-", "no card no folder")
		s.clock(21, 11)
		b, _ := s.draft("b")
		s.send(s.k, b)
		s.clock(21, 13)
		s.becomes(video, post.VideoFresh)
		s.is("queue", s.queue(), a+","+b)
		s.clock(21, 14)
		s.judge(b, 3, nil)
		s.kolPage(s.fan, s.k)
		s.clock(21, 18)
		s.judge(a, 3, nil)
		s.expect(a, "published nothing live=a a:passed", "-", "card=a no folder dot")
		s.is("publish time", s.publishedAt(a), "2026-12-21T10:00:00Z")
		s.is("orders", s.orders(), "b,a | b,a | b,a")

		s.clock(22, 10)
		c, _ := s.draft("c")
		s.send(s.k, c)
		s.clock(22, 11)
		s.cancel(s.k, c)
		s.clock(22, 12)
		s.send(s.k, c)
		s.clock(22, 18)
		s.judge(c, 3, nil)
		s.is("publish time", s.publishedAt(c), "2026-12-22T12:00:00Z")

		s.clock(23, 10)
		d, _ := s.draft("d")
		for _, hour := range []int{10, 12} {
			s.clock(23, hour)
			s.send(s.k, d)
			s.clock(23, hour+1)
			s.judge(d, 0, nil)
			s.expect(d, "rejected red draft=d reason=画质差 d:fresh", "-", "no card no folder dot")
		}
		s.clock(23, 14)
		s.send(s.k, d)
		s.clock(23, 18)
		s.judge(d, 3, nil)
		s.expect(d, "published nothing live=d d:passed", "-", "card=d no folder dot")
		s.is("publish time", s.publishedAt(d), "2026-12-23T14:00:00Z")
		verdicts := s.list(s.reviewer.token, "/api/v1/review/verdicts?limit=3&q="+s.k.account)
		for n, want := range []string{"2026-12-23T18:00:00Z 3 <nil>", "2026-12-23T13:00:00Z 0 画质差", "2026-12-23T11:00:00Z 0 画质差"} {
			v := verdicts[n]
			s.is("verdict", fmt.Sprintf("%s %v %v by %s", v["at"], v["grade"], v["reason"], v["by"]), want+" by "+s.reviewer.name)
		}

		s = newScene(s.t)
		for _, p := range []struct {
			name        string
			hour, grade int
		}{{"top8", 8, 1}, {"good12", 12, 2}, {"17", 17, 3}, {"19", 19, 3}, {"21", 21, 3}} {
			s.clock(24, p.hour)
			id, _ := s.draft(p.name)
			s.send(s.k, id)
			s.judge(id, p.grade, nil)
		}
		s.is("orders", s.orders(), "21,top8,19,good12,17 | 21,19,17,good12,top8 | 21,19,17,good12,top8")
	},
	"10.2": func(s *scene) {
		id, v := s.amid("a", "b")
		was := s.places(id)
		for _, c := range []struct {
			do    func()
			users string
		}{
			{func() { s.write(id, "new"); s.pass(s.k, id) }, "card=new folder=a,b"},
			{func() { s.edit(s.k, id, "picture", 1, keep(1)); s.fill(id); s.pass(s.k, id) }, "card=picture folder=a,b"},
			{func() { s.takeDown(id); s.putBack(id) }, "card=picture folder=a,b"},
			{func() { s.takeDown(id); s.pass(s.k, id) }, "card=picture folder=a,b"},
			{func() { s.hide(s.k, id, true); s.hide(s.k, id, false) }, "card=picture folder=a,b"},
			{func() { s.pin(s.k, id, true); s.pin(s.k, id, false) }, "card=picture folder=a,b"},
			{func() {
				for _, name := range []string{"another", "folder"} {
					s.kolDo(s.k, "PATCH", "/posts/"+id, map[string]any{"folder_name": name}, http.StatusOK)
				}
			}, "card=picture folder=a,b"},
			{func() { s.exec(`UPDATE videos SET cover_key = 'newcover' WHERE id = ?`, v[0]) }, "card=picture folder=a,b"},
			{func() {
				s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": []string{v[1], v[0]}}, http.StatusNoContent)
			}, "card=picture folder=b,a"},
		} {
			s.wait()
			c.do()
			s.expect(id, "", "-", c.users)
			s.is("places", s.places(id), was)
		}

		s.write(id, "newest")
		s.send(s.k, id)
		s.desk("PUT", "/queue/"+id, map[string]any{"stamp": s.stamp(id), "videos": map[string]string{}}, http.StatusBadRequest)
		s.judge(id, 1, nil)
		s.is("orders", s.orders(), "folder,new,old | new,folder,old | new,folder,old")
	},
	"10.3": func(s *scene) {
		s.clock(21, 0)
		a, _ := s.online("a")
		s.regrade(a, 1, http.StatusNoContent)
		s.clock(21, 1)
		s.online("b")
		s.look(a)
		s.is("orders", s.orders(), "a,b | b,a | b,a")
		s.addVideo(s.k, a, "v", post.VideoFresh)
		w := s.addVideo(s.k, a, "w", post.VideoFresh)
		s.clock(21, 10)
		s.send(s.k, a)
		s.clock(21, 18)
		s.judge(a, 2, map[string]string{w: "模糊"})
		s.expect(a, "published red nothing live=a a:passed v:passed w:refused(模糊)", "-", "card=a folder=a,v update dot")
		s.is("publish time", s.publishedAt(a), "2026-12-21T10:00:00Z")
		s.is("orders", s.orders(), "a,b | a,b | a,b")
		for _, hour := range []int{14, 16} { // around 10 and the 6 hours of the new grade
			s.clock(21, hour)
			s.online(fmt.Sprint(hour + 1))
		}
		s.is("orders", s.orders(), "17,a,15,b | 17,15,a,b | 17,15,a,b")

		s.look(a)
		was := s.places(a)
		s.clock(22, 0)
		x, y := s.addVideo(s.k, a, "x", post.VideoFresh), s.addVideo(s.k, a, "y", post.VideoFresh)
		s.send(s.k, a)
		s.judge(a, 2, map[string]string{x: "模糊", y: "模糊"})
		s.expect(a, "published red nothing live=a a:passed v:passed w:refused(模糊) x:refused(模糊) y:refused(模糊)", "-", "card=a folder=a,v")
		s.is("places", s.places(a), was)
		for _, video := range []string{w, x, y} {
			s.deleteVideo(video, http.StatusNoContent)
		}
		s.addVideo(s.k, a, "x", post.VideoFailed)
		s.addVideo(s.k, a, "y", post.VideoFailed)
		s.write(a, "new")
		s.send(s.k, a)
		s.judge(a, 2, nil)
		s.expect(a, "published red nothing live=new a:passed v:passed x:failed y:failed", "-", "card=new folder=a,v")
		s.is("places", s.places(a), was)
	},
	"10.4": func(s *scene) {
		a, _ := s.online("a")
		s.online("b")
		s.wait()
		v := s.addVideo(s.k, a, "v", post.VideoFresh)
		s.pass(s.k, a)
		s.look(a)
		was := s.places(a)
		s.is("orders", s.orders(), "a,b | a,b | a,b")
		s.deleteVideo(v, http.StatusNoContent)
		s.expect(a, "published nothing live=a a:passed", "-", "card=a folder=a")
		s.is("places", s.places(a), was)

		w, x := s.addVideo(s.k, a, "w", post.VideoFresh), s.addVideo(s.k, a, "x", post.VideoFresh)
		s.send(s.k, a)
		s.judge(a, 3, map[string]string{x: "模糊"})
		s.look(a)
		was = s.places(a)
		s.judgeVideo(w, "模糊", http.StatusNoContent)
		s.expect(a, "published red nothing live=a a:passed w:refused(模糊) x:refused(模糊)", "-", "card=a folder=a")
		s.is("places", s.places(a), was)

		s.online("c")
		s.look(a)
		s.judgeVideo(x, nil, http.StatusNoContent)
		s.expect(a, "published red nothing live=a a:passed w:refused(模糊) x:passed", "-", "card=a folder=a,x update dot")
		s.is("orders", s.orders(), "c,a,b | c,a,b | c,a,b")
	},
	"10.5": func(s *scene) {
		old, _ := s.online("old")
		s.addVideo(s.k, old, "v", post.VideoFresh)
		sent := at(s.now)
		s.send(s.k, old)
		s.wait()
		s.judge(old, 0, nil)
		s.now = s.now.Add(3 * 7 * 24 * time.Hour)
		s.online("new")
		s.look(old)
		later, _ := s.draft("later")
		s.send(s.k, later)
		s.undo(old, http.StatusNoContent)
		s.is("queue", s.queue(), old+","+later)
		s.stop(false)
		s.is("queue", s.queue(), "")
		s.restore()
		s.is("queue", s.queue(), old+","+later)
		s.judge(old, 3, nil)
		s.expect(old, "published nothing live=old old:passed v:passed", "-", "card=old folder=old,v update dot")
		s.is("publish time", s.publishedAt(old), sent)
		s.is("orders", s.orders(), "new,old | new,old | new,old")
	},
	"10.6": func(s *scene) {
		a, _ := s.online("a")
		s.online("b")
		s.look(a)
		kol, published := fmt.Sprint(s.post(s.k, a)), s.publishedAt(a)
		for _, c := range []struct {
			grade         int
			users, orders string
		}{
			{1, "card=a top folder=a", "a,b | b,a | b,a"},
			{2, "card=a folder=a", "a,b | b,a | b,a"},
			{3, "card=a folder=a", "b,a | b,a | b,a"},
			{1, "card=a top folder=a", "a,b | b,a | b,a"},
		} {
			s.now = s.now.Add(30 * 24 * time.Hour)
			s.regrade(a, c.grade, http.StatusNoContent)
			s.expect(a, "published nothing live=a a:passed", "-", c.users)
			s.is("orders", s.orders(), c.orders)
			s.is("publish time", s.publishedAt(a), published)
			s.is("the KOL's answer", fmt.Sprint(s.post(s.k, a)), kol)
		}
		s.now = s.now.Add(365 * 24 * time.Hour)
		s.hide(s.k, a, true)
		s.expect(a, "hidden nothing hidden live=a a:passed", "-", "no card folder=a")
		s.hide(s.k, a, false)
		s.expect(a, "published nothing live=a a:passed", "-", "card=a top folder=a")
		s.takeDown(a)
		s.expect(a, "rejected red live=a down=侵权 a:passed", "-", "no card no folder")
		s.putBack(a)
		s.expect(a, "published nothing live=a a:passed", "-", "card=a top folder=a")
	},
	"10.7": func(s *scene) {
		posts := map[string]string{}
		for _, name := range []string{"a", "b", "c", "d"} {
			posts[name], _ = s.online(name)
		}
		s.look(posts["d"])
		s.pinFolder(posts["b"])
		pin := func(names ...string) {
			for _, name := range names {
				s.wait()
				s.pin(s.k, posts[name], true)
			}
		}
		own := func(list string) string { return ids(s.list(s.k.token, "/api/v1/kol/posts?list="+list), "folder_name") }

		pin("a", "c", "b")
		s.is("orders", s.orders(), "d,c,b,a | d,c,b,a | b,c,a,d")
		s.pin(s.k, posts["c"], false)
		s.is("orders", s.orders(), "d,c,b,a | d,c,b,a | b,a,d,c")
		s.expect(posts["b"], "published nothing pinned live=b b:passed", "-", "card=b folder=b")
		s.is("the KOL's list", own("published"), "d,c,b,a")
		s.is("folders", s.folders(), "d, c, b pinned, a")

		s.hide(s.k, posts["c"], true)
		s.takeDown(posts["d"])
		posts["e"], _ = s.draft("e")
		s.wait()
		s.draft("f")
		pin("d", "c", "e")
		s.expect(posts["c"], "hidden nothing hidden pinned live=c c:passed", "-", "no card folder=c")
		s.expect(posts["d"], "rejected red pinned live=d down=侵权 d:passed", "-", "no card no folder")
		s.expect(posts["e"], "draft pinned draft=e e:fresh", "-", "no card no folder")
		s.is("the KOL's list", own("draft"), "f,e")
		s.hide(s.k, posts["c"], false)
		s.putBack(posts["d"])
		s.pass(s.k, posts["e"])
		s.is("orders", s.orders(), "e,d,c,b,a | e,d,c,b,a | e,c,d,b,a")
	},
}
