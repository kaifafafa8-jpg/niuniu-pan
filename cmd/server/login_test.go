package main

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

// The login the three back offices share (contract "后台登录").

var offices = []string{"kol", "review", "admin"}

// member is somebody at the login page of one office.
type member struct {
	e                                 *env
	office, id, account, password, ip string
	phone                             []byte // the secret in the authenticator, nil before it is bound
}

// newMember makes an account as the admin office, or the command on the server, does: it has a temporary password.
func (e *env) newMember(office string) *member {
	e.t.Helper()
	kolSeq++
	m := &member{e: e, office: office, account: fmt.Sprintf("m%d_%d", kolSeq, time.Now().UnixNano()%1e9), ip: fmt.Sprintf("10.20.%d.1", kolSeq%250)}
	tx, err := testDB.Begin()
	if err != nil {
		e.t.Fatal(err)
	}
	defer tx.Rollback()
	table := "staff"
	if office == "kol" {
		table = "kols"
		m.password, err = staff.CreateKol(context.Background(), tx, m.account, "somebody", 0, e.now)
	} else {
		m.password, err = staff.CreateStaff(context.Background(), tx, m.account, "somebody", office == "admin", e.now)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		e.t.Fatal(err)
	}
	m.id = e.text(`SELECT id FROM `+table+` WHERE account = ?`, m.account)
	return m
}

// step is one request of the login page; path is "", "/password" or "/code".
func (m *member) step(path string, body map[string]string) (int, map[string]any) {
	m.e.t.Helper()
	return m.e.do(call{method: "POST", path: "/api/v1/" + m.office + "/login" + path, body: body, ip: m.ip})
}

// enter gives the password, which must be right, and returns the ticket for the step it leads to.
func (m *member) enter(want string) string {
	m.e.t.Helper()
	st, out := m.step("", map[string]string{"account": m.account, "password": m.password})
	if st != http.StatusOK || out["step"] != want {
		m.e.t.Fatalf("%s login = %d %v, want the step %s", m.office, st, out, want)
	}
	return out["ticket"].(string)
}

// choose is the second step: a password of one's own. It puts the secret of the QR code on the phone.
func (m *member) choose(ticket, password string) string {
	m.e.t.Helper()
	st, out := m.step("/password", map[string]string{"ticket": ticket, "password": password})
	if st != http.StatusOK || out["step"] != "bind" {
		m.e.t.Fatalf("%s password = %d %v", m.office, st, out)
	}
	qr, err := url.Parse(out["otpauth_url"].(string))
	if err != nil || qr.Scheme != "otpauth" || qr.Host != "totp" || !strings.HasSuffix(qr.Path, ":"+m.account) {
		m.e.t.Fatalf("QR code %v (%v)", out["otpauth_url"], err)
	}
	if m.phone, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(qr.Query().Get("secret")); err != nil {
		m.e.t.Fatal(err)
	}
	return out["ticket"].(string)
}

// code is what the phone shows, off steps of 30 seconds from now.
func (m *member) code(off int64) string {
	mac := hmac.New(sha1.New, m.phone)
	binary.Write(mac, binary.BigEndian, m.e.now.Unix()/30+off)
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[at:])&0x7fffffff%1000000)
}

// finish is the last step; the code must be right.
func (m *member) finish(ticket string) (token string) {
	m.e.t.Helper()
	st, out := m.step("/code", map[string]string{"ticket": ticket, "code": m.code(0)})
	if st != http.StatusOK {
		m.e.t.Fatalf("%s code = %d %v", m.office, st, out)
	}
	return out["token"].(string)
}

const ownPassword = "correct horse"

// begin is the whole first login.
func (m *member) begin() (token string) {
	m.e.t.Helper()
	ticket := m.choose(m.enter("password"), ownPassword)
	m.password = ownPassword
	return m.finish(ticket)
}

// again is any later login, half a minute on: a code counts once.
func (m *member) again() (token string) {
	m.e.t.Helper()
	m.e.now = m.e.now.Add(30 * time.Second)
	return m.finish(m.enter("code"))
}

// home is a request that needs the token, at any office.
func (e *env) home(office, token string) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "GET", path: map[string]string{"kol": "/api/v1/kol/me", "review": "/api/v1/review/queue", "admin": "/api/v1/admin/log"}[office], token: token})
}

func (e *env) expectIn(office, token string) {
	e.t.Helper()
	if st, out := e.home(office, token); st != http.StatusOK {
		e.t.Fatalf("%s with a good token = %d %v", office, st, out)
	}
}

