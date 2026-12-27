package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media/mediatest"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// internet stands in for every domain the command connects to: all names under example.com reach one TLS server,
// whose certificate is good for them, and so does wrong-cert.test, for which it is not. Any other name is dead.
func internet(t *testing.T, sites map[string]http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if site := sites[r.Host]; site != nil {
			site(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if !strings.HasSuffix(addr, ".example.com:443") && addr != "wrong-cert.test:443" {
			return nil, &net.DNSError{Err: "no such host", Name: addr, IsNotFound: true}
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}
	old := http.DefaultTransport
	http.DefaultTransport = tr
	t.Cleanup(func() { http.DefaultTransport = old })
}

const listURL = "https://bucket.example.com/list"

// newAPI is the API service's side of it: drive-a and drive-b are in its DRIVE_HOSTS, drive-c is not.
func newAPI(t *testing.T) (*domains.Handler, *mediatest.Bucket) {
	t.Helper()
	key, err := sign.ListKey(sign.Key(bytes.Repeat([]byte{7}, 32), "domains"))
	if err != nil {
		t.Fatal(err)
	}
	b := mediatest.NewBucket()
	return &domains.Handler{Store: &domains.Store{DB: testDB}, Now: time.Now, Key: key, Bucket: b,
		DriveHosts: []string{"drive-a.example.com", "drive-b.example.com"}, FindHosts: []string{"find-a.example.com", "find-b.example.com"},
		Mails: []string{"help@example.com", "help@example.org"}, Backups: [2]string{"https://backup.example.com/list", listURL}}, b
}

func sitesOf(api *domains.Handler, b *mediatest.Bucket) map[string]http.HandlerFunc {
	drive := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/domains" {
			http.NotFound(w, r)
			return
		}
		api.Domains(w, r)
	}
	find := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/feed" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"items":[]}`)
	}
	return map[string]http.HandlerFunc{
		"drive-a.example.com": drive, "drive-b.example.com": drive, "find-a.example.com": find, "find-b.example.com": find,
		"backup.example.com": api.List,
		"bucket.example.com": func(w http.ResponseWriter, r *http.Request) { w.Write(b.Get(strings.TrimPrefix(r.URL.Path, "/"))) },
		"moved.example.com": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://find-a.example.com/api/v1/feed", 302)
		},
		"other.example.com": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"list":"","key":"","find":""}`) },
	}
}

var firstRow = domains.Row{Drive: "drive-a.example.com", Find: "find-a.example.com", Static: "static-a.example.com", Video: "video-a.example.com", Mail: "help@example.com"}

func table(t *testing.T) domains.Row {
	t.Helper()
	r, err := (&domains.Store{DB: testDB}).Get(context.Background())
	if err != nil || r == nil {
		t.Fatalf("domains row: %v, %v", r, err)
	}
	return *r
}

func setRow(r domains.Row) error {
	tx, err := testDB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := domains.Set(context.Background(), tx, r, true); err != nil {
		return err
	}
	return tx.Commit()
}

// domainLines is what the log says of the domains, oldest first.
func domainLines(t *testing.T) (out []string) {
	t.Helper()
	rows, err := testDB.Query(`SELECT what FROM logs WHERE staff_id IS NULL AND what LIKE '换域名%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var what string
		if err := rows.Scan(&what); err != nil {
			t.Fatal(err)
		}
		out = append(out, what)
	}
	return out
}

func dropRow(t *testing.T) {
	t.Helper()
	if _, err := testDB.Exec("DELETE FROM domains"); err != nil {
		t.Fatal(err)
	}
}

