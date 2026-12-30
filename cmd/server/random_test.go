package main

import (
	"cmp"
	"database/sql"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// TestRule_RandomWrites plays every write of the contract's "所有的写" in an order drawn by chance, the same in every run, and
// keeps what must come of it in a model. The model is the contract once more, in its words and not in those of internal/post:
// after each step the tables must be what it says, and so must what users, the desk and the KOL are shown.

// modelRow is a row of posts with its versions and videos. The version 0 is none, a zero time is NULL.
type modelRow struct {
	Kind               post.Kind
	Price              int
	Name               string
	Live, Draft        modelVersion
	SentAt             time.Time
	Reason, DownReason string
	Hidden             bool
	Grade              int
	PublishedAt        time.Time
	PinnedAt, Shelf    int64
	Videos             []modelVideo // in the KOL's order
}

type modelVersion struct {
	ID         uint64
	Status     int
	Text, Film string // the name of the film's file, "" when there is none or it has not arrived
}

type modelVideo struct {
	ID                 uint64
	Status             int
	Key, Title, Reason string
	ReadyAt            time.Time
}

type modelPost struct {
	modelRow
	id      string
	before  uint64        // the version that the KOL had before him the last time but one
	desk    [2]string     // the stamp of what a reviewer has before him, and what it stands for
	verdict *modelVerdict // the latest one from the desk
	older   string        // the id of the one before
	saved   bool          // by the fan, or bought
	seen    time.Time     // the newest video he has seen in the folder
}

type modelVerdict struct {
	id     string
	grade  int
	undone bool
	sentAt time.Time
	about  string
	marked map[uint64]int // the status before of the videos that it refused on their own; not those judged on their own since
}

type modelKol struct {
	kolAccount
	stopped, hidePosts bool
	posts              []*modelPost
	seen               time.Time // the newest video the fan has seen on his page
}

func (p *modelRow) w() *modelVersion {
	if p.Draft.ID != 0 {
		return &p.Draft
	}
	return &p.Live
}

func (p *modelRow) has(statuses ...int) bool {
	return slices.ContainsFunc(p.Videos, func(v modelVideo) bool { return slices.Contains(statuses, v.Status) })
}

func (p *modelRow) waits() bool      { return !p.SentAt.IsZero() }
func (p *modelRow) wasOnline() bool  { return p.Live.ID != 0 }
func (p *modelRow) online() bool     { return p.wasOnline() && p.DownReason == "" }
func (p *modelRow) uploading() bool  { return p.w().Status == 1 || p.has(1) }
func (p *modelRow) processing() bool { return p.w().Status == 2 || p.has(2) }
func (p *modelRow) ownFailed() bool  { return p.w().Status == 3 }

func (p *modelRow) nothing() bool {
	return p.Draft.ID == 0 && !p.has(2, 5) && p.DownReason == "" || !p.wasOnline() && p.Kind != post.Plain && !p.has(2, 3, 5)
}

func (p *modelRow) canSend() bool {
	return !p.waits() && !p.uploading() && !p.ownFailed() && !p.nothing()
}

func (p *modelRow) dead() bool {
	return p.waits() && !p.processing() && (p.ownFailed() || p.nothing())
}

func (p *modelRow) canJudge(k *modelKol) bool {
	return p.waits() && !k.stopped && !p.processing() && !p.ownFailed() && !p.nothing()
}

func (p *modelRow) shown(k *modelKol) bool { return p.online() && !p.Hidden && !k.hidePosts }

func (p *modelRow) list() string {
	switch {
	case p.online() && !p.Hidden:
		return "published"
	case p.online():
		return "hidden"
	case p.waits():
		return "waiting"
	case p.Reason != "" || p.DownReason != "":
		return "rejected"
	}
	return "draft"
}

// stamp is what the server's one stands for.
func (p *modelRow) stamp(sentAt time.Time) string {
	var videos []uint64
	for _, v := range p.Videos {
		if v.Status != 4 {
			videos = append(videos, v.ID)
		}
	}
	slices.Sort(videos)
	return fmt.Sprint(sentAt, p.Live.ID, p.Draft.ID, p.DownReason, videos)
}

// shelf are the posts that 付费精品 lists, in its order.
func (k *modelKol) shelf() []*modelPost {
	paid := slices.DeleteFunc(slices.Clone(k.posts), func(p *modelPost) bool { return p.Kind != post.Paid || !p.shown(k) })
	slices.SortFunc(paid, func(a, b *modelPost) int { return cmp.Compare(b.Shelf, a.Shelf) })
	return paid
}

// watchable are the videos that users can see, and the newest time of them.
func (p *modelRow) watchable() (titles []string, newest time.Time) {
	for _, v := range p.Videos {
		if v.Status == 3 && p.online() {
			titles = append(titles, v.Title)
			newest = later(newest, v.ReadyAt)
		}
	}
	return titles, newest
}

func (k *modelKol) newest() (newest time.Time) {
	for _, p := range k.posts {
		if _, at := p.watchable(); p.shown(k) {
			newest = later(newest, at)
		}
	}
	return newest
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// settle is what every write ends with but the transcoder's, which never give it anything to do.
func (p *modelRow) settle(now time.Time) {
	if !p.online() {
		return
	}
	for i := range p.Videos {
		if v := &p.Videos[i]; v.Status == 3 && v.ReadyAt.IsZero() {
			v.ReadyAt = now
		}
	}
	if p.Draft.ID == 0 && !p.has(1, 2, 4, 5) {
		p.Reason = ""
	}
}

// game is two KOLs with two posts each, a reviewer, an admin, and a fan who follows both and saves what he likes.
type game struct {
	*env
	*rand.Rand
	kols  []*modelKol
	boss  staffAccount
	fan   account
	token string // the fan's, in discover
	last  map[string]modelRow
	steps []string
	idle  bool // nothing came of this step
}

func (g *game) fail(format string, args ...any) {
	g.t.Helper()
	g.t.Fatalf(strings.Join(g.steps[max(0, len(g.steps)-40):], "\n")+"\n"+format, args...)
}

func (g *game) is(what string, got, want any) {
	g.t.Helper()
	if got, want := fmt.Sprintf("%+v", got), fmt.Sprintf("%+v", want); got != want {
		g.fail("%s:\n got  %s\n want %s", what, got, want)
	}
}

// attempt is a call that must do when the rules allow it, and else answer with refusal.
func (g *game) attempt(allowed bool, refusal int, c call) (map[string]any, bool) {
	g.t.Helper()
	if !allowed && g.IntN(6) > 0 { // most of them are left out, or no post would get far
		g.idle = true
		return nil, false
	}
	st, out := g.do(c)
	g.steps[len(g.steps)-1] += fmt.Sprintf(" %v = %d", c.body, st)
	if allowed != (st < 300) || !allowed && st != refusal {
		g.fail("%s %s = %d %v; allowed: %v", c.method, c.path, st, out, allowed)
	}
	return out, allowed
}

func (g *game) kolTries(allowed bool, k *modelKol, method, path string, body map[string]any) (map[string]any, bool) {
	g.t.Helper()
	return g.attempt(allowed, http.StatusConflict, call{method: method, path: "/api/v1/kol" + path, token: k.token, body: body})
}

func (g *game) deskTries(allowed bool, method, path string, body map[string]any) bool {
	g.t.Helper()
	_, ok := g.attempt(allowed, http.StatusConflict, call{method: method, path: "/api/v1/review" + path, token: g.anyReviewer().token, body: body})
	return ok
}

// video is any one of the post, nil if it has none.
func (g *game) video(p *modelPost) *modelVideo {
	if len(p.Videos) == 0 {
		g.idle = true
		return nil
	}
	return &p.Videos[g.IntN(len(p.Videos))]
}

// from is the version that the KOL's page begins with, now and then one that is no longer the last.
func (g *game) from(p *modelPost) uint64 {
	if p.before != 0 && g.IntN(8) == 0 {
		return p.before
	}
	return p.w().ID
}

// randomWrites do what the table says to the post or the KOL, and to the model. often is how likely one is against the others.
var randomWrites = []struct {
	name  string
	often int
	do    func(g *game, k *modelKol, p *modelPost)
}{
	{"K2 save", 8, func(g *game, k *modelKol, p *modelPost) {
		last, from := *p.w(), g.from(p)
		draft := modelVersion{Status: 4, Text: fmt.Sprint("text ", g.IntN(100))}
		body := map[string]any{"from": fmt.Sprint(from), "text": draft.Text, "media_type": 0, "keep": []any{}}
		if g.IntN(3) == 0 {
			draft.Status = 1
			body["media_type"], body["keep"] = 2, []any{nil}
		} else if last.Film != "" {
			draft.Film = last.Film
			body["media_type"], body["keep"] = 2, []any{0}
		}
		if out, ok := g.kolTries(!p.waits() && from == last.ID, k, "PUT", "/posts/"+p.id, body); ok {
			draft.ID = g.parseUint(out["post"].(map[string]any)["version"].(string))
			p.Draft, p.before = draft, last.ID
		}
	}},
	{"K3 drop the draft", 6, func(g *game, k *modelKol, p *modelPost) {
		if _, ok := g.kolTries(!p.waits() && p.wasOnline() && p.Draft.ID != 0, k, "DELETE", "/posts/"+p.id+"/draft", nil); ok {
			p.Draft, p.before = modelVersion{}, p.Draft.ID
		}
	}},
	{"K4 send", 30, func(g *game, k *modelKol, p *modelPost) {
		from := g.from(p)
		_, ok := g.kolTries(p.waits() || from == p.w().ID && p.canSend(), k, "PUT", "/posts/"+p.id+"/sent", map[string]any{"sent": true, "from": fmt.Sprint(from)})
		if ok && !p.waits() {
			p.SentAt = g.now
		}
	}},
	{"K5 cancel", 4, func(g *game, k *modelKol, p *modelPost) {
		g.kolTries(true, k, "PUT", "/posts/"+p.id+"/sent", map[string]any{"sent": false})
		p.SentAt = time.Time{}
	}},
	{"K6 delete, K1 make another", 1, func(g *game, k *modelKol, p *modelPost) {
		if _, ok := g.kolTries(!p.waits() && !p.wasOnline(), k, "DELETE", "/posts/"+p.id, nil); ok {
			k.posts[slices.Index(k.posts, p)] = g.newPost(k)
		}
	}},
	{"K7 hide or show", 5, func(g *game, k *modelKol, p *modelPost) {
		hidden := !p.Hidden
		if _, ok := g.kolTries(p.wasOnline(), k, "PUT", "/posts/"+p.id+"/hidden", map[string]any{"hidden": hidden}); ok {
			p.Hidden = hidden
		}
	}},
	{"K8 pin", 3, func(g *game, k *modelKol, p *modelPost) {
		pinned := g.IntN(2) == 0
		g.kolTries(true, k, "PUT", "/posts/"+p.id+"/pinned", map[string]any{"pinned": pinned})
		if !pinned {
			p.PinnedAt = 0
		} else if p.PinnedAt == 0 {
			p.PinnedAt = g.now.UnixMicro()
		}
	}},
	{"K9 rename", 2, func(g *game, k *modelKol, p *modelPost) {
		name := fmt.Sprint("folder ", g.IntN(100))
		if _, ok := g.kolTries(p.Kind != post.Plain, k, "PATCH", "/posts/"+p.id, map[string]any{"folder_name": name}); ok {
			p.Name = name
		}
	}},
	{"K13 price", 2, func(g *game, k *modelKol, p *modelPost) {
		price := 1 + g.IntN(9999)
		if _, ok := g.kolTries(p.Kind == post.Paid, k, "PATCH", "/posts/"+p.id, map[string]any{"price": price}); ok {
			p.Price = price
		}
	}},
	{"K14 the order of 付费精品", 10, func(g *game, k *modelKol, p *modelPost) {
		order, places := k.shelf(), []int64{}
		if len(order) < 2 && g.IntN(10) > 0 {
			g.idle = true
			return
		}
		for _, p := range order {
			places = append(places, p.Shelf)
		}
		g.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		ids := []string{}
		for _, p := range order {
			ids = append(ids, p.id)
		}
		if g.IntN(4) == 0 {
			ids = append(ids, p.id) // twice, or not one of them
		}
		if _, ok := g.kolTries(len(ids) == len(order), k, "PUT", "/paid-order", map[string]any{"post_ids": ids}); ok {
			for i, p := range order {
				p.Shelf = places[i]
			}
		}
	}},
	{"K10 add a video", 16, func(g *game, k *modelKol, p *modelPost) {
		key := newKey()
		v, again := modelVideo{Status: 1, Key: key, Title: key[:6]}, len(p.Videos) == 4
		if again {
			v = *g.video(p)
		}
		out, ok := g.kolTries(again || !p.waits() && p.Kind != post.Plain, k, "POST", "/posts/"+p.id+"/videos", map[string]any{"key": v.Key, "title": v.Title, "size_bytes": 1})
		if ok && again {
			g.is("the same request again", out["video"].(map[string]any)["id"], v.ID)
		} else if ok {
			v.ID = g.parseUint(out["video"].(map[string]any)["id"].(string))
			p.Videos = append(p.Videos, v)
		}
	}},
	{"K11 delete a video", 8, func(g *game, k *modelKol, p *modelPost) {
		v := g.video(p)
		if v == nil {
			return
		}
		if _, ok := g.kolTries(!p.waits() || v.Status != 2 && v.Status != 5, k, "DELETE", fmt.Sprint("/videos/", v.ID), nil); ok {
			id := v.ID
			p.Videos = slices.DeleteFunc(p.Videos, func(v modelVideo) bool { return v.ID == id })
		}
	}},
	{"K12 rename a video", 2, func(g *game, k *modelKol, p *modelPost) {
		v := g.video(p)
		if v == nil {
			return
		}
		title := newKey()[:6]
		if _, ok := g.kolTries(v.Status != 6, k, "PATCH", fmt.Sprint("/videos/", v.ID), map[string]any{"title": title}); ok {
			v.Title = title
		}
	}},
	{"K12 order the videos", 2, func(g *game, k *modelKol, p *modelPost) {
		order, ids := slices.Clone(p.Videos), []string{}
		g.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for _, v := range order {
			ids = append(ids, fmt.Sprint(v.ID))
		}
		if g.IntN(2) == 0 {
			ids = append(ids, "1")
		}
		if _, ok := g.kolTries(len(ids) == len(order), k, "PUT", "/posts/"+p.id+"/video-order", map[string]any{"video_ids": ids}); ok {
			p.Videos = order
		}
	}},
	{"R1 judge", 40, func(g *game, k *modelKol, p *modelPost) {
		if p.canJudge(k) && g.IntN(6) > 0 { // else he judges what he opened some steps ago
			p.desk = [2]string{g.item(p.id)["stamp"].(string), p.stamp(p.SentAt)}
		}
		grade, marks, allowed, left := g.IntN(4), map[string]string{}, true, false
		for _, v := range p.Videos {
			can := v.Status == 3 || v.Status == 5
			switch {
			case can && g.IntN(4) == 0 || !can && g.IntN(20) == 0:
				marks[fmt.Sprint(v.ID)] = "模糊"
				allowed = allowed && can
			case can:
				left = true
			}
		}
		allowed = allowed && p.canJudge(k) && p.desk[1] == p.stamp(p.SentAt) && (grade == 0 || p.wasOnline() || left || p.Kind == post.Plain)
		if !g.deskTries(allowed, "PUT", "/queue/"+p.id, map[string]any{"stamp": p.desk[0], "grade": grade, "reason": "画质差", "videos": marks}) {
			return
		}
		if p.verdict != nil {
			p.older = p.verdict.id
		}
		p.verdict = &modelVerdict{grade: grade, sentAt: p.SentAt, about: p.stamp(p.SentAt), marked: map[uint64]int{},
			id: g.text(`SELECT MAX(id) FROM verdicts WHERE post_id = ? AND action = 1`, p.id)}
		newVideos := false
		for i := range p.Videos {
			v := &p.Videos[i]
			if marks[fmt.Sprint(v.ID)] != "" {
				p.verdict.marked[v.ID] = v.Status
				v.Status, v.Reason = 6, "模糊"
			} else if v.Status == 5 && grade > 0 {
				v.Status, newVideos = 3, true
			}
		}
		if grade == 0 {
			p.Reason = "画质差"
		} else {
			if p.Kind == post.Paid && !p.wasOnline() {
				p.Shelf = g.now.UnixMicro()
			}
			if p.Draft.ID != 0 {
				p.Live, p.Draft, p.before = p.Draft, modelVersion{}, p.Live.ID
			}
			if p.PublishedAt.IsZero() || newVideos {
				p.PublishedAt = p.SentAt
			}
			p.Reason, p.DownReason, p.Grade = "", "", grade
		}
		p.SentAt = time.Time{}
	}},
	{"R2 grade", 3, func(g *game, k *modelKol, p *modelPost) {
		grade := 1 + g.IntN(3)
		if g.deskTries(p.wasOnline() && p.Grade != grade, "PUT", "/posts/"+p.id+"/grade", map[string]any{"grade": grade}) {
			p.Grade = grade
		}
	}},
	{"R3 take down", 6, func(g *game, k *modelKol, p *modelPost) {
		if g.deskTries(p.online(), "PUT", "/posts/"+p.id+"/down", map[string]any{"reason": "侵权"}) {
			p.DownReason = "侵权"
		}
	}},
	{"R4 put back", 8, func(g *game, k *modelKol, p *modelPost) {
		if g.deskTries(p.DownReason != "", "PUT", "/posts/"+p.id+"/down", map[string]any{"reason": nil}) {
			p.DownReason = ""
		}
	}},
	{"R5 judge a video", 12, func(g *game, k *modelKol, p *modelPost) {
		v := g.video(p)
		if v == nil {
			return
		}
		from, to, why := 6, 3, any(nil)
		if g.IntN(2) == 0 {
			from, to, why = 3, 6, "抖动"
		}
		if !g.deskTries(v.Status == from, "PUT", fmt.Sprint("/videos/", v.ID, "/verdict"), map[string]any{"reason": why}) {
			return
		}
		v.Status = to
		v.Reason, _ = why.(string)
		if p.verdict != nil {
			delete(p.verdict.marked, v.ID)
		}
	}},
	{"R6 undo a refusal", 20, func(g *game, k *modelKol, p *modelPost) {
		last := p.verdict
		if last == nil {
			g.idle = true
			return
		}
		id := last.id
		if p.older != "" && g.IntN(6) == 0 {
			id = p.older
		}
		if !g.deskTries(id == last.id && last.grade == 0 && !last.undone && !p.waits() && p.stamp(last.sentAt) == last.about, "POST", "/verdicts/"+id+"/undo", nil) {
			return
		}
		for i := range p.Videos {
			if status, ok := last.marked[p.Videos[i].ID]; ok {
				p.Videos[i].Status, p.Videos[i].Reason = status, ""
			}
		}
		p.SentAt, last.undone = last.sentAt, true
	}},
	{"V1 cancel what is dead", 4, func(g *game, k *modelKol, p *modelPost) {
		g.cancelDead()
		for _, k := range g.kols {
			for _, p := range k.posts {
				if p.dead() {
					p.SentAt = time.Time{}
				}
			}
		}
	}},
	{"A1 stop or restore", 4, func(g *game, k *modelKol, p *modelPost) {
		if !k.stopped && g.IntN(4) > 0 { // while he is stopped little happens
			g.idle = true
			return
		}
		k.stopped = !k.stopped
		k.hidePosts = k.stopped && g.IntN(2) == 0
		g.staffDo("admin", g.boss, "PUT", "/kols/"+k.id+"/stopped", map[string]any{"stopped": k.stopped, "hide_posts": k.hidePosts}, http.StatusNoContent)
		if !k.stopped { // he logs in again
			g.exec(`UPDATE kols SET token_hash = UNHEX(SHA2(CONCAT('kol:', ?), 256)) WHERE id = ?`, k.token, k.id)
		}
	}},
	{"T1 a video", 50, func(g *game, k *modelKol, p *modelPost) {
		v := g.video(p)
		if v == nil || v.Status > 2 {
			g.idle = true
			return
		}
		to := map[int]int{1: 2, 2: 5}[v.Status]
		if g.IntN(4) == 0 {
			to = 4
		}
		g.exec(`UPDATE videos SET status = ? WHERE id = ? AND status = ?`, to, v.ID, v.Status)
		v.Status = to
	}},
	{"T2 a version", 40, func(g *game, k *modelKol, p *modelPost) {
		v := p.w()
		if v.Status > 2 {
			g.idle = true
			return
		}
		to, files := map[int]int{1: 2, 2: 4}[v.Status], `[null]`
		if g.IntN(6) == 0 {
			to = 3
		}
		if to == 4 {
			v.Film = newKey()
			files = `[{"key": "` + v.Film + `", "width": 1, "height": 1}]`
			for _, object := range g.objectsOf(p, *v) {
				g.static.Seed(object, []byte("film"), g.now)
			}
		}
		g.exec(`UPDATE versions SET status = ?, media = ? WHERE id = ? AND status = ?`, to, files, v.ID, v.Status)
		v.Status = to
	}},
	{"U1 save the folder", 40, func(g *game, k *modelKol, p *modelPost) {
		_, ok := g.attempt(p.Kind == post.Resource && (p.shown(k) || p.saved && p.online()), http.StatusNotFound,
			call{method: "POST", path: "/api/v1/saves", token: g.fan.token, body: map[string]any{"folder_id": p.id}})
		if ok && !p.saved {
			p.saved = true
			_, p.seen = p.watchable()
		}
	}},
	{"U5 buy the folder", 12, func(g *game, k *modelKol, p *modelPost) {
		if p.Kind != post.Paid || p.saved && g.IntN(6) > 0 {
			g.idle = true
			return
		}
		status := 2
		if !p.online() || p.saved {
			status = 4
		}
		order := g.ordered(g.fan, p.id)
		g.pay(order)
		g.is("the order", g.text(`SELECT status FROM orders WHERE id = ?`, order), status)
		if status == 2 {
			p.saved = true
			_, p.seen = p.watchable()
		}
	}},
	{"U2 open the folder", 20, func(g *game, k *modelKol, p *modelPost) {
		if !p.saved {
			g.idle = true
			return
		}
		titles, newest := p.watchable()
		if p.Kind == post.Paid && !p.online() {
			g.must(call{method: "GET", path: "/api/v1/purchases/" + p.id + "/videos", token: g.fan.token}, http.StatusNotFound)
			return
		}
		open := map[post.Kind]func(account, string) []map[string]any{post.Resource: g.open, post.Paid: g.openBought}[p.Kind]
		var opened []any
		for _, v := range open(g.fan, p.id) {
			opened = append(opened, v["title"])
		}
		g.is("the folder he opened", opened, titles)
		p.seen = later(p.seen, newest)
	}},
	{"U2 open the KOL's page", 4, func(g *game, k *modelKol, p *modelPost) {
		g.must(call{host: findHost, method: "GET", path: "/api/v1/kols/" + k.id, token: g.token}, http.StatusOK)
		k.seen = later(k.seen, k.newest())
	}},
	{"U3 unfollow and follow", 1, func(g *game, k *modelKol, p *modelPost) {
		g.must(call{host: findHost, method: "DELETE", path: "/api/v1/kols/" + k.id + "/follow", token: g.token}, http.StatusNoContent)
		g.follow(g.fan, k.kolAccount)
		k.seen = time.Time{}
		for _, p := range k.posts { // all he has, seen or not
			for _, v := range p.Videos {
				k.seen = later(k.seen, v.ReadyAt)
			}
		}
	}},
}

// newPost is K1, of any kind.
func (g *game) newPost(k *modelKol) *modelPost {
	g.t.Helper()
	p := &modelPost{}
	switch g.IntN(5) {
	case 0:
		p.id, p.Kind = g.plainPost(k.kolAccount, "text"), post.Plain
	case 1, 2:
		p.id, p.Kind, p.Name = g.kolFolder(k.kolAccount, "folder"), post.Resource, "folder"
	default:
		p.id, p.Kind, p.Name, p.Price = g.paidPost(k.kolAccount, "video", "folder"), post.Paid, "folder", 50
	}
	made := g.post(k.kolAccount, p.id)
	p.Draft = modelVersion{ID: g.parseUint(made["version"].(string)), Status: 4, Text: made["draft"].(map[string]any)["text"].(string)}
	return p
}

// objectsOf are the files of a version in the static bucket.
func (g *game) objectsOf(p *modelPost, v modelVersion) []string {
	if v.Film == "" {
		return nil
	}
	return []string{media.PostVideoObject(g.parseUint(p.id), v.Film), media.PostPosterObject(g.parseUint(p.id), v.Film)}
}

// tables are all posts of the two KOLs as they are stored, by id.
func (g *game) tables() map[string]modelRow {
	g.t.Helper()
	out := map[string]modelRow{}
	each := func(query string, read func(scan func(...any) error) error) {
		rows, err := testDB.Query(query, g.kols[0].id, g.kols[1].id)
		if err != nil {
			g.t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			if err := read(rows.Scan); err != nil {
				g.t.Fatal(err)
			}
		}
	}
	each(`SELECT p.id, p.kind, COALESCE(p.price, 0), COALESCE(p.folder_name, ''), COALESCE(p.shelf, 0), p.sent_at, COALESCE(p.reason, ''), COALESCE(p.down_reason, ''), p.hidden, COALESCE(p.grade, 0), p.published_at, p.pinned_at,
			COALESCE(l.id, 0), COALESCE(l.status, 0), COALESCE(l.text, ''), COALESCE(l.media->>'$[0].key', ''),
			COALESCE(d.id, 0), COALESCE(d.status, 0), COALESCE(d.text, ''), COALESCE(d.media->>'$[0].key', '')
		FROM posts p LEFT JOIN versions l ON l.id = p.live_id LEFT JOIN versions d ON d.id = p.draft_id WHERE p.kol_id IN (?, ?)`, func(scan func(...any) error) error {
		var id string
		var p modelRow
		var sentAt, publishedAt sql.NullTime
		err := scan(&id, &p.Kind, &p.Price, &p.Name, &p.Shelf, &sentAt, &p.Reason, &p.DownReason, &p.Hidden, &p.Grade, &publishedAt, &p.PinnedAt,
			&p.Live.ID, &p.Live.Status, &p.Live.Text, &p.Live.Film, &p.Draft.ID, &p.Draft.Status, &p.Draft.Text, &p.Draft.Film)
		p.SentAt, p.PublishedAt = sentAt.Time, publishedAt.Time
		out[id] = p
		return err
	})
	each(`SELECT post_id, id, status, client_key, title, COALESCE(reason, ''), ready_at FROM videos WHERE kol_id IN (?, ?) ORDER BY position, id`, func(scan func(...any) error) error {
		var id string
		var v modelVideo
		var readyAt sql.NullTime
		err := scan(&id, &v.ID, &v.Status, &v.Key, &v.Title, &v.Reason, &readyAt)
		v.ReadyAt = readyAt.Time
		p := out[id]
		p.Videos = append(p.Videos, v)
		out[id] = p
		return err
	})
	return out
}

// unbroken is what no write may do to a post, whatever the model makes of it.
func (g *game) unbroken(was, is modelRow) {
	g.t.Helper()
	if was.wasOnline() && !is.wasOnline() {
		g.fail("it has been online, and is as if it never had: %+v", is)
	}
	if is.PublishedAt.Before(was.PublishedAt) {
		g.fail("published at %v, before that at %v", is.PublishedAt, was.PublishedAt)
	}
	before := map[uint64]modelVideo{}
	for _, v := range was.Videos {
		before[v.ID] = v
	}
	stays := was.waits() && is.SentAt.Equal(was.SentAt)
	if stays && *is.w() != *was.w() && was.w().Status == 4 {
		g.fail("sent in as %+v, it waits as %+v", was.w(), is.w())
	}
	for _, v := range is.Videos {
		old, known := before[v.ID]
		delete(before, v.ID)
		switch seen := v.Status == 3 && is.online(); {
		case stays && !known:
			g.fail("a new video in what waits: %+v", v)
		case !old.ReadyAt.IsZero() && v.ReadyAt != old.ReadyAt, old.ReadyAt.IsZero() && seen == v.ReadyAt.IsZero():
			g.fail("a video that users see: %v; ready_at was %v and is %v", seen, old.ReadyAt, v.ReadyAt)
		}
	}
	for _, v := range before {
		if stays && (v.Status == 2 || v.Status == 5) {
			g.fail("gone from what waits: %+v", v)
		}
	}
}

// check compares the tables with the model, and what anybody sees of the posts of k, whose turn it was.
func (g *game) check(k *modelKol) {
	g.t.Helper()
	was, rows := g.last, map[string]modelRow{}
	g.last = g.tables()
	var queue, page []*modelPost
	updates, lists := map[string]string{}, map[string]string{}
	for _, k := range g.kols {
		for _, p := range k.posts {
			rows[p.id] = p.modelRow
			if p.canJudge(k) {
				queue = append(queue, p)
			}
			if _, newest := p.watchable(); p.saved && p.online() {
				updates[p.id] = fmt.Sprint(newest.After(p.seen))
			} else if p.saved && p.Kind == post.Paid {
				updates[p.id] = "down"
			}
		}
	}
	g.is("the tables", g.last, rows)
	for id, p := range g.last {
		if old, ok := was[id]; ok {
			g.unbroken(old, p)
		}
	}
	slices.SortFunc(queue, func(a, b *modelPost) int { return a.SentAt.Compare(b.SentAt) })
	waiting := slices.DeleteFunc(items(g.desk("GET", "/queue", nil, http.StatusOK)), func(it map[string]any) bool {
		_, mine := rows[it["id"].(string)]
		return !mine
	})
	g.is("the queue", ids(waiting, "id"), idsOf(queue))
	marks := map[string]string{}
	for _, f := range slices.Concat(g.list(g.fan.token, "/api/v1/saves"), g.list(g.fan.token, "/api/v1/purchases")) {
		if marks[f["folder_id"].(string)] = fmt.Sprint(f["has_update"]); f["down"] == true {
			marks[f["folder_id"].(string)] = "down"
		}
	}
	g.is("网盘 and 有更新", marks, updates)
	for _, f := range items(g.must(call{host: findHost, method: "GET", path: "/api/v1/follows", token: g.token}, http.StatusOK)) {
		if f["id"] == k.id {
			g.is("the red dot", f["has_new"], k.newest().After(k.seen))
		}
	}

	for _, p := range k.posts {
		lists[p.id] = p.list()
		if p.shown(k) {
			page = append(page, p)
		}
		folder := call{method: "GET", path: "/api/v1/folders/" + p.id, token: g.fan.token}
		if p.Kind == post.Plain || !p.shown(k) && !(p.saved && p.online()) {
			g.must(folder, http.StatusNotFound)
			continue
		}
		titles, _ := p.watchable()
		sheet := g.must(folder, http.StatusOK)
		g.is("in the folder", sheet["count"], len(titles))
		if p.Kind == post.Paid {
			titles = nil
		}
		var shown []any
		for _, v := range sheet["videos"].([]any) {
			shown = append(shown, v.(map[string]any)["title"])
		}
		g.is("the folder", shown, titles)
	}
	slices.SortFunc(page, func(a, b *modelPost) int {
		return cmp.Or(cmp.Compare(b.PinnedAt, a.PinnedAt), b.PublishedAt.Compare(a.PublishedAt))
	})
	feed := g.feed("&kol_id="+k.id, g.token)
	g.is("the KOL's page", ids(feed, "id"), idsOf(page))
	for i, p := range page {
		g.is("owned", feed[i]["owned"], p.saved)
	}
	g.is("付费精品", ids(g.feed("&kind=paid&kol_id="+k.id, ""), "id"), idsOf(k.shelf()))
	if k.stopped {
		return
	}
	shown := map[string]string{} // one that is in two lists has two names here
	for _, list := range []string{"draft", "waiting", "rejected", "published", "hidden"} {
		for _, p := range g.list(k.token, "/api/v1/kol/posts?list="+list) {
			shown[p["id"].(string)] += list
		}
	}
	g.is("the lists", shown, lists)
}

func idsOf(posts []*modelPost) string {
	var ids []string
	for _, p := range posts {
		ids = append(ids, p.id)
	}
	return strings.Join(ids, ",")
}

// checkFiles: what no version names is deleted at once, and nothing else.
func (g *game) checkFiles() {
	g.t.Helper()
	named := map[string]bool{}
	for _, k := range g.kols {
		for _, p := range k.posts {
			for _, object := range slices.Concat(g.objectsOf(p, p.Live), g.objectsOf(p, p.Draft)) {
				named[object] = true
			}
		}
	}
	waitGone(g.t, func() []string {
		return slices.DeleteFunc(g.static.Keys("posts/"), func(object string) bool { return named[object] })
	})
	g.is("the files", g.static.Keys("posts/"), slices.Sorted(maps.Keys(named)))
}

func newGame(t *testing.T, r *rand.Rand) *game {
	g := &game{env: newEnv(t), Rand: r}
	g.boss, g.fan = g.newStaff("admin"), g.createUser()
	g.token = g.discoverToken(g.fan)
	for range 2 {
		k := &modelKol{kolAccount: g.newKol()}
		k.posts = []*modelPost{g.newPost(k), g.newPost(k)}
		g.follow(g.fan, k.kolAccount)
		g.kols = append(g.kols, k)
	}
	return g
}

func TestRule_RandomWrites(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var bag []int // the writes, each as often as it says
	for i, w := range randomWrites {
		bag = append(bag, slices.Repeat([]int{i}, w.often)...)
	}
	played := map[string]int{}
	for range 15 { // begun anew from time to time: a post never comes back to how it was before it was online
		g := newGame(t, r)
		for step := 0; step < 150; {
			k := g.kols[g.IntN(2)]
			p, w := k.posts[g.IntN(2)], randomWrites[bag[g.IntN(len(bag))]]
			if k.stopped && w.name[0] == 'K' { // he cannot log in
				continue
			}
			g.idle, g.now = false, g.now.Add(time.Duration(1+g.IntN(7200e6))*time.Microsecond)
			g.steps = append(g.steps, fmt.Sprintf("%v post %s of KOL %s: %s", g.now.Format(time.DateTime), p.id, k.id, w.name))
			w.do(g, k, p)
			if g.idle {
				g.steps = g.steps[:len(g.steps)-1]
				continue
			}
			for _, k := range g.kols {
				for _, p := range k.posts {
					p.settle(g.now)
				}
			}
			g.check(k)
			played[w.name]++
			step++
		}
		g.checkFiles()
	}
	t.Log(played)
	for _, w := range randomWrites {
		if played[w.name] == 0 {
			t.Errorf("never played: %s", w.name)
		}
	}
}
