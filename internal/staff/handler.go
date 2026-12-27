package staff

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
)

// Office is one of the three back offices. Its name is hashed along with its tokens, so that the token an admin gets in
// the review office is worth nothing in the admin office.
type Office struct {
	name string
	who  Accounts
	note func(ctx context.Context, id uint64) // for the request log line
}

var (
	KolOffice    = Office{"kol", Kols, httpx.SetKolID}
	ReviewOffice = Office{"review", Everyone, httpx.SetStaffID}
	AdminOffice  = Office{"admin", Admins, httpx.SetStaffID}
)

type Handler struct {
	Store *Store
	Now   func() time.Time
	// SecretKey seals totp_secret, so that a copy of the database alone gives no codes.
	SecretKey []byte
	// AuthFails is the per-IP 401 budget shared with the user API. LoginFails counts wrong passwords per office, account
	// and IP, CodeFails wrong codes per office and account: who guesses codes has the password and can change his IP.
	AuthFails, LoginFails, CodeFails *httpx.Limiter

	mu      sync.Mutex
	tickets map[string]ticket
}

// ticket is a login between two of its steps. It is never changed: the second step makes a new one.
type ticket struct {
	office  string
	step    string
	account account // as the first step read it; the last step only counts while account.Hash is still the one stored
	name    string
	newHash string // set, with a new secret, by the second step
	secret  []byte
	expires time.Time
}

const ticketTTL = 10 * time.Minute

func (h *Handler) issue(t ticket) string {
	now := h.Now()
	t.expires = now.Add(ticketTTL)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tickets == nil {
		h.tickets = map[string]ticket{}
	}
	for key, old := range h.tickets { // one for each account, or somebody who has a password could fill the memory
		if !now.Before(old.expires) || old.office == t.office && old.account.ID == t.account.ID {
			delete(h.tickets, key)
		}
	}
	key := randomToken()
	h.tickets[key] = t
	return key
}

func (h *Handler) ticket(o Office, key string, steps ...string) (ticket, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.tickets[key]
	if !ok || t.office != o.name || !h.Now().Before(t.expires) {
		return ticket{}, false
	}
	for _, step := range steps {
		if t.step == step {
			return t, true
		}
	}
	return ticket{}, false
}

func (h *Handler) drop(key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.tickets, key)
}

// attempt runs one step of a login against the IP's budget of 401s, which is reserved before the step begins: guesses
// sent at once cannot all pass the check, nor spend more bcrypt than the budget. Everything but a 401 hands it back.
func (h *Handler) attempt(w http.ResponseWriter, r *http.Request, req any, step func() (map[string]string, error)) {
	if err := httpx.DecodeJSON(w, r, req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ip := httpx.ClientIP(r)
	over, window := h.AuthFails.Reserve(ip)
	if over {
		h.AuthFails.Release(ip, window)
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return
	}
	answer, err := step()
	var ae *httpx.AppError
	if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
		h.AuthFails.Release(ip, window)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, answer)
}

// dummyHash is compared against when the account does not exist, so the response time does not tell. It is made on first
// use, so processes that log nobody in do not pay for a bcrypt at startup.
var dummyHash = sync.OnceValue(func() string {
	h, _ := bcrypt.GenerateFromPassword([]byte("no such account"), bcryptCost)
	return string(h)
})

// Login is the first step: account and password.
func (h *Handler) Login(o Office) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Account, Password string }
		h.attempt(w, r, &req, func() (map[string]string, error) {
			name := req.Account
			if utf8.RuneCountInString(name) > 64 {
				name = "" // no such account can exist; one shared key keeps the limiter's map small
			}
			key := o.name + "|" + name + "|" + httpx.ClientIP(r)
			over, window := h.LoginFails.Reserve(key)
			if over {
				h.LoginFails.Release(key, window)
				return nil, httpx.ErrRateLimited
			}
			acc, err := h.Store.byName(r.Context(), o.who, name)
			if errors.Is(err, ErrNotFound) {
				acc.Hash = dummyHash()
			} else if err != nil {
				h.LoginFails.Release(key, window)
				return nil, err
			}
			if bcrypt.CompareHashAndPassword([]byte(acc.Hash), []byte(req.Password)) != nil || acc.ID == 0 {
				return nil, httpx.ErrLoginFailed // the reservation stays: this was a failure
			}
			h.LoginFails.Release(key, window)
			if acc.Stopped {
				return nil, httpx.ErrAccountDisabled
			}
			t := ticket{office: o.name, step: "password", account: acc, name: name}
			if acc.Secret != nil {
				t.step = "code"
				if t.secret, err = h.open(o.who, acc.ID, acc.Secret); err != nil {
					return nil, err
				}
			}
			return map[string]string{"step": t.step, "ticket": h.issue(t)}, nil
		})
	}
}

