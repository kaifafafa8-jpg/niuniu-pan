package admin

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/domains"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/kol"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/review"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/staff"
)

type Handler struct {
	Store   *Store
	Now     func() time.Time
	URLs    media.StaticURLs
	Kols    *kol.Handler // for the upload token of an avatar
	Stats   *review.Store
	Domains *domains.Handler
	// KolURL and ReviewURL are where the owner of a new account logs in.
	KolURL, ReviewURL string
}

func (h *Handler) now() time.Time { return h.Now().UTC().Truncate(time.Second) }

func (h *Handler) write(r *http.Request, do func(tx *sql.Tx) (what string, err error)) error {
	return staff.Write(r.Context(), h.Store.DB, staff.ID(r), h.now(), do)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, staff.ErrNotFound):
		err = httpx.ErrNotFound
	case errors.Is(err, staff.ErrStopped):
		err = httpx.ErrInvalidState
	case errors.Is(err, staff.ErrAccountTaken):
		err = httpx.ErrAccountTaken
	}
	httpx.WriteError(w, r, err)
}

// respond is the end of every handler: the error, 204 when there is nothing to say, or the body.
func respond(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	switch {
	case err != nil:
		writeError(w, r, err)
	case status == http.StatusNoContent:
		w.WriteHeader(status)
	default:
		httpx.WriteJSON(w, status, body)
	}
}

func id(n uint64) string { return strconv.FormatUint(n, 10) }

// pathID: an id that does not parse names nothing.
func pathID(r *http.Request) (uint64, error) {
	n, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, staff.ErrNotFound
	}
	return n, nil
}

type account struct {
	ID          string     `json:"id"`
	Account     string     `json:"account"`
	Name        string     `json:"name"`
	State       int        `json:"state"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

func toAccount(a accountRow) account {
	return account{id(a.ID), a.Account, a.Name, a.State, a.LastLoginAt}
}

type kolItem struct {
	account
	AvatarURL   *string `json:"avatar_url"`
	Bio         string  `json:"bio"`
	FansBase    uint32  `json:"fans_base"`
	Follows     int     `json:"follows"`
	Posts       int     `json:"posts"`
	PostsHidden bool    `json:"posts_hidden"`
}

func (h *Handler) toKol(k kolRow) kolItem {
	return kolItem{toAccount(k.accountRow), h.URLs.Avatar(k.ID, k.AvatarKey), k.Bio, k.FansBase, k.Follows, k.Posts, k.PostsHidden}
}

func search(r *http.Request) string { return strings.TrimSpace(r.URL.Query().Get("q")) }

func (h *Handler) ListKols(w http.ResponseWriter, r *http.Request) {
	p, before, err := httpx.IDPage(r)
	var rows []kolRow
	if err == nil {
		rows, err = h.Store.Kols(r.Context(), search(r), before, p.Limit+1)
	}
	respond(w, r, http.StatusOK, httpx.Cut(rows, p, func(k kolRow) []string { return []string{id(k.ID)} }, h.toKol), err)
}

func (h *Handler) GetKol(w http.ResponseWriter, r *http.Request) {
	kolID, err := pathID(r)
	h.writeKol(w, r, kolID, err)
}

func (h *Handler) writeKol(w http.ResponseWriter, r *http.Request, kolID uint64, err error) {
	var k kolRow
	if err == nil {
		k, err = h.Store.Kol(r.Context(), kolID)
	}
	respond(w, r, http.StatusOK, h.toKol(k), err)
}

// login is shown once; the server keeps a hash of the password.
type login struct {
	URL      string `json:"url"`
	Account  string `json:"account"`
	Password string `json:"password"`
}

// newAccount checks what every account needs.
func newAccount(account, name string) (string, string, error) {
	if account = strings.TrimSpace(account); !staff.ValidAccount(account) {
		return "", "", httpx.InvalidArgument("account")
	}
	name, err := httpx.Text(name, "name", 1, 32)
	return account, name, err
}

func (h *Handler) CreateKol(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Account  string `json:"account"`
		Name     string `json:"name"`
		FansBase uint32 `json:"fans_base"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil {
		b.Account, b.Name, err = newAccount(b.Account, b.Name)
	}
	out := login{URL: h.KolURL, Account: b.Account}
	if err == nil {
		err = h.write(r, func(tx *sql.Tx) (string, error) {
			password, err := staff.CreateKol(r.Context(), tx, b.Account, b.Name, b.FansBase, h.now())
			out.Password = password
			return "创建 KOL " + b.Name + "（" + b.Account + "）", err
		})
	}
	respond(w, r, http.StatusCreated, out, err)
}

