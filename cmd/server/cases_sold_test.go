package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

// give is "admin user give".
func (e *env) give(u account, id string) error {
	e.t.Helper()
	return (&user.Store{DB: testDB}).Give(context.Background(), e.parseUint(u.id), e.parseUint(id), e.now)
}

func (e *env) ban(u account, banned bool) {
	e.t.Helper()
	if err := (&user.Store{DB: testDB}).SetBanned(context.Background(), e.parseUint(u.id), banned); err != nil {
		e.t.Fatal(err)
	}
}

// buyers is how many have bought it, as the reviewers read it.
func (s *scene) buyers(id string) string {
	s.t.Helper()
	return fmt.Sprint(s.desk("GET", "/posts/"+id, nil, http.StatusOK)["saves"])
}

func purchases(u account) call {
	return call{method: "GET", path: "/api/v1/purchases", token: u.token}
}

// Chapters 15 and 16: what is paid for, and 已购买.
var casesSold = map[string]func(s *scene){
	"15.7": func(s *scene) {
		id, _ := s.paid("a", "b")
		s.pass(s.k, id)
		kol := s.kolSees(id)
		s.is("buyers", s.buyers(id), "0")
		s.buy(s.saver, id)
		s.expect(id, kol, "-", "card=text bought=2 dot")
		s.is("buyers", s.buyers(id), "1")
		s.is("card", s.button(s.saver, id), "paid video 2 ¥50 owned")
		s.is("card of others", s.button(s.guest, id), "paid video 2 ¥50")
	},
	"15.8": func(s *scene) {
		for what, c := range map[string]struct {
			change func(s *scene, id, video string)
			users  string
		}{
			"price":  {func(s *scene, id, _ string) { s.reprice(id, 60) }, "card=text bought=1 dot"},
			"hidden": {func(s *scene, id, _ string) { s.hide(s.k, id, true) }, "no card bought=1"},
			"empty":  {func(s *scene, _, video string) { s.deleteVideo(video, http.StatusNoContent) }, "card=text bought=0"},
			"stopped": {func(s *scene, id, _ string) {
				s.stop(true)
			}, ""},
		} {
			s := newScene(s.t)
			id, v := s.paid("a")
			s.pass(s.k, id)
			order := s.ordered(s.saver, id)
			s.is("ordered at", s.text(`SELECT fen FROM orders WHERE id = ?`, order), "5000")
			c.change(s, id, v[0])
			s.pay(order)
			s.expectOrder(order, 2)
			if what == "stopped" {
				s.restore()
				s.is(what, s.bought(s.saver, id), "bought=1")
				continue
			}
			s.expect(id, "", "-", c.users)
			if what == "empty" {
				s.addVideo(s.k, id, "later", post.VideoFresh)
				s.pass(s.k, id)
				s.is("later", s.bought(s.saver, id), "bought=1 update")
			}
		}
	},
	"15.9": func(s *scene) {
		id, _ := s.paid("a")
		s.pass(s.k, id)
		s.buy(s.guest, id)
		order := s.ordered(s.saver, id)
		s.is("before he takes it down", s.buyers(id), "1")
		s.takeDown(id)
		s.pay(order)
		s.expectOrder(order, 4)
		s.is("down", s.bought(s.saver, id), "not bought")
		s.putBack(id)
		s.is("back", s.bought(s.saver, id), "not bought")
		s.buy(s.saver, id)
		s.is("bought again", s.bought(s.saver, id), "bought=1")
	},
	"15.10": func(s *scene) {
		id, _ := s.paid("a")
		s.pass(s.k, id)
		first := s.ordered(s.saver, id)
		s.now = s.now.Add(31 * time.Minute)
		second := s.ordered(s.saver, id)
		s.pay(second)
		s.pay(first)
		s.expectOrder(second, 2)
		s.expectOrder(first, 4)
		s.is("only one", ids(s.list(s.saver.token, "/api/v1/purchases"), "folder_id"), id)
	},
	"15.11": func(s *scene) {
		id, _ := s.paid("a")
		s.pass(s.k, id)
		for _, fen := range []int{4999, 5001} {
			order := s.ordered(s.saver, id)
			s.mustSettle(order, fen)
			s.expectOrder(order, 3)
			s.is("a wrong amount", s.bought(s.saver, id), "not bought")
		}
		if err := s.give(s.saver, id); err != nil {
			s.t.Fatal(err)
		}
		s.is("given by the admin", s.bought(s.saver, id), "bought=1")
	},
	"15.12": func(s *scene) {
		id, _ := s.paid("a")
		s.pass(s.k, id)
		for _, u := range []account{s.saver, s.guest} {
			order := s.ordered(u, id)
			s.now = s.now.Add(2 * time.Hour)
			s.ban(u, u == s.guest)
			s.pay(order)
			s.expectOrder(order, 2)
			s.ban(u, false)
			s.is("late", s.bought(u, id), "bought=1")
		}
	},
	"15.13": func(s *scene) {
		id, v := s.paid("a")
		s.pass(s.k, id)
		pictures, p := s.album("a")
		s.pass(s.k, pictures)
		s.setExpiry(s.guest.id, s.now.Add(time.Hour)) // a member
		s.buy(s.saver, id)
		for _, folder := range []string{id, pictures} {
			s.cannotSave(s.guest, folder)
			s.must(call{method: "GET", path: "/api/v1/purchases/" + folder + "/videos", token: s.guest.token}, http.StatusNotFound)
			s.must(call{method: "GET", path: "/api/v1/saves/" + folder + "/videos", token: s.guest.token}, http.StatusNotFound)
		}
		for _, video := range []string{v[0], p[0]} {
			st, out := s.play(s.guest.token, video)
			expectErr(s.t, st, out, http.StatusNotFound, "NOT_FOUND")
		}
	},
	"15.14": func(s *scene) {
		id, _ := s.paid("a")
		s.pass(s.k, id)
		if err := s.give(s.saver, id); err != nil {
			s.t.Fatal(err)
		}
		s.is("given", s.bought(s.saver, id), "bought=1")
		s.is("buyers", s.buyers(id), "1")
		before := fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases"))
		s.wait()
		if err := s.give(s.saver, id); !errors.Is(err, user.ErrHas) {
			s.t.Fatalf("given twice: %v", err)
		}
		s.is("nothing changes", fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases")), before)

		free, _ := s.published(s.k, "a")
		plain := s.plainPost(s.k, "words")
		s.pass(s.k, plain)
		down, _ := s.paid("a")
		s.pass(s.k, down)
		s.takeDown(down)
		draft, _ := s.paid("a")
		for _, no := range []string{free, plain, down, draft} {
			if err := s.give(s.saver, no); !errors.Is(err, user.ErrNotForSale) {
				s.t.Fatalf("post %s: %v", no, err)
			}
		}
		s.is("nothing changes", fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases")), before)
	},

	"16.1": func(s *scene) {
		s.is("nothing bought", fmt.Sprint(s.must(purchases(s.saver), http.StatusOK)), "map[items:[] next_cursor:<nil>]")
		other := s.newKol()
		var bought []string
		for n := range 5 {
			k := []kolAccount{s.k, other}[n/3]
			id := s.paidPost(k, "video", fmt.Sprint("f", n))
			s.addVideo(k, id, "v", post.VideoFresh)
			s.pass(k, id)
			s.wait()
			s.buy(s.saver, id)
			bought = append([]string{id}, bought...)
		}
		s.follow(s.saver, other)
		s.follow(s.fan, other)
		got := s.list(s.saver.token, "/api/v1/purchases")
		s.is("the last first", ids(got, "folder_id"), fmt.Sprintf("%s,%s,%s,%s,%s", bought[0], bought[1], bought[2], bought[3], bought[4]))
		want := map[string]any{"folder_id": bought[0], "name": "f4", "media": "video", "cover_url": nil,
			"kol":       map[string]any{"id": other.id, "name": "KOL " + other.account, "avatar_url": nil, "bio": "", "fans": 9, "pinned": false},
			"bought_at": at(s.now), "count": 1, "pinned": false, "has_update": false, "seen_at": got[0]["seen_at"], "down": false}
		s.is("a line", fmt.Sprint(got[0]), fmt.Sprint(want))
		s.is("of the other KOL", fmt.Sprint(got[4]["kol"].(map[string]any)["fans"]), "8")
		s.is("its videos", ids(s.openBought(s.saver, bought[0]), "title"), "v")
	},
	"16.2": func(s *scene) {
		id, v := s.sold("a")
		free, w := s.published(s.k, "a")
		s.save(s.saver, free)
		for _, member := range []string{"never", "over"} {
			for range 2 {
				if list := expectM3u8(s.t, s.fetch(s.playURL(s.saver.token, v[0])), 2); list == "" {
					s.t.Fatal("no list")
				}
				s.now = s.now.Add(365 * 24 * time.Hour)
			}
			st, out := s.play(s.saver.token, w[0])
			expectErr(s.t, st, out, http.StatusForbidden, "MEMBER_REQUIRED")
			if member == "never" {
				s.setExpiry(s.saver.id, s.now.Add(-time.Hour))
			}
		}
		s.is("for good", s.bought(s.saver, id), "bought=1")
	},
	"16.3": func(s *scene) {
		id, _ := s.sold("a")
		v := s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		for range 2 { // looking at the list changes nothing
			s.expect(id, "", "-", "card=text bought=2 update dot")
		}
		if list := s.fetch(s.playURL(s.saver.token, v)); list.Code != http.StatusOK {
			s.t.Fatalf("the new one plays: %d", list.Code)
		}
		s.is("inside", ids(s.openBought(s.saver, id), "title"), "a,b")
		s.is("opened", s.bought(s.saver, id), "bought=2")
	},
	"16.4": func(s *scene) {
		id, v := s.sold("a", "b")
		s.deleteVideo(v[0], http.StatusNoContent)
		s.expect(id, "published nothing live=text b:passed", "-", "card=text bought=1")
		s.deleteVideo(v[1], http.StatusNoContent)
		s.expect(id, "published nothing live=text", "-", "card=text bought=0")
		s.is("inside", ids(s.openBought(s.saver, id), "title"), "")
		s.is("the sheet of others", fmt.Sprint(s.preview(s.guest, id, http.StatusOK)["count"]), "0")
	},
	"16.5": func(s *scene) {
		id, v := s.sold("a")
		s.hide(s.k, id, true)
		s.expect(id, "hidden nothing hidden live=text a:passed", "-", "no card bought=1")
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		s.expect(id, "hidden nothing hidden live=text a:passed b:passed", "-", "no card bought=2 update")
		s.hide(s.k, id, false)
		s.look(id)
		s.stop(true)
		s.expectNoCard(id)
		s.preview(s.guest, id, http.StatusNotFound)
		s.is("inside", ids(s.openBought(s.saver, id), "title"), "a,b")
		if st, out := s.play(s.saver.token, v[0]); st != http.StatusOK {
			s.t.Fatalf("he plays it: %d %v", st, out)
		}
	},
	"16.6": func(s *scene) {
		before, _ := s.sold("x")
		id, v := s.sold("a")
		after, _ := s.sold("y")
		s.must(call{method: "PUT", path: "/api/v1/purchases/" + id + "/pin", token: s.saver.token}, http.StatusNoContent)
		s.addVideo(s.k, id, "b", post.VideoFresh)
		s.pass(s.k, id)
		was := fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases"))
		s.is("before he takes it down", s.buyers(id), "1")
		s.takeDown(id)
		s.expect(id, "rejected red live=text down=侵权 a:passed b:passed", "-", "no card bought, down")
		list := s.list(s.saver.token, "/api/v1/purchases")
		s.is("where it was", ids(list, "folder_id"), after+","+id+","+before)
		s.is("it says", fmt.Sprintln(list[1]["name"], list[1]["pinned"], list[1]["down"]), "title true true\n")
		if w := s.raw(purchases(s.saver)); strings.Contains(w.Body.String(), "侵权") {
			s.t.Fatalf("it tells the reason: %s", w.Body)
		}
		s.must(call{method: "GET", path: "/api/v1/purchases/" + id + "/videos", token: s.saver.token}, http.StatusNotFound)
		st, out := s.play(s.saver.token, v[0])
		expectErr(s.t, st, out, http.StatusNotFound, "NOT_FOUND")
		s.putBack(id)
		s.is("all is back", fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases")), was)
		s.is("with what is new", s.bought(s.saver, id), "bought=2 update")
	},
	"16.7": func(s *scene) {
		id, _ := s.sold("a")
		for _, path := range []string{"/api/v1/purchases/" + id, "/api/v1/saves/" + id} {
			s.do(call{method: "DELETE", path: path, token: s.saver.token})
			s.is("after DELETE "+path, s.bought(s.saver, id), "bought=1")
		}
		s.is("card", s.button(s.saver, id), "paid video 1 ¥50 owned")
		s.is("sheet", fmt.Sprint(s.preview(s.saver, id, http.StatusOK)["bought"]), "true")
		again := s.ordered(s.saver, id)
		s.pay(again)
		s.expectOrder(again, 4)
	},
	"16.8": func(s *scene) {
		first, _ := s.sold("a")
		second, _ := s.sold("b")
		pin := func(method, what string) {
			s.t.Helper()
			s.must(call{method: method, path: "/api/v1/purchases/" + what + "/pin", token: s.saver.token}, http.StatusNoContent)
		}
		says := func() string {
			s.t.Helper()
			out := ""
			for _, f := range s.list(s.saver.token, "/api/v1/purchases") {
				out += fmt.Sprint(f["pinned"], "/", f["kol"].(map[string]any)["pinned"], " ")
			}
			s.is("the order", ids(s.list(s.saver.token, "/api/v1/purchases"), "folder_id"), second+","+first)
			return out
		}
		s.is("no pins", says(), "false/false false/false ")
		pin("PUT", first)
		s.is("a folder", says(), "false/false true/false ")
		pin("PUT", "kols/"+s.k.id)
		pin("PUT", "kols/"+s.k.id)
		s.is("and its KOL", says(), "false/true true/true ")
		pin("DELETE", first)
		s.is("the KOL alone", says(), "false/true false/true ")
		pin("DELETE", "kols/"+s.k.id)
		s.is("no pins", says(), "false/false false/false ")
		for _, what := range []string{"kols/" + s.newKol().id, "kols/x", "999999999", first} {
			s.must(call{method: "PUT", path: "/api/v1/purchases/" + what + "/pin", token: s.guest.token}, http.StatusNotFound)
		}
	},
	"16.9": func(s *scene) {
		id, _ := s.sold("a")
		s.must(call{method: "PUT", path: "/api/v1/purchases/" + id + "/pin", token: s.saver.token}, http.StatusNoContent)
		before := fmt.Sprint(s.list(s.saver.token, "/api/v1/purchases"))
		for _, code := range []func() string{
			func() string { return s.saver.code },
			func() string {
				code, err := (&user.Store{DB: testDB}).ResetRecovery(context.Background(), s.parseUint(s.saver.id))
				if err != nil {
					s.t.Fatal(err)
				}
				return code
			},
		} {
			st, out := s.login(code())
			if st != http.StatusOK {
				s.t.Fatalf("login = %d %v", st, out)
			}
			s.is("on the other phone", fmt.Sprint(s.list(out["session_token"].(string), "/api/v1/purchases")), before)
		}
	},
	"16.10": func(s *scene) {
		id, _ := s.sold("a")
		free, _ := s.published(s.k, "b")
		s.hide(s.k, id, true)
		s.takeDown(free)
		s.is("posts", fmt.Sprint(len(s.kolFeed(s.k))), "0")
		want := map[string]any{"id": s.k.id, "name": "KOL " + s.k.account, "avatar_url": nil, "bio": "", "fans": 8, "followed": false, "kinds": []any{}}
		s.is("page", fmt.Sprint(s.kolPage(s.saver, s.k)), fmt.Sprint(want))
	},
}
