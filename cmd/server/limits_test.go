package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Request bodies are capped (contract "响应和错误"): 4KB, and 32KB for a new post only, which must still
// take 2000 characters of text that JSON escapes to 12 bytes each.
func TestRule_RequestBodyLimits(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	overLimit := func(c call) {
		t.Helper()
		st, out := e.do(c)
		expectErr(t, st, out, http.StatusBadRequest, "INVALID_ARGUMENT")
		if out["error"].(map[string]any)["field"] != "body" {
			t.Fatalf("%s %s: %v, want field body", c.method, c.path, out)
		}
	}
	// 4KB on the user API and the KOL API alike; the largest valid profile edit, every character
	// \u-escaped (about 3.2KB), fits.
	pad := strings.Repeat("A", 4200)
	overLimit(call{method: "POST", path: "/api/v1/sessions", body: map[string]string{"recovery_code": pad}})
	overLimit(call{method: "POST", path: "/api/v1/kol/folders", token: k.token, body: map[string]string{"name": pad}})
	esc := func(s string, n int) string { return strings.Repeat(s, n) }
	e.kolDo(k, "PATCH", "/me", json.RawMessage(`{"name":"`+esc(`\u4e2d`, 32)+`","bio":"`+esc(`\u4e2d`, 500)+`"}`), http.StatusOK)

	newPost := func(folderID, escapedText string) call {
		return call{method: "POST", path: "/api/v1/kol/posts", token: k.token, body: json.RawMessage(
			`{"folder_id":"` + folderID + `","text":"` + escapedText + `","media_type":0,"media_count":0}`)}
	}
	st, out := e.do(newPost(e.kolFolder(k, "big"), esc(`\ud83d\ude00`, 2000))) // 24000 bytes of text
	if st != http.StatusCreated || out["post"].(map[string]any)["text"] != esc("😀", 2000) {
		t.Fatalf("2000 escaped characters = %d %v", st, out)
	}
	overLimit(newPost(e.kolFolder(k, "too big"), esc("a", 32<<10)))
}

// Bad KOL tokens spend the IP's 401 budget shared with the user API. Successful logins spend neither that
// budget nor the account's 5 failures.
func TestRule_KolRateLimitBudgets(t *testing.T) {
	e := newEnv(t)
	k := e.newKol()
	login := call{method: "POST", path: "/api/v1/kol/login", ip: "10.7.0.1", body: map[string]string{"account": k.account, "password": k.password}}
	var token string
	for i := range 31 {
		st, out := e.do(login)
		if st != http.StatusOK {
			t.Fatalf("successful login %d = %d %v", i+1, st, out)
		}
		token = out["token"].(string)
	}

	for range 15 {
		st, out := e.do(call{method: "GET", path: "/api/v1/kol/me", token: "bogus", ip: "10.7.0.2"})
		expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
		st, out = e.do(call{method: "GET", path: "/api/v1/me", token: "bogus", ip: "10.7.0.2"})
		expectErr(t, st, out, http.StatusUnauthorized, "UNAUTHENTICATED")
	}
	st, out := e.do(call{method: "GET", path: "/api/v1/kol/me", token: "bogus", ip: "10.7.0.2"})
	expectErr(t, st, out, http.StatusTooManyRequests, "RATE_LIMITED")
	if st, out := e.do(call{method: "GET", path: "/api/v1/kol/me", token: token, ip: "10.7.0.2"}); st != http.StatusOK {
		t.Fatalf("a valid KOL token must never be rate limited, got %d %v", st, out)
	}
}
