package main

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// scene is where a situation of docs/cases.md is played: a KOL, a reviewer (desk and what is built on it) and three users.
// Everything goes through the API; becomes and fill stand in for the transcoder, cancelDead for the minute's timer.
type scene struct {
	*env
	k kolAccount
	// saver has saved the folders that the case tells him to save; fan follows the KOL from the start; guest did nothing.
	saver, fan, guest account
	before            [4]int // the figures of today when the scene began: all tests share them
}

func newScene(t *testing.T) *scene {
	e := newEnv(t)
	s := &scene{env: e, k: e.newKol(), saver: e.createUser(), fan: e.createUser(), guest: e.createUser()}
	s.follow(s.fan, s.k)
	s.before = s.figures()
	return s
}

// wait lets a minute pass, without the timer. What is told by its time, like 有更新, needs it between two steps.
func (s *scene) wait() { s.now = s.now.Add(time.Minute) }

// is compares what somebody sees with what the case expects.
func (s *scene) is(who, got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Fatalf("%s:\n got  %s\n want %s", who, got, want)
	}
}

// expect is what the three columns of a case say, in the words of kolSees, deskSees and usersSee. "" is a column that the
// case leaves out.
func (s *scene) expect(id, kol, desk, users string) {
	s.t.Helper()
	if kol != "" {
		s.is("KOL", s.kolSees(id), kol)
	}
	if desk != "" {
		s.is("reviewer", s.deskSees(id), desk)
	}
	if users != "" {
		s.is("users", s.usersSee(id), users)
	}
}

var statusWords = map[any]string{1.0: "uploading", 2.0: "processing", 3.0: "passed", 4.0: "failed", 5.0: "fresh", 6.0: "refused"}

// inWords adds the videos of a post, each as "title:status", with its reason in brackets and a * when it is new to the desk.
func inWords(words []string, videos []any) string {
	for _, it := range videos {
		v := it.(map[string]any)
		word := v["title"].(string) + ":" + statusWords[v["status"]]
		if v["reason"] != nil {
			word += "(" + v["reason"].(string) + ")"
		}
		if v["change"] == "new" {
			word += "*"
		}
		words = append(words, word)
	}
	return strings.Join(words, " ")
}

// kolSees is the post as its KOL sees it: the list it is in and whether that list has a red dot, "waiting" between 提交审核
// and the verdict, what is true of uploading, own_failed, processing, nothing, hidden and pinned, the texts of both versions, the
// reasons, and the videos. E.g. "published red waiting live=a draft=b reason=画质差 v1:passed v2:refused(模糊)".
func (s *scene) kolSees(id string) string {
	s.t.Helper()
	p := s.post(s.k, id)
	words := []string{p["list"].(string)}
	counts := s.kolDo(s.k, "GET", "/posts/counts", nil, http.StatusOK)
	for _, list := range slices.Sorted(maps.Keys(counts)) {
		in := s.list(s.k.token, "/api/v1/kol/posts?limit=50&list="+list)
		if int(counts[list].(map[string]any)["count"].(float64)) != len(in) {
			s.t.Fatalf("%s has %d posts, counts say %v", list, len(in), counts[list])
		}
		if has := slices.ContainsFunc(in, func(it map[string]any) bool { return it["id"] == id }); has != (list == p["list"]) {
			s.t.Fatalf("post %s says it is in %v; in %s: %v", id, p["list"], list, has)
		}
	}
	if counts[p["list"].(string)].(map[string]any)["red"] == true {
		words = append(words, "red")
	}
	if p["sent_at"] != nil {
		words = append(words, "waiting")
	}
	for _, flag := range []string{"uploading", "own_failed", "processing", "nothing", "hidden", "pinned"} {
		if p[flag] == true {
			words = append(words, flag)
		}
	}
	for _, version := range []string{"live", "draft"} {
		if v, ok := p[version].(map[string]any); ok {
			words = append(words, version+"="+v["text"].(string))
		}
	}
	if p["reason"] != nil {
		words = append(words, "reason="+p["reason"].(string))
	}
	if p["down_reason"] != nil {
		words = append(words, "down="+p["down_reason"].(string))
	}
	videos := s.kolDo(s.k, "GET", "/posts/"+id+"/videos?limit=50", nil, http.StatusOK)["items"].([]any)
	numbers := map[string]int{}
	for _, v := range videos {
		numbers[statusWords[v.(map[string]any)["status"]]]++
	}
	for word, n := range p["videos"].(map[string]any) {
		if word == "live" { // as the page calls those that have passed
			word = "passed"
		}
		if numbers[word] != int(n.(float64)) {
			s.t.Fatalf("post %s counts %v, its videos are %v", id, p["videos"], videos)
		}
	}
	return inWords(words, videos)
}

// queue is the order of the KOL's posts in the queue.
func (s *scene) queue() string {
	s.t.Helper()
	mine := []string{}
	for _, it := range items(s.desk("GET", "/queue", nil, http.StatusOK)) {
		if id := it["id"].(string); s.text(`SELECT kol_id FROM posts WHERE id = ?`, id) == s.k.id {
			mine = append(mine, id)
		}
	}
	return strings.Join(mine, ",")
}

