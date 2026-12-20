// Package drive is M2 (saved folders) and, later, M3 playback.
package drive

import (
	"net/http"
	"strconv"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/user"
)

const maxDatetimeUnix = 253402300799 // 9999-12-31T23:59:59Z

type Handler struct {
	Store      *Store
	Now        func() time.Time
	StaticHost string
}

type kolBrief struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	AvatarURL *string `json:"avatar_url"`
}

type savedFolder struct {
	FolderID string    `json:"folder_id"`
	Name     string    `json:"name"`
	Kol      kolBrief  `json:"kol"`
	SavedAt  time.Time `json:"saved_at"`
}

type video struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	DurationSec *uint32 `json:"duration_sec"`
}

func (h *Handler) CreateSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FolderID string `json:"folder_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	folderID, err := strconv.ParseUint(req.FolderID, 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.InvalidArgument("folder_id"))
		return
	}
	res, err := h.Store.Save(r.Context(), user.FromContext(r.Context()).ID, folderID, h.Now().UTC().Truncate(time.Second))
	switch {
	case err != nil:
		httpx.WriteError(w, r, err)
	case res == saveNotFound:
		httpx.WriteError(w, r, httpx.ErrNotFound)
	case res == saveNotSavable:
		httpx.WriteError(w, r, httpx.ErrNotSavable)
	default:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"folder_id": strconv.FormatUint(folderID, 10), "already_saved": res == saveAlready})
	}
}

func (h *Handler) ListSaves(w http.ResponseWriter, r *http.Request) {
	p, err := httpx.ParsePage(r, 2)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var after *savedRow
	if p.Cursor != nil {
		sec, err1 := strconv.ParseInt(p.Cursor[0], 10, 64)
		id, err2 := strconv.ParseUint(p.Cursor[1], 10, 64)
		// Outside DATETIME's range the driver fails, which would surface as 500.
		if err1 != nil || err2 != nil || sec < 0 || sec > maxDatetimeUnix {
			httpx.WriteError(w, r, httpx.InvalidArgument("cursor"))
			return
		}
		after = &savedRow{SavedAt: time.Unix(sec, 0).UTC(), FolderID: id}
	}
	rows, err := h.Store.Saves(r.Context(), user.FromContext(r.Context()).ID, after, p.Limit+1)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := httpx.List[savedFolder]{Items: []savedFolder{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		last := rows[len(rows)-1]
		c := httpx.Cursor(strconv.FormatInt(last.SavedAt.Unix(), 10), strconv.FormatUint(last.FolderID, 10))
		out.NextCursor = &c
	}
	for _, s := range rows {
		out.Items = append(out.Items, savedFolder{
			FolderID: strconv.FormatUint(s.FolderID, 10),
			Name:     s.Name,
			Kol: kolBrief{
				ID:        strconv.FormatUint(s.KolID, 10),
				Name:      s.KolName,
				AvatarURL: media.AvatarURL(h.StaticHost, s.KolID, s.AvatarKey),
			},
			SavedAt: s.SavedAt,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// DeleteSave answers 204 whether or not the save existed.
func (h *Handler) DeleteSave(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.Unsave(r.Context(), user.FromContext(r.Context()).ID, folderID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ListVideos(w http.ResponseWriter, r *http.Request) {
	folderID, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := httpx.ParsePage(r, 1)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var afterID uint64
	if p.Cursor != nil {
		if afterID, err = strconv.ParseUint(p.Cursor[0], 10, 64); err != nil {
			httpx.WriteError(w, r, httpx.InvalidArgument("cursor"))
			return
		}
	}
	rows, saved, err := h.Store.Videos(r.Context(), user.FromContext(r.Context()).ID, folderID, afterID, p.Limit+1)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !saved {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	out := httpx.List[video]{Items: []video{}}
	if len(rows) > p.Limit {
		rows = rows[:p.Limit]
		c := httpx.Cursor(strconv.FormatUint(rows[len(rows)-1].ID, 10))
		out.NextCursor = &c
	}
	for _, v := range rows {
		out.Items = append(out.Items, video{ID: strconv.FormatUint(v.ID, 10), Title: v.Title, DurationSec: v.DurationSec})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// pathID reads {folder_id}; an id that does not parse names no resource, so it is NOT_FOUND.
func pathID(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	id, err := strconv.ParseUint(r.PathValue("folder_id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return 0, false
	}
	return id, true
}
