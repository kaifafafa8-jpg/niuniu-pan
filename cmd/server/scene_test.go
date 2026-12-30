package main

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// scene is where a situation of docs/cases.md is played: a KOL, a reviewer (desk and what is built on it) and three users.
// Everything goes through the API; becomes and fill stand in for the transcoder, cancelDead for the minute's timer.
type scene struct {
	*env
	k kolAccount
	// saver has saved or bought the folders that the case tells him to; fan follows the KOL from the start; guest did nothing.
	saver, fan, guest account
	before            map[string][5]int // see figures; none of it counts in today
}

func newScene(t *testing.T) *scene { return sceneIn(newEnv(t)) }

func sceneIn(e *env) *scene {
	s := &scene{env: e, k: e.newKol(), saver: e.createUser(), fan: e.createUser(), guest: e.createUser()}
	s.follow(s.fan, s.k)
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
// got the folder can look into it); the saver's folder with its videos and "update" for 有更新 ("no folder" when it is not in
// his 网盘), or what 已购买 says of that of a paid post, see bought; "dot" when the KOL has a red dot for the fan. E.g. "card=a
// top folder=v1,v2 update dot". It opens nothing, so looking changes nothing.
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
	shown, grade, kind := words[0] != "no card", s.text(`SELECT grade FROM posts WHERE id = ?`, id), s.kindOf(id)
	if in := s.recommended(id) == id; in != (shown && grade != "3") {
		s.t.Fatalf("post %s of grade %s is on the KOL's page: %v, in 推荐: %v", id, grade, shown, in)
	} else {
		want := http.StatusNotFound
		if shown && kind != post.Plain {
			want = http.StatusOK
		}
		sheet := s.preview(s.guest, id, want)
		if kind == post.Paid && shown && (len(sheet["videos"].([]any)) != 0 || sheet["bought"] != false) {
			s.t.Fatalf("before he has paid: %v", sheet)
		}
	}
	folder := "no folder"
	if kind == post.Paid {
		folder = s.bought(s.saver, id)
	}
	for _, f := range s.list(s.saver.token, "/api/v1/saves?limit=50") {
		if f["folder_id"] != id {
			continue
		}
		titles := []string{}
		preview := s.must(call{method: "GET", path: "/api/v1/folders/" + id, token: s.saver.token}, http.StatusOK)
		for _, v := range preview["videos"].([]any) {
			titles = append(titles, v.(map[string]any)["title"].(string))
		}
		if f["video_count"] != float64(len(titles)) || preview["count"] != f["video_count"] {
			s.t.Fatalf("folder %s has %v videos in the list, %v in the preview: %v", id, f["video_count"], preview["count"], titles)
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

// kindOf reads the table: a KOL who is stopped cannot be asked.
func (s *scene) kindOf(id string) post.Kind {
	s.t.Helper()
	return post.Kind(s.parseUint(s.text(`SELECT kind FROM posts WHERE id = ?`, id)))
}

// bought is what 已购买 says of the folder of a paid post: "bought=3 update", "bought, down" or "not bought".
func (s *scene) bought(u account, id string) string {
	s.t.Helper()
	for _, f := range s.list(u.token, "/api/v1/purchases?limit=50") {
		if f["folder_id"] != id {
			continue
		}
		if f["down"] == true {
			if f["cover_url"] != nil || f["count"] != 0.0 || f["has_update"] != false {
				s.t.Fatalf("taken down, and still tells %v", f)
			}
			return "bought, down"
		}
		if sheet := s.preview(u, id, http.StatusOK); sheet["count"] != f["count"] || sheet["bought"] != true {
			s.t.Fatalf("the list says %v, the sheet %v", f, sheet)
		}
		words := fmt.Sprint("bought=", f["count"])
		if f["has_update"] == true {
			words += " update"
		}
		return words
	}
	return "not bought"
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

// figures are those of the scene's reviewer today, by the kind of the post.
func (s *scene) figures() map[string][5]int {
	s.t.Helper()
	return byKind(s.desk("GET", "/queue", nil, http.StatusOK)["today"])
}

// byKind reads figures: 发帖, 不通过, 顶级, 人上人, NPC of each kind.
func byKind(figures any) map[string][5]int {
	out := map[string][5]int{}
	for kind, numbers := range figures.(map[string]any) {
		var n [5]int
		for i, x := range numbers.([]any) {
			n[i] = int(x.(float64))
		}
		out[kind] = n
	}
	return out
}

// inKinds writes figures: refusals, 顶级, 人上人, NPC of the resource posts, then those of the other kinds, if there are any. What
// is in 发帖 alone, because it waits, follows as +n. E.g. "0 0 1 0 +1 paid 1 0 0 0".
func inKinds(figures map[string][5]int) string {
	var words []string
	for _, kind := range []string{"resource", "plain", "paid"} {
		n := figures[kind]
		if kind != "resource" {
			if n == [5]int{} {
				continue
			}
			words = append(words, kind)
		}
		words = append(words, fmt.Sprint(n[1], n[2], n[3], n[4]))
		if waiting := n[0] - n[1] - n[2] - n[3] - n[4]; waiting != 0 {
			words = append(words, fmt.Sprintf("+%d", waiting))
		}
	}
	return strings.Join(words, " ")
}

// today is what the reviewer of the scene has judged today, see inKinds.
func (s *scene) today() string {
	s.t.Helper()
	n := s.figures()
	for kind, before := range s.before {
		now := n[kind]
		for i := range now {
			now[i] -= before[i]
		}
		n[kind] = now
	}
	return inKinds(n)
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

// What several chapters of the cases do.

// ownBecomes gives the version that the KOL saved last another status, as the transcoder does.
func (s *scene) ownBecomes(id string, status int) {
	s.t.Helper()
	s.exec(`UPDATE versions SET status = ? WHERE id = ?`, status, s.post(s.k, id)["version"])
}

func (s *scene) editText(id, text string) {
	s.t.Helper()
	s.edit(s.k, id, text, media.PostText, keep(0))
}

func (s *scene) dropDraft(id string) {
	s.t.Helper()
	s.kolDo(s.k, "DELETE", "/posts/"+id+"/draft", nil, http.StatusOK)
}

func (s *scene) deleteVideo(video string, want int) {
	s.t.Helper()
	s.kolDo(s.k, "DELETE", "/videos/"+video, nil, want)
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

// kolPlays is the answer to the KOL who plays one of his videos.
func (s *scene) kolPlays(video string) int {
	s.t.Helper()
	return s.raw(call{method: "GET", path: "/api/v1/kol/hls/" + video + ".m3u8", token: s.k.token}).Code
}

// onlyPlays: the KOL can play a refused video, but not give it another title or cover (rule 11).
func (s *scene) onlyPlays(id, video string) {
	s.t.Helper()
	s.is("play", fmt.Sprint(s.kolPlays(video)), "200")
	s.cannot(id, "PATCH", "/videos/"+video, map[string]any{"title": "x"})
	s.cannot(id, "POST", "/videos/"+video+"/cover-upload", nil)
}

// expectPlay is what the saver gets who taps a video; he is a member for as long as he plays.
func (s *scene) expectPlay(video string, want int) {
	s.t.Helper()
	s.setExpiry(s.saver.id, s.now.Add(time.Hour))
	s.must(call{method: "GET", path: "/api/v1/videos/" + video + "/play", token: s.saver.token}, want)
}

// oneMore is another post of the KOL that waits, behind those that wait already.
func (s *scene) oneMore() string {
	s.t.Helper()
	id := s.kolFolder(s.k, "f")
	s.addVideo(s.k, id, "x", post.VideoFresh)
	s.send(s.k, id)
	return id
}

// another is a post that the KOL sends in now: it shows where the one of the case stands in the queue.
func (s *scene) another() string {
	s.t.Helper()
	s.wait()
	id := s.oneMore()
	s.wait()
	return id
}
