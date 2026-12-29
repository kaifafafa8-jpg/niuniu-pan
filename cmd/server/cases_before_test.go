package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/transcode"
)

// start is a post with the video v, for the rows that say 都一样 of several kinds of posts. The words are what kolSees,
// deskSees and usersSee say of its kind.
type start struct {
	*scene
	id, v           string
	home, waiting   string // the list it is in, before 提交审核 and while it waits
	live, kolRest   string // what the KOL sees in front of the text he saved last, and after it
	label, deskRest string // and the reviewer
	users           string
}

func newPost(s *scene) start {
	id := s.kolFolder(s.k, "f")
	return start{scene: s, id: id, v: s.addVideo(s.k, id, "v", post.VideoFresh),
		home: "draft", waiting: "waiting", kolRest: "v:fresh", label: "new", deskRest: "v:fresh", users: "no card no folder"}
}

func refusedPost(s *scene) start {
	p := newPost(s)
	s.send(s.k, p.id)
	s.judge(p.id, 0, nil)
	s.wait()
	p.home, p.kolRest, p.label, p.deskRest = "rejected red", "reason=画质差 v:fresh", "again", "rejected=画质差 v:fresh"
	return p
}

func onlinePost(s *scene) start {
	p := newPost(s)
	s.pass(s.k, p.id)
	s.save(s.saver, p.id)
	s.kolPage(s.fan, s.k)
	s.wait()
	p.home, p.waiting, p.live, p.kolRest, p.label, p.deskRest = "published", "published", "live=text", "v:passed", "change", "v:passed"
	p.users = "card=text folder=v"
	return p
}

func downPost(s *scene) start {
	p := onlinePost(s)
	s.takeDown(p.id)
	p.home, p.waiting, p.kolRest, p.deskRest = "rejected red", "waiting red", "down=侵权 v:passed", "down=侵权 v:passed"
	p.users = "no card no folder"
	return p
}

var newAndOnline = []func(*scene) start{newPost, onlinePost}

// each plays a case once for each kind of post.
func each(kinds []func(*scene) start, play func(p start)) func(s *scene) {
	return func(s *scene) {
		for _, kind := range kinds {
			play(kind(newScene(s.t)))
		}
	}
}

// sees is expect for every kind of post: state is what kolSees says in front of the texts, text what the KOL saved last,
// kol and desk are the videos that each sees beside v; desk is "-" when the post is not in the queue. Users see what they saw.
func (p start) sees(state, text, kol, desk string) {
	p.t.Helper()
	list, draft := p.home, "draft="+text
	if strings.Contains(state, "waiting") {
		list = p.waiting
	}
	if text == "text" && p.live != "" {
		draft = ""
	}
	if desk != "-" {
		if p.label != "new" {
			desk = strings.ReplaceAll(desk, "fresh", "fresh*")
			if text != "text" {
				text += " was=text"
			}
		}
		desk = oneLine(p.label, text, p.deskRest, desk)
	}
	p.expect(p.id, oneLine(list, state, p.live, draft, p.kolRest, kol), desk, p.users)
}

func oneLine(words ...string) string {
	return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
}

// later lets time pass together with what runs on its own: the transcoder fails what has not arrived within a day, and
// submissions that nobody can judge are cancelled.
func (s *scene) later(d time.Duration) {
	s.t.Helper()
	s.now = s.now.Add(d)
	w := &transcode.Worker{DB: testDB, Dir: s.t.TempDir(), Now: func() time.Time { return s.now }}
	if err := w.Init(); err != nil {
		s.t.Fatal(err)
	}
	w.ExpireUploads(context.Background())
	s.cancelDead()
}

// ownBecomes gives the version that the KOL saved last another status, as the transcoder does.
func (s *scene) ownBecomes(id string, status int) {
	s.t.Helper()
	s.exec(`UPDATE versions SET status = ? WHERE id = ?`, status, s.post(s.k, id)["version"])
}

