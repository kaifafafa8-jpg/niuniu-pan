package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media/mediatest"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

// Acceptance tests run against a real MySQL. TEST_MYSQL_DSN points at a server where the
// test may drop and recreate the niuniu_test database, e.g. root:test@tcp(127.0.0.1:3306)/
// There is no skip: without a database these tests fail.

const (
	driveHost   = "drive.test"
	driveHost2  = "drive-b.test" // answers as well, as every drive in DRIVE_HOSTS does
	backendHost = "backend.test"
	kolHost     = "kol.backend.test"
	findHost    = "find.test"
	findHost2   = "find-b.test"
	staticHost  = "static.test"
	videoHost   = "video.test"
	backupHost  = "backup.test"
	helpMail    = "help@example.com"
)

var (
	testContentKey = bytes.Repeat([]byte{9}, 32)
	testSignMaster = bytes.Repeat([]byte{7}, 32)
)

var testDB *sql.DB

// testCfg is testDB's connection config, for tests that need their own pool (see faultDB).
var testCfg *mysql.Config

func TestMain(m *testing.M) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "TEST_MYSQL_DSN is required (see README)")
		os.Exit(1)
	}
	root, err := sql.Open("mysql", dsn)
	if err == nil {
		_, err = root.Exec("DROP DATABASE IF EXISTS niuniu_test")
	}
	if err == nil {
		_, err = root.Exec("CREATE DATABASE niuniu_test CHARACTER SET utf8mb4")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cfg.DBName = "niuniu_test"
	testCfg = cfg
	if testDB, err = openDB(cfg.FormatDSN()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	root.Exec("DROP USER IF EXISTS " + workerName) // its password is no secret
	os.Exit(code)
}

// The API server's own account builds the tables of an empty database, with the rights the README gives it.
func TestAppGrantsRunTheMigrations(t *testing.T) {
	const name = "niuniu_test_app" // the database and the account
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	grant := regexp.MustCompile(`(?m)^GRANT (.*) ON niuniu\.\* TO app;`).FindStringSubmatch(string(readme))
	if grant == nil {
		t.Fatal("the README grants the account app nothing")
	}
	exec := func(queries ...string) {
		t.Helper()
		for _, q := range queries {
			if _, err := testDB.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	clear := []string{"DROP DATABASE IF EXISTS " + name, "DROP USER IF EXISTS " + name}
	exec(clear...)
	defer exec(clear...)
	exec("CREATE DATABASE "+name+" CHARACTER SET utf8mb4", "CREATE USER "+name+" IDENTIFIED BY 'x'", "GRANT "+grant[1]+" ON "+name+".* TO "+name)
	cfg := testCfg.Clone()
	cfg.User, cfg.Passwd, cfg.DBName = name, "x", name
	db, err := openDB(cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}

// env is one server instance with its own fake clock and fresh rate limiters.
type env struct {
	t      *testing.T
	now    time.Time
	h      http.Handler
	posts  *post.Store       // what the server writes posts with
	videos *mediatest.Bucket // the video bucket, as the API sees it
	static *mediatest.Bucket // the static bucket (avatars, covers, post media), shared with the transcoder
	// domains is what the API answers its addresses from; a test calls Refresh where the service polls.
	domains *domains.Handler
	// reviewer is who desk acts as.
	reviewer staffAccount
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), videos: mediatest.NewBucket(), static: mediatest.NewBucket()}
	e.videos.Now = func() time.Time { return e.now }
	e.static.Now = func() time.Time { return e.now }
	key, err := sign.ListKey(sign.Key(testSignMaster, "domains"))
	if err != nil {
		t.Fatal(err)
	}
	e.domains = &domains.Handler{Store: &domains.Store{DB: testDB}, Now: func() time.Time { return e.now }, Key: key,
		DriveHosts: []string{driveHost, driveHost2}, FindHosts: []string{findHost, findHost2}, Mails: []string{helpMail, "help@example.org"},
		Backups: [2]string{"https://" + backupHost + "/list", "https://bucket.test/list"}, Bucket: mediatest.NewBucket()}
	e.useDomains(domains.Row{Drive: driveHost, Find: findHost, Static: staticHost, Video: videoHost, Mail: helpMail}, true)
	e.serve(testDB)
	return e
}

// useDomains is "admin domain set" and the API's next look at the table.
func (e *env) useDomains(r domains.Row, clearList bool) {
	e.t.Helper()
	tx, err := testDB.Begin()
	if err == nil {
		defer tx.Rollback()
		err = domains.Set(context.Background(), tx, r, clearList)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err == nil {
		err = e.domains.Refresh(context.Background())
	}
	if err != nil {
		e.t.Fatal(err)
	}
}

// serve makes the API answer from db.
func (e *env) serve(db *sql.DB) {
	now := func() time.Time { return e.now }
	e.posts = &post.Store{DB: db, Now: now, Films: e.videos, Static: e.static}
	e.h = newServer(db, config{backendHost: backendHost, backupHosts: []string{backupHost}, domains: e.domains,
		videoAuthKey: "cdnkey", signMaster: testSignMaster, contentKey: testContentKey, videos: e.videos, static: e.static}, e.posts, now)
}

// objectOf is what an address on the static domain asks the CDN for: browsers keep the part behind "#".
func objectOf(address any) string {
	object, _, _ := strings.Cut(strings.TrimPrefix(address.(string), "https://"+staticHost+"/"), "#")
	return object
}

// picture fetches what a picture's address points to and opens it as the pages do, with the key behind the
// "#". Nil when nothing is stored there.
func (e *env) picture(address any) []byte {
	e.t.Helper()
	object, stored := objectOf(address), e.static.Get(objectOf(address))
	_, key, _ := strings.Cut(address.(string), "#")
	k, err := hex.DecodeString(key)
	if err != nil || len(k) != 16 {
		e.t.Fatalf("%v carries no key", address)
	}
	if stored == nil {
		return nil
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		e.t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		e.t.Fatal(err)
	}
	img, err := aead.Open(nil, stored[:12], stored[12:], nil)
	if err != nil {
		e.t.Fatalf("%s does not open with the key in its address: %v", object, err)
	}
	return img
}

type call struct {
	host, method, path, token, origin, ip string
	body                                  any
}

func (e *env) do(c call) (int, map[string]any) {
	e.t.Helper()
	w := e.raw(c)
	var out map[string]any
	if w.Code == http.StatusNoContent && w.Body.Len() == 0 {
		return w.Code, nil
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		e.t.Fatalf("%s %s: non-JSON body %q", c.method, c.path, w.Body.String())
	}
	return w.Code, out
}

// raw is do without decoding, for tests that check headers.
func (e *env) raw(c call) *httptest.ResponseRecorder {
	e.t.Helper()
	if c.host == "" {
		c.host = driveHost
		for prefix, host := range map[string]string{"/api/v1/kol/": kolHost, "/api/v1/review/": reviewHost, "/api/v1/admin/": adminHost} {
			if strings.HasPrefix(c.path, prefix) {
				c.host = host
			}
		}
	}
	if c.ip == "" {
		c.ip = "10.0.0.1"
	}
	var body io.Reader
	if c.body != nil {
		b, _ := json.Marshal(c.body)
		body = bytes.NewReader(b)
	}
	r := httptest.NewRequest(c.method, "http://"+c.host+c.path, body)
	r.Header.Set("X-Real-IP", c.ip)
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.origin != "" {
		r.Header.Set("Origin", c.origin)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

type account struct {
	id, code, token string
}

func (e *env) createUser() account {
	e.t.Helper()
	st, out := e.do(call{method: "POST", path: "/api/v1/users"})
	if st != http.StatusCreated {
		e.t.Fatalf("POST /users = %d %v", st, out)
	}
	return account{
		id:    out["me"].(map[string]any)["id"].(string),
		code:  out["recovery_code"].(string),
		token: out["session_token"].(string),
	}
}

func (e *env) me(token string) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "GET", path: "/api/v1/me", token: token})
}

func (e *env) login(code string) (int, map[string]any) {
	e.t.Helper()
	return e.do(call{method: "POST", path: "/api/v1/sessions", body: map[string]string{"recovery_code": code}})
}

func errCode(out map[string]any) string {
	if e, ok := out["error"].(map[string]any); ok {
		return e["code"].(string)
	}
	return ""
}

func expectErr(t *testing.T, st int, out map[string]any, wantStatus int, wantCode string) {
	t.Helper()
	if st != wantStatus || errCode(out) != wantCode {
		t.Fatalf("got %d %v, want %d %s", st, out, wantStatus, wantCode)
	}
}

func TestAC01_FirstOpenCreatesUserAndLogsIn(t *testing.T) {
	e := newEnv(t)
	st, out := e.do(call{method: "POST", path: "/api/v1/users"})
	if st != http.StatusCreated {
		t.Fatalf("status %d", st)
	}
	me := out["me"].(map[string]any)
	if me["is_member"] != false || me["member_days_left"] != 0.0 || me["member_expires_at"] != nil {
		t.Fatalf("new user must not be a member: %v", me)
	}
	id := me["id"].(string)
	if !strings.HasPrefix(me["discover_token"].(string), id+".") {
		t.Fatalf("discover_token %v must be uid.signature", me["discover_token"])
	}
	st, got := e.me(out["session_token"].(string))
	if st != http.StatusOK || got["id"] != id {
		t.Fatalf("GET /me with new token = %d %v, want id %s", st, got, id)
	}
}

func TestAC04_SwitchUserWithRecoveryCode(t *testing.T) {
	e := newEnv(t)
	a, b := e.createUser(), e.createUser()

	// Typed sloppily: lower case, spaces instead of dashes.
	sloppy := strings.ToLower(strings.ReplaceAll(a.code, "-", " "))
	st, out := e.login(sloppy)
	if st != http.StatusOK || out["me"].(map[string]any)["id"] != a.id {
		t.Fatalf("login with A's code = %d %v", st, out)
	}
	if st, got := e.me(out["session_token"].(string)); st != http.StatusOK || got["id"] != a.id {
		t.Fatalf("new token must resolve to A, got %d %v", st, got)
	}

	st, out = e.login("0000-0000-0000-0000")
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	if st, got := e.me(b.token); st != http.StatusOK || got["id"] != b.id {
		t.Fatalf("failed switch must leave B's session intact, got %d %v", st, got)
	}
}

func TestAC05_BannedUserIsRejectedEverywhere(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	if _, err := testDB.Exec("UPDATE users SET status = 2 WHERE id = ?", u.id); err != nil {
		t.Fatal(err)
	}
	st, out := e.me(u.token)
	expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	st, out = e.login(u.code)
	expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	// A banned login must not rotate the session either.
	st, out = e.me(u.token)
	expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	for _, c := range []call{
		{method: "POST", path: "/api/v1/saves", body: map[string]string{"folder_id": "1"}},
		{method: "GET", path: "/api/v1/saves"},
		{method: "DELETE", path: "/api/v1/saves/1"},
		{method: "GET", path: "/api/v1/saves/1/videos"},
		{method: "PUT", path: "/api/v1/saves/1/pin"},
		{method: "DELETE", path: "/api/v1/saves/1/pin"},
		{method: "GET", path: "/api/v1/folders/1"},
		{method: "GET", path: "/api/v1/videos/1/play"},
	} {
		c.token = u.token
		st, out = e.do(c)
		expectErr(t, st, out, http.StatusForbidden, "USER_BANNED")
	}
}

func TestAC12_MembershipComesFromExpiryAndServerTime(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	setExpiry := func(at time.Time) {
		if _, err := testDB.Exec("UPDATE users SET member_expires_at = ? WHERE id = ?", at, u.id); err != nil {
			t.Fatal(err)
		}
	}
	check := func(wantMember bool, wantDays float64) {
		t.Helper()
		st, out := e.me(u.token)
		if st != http.StatusOK || out["is_member"] != wantMember || out["member_days_left"] != wantDays {
			t.Fatalf("got %d %v, want member=%v days=%v", st, out, wantMember, wantDays)
		}
	}

	exp := e.now.Add(36 * time.Hour)
	setExpiry(exp)
	check(true, 2)
	st, out := e.me(u.token)
	if st != http.StatusOK || out["member_expires_at"] != exp.Format(time.RFC3339) {
		t.Fatalf("member_expires_at = %v, want %s", out["member_expires_at"], exp.Format(time.RFC3339))
	}

	e.now = e.now.Add(13 * time.Hour) // 23h left
	check(true, 1)
	e.now = exp // expiry reached exactly: no longer a member
	check(false, 0)
}

// A line of main.go that registers a route, on a host for users or in one of the back offices, whose function says in
// which.
var (
	registration = regexp.MustCompile(`(?:\.Handle(?:Func)?|\bhandle)\(`)
	hostRoute    = regexp.MustCompile(`^\s*mux\.Handle(?:Func)?\("([A-Z]+) "\+(\w+)\+"([^"]+)"`)
	officeRoute  = regexp.MustCompile(`^\s*handle\("([A-Z]+)", "([^"]+)"`)
	inFunc       = regexp.MustCompile(`^func (\w+)`)
	pathParam    = regexp.MustCompile(`\{\w+\}`)
)

// AC26 for every route at once: the cases come from the registrations in main.go, so a route added later
// is covered without touching this test. The price is coupling to how main.go registers routes: a
// registration this parser cannot read fails the count check below. A route registered outside main.go is
// not seen at all. Every route of drive and the back offices except /hls/ of drive and /domains answers FORBIDDEN_ORIGIN to
// any other origin, the other drive domain and the other offices included, before the (bogus) token is looked at, and
// not to its own origin.
func TestAC26_EveryRouteRejectsForeignOrigin(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	hosts := map[string][]string{"driveHost": {driveHost, driveHost2}, "findHost": {findHost, findHost2}, "backupHost": {backupHost}}
	offices := map[string]string{"kol": kolHost, "review": reviewHost, "admin": adminHost}
	type route struct{ method, host, path string }
	var routes []route
	read, function := 0, ""
	for _, line := range strings.Split(string(src), "\n") {
		if m := inFunc.FindStringSubmatch(line); m != nil {
			function = m[1]
		}
		if m := hostRoute.FindStringSubmatch(line); m != nil {
			read++
			if hosts[m[2]] == nil {
				t.Fatalf("route %q on unknown host variable %s", line, m[2])
			}
			for _, host := range hosts[m[2]] {
				routes = append(routes, route{m[1], host, m[3]})
			}
		}
		if m := officeRoute.FindStringSubmatch(line); m != nil {
			read++
			for office, host := range offices {
				if function == "office" || function == office+"Routes" {
					routes = append(routes, route{m[1], host, "/api/v1/" + office + m[2]})
				}
			}
		}
	}
	// All registrations but the catch-all "/" and the two inside office must have been read, or a route would go untested.
	if n := len(registration.FindAllIndex(src, -1)) - 3; read != n || len(routes) < 76 {
		t.Fatalf("read %d of %d registrations in main.go, %d routes", read, n, len(routes))
	}
	e := newEnv(t)
	for _, r := range routes {
		path := pathParam.ReplaceAllString(r.path, "1")
		if r.host == findHost || r.host == findHost2 || r.host == backupHost || strings.HasPrefix(path, "/api/v1/hls/") || path == "/api/v1/domains" {
			// No Origin check on the find domain (same origin as its page), on /hls/ (rule 13) and on the two that
			// phones ask from other domains (TestRule_DomainsOpenToAnyOrigin).
			continue
		}
		own := "https://" + r.host
		for _, origin := range []string{"https://" + findHost, "https://" + driveHost, "https://" + driveHost2, "https://" + kolHost,
			"https://" + reviewHost, "https://" + adminHost, "http://" + r.host, own + ".evil.test", "null"} {
			if origin == own {
				continue
			}
			st, out := e.do(call{host: r.host, method: r.method, path: path, token: "bogus", origin: origin, body: map[string]any{}})
			if st != http.StatusForbidden || errCode(out) != "FORBIDDEN_ORIGIN" {
				t.Errorf("%s %s%s from %s = %d %v, want 403 FORBIDDEN_ORIGIN", r.method, r.host, path, origin, st, out)
			}
		}
		// From its own origin the request reaches the route: 401 for the bogus token, or what the route answers.
		if st, out := e.do(call{host: r.host, method: r.method, path: path, token: "bogus", origin: own, body: map[string]any{}}); st == http.StatusNotFound || errCode(out) == "FORBIDDEN_ORIGIN" {
			t.Errorf("%s %s%s from its own origin = %d %v", r.method, r.host, path, st, out)
		}
	}
	u := e.createUser()
	if st, _ := e.do(call{method: "GET", path: "/api/v1/me", token: u.token, origin: "https://" + driveHost}); st != http.StatusOK {
		t.Fatalf("same-origin request got %d", st)
	}
}

// The contract's order is whitelist -> Origin -> auth -> ban; each pair below pins one boundary.
func TestRule_MiddlewareOrder(t *testing.T) {
	e := newEnv(t)
	foreign := "https://" + findHost
	st, out := e.do(call{method: "GET", path: "/api/v1/nope", origin: foreign})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	st, out = e.do(call{method: "GET", path: "/api/v1/me", token: "bogus", origin: foreign})
	expectErr(t, st, out, http.StatusForbidden, "FORBIDDEN_ORIGIN")
}

func TestRule_SingleSession(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	st, out := e.login(u.code)
	if st != http.StatusOK {
		t.Fatalf("login %d %v", st, out)
	}
	newToken := out["session_token"].(string)

	st, out = e.me(u.token)
	expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	if st, _ := e.me(newToken); st != http.StatusOK {
		t.Fatalf("latest token got %d", st)
	}

	// The m3u8/key half: a play URL issued before the new login stops working; one issued after works.
	u2, v := e.savedVideo(3)
	oldM3u8 := e.playURL(u2.token, v)
	oldKey := keyURLOf(t, expectM3u8(t, e.fetch(oldM3u8), 3))
	st, out = e.login(u2.code)
	if st != http.StatusOK {
		t.Fatalf("login %d %v", st, out)
	}
	expectHLSErr(t, e.fetch(oldM3u8), http.StatusForbidden, "SIGNATURE_INVALID")
	expectHLSErr(t, e.fetch(oldKey), http.StatusForbidden, "SIGNATURE_INVALID")
	fresh := e.playURL(out["session_token"].(string), v)
	expectKey(t, e.fetch(keyURLOf(t, expectM3u8(t, e.fetch(fresh), 3))))
	// sid is signed: the old URLs with the new session's sid swapped in do not pass either.
	sid := mustQuery(t, fresh, "sid")
	expectHLSErr(t, e.fetch(setQuery(oldM3u8, "sid", sid)), http.StatusForbidden, "SIGNATURE_INVALID")
	expectHLSErr(t, e.fetch(setQuery(oldKey, "sid", sid)), http.StatusForbidden, "SIGNATURE_INVALID")
}

func TestRule_HostWhitelist(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	for _, c := range []call{
		{host: findHost, method: "GET", path: "/api/v1/me", token: u.token},
		{host: findHost, method: "POST", path: "/api/v1/users"},
		{host: findHost, method: "GET", path: "/api/v1/saves", token: u.token},
		{host: findHost, method: "POST", path: "/api/v1/saves", token: u.token},
		{host: findHost, method: "GET", path: "/api/v1/videos/1/play", token: u.token},
		{host: findHost, method: "GET", path: "/api/v1/hls/1.m3u8"},
		{method: "POST", path: "/api/v1/hls/1.m3u8"},
		{method: "GET", path: "/api/v1/hls/1/x.m3u8"},
		{host: "evil.test", method: "GET", path: "/api/v1/me", token: u.token},
		{method: "GET", path: "/api/v1/nope", token: u.token},
		{method: "GET", path: "/api/v1/users"},
		{method: "GET", path: "/api/v1//me", token: u.token},
		{method: "GET", path: "/api/v1/me/", token: u.token},
		{method: "GET", path: "/api/v1/x/../me", token: u.token},
		// M5: discover routes exist only on the find domain, and only they do.
		{method: "GET", path: "/api/v1/feed"},
		{method: "GET", path: "/api/v1/kols/1"},
		{method: "PUT", path: "/api/v1/kols/1/follow"},
		{method: "GET", path: "/api/v1/follows"},
		{host: findHost, method: "GET", path: "/api/v1/kol/posts"},
		{host: findHost, method: "POST", path: "/api/v1/kol/login"},
		{host: findHost, method: "DELETE", path: "/api/v1/saves/1", token: u.token},
		{host: findHost, method: "PUT", path: "/api/v1/saves/1/pin", token: u.token},
		{host: findHost, method: "GET", path: "/api/v1/folders/1", token: u.token},
		{host: findHost, method: "POST", path: "/api/v1/sessions"},
		{host: findHost, method: "POST", path: "/api/v1/feed"},
		{host: findHost, method: "POST", path: "/api/v1/kols/1/follow"},
		{host: findHost, method: "GET", path: "/api/v1/kols/1/follow"},
		{host: findHost, method: "GET", path: "/api/v1/feed/"},
		{host: findHost, method: "GET", path: "/api/v1/nope"},
		{host: staticHost, method: "GET", path: "/api/v1/feed"},
		// v1.3: the KOL API lives only on the KOL host, and nothing else does.
		{host: driveHost, method: "POST", path: "/api/v1/kol/login"},
		{host: driveHost, method: "GET", path: "/api/v1/kol/me"},
		{host: kolHost, method: "GET", path: "/api/v1/me", token: u.token},
		{host: kolHost, method: "POST", path: "/api/v1/users"},
		{host: kolHost, method: "GET", path: "/api/v1/feed"},
		{host: kolHost, method: "GET", path: "/api/v1/hls/1.m3u8"},
		// v1.11: the back office moved off the drive domain, and its own domain holds nothing by itself.
		{host: "kol." + driveHost, method: "GET", path: "/api/v1/kol/me"},
		{host: "kol." + driveHost, method: "POST", path: "/api/v1/kol/login"},
		{host: backendHost, method: "GET", path: "/api/v1/kol/me"},
		{host: backendHost, method: "GET", path: "/api/v1/me", token: u.token},
		{host: "upload." + backendHost, method: "GET", path: "/api/v1/kol/me"},
		// v1.13: neither of the other two offices answers anywhere but on its own domain, nor to another office's paths.
		{host: driveHost, method: "GET", path: "/api/v1/review/queue"},
		{host: findHost, method: "POST", path: "/api/v1/review/login"},
		{host: kolHost, method: "GET", path: "/api/v1/review/queue"},
		{host: adminHost, method: "GET", path: "/api/v1/review/queue"},
		{host: backendHost, method: "POST", path: "/api/v1/admin/login"},
		{host: driveHost, method: "POST", path: "/api/v1/admin/login"},
		{host: findHost, method: "GET", path: "/api/v1/admin/kols"},
		{host: kolHost, method: "GET", path: "/api/v1/admin/kols"},
		{host: reviewHost, method: "GET", path: "/api/v1/admin/kols"},
		{host: reviewHost, method: "GET", path: "/api/v1/kol/me"},
		// v1.10: orders are only written down in the contract; no host serves them yet.
		{host: driveHost, method: "POST", path: "/api/v1/orders", token: u.token},
		{host: driveHost, method: "GET", path: "/api/v1/orders/1", token: u.token},
		{host: findHost, method: "POST", path: "/api/v1/orders", token: u.token},
		{host: findHost, method: "GET", path: "/api/v1/orders/1", token: u.token},
		{host: kolHost, method: "POST", path: "/api/v1/orders", token: u.token},
		{host: kolHost, method: "GET", path: "/api/v1/orders/1", token: u.token},
		// v1.17: what is bought is the drive's.
		{host: findHost, method: "GET", path: "/api/v1/purchases", token: u.token},
		{host: findHost, method: "PUT", path: "/api/v1/purchases/1/pin", token: u.token},
		{host: driveHost, method: "DELETE", path: "/api/v1/purchases/1", token: u.token},
		{host: driveHost, method: "GET", path: "/api/v1/kol/paid", token: u.token},
		// v1.12: the backup domain has /list and nothing else, and no other domain has it. static, video and a
		// drive outside DRIVE_HOSTS are other people's as far as this service goes.
		{host: driveHost, method: "GET", path: "/list"},
		{host: findHost, method: "GET", path: "/list"},
		{host: kolHost, method: "GET", path: "/list"},
		{host: findHost, method: "GET", path: "/api/v1/domains"},
		{host: kolHost, method: "GET", path: "/api/v1/domains"},
		{host: backupHost, method: "GET", path: "/"},
		{host: backupHost, method: "POST", path: "/list"},
		{host: backupHost, method: "GET", path: "/api/v1/domains"},
		{host: backupHost, method: "GET", path: "/api/v1/me", token: u.token},
		{host: backupHost, method: "GET", path: "/api/v1/feed"},
		{host: videoHost, method: "GET", path: "/list"},
		{host: "drive-c.test", method: "GET", path: "/api/v1/domains"},
		{host: driveHost2, method: "GET", path: "/api/v1/feed"},
		{host: findHost2, method: "GET", path: "/api/v1/me", token: u.token},
	} {
		st, out := e.do(c)
		if st != http.StatusNotFound || errCode(out) != "NOT_FOUND" {
			t.Fatalf("%s %s%s = %d %v, want 404", c.method, c.host, c.path, st, out)
		}
	}
	// The other find has what the first one has; TestAC26 goes through the routes of both drives.
	k := e.newKol()
	for _, c := range []call{
		{method: "GET", path: "/api/v1/feed"}, {method: "GET", path: "/api/v1/follows", token: "bogus"}, {method: "GET", path: "/api/v1/kols/" + k.id},
		{method: "PUT", path: "/api/v1/kols/" + k.id + "/follow", token: "bogus"}, {method: "DELETE", path: "/api/v1/kols/" + k.id + "/follow", token: "bogus"},
	} {
		first, second := c, c
		first.host, second.host = findHost, findHost2
		a, b := e.raw(first), e.raw(second)
		if a.Code == http.StatusNotFound || a.Code != b.Code || a.Body.String() != b.Body.String() {
			t.Fatalf("%s %s: %d %s on the first find, %d %s on the second", c.method, c.path, a.Code, a.Body, b.Code, b.Body)
		}
	}
}

func TestRule_RateLimitFailedAuthPerIP(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	// Every source of 401 shares one budget: bad tokens, a token without the Bearer scheme, failed logins.
	for i := range 10 {
		st, out := e.me(fmt.Sprintf("bogus-%d", i))
		expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
		r := httptest.NewRequest("GET", "http://"+driveHost+"/api/v1/me", nil)
		r.Header.Set("X-Real-IP", "10.0.0.1")
		r.Header.Set("Authorization", u.token)
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("token without Bearer scheme got %d", w.Code)
		}
		st, out = e.login("0000-0000-0000-0000")
		expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	}
	st, out := e.me("bogus")
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	st, out = e.login(u.code) // even a correct recovery code is blocked from this IP
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	if st, _ := e.me(u.token); st != http.StatusOK {
		t.Fatalf("a valid token must never be rate limited, got %d", st)
	}
	if st, _ := e.do(call{method: "GET", path: "/api/v1/me", token: "bogus", ip: "10.0.0.2"}); st != http.StatusUnauthorized {
		t.Fatalf("another IP must not be affected, got %d", st)
	}

	e.now = e.now.Add(time.Minute)
	if st, _ := e.login(u.code); st != http.StatusOK {
		t.Fatalf("limit must reset after the window, got %d", st)
	}
}

func TestRule_RateLimitCreateUserPerIP(t *testing.T) {
	e := newEnv(t)
	for range 200 {
		e.createUser()
	}
	st, out := e.do(call{method: "POST", path: "/api/v1/users"})
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	if st, _ := e.do(call{method: "POST", path: "/api/v1/users", ip: "10.0.0.2"}); st != http.StatusCreated {
		t.Fatalf("another IP must not be affected, got %d", st)
	}
}

func TestRule_RateLimitHoldsUnderConcurrency(t *testing.T) {
	e := newEnv(t)
	const n = 100
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("POST", "http://"+driveHost+"/api/v1/sessions",
				strings.NewReader(`{"recovery_code":"0000-0000-0000-0000"}`))
			r.Header.Set("X-Real-IP", "10.0.0.9")
			w := httptest.NewRecorder()
			e.h.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	wg.Wait()
	close(codes)
	count := map[int]int{}
	for c := range codes {
		count[c]++
	}
	if count[http.StatusUnauthorized] != 30 || count[http.StatusTooManyRequests] != n-30 {
		t.Fatalf("got %v, want exactly 30 x 401 and %d x 429", count, n-30)
	}
}

// The /play half of AC15 belongs to M3; here the admin path (same store function) takes effect on the next request.
func TestAC15_ExpiryChangeAppliesToNextRequest(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	id, _ := strconv.ParseUint(u.id, 10, 64)
	s := &user.Store{DB: testDB}
	if err := s.SetExpiry(context.Background(), id, e.now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if st, out := e.me(u.token); st != http.StatusOK || out["is_member"] != true || out["member_days_left"] != 2.0 {
		t.Fatalf("after set-expiry: %d %v", st, out)
	}
	if err := s.SetExpiry(context.Background(), id, e.now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if st, out := e.me(u.token); st != http.StatusOK || out["is_member"] != false || out["member_days_left"] != 0.0 {
		t.Fatalf("after moving expiry to the past: %d %v", st, out)
	}
}