func (e *env) expectOut(office, token string) {
	e.t.Helper()
	st, out := e.home(office, token)
	expectErr(e.t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
}

func TestAC16_KolLoginIsSeparateFromUsers(t *testing.T) {
	e := newEnv(t)
	m, u := e.newMember("kol"), e.createUser()
	token := m.begin()
	me := e.kolDo(kolAccount{token: token}, "GET", "/me", nil, http.StatusOK)
	if me["id"] != m.id || me["account"] != m.account {
		t.Fatalf("kol me = %v", me)
	}
	for _, office := range offices {
		e.expectOut(office, u.token)
	}
	st, out := e.me(token)
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")

	for _, body := range []map[string]string{
		{"account": m.account, "password": "wrong"},
		{"account": "no-such-account", "password": m.password},
		{"account": m.account},
		// Accounts match exactly: another spelling is another account, and there is none.
		{"account": strings.ToUpper(m.account), "password": m.password},
		{"account": m.account + " ", "password": m.password},
	} {
		st, out = e.do(call{method: "POST", path: "/api/v1/kol/login", body: body, ip: "10.9.0.1"})
		expectErr(t, st, out, http.StatusUnauthorized, "LOGIN_FAILED")
	}

	// D5: a new login ends the previous one.
	second := m.again()
	e.expectOut("kol", token)
	e.expectIn("kol", second)
	st, out = e.do(call{host: findHost, method: "GET", path: "/api/v1/kol/me", token: second})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

// AC82: the first login in each office, a break in the middle of it, and the logins after it.
func TestAC82_FirstLoginSetsPasswordAndPhone(t *testing.T) {
	for _, office := range offices {
		t.Run(office, func(t *testing.T) {
			e := newEnv(t)
			m := e.newMember(office)
			ticket := m.enter("password")
			for _, short := range []string{"", "eleven char", strings.Repeat("中", 25), m.password} { // 75 bytes; what the admin has read
				st, out := m.step("/password", map[string]string{"ticket": ticket, "password": short})
				expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
				if out["error"].(map[string]any)["field"] != "password" {
					t.Fatalf("%q: %v", short, out)
				}
			}
			m.choose(ticket, "a password that is lost")
			// The page is closed here: nothing of this has happened, the temporary password still opens the account.
			token := m.begin()
			e.expectIn(office, token)
			st, out := m.step("", map[string]string{"account": m.account, "password": "a password that is lost"})
			expectErr(t, st, out, http.StatusUnauthorized, "LOGIN_FAILED")
			e.expectIn(office, m.again())
		})
	}
}

// AC83: the code of the step before and of the one after count too, each once; the sixth try in ten minutes does not.
func TestAC83_CodesOfThePhone(t *testing.T) {
	e := newEnv(t)
	m := e.newMember("review")
	m.begin()
	e.now = e.now.Truncate(10 * time.Minute).Add(13 * time.Minute)
	try := func(off int64) (int, map[string]any) {
		t.Helper()
		return m.step("/code", map[string]string{"ticket": m.enter("code"), "code": m.code(off)})
	}
	for _, c := range []struct {
		off  int64
		good bool
	}{{-2, false}, {2, false}, {-1, true}, {-1, false}, {0, true}, {1, true}, {0, false}} {
		if st, out := try(c.off); c.good != (st == http.StatusOK) || !c.good && errCode(out) != "CODE_WRONG" {
			t.Fatalf("the code of step %d = %d %v, want it taken: %v", c.off, st, out, c.good)
		}
	}
	// Four were wrong. The fifth is the last one looked at, from whatever address, and the one that is told of: whoever
	// guesses may stop there and come back later.
	logs := captureLog(t)
	alerts := func() int { return strings.Count(logs.String(), "ALERT") }
	if alerts() != 0 {
		t.Fatalf("too soon: %s", logs)
	}
	e.now = e.now.Truncate(10 * time.Minute).Add(8 * time.Minute)
	try(2)
	if alerts() != 1 {
		t.Fatalf("after the fifth: %s", logs)
	}
	m.ip = "10.21.0.1"
	st, out := try(0)
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	e.now = e.now.Add(119 * time.Second)
	st, out = try(0)
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	// The ten minutes are those of the clock, not from the first or the fifth on.
	e.now = e.now.Add(time.Second)
	if st, out := try(0); st != http.StatusOK || alerts() != 1 {
		t.Fatalf("in the next ten minutes = %d %v, log %s", st, out, logs)
	}
}

// AC85: a stopped account is out at once and learns why, but only with the right password; afterwards it is as before.
func TestAC85_StoppedAccount(t *testing.T) {
	e := newEnv(t)
	boss := e.newStaff("admin")
	for office, path := range map[string]string{"kol": "/kols/", "review": "/reviewers/"} {
		m, fresh := e.newMember(office), e.newMember(office)
		token := m.begin()
		set := func(id string, stopped bool) {
			t.Helper()
			e.staffDo("admin", boss, "PUT", path+id+"/stopped", map[string]bool{"stopped": stopped}, http.StatusNoContent)
		}
		set(m.id, true)
		set(fresh.id, true)
		e.expectOut(office, token)
		for _, m := range []*member{m, fresh} {
			st, out := m.step("", map[string]string{"account": m.account, "password": m.password})
			expectErr(t, st, out, http.StatusForbidden, "ACCOUNT_DISABLED")
			st, out = m.step("", map[string]string{"account": m.account, "password": "wrong"})
			expectErr(t, st, out, http.StatusUnauthorized, "LOGIN_FAILED")
		}
		st, out := e.do(call{method: "POST", path: "/api/v1/admin" + path + m.id + "/reset", token: boss.token})
		expectErr(t, st, out, http.StatusConflict, "INVALID_STATE")
		set(m.id, false)
		set(fresh.id, false)
		e.expectOut(office, token) // the login does not come back by itself
		e.expectIn(office, m.again())
		e.expectIn(office, fresh.begin())
	}
}

// Two requests with the same code: one of them gets in.
func TestRule_CodeOnce(t *testing.T) {
	e := newEnv(t)
	m := e.newMember("admin")
	m.begin()
	e.now = e.now.Add(time.Minute)
	ticket := m.enter("code")
	var mu sync.Mutex
	var in []string
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			st, out := m.step("/code", map[string]string{"ticket": ticket, "code": m.code(0)})
			mu.Lock()
			defer mu.Unlock()
			if st == http.StatusOK {
				in = append(in, out["token"].(string))
			} else if st != http.StatusUnauthorized && st != http.StatusTooManyRequests {
				t.Errorf("the others = %d %v", st, out)
			}
		})
	}
	wg.Wait()
	if len(in) != 1 {
		t.Fatalf("%d logins with one code", len(in))
	}
	e.expectIn("admin", in[0])
}

