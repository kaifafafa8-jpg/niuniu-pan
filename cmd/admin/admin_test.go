package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"golang.org/x/crypto/bcrypt"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/kol"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
	"github.com/kaifafafa8-jpg/niuniu-pan/migrations"
)

// Same database server as the API acceptance tests, but its own database, because go test runs
// packages in parallel. There is no skip: without TEST_MYSQL_DSN these tests fail.

var testDB *sql.DB

func TestMain(m *testing.M) {
	if err := setup(os.Getenv("TEST_MYSQL_DSN")); err != nil {
		fmt.Fprintln(os.Stderr, "admin tests:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func setup(dsn string) error {
	if dsn == "" {
		return errors.New("TEST_MYSQL_DSN is required (see README)")
	}
	root, err := sql.Open("mysql", dsn)
	if err != nil {
		return err
	}
	if _, err := root.Exec("DROP DATABASE IF EXISTS niuniu_admin_test"); err != nil {
		return err
	}
	if _, err := root.Exec("CREATE DATABASE niuniu_admin_test CHARACTER SET utf8mb4"); err != nil {
		return err
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return err
	}
	cfg.DBName = "niuniu_admin_test"
	cfg.MultiStatements = true
	mdb, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	driver, err := migratemysql.WithInstance(mdb, &migratemysql.Config{})
	if err != nil {
		return err
	}
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithInstance("iofs", src, "mysql", driver)
	if err != nil {
		return err
	}
	if err := m.Up(); err != nil {
		return err
	}
	cfg.MultiStatements = false
	testDB, err = openDB(cfg.FormatDSN())
	return err
}

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func admin(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, strings.NewReader(stdin), &out, testDB, func() time.Time { return now })
	return out.String(), err
}

func mustAdmin(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	out, err := admin(t, stdin, args...)
	if err != nil {
		t.Fatalf("admin %v: %v", args, err)
	}
	return out
}

func sha(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

var userSeq int

// newUser inserts a user with a known session token and recovery code (already normalized).
func newUser(t *testing.T, expires *time.Time) (id, token, code string) {
	t.Helper()
	userSeq++
	token, code = fmt.Sprintf("tok-%d-%d", userSeq, time.Now().UnixNano()), fmt.Sprintf("CODE%d%d", userSeq, time.Now().UnixNano())
	res, err := testDB.Exec(`INSERT INTO users (recovery_hash, session_hash, member_expires_at, created_at) VALUES (?, ?, ?, ?)`,
		sha(code), sha(token), expires, now)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := res.LastInsertId()
	return fmt.Sprint(n), token, code
}

func expiry(t *testing.T, id string) time.Time {
	t.Helper()
	var at sql.NullTime
	if err := testDB.QueryRow(`SELECT member_expires_at FROM users WHERE id = ?`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at.Time
}

func TestRule_ExtendFromMaxOfNowAndExpiry(t *testing.T) {
	past, future := now.Add(-48*time.Hour), now.Add(48*time.Hour)
	for _, c := range []struct {
		name  string
		start *time.Time
		want  time.Time
	}{
		{"never a member", nil, now.Add(3 * 24 * time.Hour)},
		{"expired", &past, now.Add(3 * 24 * time.Hour)},
		{"still a member", &future, future.Add(3 * 24 * time.Hour)},
	} {
		id, _, _ := newUser(t, c.start)
		mustAdmin(t, "", "user", "extend", "--id", id, "--days", "3")
		if got := expiry(t, id); !got.Equal(c.want) {
			t.Errorf("%s: expiry %v, want %v", c.name, got, c.want)
		}
	}
}

// Concurrency rule 3: one UPDATE per renewal, so concurrent renewals all count.
func TestRule_ExtendIsOneUpdate(t *testing.T) {
	id, _, _ := newUser(t, nil)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := admin(t, "", "user", "extend", "--id", id, "--days", "1"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got, want := expiry(t, id), now.Add(10*24*time.Hour); !got.Equal(want) {
		t.Fatalf("10 concurrent 1-day renewals: expiry %v, want %v", got, want)
	}
}

func TestRule_AdminSetExpiry(t *testing.T) {
	id, token, _ := newUser(t, nil)
	mustAdmin(t, "", "user", "set-expiry", "--id", id, "--at", "2027-01-05T08:00:00+08:00")
	want := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	if got := expiry(t, id); !got.Equal(want) {
		t.Fatalf("expiry %v, want %v", got, want)
	}
	// GET /me reading it on the next request is TestAC15 in cmd/server.
	u, err := (&user.Store{DB: testDB}).BySession(context.Background(), sha(token))
	if err != nil || u.MemberExpiresAt == nil || !u.MemberExpiresAt.Equal(want) {
		t.Fatalf("BySession = %+v, %v", u, err)
	}
	mustAdmin(t, "", "user", "set-expiry", "--id", id, "--at", "2027-01-05T00:00:00Z") // unchanged value is not "not found"
	if _, err := admin(t, "", "user", "set-expiry", "--id", id, "--at", "2027-01-05"); err == nil {
		t.Fatal("a date without time and zone must be rejected")
	}
}

func TestRule_AdminBanAndUnban(t *testing.T) {
	id, token, _ := newUser(t, nil)
	s := &user.Store{DB: testDB}
	status := func() int {
		u, err := s.BySession(context.Background(), sha(token))
		if err != nil {
			t.Fatal(err)
		}
		return u.Status
	}
	mustAdmin(t, "", "user", "ban", "--id", id)
	mustAdmin(t, "", "user", "ban", "--id", id) // banning twice is fine
	if status() != 2 {
		t.Fatal("ban did not set status 2")
	}
	mustAdmin(t, "", "user", "unban", "--id", id)
	if status() != 1 {
		t.Fatal("unban did not set status 1")
	}
}

func TestRule_AdminResetRecoveryLogsOutAllDevices(t *testing.T) {
	id, token, oldCode := newUser(t, nil)
	out := mustAdmin(t, "", "user", "reset-recovery", "--id", id)
	newCode := out[strings.LastIndex(out, " ")+1 : len(out)-1]
	s := &user.Store{DB: testDB}
	ctx := context.Background()
	if _, err := s.BySession(ctx, sha(token)); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("old session must be gone, got %v", err)
	}
	if _, err := s.Login(ctx, sha(oldCode), sha("x")); !errors.Is(err, user.ErrNotFound) {
		t.Fatalf("old recovery code must fail, got %v", err)
	}
	if u, err := s.Login(ctx, sha(strings.ReplaceAll(newCode, "-", "")), sha("new-session")); err != nil || fmt.Sprint(u.ID) != id {
		t.Fatalf("new code %q must log in as %s, got %+v %v", newCode, id, u, err)
	}
}

func TestRule_AdminKolCreateAndSet(t *testing.T) {
	out := mustAdmin(t, "s3cret passphrase\n", "kol", "create", "--account", " alice ", "--name", "爱丽丝", "--fans-base", "1000")
	var id string
	if _, err := fmt.Sscanf(out, "kol created, id %s", &id); err != nil {
		t.Fatalf("output %q: %v", out, err)
	}
	var account, hash string
	var fans int
	var token []byte
	if err := testDB.QueryRow(`SELECT account, password_hash, fans_base FROM kols WHERE id = ?`, id).Scan(&account, &hash, &fans); err != nil {
		t.Fatal(err)
	}
	if account != "alice" || fans != 1000 || bcrypt.CompareHashAndPassword([]byte(hash), []byte("s3cret passphrase")) != nil {
		t.Fatalf("got account %q fans %d", account, fans)
	}
	if cost, _ := bcrypt.Cost([]byte(hash)); cost != 12 {
		t.Fatalf("bcrypt cost %d, want 12", cost)
	}
	if _, err := admin(t, "another password\n", "kol", "create", "--account", "alice", "--name", "x"); !errors.Is(err, kol.ErrAccountExists) {
		t.Fatalf("duplicate account: %v", err)
	}

	if _, err := testDB.Exec(`UPDATE kols SET token_hash = ? WHERE id = ?`, sha("kol-token"), id); err != nil {
		t.Fatal(err)
	}
	if _, err := admin(t, "elevenchars\n", "kol", "set", "--id", id, "--password"); err == nil {
		t.Fatal("11-character password accepted")
	}
	mustAdmin(t, "new password\r\n", "kol", "set", "--id", id, "--password", "--fans-base", "0")
	if err := testDB.QueryRow(`SELECT password_hash, fans_base, token_hash FROM kols WHERE id = ?`, id).Scan(&hash, &fans, &token); err != nil {
		t.Fatal(err)
	}
	if token != nil || fans != 0 || bcrypt.CompareHashAndPassword([]byte(hash), []byte("new password")) != nil {
		t.Fatalf("after set: token %x fans %d", token, fans)
	}
}

func TestRule_AdminRejectsBadInput(t *testing.T) {
	// Each case must fail for its own reason, so every other argument is valid, the password included.
	const pw = "a valid password"
	for _, c := range []struct {
		stdin string
		args  []string
		want  string
	}{
		{"", nil, "usage"},
		{"", []string{"user"}, "usage"},
		{"", []string{"user", "delete", "--id", "1"}, "usage"},
		{"", []string{"user", "ban"}, "--id is required"},
		{"", []string{"user", "ban", "--id", "1", "extra"}, "unexpected argument"},
		{"", []string{"user", "extend", "--id", "1", "--days", "0"}, "--days must be"},
		{"", []string{"user", "extend", "--id", "1", "--days", "-3"}, "--days must be"},
		{"", []string{"user", "extend", "--id", "1", "--days", "36501"}, "--days must be"},
		{pw, []string{"kol", "create", "--id", "9", "--account", "a", "--name", "n"}, "-id"},
		{"", []string{"user", "set-expiry", "--id", "1"}, "--at must be"},
		{pw, []string{"kol", "create", "--account", "", "--name", "n"}, "--account must be"},
		{pw, []string{"kol", "create", "--account", "a", "--name", "  "}, "--name must be"},
		{pw, []string{"kol", "create", "--account", "a", "--name", strings.Repeat("长", 33)}, "--name must be"},
		{"", []string{"kol", "create", "--account", "nopw", "--name", "n"}, "password must be given"},
		{"elevenchars", []string{"kol", "create", "--account", "shortpw", "--name", "n"}, "at least 12"},
		{"十一个字的密码还差一", []string{"kol", "create", "--account", "shortpw", "--name", "n"}, "at least 12"},
		{"\n", []string{"kol", "create", "--account", "nopw", "--name", "n"}, "password must be given"},
		{pw, []string{"kol", "create", "--account", "a", "--name", "n", "--fans-base", "4294967296"}, "--fans-base is too large"},
		{"", []string{"kol", "set", "--id", "1"}, "nothing to set"},
		{pw, []string{"kol", "set", "--password"}, "--id is required"},
	} {
		if _, err := admin(t, c.stdin, c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("admin %q = %v, want an error about %q", c.args, err, c.want)
		}
	}
	for _, args := range [][]string{
		{"user", "ban", "--id", "999999999"},
		{"user", "extend", "--id", "999999999", "--days", "1"},
		{"user", "reset-recovery", "--id", "999999999"},
	} {
		if _, err := admin(t, "", args...); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("admin %q: %v, want user.ErrNotFound", args, err)
		}
	}
	if _, err := admin(t, "", "kol", "set", "--id", "999999999", "--fans-base", "1"); !errors.Is(err, kol.ErrNotFound) {
		t.Errorf("kol set on missing id: %v", err)
	}
}