// Password is the second step of a first login: a password of one's own, and the secret for the phone. Neither is
// written down before the phone has shown that it has the secret.
func (h *Handler) Password(o Office) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Ticket, Password string }
		h.attempt(w, r, &req, func() (map[string]string, error) {
			t, ok := h.ticket(o, req.Ticket, "password")
			if !ok {
				return nil, httpx.ErrUnauthenticated
			}
			if utf8.RuneCountInString(req.Password) < 12 || len(req.Password) > 72 { // bcrypt takes no more
				return nil, httpx.InvalidArgument("password")
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcryptCost)
			if err != nil {
				return nil, err
			}
			t.step, t.newHash, t.secret = "bind", string(hash), make([]byte, 20)
			rand.Read(t.secret)
			return map[string]string{"step": t.step, "ticket": h.issue(t), "otpauth_url": totpURL("牛牛网盘", t.name, t.secret)}, nil
		})
	}
}

// Code is the last step: the six digits of the phone, for the first time or as always.
func (h *Handler) Code(o Office) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Ticket, Code string }
		h.attempt(w, r, &req, func() (map[string]string, error) {
			t, ok := h.ticket(o, req.Ticket, "bind", "code")
			if !ok {
				return nil, httpx.ErrUnauthenticated
			}
			key := o.name + "|" + strconv.FormatUint(t.account.ID, 10)
			over, window := h.CodeFails.Reserve(key)
			if over {
				h.CodeFails.Release(key, window)
				slog.Error("ALERT wrong codes for one account, and whoever types them has its password: reset it", "office", o.name, "id", t.account.ID)
				return nil, httpx.ErrRateLimited
			}
			step, ok := totpMatch(t.secret, req.Code, h.Now(), t.account.Step)
			if !ok {
				return nil, httpx.ErrCodeWrong // the reservation stays
			}
			h.CodeFails.Release(key, window)
			token := randomToken()
			now := h.Now().UTC().Truncate(time.Second)
			var err error
			if t.step == "bind" {
				var sealed []byte
				if sealed, err = h.seal(o.who, t.account.ID, t.secret); err == nil {
					ok, err = h.Store.bind(r.Context(), o.who, t.account.ID, t.account.Hash, t.newHash, sealed, step, o.hash(token), now)
				}
			} else {
				ok, err = h.Store.login(r.Context(), o.who, t.account.ID, t.account.Hash, step, o.hash(token), now)
			}
			if err != nil {
				return nil, err
			}
			h.drop(req.Ticket)
			if !ok {
				return nil, httpx.ErrUnauthenticated
			}
			o.note(r.Context(), t.account.ID)
			return map[string]string{"token": token}, nil
		})
	}
}

type idKey struct{}

// ID is the account that Auth let in.
func ID(r *http.Request) uint64 { return r.Context().Value(idKey{}).(uint64) }

// Auth lets a request in whose Bearer token was made for this office (rule 16: a user's session token is none). Others
// spend the IP's 401 budget, as on the user API.
func (h *Handler) Auth(o Office, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := uint64(0), ErrNotFound
		if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			id, err = h.Store.byToken(r.Context(), o.who, o.hash(token))
		}
		if errors.Is(err, ErrNotFound) {
			if err = httpx.ErrUnauthenticated; h.AuthFails.Hit(httpx.ClientIP(r)) {
				err = httpx.ErrRateLimited
			}
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		o.note(r.Context(), id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), idKey{}, id)))
	})
}

func (o Office) hash(token string) []byte {
	sum := sha256.Sum256([]byte(o.name + ":" + token))
	return sum[:]
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b) // does not fail, it ends the process
	return base64.RawURLEncoding.EncodeToString(b)
}

// seal and open tie a secret to its row: copied to another account it does not open.
func (h *Handler) seal(a Accounts, id uint64, secret []byte) ([]byte, error) {
	aead, err := h.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	return aead.Seal(nonce, nonce, secret, a.row(id)), nil
}

func (h *Handler) open(a Accounts, id uint64, sealed []byte) ([]byte, error) {
	aead, err := h.aead()
	if err != nil {
		return nil, err
	}
	n := aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("totp_secret is too short")
	}
	return aead.Open(nil, sealed[:n], sealed[n:], a.row(id))
}

func (h *Handler) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(h.SecretKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (a Accounts) row(id uint64) []byte { return []byte(a.table + "|" + strconv.FormatUint(id, 10)) }
