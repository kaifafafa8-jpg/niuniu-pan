package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// aired is how these cases begin: a post is online with these videos, the saver, a member, has its folder, and the fan has seen
// it. other came online a minute later, so it stands in front of the post until that one moves.
func (s *scene) aired(titles ...string) (id, other string, videos []string) {
	s.t.Helper()
	id, videos = s.published(s.k, titles...)
	s.save(s.saver, id)
	s.setExpiry(s.saver.id, s.now.AddDate(1, 0, 0))
	s.wait()
	other, _ = s.published(s.k, "o")
	s.kolPage(s.fan, s.k)
	s.wait()
	s.before = s.figures()
	return id, other, videos
}

// twice plays a case without and with what its row says makes no difference, each time in a scene of its own.
func (s *scene) twice(what string, play func(s *scene, with bool)) {
	for _, with := range []bool{false, true} {
		s.t.Run(fmt.Sprintf("%s=%v", what, with), func(t *testing.T) { play(newScene(t), with) })
	}
}

// oneMore is another post of the KOL that waits, behind those that wait already.
func (s *scene) oneMore() string {
	s.t.Helper()
	id := s.kolFolder(s.k, "f")
	s.addVideo(s.k, id, "x", post.VideoFresh)
	s.send(s.k, id)
	return id
}

// stand checks the order of the posts in the KOL's 已发布, on his page and in 关注. 推荐 goes by the grade as well.
func (s *scene) stand(posts ...string) {
	s.t.Helper()
	want := strings.Join(posts, ",")
	s.is("已发布", ids(s.list(s.k.token, "/api/v1/kol/posts?limit=50&list=published"), "id"), want)
	s.is("KOL's page", ids(s.kolFeed(s.k), "id"), want)
	s.is("关注", ids(s.feed("&following=1", s.discoverToken(s.fan)), "id"), want)
}

// pictures are those that users see in a post.
func (s *scene) pictures(id string) string {
	s.t.Helper()
	for _, p := range s.kolFeed(s.k) {
		if p["id"] == id {
			return fmt.Sprint(p["image_urls"])
		}
	}
	s.t.Fatalf("users do not see post %s", id)
	return ""
}

// grade is the one that reviewers see.
func (s *scene) grade(id string) string {
	s.t.Helper()
	return fmt.Sprint(s.desk("GET", "/posts/"+id, nil, http.StatusOK)["grade"])
}

func (s *scene) dropVideo(video string) {
	s.t.Helper()
	s.kolDo(s.k, "DELETE", "/videos/"+video, nil, http.StatusNoContent)
}

func (s *scene) dropDraft(id string) {
	s.t.Helper()
	s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusOK)
}

// saveRefused is a click on 保存 while the post waits.
func (s *scene) saveRefused(id string) {
	s.t.Helper()
	st, out := s.tryEdit(s.k, id, s.post(s.k, id)["version"].(string), "x", 0, keep(0))
	expectErr(s.t, st, out, http.StatusConflict, "INVALID_STATE")
}

// frozen: the KOL can play a refused video, and not change it.
func (s *scene) frozen(video string) {
	s.t.Helper()
	if w := s.raw(call{method: "GET", path: "/api/v1/kol/hls/" + video + ".m3u8", token: s.k.token}); w.Code != http.StatusOK {
		s.t.Fatalf("the KOL cannot play video %s: %d %s", video, w.Code, w.Body)
	}
	s.kolDo(s.k, "PATCH", "/videos/"+video, map[string]any{"title": "x"}, http.StatusConflict)
	s.kolDo(s.k, "POST", "/videos/"+video+"/cover-upload", nil, http.StatusConflict)
}

// watch is what the saver gets when he plays a video.
func (s *scene) watch(video string, want int) {
	s.t.Helper()
	if st, out := s.play(s.saver.token, video); st != want {
		s.t.Fatalf("play = %d %v, want %d", st, out, want)
	}
}

