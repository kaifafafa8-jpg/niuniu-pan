package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"golang.org/x/crypto/bcrypt"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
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

func admin(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, &out, testDB, func() time.Time { return now })
	return out.String(), err
}

func mustAdmin(t *testing.T, args ...string) string {
	t.Helper()
	out, err := admin(t, args...)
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
		mustAdmin(t, "user", "extend", "--id", id, "--days", "3")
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
			if _, err := admin(t, "user", "extend", "--id", id, "--days", "1"); err != nil {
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
	mustAdmin(t, "user", "set-expiry", "--id", id, "--at", "2027-01-05T08:00:00+08:00")
	want := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	if got := expiry(t, id); !got.Equal(want) {
		t.Fatalf("expiry %v, want %v", got, want)
	}
	// GET /me reading it on the next request is TestAC15 in cmd/server.
	u, err := (&user.Store{DB: testDB}).BySession(context.Background(), sha(token))
	if err != nil || u.MemberExpiresAt == nil || !u.MemberExpiresAt.Equal(want) {
		t.Fatalf("BySession = %+v, %v", u, err)
	}
	mustAdmin(t, "user", "set-expiry", "--id", id, "--at", "2027-01-05T00:00:00Z") // unchanged value is not "not found"
	if _, err := admin(t, "user", "set-expiry", "--id", id, "--at", "2027-01-05"); err == nil {
		t.Fatal("a date without time and zone must be rejected")
	}
}

// See TestRule_GiveAddsPurchase in cmd/server for what it may give.
func TestRule_AdminGivesFolder(t *testing.T) {
	id, _, _ := newUser(t, nil)
	insert := func(query string, args ...any) int64 {
		t.Helper()
		res, err := testDB.Exec(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := res.LastInsertId()
		return n
	}
	folder := func(grade any) string {
		t.Helper()
		kol := insert(`INSERT INTO kols (account, name, password_hash, created_at) VALUES (?, 'k', 'x', ?)`, fmt.Sprint("k", time.Now().UnixNano()), now)
		return fmt.Sprint(insert(`INSERT INTO posts (kol_id, client_key, kind, folder_media, folder_name, price, live_id, grade, created_at)
			VALUES (?, 'key', 3, 1, 'f', 50, IF(? IS NULL, NULL, 1), ?, ?)`, kol, grade, grade, now))
	}
	paid, draft := folder(2), folder(nil)
	if out := mustAdmin(t, "user", "give", "--id", id, "--post", paid); !strings.Contains(out, "given") {
		t.Fatalf("it says %q", out)
	}
	if out := mustAdmin(t, "user", "give", "--id", id, "--post", paid); !strings.Contains(out, "nothing changed") {
		t.Fatalf("the second time it says %q", out)
	}
	for _, args := range [][]string{{"--post", draft}, {"--post", "999999999"}, {}} {
		if _, err := admin(t, append([]string{"user", "give", "--id", id}, args...)...); !errors.Is(err, user.ErrNotForSale) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := admin(t, "user", "give", "--id", "999999999", "--post", paid); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("to nobody: %v", err)
	}
	var n int
	if err := testDB.QueryRow(`SELECT COUNT(*) FROM purchases WHERE user_id = ?`, id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("he has %d folders, %v", n, err)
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
	mustAdmin(t, "user", "ban", "--id", id)
	mustAdmin(t, "user", "ban", "--id", id) // banning twice is fine
	if status() != 2 {
		t.Fatal("ban did not set status 2")
	}
	mustAdmin(t, "user", "unban", "--id", id)
	if status() != 1 {
		t.Fatal("unban did not set status 1")
	}
}

func TestRule_AdminResetRecoveryLogsOutAllDevices(t *testing.T) {
	id, token, oldCode := newUser(t, nil)
	out := mustAdmin(t, "user", "reset-recovery", "--id", id)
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

// password is the last word a command printed.
func password(t *testing.T, out string) string {
	t.Helper()
	fields := strings.Fields(out)
	pw := fields[len(fields)-1]
	if !regexp.MustCompile(`^([A-HJKMNP-Z2-9]{4}-){2}[A-HJKMNP-Z2-9]{4}$`).MatchString(pw) {
		t.Fatalf("%q ends in no temporary password", out)
	}
	return pw
}

func TestRule_AdminStaff(t *testing.T) {
	row := func(account string) (hash string, secret, token []byte, admin, stopped bool) {
		t.Helper()
		if err := testDB.QueryRow(`SELECT password_hash, totp_secret, token_hash, admin, stopped FROM staff WHERE account = ?`, account).
			Scan(&hash, &secret, &token, &admin, &stopped); err != nil {
			t.Fatal(err)
		}
		return hash, secret, token, admin, stopped
	}
	first := password(t, mustAdmin(t, "staff", "create", "--account", "fang_zhou", "--name", " 方舟 "))
	hash, _, _, isAdmin, _ := row("fang_zhou")
	if !isAdmin || bcrypt.CompareHashAndPassword([]byte(hash), []byte(first)) != nil {
		t.Fatal("the command makes an admin with the password it prints")
	}
	if cost, _ := bcrypt.Cost([]byte(hash)); cost != 12 {
		t.Fatalf("bcrypt cost %d, want 12", cost)
	}
	if _, err := admin(t, "staff", "create", "--account", "fang_zhou", "--name", "x"); !errors.Is(err, staff.ErrAccountTaken) {
		t.Fatalf("duplicate account: %v", err)
	}

	bind := func() {
		t.Helper()
		if _, err := testDB.Exec(`UPDATE staff SET totp_secret = 'x', totp_step = 5, token_hash = ? WHERE account = 'fang_zhou'`, sha("t")); err != nil {
			t.Fatal(err)
		}
	}
	bind()
	second := password(t, mustAdmin(t, "staff", "reset", "--account", "fang_zhou"))
	hash, secret, token, _, _ := row("fang_zhou")
	if second == first || secret != nil || token != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(second)) != nil {
		t.Fatal("a reset makes the account new again and ends its login")
	}
	bind()
	mustAdmin(t, "staff", "stop", "--account", "fang_zhou")
	if _, _, token, _, stopped := row("fang_zhou"); !stopped || token != nil {
		t.Fatal("stopping ends the login")
	}
	if _, err := admin(t, "staff", "reset", "--account", "fang_zhou"); !errors.Is(err, staff.ErrStopped) {
		t.Fatalf("reset of a stopped account: %v", err)
	}
	mustAdmin(t, "staff", "start", "--account", "fang_zhou")
	if _, secret, _, _, stopped := row("fang_zhou"); stopped || secret == nil {
		t.Fatal("started again, the account is as it was")
	}

	rows, err := testDB.Query(`SELECT what FROM logs WHERE staff_id IS NULL AND what LIKE '%方舟%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var said []string
	for rows.Next() {
		var what string
		if err := rows.Scan(&what); err != nil {
			t.Fatal(err)
		}
		said = append(said, what)
		if strings.Contains(what, first) || strings.Contains(what, second) {
			t.Errorf("a password is in the log: %s", what)
		}
	}
	if want := []string{"创建管理员 方舟（fang_zhou）", "重置 方舟 的密码和二步验证", "停用 方舟", "恢复 方舟"}; !slices.Equal(said, want) {
		t.Errorf("log %q, want %q: a command that failed leaves no line", said, want)
	}
}

func TestRule_AdminRejectsBadInput(t *testing.T) {
	// Each case must fail for its own reason, so every other argument is valid.
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "usage"},
		{[]string{"user"}, "usage"},
		{[]string{"user", "delete", "--id", "1"}, "usage"},
		{[]string{"kol", "create", "--account", "abc", "--name", "n"}, "usage"}, // KOLs are made in the admin office
		{[]string{"user", "ban"}, "--id is required"},
		{[]string{"user", "ban", "--id", "1", "extra"}, "unexpected argument"},
		{[]string{"user", "extend", "--id", "1", "--days", "0"}, "--days must be"},
		{[]string{"user", "extend", "--id", "1", "--days", "-3"}, "--days must be"},
		{[]string{"user", "extend", "--id", "1", "--days", "36501"}, "--days must be"},
		{[]string{"user", "set-expiry", "--id", "1"}, "--at must be"},
		{[]string{"staff", "create", "--id", "9", "--account", "abc", "--name", "n"}, "-id"},
		{[]string{"staff", "create", "--account", "ab", "--name", "n"}, "--account must be"},
		{[]string{"staff", "create", "--account", "Abc", "--name", "n"}, "--account must be"},
		{[]string{"staff", "create", "--account", "abc", "--name", "  "}, "--name must be"},
		{[]string{"staff", "create", "--account", "abc", "--name", strings.Repeat("长", 33)}, "--name must be"},
		{[]string{"staff", "stop", "--account", "abc", "--name", "n"}, "-name"},
	} {
		if _, err := admin(t, c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("admin %q = %v, want an error about %q", c.args, err, c.want)
		}
	}
	for _, args := range [][]string{
		{"user", "ban", "--id", "999999999"},
		{"user", "extend", "--id", "999999999", "--days", "1"},
		{"user", "reset-recovery", "--id", "999999999"},
	} {
		if _, err := admin(t, args...); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("admin %q: %v, want user.ErrNotFound", args, err)
		}
	}
	if _, err := admin(t, "staff", "stop", "--account", "nobody"); !errors.Is(err, staff.ErrNotFound) {
		t.Errorf("stop of an account that is not there: %v", err)
	}
}