func TestRule_TotpSecretSealed(t *testing.T) {
	e := newEnv(t)
	logs := captureLog(t)
	m, other := e.newMember("review"), e.newMember("review")
	m.begin()
	code := m.code(0)
	other.begin()
	stored := e.text(`SELECT totp_secret FROM staff WHERE id = ?`, m.id)
	shown := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(m.phone)
	if strings.Contains(stored, string(m.phone)) || strings.Contains(stored, shown) {
		t.Fatal("the database has the secret as it is")
	}
	// Somebody who can write to the database gives an account the phone of another one.
	e.exec(`UPDATE staff SET totp_secret = ? WHERE id = ?`, stored, other.id)
	e.now = e.now.Add(time.Minute)
	st, out := other.step("", map[string]string{"account": other.account, "password": other.password})
	expectErr(t, st, out, http.StatusInternalServerError, "INTERNAL")
	boss := e.newStaff("admin")
	for _, path := range []string{"/reviewers", "/log"} {
		if body := e.raw(call{method: "GET", path: "/api/v1/admin" + path, token: boss.token}).Body.String(); strings.Contains(body, shown) {
			t.Fatalf("%s has the secret", path)
		}
	}
	// Nor does the login tell it a second time.
	ticket := ""
	for _, c := range []struct {
		path string
		body func() map[string]string
	}{
		{"", func() map[string]string { return map[string]string{"account": m.account, "password": m.password} }},
		{"/code", func() map[string]string { return map[string]string{"ticket": ticket, "code": m.code(0)} }},
	} {
		w := e.raw(call{method: "POST", path: "/api/v1/review/login" + c.path, body: c.body()})
		if body := w.Body.String(); w.Code != http.StatusOK || strings.Contains(body, shown) || strings.Contains(body, "otpauth") {
			t.Fatalf("login%s = %d %s", c.path, w.Code, body)
		}
		var out map[string]string
		json.Unmarshal(w.Body.Bytes(), &out)
		ticket = cmp.Or(out["ticket"], ticket)
	}
	for _, secret := range []string{shown, m.password, "=" + code, "=" + m.code(0), `"` + code, ticket, string(m.phone)} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("%q is in the log", secret)
		}
	}
}

