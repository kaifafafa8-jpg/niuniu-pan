package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"time"
)

// What every test needs of the review and admin offices (M7 and M8).

const (
	reviewHost = "review.backend.test"
	adminHost  = "admin.backend.test"
)

type staffAccount struct {
	id, account, name, token string
}

// newStaff inserts somebody who is logged in to one office, "review" or "admin": a first login (see login_test.go) costs
// half a second of bcrypt.
func (e *env) newStaff(office string) staffAccount {
	e.t.Helper()
	kolSeq++
	s := staffAccount{account: fmt.Sprintf("s_%d_%d", kolSeq, time.Now().UnixNano()), name: fmt.Sprintf("%s-%d", office, kolSeq)}
	s.token = "token of " + s.account
	hash := sha256.Sum256([]byte(office + ":" + s.token))
	s.id = fmt.Sprint(e.exec(`INSERT INTO staff (account, password_hash, name, admin, token_hash, created_at) VALUES (?, 'x', ?, ?, ?, ?)`,
		s.account, s.name, office == "admin", hash[:], e.now))
	return s
}

// staffDo is a call to an office that must answer want.
func (e *env) staffDo(office string, s staffAccount, method, path string, body any, want int) map[string]any {
	e.t.Helper()
	st, out := e.do(call{method: method, path: "/api/v1/" + office + path, token: s.token, body: body})
	if st != want {
		e.t.Fatalf("%s /%s%s = %d %v, want %d", method, office, path, st, out, want)
	}
	return out
}

// desk is a call by the one reviewer most tests can do with.
func (e *env) desk(method, path string, body any, want int) map[string]any {
	e.t.Helper()
	if e.reviewer.token == "" {
		e.reviewer = e.newStaff("review")
	}
	return e.staffDo("review", e.reviewer, method, path, body, want)
}

// verdict is what the desk sends about a folder as it is now; grade 0 turns it down.
func (e *env) verdict(folderID string, grade int, marks map[string]any) map[string]any {
	e.t.Helper()
	body := map[string]any{"version": e.desk("GET", "/folders/"+folderID, nil, http.StatusOK)["version"], "grade": grade, "videos": marks}
	if grade == 0 {
		body["reason"] = "画质差"
	}
	return body
}

// judge gives a verdict on what waits in a folder.
func (e *env) judge(folderID string, grade int) {
	e.t.Helper()
	e.desk("PUT", "/queue/"+folderID, e.verdict(folderID, grade, nil), http.StatusNoContent)
}

// pass is a verdict that does not change the order of 推荐.
func (e *env) pass(folderID string) {
	e.t.Helper()
	e.judge(folderID, 4)
}

// published makes a folder with a text post that has passed and returns the post's id.
func (e *env) published(k kolAccount) string {
	e.t.Helper()
	return e.livePost(k, e.kolFolder(k, "f"), 0, 0)
}

// change is a verdict given later: another grade, a takedown (0) or its end.
func (e *env) change(folderID string, grade int) {
	e.t.Helper()
	e.desk("PUT", "/folders/"+folderID+"/verdict", e.verdict(folderID, grade, nil), http.StatusNoContent)
}