// AC77 with the loops the API service runs, at their real pace: a new drive is in all three places after at most
// 10 seconds, and show says so.
func TestAC77_SwitchDrive(t *testing.T) {
	dropRow(t)
	api, bucket := newAPI(t)
	internet(t, sitesOf(api, bucket))
	mustAdmin(t, "domain", "set", "--drive", firstRow.Drive, "--find", firstRow.Find, "--static", firstRow.Static, "--video", firstRow.Video, "--mail", firstRow.Mail)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if err := api.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	go api.Publish(ctx)
	waitShow := func(max time.Duration) string {
		t.Helper()
		for start := time.Now(); ; time.Sleep(200 * time.Millisecond) {
			out, err := admin(t, "domain", "show")
			if err == nil {
				return out
			}
			if time.Since(start) > max {
				t.Fatalf("after %s show still says %v:\n%s", max, err, out)
			}
		}
	}
	first := table(t).List
	if out := waitShow(5 * time.Second); first == "" {
		if first = table(t).List; first == "" {
			t.Fatalf("no list although show is content:\n%s", out)
		}
	}

	lines := domainLines(t)
	mustAdmin(t, "domain", "set", "--drive", "drive-b.example.com")
	if got := domainLines(t); len(got) != len(lines)+1 || got[len(got)-1] != "换域名：网盘换成 drive-b.example.com" {
		t.Fatalf("the log says %v", got)
	}
	if out, err := admin(t, "domain", "show"); err == nil {
		t.Fatalf("show is content before the API service has taken the change over:\n%s", out)
	}
	go api.Poll(ctx)
	out := waitShow(11 * time.Second)
	want := firstRow
	want.Drive = "drive-b.example.com"
	got := table(t)
	list := got.List
	if got.List = ""; got != want || list == first {
		t.Fatalf("table %+v, list changed: %v", got, list != first)
	}
	for _, s := range []string{"https://drive-b.example.com", "https://backup.example.com/list", listURL, sign.ListPublicKey(api.Key), "help@example.com"} {
		if !strings.Contains(out, s) {
			t.Errorf("show does not name %s:\n%s", s, out)
		}
	}
	if string(bucket.Get("list")) != list {
		t.Fatal("the bucket holds another list")
	}
}

// show must fail wherever a phone could still be told something else than the table says.
func TestDomainShowFinds(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, sites map[string]http.HandlerFunc, b *mediatest.Bucket){
		"nothing": func(*testing.T, map[string]http.HandlerFunc, *mediatest.Bucket) {},
		"no row":  func(t *testing.T, _ map[string]http.HandlerFunc, _ *mediatest.Bucket) { dropRow(t) },
		"no list": func(t *testing.T, _ map[string]http.HandlerFunc, _ *mediatest.Bucket) {
			testDB.Exec("UPDATE domains SET list = ''")
		},
		"an old list in the bucket": func(_ *testing.T, _ map[string]http.HandlerFunc, b *mediatest.Bucket) {
			b.Seed("list", []byte("old"), time.Now())
		},
		"the backup domain down": func(_ *testing.T, sites map[string]http.HandlerFunc, _ *mediatest.Bucket) {
			delete(sites, "backup.example.com")
		},
		"the drive down": func(_ *testing.T, sites map[string]http.HandlerFunc, _ *mediatest.Bucket) {
			delete(sites, "drive-a.example.com")
		},
		"a drive not taken over": func(t *testing.T, _ map[string]http.HandlerFunc, _ *mediatest.Bucket) {
			testDB.Exec("UPDATE domains SET drive_host = 'drive-b.example.com'")
		},
		"a mail not taken over": func(t *testing.T, _ map[string]http.HandlerFunc, _ *mediatest.Bucket) {
			testDB.Exec("UPDATE domains SET mail = 'help@example.org'")
		},
		"a find not taken over": func(t *testing.T, _ map[string]http.HandlerFunc, _ *mediatest.Bucket) {
			testDB.Exec("UPDATE domains SET find_host = 'find-b.example.com'")
		},
	} {
		t.Run(name, func(t *testing.T) {
			api, bucket := newAPI(t)
			if err := setRow(firstRow); err != nil {
				t.Fatal(err)
			}
			if err := api.Refresh(context.Background()); err != nil {
				t.Fatal(err)
			}
			bucket.Seed("list", []byte(table(t).List), time.Now())
			sites := sitesOf(api, bucket)
			internet(t, sites)
			spoil(t, sites, bucket)
			if out, err := admin(t, "domain", "show"); (err == nil) != (name == "nothing") {
				t.Fatalf("show = %v\n%s", err, out)
			}
		})
	}
}

