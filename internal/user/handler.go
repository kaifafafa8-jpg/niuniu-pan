package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

type Handler struct {
	Store       *Store
	Now         func() time.Time
	DiscoverKey []byte
	// AuthFails counts 401s per IP (shared with every other 401 source); Creates counts POST /users per IP.
	AuthFails *httpx.Limiter
	Creates   *httpx.Limiter
}

type Me struct {
	ID              string     `json:"id"`
	IsMember        bool       `json:"is_member"`
	MemberExpiresAt *time.Time `json:"member_expires_at"`
	MemberDaysLeft  int        `json:"member_days_left"`
	DiscoverToken   string     `json:"discover_token"`
}

func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) {
	if h.Creates.Hit(httpx.ClientIP(r)) {
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return
	}
	code, token := newRecoveryCode(), newSessionToken()
	now := h.Now()
	id, err := h.Store.Create(r.Context(), hash(normalizeRecoveryCode(code)), hash(token), now)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.SetUserID(r.Context(), id)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"recovery_code": code,
		"session_token": token,
		"me":            h.me(&User{ID: id, Status: statusActive}, now),
	})
}

func (h *Handler) CreateSession(w http.ResponseWriter, r *http.Request) {
	ip := httpx.ClientIP(r)
	if h.AuthFails.Exceeded(ip) {
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return
	}
	var req struct {
		RecoveryCode string `json:"recovery_code"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	token := newSessionToken()
	u, err := h.Store.Login(r.Context(), hash(normalizeRecoveryCode(req.RecoveryCode)), hash(token))
	switch {
	case errors.Is(err, ErrNotFound):
		h.unauthenticated(w, r)
	case err != nil:
		httpx.WriteError(w, r, err)
	case u.Status == statusBanned:
		httpx.WriteError(w, r, httpx.ErrUserBanned)
	default:
		httpx.SetUserID(r.Context(), u.ID)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"session_token": token, "me": h.me(u, h.Now())})
	}
}

func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, h.me(FromContext(r.Context()), h.Now()))
}

type userKey struct{}

func FromContext(ctx context.Context) *User { return ctx.Value(userKey{}).(*User) }

// Auth resolves the Bearer session token, then rejects banned users, so a ban outranks membership.
// While an IP is over its 401 budget, its invalid tokens get 429; valid tokens are never limited.
func (h *Handler) Auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			h.unauthenticated(w, r)
			return
		}
		u, err := h.Store.BySession(r.Context(), hash(token))
		if errors.Is(err, ErrNotFound) {
			h.unauthenticated(w, r)
			return
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.SetUserID(r.Context(), u.ID)
		if u.Status == statusBanned {
			httpx.WriteError(w, r, httpx.ErrUserBanned)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
}

// unauthenticated answers a failed credential: 401, or 429 once this IP is over its 401 budget.
func (h *Handler) unauthenticated(w http.ResponseWriter, r *http.Request) {
	if h.AuthFails.Hit(httpx.ClientIP(r)) {
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return
	}
	httpx.WriteError(w, r, httpx.ErrUnauthenticated)
}

func (h *Handler) me(u *User, now time.Time) Me {
	id := strconv.FormatUint(u.ID, 10)
	days := memberDaysLeft(u.MemberExpiresAt, now)
	return Me{
		ID:              id,
		IsMember:        days > 0,
		MemberExpiresAt: u.MemberExpiresAt,
		MemberDaysLeft:  days,
		DiscoverToken:   id + "." + sign.Sign(h.DiscoverKey, id),
	}
}

// memberDaysLeft is the remaining membership rounded up to whole 24h days; 0 means not a member.
func memberDaysLeft(expiresAt *time.Time, now time.Time) int {
	if expiresAt == nil || !expiresAt.After(now) {
		return 0
	}
	return int((expiresAt.Sub(now) + 24*time.Hour - 1) / (24 * time.Hour))
}

var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// newRecoveryCode returns 10 random bytes as 16 Crockford Base32 chars, grouped XXXX-XXXX-XXXX-XXXX.
func newRecoveryCode() string {
	s := crockford.EncodeToString(randomBytes(10))
	return s[0:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:16]
}

var recoveryReplacer = strings.NewReplacer(" ", "", "-", "", "I", "1", "L", "1", "O", "0")

func normalizeRecoveryCode(s string) string {
	return recoveryReplacer.Replace(strings.ToUpper(s))
}

func newSessionToken() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms; continuing would issue weak secrets.
	}
	return b
}

func hash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
