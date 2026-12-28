package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// Contract M8: the admin office, the figures and the log.

// AC87: accounts are made here, each with a temporary password that is shown once.
func TestAC87_AdminMakesAccounts(t *testing.T) {
	e := newEnv(t)
	boss, reviewer := e.newStaff("admin"), e.newStaff("review")
	admin := func(method, path string, body any, want int) map[string]any {
		t.Helper()
		return e.staffDo("admin", boss, method, path, body, want)
	}
	name := fmt.Sprintf("new_%d", time.Now().UnixNano())
	for office, c := range map[string]struct {
		path, host string
		body       map[string]any
	}{
		"kol":    {"/kols", kolHost, map[string]any{"account": " " + name + " ", "name": "新人 100%", "fans_base": 12000}},
		"review": {"/reviewers", reviewHost, map[string]any{"account": name, "name": "新人 100%"}},
	} {
		out := admin("POST", c.path, c.body, http.StatusCreated)
		password := out["password"].(string)
		if out["url"] != "https://"+c.host || out["account"] != name || len(password) != 14 {
			t.Fatalf("%s: %v", office, out)
		}
		m := &member{e: e, office: office, account: name, password: password, ip: "10.30.0.1"}
		m.enter("password")
		st, body := e.do(call{method: "POST", path: "/api/v1/admin" + c.path, token: boss.token, body: c.body})
		expectErr(t, st, body, http.StatusConflict, "ACCOUNT_TAKEN")
		list := e.raw(call{method: "GET", path: "/api/v1/admin" + c.path, token: boss.token}).Body.String()
		if !strings.Contains(list, name) || strings.Contains(list, password) {
			t.Fatalf("%s: %s", office, list)
		}
		for _, account := range []string{"", "ab", "Upper", "with space", "中文名字", strings.Repeat("a", 33)} {
			c.body["account"] = account
			if out := admin("POST", c.path, c.body, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "account" {
				t.Fatalf("account %q: %v", account, out)
			}
		}
		c.body["account"], c.body["name"] = name+"x", " "
		if out := admin("POST", c.path, c.body, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "name" {
			t.Fatalf("no name: %v", out)
		}
	}

	found := admin("GET", "/kols?q="+name, nil, http.StatusOK)["items"].([]any)
	k := found[0].(map[string]any)
	if len(found) != 1 || k["state"] != 1.0 || k["last_login_at"] != nil || k["fans_base"] != 12000.0 || k["posts"] != 0.0 || k["posts_hidden"] != false {
		t.Fatalf("found %v", found)
	}
	path := "/kols/" + k["id"].(string)
	k = admin("PATCH", path, map[string]any{"name": " 改名 ", "bio": " 简介 ", "fans_base": 3}, http.StatusOK)
	if page := e.kolPage(k["id"].(string), ""); k["name"] != "改名" || k["bio"] != "简介" || page["name"] != "改名" || page["fans"] != 3.0 {
		t.Fatalf("changed to %v, shown as %v", k, page)
	}
	if got := admin("GET", path, nil, http.StatusOK); fmt.Sprint(got) != fmt.Sprint(k) {
		t.Fatalf("GET %v, PATCH %v", got, k)
	}
	// What is left out is not taken for empty or 0.
	for field, body := range map[string]map[string]any{"bio": {"name": "x", "fans_base": 3}, "fans_base": {"name": "x", "bio": "x"}, "name": {"bio": "x", "fans_base": 3}} {
		if out := admin("PATCH", path, body, http.StatusBadRequest); out["error"].(map[string]any)["field"] != field {
			t.Fatalf("without %s: %v", field, out)
		}
	}
	if items := admin("GET", "/kols?q=n%25"+name[4:], nil, http.StatusOK)["items"].([]any); len(items) != 0 {
		t.Fatalf("a %% is a wildcard: %v", items)
	}

	// Admins are not to be found or touched here, or one of them could lock out all the others.
	for _, r := range admin("GET", "/reviewers?limit=100", nil, http.StatusOK)["items"].([]any) {
		if r.(map[string]any)["id"] == boss.id {
			t.Fatal("an admin is in the list")
		}
	}
	admin("POST", "/reviewers/"+boss.id+"/reset", nil, http.StatusNotFound)
	admin("PUT", "/reviewers/"+boss.id+"/stopped", map[string]bool{"stopped": true}, http.StatusNotFound)
	for _, c := range [][2]string{{"GET", ""}, {"POST", "/reset"}, {"POST", "/avatar-upload"}, {"GET", "/stats?by=day"}} {
		admin(c[0], "/kols/999999999"+c[1], nil, http.StatusNotFound)
		admin(c[0], "/kols/x"+c[1], nil, http.StatusNotFound)
	}
	if out := admin("PUT", path+"/stopped", map[string]any{}, http.StatusBadRequest); out["error"].(map[string]any)["field"] != "stopped" {
		t.Fatalf("stopped is missing: %v", out)
	}
	e.expectIn("review", reviewer.token)
}

// An admin changes a KOL's picture through the transcoder, as the KOL does.
func TestRule_AdminSetsAvatar(t *testing.T) {
	we := newWorkerEnv(t)
	_, png := samples(t)
	k, boss := we.newKol(), we.newStaff("admin")
	up := we.staffDo("admin", boss, "POST", "/kols/"+k.id+"/avatar-upload", nil, http.StatusOK)["upload"].(map[string]any)
	we.uploadAll([]string{up["token"].(string)}, png, "")
	a, b := we.staffDo("admin", boss, "GET", "/kols/"+k.id, nil, http.StatusOK)["avatar_url"], we.kolPage(k.id, "")["avatar_url"]
	if a == nil || a != b || we.picture(a) == nil {
		t.Fatalf("avatar %v for the admin, %v for users", a, b)
	}
}

// AC105, and what each figure counts: a folder once, at the time it was first sent in and judged for, with the
// verdict that stands now.
func TestAC105_StatsCountFolderOnce(t *testing.T) {
	e := newEnv(t)
	boss, k, u := e.newStaff("admin"), e.newKol(), e.createUser()
	e.exec(`UPDATE kols SET last_login_at = ? WHERE id = ?`, e.now, k.id)
	stats := func(by string) []any {
		t.Helper()
		return e.staffDo("admin", boss, "GET", "/kols/"+k.id+"/stats?by="+by, nil, http.StatusOK)["items"].([]any)
	}
	// posts passed rejected [grades] fans saves of the periods that have any.
	show := func(items []any) string {
		var out []string
		for _, it := range items {
			f := it.(map[string]any)
			if s := fmt.Sprint(f["posts"], f["passed"], f["rejected"], f["grades"], f["fans"], f["saves"]); s != "0 0 0 [0 0 0] 0 0" {
				out = append(out, fmt.Sprint(f["from"], ": ", s))
			}
		}
		return strings.Join(out, "; ")
	}
	expect := func(when, want string) {
		t.Helper()
		if got := show(stats("day")); got != want {
			t.Fatalf("%s:\n%s, want\n%s", when, got, want)
		}
	}
	at := func(s string) {
		t.Helper()
		var err error
		if e.now, err = time.ParseInLocation("2006-01-02 15:04", s, time.FixedZone("", 8*3600)); err != nil {
			t.Fatal(err)
		}
		e.now = e.now.UTC()
	}
	send := func() string {
		f := e.kolFolder(k, "f")
		e.addVideo(f, "v", 5)
		e.send(k, f)
		return f
	}
	// 2026-12-27 is a Sunday. In Beijing the day ends at 16:00 UTC.
	at("2026-12-27 23:59")
	a, b := send(), send()
	expect("sent in", "2026-12-27: 2 0 0 [0 0 0] 0 0")
	e.cancel(k, b) // nobody has seen it: sending it in again is the first time
	expect("called back", "2026-12-27: 1 0 0 [0 0 0] 0 0")
	at("2026-12-28 00:00")
	e.send(k, b)
	e.cancel(k, send())
	e.follow("PUT", k.id, e.discoverToken(u))
	e.judge(a, 1)
	e.judge(b, 0)
	e.save(u.token, a)
	expect("judged", "2026-12-28: 1 0 1 [0 0 0] 1 1; 2026-12-27: 1 1 0 [1 0 0] 0 0")

	at("2026-12-29 10:00")
	e.edit(k, a, "x", 0, 0)
	e.send(k, a)
	e.judge(a, 0) // the post stands as it was
	e.addVideo(a, "v", 5)
	e.send(k, a)
	e.judge(a, 0)
	e.edit(k, b, "x", 0, 0)
	e.send(k, b)
	expect("edited, videos added, sent in again", "2026-12-28: 1 0 1 [0 0 0] 1 1; 2026-12-27: 1 1 0 [1 0 0] 0 0")
	e.judge(b, 3)
	expect("passed the second time", "2026-12-28: 1 1 0 [0 0 1] 1 1; 2026-12-27: 1 1 0 [1 0 0] 0 0")
	e.pass(k, a)
	e.change(b, 2)
	expect("another grade", "2026-12-28: 1 1 0 [0 1 0] 1 1; 2026-12-27: 1 1 0 [0 0 1] 0 0")
	e.change(b, 0)
	expect("taken down", "2026-12-28: 1 0 1 [0 0 0] 1 1; 2026-12-27: 1 1 0 [0 0 1] 0 0")
	e.send(k, b)
	e.cancel(k, b)
	expect("called back what had been judged", "2026-12-28: 1 0 1 [0 0 0] 1 1; 2026-12-27: 1 1 0 [0 0 1] 0 0")

	// Weeks begin on Monday, the 28th; months are calendar months.
	if got, want := show(stats("week")), "2026-12-28: 1 0 1 [0 0 0] 1 1; 2026-12-21: 1 1 0 [0 0 1] 0 0"; got != want {
		t.Fatalf("weeks %s, want %s", got, want)
	}
	if got, want := show(stats("month")), "2026-12-01: 2 1 1 [0 0 1] 1 1"; got != want {
		t.Fatalf("months %s, want %s", got, want)
	}
	all := func(query string) string {
		t.Helper()
		out := e.staffDo("admin", boss, "GET", "/stats?"+query, nil, http.StatusOK)
		for _, it := range out["items"].([]any) {
			if it := it.(map[string]any); it["id"] == k.id {
				if it["name"] != "KOL "+k.account || it["from"] != out["from"] {
					t.Fatalf("%v", it)
				}
				return out["from"].(string) + "|" + show([]any{it})
			}
		}
		t.Fatalf("the KOL is not in %v", out)
		return ""
	}
	for query, want := range map[string]string{
		"by=day": "2026-12-29|", "by=day&back=1": "2026-12-28|2026-12-28: 1 0 1 [0 0 0] 1 1", "by=week&back=1": "2026-12-21|2026-12-21: 1 1 0 [0 0 1] 0 0",
		"by=month": "2026-12-01|2026-12-01: 2 1 1 [0 0 1] 1 1", "by=month&back=12": "2025-12-01|",
	} {
		if got := all(query); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	for _, query := range []string{"", "by=year", "by=day&back=x", "by=day&back=-1", "by=day&back=1000"} {
		e.staffDo("admin", boss, "GET", "/stats?"+query, nil, http.StatusBadRequest)
	}
	e.staffDo("admin", boss, "GET", "/kols/"+k.id+"/stats?by=year", nil, http.StatusBadRequest)
	if n := len(stats("day")); n != 14 {
		t.Fatalf("%d days", n)
	}
	if n := len(stats("month")); n != 12 || stats("month")[11].(map[string]any)["from"] != "2026-01-01" {
		t.Fatalf("%d months", n)
	}
}

// AC123: a post counts from the day its KOL first sent it in, unless nobody has judged it and he has called it back.
func TestAC123_DraftsAreNotPosts(t *testing.T) {
	e := newEnv(t)
	boss, k := e.newStaff("admin"), e.newKol()
	expect := func(when string, today, yesterday float64) {
		t.Helper()
		days := e.staffDo("admin", boss, "GET", "/kols/"+k.id+"/stats?by=day", nil, http.StatusOK)["items"].([]any)
		for i, want := range []float64{today, yesterday} {
			if got := days[i].(map[string]any)["posts"]; got != want {
				t.Fatalf("%s: %v posts %d days ago, want %v", when, got, i, want)
			}
		}
	}
	draft := e.kolFolder(k, "f")
	e.addVideo(draft, "v", 5)
	expect("a draft", 0, 0)
	f, _ := e.sent(k, "f")
	expect("sent in", 1, 0)
	e.cancel(k, f)
	expect("called back", 0, 0)
	e.send(k, f)
	e.judge(f, 0)
	e.now = e.now.Add(24 * time.Hour)
	e.send(k, draft)
	e.send(k, f)
	e.cancel(k, f)
	expect("judged, sent in again and called back", 1, 1)
}

// Deleting what was judged changes no figure and no record.
func TestRule_VerdictsOutliveFolder(t *testing.T) {
	e := newEnv(t)
	boss, k := e.newStaff("admin"), e.newKol()
	f := e.kolFolder(k, "gone")
	e.addVideo(f, "v", 5)
	e.send(k, f)
	e.judge(f, 0)
	stats := func() string {
		t.Helper()
		return fmt.Sprint(e.staffDo("admin", boss, "GET", "/kols/"+k.id+"/stats?by=day", nil, http.StatusOK)["items"].([]any)[0])
	}
	before := stats()
	if !strings.Contains(before, "rejected:1") {
		t.Fatal(before)
	}
	e.kolDo(k, "DELETE", "/posts/"+f, nil, http.StatusNoContent)
	if after := stats(); after != before {
		t.Fatalf("figures %s, before %s", after, before)
	}
	v := e.desk("GET", "/verdicts?q="+k.account, nil, http.StatusOK)["items"].([]any)[0].(map[string]any)
	if v["folder_id"] != nil || v["folder"] != nil || v["text"] != "text" || v["reason"] != "画质差" {
		t.Fatalf("the record %v", v)
	}
	e.desk("GET", "/folders/"+f, nil, http.StatusNotFound)
}

// internet makes every named domain reach this server and all others dead.
func (e *env) internet(hosts ...string) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.h.ServeHTTP(w, r) }))
	old := http.DefaultTransport
	http.DefaultTransport = &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // cmd/admin tests what a bad certificate does
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if host, _, _ := net.SplitHostPort(addr); !slices.Contains(hosts, host) {
				return nil, &net.DNSError{Err: "no such host", Name: addr, IsNotFound: true}
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		},
	}
	e.t.Cleanup(func() { http.DefaultTransport = old; srv.Close() })
}