// deskSees is the post as it stands in the queue, "-" when it does not: its label, the text, the text before if it has
// changed, how the last verdict turned it down, pictures and videos that are gone, and the videos. E.g.
// "change b was=a rejected=画质差 gone=v0 v1:passed v2:fresh*".
func (s *scene) deskSees(id string) string {
	s.t.Helper()
	if !slices.Contains(strings.Split(s.queue(), ","), id) {
		s.desk("GET", "/queue/"+id, nil, http.StatusNotFound)
		return "-"
	}
	it := s.item(id)
	words := []string{it["label"].(string), it["text"].(string)}
	if it["text_before"] != nil {
		words = append(words, "was="+it["text_before"].(string))
	}
	if r, ok := it["rejected"].(map[string]any); ok {
		word := "rejected"
		if r["reason"] != nil {
			word += "=" + r["reason"].(string)
		}
		words = append(words, word)
	}
	if it["down_reason"] != nil {
		words = append(words, "down="+it["down_reason"].(string))
	}
	if n := it["pictures_gone"].(float64); n > 0 {
		words = append(words, fmt.Sprintf("pictures_gone=%v", n))
	}
	for _, title := range it["videos_gone"].([]any) {
		words = append(words, "gone="+title.(string))
	}
	return inWords(words, it["videos"].([]any))
}

// usersSee is what the three users have of the post: the card in discover, with its badge ("no card": and nobody who has not
// saved the folder can look into it); the saver's folder with its videos and "update" for 有更新 ("no folder" when it is not in
// his 网盘); "dot" when the KOL has a red dot for the fan. E.g. "card=a top folder=v1,v2 update dot". It opens nothing, so
// looking changes nothing.
func (s *scene) usersSee(id string) string {
	s.t.Helper()
	words := []string{"no card"}
	for _, p := range s.kolFeed(s.k) {
		if p["id"] == id {
			words = []string{"card=" + p["text"].(string)}
			if p["badge"] != nil {
				words = append(words, p["badge"].(string))
			}
		}
	}
	if shown := words[0] != "no card"; shown != (s.recommended(id) == id) {
		s.t.Fatalf("post %s is on the KOL's page: %v, but not so in 推荐", id, shown)
	} else {
		want := http.StatusNotFound
		if shown {
			want = http.StatusOK
		}
		s.must(call{method: "GET", path: "/api/v1/folders/" + id, token: s.guest.token}, want)
	}
	folder := "no folder"
	for _, f := range s.list(s.saver.token, "/api/v1/saves?limit=50") {
		if f["folder_id"] != id {
			continue
		}
		titles := []string{}
		preview := s.must(call{method: "GET", path: "/api/v1/folders/" + id, token: s.saver.token}, http.StatusOK)
		for _, v := range preview["videos"].([]any) {
			titles = append(titles, v.(map[string]any)["title"].(string))
		}
		if f["video_count"] != float64(len(titles)) || preview["video_count"] != f["video_count"] {
			s.t.Fatalf("folder %s has %v videos in the list, %v in the preview: %v", id, f["video_count"], preview["video_count"], titles)
		}
		folder = "folder=" + strings.Join(titles, ",")
		if f["has_update"] == true {
			folder += " update"
		}
	}
	words = append(words, folder)
	if s.dot(s.fan) {
		words = append(words, "dot")
	}
	return strings.Join(words, " ")
}

// dot is whether the KOL has a red dot for somebody who follows him.
func (s *scene) dot(u account) bool {
	s.t.Helper()
	for _, k := range items(s.must(call{host: findHost, method: "GET", path: "/api/v1/follows", token: s.discoverToken(u)}, http.StatusOK)) {
		if k["id"] == s.k.id {
			return k["has_new"].(bool)
		}
	}
	s.t.Fatalf("%s does not follow the KOL", u.id)
	return false
}

// publishedAt is the publish time that users and the KOL see, "" before there is one.
func (s *scene) publishedAt(id string) string {
	s.t.Helper()
	kol, _ := s.post(s.k, id)["published_at"].(string)
	for _, p := range s.kolFeed(s.k) {
		if p["id"] == id && p["published_at"] != kol {
			s.t.Fatalf("users see %v, the KOL %v", p["published_at"], kol)
		}
	}
	return kol
}

func (s *scene) figures() (n [4]int) {
	s.t.Helper()
	for grade, count := range s.desk("GET", "/queue", nil, http.StatusOK)["today"].([]any) {
		n[grade] = int(count.(float64))
	}
	return n
}

// today is what the scene has added to the figures of today: refusals, 顶级, 人上人, NPC.
func (s *scene) today() string {
	s.t.Helper()
	n := s.figures()
	for i := range n {
		n[i] -= s.before[i]
	}
	return fmt.Sprintf("%d %d %d %d", n[0], n[1], n[2], n[3])
}

// records are the verdicts on the KOL's posts in 已审记录, the oldest first: "judge=3", "judge=0(画质差)", "down(侵权)", "back",
// "grade=1", "refuse v1(模糊)", "allow v1"; one that was taken back ends with "~".
func (s *scene) records() string {
	s.t.Helper()
	var out []string
	for _, v := range s.list(s.anyReviewer().token, "/api/v1/review/verdicts?limit=50&q="+s.k.account) {
		reason := ""
		if v["reason"] != nil {
			reason = "(" + v["reason"].(string) + ")"
		}
		word := ""
		switch v["action"] {
		case 1.0:
			word = fmt.Sprint("judge=", v["grade"], reason)
		case 2.0:
			word = "down" + reason
		case 3.0:
			word = "back"
		case 4.0:
			word = fmt.Sprint("grade=", v["grade"])
		case 5.0:
			word = "allow " + v["video"].(string)
			if reason != "" {
				word = "refuse " + v["video"].(string) + reason
			}
		}
		if v["undone"] != nil {
			word += "~"
		}
		out = append(out, word)
	}
	slices.Reverse(out)
	return strings.Join(out, ", ")
}

// canUndo is what 已审记录 says of taking the last refusal of a post back: "yes", what is in the way, or "" when the last
// verdict was no refusal.
func (s *scene) canUndo(id string) string {
	s.t.Helper()
	if r := s.refusal(id); r != nil {
		return r["undo"].(string)
	}
	return ""
}