// cannot is a click of the KOL that is refused: nobody sees a change.
func (s *scene) cannot(id, method, path string, body any) {
	s.t.Helper()
	kol, desk, users := s.kolSees(id), s.deskSees(id), s.usersSee(id)
	s.is(method+" "+path, errCode(s.kolDo(s.k, method, path, body, http.StatusConflict)), "INVALID_STATE")
	s.expect(id, kol, desk, users)
}

func (s *scene) cannotSend(id string) {
	s.t.Helper()
	s.cannot(id, "PUT", "/posts/"+id+"/sent", map[string]any{"sent": true, "from": s.post(s.k, id)["version"]})
}

// cannotEdit is 保存 in a page that shows the version from.
func (s *scene) cannotEdit(id string, from any) {
	s.t.Helper()
	s.cannot(id, "PUT", "/posts/"+id, map[string]any{"from": from, "text": "typed", "media_type": media.PostText, "keep": []any{}})
}

func (s *scene) editText(id, text string) {
	s.t.Helper()
	s.edit(s.k, id, text, media.PostText, keep(0))
}

func (s *scene) removeVideo(video string) {
	s.t.Helper()
	s.kolDo(s.k, "DELETE", "/videos/"+video, nil, http.StatusNoContent)
}

// kolPlays is the answer to the KOL who plays one of his videos.
func (s *scene) kolPlays(video string) int {
	s.t.Helper()
	return s.raw(call{method: "GET", path: "/api/v1/kol/hls/" + video + ".m3u8", token: s.k.token}).Code
}

// rearrange changes what no reviewer has to see: the folder is called "g", the video "renamed" and has a cover, and the
// videos are in this order.
func (s *scene) rearrange(id, video string, order ...string) {
	s.t.Helper()
	s.kolDo(s.k, "PATCH", "/posts/"+id, map[string]any{"folder_name": "g"}, http.StatusOK)
	s.kolDo(s.k, "PATCH", "/videos/"+video, map[string]any{"title": "renamed"}, http.StatusOK)
	s.kolDo(s.k, "POST", "/videos/"+video+"/cover-upload", nil, http.StatusOK)
	s.exec(`UPDATE videos SET cover_key = 'cover' WHERE id = ?`, video)
	s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": order}, http.StatusNoContent)
}

// covers are the titles of the videos that have a cover, as somebody sees them.
func covers(videos any) string {
	titles := []string{}
	for _, it := range videos.([]any) {
		if v := it.(map[string]any); v["cover_url"] != nil {
			titles = append(titles, v["title"].(string))
		}
	}
	return strings.Join(titles, ",")
}

// another is a post that the KOL sends in now: it shows where the one of the case stands in the queue.
func (s *scene) another() string {
	s.t.Helper()
	s.wait()
	id := s.kolFolder(s.k, "another")
	s.addVideo(s.k, id, "v", post.VideoFresh)
	s.send(s.k, id)
	s.wait()
	return id
}

