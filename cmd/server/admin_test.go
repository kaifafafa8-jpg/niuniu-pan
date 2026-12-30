package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// Contract M8: accounts, domains and the log. The figures are in stats_test.go.

// AC87: accounts are made here, each with a temporary password that is shown once.
func TestAC87_AdminMakesAccounts(t *testing.T) {
	e := newEnv(t)
	boss := e.newStaff("admin")
	admin := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		return e.staffDo("admin", boss, method, path, body, want)
	}
	refused := func(method, path string, body any, field string) {
		t.Helper()
		e.refused(call{method: method, path: "/api/v1/admin" + path, token: boss.token, body: body}, field)
	}
	account := e.uniqueName("new")
	for office, c := range map[string]struct{ path, host string }{"kol": {"/kols", kolHost}, "review": {"/reviewers", reviewHost}} {
		body := map[string]any{"account": " " + account + " ", "name": " 新人 100% "}
		out := admin("POST", c.path, body, http.StatusCreated)
		password := out["password"].(string)
		if out["url"] != "https://"+c.host || out["account"] != account || len(password) != 14 {
			t.Fatalf("%s: %v", office, out)
		}
		m := &member{e: e, office: office, account: account, password: password, ip: "10.30.0.1"}
		m.enter("password")
		if code := errCode(admin("POST", c.path, body, http.StatusConflict)); code != "ACCOUNT_TAKEN" {
			t.Fatalf("%s, the same account: %s", office, code)
		}
		list := admin("GET", c.path, nil, http.StatusOK)
		if made := items(list)[0]; made["account"] != account || made["name"] != "新人 100%" || strings.Contains(fmt.Sprint(list), password) {
			t.Fatalf("%s: %v", office, list)
		}
		for _, bad := range []string{"", "ab", "Upper", "with space", "中文名字", strings.Repeat("a", 33)} {
			refused("POST", c.path, map[string]any{"account": bad, "name": "x"}, "account")
		}
		for _, bad := range []string{" ", strings.Repeat("字", 33)} {
			refused("POST", c.path, map[string]any{"account": account + "x", "name": bad}, "name")
		}
	}

	found := items(admin("GET", "/kols?q="+account, nil, http.StatusOK))
	if len(found) != 1 {
		t.Fatalf("found %v", found)
	}
	id := found[0]["id"].(string)
	path := "/kols/" + id
	want := map[string]any{"id": id, "account": account, "name": "新人 100%", "state": 1.0, "last_login_at": nil, "avatar_url": nil, "bio": "",
		"fans_base": 0.0, "follows": 0.0, "posts": 0.0, "hide_posts": false}
	if got := admin("GET", path, nil, http.StatusOK); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(found[0], want) {
		t.Fatalf("a new KOL is %v, in the list %v, want %v", got, found[0], want)
	}
	if got := items(admin("GET", "/kols?q=n%25"+account[4:], nil, http.StatusOK)); len(got) != 0 {
		t.Fatalf("a %% is a wildcard: %v", got)
	}
	want["name"], want["bio"], want["fans_base"] = "改名", "简介", 3.0
	if got := admin("PATCH", path, map[string]any{"name": " 改名 ", "bio": " 简介 ", "fans_base": 3}, http.StatusOK); !reflect.DeepEqual(got, want) {
		t.Fatalf("changed to %v, want %v", got, want)
	}
	if page := e.kolPage(e.createUser(), kolAccount{id: id}); page["name"] != "改名" || page["bio"] != "简介" || page["fans"] != 3.0 {
		t.Fatalf("users see %v", page)
	}
	// What is left out is not taken for empty, 0 or false.
	for _, field := range []string{"name", "bio", "fans_base"} {
		body := map[string]any{"name": "x", "bio": "x", "fans_base": 3}
		delete(body, field)
		refused("PATCH", path, body, field)
	}
	refused("PUT", path+"/stopped", map[string]any{}, "stopped")

	// Admins are not to be found or touched here, or one of them could lock out all the others.
	for _, r := range e.walk(call{path: "/api/v1/admin/reviewers", token: boss.token}, 100) {
		if r["id"] == boss.id {
			t.Fatal("an admin is in the list")
		}
	}
	admin("POST", "/reviewers/"+boss.id+"/reset", nil, http.StatusNotFound)
	admin("PUT", "/reviewers/"+boss.id+"/stopped", map[string]bool{"stopped": true}, http.StatusNotFound)
	for _, id := range []string{"999999999", "x"} {
		admin("GET", "/kols/"+id, nil, http.StatusNotFound)
		admin("PATCH", "/kols/"+id, map[string]any{"name": "x", "bio": "", "fans_base": 0}, http.StatusNotFound)
		admin("PUT", "/kols/"+id+"/stopped", map[string]bool{"stopped": true}, http.StatusNotFound)
	}
}

