package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

func hostOf(t *testing.T, address any) string {
	t.Helper()
	s, _ := address.(string)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		t.Fatalf("not an https address: %v", address)
	}
	return u.Host
}

// AC78: a new find, static, video and help mailbox are in every answer after the next look at the table, without a
// restart: e.h stays the server it was.
func TestAC78_SwitchFindStaticVideoMail(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(2)
	k := e.newKol()
	folder := e.exec(`INSERT INTO folders (kol_id, name, created_at) VALUES (?, 'f', ?)`, k.id, e.now)
	e.exec(`UPDATE kols SET avatar_key = 'aabbccddeeff0011' WHERE id = ?`, k.id)
	e.exec(`INSERT INTO user_saves (user_id, folder_id, saved_at, seen_at) VALUES (?, ?, ?, ?)`, u.id, folder, e.now, e.now)
	check := func(find, static, video, mail string) {
		t.Helper()
		_, out := e.do(call{method: "GET", path: "/api/v1/domains"})
		raw, err := sign.OpenList(&e.domains.Key.PublicKey, out["list"].(string))
		if err != nil || out["find"] != "https://"+find || !strings.Contains(string(raw), `"mail":"`+mail+`"`) {
			t.Fatalf("GET /domains = %v, list %s, %v; want find %s and mail %s", out, raw, err, find, mail)
		}
		// The addresses of pictures in all three APIs, and of the segments.
		_, onFind := e.do(call{host: find, method: "GET", path: "/api/v1/kols/" + k.id})
		_, onKol := e.do(call{method: "GET", path: "/api/v1/kol/me", token: k.token})
		_, onDrive := e.do(call{method: "GET", path: "/api/v1/folders/" + fmt.Sprint(folder), token: u.token})
		for _, a := range []any{onFind["avatar_url"], onKol["avatar_url"], onDrive["kol"].(map[string]any)["avatar_url"]} {
			if hostOf(t, a) != static {
				t.Fatalf("picture at %v, want it on %s", a, static)
			}
		}
		for _, s := range segmentsOf(e.fetch(e.playURL(u.token, v)).Body.String()) {
			if hostOf(t, s) != video {
				t.Fatalf("segment at %s, want it on %s", s, video)
			}
		}
	}
	check(findHost, staticHost, videoHost, helpMail)
	e.useDomains(domains.Row{Drive: driveHost, Find: findHost2, Static: "static-b.test", Video: "video-b.test", Mail: "help@example.org"}, false)
	check(findHost2, "static-b.test", "video-b.test", "help@example.org")
}

// AC79: during a switch people are on both drives. Which one is current makes no difference to either.
func TestAC79_BothDrivesWork(t *testing.T) {
	e := newEnv(t)
	u, v := e.savedVideo(2)
	for _, current := range []string{driveHost, driveHost2} {
		e.useDomains(domains.Row{Drive: current, Find: findHost, Static: staticHost, Video: videoHost, Mail: helpMail}, false)
		for host, other := range map[string]string{driveHost: driveHost2, driveHost2: driveHost} {
			st, out := e.do(call{host: host, method: "GET", path: "/api/v1/videos/" + v + "/play", token: u.token, origin: "https://" + host})
			if st != http.StatusOK || hostOf(t, out["url"]) != host {
				t.Fatalf("/play on %s = %d %v, want an address on the same drive", host, st, out)
			}
			m3u8 := e.raw(call{host: host, method: "GET", path: strings.TrimPrefix(out["url"].(string), "https://"+host)}).Body.String()
			if key := keyURLOf(t, m3u8); hostOf(t, key) != host {
				t.Fatalf("key at %s, want it on %s", key, host)
			}
			if segs := segmentsOf(m3u8); len(segs) != 2 || hostOf(t, segs[0]) != videoHost {
				t.Fatalf("segments %v, want 2 on %s", segs, videoHost)
			}
			st, out = e.do(call{host: host, method: "GET", path: "/api/v1/me", token: u.token, origin: "https://" + other})
			expectErr(t, st, out, http.StatusForbidden, "FORBIDDEN_ORIGIN")
		}
	}
}

func TestRule_DomainsOpenToAnyOrigin(t *testing.T) {
	e := newEnv(t)
	for _, c := range []call{{host: driveHost, path: "/api/v1/domains"}, {host: driveHost2, path: "/api/v1/domains"}, {host: backupHost, path: "/list"}} {
		c.method = "GET"
		for _, origin := range []string{"", "null", "https://" + driveHost, "https://" + driveHost2, "https://evil.test"} {
			c.origin = origin
			w := e.raw(c)
			if w.Code != http.StatusOK || strings.Join(w.Header().Values("Access-Control-Allow-Origin"), ",") != "*" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("GET %s%s from %q = %d %v", c.host, c.path, origin, w.Code, w.Header())
			}
			if c.host == backupHost && (w.Body.String() != currentList(t, e) || w.Header().Get("Content-Type") != "text/plain; charset=utf-8") {
				t.Fatalf("GET /list = %q, %v", w.Body, w.Header())
			}
		}
		// The shell asks with plain GETs that need no preflight, so none is answered.
		c.method = "OPTIONS"
		st, out := e.do(c)
		expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	}
	_, out := e.do(call{method: "GET", path: "/api/v1/domains"})
	if len(out) != 3 || out["list"] != currentList(t, e) || out["key"] != sign.ListPublicKey(e.domains.Key) || out["find"] != "https://"+findHost {
		t.Fatalf("GET /domains = %v", out)
	}
	u := e.createUser()
	st, out := e.do(call{host: driveHost2, method: "GET", path: "/api/v1/me", token: u.token, origin: "https://" + driveHost})
	expectErr(t, st, out, http.StatusForbidden, "FORBIDDEN_ORIGIN")
}

func currentList(t *testing.T, e *env) string {
	t.Helper()
	r, err := e.domains.Store.Get(context.Background())
	if err != nil || r.List == "" {
		t.Fatalf("list in the table: %+v, %v", r, err)
	}
	return r.List
}