// Chapters 5 to 8: what a KOL does with a post that has been online.
var casesOnline = map[string]func(s *scene){
	"5.1": func(s *scene) {
		id, _, _ := s.aired("a", "b", "c", "d")
		e := s.addVideo(s.k, id, "e", post.VideoProcessing)
		s.send(s.k, id)
		s.expect(id, "published waiting processing live=text a:passed b:passed c:passed d:passed e:processing", "-", "card=text folder=a,b,c,d")
		s.wait()
		later := s.oneMore()
		s.becomes(e, post.VideoFresh)
		waiting := func() {
			s.t.Helper()
			s.expect(id, "published waiting live=text a:passed b:passed c:passed d:passed e:fresh",
				"change text a:passed b:passed c:passed d:passed e:fresh*", "card=text folder=a,b,c,d")
		}
		waiting()
		s.is("queue", s.queue(), id+","+later)
		more := map[string]any{"key": newKey(), "title": "f", "size_bytes": 1}
		s.saveRefused(id)
		s.kolDo(s.k, "POST", "/posts/"+id+"/videos", more, http.StatusConflict)
		s.kolDo(s.k, "DELETE", "/videos/"+e, nil, http.StatusConflict)
		waiting()
		s.cancel(s.k, id)
		s.edit(s.k, id, "new", 0, keep(0))
		s.kolDo(s.k, "POST", "/posts/"+id+"/videos", more, http.StatusCreated)
		s.dropVideo(e)
		s.expect(id, "published uploading live=text draft=new a:passed b:passed c:passed d:passed f:uploading", "-", "card=text folder=a,b,c,d")
	},
	"5.2": func(s *scene) {
		id, other, _ := s.aired("a", "b", "c", "d")
		s.addVideo(s.k, id, "e", post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.desk("PUT", "/queue/"+id, map[string]any{"stamp": s.item(id)["stamp"], "videos": map[string]any{}}, http.StatusBadRequest) // no grade
		s.judge(id, 2, nil)
		s.expect(id, "published nothing live=text a:passed b:passed c:passed d:passed e:passed", "-", "card=text folder=a,b,c,d,e update dot")
		s.is("published at", s.publishedAt(id), sent)
		s.stand(id, other)
		s.is("grade", s.grade(id), "2")
		if grade, told := s.post(s.k, id)["grade"]; told {
			s.t.Fatalf("the KOL is told the grade: %v", grade)
		}
		s.is("records", s.records(), "judge=3, judge=3, judge=2")
		s.is("today", s.today(), "0 0 1 0")
		s.now = s.now.Add(5 * time.Hour) // less than the 6 that 人上人 is worth
		newest, _ := s.published(s.k, "n")
		s.stand(newest, id, other)
		s.is("推荐", s.recommended(id, other, newest), id+","+newest+","+other)
	},
	"5.3": func(s *scene) {
		id, other, v := s.aired("a", "b", "c")
		published := s.publishedAt(id)
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		s.wait()
		s.judge(id, 3, map[string]string{v[0]: "模糊"})
		s.expect(id, "published red nothing live=new a:refused(模糊) b:passed c:passed", "-", "card=new folder=b,c")
		s.watch(v[0], http.StatusNotFound)
		s.addVideo(s.k, id, "d", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 0, map[string]string{v[1]: "有水印"})
		s.expect(id, "published red live=new reason=画质差 a:refused(模糊) b:refused(有水印) c:passed d:fresh", "-", "card=new folder=c")
		s.watch(v[1], http.StatusNotFound)
		s.watch(v[2], http.StatusOK)
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		for _, video := range v[:2] {
			s.frozen(video)
			s.dropVideo(video)
		}
	},
	"5.4": func(s *scene) {
		s.twice("hidden", func(s *scene, hidden bool) {
			id, _, v := s.aired("a", "b")
			list, flag, card := "published", "", "card=text"
			if hidden {
				s.hide(s.k, id, true)
				list, flag, card = "hidden", " hidden", "no card"
			}
			s.trySend(s.k, id, http.StatusConflict)
			s.expect(id, list+" nothing"+flag+" live=text a:passed b:passed", "-", card+" folder=a,b")
			failed := s.addVideo(s.k, id, "c", post.VideoFailed)
			s.trySend(s.k, id, http.StatusConflict)
			s.expect(id, list+" red nothing"+flag+" live=text a:passed b:passed c:failed", "-", card+" folder=a,b")
			s.dropVideo(failed)
			s.expect(id, list+" nothing"+flag+" live=text a:passed b:passed", "-", card+" folder=a,b")
			s.judgeVideo(v[0], "模糊", http.StatusNoContent)
			s.judgeVideo(v[1], "模糊", http.StatusNoContent)
			s.trySend(s.k, id, http.StatusConflict)
			s.expect(id, list+" red nothing"+flag+" live=text a:refused(模糊) b:refused(模糊)", "-", card+" folder=")
		})
	},
	"5.5": func(s *scene) {
		id, _, _ := s.aired("a")
		b := s.addVideo(s.k, id, "b", post.VideoProcessing)
		s.send(s.k, id)
		s.becomes(b, post.VideoFailed)
		s.expect(id, "published red waiting nothing live=text a:passed b:failed", "-", "card=text folder=a")
		s.cancelDead()
		s.expect(id, "published red nothing live=text a:passed b:failed", "-", "card=text folder=a")
		s.dropVideo(b)
		c := s.addVideo(s.k, id, "c", post.VideoProcessing)
		s.send(s.k, id)
		s.becomes(c, post.VideoFailed)
		s.takeDown(id)
		s.cancelDead()
		s.expect(id, "waiting red waiting live=text down=侵权 a:passed c:failed", "change text down=侵权 a:passed", "no card no folder")
	},
	"5.6": func(s *scene) {
		s.twice("fails before it is sent in", func(s *scene, before bool) {
			id, other, _ := s.aired("a")
			s.addVideo(s.k, id, "b", post.VideoFresh)
			c := s.addVideo(s.k, id, "c", post.VideoProcessing)
			if before {
				s.becomes(c, post.VideoFailed)
			}
			s.send(s.k, id)
			sent := at(s.now)
			s.becomes(c, post.VideoFailed)
			s.cancelDead()
			s.expect(id, "published red waiting live=text a:passed b:fresh c:failed", "change text a:passed b:fresh*", "card=text folder=a")
			s.tryJudge(id, s.item(id)["stamp"].(string), 3, map[string]string{c: "模糊"}, http.StatusConflict)
			s.judgeVideo(c, "模糊", http.StatusConflict)
			s.wait()
			s.judge(id, 3, nil)
			s.expect(id, "published red nothing live=text a:passed b:passed c:failed", "-", "card=text folder=a,b update dot")
			s.is("published at", s.publishedAt(id), sent)
			s.stand(id, other)
			s.dropVideo(c)
			s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		})
	},
	"5.7": func(s *scene) {
		s.twice("a new text too", func(s *scene, edited bool) {
			id, other, _ := s.aired("a")
			text := "text"
			if edited {
				text = "new"
				s.edit(s.k, id, text, 0, keep(0))
			}
			s.addVideo(s.k, id, "b", post.VideoFresh)
			c := s.addVideo(s.k, id, "c", post.VideoFresh)
			s.send(s.k, id)
			sent := at(s.now)
			s.wait()
			s.judge(id, 3, map[string]string{c: "模糊"})
			s.expect(id, "published red nothing live="+text+" a:passed b:passed c:refused(模糊)", "-", "card="+text+" folder=a,b update dot")
			s.watch(c, http.StatusNotFound)
			s.is("published at", s.publishedAt(id), sent)
			s.stand(id, other)
			s.frozen(c)
			s.judgeVideo(c, nil, http.StatusNoContent)
			s.expect(id, "published nothing live="+text+" a:passed b:passed c:passed", "-", "card="+text+" folder=a,b,c update dot")
			s.judgeVideo(c, "模糊", http.StatusNoContent)
			s.dropVideo(c)
			s.expect(id, "published nothing live="+text+" a:passed b:passed", "-", "card="+text+" folder=a,b update dot")
		})
	},
	"5.8": func(s *scene) {
		s.twice("a new text too", func(s *scene, edited bool) {
			id, other, _ := s.aired("a")
			published, versions, waits := s.publishedAt(id), "live=text", "change text"
			if edited {
				s.edit(s.k, id, "new", 0, keep(0))
				versions, waits = "live=text draft=new", "change new"
			}
			b := s.addVideo(s.k, id, "b", post.VideoFresh)
			s.addVideo(s.k, id, "c", post.VideoFresh)
			s.send(s.k, id)
			s.wait()
			s.judge(id, 0, map[string]string{b: "模糊"})
			s.expect(id, "published red "+versions+" reason=画质差 a:passed b:refused(模糊) c:fresh", "-", "card=text folder=a")
			s.is("published at", s.publishedAt(id), published)
			s.stand(other, id)
			s.is("records", s.records(), "judge=3, judge=3, judge=0(画质差)")
			s.is("today", s.today(), "1 0 0 0")
			s.send(s.k, id)
			s.expect(id, "published red waiting "+versions+" reason=画质差 a:passed b:refused(模糊) c:fresh",
				waits+" rejected=画质差 a:passed b:refused(模糊) c:fresh", "card=text folder=a")
		})
	},
	"5.9": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		c := s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 1, map[string]string{b: "模糊", c: "有水印"})
		s.expect(id, "published red nothing live=text a:passed b:refused(模糊) c:refused(有水印)", "-", "card=text top folder=a")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.is("推荐", s.recommended(id, other), id+","+other)
		s.is("grade", s.grade(id), "1")
		s.is("today", s.today(), "0 1 0 0")
		s.dropVideo(b)
		s.expect(id, "published red nothing live=text a:passed c:refused(有水印)", "-", "card=text top folder=a")
		s.judgeVideo(c, nil, http.StatusNoContent)
		s.expect(id, "published nothing live=text a:passed c:passed", "-", "card=text top folder=a,c update dot")
	},
	"5.10": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		c := s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 0, map[string]string{b: "模糊", c: "有水印"})
		s.expect(id, "published red nothing live=text a:passed b:refused(模糊) c:refused(有水印)", "-", "card=text folder=a")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.is("grade", s.grade(id), "3")
		s.is("records", s.records(), "judge=3, judge=3, judge=0(画质差)")
		s.is("today", s.today(), "1 0 0 0")
	},
	"5.11": func(s *scene) {
		id, other, _ := s.aired("a")
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		c := s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 0, nil)
		s.expect(id, "published red live=text reason=画质差 a:passed b:fresh c:fresh", "-", "card=text folder=a")
		s.wait()
		s.send(s.k, id)
		s.expect(id, "published waiting live=text reason=画质差 a:passed b:fresh c:fresh",
			"change text rejected=画质差 a:passed b:fresh c:fresh", "card=text folder=a")
		s.cancel(s.k, id)
		s.dropVideo(b)
		s.dropVideo(c)
		s.expect(id, "published nothing live=text a:passed", "-", "card=text folder=a")
		s.stand(other, id)
	},
	"5.12": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 3, map[string]string{b: "模糊"})
		s.expect(id, "published red nothing live=text a:passed b:refused(模糊)", "-", "card=text folder=a")
		s.wait()
		s.judgeVideo(b, nil, http.StatusNoContent)
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.watch(b, http.StatusOK)
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.is("records", s.records(), "judge=3, judge=3, judge=3, allow b")
		s.judgeVideo(b, "模糊", http.StatusNoContent)
		s.dropVideo(b)
		s.judgeVideo(b, nil, http.StatusNotFound)
	},
	"5.13": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		s.edit(s.k, id, "new", 0, keep(0))
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		later := s.oneMore()
		s.judge(id, 0, map[string]string{b: "模糊"})
		s.expect(id, "published red live=text draft=new reason=画质差 a:passed b:refused(模糊) c:fresh", "-", "card=text folder=a")
		s.is("today", s.today(), "1 0 0 0")
		s.is("can undo", s.canUndo(id), "yes")
		s.wait()
		s.undo(id, http.StatusNoContent)
		s.expect(id, "published waiting live=text draft=new reason=画质差 a:passed b:fresh c:fresh",
			"change new was=text a:passed b:fresh* c:fresh*", "card=text folder=a")
		s.is("queue", s.queue(), id+","+later)
		s.is("records", s.records(), "judge=3, judge=3, judge=0(画质差)~")
		s.is("today", s.today(), "0 0 0 0")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=new a:passed b:passed c:passed", "-", "card=new folder=a,b,c update dot")
		s.is("published at", s.publishedAt(id), sent)
		s.stand(id, other)
	},
	"5.14": func(s *scene) {
		id, other, v := s.aired("a", "b")
		published := s.publishedAt(id)
		s.edit(s.k, id, "new", 0, keep(0))
		c := s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		later := s.oneMore()
		s.judge(id, 0, map[string]string{v[0]: "模糊", c: "有水印"})
		s.expect(id, "published red live=text draft=new reason=画质差 a:refused(模糊) b:passed c:refused(有水印)", "-", "card=text folder=b")
		s.wait()
		s.undo(id, http.StatusNoContent)
		s.expect(id, "published waiting live=text draft=new reason=画质差 a:passed b:passed c:fresh",
			"change new was=text a:passed b:passed c:fresh*", "card=text folder=a,b")
		s.watch(v[0], http.StatusOK)
		s.is("queue", s.queue(), id+","+later)
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.judge(id, 3, map[string]string{v[0]: "模糊"})
		s.expect(id, "published red nothing live=new a:refused(模糊) b:passed c:passed", "-", "card=new folder=b,c update dot")
	},

	"6.1": func(s *scene) {
		id, other, _ := s.aired("a")
		s.edit(s.k, id, "new", 0, keep(0))
		s.expect(id, "published live=text draft=new a:passed", "-", "card=text folder=a")
		s.edit(s.k, id, "newer", media.PostImages, keep(2))
		s.fill(id)
		s.expect(id, "published live=text draft=newer a:passed", "-", "card=text folder=a")
		s.is("pictures", s.pictures(id), "[]")
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.now = s.now.AddDate(0, 6, 0)
		s.cancelDead()
		s.expect(id, "published live=text draft=newer a:passed b:fresh", "-", "card=text folder=a")
		s.stand(other, id)
		s.dropVideo(b)
		s.expect(id, "published live=text draft=newer a:passed", "-", "card=text folder=a")
	},
	"6.2": func(s *scene) {
		s.twice("film", func(s *scene, film bool) {
			mediaType := media.PostImages
			if film {
				mediaType = media.PostVideo
			}
			id, _, _ := s.aired("a")
			draft, _ := s.edit(s.k, id, "new", mediaType, keep(1))
			s.exec(`UPDATE versions SET status = ? WHERE id = ?`, post.Processing, draft["version"])
			s.send(s.k, id)
			s.expect(id, "published waiting processing live=text draft=new a:passed", "-", "card=text folder=a")
			s.fill(id)
			s.expect(id, "published waiting live=text draft=new a:passed", "change new was=text a:passed", "card=text folder=a")
			file := s.item(id)["film"]
			if !film {
				file = s.item(id)["pictures"].([]any)[0]
			}
			s.is("the file", fmt.Sprint(file.(map[string]any)["change"]), "new")
			s.saveRefused(id)
			s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusConflict)
			s.expect(id, "published waiting live=text draft=new a:passed", "change new was=text a:passed", "card=text folder=a")
			s.cancel(s.k, id)
			s.edit(s.k, id, "newer", mediaType, keep(1, 0))
			s.expect(id, "published live=text draft=newer a:passed", "-", "card=text folder=a")
			s.dropDraft(id)
			s.expect(id, "published nothing live=text a:passed", "-", "card=text folder=a")
		})
	},
	"6.3": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		s.edit(s.k, id, "new", media.PostImages, keep(2))
		s.fill(id)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 1, nil)
		s.expect(id, "published nothing live=new a:passed", "-", "card=new top folder=a")
		s.stand(other, id)
		s.is("推荐", s.recommended(id, other), id+","+other)
		before := s.pictures(id)
		s.edit(s.k, id, "new", media.PostImages, keep(2, 1)) // the second picture first, and one more
		s.fill(id)
		s.send(s.k, id)
		s.wait()
		s.expect(id, "published waiting live=new draft=new a:passed", "change new pictures_gone=1 a:passed", "card=new top folder=a")
		s.is("pictures", s.pictures(id), before)
		after := fmt.Sprint(s.post(s.k, id)["draft"].(map[string]any)["image_urls"])
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=new a:passed", "-", "card=new folder=a")
		s.is("pictures", s.pictures(id), after)
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.is("推荐", s.recommended(id, other), other+","+id)
	},
	"6.4": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		s.edit(s.k, id, "b", 0, keep(0))
		s.send(s.k, id)
		s.wait()
		s.judge(id, 0, nil)
		s.expect(id, "published red live=text draft=b reason=画质差 a:passed", "-", "card=text folder=a")
		s.wait()
		s.send(s.k, id)
		s.expect(id, "published waiting live=text draft=b reason=画质差 a:passed", "change b rejected=画质差 a:passed", "card=text folder=a")
		s.wait()
		s.desk("PUT", "/queue/"+id, map[string]any{"stamp": s.item(id)["stamp"], "grade": 0, "reason": "有错字"}, http.StatusNoContent)
		s.expect(id, "published red live=text draft=b reason=有错字 a:passed", "-", "card=text folder=a")
		s.edit(s.k, id, "c", 0, keep(0))
		s.expect(id, "published red live=text draft=c reason=有错字 a:passed", "-", "card=text folder=a")
		s.wait()
		s.send(s.k, id)
		s.expect(id, "published waiting live=text draft=c reason=有错字 a:passed", "change c was=b rejected=有错字 a:passed", "card=text folder=a")
		s.wait()
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=c a:passed", "-", "card=c folder=a")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.is("records", s.records(), "judge=3, judge=3, judge=0(画质差), judge=0(有错字), judge=3")
	},
	"6.5": func(s *scene) {
		id, other, _ := s.aired("a")
		s.edit(s.k, id, "new", 0, keep(0))
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=new a:passed b:passed c:passed", "-", "card=new folder=a,b,c update dot")
		s.is("published at", s.publishedAt(id), sent)
		s.stand(id, other)
		s.is("records", s.records(), "judge=3, judge=3, judge=3")
	},
	"6.6": func(s *scene) {
		id, other, _ := s.aired("a")
		s.edit(s.k, id, "new", 0, keep(0))
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 0, nil)
		s.expect(id, "published red live=text draft=new reason=画质差 a:passed b:fresh c:fresh", "-", "card=text folder=a")
		s.stand(other, id)
		s.edit(s.k, id, "better", 0, keep(0))
		s.send(s.k, id)
		s.expect(id, "published waiting live=text draft=better reason=画质差 a:passed b:fresh c:fresh",
			"change better was=new rejected=画质差 a:passed b:fresh c:fresh", "card=text folder=a")
	},
	"6.7": func(s *scene) {
		s.twice("the text goes first", func(s *scene, textFirst bool) {
			id, other, _ := s.aired("a")
			s.edit(s.k, id, "new", 0, keep(0))
			b := s.addVideo(s.k, id, "b", post.VideoFresh)
			c := s.addVideo(s.k, id, "c", post.VideoFailed)
			s.send(s.k, id)
			s.wait()
			s.judge(id, 0, nil)
			s.is("can undo", s.canUndo(id), "yes")
			if textFirst {
				s.dropDraft(id)
				s.expect(id, "published red live=text reason=画质差 a:passed b:fresh c:failed", "-", "card=text folder=a")
				s.dropVideo(b)
				s.expect(id, "published red nothing live=text reason=画质差 a:passed c:failed", "-", "card=text folder=a")
			} else {
				s.dropVideo(b)
				s.expect(id, "published red live=text draft=new reason=画质差 a:passed c:failed", "-", "card=text folder=a")
			}
			s.is("can undo", s.canUndo(id), "changed")
			s.undo(id, http.StatusConflict)
			s.dropVideo(c)
			if !textFirst {
				s.expect(id, "published red live=text draft=new reason=画质差 a:passed", "-", "card=text folder=a")
				s.dropDraft(id)
			}
			s.expect(id, "published nothing live=text a:passed", "-", "card=text folder=a")
			s.stand(other, id)
		})
	},
	"6.8": func(s *scene) {
		id, other, _ := s.aired("a")
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		s.wait()
		s.judge(id, 0, nil)
		s.expect(id, "published red live=text draft=new reason=画质差 a:passed", "-", "card=text folder=a")
		s.dropDraft(id)
		s.expect(id, "published nothing live=text a:passed", "-", "card=text folder=a")
		s.is("can undo", s.canUndo(id), "changed")
		s.undo(id, http.StatusConflict)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		s.cancel(s.k, id)
		s.edit(s.k, id, "newer", 0, keep(0)) // never sent in
		s.expect(id, "published live=text draft=newer a:passed b:fresh", "-", "card=text folder=a")
		s.dropDraft(id)
		s.expect(id, "published live=text a:passed b:fresh", "-", "card=text folder=a")
		s.stand(other, id)
	},
	"6.9": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		s.edit(s.k, id, "new", 0, keep(0))
		b := s.addVideo(s.k, id, "b", post.VideoProcessing)
		s.send(s.k, id)
		s.becomes(b, post.VideoFailed)
		s.cancelDead()
		s.expect(id, "published red waiting live=text draft=new a:passed b:failed", "change new was=text a:passed", "card=text folder=a")
		s.wait()
		s.judge(id, 3, nil)
		s.expect(id, "published red nothing live=new a:passed b:failed", "-", "card=new folder=a")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
	},
	"6.10": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 3, map[string]string{b: "模糊"})
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		s.wait()
		s.expect(id, "published red waiting live=text draft=new a:passed b:refused(模糊)",
			"change new was=text a:passed b:refused(模糊)", "card=text folder=a")
		s.tryJudge(id, s.item(id)["stamp"].(string), 3, map[string]string{b: "有水印"}, http.StatusConflict)
		s.judge(id, 3, nil)
		s.expect(id, "published red nothing live=new a:passed b:refused(模糊)", "-", "card=new folder=a")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.judge(id, 3, nil)
		s.expect(id, "published red nothing live=new a:passed b:refused(模糊) c:passed", "-", "card=new folder=a,c update dot")
		s.watch(b, http.StatusNotFound)
		s.is("published at", s.publishedAt(id), sent)
		s.stand(id, other)
	},

	"7.1": func(s *scene) {
		id, other, v := s.aired("a", "b", "c")
		published := s.publishedAt(id)
		s.dropVideo(v[0])
		s.expect(id, "published nothing live=text b:passed c:passed", "-", "card=text folder=b,c")
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		s.dropVideo(v[1])
		s.expect(id, "published waiting live=text draft=new c:passed", "change new was=text gone=a gone=b c:passed", "card=text folder=c")
		for _, video := range v[:2] {
			s.watch(video, http.StatusNotFound)
			s.judgeVideo(video, "模糊", http.StatusNotFound)
		}
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
	},
	"7.2": func(s *scene) {
		id, other, _ := s.aired("a")
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.judgeVideo(b, "模糊", http.StatusNoContent)
		s.expect(id, "published red nothing live=text a:passed b:refused(模糊)", "-", "card=text folder=a")
		s.watch(b, http.StatusNotFound)
		s.stand(id, other)
		s.judgeVideo(b, nil, http.StatusNoContent)
		s.is("records", s.records(), "judge=3, judge=3, judge=3, refuse b(模糊), allow b")
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.dropVideo(b)
		s.expect(id, "published nothing live=text a:passed", "-", "card=text folder=a")
		s.watch(b, http.StatusNotFound)
		s.is("published at", s.publishedAt(id), sent)
		s.stand(id, other)
	},
	"7.3": func(s *scene) {
		s.twice("hidden", func(s *scene, hidden bool) {
			id, other, v := s.aired("a", "b")
			kol, card, shown := "published nothing live=text", "card=text", []string{other, id}
			if hidden {
				s.hide(s.k, id, true)
				kol, card, shown = "hidden nothing hidden live=text", "no card", shown[:1]
			}
			s.dropVideo(v[0])
			s.dropVideo(v[1])
			s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusConflict)
			s.expect(id, kol, "", card+" folder=")
			s.stand(shown...)
		})
	},
	"7.4": func(s *scene) {
		id, other, v := s.aired("a")
		s.dropVideo(v[0])
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.expect(id, "published waiting live=text b:fresh", "change text gone=a b:fresh*", "card=text folder=")
		s.judge(id, 2, nil)
		s.expect(id, "published nothing live=text b:passed", "-", "card=text folder=b update dot")
		s.is("grade", s.grade(id), "2")
		s.is("published at", s.publishedAt(id), sent)
		s.stand(id, other)
	},
	"7.5": func(s *scene) {
		id, other, v := s.aired("a")
		published := s.publishedAt(id)
		s.dropVideo(v[0])
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		s.wait()
		s.expect(id, "published waiting live=text draft=new", "change new was=text gone=a", "card=text folder=")
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=new", "-", "card=new folder=")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
	},
	"7.6": func(s *scene) {
		id, _, v := s.aired("a", "b")
		playing := s.playURL(s.saver.token, v[0])
		expectM3u8(s.t, s.fetch(playing), 2)
		s.dropVideo(v[0])
		expectHLSErr(s.t, s.fetch(playing), http.StatusNotFound, "NOT_FOUND")
		s.watch(v[0], http.StatusNotFound)
		s.is("the folder", ids(s.open(s.saver, id), "id"), v[1])
		s.expect(id, "published nothing live=text b:passed", "", "card=text folder=b")
	},
	"7.7": func(s *scene) {
		id, _, _ := s.aired("a")
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		c := s.addVideo(s.k, id, "c", post.VideoFailed)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 3, map[string]string{b: "模糊"})
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		stamp := s.item(id)["stamp"].(string)
		s.expect(id, "published red waiting live=text draft=new a:passed b:refused(模糊) c:failed",
			"change new was=text a:passed b:refused(模糊)", "card=text folder=a")
		s.dropVideo(c)
		s.expect(id, "published red waiting live=text draft=new a:passed b:refused(模糊)",
			"change new was=text a:passed b:refused(模糊)", "card=text folder=a")
		s.is("stamp", s.item(id)["stamp"].(string), stamp)
		s.dropVideo(b)
		s.judgeVideo(b, nil, http.StatusNotFound)
		s.tryJudge(id, stamp, 3, nil, http.StatusConflict)
		s.expect(id, "published waiting live=text draft=new a:passed", "change new was=text gone=b a:passed", "card=text folder=a")
	},

	"8.1": func(s *scene) {
		id, other, v := s.aired("a")
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.hide(s.k, id, true)
		s.expect(id, "hidden nothing hidden live=text a:passed b:passed", "-", "no card folder=a,b update")
		s.stand(other)
		s.is("the record", fmt.Sprint(s.desk("GET", "/posts/"+id, nil, http.StatusOK)["hidden"]), "kol")
		st, out := s.trySave(s.guest, id)
		expectErr(s.t, st, out, http.StatusNotFound, "NOT_FOUND")
		s.watch(v[0], http.StatusOK)
		s.open(s.saver, id)
		s.wait()
		s.addVideo(s.k, id, "c", post.VideoFresh)
		s.pass(s.k, id)
		s.expect(id, "hidden nothing hidden live=text a:passed b:passed c:passed", "-", "no card folder=a,b,c update")
	},
	"8.2": func(s *scene) {
		id, other, _ := s.aired("a")
		published := s.publishedAt(id)
		hideAndShow := func() {
			s.hide(s.k, id, true)
			s.wait()
			s.hide(s.k, id, false)
		}
		hideAndShow()
		s.expect(id, "published nothing live=text a:passed", "-", "card=text folder=a")
		s.is("published at", s.publishedAt(id), published)
		s.stand(other, id)
		s.is("推荐", s.recommended(id, other), other+","+id)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		hideAndShow()
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.kolPage(s.fan, s.k)
		hideAndShow()
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update")
	},
	"8.3": func(s *scene) {
		id, other, _ := s.aired("a")
		s.hide(s.k, id, true)
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		s.wait()
		s.expect(id, "hidden waiting hidden live=text draft=new a:passed", "change new was=text a:passed", "no card folder=a")
		s.judge(id, 1, nil)
		s.expect(id, "hidden nothing hidden live=new a:passed", "-", "no card folder=a")
		s.hide(s.k, id, false)
		s.expect(id, "published nothing live=new a:passed", "-", "card=new top folder=a")
		s.stand(other, id)
	},
	"8.4": func(s *scene) {
		id, other, _ := s.aired("a")
		visitor := s.createUser() // who will look at the KOL's page while the post is hidden
		s.follow(visitor, s.k)
		s.hide(s.k, id, true)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.expect(id, "hidden waiting hidden live=text a:passed b:fresh", "change text a:passed b:fresh*", "no card folder=a")
		s.judge(id, 3, nil)
		s.expect(id, "hidden nothing hidden live=text a:passed b:passed", "-", "no card folder=a,b update")
		s.hide(s.k, id, false)
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
		s.is("published at", s.publishedAt(id), sent)
		s.stand(id, other)
		s.hide(s.k, id, true)
		s.wait()
		s.published(s.k, "n")
		s.kolPage(visitor, s.k)
		s.hide(s.k, id, false)
		if s.dot(visitor) {
			s.t.Fatal("a dot for somebody who has seen a later video")
		}
	},
	"8.5": func(s *scene) {
		id, _, _ := s.aired("a")
		s.hide(s.k, id, true)
		s.edit(s.k, id, "new", 0, keep(0))
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		s.wait()
		s.judge(id, 0, nil)
		s.expect(id, "hidden red hidden live=text draft=new reason=画质差 a:passed b:fresh", "-", "no card folder=a")
		s.send(s.k, id)
		s.expect(id, "hidden waiting hidden live=text draft=new reason=画质差 a:passed b:fresh",
			"change new rejected=画质差 a:passed b:fresh", "no card folder=a")
	},
	"8.6": func(s *scene) {
		id, other, _ := s.aired("a")
		s.edit(s.k, id, "new", 0, keep(0))
		s.send(s.k, id)
		s.wait()
		later := s.oneMore()
		stamp := s.item(id)["stamp"].(string)
		s.hide(s.k, id, true)
		s.expect(id, "hidden waiting hidden live=text draft=new a:passed", "change new was=text a:passed", "no card folder=a")
		s.is("queue", s.queue(), id+","+later)
		s.stand(other)
		s.hide(s.k, id, false)
		s.expect(id, "published waiting live=text draft=new a:passed", "change new was=text a:passed", "card=text folder=a")
		s.is("queue", s.queue(), id+","+later)
		s.stand(other, id)
		s.hide(s.k, id, true)
		s.tryJudge(id, stamp, 3, nil, http.StatusNoContent)
		s.expect(id, "hidden nothing hidden live=new a:passed", "-", "no card folder=a")
	},
	"8.7": func(s *scene) {
		id, _, v := s.aired("a")
		s.hide(s.k, id, true)
		s.takeDown(id)
		s.expect(id, "rejected red hidden live=text down=侵权 a:passed", "-", "no card no folder")
		s.watch(v[0], http.StatusNotFound)
		s.is("records", s.records(), "judge=3, judge=3, down(侵权)")
	},
	"8.8": func(s *scene) {
		id, other, _ := s.aired("a")
		s.save(s.saver, other)
		s.must(call{method: "PUT", path: "/api/v1/saves/" + id + "/pin", token: s.saver.token}, http.StatusNoContent)
		saves := func() string { return fmt.Sprint(s.list(s.saver.token, "/api/v1/saves")) }
		before := saves()
		s.hide(s.k, id, true)

		s.takeDown(id)
		s.expect(id, "rejected red hidden live=text down=侵权 a:passed", "-", "no card no folder")
		s.putBack(id)
		s.expect(id, "hidden nothing hidden live=text a:passed", "-", "no card folder=a")
		s.is("网盘", saves(), before)
		s.is("grade", s.grade(id), "3")

		s.takeDown(id)
		s.send(s.k, id)
		s.expect(id, "waiting red waiting hidden live=text down=侵权 a:passed", "change text down=侵权 a:passed", "no card no folder")
		s.judge(id, 2, nil)
		s.expect(id, "hidden nothing hidden live=text a:passed", "-", "no card folder=a")
		s.is("网盘", saves(), before)
		s.is("grade", s.grade(id), "2")

		s.takeDown(id)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.expect(id, "hidden nothing hidden live=text a:passed b:passed", "-", "no card folder=a,b update")

		s.takeDown(id)
		s.hide(s.k, id, false)
		s.expect(id, "rejected red live=text down=侵权 a:passed b:passed", "-", "no card no folder")
		s.putBack(id)
		s.expect(id, "published nothing live=text a:passed b:passed", "-", "card=text folder=a,b update dot")
	},
}