// An admin changes a KOL's picture through the transcoder, as the KOL does.
func TestRule_AdminSetsAvatar(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k, boss := we.newKol(), we.newStaff("admin")
	up := we.staffDo("admin", boss, "POST", "/kols/"+k.id+"/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)
	if rec := we.upload(up["token"].(string), png); rec.Code != http.StatusNoContent {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	a, b := we.staffDo("admin", boss, "GET", "/kols/"+k.id, nil, http.StatusOK)["avatar_url"], we.kolPage(we.createUser(), k)["avatar_url"]
	if a == nil || a != b || we.picture(a) == nil {
		t.Fatalf("avatar %v for the admin, %v for users", a, b)
	}
}

// internet makes the named domains reach this server and all others dead.
func (e *env) internet(hosts ...string) {
	srv := httptest.NewTLSServer(e.h)
	old := http.DefaultTransport
	http.DefaultTransport = &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // cmd/admin tests what a bad certificate does
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if host, _, _ := net.SplitHostPort(addr); !slices.Contains(hosts, host) {
				return nil, &net.DNSError{Err: "no such host", Name: addr, IsNotFound: true}
			}
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}
	e.t.Cleanup(func() { http.DefaultTransport = old; srv.Close() })
}

// AC106: one of the five values at a time, checked as the command does; a dead address changes nothing.
func TestAC106_DomainPage(t *testing.T) {
	e := newEnv(t)
	boss := e.newStaff("admin")
	expect := func(when string, want ...string) {
		t.Helper()
		var got []string
		for _, it := range e.staffDo("admin", boss, "GET", "/domains", nil, http.StatusOK)["items"].([]any) {
			it := it.(map[string]any)
			got = append(got, fmt.Sprint(it["key"], " ", it["now"], " ", it["spare"], " ", it["adopted"]))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s:\n%s, want\n%s", when, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	set := func(key, to string, want int) string {
		t.Helper()
		return errCode(e.staffDo("admin", boss, "PUT", "/domains/"+key, map[string]string{"to": to}, want))
	}
	refresh := func() {
		t.Helper()
		if err := e.domains.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	const otherMail = "help@example.org"
	first := []string{"drive " + driveHost + " [" + driveHost2 + "] true", "find " + findHost + " [" + findHost2 + "] true", "static " + staticHost + " <nil> true",
		"video " + videoHost + " <nil> true", "mail " + helpMail + " [" + otherMail + "] true"}
	expect("at first", first...)

	e.internet("static2.test")
	for _, c := range []struct {
		key, to string
		status  int
		code    string
	}{
		{"drive", "drive-c.test", 400, "INVALID_ARGUMENT"}, {"drive", "", 400, "INVALID_ARGUMENT"}, {"find", "https://" + findHost2, 400, "INVALID_ARGUMENT"},
		{"mail", "someone@example.com", 400, "INVALID_ARGUMENT"}, {"static", "https://static2.test", 400, "INVALID_ARGUMENT"}, {"backup", "x.test", 404, "NOT_FOUND"},
		{"drive", driveHost2, 409, "NOT_REACHABLE"}, {"find", findHost2, 409, "NOT_REACHABLE"}, {"video", "dead.test", 409, "NOT_REACHABLE"},
	} {
		if code := set(c.key, c.to, c.status); code != c.code {
			t.Errorf("%s to %q: %s, want %s", c.key, c.to, code, c.code)
		}
	}
	refresh()
	expect("after nothing but refusals", first...)

	e.internet("static2.test", driveHost2, findHost2)
	set("static", " Static2.test ", http.StatusNoContent)
	set("drive", driveHost2, http.StatusNoContent)
	set("mail", otherMail, http.StatusNoContent)
	expect("before the service has looked", "drive "+driveHost2+" ["+driveHost+"] false", "find "+findHost+" ["+findHost2+"] true", "static static2.test <nil> false",
		"video "+videoHost+" <nil> true", "mail "+otherMail+" ["+helpMail+"] false")
	refresh()
	set("find", findHost2, http.StatusNoContent)
	refresh()
	expect("after it has", "drive "+driveHost2+" ["+driveHost+"] true", "find "+findHost2+" ["+findHost+"] true", "static static2.test <nil> true",
		"video "+videoHost+" <nil> true", "mail "+otherMail+" ["+helpMail+"] true")
	if find := e.desk("GET", "/queue", nil, http.StatusOK)["find"]; find != "https://"+findHost2 {
		t.Fatalf("the desk frames %v", find)
	}
	set("find", findHost2, http.StatusNoContent) // it is so already
	if n := e.text(`SELECT COUNT(*) FROM logs WHERE staff_id = ?`, boss.id); n != "4" {
		t.Fatalf("%s lines about four changes", n)
	}
}

// AC107: what is done in the two offices is in one book, one line each, and what fails is not.
func TestAC107_LogWithWrite(t *testing.T) {
	e := newEnv(t)
	boss, other, k := e.newStaff("admin"), e.newStaff("review"), e.newKol()
	kol, account := "KOL "+k.account, k.account+"b"
	f := e.kolFolder(k, "《书》")
	e.addVideo(k, f, "v", 5)
	bad := e.addVideo(k, f, "w", 5)
	e.send(k, f)
	online, videos := e.published(k, "片子")
	e.internet("static2.test")

	var secrets []string
	// line is what the log says of the write, "" of one that fails.
	expect := func(office string, s staffAccount, method, path string, body any, want int, line string) {
		t.Helper()
		e.now = e.now.Add(time.Second)
		before := e.rows(`SELECT id FROM logs`)
		if p, ok := e.staffDo(office, s, method, path, body, want)["password"].(string); ok {
			secrets = append(secrets, p)
		}
		more := e.rows(`SELECT id FROM logs`) - before
		last := items(e.staffDo("admin", boss, "GET", "/log?limit=1", nil, http.StatusOK))[0]
		if line == "" && more != 0 || line != "" && (more != 1 || last["who"] != s.name || last["what"] != line || last["at"] != at(e.now)) {
			t.Errorf("%s %s: %d lines, the last\n%v, want\n%s", method, path, more, last, line)
		}
	}
	type body = map[string]any
	admin := func(method, path string, b any, want int, line string) {
		t.Helper()
		expect("admin", boss, method, path, b, want, line)
	}
	desk := func(method, path string, b any, want int, line string) {
		t.Helper()
		expect("review", e.anyReviewer(), method, path, b, want, line)
	}

	admin("POST", "/kols", body{"account": account, "name": "小明"}, 201, "创建 KOL 小明（"+account+"）")
	admin("POST", "/kols", body{"account": account, "name": "小明"}, 409, "")
	admin("PATCH", "/kols/"+k.id, body{"name": kol, "bio": "", "fans_base": 5}, 200, "修改 KOL "+kol+" 的资料，冷启动粉丝 5")
	admin("PATCH", "/kols/999999999", body{"name": "x", "bio": "", "fans_base": 5}, 404, "")
	admin("POST", "/kols/"+k.id+"/avatar-upload", nil, 200, "上传 KOL "+kol+" 的新头像")
	admin("POST", "/kols/999999999/avatar-upload", nil, 404, "")
	admin("POST", "/reviewers", body{"account": account, "name": "小红"}, 201, "创建审核员 小红（"+account+"）")
	admin("POST", "/reviewers", body{"account": account, "name": "小红"}, 409, "")
	admin("POST", "/reviewers/"+other.id+"/reset", nil, 200, "重置审核员 "+other.name+" 的密码和二步验证")
	admin("PUT", "/reviewers/"+other.id+"/stopped", body{"stopped": true}, 204, "停用审核员 "+other.name)
	admin("POST", "/reviewers/"+other.id+"/reset", nil, 409, "")
	admin("PUT", "/reviewers/"+other.id+"/stopped", body{"stopped": false}, 204, "恢复审核员 "+other.name)
	admin("PUT", "/domains/static", body{"to": "static2.test"}, 204, "换域名：图片换成 static2.test")
	admin("PUT", "/domains/static", body{"to": "dead.test"}, 409, "")

	stamp := e.item(f)["stamp"]
	desk("PUT", "/queue/"+f, body{"stamp": stamp, "grade": 0, "reason": "画质差"}, 204, "审核 "+kol+" 的《《书》》：不通过（画质差）")
	desk("PUT", "/queue/"+f, body{"stamp": stamp, "grade": 1}, 409, "")
	refusal := "/verdicts/" + e.refusal(f)["id"].(string)
	desk("POST", refusal+"/undo", nil, 204, "撤回 "+kol+" 的《《书》》的不通过，放回队列")
	desk("POST", refusal+"/undo", nil, 409, "")
	desk("PUT", "/queue/"+f, body{"stamp": e.item(f)["stamp"], "grade": 1, "videos": body{bad: "花屏"}}, 204, "审核 "+kol+" 的《《书》》：顶级，其中 1 个视频不通过")
	desk("PUT", "/posts/"+online+"/grade", body{"grade": 3}, 204, "改等级 "+kol+" 的《folder》：NPC")
	desk("PUT", "/posts/"+online+"/grade", body{"grade": 4}, 400, "")
	desk("PUT", "/videos/"+videos[0]+"/verdict", body{"reason": "花屏"}, 204, "把 "+kol+" 的《folder》里的《片子》判为不通过：花屏")
	desk("PUT", "/videos/"+videos[0]+"/verdict", body{"reason": "花屏"}, 409, "")
	desk("PUT", "/videos/"+videos[0]+"/verdict", body{"reason": nil}, 204, "把 "+kol+" 的《folder》里的《片子》放回")
	desk("PUT", "/posts/"+online+"/down", body{"reason": "侵权"}, 204, "下架 "+kol+" 的《folder》：侵权")
	desk("PUT", "/posts/"+online+"/down", body{"reason": "侵权"}, 409, "")
	desk("PUT", "/posts/"+online+"/down", body{"reason": nil}, 204, "恢复 "+kol+" 的《folder》")

	admin("POST", "/kols/"+k.id+"/reset", nil, 200, "重置 KOL "+kol+" 的密码和二步验证")
	admin("PUT", "/kols/"+k.id+"/stopped", body{"stopped": true, "hide_posts": true}, 204, "停用 KOL "+kol+"（同时隐藏帖子）")
	admin("POST", "/kols/"+k.id+"/reset", nil, 409, "")
	admin("PUT", "/kols/"+k.id+"/stopped", body{"stopped": false}, 204, "恢复 KOL "+kol)
	admin("PUT", "/kols/"+k.id+"/stopped", body{"stopped": true}, 204, "停用 KOL "+kol)
	admin("PUT", "/kols/999999999/stopped", body{"stopped": true}, 404, "")

	log := func(query string) []map[string]any {
		t.Helper()
		return items(e.staffDo("admin", boss, "GET", "/log?limit=100"+query, nil, http.StatusOK))
	}
	if len(secrets) != 4 {
		t.Fatalf("%d passwords", len(secrets))
	}
	all := fmt.Sprint(log(""))
	for _, s := range append(secrets, boss.token, e.reviewer.token) {
		if strings.Contains(all, s) {
			t.Errorf("%s is in the log", s)
		}
	}
	for query, want := range map[string]int{e.reviewer.name: 9, account: 2, other.name: 3, k.account + "%25": 0} {
		if got := len(log("&q=" + query)); got != want {
			t.Errorf("%q found %d lines, want %d", query, got, want)
		}
	}
	e.exec(`INSERT INTO logs (what, created_at) VALUES ('创建管理员', ?)`, e.now)
	if got := log("&q=服务器命令")[0]; got["who"] != "服务器命令" || got["what"] != "创建管理员" {
		t.Errorf("a command on the server: %v", got)
	}
}
