package main

import (
	"context"
	"database/sql/driver"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

// Nobody can order yet (contract v1.10), so these tests write the order as POST /orders will: pending, with
// what was sold.
func (e *env) order(u account, days, fen int) uint64 {
	e.t.Helper()
	return uint64(e.exec(`INSERT INTO orders (user_id, days, fen, created_at) VALUES (?, ?, ?, ?)`, u.id, days, fen, e.now))
}

// ordered is an order for the folder of a paid post, at the price that it has now; pay pays it in full.
func (e *env) ordered(u account, id string) uint64 {
	e.t.Helper()
	return e.exec(`INSERT INTO orders (user_id, post_id, fen, created_at) SELECT ?, id, price * 100, ? FROM posts WHERE id = ?`, u.id, e.now, id)
}

func (e *env) pay(order uint64) {
	e.t.Helper()
	e.mustSettle(order, int(e.parseUint(e.text(`SELECT fen FROM orders WHERE id = ?`, order))))
}

func (e *env) buy(u account, id string) {
	e.t.Helper()
	order := e.ordered(u, id)
	e.pay(order)
	e.expectOrder(order, 2)
}

func (e *env) settle(id uint64, paidFen int) error {
	return (&user.Store{DB: testDB}).Settle(context.Background(), id, paidFen, e.now)
}

func (e *env) mustSettle(id uint64, paidFen int) {
	e.t.Helper()
	if err := e.settle(id, paidFen); err != nil {
		e.t.Fatal(err)
	}
}

// expectOrder checks the order's status: 1 pending, 2 paid, 3 wrong amount, 4 to be refunded.
func (e *env) expectOrder(id uint64, status int) {
	e.t.Helper()
	var got int
	if err := testDB.QueryRow(`SELECT status FROM orders WHERE id = ?`, id).Scan(&got); err != nil {
		e.t.Fatal(err)
	}
	if got != status {
		e.t.Fatalf("order %d has status %d, want %d", id, got, status)
	}
}

// expectUntil checks the end of the membership in the database; the zero time is "never had one".
func (e *env) expectUntil(u account, want time.Time) {
	e.t.Helper()
	var got *time.Time
	if err := testDB.QueryRow(`SELECT member_expires_at FROM users WHERE id = ?`, u.id).Scan(&got); err != nil {
		e.t.Fatal(err)
	}
	if got == nil {
		got = &time.Time{}
	}
	if !got.Equal(want) {
		e.t.Fatalf("user %s is a member until %v, want %v", u.id, got, want)
	}
}

const day = 24 * time.Hour

func TestAC64_PaidOrderAddsItsDays(t *testing.T) {
	e := newEnv(t)
	u, video := e.savedVideo(1)
	e.setExpiry(u.id, e.now.Add(-time.Second))
	st, out := e.play(u.token, video)
	expectErr(t, st, out, http.StatusForbidden, "MEMBER_REQUIRED")

	// Not a member: from now on.
	first := e.order(u, 30, 10000)
	e.mustSettle(first, 10000)
	e.expectOrder(first, 2)
	e.expectUntil(u, e.now.Add(30*day))
	if _, me := e.me(u.token); me["is_member"] != true || me["member_days_left"] != 30.0 {
		t.Fatalf("after paying: %v", me)
	}
	if st, out := e.play(u.token, video); st != http.StatusOK {
		t.Fatalf("play after paying = %d %v", st, out)
	}

	// A member: after the days that are left.
	e.now = e.now.Add(10 * day)
	for _, o := range []struct{ days, fen, left int }{{90, 20000, 110}, {180, 30000, 290}} {
		e.mustSettle(e.order(u, o.days, o.fen), o.fen)
		if _, me := e.me(u.token); me["member_days_left"] != float64(o.left) {
			t.Fatalf("after %d more days: %v", o.days, me)
		}
	}
}

func TestAC65_WrongAmountAddsNothing(t *testing.T) {
	e := newEnv(t)
	logs := captureLog(t)
	for _, paid := range []int{9999, 10001, 0} {
		u := e.createUser()
		id := e.order(u, 30, 10000)
		e.mustSettle(id, paid)
		e.expectOrder(id, 3)
		e.expectUntil(u, time.Time{})
	}
	if n := strings.Count(logs.String(), "ALERT order paid with a wrong amount"); n != 3 {
		t.Fatalf("%d alerts for 3 wrong amounts:\n%s", n, logs)
	}
}

func TestAC66_NoOrdersBeforePaymentIsConnected(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	st, out := e.do(call{method: "POST", path: "/api/v1/orders", token: u.token, body: map[string]any{"months": 1, "method": "wechat"}})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
	var n int
	if err := testDB.QueryRow(`SELECT COUNT(*) FROM orders WHERE user_id = ?`, u.id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d orders written, err %v", n, err)
	}
	st, out = e.do(call{method: "GET", path: "/api/v1/orders/1", token: u.token})
	expectErr(t, st, out, http.StatusNotFound, "NOT_FOUND")
}

// The callback, the user's question and the scheduled check may all report one payment at the same moment.
func TestRule_SettleOnce(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	folder, _ := e.onSale(e.newKol(), "v")
	days, resource := e.order(u, 30, 10000), e.ordered(u, folder)
	var wg sync.WaitGroup
	for id, fen := range map[uint64]int{days: 10000, resource: 5000} {
		for range 20 {
			wg.Go(func() {
				if err := e.settle(id, fen); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	e.mustSettle(days, 10000) // and once more later
	e.mustSettle(resource, 5000)
	e.expectOrder(days, 2)
	e.expectOrder(resource, 2)
	e.expectUntil(u, e.now.Add(30*day))
	if n := e.has(u, folder); n != 1 {
		t.Fatalf("he has the folder %d times", n)
	}
}

func TestRule_TwoOrdersBothCount(t *testing.T) {
	e := newEnv(t)
	for range 20 {
		u := e.createUser()
		a, b := e.order(u, 30, 10000), e.order(u, 90, 20000)
		var wg sync.WaitGroup
		for id, fen := range map[uint64]int{a: 10000, b: 20000} {
			wg.Go(func() {
				if err := e.settle(id, fen); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		e.expectUntil(u, e.now.Add(120*day))
	}
}

func TestRule_LostSettleAnswer(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	id := e.order(u, 30, 10000)
	db := newFaultDB(t)
	s := &user.Store{DB: db.DB}
	db.setFault(failOnce(commit, true)) // committed, and then the connection breaks
	if err := s.Settle(context.Background(), id, 10000, e.now); err == nil {
		t.Fatal("a lost answer must not look like success")
	}
	e.expectOrder(id, 2)
	if err := s.Settle(context.Background(), id, 10000, e.now); err != nil {
		t.Fatal(err)
	}
	e.expectUntil(u, e.now.Add(30*day))
}

func TestRule_SettleIsAtomic(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	id := e.order(u, 30, 10000)
	db := newFaultDB(t)
	s := &user.Store{DB: db.DB}
	db.setFault(failOnce(func(q string, _ []driver.NamedValue) bool {
		return strings.HasPrefix(q, "UPDATE users SET member_expires_at")
	}, false))
	if err := s.Settle(context.Background(), id, 10000, e.now); err == nil {
		t.Fatal("the days were not added, but Settle reports success")
	}
	e.expectOrder(id, 1)
	e.expectUntil(u, time.Time{})
	if err := s.Settle(context.Background(), id, 10000, e.now); err != nil {
		t.Fatal(err)
	}
	e.expectOrder(id, 2)
	e.expectUntil(u, e.now.Add(30*day))

	// Nobody to add them to: not paid either. And an order that does not exist is no success.
	orphan := e.order(account{id: "999999999"}, 30, 10000)
	if err := e.settle(orphan, 10000); err == nil {
		t.Fatal("days added to nobody count as success")
	}
	e.expectOrder(orphan, 1)
	if err := e.settle(999999999, 10000); err == nil {
		t.Fatal("money for an unknown order counts as recorded")
	}
}

func TestRule_MismatchIsFinal(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	id := e.order(u, 30, 10000)
	e.mustSettle(id, 1)
	e.mustSettle(id, 10000)
	e.expectOrder(id, 3)
	e.expectUntil(u, time.Time{})
}

func TestRule_SettleIgnoresAge(t *testing.T) {
	e := newEnv(t)
	u := e.createUser()
	id := e.order(u, 30, 10000)
	e.now = e.now.Add(25*time.Hour + 600*time.Millisecond)
	e.mustSettle(id, 10000)
	e.expectUntil(u, e.now.Truncate(time.Second).Add(30*day)) // from now: the user loses nothing by the delay
}

func TestRule_SettleGoesToOrderOwner(t *testing.T) {
	e := newEnv(t)
	owner, other := e.createUser(), e.createUser()
	id := e.order(owner, 30, 10000)
	s := &user.Store{DB: testDB}
	if err := s.SetBanned(context.Background(), e.parseUint(owner.id), true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetRecovery(context.Background(), e.parseUint(owner.id)); err != nil {
		t.Fatal(err)
	}
	e.mustSettle(id, 10000)
	e.expectUntil(owner, e.now.Add(30*day))
	e.expectUntil(other, time.Time{})
}