// A reset, a stop, or the end of its ten minutes ends a login at whatever step it is; until the phone is bound the
// account waits for its first login (AC84).
func TestAC84_ResetKillsTicket(t *testing.T) {
	e := newEnv(t)
	boss := e.newStaff("admin")
	m := e.newMember("review")
	state := func() any {
		t.Helper()
		for _, a := range e.staffDo("admin", boss, "GET", "/reviewers?limit=100", nil, http.StatusOK)["items"].([]any) {
			if a := a.(map[string]any); a["id"] == m.id {
				return a["state"]
			}
		}
		return nil
	}
	reset := func() {
		t.Helper()
		out := e.staffDo("admin", boss, "POST", "/reviewers/"+m.id+"/reset", nil, http.StatusOK)
		if out["account"] != m.account || out["url"] != "https://"+reviewHost || out["password"] == m.password {
			t.Fatalf("reset = %v", out)
		}
		m.password = out["password"].(string)
	}
	dead := func(path, ticket string) {
		t.Helper()
		st, out := m.step(path, map[string]string{"ticket": ticket, "password": ownPassword, "code": m.code(0)})
		expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	}

	bind := m.choose(m.enter("password"), ownPassword)
	if state() != 1.0 {
		t.Fatalf("state %v before the phone is bound, want 1", state())
	}
	dead("/password", bind) // the ticket of the third step does not do the second again
	reset()
	dead("/code", bind)
	// From before the reset too: the second step cannot know, the last one does.
	ticket := m.enter("password")
	reset()
	dead("/code", m.choose(ticket, ownPassword))
	token := m.begin()
	if state() != 2.0 {
		t.Fatalf("state %v after the first login, want 2", state())
	}

	e.now = e.now.Add(time.Minute)
	ticket = m.enter("code")
	reset()
	e.expectOut("review", token)
	dead("/code", ticket)
	if state() != 1.0 {
		t.Fatalf("state %v after a reset, want 1", state())
	}
	m.begin()

	e.now = e.now.Add(time.Minute)
	ticket = m.enter("code")
	for _, stopped := range []bool{true, false} {
		e.staffDo("admin", boss, "PUT", "/reviewers/"+m.id+"/stopped", map[string]bool{"stopped": stopped}, http.StatusNoContent)
		if stopped {
			dead("/code", ticket)
		}
	}

	ticket = m.enter("code")
	e.now = e.now.Add(10 * time.Minute)
	dead("/code", ticket)
	dead("/code", "no such ticket")
}