func TestRule_SetRefusesDeadAddress(t *testing.T) {
	api, bucket := newAPI(t)
	internet(t, sitesOf(api, bucket))
	set := func(args ...string) error {
		_, err := admin(t, append([]string{"domain", "set"}, args...)...)
		return err
	}

	// The first run needs all five and connects nowhere: the API service cannot be up yet.
	dropRow(t)
	all := []string{"--drive", "Drive-A.example.com", "--find", "find.dead.invalid", "--static", "static.dead.invalid", "--video", "video.dead.invalid", "--mail", "help@example.com"}
	for i := range 5 {
		four := append(append([]string{}, all[:2*i]...), all[2*i+2:]...)
		if err := set(four...); err == nil || !strings.Contains(err.Error(), all[2*i]) {
			t.Fatalf("first run without %s: %v", all[2*i], err)
		}
	}
	if err := set("--no-check"); err == nil {
		t.Fatal("--no-check made a row out of nothing")
	}
	if err := set(all...); err != nil {
		t.Fatal(err)
	}
	if got := table(t); got != (domains.Row{Drive: "drive-a.example.com", Find: "find.dead.invalid", Static: "static.dead.invalid", Video: "video.dead.invalid", Mail: "help@example.com"}) {
		t.Fatalf("table %+v", got)
	}

	if err := setRow(firstRow); err != nil {
		t.Fatal(err)
	}
	// Another site that answers 200 is no reason to believe it, least of all while there is no list to compare.
	if err := set("--drive", "other.example.com"); err == nil {
		t.Fatal("a drive was taken although the table holds no list to know it by")
	}
	if err := api.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	before, lines := table(t), len(domainLines(t))
	for _, args := range [][]string{
		{"--drive", "drive.dead.invalid"}, {"--drive", "wrong-cert.test"}, {"--drive", "other.example.com"}, {"--drive", "find-b.example.com"}, {"--drive", "drive-c.example.com"},
		{"--find", "find.dead.invalid"}, {"--find", "drive-a.example.com"}, {"--find", "moved.example.com"},
		{"--static", "static.dead.invalid"}, {"--static", "wrong-cert.test"}, {"--video", "video.dead.invalid"}, {"--video", "wrong-cert.test"},
		{"--drive", "https://drive-b.example.com"}, {"--drive", "drive-b.example.com:443"}, {"--drive", "drive-b.example.com/"}, {"--drive", "drive-b.example.com."},
		{"--drive", " drive-b.example.com"}, {"--drive", ""}, {"--mail", ""}, {"--mail", "help me@example.com"}, {}, {"drive-b.example.com"},
		// One dead address stops the whole command.
		{"--drive", "drive-b.example.com", "--static", "static.dead.invalid"}, {"--mail", "help@example.org", "--video", "video.dead.invalid"},
		{"--drive", before.Drive}, // which it is already
	} {
		if err := set(args...); err == nil {
			t.Errorf("domain set %q was accepted", args)
		}
		if got := table(t); got != before {
			t.Fatalf("domain set %q changed the table to %+v", args, got)
		}
	}
	if got := domainLines(t); len(got) != lines {
		t.Fatalf("nothing was changed, and the log says %v", got[lines:])
	}
	if err := set("--no-check", "--drive", "https://drive-b.example.com"); err == nil {
		t.Error("--no-check let an address through that is no bare domain")
	}

	// What is alive goes through, in lower case, and leaves the list to the API service. The addresses of static and
	// video only have to be reachable: a CDN answers nothing useful at "/".
	if err := set("--drive", "DRIVE-B.example.com", "--find", "find-b.example.com", "--static", "Static-B.example.com", "--video", "video-b.example.com", "--mail", "help@example.org"); err != nil {
		t.Fatal(err)
	}
	want := domains.Row{Drive: "drive-b.example.com", Find: "find-b.example.com", Static: "static-b.example.com", Video: "video-b.example.com", Mail: "help@example.org", List: before.List}
	if got := table(t); got != want {
		t.Fatalf("table %+v, want %+v", got, want)
	}

	// --no-check connects nowhere and clears the list, alone or with new values.
	want.List = ""
	if err := set("--no-check"); err != nil || table(t) != want {
		t.Fatalf("--no-check: %v, table %+v", err, table(t))
	}
	want.Drive = "drive.dead.invalid"
	if err := set("--no-check", "--drive", "drive.dead.invalid"); err != nil || table(t) != want {
		t.Fatalf("--no-check --drive: %v, table %+v", err, table(t))
	}
}

// Two people at once: what one command changes while another one asks the domains stays changed.
func TestDomainSetWritesOnlyWhatChanges(t *testing.T) {
	api, bucket := newAPI(t)
	sites := sitesOf(api, bucket)
	sites["static-b.example.com"] = func(http.ResponseWriter, *http.Request) {
		if out, err := admin(t, "domain", "set", "--drive", "drive-b.example.com", "--mail", "help@example.org"); err != nil {
			t.Errorf("the other command: %v %s", err, out)
		}
	}
	internet(t, sites)
	if err := setRow(firstRow); err != nil {
		t.Fatal(err)
	}
	if err := api.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	mustAdmin(t, "domain", "set", "--static", "static-b.example.com")
	want := domains.Row{Drive: "drive-b.example.com", Find: firstRow.Find, Static: "static-b.example.com", Video: firstRow.Video, Mail: "help@example.org", List: table(t).List}
	if got := table(t); got != want {
		t.Fatalf("table %+v, want %+v", got, want)
	}
}
