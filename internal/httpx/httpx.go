// Package httpx holds the HTTP plumbing shared by every module: errors, JSON, origin check,
// rate limiting and the per-request log line.
package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"time"
)

// AppError is the only error type that reaches the client; everything else becomes INTERNAL.
type AppError struct {
	Code    string
	Status  int
	Message string
	Field   string
}

func (e *AppError) Error() string { return e.Code }

var (
	ErrUnauthenticated  = &AppError{Code: "UNAUTHENTICATED", Status: http.StatusUnauthorized, Message: "凭证无效"}
	ErrUserBanned       = &AppError{Code: "USER_BANNED", Status: http.StatusForbidden, Message: "账号不可用"}
	ErrMemberRequired   = &AppError{Code: "MEMBER_REQUIRED", Status: http.StatusForbidden, Message: "需要开通会员"}
	ErrForbiddenOrigin  = &AppError{Code: "FORBIDDEN_ORIGIN", Status: http.StatusForbidden, Message: "来源不允许"}
	ErrSignatureInvalid = &AppError{Code: "SIGNATURE_INVALID", Status: http.StatusForbidden, Message: "签名无效或已过期"}
	ErrNotFound         = &AppError{Code: "NOT_FOUND", Status: http.StatusNotFound, Message: "不存在"}
	ErrRateLimited      = &AppError{Code: "RATE_LIMITED", Status: http.StatusTooManyRequests, Message: "请求太频繁"}
	ErrLoginFailed      = &AppError{Code: "LOGIN_FAILED", Status: http.StatusUnauthorized, Message: "账号或密码错误"}
	ErrCodeWrong        = &AppError{Code: "CODE_WRONG", Status: http.StatusUnauthorized, Message: "验证码不对"}
	ErrAccountDisabled  = &AppError{Code: "ACCOUNT_DISABLED", Status: http.StatusForbidden, Message: "账号已停用"}
	ErrAccountTaken     = &AppError{Code: "ACCOUNT_TAKEN", Status: http.StatusConflict, Message: "账号名已经有人用了"}
	ErrNotReachable     = &AppError{Code: "NOT_REACHABLE", Status: http.StatusConflict, Message: "新地址没有通过检查"}
	ErrInvalidState     = &AppError{Code: "INVALID_STATE", Status: http.StatusConflict, Message: "当前状态不允许这个操作"}
	errInternal         = &AppError{Code: "INTERNAL", Status: http.StatusInternalServerError, Message: "服务端错误"}
)

func InvalidArgument(field string) *AppError {
	return &AppError{Code: "INVALID_ARGUMENT", Status: http.StatusBadRequest, Message: "参数不合法", Field: field}
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *AppError
	if !errors.As(err, &ae) {
		slog.Error("internal", "request_id", requestID(r.Context()), "err", err.Error())
		ae = errInternal
	}
	body := map[string]string{"code": ae.Code, "message": ae.Message}
	if ae.Field != "" {
		body["field"] = ae.Field
	}
	WriteJSON(w, ae.Status, map[string]any{"error": body})
}

// Respond is how a handler ends: with the error, with nothing to say (204), or with the body.
func Respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	switch {
	case err != nil:
		WriteError(w, r, err)
	case status == http.StatusNoContent:
		w.WriteHeader(status)
	default:
		WriteJSON(w, status, body)
	}
}

// PathID is the {id} of a path. One that does not parse names nothing, so it is NOT_FOUND.
func PathID(r *http.Request) (uint64, error) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, ErrNotFound
	}
	return id, nil
}

// DecodeJSON reads a small JSON body; request bodies in this API are never more than a few fields.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return decodeJSON(w, r, v, 4<<10)
}

// DecodeLargeJSON is DecodeJSON for the large bodies (32KB): a new or edited post, whose 2000 characters of text JSON may
// escape to 12 bytes each (a \uXXXX surrogate pair), the order of a folder's videos or of paid posts, about 10 bytes each,
// and a verdict with videos refused on their own.
func DecodeLargeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return decodeJSON(w, r, v, 32<<10)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any, max int64) error {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, max)).Decode(v); err != nil {
		return InvalidArgument("body")
	}
	return nil
}

func NotFound(w http.ResponseWriter, r *http.Request) { WriteError(w, r, ErrNotFound) }

// CanonicalPath answers 404 for non-canonical paths (//, .., trailing /). Without it ServeMux would
// answer them with a 307 redirect, which is neither a whitelisted route nor a JSON error.
func CanonicalPath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Clean(r.URL.Path) != r.URL.Path {
			NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// NoStore marks every response of next, error responses from earlier middleware included, uncacheable.
func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// ClientIP trusts only the X-Real-IP set by Nginx, never client-supplied X-Forwarded-For.
func ClientIP(r *http.Request) string { return r.Header.Get("X-Real-IP") }

// CheckOrigin rejects browser requests coming from any origin but the domain they are sent to (rule 26): with several
// drive domains, the page of each may call only its own.
func CheckOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && o != "https://"+r.Host {
			WriteError(w, r, ErrForbiddenOrigin)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type reqInfo struct {
	id                     string
	userID, kolID, staffID uint64
}

type infoKey struct{}

// SetUserID records the user id for the request log line.
func SetUserID(ctx context.Context, id uint64) {
	if info, ok := ctx.Value(infoKey{}).(*reqInfo); ok {
		info.userID = id
	}
}

// SetKolID records the KOL id for the request log line.
func SetKolID(ctx context.Context, id uint64) {
	if info, ok := ctx.Value(infoKey{}).(*reqInfo); ok {
		info.kolID = id
	}
}

// SetStaffID records the id of a reviewer or admin for the request log line.
func SetStaffID(ctx context.Context, id uint64) {
	if info, ok := ctx.Value(infoKey{}).(*reqInfo); ok {
		info.staffID = id
	}
}

func requestID(ctx context.Context) string {
	if info, ok := ctx.Value(infoKey{}).(*reqInfo); ok {
		return info.id
	}
	return ""
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController reach the connection (tusd sets read deadlines through it).
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Log writes one JSON line per request. The path is logged without its query, which may carry signatures.
func Log(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		b := make([]byte, 8)
		rand.Read(b)
		info := &reqInfo{id: hex.EncodeToString(b)}
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), infoKey{}, info)))
		attrs := []any{"request_id", info.id, "method", r.Method, "path", r.URL.Path,
			"status", sw.status, "ms", time.Since(start).Milliseconds()}
		if info.userID != 0 {
			attrs = append(attrs, "user_id", info.userID)
		}
		if info.kolID != 0 {
			attrs = append(attrs, "kol_id", info.kolID)
		}
		if info.staffID != 0 {
			attrs = append(attrs, "staff_id", info.staffID)
		}
		slog.Info("request", attrs...)
	})
}
