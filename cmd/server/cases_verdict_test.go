package main

import (
	"fmt"
	"net/http"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// sent is a new post, sent in, with these videos; it returns their ids by title.
func (s *scene) sent(titles ...string) (id string, videos map[string]string) {
	s.t.Helper()
	id, videos = s.kolFolder(s.k, "f"), map[string]string{}
	for _, title := range titles {
		videos[title] = s.addVideo(s.k, id, title, post.VideoFresh)
	}
	s.send(s.k, id)
	return id, videos
}

// Chapters 3 and 4: the first verdict on a new post, and what comes after a refusal.
var casesFirstVerdict = map[string]func(s *scene){
	"3.1": func(s *scene) {
		for _, c := range []struct {
			grade       int
			card, today string
		}{{1, "card=text top", "0 1 0 0"}, {2, "card=text", "0 0 1 0"}, {3, "card=text", "0 0 0 1"}} {
			s := newScene(s.t)
			id := s.kolFolder(s.k, "f")
			s.addVideo(s.k, id, "v", post.VideoFresh)
			s.addVideo(s.k, id, "w", post.VideoFailed)
			s.send(s.k, id)
			sent := at(s.now)
			s.wait()
			st, out := s.trySave(s.saver, id)
			expectErr(s.t, st, out, http.StatusNotFound, "NOT_FOUND")
			s.judge(id, c.grade, nil)
			s.save(s.saver, id)
			s.expect(id, "published red nothing live=text v:passed w:failed", "-", c.card+" folder=v dot")
			s.is("published", s.publishedAt(id), sent)
			s.is("today", s.today(), c.today)
			s.is("records", s.records(), fmt.Sprint("judge=", c.grade))
			s.is("the KOL's grade", fmt.Sprint(s.post(s.k, id)["grade"]), fmt.Sprint(c.grade))
		}
	},
	"3.2": func(s *scene) {
		id, _ := s.sent("v")
		s.judge(id, 0, nil)
		s.expect(id, "rejected red draft=text reason=画质差 v:fresh", "-", "no card no folder")
		s.is("today", s.today(), "1 0 0 0")
		s.is("records", s.records(), "judge=0(画质差)")
	},
	"3.3": func(s *scene) {
		id, v := s.sent("a", "b", "c")
		s.expect(id, "waiting waiting draft=text a:fresh b:fresh c:fresh", "new text a:fresh b:fresh c:fresh", "no card no folder")
		s.judge(id, 2, map[string]string{v["a"]: "模糊"})
		s.save(s.saver, id)
		s.expect(id, "published red nothing live=text a:refused(模糊) b:passed c:passed", "-", "card=text folder=b,c dot")
		s.is("today", s.today(), "0 0 1 0")
		s.is("records", s.records(), "judge=2")
		s.onlyPlays(id, v["a"])
		s.cannotSend(id)
		s.wait()
		s.judgeVideo(v["a"], nil, http.StatusNoContent)
		s.expect(id, "published nothing live=text a:passed b:passed c:passed", "-", "card=text folder=a,b,c update dot")
		s.judgeVideo(v["a"], "模糊", http.StatusNoContent)
		s.expect(id, "published red nothing live=text a:refused(模糊) b:passed c:passed", "-", "card=text folder=b,c dot")
		s.deleteVideo(v["a"], http.StatusNoContent)
		s.expect(id, "published nothing live=text b:passed c:passed", "-", "card=text folder=b,c dot")
	},
	"3.4": func(s *scene) {
		id, v := s.sent("a", "b")
		marks := map[string]string{v["a"]: "模糊", v["b"]: "有水印"}
		s.tryJudge(id, s.item(id)["stamp"].(string), 3, marks, http.StatusConflict)
		s.expect(id, "waiting waiting draft=text a:fresh b:fresh", "new text a:fresh b:fresh", "no card no folder")
		s.judge(id, 0, marks)
		s.expect(id, "rejected red nothing draft=text reason=画质差 a:refused(模糊) b:refused(有水印)", "-", "no card no folder")
		s.cannotSend(id)
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
	},
	"3.5": func(s *scene) {
		id, v := s.sent("a", "b")
		s.judge(id, 0, map[string]string{v["a"]: "模糊"})
		s.expect(id, "rejected red draft=text reason=画质差 a:refused(模糊) b:fresh", "-", "no card no folder")
		s.is("today", s.today(), "1 0 0 0")
		s.is("records", s.records(), "judge=0(画质差)")
		s.onlyPlays(id, v["a"])
		s.deleteVideo(v["a"], http.StatusNoContent)
		s.expect(id, "rejected red draft=text reason=画质差 b:fresh", "-", "no card no folder")
	},
	"3.8": func(s *scene) {
		for _, c := range []struct {
			first, second              int
			kol, users, today, records string
		}{
			{2, 0, "published nothing live=text v:passed", "card=text no folder dot", "0 0 1 0", "judge=2"},
			{0, 2, "rejected red draft=text reason=画质差 v:fresh", "no card no folder", "1 0 0 0", "judge=0(画质差)"},
		} {
			s := newScene(s.t)
			id, _ := s.sent("v")
			a, b := s.newStaff("review"), s.newStaff("review")
			lookedAtBy := func(who staffAccount) string {
				for _, it := range items(s.staffDo("review", who, "GET", "/queue?at="+id, nil, http.StatusOK)) {
					if it["id"] == id {
						return fmt.Sprint(it["by"])
					}
				}
				return "not in the queue"
			}
			s.is("by", lookedAtBy(a), "<nil>")
			s.is("by", lookedAtBy(b), a.name)
			s.is("by", lookedAtBy(a), "<nil>")
			judge := func(who staffAccount, stamp any, grade, want int) {
				s.staffDo("review", who, "PUT", "/queue/"+id, map[string]any{"stamp": stamp, "grade": grade, "reason": "画质差"}, want)
			}
			stamp := s.item(id)["stamp"]
			judge(a, stamp, c.first, http.StatusNoContent)
			judge(b, stamp, c.second, http.StatusConflict)
			s.is("by", lookedAtBy(b), "not in the queue")
			s.expect(id, c.kol, "-", c.users)
			for who, want := range map[staffAccount]string{a: c.today, b: "0 0 0 0"} {
				s.is("today", inKinds(byKind(s.staffDo("review", who, "GET", "/queue", nil, http.StatusOK)["today"])), want)
			}
			s.is("records", s.records(), c.records)
		}
	},
	"3.9": func(s *scene) {
		id, _ := s.sent("v")
		other := s.another()
		opened := s.item(id)["stamp"].(string)
		s.cancel(s.k, id)
		s.tryJudge(id, opened, 3, nil, http.StatusConflict)
		s.expect(id, "draft draft=text v:fresh", "-", "no card no folder")
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.tryJudge(id, opened, 3, nil, http.StatusConflict)
		s.expect(id, "waiting waiting draft=text v:fresh", "new text v:fresh", "no card no folder")
		s.is("queue", s.queue(), other+","+id)
		s.is("today", s.today(), "0 0 0 0")
		s.judge(id, 2, nil)
		s.is("published", s.publishedAt(id), sent)
	},

	"4.1": func(s *scene) {
		id, v := s.sent("a", "b")
		s.judge(id, 0, map[string]string{v["a"]: "模糊"})
		refused := "rejected red draft=text reason=画质差 a:refused(模糊) b:fresh"
		s.expect(id, refused, "-", "no card no folder")
		other := s.another()
		s.send(s.k, id)
		s.expect(id, "waiting red waiting draft=text reason=画质差 a:refused(模糊) b:fresh", "again text rejected=画质差 a:refused(模糊) b:fresh", "no card no folder")
		s.is("queue", s.queue(), other+","+id)
		s.tryJudge(id, s.item(id)["stamp"].(string), 3, map[string]string{v["a"]: "模糊"}, http.StatusConflict)
		s.cancel(s.k, id)
		s.expect(id, refused, "-", "no card no folder")

		c := s.addVideo(s.k, id, "c", post.VideoFresh)
		s.deleteVideo(v["b"], http.StatusNoContent)
		s.editText(id, "better")
		s.send(s.k, id)
		s.expect(id, "waiting red waiting draft=better reason=画质差 a:refused(模糊) c:fresh", "again better was=text rejected=画质差 gone=b a:refused(模糊) c:fresh*",
			"no card no folder")
		s.wait()
		s.judge(id, 0, map[string]string{c: "有水印"})
		s.deleteVideo(v["a"], http.StatusNoContent)
		s.deleteVideo(c, http.StatusNoContent)
		s.addVideo(s.k, id, "d", post.VideoFresh)
		s.send(s.k, id)
		s.expect(id, "waiting waiting draft=better reason=画质差 d:fresh", "again better rejected=画质差 gone=a gone=c d:fresh*", "no card no folder")
		s.judge(id, 2, nil)
		s.expect(id, "published nothing live=better d:passed", "-", "card=better no folder dot")
	},
	"4.2": func(s *scene) {
		id, v := s.sent("a", "b")
		s.judge(id, 0, map[string]string{v["a"]: "模糊"})
		s.deleteVideo(v["b"], http.StatusNoContent)
		c := s.addVideo(s.k, id, "c", post.VideoFailed)
		s.expect(id, "rejected red nothing draft=text reason=画质差 a:refused(模糊) c:failed", "-", "no card no folder")
		s.cannotSend(id)
		s.deleteVideo(v["a"], http.StatusNoContent)
		s.deleteVideo(c, http.StatusNoContent)
		s.expect(id, "rejected red nothing draft=text reason=画质差", "-", "no card no folder")
		s.cannotSend(id)
		s.addVideo(s.k, id, "d", post.VideoProcessing)
		s.send(s.k, id)
	},
	"4.3": func(s *scene) {
		id, v := s.sent("v")
		s.judge(id, 0, nil)
		s.expect(id, "rejected red draft=text reason=画质差 v:fresh", "-", "no card no folder")
		refusal := s.refusal(id)["id"].(string)
		s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
		s.kolDo(s.k, "GET", "/posts/"+id, nil, http.StatusNotFound)
		s.kolDo(s.k, "DELETE", "/videos/"+v["v"], nil, http.StatusNotFound)
		s.is("rejected", fmt.Sprint(s.kolDo(s.k, "GET", "/posts/counts", nil, http.StatusOK)["rejected"]), "map[count:0 red:false]")
		s.is("records", s.records(), "judge=0(画质差)")
		s.desk("POST", "/verdicts/"+refusal+"/undo", nil, http.StatusNotFound)
		s.is("records", s.records(), "judge=0(画质差)")
	},
	"4.4": func(s *scene) {
		id, v := s.sent("v", "w")
		stays := func(rejected, waiting string) {
			s.expect(id, rejected, "-", "no card no folder")
			s.later(30 * 24 * time.Hour)
			s.expect(id, rejected, "-", "no card no folder")
			s.send(s.k, id)
			s.expect(id, waiting, "", "no card no folder")
			s.cancel(s.k, id)
			s.expect(id, rejected, "-", "no card no folder")
		}
		s.judge(id, 0, nil)
		stays("rejected red draft=text reason=画质差 v:fresh w:fresh", "waiting waiting draft=text reason=画质差 v:fresh w:fresh")
		s.send(s.k, id)
		s.judge(id, 0, map[string]string{v["v"]: "模糊"})
		stays("rejected red draft=text reason=画质差 v:refused(模糊) w:fresh", "waiting red waiting draft=text reason=画质差 v:refused(模糊) w:fresh")
	},
	"4.5": func(s *scene) {
		id, _ := s.sent("v")
		sent := at(s.now)
		other := s.another()
		s.judge(id, 0, nil)
		s.is("today", s.today(), "1 0 0 0")
		s.wait()
		s.send(s.k, id)
		s.cancel(s.k, id)
		s.expect(id, "rejected red draft=text reason=画质差 v:fresh", "-", "no card no folder")
		s.is("undo", s.canUndo(id), "yes")
		s.undo(id, http.StatusNoContent)
		s.expect(id, "waiting waiting draft=text reason=画质差 v:fresh", "new text v:fresh", "no card no folder")
		s.is("queue", s.queue(), id+","+other)
		s.is("today", s.today(), "0 0 0 0")
		s.is("records", s.records(), "judge=0(画质差)~")
		s.cannotEdit(id, s.post(s.k, id)["version"])
		s.judge(id, 2, nil)
		s.expect(id, "published nothing live=text v:passed", "-", "card=text no folder dot")
		s.is("published", s.publishedAt(id), sent)
	},
	"4.6": func(s *scene) {
		id, v := s.sent("v")
		sent := at(s.now)
		other := s.another()
		s.judge(id, 0, map[string]string{v["v"]: "模糊"})
		s.expect(id, "rejected red nothing draft=text reason=画质差 v:refused(模糊)", "-", "no card no folder")
		s.is("today", s.today(), "1 0 0 0")
		s.wait()
		s.is("undo", s.canUndo(id), "yes")
		s.undo(id, http.StatusNoContent)
		s.expect(id, "waiting waiting draft=text reason=画质差 v:fresh", "new text v:fresh", "no card no folder")
		s.is("queue", s.queue(), id+","+other)
		s.is("today", s.today(), "0 0 0 0")
		s.is("records", s.records(), "judge=0(画质差)~")
		s.judge(id, 2, nil)
		s.expect(id, "published nothing live=text v:passed", "-", "card=text no folder dot")
		s.is("published", s.publishedAt(id), sent)
	},
	"4.7": func(s *scene) {
		for _, c := range []struct {
			kinds []func(*scene) start
			touch func(p start, w string)
		}{
			{newAndOnline, func(p start, w string) { p.editText(p.id, "c") }},
			{newAndOnline, func(p start, w string) { p.edit(p.k, p.id, "b", media.PostImages, keep(1)); p.fill(p.id) }},
			{newAndOnline, func(p start, w string) { p.addVideo(p.k, p.id, "x", post.VideoFresh) }},
			{newAndOnline, func(p start, w string) { p.deleteVideo(w, http.StatusNoContent) }},
			{[]func(*scene) start{onlinePost}, func(p start, w string) { p.kolDo(p.k, "DELETE", "/posts/"+p.id+"/draft", nil, http.StatusOK) }},
		} {
			each(c.kinds, func(p start) {
				p.editText(p.id, "b")
				w := p.addVideo(p.k, p.id, "w", post.VideoFresh)
				p.send(p.k, p.id)
				p.judge(p.id, 0, nil)
				p.is("undo", p.canUndo(p.id), "yes")
				c.touch(p, w)
				kol, records := p.kolSees(p.id), p.records()
				p.is("undo", p.canUndo(p.id), "changed")
				p.undo(p.id, http.StatusConflict)
				p.expect(p.id, kol, "-", p.users)
				p.is("records", p.records(), records)
				p.send(p.k, p.id)
				p.is("queue", p.queue(), p.id)
			})(s)
		}
	},
	"4.8": each(newAndOnline, func(p start) {
		p.editText(p.id, "b")
		w, x := p.addVideo(p.k, p.id, "w", post.VideoFresh), p.addVideo(p.k, p.id, "x", post.VideoFailed)
		p.send(p.k, p.id)
		p.judge(p.id, 0, nil)
		p.rearrange(p.id, w, w, x, p.v)
		p.pin(p.k, p.id, true)
		p.pin(p.k, p.id, false)
		p.deleteVideo(x, http.StatusNoContent)
		p.is("undo", p.canUndo(p.id), "yes")
		y := p.addVideo(p.k, p.id, "y", post.VideoUploading)
		p.is("undo", p.canUndo(p.id), "changed")
		p.becomes(y, post.VideoProcessing)
		p.is("undo", p.canUndo(p.id), "changed")
		p.undo(p.id, http.StatusConflict)
		p.becomes(y, post.VideoFailed)
		p.is("undo", p.canUndo(p.id), "yes")
		kol, desk := "waiting red waiting draft=b reason=画质差 renamed:fresh v:fresh y:failed", "new b renamed:fresh v:fresh"
		if p.live != "" {
			p.hide(p.k, p.id, true)
			p.is("undo", p.canUndo(p.id), "yes")
			p.hide(p.k, p.id, false)
			p.takeDown(p.id)
			p.is("undo", p.canUndo(p.id), "changed")
			p.undo(p.id, http.StatusConflict)
			p.putBack(p.id)
			p.is("undo", p.canUndo(p.id), "yes")
			kol, desk = "published red waiting live=text draft=b reason=画质差 renamed:fresh v:passed y:failed", "change b was=text renamed:fresh* v:passed"
		}
		p.undo(p.id, http.StatusNoContent)
		p.expect(p.id, kol, desk, p.users)

		paid, _ := p.paid("v")
		p.send(p.k, paid)
		p.judge(paid, 0, nil)
		p.reprice(paid, 60)
		p.undo(paid, http.StatusNoContent)
	}),
	"4.9": func(s *scene) {
		id, _ := s.sent("v")
		s.judge(id, 0, nil)
		other := s.another()
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.is("undo", s.canUndo(id), "waiting")
		s.undo(id, http.StatusConflict)
		s.expect(id, "waiting waiting draft=text reason=画质差 v:fresh", "again text rejected=画质差 v:fresh", "no card no folder")
		s.is("queue", s.queue(), other+","+id)
		s.judge(id, 2, nil)
		s.is("published", s.publishedAt(id), sent)
	},
	"4.10": func(s *scene) {
		id, _ := s.sent("v")
		s.judge(id, 0, nil)
		first := s.refusal(id)["id"].(string)
		s.wait()
		s.send(s.k, id)
		s.judge(id, 0, nil)
		second := s.refusal(id)["id"].(string)
		s.is("undo", s.canUndo(id), "yes")
		s.desk("POST", "/verdicts/"+first+"/undo", nil, http.StatusConflict)
		s.expect(id, "rejected red draft=text reason=画质差 v:fresh", "-", "no card no folder")
		s.wait()
		s.send(s.k, id)
		s.judge(id, 2, nil)
		s.is("undo", s.canUndo(id), "")
		s.desk("POST", "/verdicts/"+second+"/undo", nil, http.StatusConflict)
		s.expect(id, "published nothing live=text v:passed", "-", "card=text no folder dot")
		s.is("records", s.records(), "judge=0(画质差), judge=0(画质差), judge=2")
	},
	"4.11": func(s *scene) {
		for _, undone := range []bool{false, true} {
			s := newScene(s.t)
			id, v := s.sent("a", "b")
			s.judge(id, 0, map[string]string{v["a"]: "模糊"})
			s.judgeVideo(v["a"], nil, http.StatusNoContent)
			s.expect(id, "rejected red draft=text reason=画质差 a:passed b:fresh", "-", "no card no folder")
			s.is("records", s.records(), "judge=0(画质差), allow a")
			s.is("undo", s.canUndo(id), "yes")
			desk := "again text rejected=画质差 a:passed b:fresh"
			if undone {
				desk = "new text a:passed b:fresh"
				s.undo(id, http.StatusNoContent)
			} else {
				s.send(s.k, id)
			}
			s.expect(id, "waiting waiting draft=text reason=画质差 a:passed b:fresh", desk, "no card no folder")
			s.judge(id, 2, nil)
			s.save(s.saver, id)
			s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b dot")
		}
	},
	"4.12": func(s *scene) {
		for _, c := range []struct {
			kind                   func(*scene) start
			edited                 bool
			refused, undone, after string
		}{
			{newPost, false, "rejected red draft=text reason=画质差 v:fresh w:refused(模糊)",
				"waiting waiting draft=text reason=画质差 v:fresh w:fresh", "rejected red draft=text reason=画质差 v:fresh w:fresh"},
			{onlinePost, true, "published red live=text draft=b reason=画质差 v:passed w:refused(模糊)",
				"published waiting live=text draft=b reason=画质差 v:passed w:fresh", "published red live=text draft=b reason=画质差 v:passed w:fresh"},
			// Only a video was added, and it alone was refused: the post has no reason.
			{onlinePost, false, "published red nothing live=text v:passed w:refused(模糊)",
				"published waiting live=text v:passed w:fresh", "published live=text v:passed w:fresh"},
		} {
			p := c.kind(newScene(s.t))
			if c.edited {
				p.editText(p.id, "b")
			}
			w := p.addVideo(p.k, p.id, "w", post.VideoFresh)
			p.send(p.k, p.id)
			p.judge(p.id, 0, map[string]string{w: "模糊"})
			p.expect(p.id, c.refused, "-", p.users)
			p.undo(p.id, http.StatusNoContent)
			p.is("queue", p.queue(), p.id)
			p.expect(p.id, c.undone, "", p.users)
			p.cancel(p.k, p.id)
			p.expect(p.id, c.after, "-", p.users)
			p.is("undo", p.canUndo(p.id), "undone")
			p.undo(p.id, http.StatusConflict)
			p.expect(p.id, c.after, "-", p.users)
			p.wait()
			p.send(p.k, p.id)
			p.is("queue", p.queue(), p.id)
		}
	},
}
