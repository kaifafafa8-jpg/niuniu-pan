package main

import (
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// paid is a paid post with these videos, not sent in: it says "text", its folder "title", for 50 yuan.
func (s *scene) paid(videos ...string) (id string, videoIDs []string) {
	s.t.Helper()
	return s.filled(s.paidPost(s.k, "video", "title"), videos...)
}

// album is one with pictures.
func (s *scene) album(pictures ...string) (id string, pictureIDs []string) {
	s.t.Helper()
	return s.filled(s.paidPost(s.k, "picture", "title"), pictures...)
}

func (s *scene) filled(id string, titles ...string) (string, []string) {
	s.t.Helper()
	var videos []string
	for _, title := range titles {
		videos = append(videos, s.addVideo(s.k, id, title, post.VideoFresh))
	}
	return id, videos
}

// sold is one that is online and that the saver has bought, and nothing is new.
func (s *scene) sold(videos ...string) (id string, videoIDs []string) {
	s.t.Helper()
	id, videoIDs = s.paid(videos...)
	s.pass(s.k, id)
	s.buy(s.saver, id)
	s.look(id)
	return id, videoIDs
}

// reprice is the KOL who gives a paid post another price: it holds at once, and for him nothing else changes.
func (s *scene) reprice(id string, price int) {
	s.t.Helper()
	want := s.post(s.k, id)
	want["price"] = price
	got := s.kolDo(s.k, "PATCH", "/posts/"+id, map[string]any{"price": price}, http.StatusOK)
	s.is("at another price", fmt.Sprint(got), fmt.Sprint(want))
}

// header is what a KOL's or a reviewer's page says of the kind of a post: "paid picture ¥50".
func header(p map[string]any) string {
	words := fmt.Sprint(p["kind"])
	if p["media"] != nil {
		words += " " + p["media"].(string)
	}
	if p["price"] != nil {
		words += fmt.Sprint(" ¥", p["price"])
	}
	return words
}

// button is what this user reads above the button of a card: "paid video 3 ¥50", and "owned" when the folder is in his 网盘.
func (s *scene) button(u account, id string) string {
	s.t.Helper()
	for _, p := range s.feed("&kol_id="+s.k.id, s.discoverToken(u)) {
		if p["id"] != id {
			continue
		}
		words := fmt.Sprint(p["kind"])
		if p["media"] != nil {
			words += fmt.Sprint(" ", p["media"], " ", p["count"])
		}
		if p["price"] != nil {
			words += fmt.Sprint(" ¥", p["price"])
		}
		if p["owned"] == true {
			words += " owned"
		}
		return words
	}
	return "no card"
}

// shelf is the order of 付费精品, in the KOL's office and on his page, by the names of the folders.
func (s *scene) shelf() string {
	s.t.Helper()
	kol := ids(items(s.kolDo(s.k, "GET", "/paid", nil, http.StatusOK)), "folder_name")
	users := s.feed("&kind=paid&kol_id="+s.k.id, "")
	s.is("付费精品 on his page", ids(users, "folder_name"), kol)
	return kol
}

func (s *scene) arrange(want int, posts ...string) {
	s.t.Helper()
	s.kolDo(s.k, "PUT", "/paid-order", map[string]any{"post_ids": posts}, want)
}

// front is the cover of a folder as each side sees it; they must agree. "" is the fallback picture.
func (s *scene) front(id string) string {
	s.t.Helper()
	kol, _ := s.post(s.k, id)["cover_url"].(string)
	desk, _ := s.desk("GET", "/posts/"+id, nil, http.StatusOK)["cover_url"].(string)
	s.is("the reviewer's cover", desk, kol)
	for _, list := range []string{"/api/v1/saves", "/api/v1/purchases"} {
		for _, f := range s.list(s.saver.token, list) {
			if f["folder_id"] == id {
				user, _ := f["cover_url"].(string)
				s.is("the user's cover", user, kol)
			}
		}
	}
	if kol == "" {
		return ""
	}
	return objectOf(kol)
}

// cover gives a video this cover, "" for none, as the transcoder names it.
func (s *scene) cover(video, key string) {
	s.t.Helper()
	s.exec(`UPDATE videos SET cover_key = NULLIF(?, '') WHERE id = ?`, key, video)
}

func coverOf(video, key string) string { return "covers/" + video + "/" + key + ".bin" }

// withTranscoder is a scene in which the transcoder is the real one.
func withTranscoder(t *testing.T) (*scene, *workerEnv) {
	we := newWorkerEnv(t)
	return sceneIn(we.env), we
}

// Chapters 14 and 17: the three kinds of posts, folders of pictures, grades, covers and the order of 付费精品.
var casesKinds = map[string]func(s *scene){
	"14.1": func(s *scene) {
		kinds := map[string]string{"resource video": s.kolFolder(s.k, "f"), "plain": s.plainPost(s.k, "text"),
			"paid video ¥50": s.paidPost(s.k, "video", "f"), "paid picture ¥50": s.paidPost(s.k, "picture", "f")}
		s.is("drafts", fmt.Sprint(len(s.list(s.k.token, "/api/v1/kol/posts?list=draft"))), "4")
		for kind, id := range kinds {
			s.is("KOL", header(s.post(s.k, id)), kind)
			for _, change := range []map[string]any{{"kind": "paid", "media": "picture"}, {"kind": "plain"}} {
				s.kolDo(s.k, "PATCH", "/posts/"+id, change, http.StatusBadRequest)
			}
			s.is("KOL", header(s.post(s.k, id)), kind)
			if kind != "plain" {
				s.addVideo(s.k, id, "v", post.VideoFresh)
			}
			s.send(s.k, id)
			s.is("reviewer", header(s.item(id)), kind)
			s.cancel(s.k, id)
			s.kolDo(s.k, "DELETE", "/posts/"+id, nil, http.StatusNoContent)
			s.kolDo(s.k, "GET", "/posts/"+id, nil, http.StatusNotFound)
		}
	},
	"14.2": func(s *scene) {
		id := s.plainPost(s.k, "words")
		s.is("folder", fmt.Sprint(s.post(s.k, id)["folder_name"], s.post(s.k, id)["cover_url"]), "<nil>")
		s.expect(id, "draft draft=words", "-", "no card no folder")
		for path, body := range map[string]any{"/videos": map[string]any{"key": newKey(), "title": "v", "size_bytes": 1}, "/cover-upload": nil} {
			s.cannot(id, "POST", "/posts/"+id+path, body)
		}
		s.cannot(id, "PATCH", "/posts/"+id, map[string]any{"folder_name": "f"})
		s.send(s.k, id)
		s.expect(id, "waiting waiting draft=words", "new words", "no card no folder")
		s.judge(id, 2, nil)
		s.expect(id, "published nothing live=words", "-", "card=words no folder")
		s.is("card", s.button(s.guest, id), "plain")
		s.cannotSave(s.saver, id)
		s.is("today", s.today(), "0 0 0 0 plain 0 0 1 0")
		s.is("kinds", fmt.Sprint(s.kolPage(s.guest, s.k)["kinds"]), "[plain]")

		out := s.kolDo(s.k, "POST", "/posts", map[string]any{"key": newKey(), "kind": "plain", "text": "", "media_type": 1, "media_count": 2}, http.StatusCreated)
		pictures := out["post"].(map[string]any)["id"].(string)
		s.cannotSend(pictures)
		s.fill(pictures)
		s.pass(s.k, pictures)
		s.is("pictures", fmt.Sprint(len(s.kolFeed(s.k)[0]["image_urls"].([]any))), "2")
	},
	"14.3": func(s *scene) {
		s.clock(21, 10)
		id := s.plainPost(s.k, "a")
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.judge(id, 2, nil)
		s.wait()
		later := s.plainPost(s.k, "b")
		s.pass(s.k, later)
		for _, change := range []func(){
			func() { s.editText(id, "new"); s.pass(s.k, id) },
			func() { s.hide(s.k, id, true); s.expectNoCard(id); s.hide(s.k, id, false) },
			func() { s.takeDown(id); s.expectNoCard(id); s.putBack(id) },
			func() { s.takeDown(id); s.pass(s.k, id) },
		} {
			s.wait()
			change()
			s.expect(id, "published nothing live=new", "-", "card=new no folder")
			s.is("published at", s.publishedAt(id), sent)
			s.stand(later, id)
		}
	},
	"14.4": func(s *scene) {
		before, _ := s.paid("x")
		s.pass(s.k, before)
		s.kolPage(s.fan, s.k)
		s.wait()
		id := s.paidPost(s.k, "video", "the title")
		_, videos := s.filled(id, "secret 1", "secret 2", "secret 3")
		for _, v := range videos {
			s.cover(v, "secretcover")
		}
		s.send(s.k, id)
		s.expect(id, "waiting waiting draft=text secret 1:fresh secret 2:fresh secret 3:fresh", "new text secret 1:fresh secret 2:fresh secret 3:fresh",
			"no card not bought")
		it := s.item(id)
		s.is("reviewer", header(it)+" "+it["folder"].(string)+" "+objectOf(it["cover_url"]), "paid video ¥50 the title "+coverOf(videos[0], "secretcover"))
		s.judge(id, 1, nil)
		s.expect(id, "published nothing live=text secret 1:passed secret 2:passed secret 3:passed", "-", "card=text top not bought dot")
		s.is("付费精品", s.shelf(), "the title,title")
		s.is("card", s.button(s.guest, id), "paid video 3 ¥50")
		s.is("today", s.today(), "0 0 0 0 paid 0 1 1 0")
		token := s.discoverToken(s.guest)
		for _, c := range []call{find("/feed", token), find("/feed?kol_id="+s.k.id, token), find("/feed?kind=paid&kol_id="+s.k.id, token), find("/kols/"+s.k.id, token),
			{method: "GET", path: "/api/v1/folders/" + id, token: s.guest.token}, {method: "GET", path: "/api/v1/purchases", token: s.guest.token}} {
			if w := s.raw(c); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "secret") {
				s.t.Fatalf("%s tells somebody who has not paid: %d %s", c.path, w.Code, w.Body)
			}
		}
	},
	"14.5": func(s *scene) {
		for field, prices := range map[string][]any{"price": {0, 10000, -1, nil}, "body": {9.9, "50"}} {
			for _, price := range prices {
				s.kolRefused(s.k, "POST", "/posts", map[string]any{"key": newKey(), "kind": "paid", "media": "video", "price": price, "folder_name": "f",
					"text": "text", "media_type": 0, "media_count": 0}, field)
			}
		}
		s.is("drafts", fmt.Sprint(len(s.list(s.k.token, "/api/v1/kol/posts?list=draft"))), "0")
		id, _ := s.sold("a")
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.send(s.k, id)
		page := s.stamp(id)
		was := fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases"))
		for _, price := range []int{1, 9999} {
			s.reprice(id, price)
			s.is("reviewer", header(s.item(id)), fmt.Sprint("paid video ¥", price))
			s.is("card", s.button(s.guest, id), fmt.Sprint("paid video 1 ¥", price))
			s.is("sheet", fmt.Sprint(s.preview(s.guest, id, http.StatusOK)["price"]), fmt.Sprint(price))
		}
		for _, price := range []any{0, 10000} {
			s.kolRefused(s.k, "PATCH", "/posts/"+id, map[string]any{"price": price}, "price")
		}
		s.is("已购买", fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases")), was)
		s.tryJudge(id, page, 2, nil, http.StatusNoContent)
	},
	"14.6": func(s *scene) {
		id := s.paidPost(s.k, "picture", "title")
		s.kolRefused(s.k, "POST", "/posts/"+id+"/videos", map[string]any{"key": newKey(), "title": "big", "size_bytes": 20<<20 + 1}, "size_bytes")
		var pictures []string
		for n := range 20 {
			picture, _ := s.kolVideo(s.k, id, fmt.Sprint(n), 20<<20)
			pictures = append(pictures, picture)
			s.becomes(picture, post.VideoFresh)
		}
		broken := pictures[19]
		s.becomes(broken, post.VideoFailed)
		s.kolDo(s.k, "POST", "/videos/"+pictures[0]+"/cover-upload", nil, http.StatusConflict)
		s.is("red", strings.Join(strings.Fields(s.kolSees(id))[:3], " "), "draft red draft=text")
		for _, v := range s.list(s.k.token, "/api/v1/kol/posts/"+id+"/videos?limit=50")[:19] {
			if v["status"] != 5.0 || objectOf(v["picture_url"]) != "pictures/"+v["id"].(string)+"/large.bin" || objectOf(v["cover_url"]) != coverOf(v["id"].(string), "small") {
				s.t.Fatalf("the KOL's picture: %v", v)
			}
		}
		s.send(s.k, id)
		seen := s.item(id)["videos"].([]any)
		s.is("the reviewer's pictures", fmt.Sprint(len(seen)), "19")
		for n, v := range seen {
			if v := v.(map[string]any); v["id"] != pictures[n] || objectOf(v["picture_url"]) != "pictures/"+pictures[n]+"/large.bin" {
				s.t.Fatalf("the reviewer's picture %d: %v", n, v)
			}
		}
		s.judge(id, 2, map[string]string{pictures[4]: "模糊"})
		s.is("card", s.button(s.guest, id), "paid picture 18 ¥50")
		s.is("without a payment", s.usersSee(id), "card=text not bought dot")
		s.buy(s.saver, id)
		got := s.openBought(s.saver, id)
		s.is("pictures", ids(got, "id"), strings.Join(slices.Concat(pictures[:4], pictures[5:19]), ","))
		first := map[string]any{"id": pictures[0], "url": got[0]["url"], "width": 1080, "height": 1920}
		s.is("the first", fmt.Sprint(got[0]), fmt.Sprint(first))
		s.is("its address", objectOf(got[0]["url"]), "pictures/"+pictures[0]+"/large.bin")
		s.deleteVideo(broken, http.StatusNoContent)
	},
	"14.7": func(s *scene) {
		id, pictures := s.album("a", "b", "c")
		s.pass(s.k, id)
		s.buy(s.saver, id)
		s.look(id)
		pictures = append(pictures, s.addVideo(s.k, id, "d", post.VideoFresh))
		s.expect(id, "published live=text a:passed b:passed c:passed d:fresh", "-", "card=text bought=3")
		s.send(s.k, id)
		sent := at(s.now)
		s.wait()
		s.judge(id, 2, nil)
		s.expect(id, "published nothing live=text a:passed b:passed c:passed d:passed", "-", "card=text bought=4 update dot")
		s.is("published at", s.publishedAt(id), sent)
		s.look(id)
		s.deleteVideo(pictures[0], http.StatusNoContent)
		s.judgeVideo(pictures[1], "模糊", http.StatusNoContent)
		s.expect(id, "published red nothing live=text b:refused(模糊) c:passed d:passed", "-", "card=text bought=2")
		s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": []string{pictures[3], pictures[1], pictures[2]}}, http.StatusNoContent)
		s.is("in the new order", ids(s.openBought(s.saver, id), "id"), pictures[3]+","+pictures[2])
		s.expect(id, "", "-", "card=text bought=2")
	},
	"14.8": func(s *scene) {
		for _, kind := range []string{"resource", "plain", "paid"} {
			s := newScene(s.t)
			var posts []string
			for range 3 {
				s.wait()
				id := ""
				switch kind {
				case "resource":
					id = s.kolFolder(s.k, "f")
				case "plain":
					id = s.plainPost(s.k, "text")
				case "paid":
					id = s.paidPost(s.k, "video", "f")
				}
				if kind != "plain" {
					s.addVideo(s.k, id, "v", post.VideoFresh)
				}
				posts = append(posts, id)
				s.send(s.k, id)
			}
			for n, card := range []string{"card=text top", "card=text", "card=text"} {
				s.judge(posts[n], n+1, nil)
				s.is("the KOL's grade", fmt.Sprint(s.post(s.k, posts[n])["grade"]), fmt.Sprint(n+1))
				if got := s.usersSee(posts[n]); !strings.HasPrefix(got, card+" no") { // which has looked into 推荐 as well
					s.t.Fatalf("%s with the grade %d: %s, want %s", kind, n+1, got, card)
				}
			}
			s.is("推荐", s.recommended(posts...), posts[0]+","+posts[1])
			s.is("today", s.today(), strings.TrimPrefix(map[string]string{"resource": "", "plain": "0 0 0 0 plain ", "paid": "0 0 0 0 paid "}[kind]+"0 1 1 1", " "))
		}
	},
	"14.9": func(s *scene) {
		judge := func(who staffAccount, id string, grade int) {
			s.staffDo("review", who, "PUT", "/queue/"+id, map[string]any{"stamp": s.item(id)["stamp"], "grade": grade, "reason": "画质差"}, http.StatusNoContent)
		}
		he, colleague := s.anyReviewer(), s.newStaff("review")
		for _, grade := range []int{1, 2, 3, 0} {
			judge(he, s.oneMore(), grade)
		}
		paid, _ := s.paid("v")
		s.send(s.k, paid)
		judge(he, paid, 1)
		for n := range 10 {
			judge(colleague, s.oneMore(), n%4)
		}
		s.is("today", s.today(), "1 1 1 1 paid 0 1 0 0")
		s.is("among all", fmt.Sprint(s.figures()["resource"][0], s.figures()["plain"][0], s.figures()["paid"][0]), "4 0 1")

		s.editText(paid, "new")
		s.send(s.k, paid)
		judge(he, paid, 0)
		s.is("judged again", s.today(), "1 1 1 1 paid 1 1 0 0")
		s.undo(paid, http.StatusNoContent)
		s.is("taken back", s.today(), "1 1 1 1 paid 0 1 0 0")
	},
	"14.10": func(s *scene) {
		s.now = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
		old, _ := s.published(s.k, "v")
		s.clock(21, 10)
		first, _ := s.published(s.k, "v")
		second, _ := s.published(s.k, "v")
		s.regrade(first, 1, http.StatusNoContent)
		s.judge(s.oneMore(), 0, nil)
		s.oneMore()
		s.addVideo(s.k, old, "new", post.VideoFresh)
		s.send(s.k, old)
		s.draft("draft")
		day := func(want string) {
			s.t.Helper()
			for _, id := range []string{first, second, old} {
				day := s.desk("GET", "/posts/"+id, nil, http.StatusOK)["day"].(map[string]any)
				s.is("the day of "+id, fmt.Sprint(day["date"], " ", inKinds(byKind(day["n"]))), "2026-12-21 "+want)
			}
		}
		day("1 1 1 0 +2")
		s.regrade(first, 3, http.StatusNoContent)
		s.takeDown(second)
		day("2 0 0 1 +2")
	},

	"17.1": func(s *scene) {
		s, we := withTranscoder(s.t)
		mp4, _ := samples(s.t)
		id := s.kolFolder(s.k, "f")
		j := we.videoJob(s.k, id, mp4)
		s.is("cover", fmt.Sprint(s.kolCover(s.k, id, j.id)), "<nil>")
		j.start()
		cover := s.kolCover(s.k, id, j.id)
		if w, h := imageSize(s.t, s.picture(cover)); w != 960 || h != 540 {
			s.t.Fatalf("a cover of %dx%d", w, h)
		}
		s.send(s.k, id)
		s.is("the reviewer's", fmt.Sprint(s.item(id)["videos"].([]any)[0].(map[string]any)["cover_url"]), cover.(string))
		s.judge(id, 2, nil)
		s.save(s.saver, id)
		s.is("the user's", fmt.Sprint(s.open(s.saver, id)[0]["cover_url"]), cover.(string))
	},
	"17.2": func(s *scene) {
		s, we := withTranscoder(s.t)
		mp4, png := samples(s.t)
		id := s.kolFolder(s.k, "f")
		early, late := we.videoJob(s.k, id, mp4), we.videoJob(s.k, id, mp4)
		we.mustUpload(s.coverToken(s.k, early.id), png)
		given := s.kolCover(s.k, id, early.id)
		early.start()
		late.start()
		s.is("given before", fmt.Sprint(s.kolCover(s.k, id, early.id)), given.(string))
		s.send(s.k, id)
		page := s.stamp(id)
		taken := s.kolCover(s.k, id, late.id)
		we.mustUpload(s.coverToken(s.k, late.id), png)
		if now := s.kolCover(s.k, id, late.id); now == nil || now == taken || now != s.item(id)["videos"].([]any)[1].(map[string]any)["cover_url"] {
			s.t.Fatalf("given after: %v, taken by itself %v", now, taken)
		}
		s.tryJudge(id, page, 2, nil, http.StatusNoContent)
		s.save(s.saver, id)
		s.look(id)
		before := s.usersSee(id)
		we.mustUpload(s.coverToken(s.k, late.id), png)
		s.is("the user's", fmt.Sprint(s.open(s.saver, id)[1]["cover_url"]), s.kolCover(s.k, id, late.id).(string))
		s.is("users", s.usersSee(id), before)

		s.judgeVideo(late.id, "模糊", http.StatusNoContent)
		s.kolDo(s.k, "POST", "/videos/"+late.id+"/cover-upload", nil, http.StatusConflict)
		_, pictures := s.album("p")
		s.kolDo(s.k, "POST", "/videos/"+pictures[0]+"/cover-upload", nil, http.StatusConflict)
	},
	"17.3": func(s *scene) {
		s, we := withTranscoder(s.t)
		mp4, _ := samples(s.t)
		ffmpeg, err := exec.LookPath("ffmpeg")
		if err != nil {
			s.t.Fatal(err)
		}
		replaceTool(s.t, "ffmpeg", `case "$*" in *libwebp*) exit 1; esac; exec `+ffmpeg+` "$@"`) // it finds no picture
		id := s.kolFolder(s.k, "f")
		j := we.videoJob(s.k, id, mp4)
		j.start()
		j.files-- // no cover
		j.expectDone()
		s.is("cover", fmt.Sprint(s.kolCover(s.k, id, j.id)), "<nil>")
		s.pass(s.k, id)
		s.save(s.saver, id)
		s.is("the user's", fmt.Sprint(s.open(s.saver, id)[0]["cover_url"]), "<nil>")
		s.is("the folder's", s.front(id), "")
	},
	"17.4": func(s *scene) {
		for _, filled := range []func() (string, []string){
			func() (string, []string) { return s.filled(s.kolFolder(s.k, "f"), "a", "b") }, func() (string, []string) { return s.paid("a", "b") },
		} {
			id, v := filled()
			s.is("none", s.front(id), "")
			s.cover(v[1], "b")
			s.is("the first has none", s.front(id), "")
			s.cover(v[0], "a")
			s.is("before it is online", s.front(id), coverOf(v[0], "a"))
			s.send(s.k, id)
			s.judge(id, 2, map[string]string{v[0]: "模糊"})
			if s.post(s.k, id)["kind"] == "paid" {
				s.buy(s.saver, id)
			} else {
				s.save(s.saver, id)
			}
			s.is("the first that has passed", s.front(id), coverOf(v[1], "b"))
			s.judgeVideo(v[0], nil, http.StatusNoContent)
			s.is("and back", s.front(id), coverOf(v[0], "a"))
			s.cover(v[0], "")
			s.is("the first has none, the second has", s.front(id), "")
			for _, video := range v {
				s.deleteVideo(video, http.StatusNoContent)
			}
			s.is("empty", s.front(id), "")
		}
		id, pictures := s.album("a", "b")
		s.pass(s.k, id)
		s.buy(s.saver, id)
		s.is("of pictures", s.front(id), coverOf(pictures[0], "small"))
	},
	"17.5": func(s *scene) {
		give := func(id, key string) { // as the transcoder does with what this token brings
			s.t.Helper()
			s.kolDo(s.k, "POST", "/posts/"+id+"/cover-upload", nil, http.StatusOK)
			s.exec(`UPDATE posts SET front_key = ? WHERE id = ?`, key, id)
		}
		free, _ := s.watched("a", "b")
		paid, _ := s.sold("a", "b")
		for _, id := range []string{free, paid} {
			v := s.list(s.k.token, "/api/v1/kol/posts/"+id+"/videos")
			s.cover(v[0]["id"].(string), "a")
			s.editText(id, "new")
			s.send(s.k, id)
			page, before := s.stamp(id), s.usersSee(id)
			for _, key := range []string{"one", "two"} {
				give(id, key)
				s.is("at once", s.front(id), "fronts/"+id+"/"+key+".bin")
				s.is("users", s.usersSee(id), before)
			}
			s.tryJudge(id, page, 2, nil, http.StatusNoContent)
			s.deleteVideo(v[0]["id"].(string), http.StatusNoContent)
			s.is("whatever is first", s.front(id), "fronts/"+id+"/two.bin")
		}
		plain := s.plainPost(s.k, "words")
		s.cannot(plain, "POST", "/posts/"+plain+"/cover-upload", nil)
	},
	"17.6": func(s *scene) {
		free, _ := s.watched("a", "b", "c")
		paid, _ := s.sold("a", "b", "c")
		for _, id := range []string{free, paid} {
			var v []string
			for _, video := range s.list(s.k.token, "/api/v1/kol/posts/"+id+"/videos") {
				v = append(v, video["id"].(string))
				s.cover(video["id"].(string), "c")
			}
			s.is("first", s.front(id), coverOf(v[0], "c"))
			s.deleteVideo(v[0], http.StatusNoContent)
			s.is("deleted", s.front(id), coverOf(v[1], "c"))
			s.judgeVideo(v[1], "模糊", http.StatusNoContent)
			s.is("refused", s.front(id), coverOf(v[2], "c"))
			s.judgeVideo(v[1], nil, http.StatusNoContent)
			s.look(id)
			s.kolDo(s.k, "PUT", "/posts/"+id+"/video-order", map[string]any{"video_ids": []string{v[2], v[1]}}, http.StatusNoContent)
			s.is("another order", s.front(id), coverOf(v[2], "c"))
			if got := s.usersSee(id); strings.Contains(got, "update") || strings.Contains(got, "dot") {
				s.t.Fatalf("users are told: %s", got)
			}
		}
	},
	"17.7": func(s *scene) {
		p := s.onShelf("a", "b", "c")
		s.is("the new ones on top", s.shelf(), "c,b,a")
		s.arrange(http.StatusNoContent, p["a"], p["c"], p["b"])
		s.is("his order", s.shelf(), "a,c,b")
		p["d"] = s.onShelf("d")["d"]
		s.is("one more", s.shelf(), "d,a,c,b")
		s.pin(s.k, p["b"], true)
		s.is("with a pin", s.shelf(), "d,a,c,b")
		s.is("orders", s.orders(), "d,c,b,a | d,c,b,a | b,d,c,a")
	},
	"17.8": func(s *scene) {
		p := s.onShelf("a", "b")
		hidden := s.onShelf("hidden")["hidden"]
		s.hide(s.k, hidden, true)
		stale := func(what string, posts ...string) {
			s.t.Helper()
			before := s.shelf()
			s.arrange(http.StatusConflict, posts...)
			s.is(what, s.shelf(), before)
		}
		p["c"] = s.onShelf("c")["c"]
		stale("one more is online", p["a"], p["b"])
		s.hide(s.k, p["c"], true)
		stale("one is hidden", p["a"], p["c"], p["b"])
		s.hide(s.k, p["c"], false)
		stale("one is back", p["a"], p["b"])
		s.takeDown(p["c"])
		stale("one is taken down", p["a"], p["c"], p["b"])
		s.arrange(http.StatusNoContent, p["a"], p["b"])
		s.is("as he sees it now", s.shelf(), "a,b")
	},
	"17.9": func(s *scene) {
		p := s.onShelf("a", "b", "c")
		id := p["b"]
		s.arrange(http.StatusNoContent, p["a"], id, p["c"])
		for what, step := range map[string]struct {
			away, back func()
		}{
			"edited":    {nil, func() { s.editText(id, "new"); s.pass(s.k, id) }},
			"one more":  {nil, func() { s.addVideo(s.k, id, "w", post.VideoFresh); s.pass(s.k, id) }},
			"regraded":  {nil, func() { s.regrade(id, 1, http.StatusNoContent); s.regrade(id, 3, http.StatusNoContent) }},
			"hidden":    {func() { s.hide(s.k, id, true) }, func() { s.hide(s.k, id, false) }},
			"down":      {func() { s.takeDown(id) }, func() { s.putBack(id) }},
			"down, new": {func() { s.takeDown(id) }, func() { s.pass(s.k, id) }},
		} {
			s.wait()
			if step.away != nil {
				step.away()
				s.is(what, s.shelf(), "a,c")
			}
			step.back()
			s.is(what+" and back", s.shelf(), "a,b,c")
		}
	},
}

// expectNoCard: users do not see the post in discover.
func (s *scene) expectNoCard(id string) {
	s.t.Helper()
	s.is("card", s.button(s.guest, id), "no card")
}

// onShelf are paid posts of these names that go online one after the other.
func (s *scene) onShelf(names ...string) map[string]string {
	s.t.Helper()
	posts := map[string]string{}
	for _, name := range names {
		s.wait()
		id := s.paidPost(s.k, "video", name)
		s.addVideo(s.k, id, "v", post.VideoFresh)
		s.pass(s.k, id)
		posts[name] = id
	}
	return posts
}