// AC106: one of the five values at a time, checked as the command does; a dead address changes nothing.
func TestAC106_DomainPage(t *testing.T) {
	e := newEnv(t)
	boss := e.newStaff("admin")
	show := func() string {
		t.Helper()
		var out []string
		for _, it := range e.staffDo("admin", boss, "GET", "/domains", nil, http.StatusOK)["items"].([]any) {
			it := it.(map[string]any)
			out = append(out, fmt.Sprint(it["key"], " ", it["now"], " ", it["spare"], " ", it["adopted"]))
		}
		return strings.Join(out, "\n")
	}
	want := func(drive, spareDrive, find, spareFind, static, mail, spareMail string, adopted ...bool) string {
		return fmt.Sprintf("drive %s [%s] %v\nfind %s [%s] %v\nstatic %s <nil> %v\nvideo %s <nil> %v\nmail %s [%s] %v",
			drive, spareDrive, adopted[0], find, spareFind, adopted[1], static, adopted[2], videoHost, adopted[3], mail, spareMail, adopted[4])
	}
	first := want(driveHost, driveHost2, findHost, findHost2, staticHost, helpMail, "help@example.org", true, true, true, true, true)
	if got := show(); got != first {
		t.Fatalf("domains\n%s, want\n%s", got, first)
	}
	set := func(key, to string, code int) string {
		t.Helper()
		return errCode(e.staffDo("admin", boss, "PUT", "/domains/"+key, map[string]string{"to": to}, code))
	}
	e.internet("static2.test")
	for _, c := range []struct {
		key, to, code string
		status        int
	}{
		{"drive", "drive-c.test", "INVALID_ARGUMENT", 400}, {"drive", "", "INVALID_ARGUMENT", 400}, {"find", "https://" + findHost2, "INVALID_ARGUMENT", 400},
		{"mail", "someone@example.com", "INVALID_ARGUMENT", 400}, {"static", "https://static2.test", "INVALID_ARGUMENT", 400}, {"backup", "x.test", "NOT_FOUND", 404},
		{"drive", driveHost2, "NOT_REACHABLE", 409}, {"find", findHost2, "NOT_REACHABLE", 409}, {"video", "dead.test", "NOT_REACHABLE", 409},
	} {
		if got := set(c.key, c.to, c.status); got != c.code {
			t.Errorf("%s to %q: %s, want %s", c.key, c.to, got, c.code)
		}
	}
	if got := show(); got != first {
		t.Fatalf("after nothing but refusals\n%s", got)
	}
	e.internet("static2.test", driveHost2, findHost2)
	set("static", "Static2.test", http.StatusNoContent)
	set("drive", driveHost2, http.StatusNoContent)
	set("mail", "help@example.org", http.StatusNoContent)
	if got, want := show(), want(driveHost2, driveHost, findHost, findHost2, "static2.test", "help@example.org", helpMail, false, true, false, true, false); got != want {
		t.Fatalf("before the service has looked\n%s, want\n%s", got, want)
	}
	if err := e.domains.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	set("find", findHost2, http.StatusNoContent)
	if err := e.domains.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := show(), want(driveHost2, driveHost, findHost2, findHost, "static2.test", "help@example.org", helpMail, true, true, true, true, true); got != want {
		t.Fatalf("after it has\n%s, want\n%s", got, want)
	}
	lines := func() string { return e.text(`SELECT COUNT(*) FROM logs WHERE staff_id = ?`, boss.id) }
	before := lines()
	if set("find", findHost2, http.StatusNoContent); lines() != before {
		t.Fatal("a line about a change that was none")
	}
	if got := e.staffDo("review", boss, "GET", "/queue", nil, http.StatusUnauthorized); got == nil {
		t.Fatal("no answer")
	}
	if find := e.desk("GET", "/queue", nil, http.StatusOK)["find"]; find != "https://"+findHost2 {
		t.Fatalf("the desk frames %v", find)
	}
}