// Chapters 1 and 2: until there is a verdict.
var casesBeforeVerdict = map[string]func(s *scene){
	"1.1": func(s *scene) {
		id := s.kolFolder(s.k, "f")
		s.expect(id, "draft nothing draft=text", "-", "no card no folder")
		s.cannotSend(id)
		s.addVideo(s.k, id, "v", post.VideoFailed)
		s.expect(id, "draft red nothing draft=text v:failed", "-", "no card no folder")
		s.cannotSend(id)
	},
	"1.2": each(newAndOnline, func(p start) {
		for _, mediaType := range []int{media.PostImages, media.PostVideo} {
			brokenOff := func() {
				p.edit(p.k, p.id, "b", mediaType, keep(1))
				p.later(23 * time.Hour)
				p.sees("uploading", "b", "", "-")
				p.cannotSend(p.id)
			}
			canSend := func() {
				p.sees("", "b", "", "-")
				p.send(p.k, p.id)
				p.sees("waiting", "b", "", "")
				p.cancel(p.k, p.id)
			}
			brokenOff()
			p.fill(p.id) // it goes on
			canSend()
			brokenOff()
			p.editText(p.id, "b") // without the file
			canSend()
			brokenOff()
			p.edit(p.k, p.id, "b", mediaType, keep(1)) // another file
			p.fill(p.id)
			canSend()
		}
	}),
	"1.3": each(newAndOnline, func(p start) {
		for _, own := range []struct {
			mediaType, count, bad int
			keep                  []any
		}{{media.PostImages, 9, 4, []any{0, 1, 2, 3, nil, 5, 6, 7, 8}}, {media.PostVideo, 1, 0, []any{nil}}} {
			chooseAgain := func() {
				p.sees("red own_failed", "b", "", "-")
				p.cannotSend(p.id)
				if _, uploads := p.edit(p.k, p.id, "b", own.mediaType, own.keep); len(uploads) != 1 {
					p.t.Fatalf("%d files to upload again", len(uploads))
				}
				p.sees("uploading", "b", "", "-")
			}
			p.edit(p.k, p.id, "b", own.mediaType, keep(own.count))
			p.fill(p.id)
			p.exec(`UPDATE versions SET media = JSON_SET(media, ?, NULL) WHERE id = ?`, fmt.Sprintf("$[%d]", own.bad), p.post(p.k, p.id)["version"])
			p.ownBecomes(p.id, post.Failed)
			chooseAgain()
			p.later(24 * time.Hour)
			chooseAgain()
			p.fill(p.id)
			p.sees("", "b", "", "-")
		}
		p.send(p.k, p.id)
		p.sees("waiting", "b", "", "")
	}),
	"1.4": each(append(newAndOnline, downPost), func(p start) {
		p.editText(p.id, "b")
		w := p.addVideo(p.k, p.id, "w", post.VideoUploading)
		p.later(23 * time.Hour)
		p.sees("uploading", "b", "w:uploading", "-")
		p.cannotSend(p.id)
		p.becomes(w, post.VideoProcessing)
		x := p.addVideo(p.k, p.id, "x", post.VideoUploading)
		p.cannotSend(p.id)
		p.removeVideo(x)
		p.send(p.k, p.id)
		p.sees("waiting processing", "b", "w:processing", "-")
	}),
	"1.5": each(newAndOnline, func(p start) {
		p.editText(p.id, "b")
		w := p.addVideo(p.k, p.id, "w", post.VideoUploading)
		x := p.addVideo(p.k, p.id, "x", post.VideoProcessing)
		p.sees("uploading processing", "b", "w:uploading x:processing", "-")
		p.later(24 * time.Hour)
		p.becomes(x, post.VideoFailed)
		p.sees("red", "b", "w:failed x:failed", "-")
		p.send(p.k, p.id)
		p.sees("red waiting", "b", "w:failed x:failed", "")
		p.cancel(p.k, p.id)
		p.removeVideo(w)
		p.sees("red", "b", "x:failed", "-")
		p.removeVideo(x)
		p.sees("", "b", "", "-")
	}),
	"1.6": func(s *scene) {
		id := s.kolFolder(s.k, "f")
		v, w := s.addVideo(s.k, id, "v", post.VideoFresh), s.addVideo(s.k, id, "w", post.VideoProcessing)
		s.is("play", fmt.Sprint(s.kolPlays(v), s.kolPlays(w)), "200 404")
		s.later(30 * 24 * time.Hour)
		s.expect(id, "draft processing draft=text v:fresh w:processing", "-", "no card no folder")
		s.send(s.k, id)
		s.expect(id, "waiting waiting processing draft=text v:fresh w:processing", "-", "no card no folder")
	},
	"1.7": func(s *scene) {
		p, _ := s.kolPost(s.k, "f", "a", media.PostImages, 3)
		id := p["id"].(string)
		s.fill(id)
		v, w := s.addVideo(s.k, id, "v", post.VideoFresh), s.addVideo(s.k, id, "w", post.VideoFresh)
		replaceOne := func() {
			if _, uploads := s.edit(s.k, id, "b", media.PostImages, []any{0, 1, nil}); len(uploads) != 1 {
				s.t.Fatalf("%d files to upload", len(uploads))
			}
			s.expect(id, "draft uploading draft=b v:fresh w:fresh", "-", "no card no folder")
			s.cannotSend(id)
		}
		replaceOne()
		// The new picture has not arrived yet: it cannot stay.
		st, out := s.tryEdit(s.k, id, s.post(s.k, id)["version"].(string), "c", media.PostImages, []any{0, 1, 2})
		expectErr(s.t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		replaceOne()
		s.fill(id)
		s.expect(id, "draft draft=b v:fresh w:fresh", "-", "no card no folder")
		s.edit(s.k, id, "c", media.PostVideo, keep(1))
		s.expect(id, "draft uploading draft=c v:fresh w:fresh", "-", "no card no folder")
		s.fill(id)
		s.editText(id, "d")
		s.expect(id, "draft draft=d v:fresh w:fresh", "-", "no card no folder")
		s.rearrange(id, v, w, v)
		s.expect(id, "draft draft=d w:fresh renamed:fresh", "-", "no card no folder")
		s.is("folder", s.post(s.k, id)["folder_name"].(string), "g")
		s.is("covers", covers(s.kolDo(s.k, "GET", "/posts/"+id+"/videos", nil, http.StatusOK)["items"]), "renamed")
	},
	"1.8": func(s *scene) {
		id := s.kolFolder(s.k, "f")
		statuses := []int{post.VideoUploading, post.VideoProcessing, post.VideoFresh, post.VideoFailed}
		for _, status := range statuses {
			s.removeVideo(s.addVideo(s.k, id, "v", status))
			s.expect(id, "draft nothing draft=text", "-", "no card no folder")
		}
		videos := []string{}
		for _, status := range statuses {
			videos = append(videos, s.addVideo(s.k, id, "v", status))
		}
		s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
		s.kolDo(s.k, "GET", "/posts/"+id, nil, http.StatusNotFound)
		s.kolDo(s.k, "GET", "/posts/"+id+"/videos", nil, http.StatusNotFound)
		for _, v := range videos {
			s.kolDo(s.k, "DELETE", "/videos/"+v, nil, http.StatusNotFound)
		}
		s.is("drafts", fmt.Sprint(s.kolDo(s.k, "GET", "/posts/counts", nil, http.StatusOK)["draft"]), "map[count:0 red:false]")
	},
	"1.9": each(newAndOnline, func(p start) {
		opened := p.post(p.k, p.id)["version"]
		p.editText(p.id, "b")
		p.cannotEdit(p.id, opened)
		p.sees("", "b", "", "-")
		p.editText(p.id, "c")
		p.sees("", "c", "", "-")
	}),
	"1.10": each(newAndOnline, func(p start) {
		opened := p.post(p.k, p.id)["version"]
		p.editText(p.id, "b")
		p.cannot(p.id, "PUT", "/posts/"+p.id+"/sent", map[string]any{"sent": true, "from": opened})
		p.sees("", "b", "", "-")
		opened = p.post(p.k, p.id)["version"]
		p.send(p.k, p.id)
		p.cannotEdit(p.id, opened)
		p.sees("waiting", "b", "", "")
		p.cancel(p.k, p.id)
		p.editText(p.id, "c")
		p.sees("", "c", "", "-")
	}),

	"2.1": each(newAndOnline, func(p start) {
		w := p.addVideo(p.k, p.id, "w", post.VideoProcessing)
		p.edit(p.k, p.id, "b", media.PostVideo, keep(1))
		p.ownBecomes(p.id, post.Processing)
		p.send(p.k, p.id)
		p.sees("waiting processing", "b", "w:processing", "-")
		p.cancel(p.k, p.id)
		p.sees("processing", "b", "w:processing", "-")
		p.send(p.k, p.id)
		other := p.another()
		p.later(30 * 24 * time.Hour) // the transcoder stands still
		p.sees("waiting processing", "b", "w:processing", "-")
		p.becomes(w, post.VideoFresh)
		p.sees("waiting processing", "b", "w:fresh", "-")
		p.is("queue", p.queue(), other)
		p.fill(p.id)
		p.sees("waiting", "b", "w:fresh", "w:fresh")
		p.is("queue", p.queue(), p.id+","+other)
	}),
	"2.2": each(newAndOnline, func(p start) {
		p.editText(p.id, "b")
		other := p.another()
		p.send(p.k, p.id)
		p.later(30 * 24 * time.Hour)
		p.sees("waiting", "b", "", "")
		p.is("queue", p.queue(), other+","+p.id)
	}),
	"2.3": func(s *scene) {
		id := s.kolFolder(s.k, "f")
		a := s.addVideo(s.k, id, "a", post.VideoProcessing)
		s.send(s.k, id)
		s.becomes(a, post.VideoFailed)
		s.expect(id, "waiting red waiting nothing draft=text a:failed", "-", "no card no folder")
		s.later(time.Minute)
		s.expect(id, "draft red nothing draft=text a:failed", "-", "no card no folder")
		s.cannotSend(id)

		// Refused before, and 3 videos.
		s.removeVideo(a)
		b := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		s.judge(id, 0, nil)
		s.removeVideo(b)
		three := []string{}
		for _, title := range []string{"c", "d", "e"} {
			three = append(three, s.addVideo(s.k, id, title, post.VideoProcessing))
		}
		s.send(s.k, id)
		s.becomes(three[0], post.VideoFailed)
		s.becomes(three[1], post.VideoFailed)
		s.later(time.Minute)
		s.expect(id, "waiting red waiting processing draft=text reason=画质差 c:failed d:failed e:processing", "-", "no card no folder")
		s.becomes(three[2], post.VideoFailed)
		s.expect(id, "waiting red waiting nothing draft=text reason=画质差 c:failed d:failed e:failed", "-", "no card no folder")
		s.later(time.Minute)
		s.expect(id, "rejected red nothing draft=text reason=画质差 c:failed d:failed e:failed", "-", "no card no folder")
		s.cannotSend(id)
		s.addVideo(s.k, id, "g", post.VideoFresh)
		s.send(s.k, id)
		s.expect(id, "waiting red waiting draft=text reason=画质差 c:failed d:failed e:failed g:fresh",
			"again text rejected=画质差 gone=b g:fresh*", "no card no folder")
	},
	"2.4": func(s *scene) {
		id := s.kolFolder(s.k, "f")
		s.addVideo(s.k, id, "a", post.VideoFresh)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		c := s.addVideo(s.k, id, "c", post.VideoProcessing)
		s.send(s.k, id)
		s.becomes(c, post.VideoFailed)
		s.later(time.Minute)
		s.expect(id, "waiting red waiting draft=text a:fresh b:fresh c:failed", "new text a:fresh b:fresh", "no card no folder")
		s.tryJudge(id, s.item(id)["stamp"].(string), 3, map[string]string{c: "模糊"}, http.StatusConflict)
		s.removeVideo(c)
		s.expect(id, "waiting waiting draft=text a:fresh b:fresh", "new text a:fresh b:fresh", "no card no folder")
	},
	// Only a film can fail so late: 提交审核 is refused until all pictures are there (1.2).
	"2.5": each(newAndOnline, func(p start) {
		w := p.addVideo(p.k, p.id, "w", post.VideoProcessing)
		p.edit(p.k, p.id, "b", media.PostVideo, keep(1))
		p.ownBecomes(p.id, post.Processing)
		p.send(p.k, p.id)
		p.ownBecomes(p.id, post.Failed)
		p.later(time.Minute)
		p.sees("red waiting own_failed processing", "b", "w:processing", "-")
		p.becomes(w, post.VideoFresh)
		p.sees("red waiting own_failed", "b", "w:fresh", "-")
		p.later(time.Minute)
		p.sees("red own_failed", "b", "w:fresh", "-")
		p.edit(p.k, p.id, "b", media.PostVideo, keep(1))
		p.fill(p.id)
		p.send(p.k, p.id)
		p.sees("waiting", "b", "w:fresh", "w:fresh")
	}),
	"2.6": each([]func(*scene) start{newPost, refusedPost, onlinePost}, func(p start) {
		p.editText(p.id, "b")
		w := p.addVideo(p.k, p.id, "w", post.VideoProcessing)
		p.send(p.k, p.id)
		p.sees("waiting processing", "b", "w:processing", "-")
		p.cancel(p.k, p.id)
		p.sees("processing", "b", "w:processing", "-")
		p.send(p.k, p.id)
		p.becomes(w, post.VideoFresh)
		other := p.another()
		p.sees("waiting", "b", "w:fresh", "w:fresh")
		p.is("queue", p.queue(), p.id+","+other)
		p.cancel(p.k, p.id)
		p.sees("", "b", "w:fresh", "-")
		p.is("queue", p.queue(), other)
		p.editText(p.id, "c")
		p.removeVideo(w)
		p.addVideo(p.k, p.id, "x", post.VideoFresh)
		p.send(p.k, p.id)
		sent := at(p.now)
		p.sees("waiting", "c", "x:fresh", "x:fresh")
		p.is("queue", p.queue(), other+","+p.id)
		p.wait()
		p.judge(p.id, 3, nil)
		p.is("published", p.publishedAt(p.id), sent)
	}),
	"2.7": each(newAndOnline, func(p start) {
		p.editText(p.id, "b")
		w := p.addVideo(p.k, p.id, "w", post.VideoProcessing)
		p.send(p.k, p.id)
		p.cannot(p.id, "DELETE", "/videos/"+w, nil)
		p.becomes(w, post.VideoFresh)
		stamp := p.item(p.id)["stamp"].(string)
		p.cannotEdit(p.id, p.post(p.k, p.id)["version"])
		p.cannot(p.id, "DELETE", "/posts/"+p.id+"/draft", nil)
		p.cannot(p.id, "POST", "/posts/"+p.id+"/videos", map[string]any{"key": newKey(), "title": "x", "size_bytes": 1})
		p.cannot(p.id, "DELETE", "/videos/"+w, nil)
		p.cannot(p.id, "DELETE", "/posts/"+p.id, nil)
		p.sees("waiting", "b", "w:fresh", "w:fresh")
		p.is("stamp", p.item(p.id)["stamp"].(string), stamp)
		p.cancel(p.k, p.id)
		p.editText(p.id, "c")
		p.removeVideo(w)
		p.addVideo(p.k, p.id, "x", post.VideoFresh)
		p.sees("", "c", "x:fresh", "-")
		if p.live == "" {
			p.kolDo(p.k, "DELETE", "/posts/"+p.id, nil, http.StatusNoContent)
			return
		}
		p.kolDo(p.k, "DELETE", "/posts/"+p.id+"/draft", nil, http.StatusOK)
		p.send(p.k, p.id)
		p.sees("waiting", "text", "x:fresh", "x:fresh")
	}),
	"2.8": each(newAndOnline, func(p start) {
		p.editText(p.id, "b")
		w, x := p.addVideo(p.k, p.id, "w", post.VideoFresh), p.addVideo(p.k, p.id, "x", post.VideoFailed)
		p.send(p.k, p.id)
		other := p.another()
		stamp := p.item(p.id)["stamp"].(string)
		p.rearrange(p.id, p.v, w, x, p.v)
		p.removeVideo(x)
		p.pin(p.k, p.id, true)
		if p.live == "" {
			p.cannot(p.id, "PUT", "/posts/"+p.id+"/hidden", map[string]any{"hidden": true})
			p.expect(p.id, "waiting waiting pinned draft=b w:fresh renamed:fresh", "new b w:fresh renamed:fresh", "no card no folder")
		} else {
			kol, desk := " live=text draft=b w:fresh renamed:passed", "change b was=text w:fresh* renamed:passed"
			p.expect(p.id, "published waiting pinned"+kol, desk, "card=text folder=renamed")
			card, saved := p.kolFeed(p.k)[0], p.list(p.saver.token, "/api/v1/saves")[0]
			p.is("pinned", fmt.Sprint(card["pinned"]), "true")
			p.is("folder", card["folder_name"].(string)+","+saved["name"].(string), "g,g")
			p.is("covers", covers(p.must(call{method: "GET", path: "/api/v1/folders/" + p.id, token: p.saver.token}, http.StatusOK)["videos"]), "renamed")
			p.hide(p.k, p.id, true)
			p.expect(p.id, "hidden waiting hidden pinned"+kol, desk, "no card folder=renamed")
			p.hide(p.k, p.id, false)
			p.expect(p.id, "published waiting pinned"+kol, desk, "card=text folder=renamed")
		}
		p.is("folder", p.item(p.id)["folder"].(string), "g")
		p.is("covers", covers(p.item(p.id)["videos"]), "renamed")
		p.is("queue", p.queue(), p.id+","+other)
		p.tryJudge(p.id, stamp, 3, nil, http.StatusNoContent)
	}),
	"2.9": func(s *scene) {
		id, videos := s.published(s.k, "a", "b", "c")
		s.judgeVideo(videos[2], "模糊", http.StatusNoContent)
		s.save(s.saver, id)
		s.kolPage(s.fan, s.k)
		s.wait()
		s.addVideo(s.k, id, "d", post.VideoFresh)
		s.send(s.k, id)
		other := s.another()
		s.expect(id, "published red waiting live=text a:passed b:passed c:refused(模糊) d:fresh",
			"change text a:passed b:passed c:refused(模糊) d:fresh*", "card=text folder=a,b")
		for _, step := range []struct{ video, kol, desk, users string }{
			{videos[2], "published waiting live=text a:passed b:passed d:fresh", "change text gone=c a:passed b:passed d:fresh*", "card=text folder=a,b"},
			{videos[0], "published waiting live=text b:passed d:fresh", "change text gone=a gone=c b:passed d:fresh*", "card=text folder=b"},
		} {
			opened := s.item(id)["stamp"].(string)
			s.removeVideo(step.video)
			s.tryJudge(id, opened, 3, nil, http.StatusConflict)
			s.expect(id, step.kol, step.desk, step.users)
			s.is("queue", s.queue(), id+","+other)
		}
		s.judge(id, 3, nil)
		s.expect(id, "published nothing live=text b:passed d:passed", "-", "card=text folder=b,d update dot")
	},
	"2.10": func(s *scene) {
		twice := func(path string, body map[string]any, made string) string {
			var got [2]string
			for i := range got {
				got[i] = s.kolDo(s.k, "POST", path, body, http.StatusCreated)[made].(map[string]any)["id"].(string)
			}
			s.is(made, got[1], got[0])
			return got[0]
		}
		id := twice("/posts", map[string]any{"key": newKey(), "folder_name": "f", "text": "text", "media_type": 0, "media_count": 0}, "post")
		s.is("drafts", ids(s.list(s.k.token, "/api/v1/kol/posts?list=draft"), "id"), id)
		v := twice("/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": "v", "size_bytes": 1}, "video")
		s.expect(id, "draft uploading nothing draft=text v:uploading", "-", "no card no folder")
		s.becomes(v, post.VideoFresh)
		s.send(s.k, id)
		sent := at(s.now)
		other := s.another()
		s.is("sent", s.send(s.k, id)["sent_at"].(string), sent)
		s.expect(id, "waiting waiting draft=text v:fresh", "new text v:fresh", "no card no folder")
		s.is("queue", s.queue(), id+","+other)
		s.cancel(s.k, id)
		s.cancel(s.k, id)
		s.expect(id, "draft draft=text v:fresh", "-", "no card no folder")

		s.send(s.k, id)
		s.judge(id, 0, nil)
		s.is("list", s.cancel(s.k, id)["list"].(string), "rejected")
		s.expect(id, "rejected red draft=text reason=画质差 v:fresh", "-", "no card no folder")
		s.send(s.k, id)
		sent = at(s.now)
		s.wait()
		s.judge(id, 3, nil)
		s.is("list", s.cancel(s.k, id)["list"].(string), "published")
		s.expect(id, "published nothing live=text v:passed", "-", "card=text no folder dot")
		s.is("published", s.publishedAt(id), sent)
	},
}