func TestRule_LoginLimits(t *testing.T) {
	e := newEnv(t)
	m := e.newMember("kol")
	m.begin()
	e.now = e.now.Add(time.Minute)
	try := func(ip, account, password string) (int, map[string]any) {
		t.Helper()
		return e.do(call{method: "POST", path: "/api/v1/kol/login", ip: ip, body: map[string]string{"account": account, "password": password}})
	}
	for _, account := range []string{m.account, "ghost"} { // a missing account is limited alike, so nothing tells which exist
		for range 5 {
			st, out := try("10.8.0.1", account, "x")
			expectErr(t, st, out, http.StatusUnauthorized, "LOGIN_FAILED")
		}
		st, out := try("10.8.0.1", account, m.password)
		expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	}
	// The limit is per account and IP.
	if st, out := try("10.8.0.2", m.account, m.password); st != http.StatusOK {
		t.Fatalf("another IP = %d %v", st, out)
	}
	e.now = e.now.Add(10 * time.Minute)
	if st, out := try("10.8.0.1", m.account, m.password); st != http.StatusOK {
		t.Fatalf("after the window = %d %v", st, out)
	}
	// Guesses sent at once cannot all slip under the limit.
	var wg sync.WaitGroup
	var mu sync.Mutex
	looked := 0
	for range 20 {
		wg.Go(func() {
			if st, _ := try("10.8.0.3", m.account, "x"); st == http.StatusUnauthorized {
				mu.Lock()
				looked++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if looked != 5 {
		t.Fatalf("%d guesses at once were looked at, want 5", looked)
	}
}

// Every 401 of an IP is from one budget, 30 a minute, whichever door it came to: the user API, a login, a token of any
// office. What is right costs nothing.
func TestRule_BackOfficeSharesTheIPBudget(t *testing.T) {
	e := newEnv(t)
	m := e.newMember("kol")
	token := m.begin()
	const ip = "10.7.0.2"
	m.ip = ip
	e.now = e.now.Truncate(time.Minute)
	for range 31 {
		m.enter("code") // all admins come from one address: their logins must not shut each other out
	}
	for n := range 30 {
		c := call{method: "GET", token: "bogus", ip: ip, path: []string{"/api/v1/me", "/api/v1/kol/me", "/api/v1/review/queue", "/api/v1/admin/log"}[n%4]}
		want := "UNAUTHENTICATED"
		if n >= 27 { // bcrypt is slow
			c = call{method: "POST", path: "/api/v1/kol/login", ip: ip, body: map[string]string{"account": fmt.Sprint("x", n), "password": "x"}}
			want = "LOGIN_FAILED"
		}
		st, out := e.do(c)
		expectErr(t, st, out, http.StatusUnauthorized, want)
	}
	for _, c := range []call{
		{method: "GET", path: "/api/v1/kol/me", token: "bogus", ip: ip},
		{method: "POST", path: "/api/v1/kol/login", ip: ip, body: map[string]string{"account": m.account, "password": m.password}},
		{method: "POST", path: "/api/v1/kol/login/code", ip: ip, body: map[string]string{"ticket": "x", "code": "x"}},
	} {
		st, out := e.do(c)
		expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	}
	if st, out := e.do(call{method: "GET", path: "/api/v1/kol/me", token: token, ip: ip}); st != http.StatusOK {
		t.Fatalf("a good token must never be limited, got %d %v", st, out)
	}
	e.now = e.now.Add(time.Minute)
	for range 40 { // no 401, so no end
		st, out := e.do(call{method: "POST", path: "/api/v1/kol/login", ip: ip, body: "no object"})
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
	}
	m.enter("code")
}

// AC86: a token is good in the office that gave it, and an account has one.
func TestAC86_TokenPerOffice(t *testing.T) {
	e := newEnv(t)
	boss, reviewer := e.newMember("admin"), e.newMember("review")
	tokens := map[string]string{"admin": boss.begin(), "review": reviewer.begin(), "kol": e.newKol().token}
	for at, token := range tokens {
		for _, office := range offices {
			if office == at {
				e.expectIn(office, token)
			} else {
				e.expectOut(office, token)
			}
		}
	}
	reviewer.office = "admin"
	st, out := reviewer.step("", map[string]string{"account": reviewer.account, "password": reviewer.password})
	expectErr(t, st, out, http.StatusUnauthorized, "LOGIN_FAILED")
	for _, m := range []*member{boss, reviewer} {
		m.office = "kol"
		st, out := m.step("", map[string]string{"account": m.account, "password": m.password})
		expectErr(t, st, out, http.StatusUnauthorized, "LOGIN_FAILED")
	}
	boss.office = "review"
	token := boss.again()
	e.expectIn("review", token)
	e.expectOut("admin", token)
	e.expectOut("admin", tokens["admin"])
	// Nor does a ticket change offices.
	e.now = e.now.Add(time.Minute)
	ticket := boss.enter("code")
	boss.office = "admin"
	st, out = boss.step("/code", map[string]string{"ticket": ticket, "code": boss.code(0)})
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
}

// A page of one back office cannot call another, nor can anybody else's page; uploads come from the two with an upload.
func TestRule_BackOfficeOrigin(t *testing.T) {
	we := newWorkerEnv(t)
	tokens := map[string]string{"kol": we.newKol().token, "review": we.newStaff("review").token, "admin": we.newStaff("admin").token}
	hosts := map[string]string{"kol": kolHost, "review": reviewHost, "admin": adminHost}
	path := map[string]string{"kol": "/api/v1/kol/me", "review": "/api/v1/review/queue", "admin": "/api/v1/admin/log"}
	for _, office := range offices {
		for _, host := range []string{kolHost, reviewHost, adminHost, driveHost, findHost, "evil.test"} {
			for _, c := range []call{
				{method: "GET", path: path[office], token: tokens[office]},
				{method: "POST", path: "/api/v1/" + office + "/login", body: map[string]string{}},
			} {
				c.origin = "https://" + host
				st, out := we.do(c)
				if refused := errCode(out) == "FORBIDDEN_ORIGIN" && st == http.StatusForbidden; refused == (host == hosts[office]) {
					t.Errorf("%s from %s = %d %v", c.path, host, st, out)
				}
			}
		}
	}
	for host, allowed := range map[string]bool{kolHost: true, adminHost: true, reviewHost: false, driveHost: false, "evil.test": false} {
		w := we.tus("OPTIONS", "/files/", map[string]string{"Origin": "https://" + host, "Access-Control-Request-Method": "POST"}, nil)
		if got := w.Header().Get("Access-Control-Allow-Origin"); (got == "https://"+host) != allowed || !allowed && got != "" {
			t.Errorf("upload from %s: Access-Control-Allow-Origin %q, want it allowed: %v", host, got, allowed)
		}
	}
}