// AC107: what is done in the two offices is in one book, one line each, and what fails is not.
func TestAC107_LogWithWrite(t *testing.T) {
	e := newEnv(t)
	boss, k := e.newStaff("admin"), e.newKol()
	reviewer := e.newStaff("review")
	f, g := e.kolFolder(k, "《书》"), e.published(k)
	v := e.addVideo(g, "片子", 3)
	e.addVideo(f, "v", 5)
	e.send(k, f)
	e.internet("static2.test")
	newest := func() (n int, line string) {
		t.Helper()
		n = int(e.parseUint(e.text(`SELECT COUNT(*) FROM logs`)))
		it := e.staffDo("admin", boss, "GET", "/log?limit=1", nil, http.StatusOK)["items"].([]any)[0].(map[string]any)
		if it["at"] != rfc(e.now) {
			t.Fatalf("at %v", it)
		}
		return n, fmt.Sprint(it["who"], " ", it["what"])
	}
	kol := "KOL " + k.account
	var secrets []string
	e.staffDo("admin", boss, "POST", "/kols/"+k.id+"/avatar-upload", nil, http.StatusOK) // so that there is a line
	version := func(folder string) any { return e.item(folder)["version"] }
	for _, c := range []struct {
		s            staffAccount
		method, path string
		body         func() any
		want         int
		line         string
	}{
		{boss, "POST", "/kols", func() any { return map[string]any{"account": k.account + "b", "name": "小明"} }, 201, "创建 KOL 小明（" + k.account + "b）"},
		{boss, "POST", "/kols", func() any { return map[string]any{"account": k.account + "b", "name": "小明"} }, 409, ""},
		{boss, "PATCH", "/kols/" + k.id, func() any { return map[string]any{"name": kol, "bio": "", "fans_base": 5} }, 200, "修改 KOL " + kol + " 的资料，冷启动粉丝 5"},
		{boss, "PATCH", "/kols/999999999", func() any { return map[string]any{"name": "x", "bio": "", "fans_base": 5} }, 404, ""},
		{boss, "POST", "/kols/" + k.id + "/avatar-upload", nil, 200, "上传 KOL " + kol + " 的新头像"},
		{boss, "POST", "/kols/999999999/avatar-upload", nil, 404, ""},
		{boss, "POST", "/kols/" + k.id + "/reset", nil, 200, "重置 KOL " + kol + " 的密码和二步验证"},
		{boss, "POST", "/kols/999999999/reset", nil, 404, ""},
		{boss, "POST", "/reviewers", func() any { return map[string]any{"account": k.account, "name": "小红"} }, 201, "创建审核员 小红（" + k.account + "）"},
		{boss, "POST", "/reviewers", func() any { return map[string]any{"account": k.account, "name": "小红"} }, 409, ""},
		{boss, "POST", "/reviewers/" + reviewer.id + "/reset", nil, 200, "重置审核员 " + reviewer.name + " 的密码和二步验证"},
		{boss, "PUT", "/domains/static", func() any { return map[string]any{"to": "static2.test"} }, 204, "换域名：图片换成 static2.test"},
		{boss, "PUT", "/domains/static", func() any { return map[string]any{"to": "dead.test"} }, 409, ""},
		{e.reviewer, "PUT", "/queue/" + f, func() any { return map[string]any{"version": version(f), "grade": 0, "reason": "画质差"} }, 204, "审核 " + kol + " 的《《书》》：不通过（画质差）"},
		{e.reviewer, "PUT", "/queue/" + f, func() any { return map[string]any{"version": version(f), "grade": 1} }, 409, ""},
		{e.reviewer, "POST", "/folders/" + f + "/again", func() any { return map[string]any{"version": version(f)} }, 204, "放回待审核 " + kol + " 的《《书》》"},
		{e.reviewer, "POST", "/folders/" + f + "/again", func() any { return map[string]any{"version": version(f)} }, 409, ""},
		{e.reviewer, "PUT", "/queue/" + f, func() any { return map[string]any{"version": version(f), "grade": 1} }, 204, "审核 " + kol + " 的《《书》》：顶级"},
		{e.reviewer, "PUT", "/folders/" + g + "/verdict", func() any { return map[string]any{"version": version(g), "grade": 2} }, 204, "改等级 " + kol + " 的《f》：人上人"},
		{e.reviewer, "PUT", "/folders/" + g + "/verdict", func() any { return map[string]any{"version": "old", "grade": 3} }, 409, ""},
		{e.reviewer, "PUT", "/videos/" + v + "/verdict", func() any { return map[string]any{"reason": "x"} }, 204, "单个视频 " + kol + " 的《f》里的《片子》：不通过（x）"},
		{e.reviewer, "PUT", "/videos/" + v + "/verdict", func() any { return map[string]any{"reason": "x"} }, 409, ""},
		{e.reviewer, "PUT", "/videos/" + v + "/verdict", func() any { return map[string]any{"reason": nil} }, 204, "单个视频 " + kol + " 的《f》里的《片子》：恢复"},
		{e.reviewer, "PUT", "/folders/" + g + "/verdict", func() any { return map[string]any{"version": version(g), "grade": 0, "reason": "y"} }, 204, "下架 " + kol + " 的《f》：不通过（y）"},
		{e.reviewer, "PUT", "/folders/" + g + "/verdict", func() any { return map[string]any{"version": version(g), "grade": 3} }, 204, "恢复 " + kol + " 的《f》：NPC"},
		{boss, "PUT", "/kols/" + k.id + "/stopped", func() any { return map[string]any{"stopped": true, "hide_posts": true} }, 204, "停用 KOL " + kol + "（同时隐藏帖子）"},
		{boss, "POST", "/kols/" + k.id + "/reset", nil, 409, ""},
		{boss, "PUT", "/kols/" + k.id + "/stopped", func() any { return map[string]any{"stopped": false} }, 204, "恢复 KOL " + kol},
		{boss, "PUT", "/reviewers/" + reviewer.id + "/stopped", func() any { return map[string]any{"stopped": true} }, 204, "停用审核员 " + reviewer.name},
		{boss, "PUT", "/reviewers/" + reviewer.id + "/stopped", func() any { return map[string]any{"stopped": false} }, 204, "恢复审核员 " + reviewer.name},
	} {
		office := "review"
		var body any
		if c.body != nil {
			body = c.body()
		}
		if c.s.id == boss.id {
			office = "admin"
		} else {
			c.s = e.reviewer // sat down with the first version read above
		}
		e.now = e.now.Add(time.Second)
		before := e.text(`SELECT COUNT(*) FROM logs`)
		out := e.staffDo(office, c.s, c.method, c.path, body, c.want)
		if p, ok := out["password"].(string); ok {
			secrets = append(secrets, p)
		}
		if c.line == "" {
			if after := e.text(`SELECT COUNT(*) FROM logs`); after != before {
				t.Errorf("%s %s failed, and %s lines became %s", c.method, c.path, before, after)
			}
			continue
		}
		if n, line := newest(); fmt.Sprint(n-1) != before || line != c.s.name+" "+c.line {
			t.Errorf("%s %s: %s lines became %d, the last\n%s, want\n%s", c.method, c.path, before, n, line, c.s.name+" "+c.line)
		}
	}
	all := fmt.Sprint(e.staffDo("admin", boss, "GET", "/log?limit=100", nil, http.StatusOK))
	for _, s := range append(secrets, boss.token, e.reviewer.token) {
		if strings.Contains(all, s) {
			t.Errorf("%s is in the log", s)
		}
	}
	if len(secrets) != 4 {
		t.Errorf("%d passwords", len(secrets))
	}
	for query, want := range map[string]int{"小红": 1, e.reviewer.name: 9, k.account + "b": 1, k.account + "%25": 0} {
		if got := len(e.staffDo("admin", boss, "GET", "/log?limit=100&q="+query, nil, http.StatusOK)["items"].([]any)); got != want {
			t.Errorf("%q found %d lines, want %d", query, got, want)
		}
	}
}

// The transcoder opens files from outside. Whoever breaks into it reads no password, no secret of a phone and no verdict,
// and deletes nothing. All other tests with a transcoder show that the rights it has are enough.
func TestRule_TranscoderGrants(t *testing.T) {
	we := newWorkerEnv(t)
	for _, q := range []string{
		`SELECT password_hash FROM kols`, `SELECT totp_secret FROM kols`, `SELECT * FROM kols`, `UPDATE kols SET stopped = 1`, `DELETE FROM posts`, `DELETE FROM videos`,
		`INSERT INTO posts (kol_id) VALUES (1)`, `SELECT 1 FROM staff`, `SELECT 1 FROM verdicts`, `SELECT 1 FROM logs`, `SELECT 1 FROM users`, `SELECT 1 FROM domains`,
	} {
		if _, err := we.db.Exec(q); err == nil || !strings.Contains(err.Error(), "denied") {
			t.Errorf("%s: %v", q, err)
		}
	}
}