func (h *Handler) CreateReviewer(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Account string `json:"account"`
		Name    string `json:"name"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil {
		b.Account, b.Name, err = newAccount(b.Account, b.Name)
	}
	out := login{URL: h.ReviewURL, Account: b.Account}
	if err == nil {
		err = h.write(r, func(tx *sql.Tx) (string, error) {
			password, err := staff.CreateStaff(r.Context(), tx, b.Account, b.Name, false, h.now())
			out.Password = password
			return "创建审核员 " + b.Name + "（" + b.Account + "）", err
		})
	}
	respond(w, r, http.StatusCreated, out, err)
}

func (h *Handler) PatchKol(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name     string  `json:"name"`
		Bio      *string `json:"bio"`
		FansBase *uint32 `json:"fans_base"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil {
		b.Name, err = httpx.Text(b.Name, "name", 1, 32)
	}
	switch {
	case err != nil:
	case b.Bio == nil: // empty and 0 are values: one that was left out must not become them
		err = httpx.InvalidArgument("bio")
	case b.FansBase == nil:
		err = httpx.InvalidArgument("fans_base")
	default:
		*b.Bio, err = httpx.Text(*b.Bio, "bio", 0, 500)
	}
	var kolID uint64
	if err == nil {
		kolID, err = pathID(r)
	}
	if err == nil {
		err = h.write(r, func(tx *sql.Tx) (string, error) {
			name, err := kolName(r.Context(), tx, kolID)
			if err == nil {
				err = updateKol(r.Context(), tx, kolID, b.Name, *b.Bio, *b.FansBase)
			}
			return "修改 KOL " + name + " 的资料，冷启动粉丝 " + strconv.FormatUint(uint64(*b.FansBase), 10), err
		})
	}
	h.writeKol(w, r, kolID, err)
}

func (h *Handler) AvatarUpload(w http.ResponseWriter, r *http.Request) {
	kolID, err := pathID(r)
	if err == nil {
		err = h.write(r, func(tx *sql.Tx) (string, error) {
			name, err := kolName(r.Context(), tx, kolID)
			return "上传 KOL " + name + " 的新头像", err
		})
	}
	respond(w, r, http.StatusOK, map[string]any{"upload": h.Kols.Avatar(kolID)}, err)
}

func (h *Handler) ListReviewers(w http.ResponseWriter, r *http.Request) {
	p, before, err := httpx.IDPage(r)
	var rows []accountRow
	if err == nil {
		rows, err = h.Store.Reviewers(r.Context(), before, p.Limit+1)
	}
	respond(w, r, http.StatusOK, httpx.Cut(rows, p, func(a accountRow) []string { return []string{id(a.ID)} }, toAccount), err)
}

func (h *Handler) ResetKol(w http.ResponseWriter, r *http.Request) {
	h.reset(w, r, staff.Kols, " KOL", h.KolURL)
}

func (h *Handler) ResetReviewer(w http.ResponseWriter, r *http.Request) {
	h.reset(w, r, staff.Reviewers, "审核员", h.ReviewURL)
}

func (h *Handler) reset(w http.ResponseWriter, r *http.Request, a staff.Accounts, called, url string) {
	accountID, err := pathID(r)
	out := login{URL: url}
	if err == nil {
		err = h.write(r, func(tx *sql.Tx) (string, error) {
			account, name, password, err := staff.Reset(r.Context(), tx, a, accountID)
			out.Account, out.Password = account, password
			return "重置" + called + " " + name + " 的密码和二步验证", err
		})
	}
	respond(w, r, http.StatusOK, out, err)
}

func (h *Handler) StopKol(w http.ResponseWriter, r *http.Request) {
	h.stop(w, r, staff.Kols, " KOL")
}

func (h *Handler) StopReviewer(w http.ResponseWriter, r *http.Request) {
	h.stop(w, r, staff.Reviewers, "审核员")
}

