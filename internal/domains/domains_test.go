package domains

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media/mediatest"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
	"github.com/kaifafafa8-jpg/niuniu-pan/migrations"
)

// Its own database, because go test runs packages in parallel; it needs one table only.
var testDB *sql.DB

func TestMain(m *testing.M) {
	if err := setup(os.Getenv("TEST_MYSQL_DSN")); err != nil {
		fmt.Fprintln(os.Stderr, "domains tests:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func setup(dsn string) error {
	if dsn == "" {
		return errors.New("TEST_MYSQL_DSN is required (see README)")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return err
	}
	root, err := sql.Open("mysql", dsn)
	if err != nil {
		return err
	}
	for _, q := range []string{"DROP DATABASE IF EXISTS niuniu_domains_test", "CREATE DATABASE niuniu_domains_test CHARACTER SET utf8mb4"} {
		if _, err := root.Exec(q); err != nil {
			return err
		}
	}
	cfg.DBName = "niuniu_domains_test"
	if testDB, err = sql.Open("mysql", cfg.FormatDSN()); err != nil {
		return err
	}
	table, err := migrations.FS.ReadFile("0009_domains.up.sql")
	if err == nil {
		_, err = testDB.Exec(string(table))
	}
	return err
}

// clock is what the handler takes for the time; only the test moves it.
type clock struct{ now time.Time }

func newHandler(t *testing.T, c *clock) *Handler {
	t.Helper()
	key, err := sign.ListKey(sign.Key(bytes.Repeat([]byte{7}, 32), "domains"))
	if err != nil {
		t.Fatal(err)
	}
	return &Handler{Store: &Store{DB: testDB}, Now: func() time.Time { return c.now }, Key: key,
		DriveHosts: []string{"drive-a.test", "drive-b.test"}, FindHosts: []string{"find-a.test", "find-b.test"},
		Mails: []string{"help@a.test", "help@b.test"}, Backups: [2]string{"https://backup.test/list", "https://bucket.test/list"},
		Bucket: mediatest.NewBucket()}
}

var row = Row{Drive: "drive-a.test", Find: "find-a.test", Static: "static.test", Video: "video.test", Mail: "help@a.test"}

// start puts row in the table and brings up a handler on it, as the API service does.
func start(t *testing.T, c *clock) *Handler {
	t.Helper()
	set(t, row, true)
	h := newHandler(t, c)
	refresh(t, h)
	return h
}

func set(t *testing.T, r Row, clearList bool) {
	t.Helper()
	tx, err := testDB.Begin()
	if err == nil {
		defer tx.Rollback()
		err = Set(context.Background(), tx, r, clearList)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		t.Fatal(err)
	}
}

func refresh(t *testing.T, h *Handler) {
	t.Helper()
	if err := h.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// served checks that what h serves is what the table holds, signed by h's own key, and returns the list.
func served(t *testing.T, h *Handler) List {
	t.Helper()
	list := h.current.Load().List
	if stored := storedList(t); stored != list {
		t.Fatalf("serves %q while the table holds %q", list, stored)
	}
	raw, err := sign.OpenList(&h.Key.PublicKey, list)
	if err != nil {
		t.Fatal(err)
	}
	var l List
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func storedList(t *testing.T) string {
	t.Helper()
	r, err := (&Store{DB: testDB}).Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r.List
}

func putList(t *testing.T, list string) {
	t.Helper()
	if _, err := testDB.Exec("UPDATE domains SET list = ?", list); err != nil {
		t.Fatal(err)
	}
}

// captureLogs collects what is logged until the test ends.
func captureLogs(t *testing.T) *logs {
	l := &logs{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(l, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return l
}

type logs struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// take returns what was logged since the last take.
func (l *logs) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	defer l.b.Reset()
	return l.b.String()
}

func TestRule_ListVersionOnlyGrows(t *testing.T) {
	t0 := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	c := &clock{t0}
	h := start(t, c)
	first := served(t, h)
	want := List{V: t0.Unix(), Drive: "https://drive-a.test", Backups: h.Backups, Mail: "help@a.test"}
	if first != want {
		t.Fatalf("first list %+v, want %+v", first, want)
	}

	// Nothing of the list changed: not signed again, not even after a restart or a new find, static or video.
	c.now = t0.Add(time.Hour)
	before := storedList(t)
	other := row
	other.Find, other.Static, other.Video = "find-b.test", "static-b.test", "video-b.test"
	set(t, other, false)
	refresh(t, h)
	refresh(t, newHandler(t, c))
	if storedList(t) != before {
		t.Fatal("signed again although neither the drive, the mail nor a backup changed")
	}

	// Each change, twice within one second, and with the clock behind: always above the one before.
	last := first.V
	step := func(what string, change func()) {
		t.Helper()
		change()
		refresh(t, h)
		l := served(t, h)
		if l.V <= last {
			t.Fatalf("%s: version %d after %d", what, l.V, last)
		}
		last = l.V
	}
	to := func(drive, mail string) func() {
		return func() { r := other; r.Drive, r.Mail = drive, mail; set(t, r, false) }
	}
	step("new drive", to("drive-b.test", "help@a.test"))
	if last != c.now.Unix() {
		t.Fatalf("version %d, want the time it was signed, %d", last, c.now.Unix())
	}
	step("new mail in the same second", to("drive-b.test", "help@b.test"))
	c.now = t0.Add(-24 * time.Hour)
	step("clock a day behind", to("drive-a.test", "help@b.test"))
	c.now = t0.Add(2 * time.Hour)
	step("list cleared", func() { putList(t, "") })
	if l := served(t, h); l.Drive != "https://drive-a.test" || l.Mail != "help@b.test" {
		t.Fatalf("the list says %+v", l)
	}

	// Another backup in the environment, taken up by a restart.
	h = newHandler(t, c)
	h.Backups[1] = "https://bucket-b.test/list"
	step("new backup bucket", func() {})
	if l := served(t, h); l.Backups != h.Backups {
		t.Fatalf("the list says %+v", l)
	}

	// The database goes back to its first list while the service runs, then --no-check clears it: with the clock
	// still in the same second, only the memory knows how far the versions had come.
	putList(t, before)
	refresh(t, h)
	step("restored, then cleared", func() { putList(t, "") })

	// The same after a restart, where only the clock knows.
	putList(t, before)
	c.now = c.now.Add(time.Minute)
	h = newHandler(t, c)
	h.Backups[1] = "https://bucket-b.test/list"
	step("restored and cleared before the start", func() { putList(t, "") })
}

func TestRule_DomainsRowGuard(t *testing.T) {
	c := &clock{time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
	foreign, err := sign.ListKey(sign.Key([]byte("somebody else's master key ....."), "domains"))
	if err != nil {
		t.Fatal(err)
	}
	huge, _ := sign.SignList(foreign, []byte(`{"v":9007199254740991,"drive":"https://drive-a.test","backups":["https://backup.test/list","https://bucket.test/list"],"mail":"help@a.test"}`))
	bad := func(change func(r *Row)) func() {
		return func() { r := row; change(&r); set(t, r, false) }
	}
	for _, tc := range []struct {
		name, reason string
		spoil        func()
	}{
		{"no row", "admin domain set", func() {
			if _, err := testDB.Exec("DELETE FROM domains"); err != nil {
				t.Fatal(err)
			}
		}},
		{"drive", "DRIVE_HOSTS", bad(func(r *Row) { r.Drive = "evil.test" })},
		{"find", "FIND_HOSTS", bad(func(r *Row) { r.Find = "evil.test" })},
		{"mail", "HELP_MAILS", bad(func(r *Row) { r.Mail = "help@evil.test" })},
		{"a list signed by another key", "SIGN_MASTER_KEY", func() { putList(t, huge) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := start(t, c)
			before := served(t, h)
			tc.spoil()

			// The API service does not start on it, and says why.
			if err := newHandler(t, c).Refresh(context.Background()); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("a start on this row: %v, want a reason naming %s", err, tc.reason)
			}
			// While running it stays on what it had, signs nothing and says so.
			stored := func() (n string) {
				testDB.QueryRow("SELECT CONCAT(drive_host, find_host, mail, list) FROM domains").Scan(&n)
				return n
			}
			was, out := stored(), captureLogs(t)
			h.poll(context.Background())
			if got := out.take(); !strings.Contains(got, "ALERT") || !strings.Contains(got, tc.reason) {
				t.Fatalf("logged %q", got)
			}
			if cur := h.current.Load(); cur.Drive != row.Drive || cur.Find != row.Find || cur.Mail != row.Mail || stored() != was {
				t.Fatalf("took over %+v, table %q", cur, stored())
			}
			// Put right again: the next list counts on from our own version, not from the forged one.
			c.now = c.now.Add(time.Second)
			set(t, row, true)
			refresh(t, h)
			if l := served(t, h); l.V != c.now.Unix() || l.V <= before.V {
				t.Fatalf("version %d after %d, at %d", l.V, before.V, c.now.Unix())
			}
		})
	}

	t.Run("a read that fails", func(t *testing.T) {
		h, out := start(t, c), captureLogs(t)
		before := *h.current.Load()
		gone, cancel := context.WithCancel(context.Background())
		cancel()
		h.poll(gone)
		if got := out.take(); !strings.Contains(got, "ALERT") {
			t.Fatalf("logged %q", got)
		}
		if *h.current.Load() != before {
			t.Fatal("changed on a read that failed")
		}
	})
}

// bucket fails or hangs its uploads when told to, and records when each one came.
type bucket struct {
	*mediatest.Bucket
	mu      sync.Mutex
	since   time.Time
	puts    []time.Duration
	fail    bool
	hang    bool
	readErr error
}

func (b *bucket) Put(ctx context.Context, key string, body io.ReadSeeker, contentType string) error {
	b.mu.Lock()
	b.puts = append(b.puts, time.Since(b.since))
	fail, hang := b.fail, b.hang
	b.mu.Unlock()
	if hang {
		<-ctx.Done()
		return ctx.Err()
	}
	if fail {
		return errors.New("bucket down")
	}
	return b.Bucket.Put(ctx, key, body, contentType)
}

func (b *bucket) Read(ctx context.Context, key string) ([]byte, error) {
	b.mu.Lock()
	err := b.readErr
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return b.Bucket.Read(ctx, key)
}

func (b *bucket) set(fail, hang bool, readErr error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fail, b.hang, b.readErr = fail, hang, readErr
}

// times returns when the uploads since the last call came, and starts counting anew.
func (b *bucket) times() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := fmt.Sprint(b.puts)
	b.puts, b.since = nil, time.Now()
	return s
}

func TestRule_BucketRetry(t *testing.T) {
	out := captureLogs(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		b := &bucket{Bucket: mediatest.NewBucket(), since: time.Now()}
		h := &Handler{Bucket: b}
		h.adopt(&Row{List: "one"})
		done := make(chan struct{})
		go func() { h.Publish(ctx); close(done) }()
		check := func(what string, d time.Duration, uploads, stored string, alerts int, words string) {
			t.Helper()
			time.Sleep(d)
			synctest.Wait()
			log := out.take()
			if got := b.times(); got != uploads {
				t.Errorf("%s: uploads at %s, want %s", what, got, uploads)
			}
			if got := string(b.Get("list")); got != stored {
				t.Errorf("%s: the bucket holds %q, want %q", what, got, stored)
			}
			if n := strings.Count(log, "ALERT"); n != alerts || !strings.Contains(log, words) {
				t.Errorf("%s: %d alerts in %q, want %d with %q", what, n, log, alerts, words)
			}
		}
		check("at the start", time.Second, "[0s]", "one", 0, "")
		check("nothing more for an hour", time.Hour-2*time.Second, "[]", "one", 0, "")
		check("then once", 2*time.Second, "[1s]", "one", 0, "")

		h.adopt(&Row{List: "two"})
		check("at once when the list changes", time.Second, "[0s]", "two", 0, "")

		b.set(true, false, nil)
		h.adopt(&Row{List: "three"})
		check("every 10 seconds while it fails", 25*time.Second, "[0s 10s 20s]", "two", 3, "bucket down")
		b.set(false, false, nil)
		check("until it works, and then no more", 30*time.Second, "[5s]", "three", 0, "")

		check("an hour on", time.Hour, "[59m35s]", "three", 0, "")
		b.Seed("list", []byte("an old one"), time.Now())
		check("someone replaced it", time.Hour, "[59m35s]", "three", 1, "备份桶被改过")
		b.Delete(ctx, []string{"list"})
		check("someone deleted it", time.Hour, "[59m35s]", "three", 1, "备份桶被改过")
		b.set(false, false, errors.New("cannot read"))
		b.Seed("list", []byte("an old one"), time.Now())
		check("a check that fails counts for nothing", time.Hour, "[59m35s]", "three", 0, "")

		// An upload that hangs is given up after 10 seconds; a list that came meanwhile goes next.
		b.set(false, true, nil)
		h.adopt(&Row{List: "four"})
		time.Sleep(time.Second)
		h.adopt(&Row{List: "five"})
		b.set(false, false, nil)
		check("a hanging upload", 11*time.Second, "[0s 10s]", "five", 1, "deadline")
		stop()
		<-done
	})
}

// While an upload hangs, a switch comes through as fast as ever, and phones get their answers.
func TestRule_BucketRetry_HoldsNothingUp(t *testing.T) {
	h := start(t, &clock{now: time.Unix(1_800_000_000, 0)})
	b := &bucket{Bucket: mediatest.NewBucket(), hang: true}
	h.Bucket = b
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.Publish(ctx); close(done) }()
	for b.times() == "[]" {
		time.Sleep(time.Millisecond)
	}
	begin := time.Now()
	set(t, Row{Drive: "drive-b.test"}, false)
	h.poll(ctx)
	drive, backup := httptest.NewRecorder(), httptest.NewRecorder()
	h.Domains(drive, httptest.NewRequest("GET", "/api/v1/domains", nil))
	h.List(backup, httptest.NewRequest("GET", "/list", nil))
	if took := time.Since(begin); took > bucketTimeout/2 {
		t.Errorf("took %s", took)
	}
	if l := served(t, h); l.Drive != "https://drive-b.test" {
		t.Errorf("still serves %+v", l)
	}
	if list := storedList(t); !strings.Contains(drive.Body.String(), list) || backup.Body.String() != list {
		t.Errorf("the drive answers %s and the backup %s, want %s in both", drive.Body, backup.Body, list)
	}
	stop()
	<-done
}
