package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/transcode"
)

// free is what the KOL may do at any time, for nobody judges it: name the folder, give a video the title A and a cover, put the
// videos in this order, and pin the post.
func (s *scene) free(id, video string, order ...string) {
	s.t.Helper()
	s.is("folder", s.kolDo(s.k, "PATCH", "/posts/"+id, map[string]any{"folder_name": "renamed"}, http.StatusOK)["folder_name"].(string), "renamed")
	s.kolDo(s.k, "PATCH", "/videos/"+video, map[string]any{"title": "A"}, http.StatusOK)
	s.kolDo(s.k, "POST", "/videos/"+video+"/cover-upload", nil, http.StatusOK)
	s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": order}, http.StatusNoContent)
	s.is("order", ids(s.list(s.k.token, "/api/v1/kol/posts/"+id+"/videos"), "id"), strings.Join(order, ","))
	s.pin(s.k, id, true)
}

func (s *scene) cannotSave(u account, id string) {
	s.t.Helper()
	st, out := s.trySave(u, id)
	expectErr(s.t, st, out, http.StatusNotFound, "NOT_FOUND")
}

// Chapters 11 to 13: what users are told, stopped KOLs, and what the KOL's back office shows and allows.
var casesTold = map[string]func(s *scene){
	"11.1": func(s *scene) {
		s.kolPage(s.fan, s.k)
		id, _ := s.draft("a")
		s.pass(s.k, id)
		s.expect(id, "", "-", "card=a no folder dot")
		s.save(s.saver, id)
		s.look(id)
		again, _ := s.draft("b")
		s.send(s.k, again)
		s.judge(again, 0, nil)
		s.editText(again, "better")
		s.pass(s.k, again)
		s.expect(again, "", "-", "card=better no folder dot")
		s.look(id)

		folder := "folder=a"
		for _, hidden := range []bool{false, true} {
			s.hide(s.k, id, hidden)
			for n, come := range []func(video string){
				func(string) { s.pass(s.k, id) },
				func(string) { s.takeDown(id); s.pass(s.k, id) },
				func(string) {
					s.send(s.k, id)
					s.judge(id, 0, nil)
					s.undo(id, http.StatusNoContent)
					s.judge(id, 2, nil)
				},
				func(video string) {
					s.send(s.k, id)
					s.judge(id, 2, map[string]string{video: "模糊"})
					s.look(id)
					s.judgeVideo(video, nil, http.StatusNoContent)
				},
			} {
				come(s.addVideo(s.k, id, fmt.Sprint(n), post.VideoFresh))
				folder += "," + fmt.Sprint(n)
				if hidden {
					s.expect(id, "", "-", "no card "+folder+" update")
				} else {
					s.expect(id, "", "-", "card=a "+folder+" update dot")
				}
				s.look(id)
			}
		}
	},
	"11.2": func(s *scene) {
		id, v := s.watched("a", "b", "c")
		for _, c := range []struct {
			do    func()
			users string
		}{
			{func() { s.deleteVideo(v[2], http.StatusNoContent) }, "card=text folder=a,b"},
			{func() { s.kolDo(s.k, "PATCH", "/posts/"+id, map[string]any{"folder_name": "renamed"}, http.StatusOK) }, "card=text folder=a,b"},
			{func() { s.kolDo(s.k, "PATCH", "/videos/"+v[0], map[string]any{"title": "A"}, http.StatusOK) }, "card=text folder=A,b"},
			{func() { s.exec(`UPDATE videos SET cover_key = 'newcover' WHERE id = ?`, v[0]) }, "card=text folder=A,b"},
			{func() {
				s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": []string{v[1], v[0]}}, http.StatusNoContent)
			}, "card=text folder=b,A"},
			{func() { s.editText(id, "new"); s.pass(s.k, id) }, "card=new folder=b,A"},
			{func() { s.edit(s.k, id, "picture", 1, keep(1)); s.fill(id); s.pass(s.k, id) }, "card=picture folder=b,A"},
			{func() { s.regrade(id, 1, http.StatusNoContent) }, "card=picture top folder=b,A"},
			{func() { s.pin(s.k, id, true) }, "card=picture top folder=b,A"},
			{func() { s.takeDown(id); s.putBack(id) }, "card=picture top folder=b,A"},
			{func() { s.takeDown(id); s.pass(s.k, id) }, "card=picture folder=b,A"},
			{func() {
				d := s.addVideo(s.k, id, "d", post.VideoFresh)
				s.send(s.k, id)
				s.judge(id, 2, map[string]string{d: "模糊"})
			}, "card=picture folder=b,A"},
		} {
			c.do()
			s.expect(id, "", "-", c.users)
			s.wait()
		}
		s.is("folders", s.folders(), "renamed")
		if cover := s.open(s.saver, id)[1]["cover_url"].(string); !strings.Contains(cover, "newcover") {
			s.t.Fatalf("cover %s", cover)
		}

		paid, _ := s.paid("v")
		s.pass(s.k, paid)
		s.buy(s.saver, paid)
		s.look(paid)
		s.reprice(paid, 60)
		s.expect(paid, "", "-", "card=text bought=1")
	},
	"11.3": func(s *scene) {
		id, _ := s.amid("a")
		s.pinFolder(s.saver, id, true, http.StatusNoContent)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.takeDown(id)
		s.is("folders", s.folders(), "new, old")
		s.wait()
		s.putBack(id)
		s.is("folders", s.folders(), "new, folder pinned update, old")
		s.expect(id, "", "-", "card=text folder=a,b update dot")
	},
	"11.4": func(s *scene) {
		s.saver = s.fan // one user who has both
		id, _ := s.watched("a")
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.expect(id, "", "-", "card=text folder=a,b update dot")
		s.is("folders", s.folders(), "folder update")
		s.open(s.saver, id)
		s.expect(id, "", "-", "card=text folder=a,b dot")
		s.kolPage(s.fan, s.k)
		s.expect(id, "", "-", "card=text folder=a,b")

		s.wait()
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.pass(s.k, id)
		s.expect(id, "", "-", "card=text folder=a,b,c update dot")
		s.kolPage(s.fan, s.k)
		s.expect(id, "", "-", "card=text folder=a,b,c update")
		s.open(s.saver, id)
		s.expect(id, "", "-", "card=text folder=a,b,c")
	},
	"11.5": func(s *scene) {
		id, _ := s.amid("a")
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.expect(id, "", "-", "card=text folder=a,b update dot")
		published := s.publishedAt(id)
		s.is("orders", s.orders(), "folder,new,old | folder,new,old | folder,new,old")
		s.deleteVideo(b, http.StatusNoContent)
		s.expect(id, "", "-", "card=text folder=a")
		s.is("publish time", s.publishedAt(id), published)
		s.is("orders", s.orders(), "folder,new,old | folder,new,old | folder,new,old")

		s.wait()
		c := s.addVideo(s.k, id, "c", post.VideoFresh)
		s.pass(s.k, id)
		published = s.publishedAt(id)
		s.judgeVideo(c, "模糊", http.StatusNoContent)
		s.expect(id, "", "-", "card=text folder=a")
		s.is("publish time", s.publishedAt(id), published)
		s.look(id) // which shows nobody the video
		s.judgeVideo(c, nil, http.StatusNoContent)
		s.expect(id, "", "-", "card=text folder=a,c update dot")

		s.judgeVideo(c, "模糊", http.StatusNoContent)
		s.addVideo(s.k, id, "d", post.VideoFresh)
		s.pass(s.k, id)
		s.look(id)
		s.judgeVideo(c, nil, http.StatusNoContent)
		s.expect(id, "", "-", "card=text folder=a,c,d")
	},
	"11.6": func(s *scene) {
		id, _ := s.watched("a")
		before := s.saver
		s.saver = s.createUser()
		s.save(s.saver, id)
		s.takeDown(id)
		s.expect(id, "", "-", "no card no folder")
		s.putBack(id)
		s.expect(id, "", "-", "card=text folder=a")

		s.saver = s.createUser()
		s.save(s.saver, id)
		s.hide(s.k, id, true)
		s.expect(id, "", "-", "no card folder=a")

		s.cannotSave(s.createUser(), id)
		s.save(before, id)
		s.hide(s.k, id, false)
		s.takeDown(id)
		s.cannotSave(s.createUser(), id)
		s.cannotSave(before, id)
	},
	"11.7": func(s *scene) {
		id, _ := s.draft("a")
		s.pass(s.k, id)
		b, _ := s.online("b")
		c, _ := s.online("c")
		s.addVideo(s.k, id, "new", post.VideoFresh)
		s.pass(s.k, id)
		s.wait()
		s.save(s.saver, id)
		s.is("folders", s.folders(), "a, c, b")
		s.wait()
		for _, id := range []string{id, b} {
			s.addVideo(s.k, id, "newer", post.VideoFresh)
			s.pass(s.k, id)
		}
		s.pinFolder(s.saver, b, true, http.StatusNoContent)
		s.is("folders", s.folders(), "a update, c, b pinned update")
		s.save(s.saver, b)
		s.is("folders", s.folders(), "b pinned update, a update, c")

		s.wait()
		s.addVideo(s.k, c, "newer", post.VideoFresh)
		s.pass(s.k, c)
		s.kolDo(s.k, "PATCH", "/posts/"+c, map[string]any{"folder_name": "C"}, http.StatusOK)
		s.hide(s.k, c, true)
		s.takeDown(id)
		s.putBack(id)
		s.is("folders", s.folders(), "b pinned update, a update, C update")
	},
	"11.8": func(s *scene) {
		id, v := s.watched("a")
		s.hide(s.k, id, true)
		s.expect(id, "", "-", "no card folder=a") // and the guest cannot look into it
		s.cannotSave(s.guest, id)
		s.is("the folder", ids(s.open(s.saver, id), "title"), "a")
		s.expectPlay(v[0], http.StatusOK)
		s.save(s.saver, id)
		s.takeDown(id)
		for _, u := range []account{s.guest, s.saver} {
			s.must(call{method: "GET", path: "/api/v1/folders/" + id, token: u.token}, http.StatusNotFound)
			s.cannotSave(u, id)
		}
		s.is("the folder", ids(s.open(s.saver, id), "title"), "")
		s.expectPlay(v[0], http.StatusNotFound)
	},
	"11.9": func(s *scene) {
		id, _ := s.amid("a")
		s.pinFolder(s.saver, id, true, http.StatusNoContent)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.is("folders", s.folders(), "new, folder pinned update, old")
		unsave := func() {
			s.must(call{method: "DELETE", path: "/api/v1/saves/" + id, token: s.saver.token}, http.StatusNoContent)
			s.is("folders", s.folders(), "new, old")
		}
		unsave()
		s.save(s.saver, id)
		s.is("folders", s.folders(), "folder, new, old")
		unsave()
		s.hide(s.k, id, true)
		s.cannotSave(s.saver, id)
		s.hide(s.k, id, false)
		s.takeDown(id)
		s.cannotSave(s.saver, id)
	},
	"11.10": func(s *scene) {
		id, _ := s.watched("a", "b")
		u := s.createUser()
		for _, title := range []string{"c", "d"} {
			s.follow(u, s.k)
			s.is("dot", fmt.Sprint(s.dot(u)), "false")
			s.wait()
			s.addVideo(s.k, id, title, post.VideoFresh)
			s.pass(s.k, id)
			s.is("dot", fmt.Sprint(s.dot(u)), "true")
			s.must(call{host: findHost, method: "DELETE", path: "/api/v1/kols/" + s.k.id + "/follow", token: s.discoverToken(u)}, http.StatusNoContent)
		}
		s.hide(s.k, id, true)
		s.follow(u, s.k)
		s.hide(s.k, id, false) // nothing in it is online for the first time
		s.is("dot", fmt.Sprint(s.dot(u)), "false")
	},

	"12.1": func(s *scene) {
		id, v := s.amid("a")
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		waiting, _ := s.draft("waiting")
		s.send(s.k, waiting)
		was := s.places(id)
		s.stop(false)
		s.expectOut("kol", s.k.token)
		s.expect(id, "", "-", "card=text folder=a,b update dot")
		s.expect(waiting, "", "-", "no card no folder dot")
		s.expectPlay(v[0], http.StatusOK)
		s.save(s.createUser(), id)
		s.restore()
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.expect(waiting, "waiting waiting draft=waiting waiting:fresh", "new waiting waiting:fresh", "no card no folder dot")
		s.is("places", s.places(id), was)
	},
	"12.2": func(s *scene) {
		own, _ := s.online("own")
		s.hide(s.k, own, true)
		id, v := s.watched("a")
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		s.judge(id, 2, map[string]string{b: "模糊"})
		waiting, _ := s.draft("waiting")
		s.send(s.k, waiting)
		s.stop(true)
		s.expectOut("kol", s.k.token)
		s.expect(id, "", "-", "no card folder=a")
		s.expect(own, "", "-", "no card folder=own")
		s.expect(waiting, "", "-", "no card no folder")
		s.is("orders", s.orders(), " |  | ")
		s.cannotSave(s.guest, id)
		s.expectPlay(v[0], http.StatusOK)
		s.judgeVideo(b, nil, http.StatusNoContent)
		s.expect(id, "", "-", "no card folder=a,b update")
		s.restore()
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.expect(own, "hidden nothing hidden live=own own:passed", "-", "no card folder=own dot")
		s.expect(waiting, "waiting waiting draft=waiting waiting:fresh", "new waiting waiting:fresh", "no card no folder dot")
	},
	"12.3": func(s *scene) {
		id, _ := s.watched("a")
		s.editText(id, "new")
		s.send(s.k, id)
		s.wait()
		later, _ := s.draft("later")
		s.send(s.k, later)
		page, kol := s.stamp(id), fmt.Sprint(s.post(s.k, id))
		s.stop(false)
		s.expect(id, "", "-", "card=text folder=a")
		s.is("queue", s.queue(), "")
		s.tryJudge(id, page, 3, nil, http.StatusConflict)
		s.cancelDead()
		s.restore()
		s.expect(id, "published waiting live=text draft=new a:passed", "change new was=text a:passed", "card=text folder=a")
		s.is("the KOL's answer", fmt.Sprint(s.post(s.k, id)), kol)
		s.is("queue", s.queue(), id+","+later)
	},
	"12.4": func(s *scene) {
		for _, hidePosts := range []bool{false, true} {
			s := newScene(s.t)
			id, _ := s.watched("a")
			s.addVideo(s.k, id, "b", post.VideoFresh)
			s.send(s.k, id)
			page := s.stamp(id)
			s.stop(hidePosts)
			s.tryJudge(id, page, 3, nil, http.StatusConflict)
			s.restore()
			s.expect(id, "published waiting live=text a:passed b:fresh", "change text a:passed b:fresh*", "card=text folder=a")

			s.judge(id, 2, nil)
			s.stop(hidePosts)
			if hidePosts {
				s.expect(id, "", "-", "no card folder=a,b update")
			} else {
				s.expect(id, "", "-", "card=text folder=a,b update dot")
			}
			s.is("records", s.records(), "judge=2, judge=2")
			s.restore()
			s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		}
	},
	"12.5": func(s *scene) {
		w := &transcode.Worker{DB: testDB, Dir: s.t.TempDir(), Now: func() time.Time { return s.now }}
		if err := w.Init(); err != nil {
			s.t.Fatal(err)
		}
		ready, video := s.draft("ready")
		s.becomes(video, post.VideoProcessing)
		s.send(s.k, ready)
		half := s.kolFolder(s.k, "half")
		upload := map[string]any{"key": newKey(), "title": "v", "size_bytes": 1}
		first := s.kolDo(s.k, "POST", "/posts/"+half+"/videos", upload, http.StatusCreated)["video"].(map[string]any)["id"].(string)
		s.stop(false)
		s.becomes(video, post.VideoFresh)
		s.expect(ready, "", "-", "no card no folder")
		s.now = s.now.Add(23 * time.Hour)
		w.ExpireUploads(context.Background())
		s.restore()
		s.expect(ready, "waiting waiting draft=ready ready:fresh", "new ready ready:fresh", "no card no folder")
		s.expect(half, "draft uploading nothing draft=text v:uploading", "-", "no card no folder")
		on := s.kolDo(s.k, "POST", "/posts/"+half+"/videos", upload, http.StatusCreated)
		if on["video"].(map[string]any)["id"] != first || on["upload"] == nil {
			s.t.Fatalf("the upload cannot go on: %v", on)
		}
		s.deleteVideo(first, http.StatusNoContent)

		s.addVideo(s.k, half, "lost", post.VideoUploading)
		dead, bad := s.draft("dead")
		s.becomes(bad, post.VideoProcessing)
		s.send(s.k, dead)
		p, _ := s.kolPost(s.k, "pictures", "pictures", 1, 1)
		pictures := p["id"].(string)
		s.addVideo(s.k, pictures, "v", post.VideoFresh)
		s.stop(false)
		s.becomes(bad, post.VideoFailed)
		s.cancelDead()
		s.now = s.now.Add(25 * time.Hour)
		w.ExpireUploads(context.Background())
		s.restore()
		s.expect(dead, "draft red nothing draft=dead dead:failed", "-", "no card no folder")
		s.expect(half, "draft red nothing draft=text lost:failed", "-", "no card no folder")
		s.expect(pictures, "draft red own_failed draft=pictures v:fresh", "-", "no card no folder")
	},
	"12.6": func(s *scene) {
		m := s.newMember("kol")
		s.k = kolAccount{m.id, m.account, m.begin()}
		s.follow(s.fan, s.k)
		id, _ := s.amid("a")
		own, _ := s.online("own")
		s.hide(s.k, own, true)
		down, _ := s.online("down")
		draft, _ := s.draft("draft")
		refused, _ := s.draft("refused")
		s.send(s.k, refused)
		s.judge(refused, 0, nil)
		first, _ := s.draft("first")
		s.send(s.k, first)
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		s.judge(id, 2, map[string]string{b: "模糊"})
		s.wait()
		s.editText(id, "new")
		s.send(s.k, id)
		s.look(id)
		published := s.publishedAt(id)
		s.is("orders", s.orders(), "down,new,folder,old | down,new,folder,old | down,new,folder,old")
		s.is("queue", s.queue(), first+","+id)

		s.stop(true)
		s.takeDown(down)
		s.is("orders", s.orders(), " |  | ")
		s.restore()
		s.k.token = m.again()
		s.expect(id, "published red waiting live=text draft=new a:passed b:refused(模糊)",
			"change new was=text a:passed b:refused(模糊)", "card=text folder=a")
		s.expect(own, "hidden nothing hidden live=own own:passed", "-", "no card folder=own")
		s.expect(down, "rejected red live=down down=侵权 down:passed", "-", "no card no folder")
		s.expect(draft, "draft draft=draft draft:fresh", "-", "no card no folder")
		s.expect(refused, "rejected red draft=refused reason=画质差 refused:fresh", "-", "no card no folder")
		s.is("queue", s.queue(), first+","+id)
		s.is("orders", s.orders(), "new,folder,old | new,folder,old | new,folder,old")
		s.is("publish time", s.publishedAt(id), published)

		// A video that passed before he was stopped, and one that did so meanwhile.
		s.pass(s.k, first)
		s.stop(true)
		s.is("dot", fmt.Sprint(s.dot(s.fan)), "false")
		s.restore()
		s.is("dot", fmt.Sprint(s.dot(s.fan)), "true")
		s.look(id)
		s.stop(true)
		s.judgeVideo(b, nil, http.StatusNoContent)
		s.is("dot", fmt.Sprint(s.dot(s.fan)), "false")
		s.restore()
		s.is("dot", fmt.Sprint(s.dot(s.fan)), "true")
	},
	"12.7": func(s *scene) {
		for _, hidePosts := range []bool{false, true} {
			s := newScene(s.t)
			refused, _ := s.draft("refused")
			s.send(s.k, refused)
			s.judge(refused, 0, nil)
			down, _ := s.online("down")
			waiting, _ := s.online("waiting")
			s.editText(waiting, "new")
			s.send(s.k, waiting)
			id, v := s.watched("a", "b")
			page := s.stamp(waiting)
			s.stop(hidePosts)
			card, top := "card=text ", "card=text top "
			if hidePosts {
				card, top = "no card ", "no card "
			}
			s.expect(id, "", "-", card+"folder=a,b")
			s.regrade(id, 1, http.StatusNoContent)
			s.expect(id, "", "-", top+"folder=a,b")
			s.takeDown(id)
			s.expect(id, "", "-", "no card no folder")
			s.putBack(id)
			s.expect(id, "", "-", top+"folder=a,b")
			s.judgeVideo(v[0], "模糊", http.StatusNoContent)
			s.expect(id, "", "-", top+"folder=b")
			s.judgeVideo(v[0], nil, http.StatusNoContent)
			s.expect(id, "", "-", top+"folder=a,b")
			s.judgeVideo(v[1], "模糊", http.StatusNoContent)
			s.tryJudge(waiting, page, 3, nil, http.StatusConflict)
			s.takeDown(waiting)
			s.takeDown(down)
			s.undo(refused, http.StatusNoContent)
			s.is("queue", s.queue(), "")
			s.is("records", s.records(), "judge=0(画质差)~, judge=2, judge=2, judge=2, grade=1, down(侵权), back, "+
				"refuse a(模糊), allow a, refuse b(模糊), down(侵权), down(侵权)")
			s.expectOut("kol", s.k.token)

			s.restore()
			s.is("queue", s.queue(), refused+","+waiting)
			s.expect(id, "published red nothing live=text a:passed b:refused(模糊)", "-", "card=text top folder=a")
			s.expect(down, "rejected red live=down down=侵权 down:passed", "-", "no card no folder")
			s.expect(waiting, "waiting red waiting live=waiting draft=new down=侵权 waiting:passed",
				"change new was=waiting down=侵权 waiting:passed", "no card no folder")
			s.expect(refused, "waiting red waiting draft=refused reason=画质差 refused:fresh", "new refused refused:fresh", "no card no folder")
		}
	},

	"13.1": func(s *scene) {
		id, video := s.draft("a")
		// kolSees looks into all five lists.
		in := func(list string, waits bool, users string) {
			s.t.Helper()
			s.is("list", strings.Fields(s.kolSees(id))[0], list)
			s.is("queue", s.queue(), map[bool]string{true: id}[waits])
			s.is("users", s.usersSee(id), users)
		}
		nobody := "no card no folder"
		for _, list := range []string{"draft", "rejected"} {
			in(list, false, nobody)
			s.send(s.k, id)
			in("waiting", true, nobody)
			s.cancel(s.k, id)
			in(list, false, nobody)
			s.becomes(video, post.VideoProcessing)
			s.send(s.k, id)
			in("waiting", false, nobody)
			s.becomes(video, post.VideoFailed)
			s.cancelDead()
			in(list, false, nobody)
			s.deleteVideo(video, http.StatusNoContent)
			video = s.addVideo(s.k, id, "a", post.VideoFresh)
			s.send(s.k, id)
			s.judge(id, 0, nil)
		}
		s.pass(s.k, id)
		s.save(s.saver, id)
		s.look(id)
		again := func(list, before, after string) {
			s.t.Helper()
			in(list, false, before)
			s.editText(id, "new")
			in(list, false, before)
			s.send(s.k, id)
			in(list, true, before)
			s.judge(id, 0, nil)
			in(list, false, before)
			s.takeDown(id)
			in("rejected", false, nobody)
			s.send(s.k, id)
			in("waiting", true, nobody)
			s.putBack(id)
			in(list, true, before)
			s.judge(id, 2, nil)
			in(list, false, after)
		}
		again("published", "card=a folder=a", "card=new folder=a")
		s.hide(s.k, id, true)
		again("hidden", "no card folder=a", "no card folder=a")
		s.is("records", s.records(), "judge=0(画质差), judge=0(画质差), judge=2, judge=0(画质差), down(侵权), back, judge=2, judge=0(画质差), down(侵权), back, judge=2")
	},
	// The page makes the words of the column from these flags; beside each step is what it writes.
	"13.2": func(s *scene) {
		id, video := s.draft("a")
		kol := func(want string) { s.t.Helper(); s.expect(id, want, "", "") }
		kol("draft draft=a a:fresh")
		s.becomes(video, post.VideoProcessing)
		s.send(s.k, id)
		kol("waiting waiting processing draft=a a:processing") // 处理中
		s.becomes(video, post.VideoFresh)
		kol("waiting waiting draft=a a:fresh") // 排队中
		s.judge(id, 0, nil)
		kol("rejected red draft=a reason=画质差 a:fresh") // 未通过：画质差
		s.send(s.k, id)
		kol("waiting waiting draft=a reason=画质差 a:fresh") // 排队中
		s.cancel(s.k, id)
		s.becomes(video, post.VideoProcessing)
		s.send(s.k, id)
		s.becomes(video, post.VideoFailed)
		kol("waiting red waiting nothing draft=a reason=画质差 a:failed") // 处理中
		s.cancelDead()
		kol("rejected red nothing draft=a reason=画质差 a:failed") // 未通过：画质差
		s.deleteVideo(video, http.StatusNoContent)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.regrade(id, 1, http.StatusNoContent)
		kol("published nothing live=a b:passed")
		s.is("grade", fmt.Sprint(s.post(s.k, id)["grade"]), "1") // on a line of its own

		s.editText(id, "new")
		kol("published live=a draft=new b:passed") // 有未提交的修改
		s.send(s.k, id)
		kol("published waiting live=a draft=new b:passed") // 修改待审核
		s.judge(id, 0, nil)
		kol("published red live=a draft=new reason=画质差 b:passed") // 修改未通过：画质差
		s.takeDown(id)
		kol("rejected red live=a draft=new reason=画质差 down=侵权 b:passed") // 已下架：侵权, 未通过：画质差
		s.send(s.k, id)
		kol("waiting red waiting live=a draft=new reason=画质差 down=侵权 b:passed") // 已下架：侵权, 排队中
		s.judge(id, 2, nil)
		for mediaType := 1; mediaType <= 2; mediaType++ {
			s.edit(s.k, id, "files", mediaType, keep(1))
			s.ownBecomes(id, post.Failed)
			kol("published red own_failed live=new draft=files b:passed") // 图片处理失败, 短片处理失败
			s.is("media_type", fmt.Sprint(s.post(s.k, id)["draft"].(map[string]any)["media_type"]), fmt.Sprint(mediaType))
		}
		s.edit(s.k, id, "film", 2, keep(1))
		s.ownBecomes(id, post.Processing)
		s.send(s.k, id)
		kol("published waiting processing live=new draft=film b:passed") // 处理中
		s.ownBecomes(id, post.Failed)
		kol("published red waiting own_failed live=new draft=film b:passed") // 处理中
	},
	"13.3": func(s *scene) {
		id, _ := s.watched("a", "b", "c", "d")
		const four, users = "a:passed b:passed c:passed d:passed", "card=text folder=a,b,c,d"
		x := s.addVideo(s.k, id, "x", post.VideoUploading)
		s.expect(id, "published uploading nothing live=text "+four+" x:uploading", "-", users)
		s.becomes(x, post.VideoProcessing)
		y := s.addVideo(s.k, id, "y", post.VideoProcessing)
		s.send(s.k, id)
		s.expect(id, "published waiting processing live=text "+four+" x:processing y:processing", "-", users)
		s.becomes(x, post.VideoFresh)
		s.expect(id, "published waiting processing live=text "+four+" x:fresh y:processing", "-", users)
		s.becomes(y, post.VideoFailed)
		s.expect(id, "published red waiting live=text "+four+" x:fresh y:failed", "change text "+four+" x:fresh*", users)
		s.is("videos", fmt.Sprint(s.post(s.k, id)["videos"]), "map[failed:1 fresh:1 live:4 processing:0 refused:0 uploading:0]")
		plays := func(office, token, video string, want int) {
			s.t.Helper()
			w := s.raw(call{method: "GET", path: "/api/v1/" + office + "/hls/" + video + ".m3u8", token: token})
			s.is(office+" plays", fmt.Sprint(w.Code), fmt.Sprint(want))
		}
		plays("review", s.reviewer.token, x, http.StatusOK)
		plays("review", s.reviewer.token, y, http.StatusNotFound)

		s.cancel(s.k, id)
		s.expect(id, "published red live=text "+four+" x:fresh y:failed", "-", users)
		s.deleteVideo(y, http.StatusNoContent)
		s.expect(id, "published live=text "+four+" x:fresh", "-", users)
		s.send(s.k, id)
		s.judge(id, 0, map[string]string{x: "模糊"})
		s.kolDo(s.k, "PATCH", "/videos/"+x, map[string]any{"title": "z"}, http.StatusConflict)
		plays("kol", s.k.token, x, http.StatusOK)
		s.editText(id, "new")
		s.send(s.k, id)
		s.expect(id, "published red waiting live=text draft=new "+four+" x:refused(模糊)",
			"change new was=text rejected=画质差 "+four+" x:refused(模糊)", users)
		s.tryJudge(id, s.stamp(id), 0, map[string]string{x: "侵权"}, http.StatusConflict)
		s.deleteVideo(x, http.StatusNoContent)
		s.takeDown(id)
		s.expect(id, "waiting red waiting live=text draft=new down=侵权 "+four,
			"change new was=text rejected=画质差 down=侵权 gone=x "+four, "no card no folder")
	},
	"13.4": func(s *scene) {
		id, v := s.watched("a", "b")
		red := func(want string) {
			s.t.Helper()
			var tabs []string
			for tab, count := range s.kolDo(s.k, "GET", "/posts/counts", nil, http.StatusOK) {
				if count.(map[string]any)["red"] == true {
					tabs = append(tabs, tab)
				}
			}
			s.is("red tabs", strings.Join(slices.Sorted(slices.Values(tabs)), ","), want)
		}
		red("")
		s.judgeVideo(v[0], "模糊", http.StatusNoContent)
		red("published")
		s.list(s.k.token, "/api/v1/kol/posts?list=published")
		red("published")
		s.judgeVideo(v[0], nil, http.StatusNoContent)
		red("")
		s.judgeVideo(v[0], "模糊", http.StatusNoContent)
		s.deleteVideo(v[0], http.StatusNoContent)
		red("")
		failed := s.addVideo(s.k, id, "failed", post.VideoFailed)
		red("published")
		s.deleteVideo(failed, http.StatusNoContent)
		red("")
		for mediaType := 1; mediaType <= 2; mediaType++ {
			s.edit(s.k, id, "files", mediaType, keep(1))
			red("")
			s.ownBecomes(id, post.Failed)
			red("published")
			s.edit(s.k, id, "files", mediaType, keep(1)) // chosen again
			red("")
		}
		s.takeDown(id)
		red("rejected")
		s.putBack(id)
		red("")

		s.editText(id, "new")
		s.send(s.k, id)
		s.judge(id, 0, nil)
		red("published")
		s.send(s.k, id)
		red("")
		s.cancel(s.k, id)
		red("published")
		s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusOK)
		red("")
		s.editText(id, "new")
		s.send(s.k, id)
		s.judge(id, 0, nil)
		red("published")
		s.pass(s.k, id)
		red("")

		s.hide(s.k, id, true)
		s.judgeVideo(v[1], "模糊", http.StatusNoContent)
		red("hidden")
		s.deleteVideo(v[1], http.StatusNoContent)
		s.takeDown(id)
		s.send(s.k, id)
		red("waiting")
		s.judge(id, 2, nil)
		red("")
		never, _ := s.draft("never online")
		failed = s.addVideo(s.k, never, "failed", post.VideoFailed)
		red("draft")
		s.send(s.k, never)
		red("waiting")
		s.deleteVideo(failed, http.StatusNoContent)
		red("")
		s.judge(never, 0, nil)
		red("rejected")
		s.editText(never, "new")
		red("rejected")
		s.kolDo(s.k, "DELETE", "/posts/"+never, nil, http.StatusNoContent)
		red("")
	},
	"13.5": func(s *scene) {
		for _, c := range []struct{ list, kol, without string }{
			{"draft", "draft pinned draft=new b:fresh A:fresh", "draft red nothing pinned draft=new failed:failed"},
			{"rejected", "rejected red pinned draft=new reason=画质差 b:fresh A:fresh", "rejected red nothing pinned draft=new reason=画质差 failed:failed"},
		} {
			s := newScene(s.t)
			id, a := s.draft("a")
			if c.list == "rejected" {
				s.send(s.k, id)
				s.judge(id, 0, nil)
			}
			s.edit(s.k, id, "new", 1, keep(1))
			s.fill(id)
			b, x := s.addVideo(s.k, id, "b", post.VideoFresh), s.addVideo(s.k, id, "x", post.VideoFresh)
			s.deleteVideo(x, http.StatusNoContent)
			s.free(id, a, b, a)
			s.kolDo(s.k, "PUT", "/posts/"+id+"/hidden", map[string]any{"hidden": true}, http.StatusConflict)
			s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusConflict)
			s.expect(id, c.kol, "-", "no card no folder")
			s.send(s.k, id)
			s.cancel(s.k, id)

			s.deleteVideo(a, http.StatusNoContent)
			s.deleteVideo(b, http.StatusNoContent)
			s.trySend(s.k, id, http.StatusConflict)
			s.addVideo(s.k, id, "failed", post.VideoFailed)
			s.trySend(s.k, id, http.StatusConflict)
			s.expect(id, c.without, "-", "no card no folder")
			s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
			s.kolDo(s.k, "GET", "/posts/"+id, nil, http.StatusNotFound)

			paid, _ := s.paid("v")
			if c.list == "rejected" {
				s.send(s.k, paid)
				s.judge(paid, 0, nil)
			}
			s.reprice(paid, 60)
			s.is("list", s.post(s.k, paid)["list"].(string), c.list)
		}
	},
	"13.6": func(s *scene) {
		for _, c := range []struct{ state, kol, kolAfter, desk, users, usersAfter string }{
			{"new", "waiting red waiting draft=new reason=画质差", "waiting waiting pinned draft=new reason=画质差", "again new was=a rejected=画质差",
				"no card no folder", "no card no folder"},
			{"published", "published red waiting live=a draft=new", "published waiting pinned live=a draft=new", "change new was=a",
				"card=a folder=a", "card=a folder="},
			{"hidden", "hidden red waiting hidden live=a draft=new", "hidden waiting hidden pinned live=a draft=new", "change new was=a",
				"no card folder=a", "no card folder="},
			{"down", "waiting red waiting live=a draft=new down=侵权", "waiting red waiting pinned live=a draft=new down=侵权", "change new was=a down=侵权",
				"no card no folder", "no card no folder"},
		} {
			s := newScene(s.t)
			id, a := s.draft("a")
			r := s.addVideo(s.k, id, "r", post.VideoFresh)
			s.send(s.k, id)
			if c.state == "new" {
				s.judge(id, 0, map[string]string{a: "模糊", r: "模糊"})
				s.judgeVideo(a, nil, http.StatusNoContent)
			} else {
				s.judge(id, 2, map[string]string{r: "模糊"})
				s.save(s.saver, id)
				s.look(id)
				s.hide(s.k, id, c.state == "hidden")
			}
			if c.state == "down" {
				s.takeDown(id)
			}
			failed := s.addVideo(s.k, id, "failed", post.VideoFailed)
			n := s.addVideo(s.k, id, "n", post.VideoProcessing)
			s.editText(id, "new")
			s.send(s.k, id)
			for _, status := range []int{post.VideoProcessing, post.VideoFresh} {
				s.becomes(n, status)
				st, out := s.tryEdit(s.k, id, s.post(s.k, id)["version"].(string), "newer", 0, keep(0))
				expectErr(s.t, st, out, http.StatusConflict, "INVALID_STATE")
				s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusConflict)
				s.kolDo(s.k, "POST", "/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": "x", "size_bytes": 1}, http.StatusConflict)
				s.deleteVideo(n, http.StatusConflict)
				s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusConflict)
			}
			s.expect(id, c.kol+" a:passed r:refused(模糊) failed:failed n:fresh", c.desk+" a:passed r:refused(模糊) n:fresh*", c.users)

			page := s.stamp(id)
			s.free(id, a, n, a, r, failed)
			if c.state == "new" {
				s.kolDo(s.k, "PUT", "/posts/"+id+"/hidden", map[string]any{"hidden": true}, http.StatusConflict)
			} else {
				s.hide(s.k, id, c.state != "hidden")
				s.hide(s.k, id, c.state == "hidden")
			}
			s.deleteVideo(failed, http.StatusNoContent)
			s.is("the reviewer's page", s.stamp(id), page)
			for _, video := range []string{a, r} {
				page = s.stamp(id)
				s.deleteVideo(video, http.StatusNoContent)
				s.tryJudge(id, page, 3, nil, http.StatusConflict)
			}
			s.expect(id, c.kolAfter+" n:fresh", c.desk+" gone=a gone=r n:fresh*", c.usersAfter)
			page = s.stamp(id)
			s.cancel(s.k, id)
			s.tryJudge(id, page, 3, nil, http.StatusConflict)
			s.editText(id, "newer")
			s.deleteVideo(n, http.StatusNoContent)

			paid, _ := s.paid("v")
			if c.state != "new" {
				s.pass(s.k, paid)
				s.hide(s.k, paid, c.state == "hidden")
				if c.state == "down" {
					s.takeDown(paid)
				}
				s.editText(paid, "new")
			}
			s.send(s.k, paid)
			s.reprice(paid, 60)
			s.is("waiting", fmt.Sprint(s.post(s.k, paid)["sent_at"]), at(s.now))
		}
	},
	"13.7": func(s *scene) {
		for _, c := range []struct{ list, kol, users, kolAfter, usersAfter string }{
			{"published", "published red pinned live=text draft=new", "card=text", "published nothing pinned live=new", "card=new"},
			{"hidden", "hidden red hidden pinned live=text draft=new", "no card", "hidden nothing hidden pinned live=new", "no card"},
		} {
			s := newScene(s.t)
			id, v := s.watched("a", "b")
			s.hide(s.k, id, c.list == "hidden")
			s.trySend(s.k, id, http.StatusConflict)
			s.editText(id, "new")
			s.send(s.k, id)
			s.cancel(s.k, id)
			s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusOK)
			s.trySend(s.k, id, http.StatusConflict)
			for _, status := range []int{post.VideoUploading, post.VideoProcessing, post.VideoFailed, post.VideoFresh} {
				s.deleteVideo(s.addVideo(s.k, id, "x", status), http.StatusNoContent)
			}
			n := s.addVideo(s.k, id, "n", post.VideoFresh)
			s.send(s.k, id)
			s.cancel(s.k, id)
			s.judgeVideo(v[1], "模糊", http.StatusNoContent)
			s.kolDo(s.k, "PATCH", "/videos/"+v[1], map[string]any{"title": "x"}, http.StatusConflict)
			s.free(id, v[0], n, v[0], v[1])
			s.hide(s.k, id, c.list != "hidden")
			s.hide(s.k, id, c.list == "hidden")
			s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusConflict)
			s.editText(id, "new")
			s.expect(id, c.kol+" n:fresh A:passed b:refused(模糊)", "-", c.users+" folder=A")

			for _, video := range []string{n, v[0], v[1]} {
				s.deleteVideo(video, http.StatusNoContent)
			}
			s.pass(s.k, id)
			s.expect(id, c.kolAfter, "-", c.usersAfter+" folder=")

			paid, _ := s.paid("v")
			s.pass(s.k, paid)
			s.hide(s.k, paid, c.list == "hidden")
			s.reprice(paid, 60)
		}
	},
}