func (h *Handler) stop(w http.ResponseWriter, r *http.Request, a staff.Accounts, called string) {
	var b struct {
		Stopped   *bool `json:"stopped"`
		HidePosts bool  `json:"hide_posts"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	if err == nil && b.Stopped == nil {
		err = httpx.InvalidArgument("stopped")
	}
	var accountID uint64
	if err == nil {
		accountID, err = pathID(r)
	}
	if err == nil {
		err = h.write(r, func(tx *sql.Tx) (string, error) {
			name, err := staff.SetStopped(r.Context(), tx, a, accountID, *b.Stopped)
			what := "恢复" + called + " " + name
			if *b.Stopped {
				what = "停用" + called + " " + name
			}
			if err == nil && a == staff.Kols && (b.HidePosts || !*b.Stopped) {
				if *b.Stopped {
					what += "（同时隐藏帖子）"
				}
				err = showPosts(r.Context(), tx, accountID, !*b.Stopped)
			}
			return what, err
		})
	}
	respond(w, r, http.StatusNoContent, nil, err)
}

func (h *Handler) KolStats(w http.ResponseWriter, r *http.Request) {
	kolID, err := pathID(r)
	var k kolRow
	if err == nil {
		k, err = h.Store.Kol(r.Context(), kolID)
	}
	var items []review.Figures
	if err == nil {
		items, err = h.Stats.Recent(r.Context(), r.URL.Query().Get("by"), h.Now(), kolID)
	}
	if err == nil && items == nil {
		err = httpx.InvalidArgument("by")
	}
	respond(w, r, http.StatusOK, map[string]any{"name": k.Name, "items": items}, err)
}

// AllStats is one day, week or month of every KOL who has ever logged in.
func (h *Handler) AllStats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var back uint64
	var err error
	if q.Has("back") {
		if back, err = strconv.ParseUint(q.Get("back"), 10, 64); err != nil || back > 999 {
			err = httpx.InvalidArgument("back")
		}
	}
	starts, end, ok := review.Periods(q.Get("by"), h.Now(), int(back), 1)
	if err == nil && !ok {
		err = httpx.InvalidArgument("by")
	}
	var kols []accountRow
	if err == nil {
		kols, err = h.Store.InUse(r.Context())
	}
	var ids []uint64
	for _, k := range kols {
		ids = append(ids, k.ID)
	}
	var figures map[uint64][]review.Figures
	if err == nil {
		figures, err = h.Stats.Stats(r.Context(), starts, end, ids...)
	}
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		review.Figures
	}
	items := []item{}
	if err == nil {
		for _, k := range kols {
			items = append(items, item{id(k.ID), k.Name, figures[k.ID][0]})
		}
	}
	respond(w, r, http.StatusOK, map[string]any{"from": starts[0].Format(time.DateOnly), "items": items}, err)
}

type setting struct {
	Key     string   `json:"key"`
	Now     string   `json:"now"`
	Spare   []string `json:"spare"`
	Adopted bool     `json:"adopted"`
}

// field is one of the five values of a row; may is nil where any will do.
type field struct {
	key   string
	value *string
	may   []string
}

func (h *Handler) fields(row *domains.Row) []field {
	return []field{{"drive", &row.Drive, h.Domains.DriveHosts}, {"find", &row.Find, h.Domains.FindHosts}, {"static", &row.Static, nil}, {"video", &row.Video, nil}, {"mail", &row.Mail, h.Domains.Mails}}
}

func (h *Handler) GetDomains(w http.ResponseWriter, r *http.Request) {
	row, err := h.Domains.Store.Get(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	used := h.Domains.Current()
	inUse := h.fields(&used)
	items := []setting{}
	for i, s := range h.fields(row) { // the row is there: the API service does not start without it
		item := setting{Key: s.key, Now: *s.value, Adopted: *s.value == *inUse[i].value}
		if s.may != nil {
			item.Spare = slices.DeleteFunc(slices.Clone(s.may), func(host string) bool { return host == *s.value })
		}
		items = append(items, item)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// SetDomain is admin domain set for one value, without --no-check.
func (h *Handler) SetDomain(w http.ResponseWriter, r *http.Request) {
	var b struct {
		To string `json:"to"`
	}
	err := httpx.DecodeJSON(w, r, &b)
	var cur *domains.Row
	if err == nil {
		cur, err = h.Domains.Store.Get(r.Context())
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	next := *cur
	fields := h.fields(&next)
	i := slices.IndexFunc(fields, func(f field) bool { return f.key == r.PathValue("key") })
	if i < 0 {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	s := fields[i]
	*s.value = strings.TrimSpace(b.To)
	if next.Clean() != nil || s.may != nil && !slices.Contains(s.may, *s.value) {
		httpx.WriteError(w, r, httpx.InvalidArgument("to"))
		return
	}
	next = domains.Changes(*cur, next)
	said := next.Said()
	if said == "" { // it is so already
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := domains.Reach(r.Context(), cur.List, next); err != nil {
		slog.Warn("domain not changed", "key", s.key, "err", err.Error())
		httpx.WriteError(w, r, httpx.ErrNotReachable)
		return
	}
	err = h.write(r, func(tx *sql.Tx) (string, error) {
		return said, domains.Set(r.Context(), tx, next, false)
	})
	respond(w, r, http.StatusNoContent, nil, err)
}

type logItem struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	Who  string    `json:"who"`
	What string    `json:"what"`
}

func (h *Handler) Log(w http.ResponseWriter, r *http.Request) {
	p, before, err := httpx.IDPage(r)
	var rows []logRow
	if err == nil {
		rows, err = h.Store.Log(r.Context(), search(r), before, p.Limit+1)
	}
	respond(w, r, http.StatusOK, httpx.Cut(rows, p, func(l logRow) []string { return []string{id(l.ID)} },
		func(l logRow) logItem { return logItem{id(l.ID), l.At, l.Who, l.What} }), err)
}
