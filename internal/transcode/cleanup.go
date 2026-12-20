package transcode

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

const (
	staleAfter = 24 * time.Hour
	// maxOrphans caps one sweep. It counts videos and avatars, not objects: a one-hour video alone is
	// 1800 segments, so a cap on objects would trip on the first ordinary deleted video.
	maxOrphans = 1000
)

// beijing is UTC+8 without DST; a fixed zone avoids depending on the machine's tzdata.
var beijing = time.FixedZone("CST", 8*3600)

// RunDaily runs Cleanup every day at 04:00 Beijing time.
func (w *Worker) RunDaily(ctx context.Context) {
	for {
		now := w.Now().In(beijing)
		next := time.Date(now.Year(), now.Month(), now.Day(), 4, 0, 0, 0, beijing)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(now)):
			w.Cleanup(ctx)
		}
	}
}

// Cleanup is the daily task: stale tus uploads, uploads never finished, local leftovers, orphan objects.
// Each step logs its own failure and the next still runs.
func (w *Worker) Cleanup(ctx context.Context) {
	cutoff := w.Now().Add(-staleAfter)
	if err := w.removeStaleTus(cutoff); err != nil {
		slog.Error("cleanup tus", "err", err.Error())
	}
	if n, err := w.st.expireUploads(ctx, cutoff.UTC().Truncate(time.Second)); err != nil {
		slog.Error("cleanup expire uploads", "err", err.Error())
	} else if n > 0 {
		slog.Info("cleanup expired uploads", "videos", n)
	}
	if err := w.removeLocalLeftovers(ctx); err != nil {
		slog.Error("cleanup local", "err", err.Error())
	}
	if err := w.sweepOrphans(ctx, cutoff); err != nil {
		slog.Error("cleanup orphans", "err", err.Error())
	}
}

// removeStaleTus deletes partial uploads (data and .info) untouched for 24h; their tokens have expired.
func (w *Worker) removeStaleTus(cutoff time.Time) error {
	dir := filepath.Join(w.Dir, "tus")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(cutoff) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// removeLocalLeftovers deletes originals, job directories and start counters of videos no longer queued,
// e.g. deleted while waiting. Running jobs are left alone.
func (w *Worker) removeLocalLeftovers(ctx context.Context) error {
	seen := map[uint64]bool{}
	for _, sub := range []string{"originals", "work", "starts"} {
		entries, err := os.ReadDir(filepath.Join(w.Dir, sub))
		if err != nil {
			return err
		}
		for _, e := range entries {
			if id, ok := parseID(e.Name()); ok {
				seen[id] = true
			}
		}
	}
	ids := make([]uint64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	statuses, err := w.st.videoStatuses(ctx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if statuses[id] != videoQueued && !w.isRunning(id) {
			w.cleanLocal(id)
		}
	}
	return nil
}

// sweepOrphans removes stored objects older than 24h that no database row accounts for: segments of a
// video that is gone or never became playable, and avatar files that are not the KOL's current one.
// Guard rails (contract): only objects older than 24h; above maxOrphans nothing is deleted and an alert
// is logged; with DeleteOrphans off it only logs what it would delete.
func (w *Worker) sweepOrphans(ctx context.Context, cutoff time.Time) error {
	videoKeys := map[uint64][]string{}
	err := w.Videos.List(ctx, "videos/", func(o media.Object) error {
		if id, ok := idAfter(o.Key, "videos/"); ok && o.Modified.Before(cutoff) {
			videoKeys[id] = append(videoKeys[id], o.Key)
		}
		return nil
	})
	if err != nil {
		return err
	}
	type avatarObj struct {
		kolID uint64
		key   string
	}
	var avatars []avatarObj
	err = w.Public.List(ctx, "kols/", func(o media.Object) error {
		if id, ok := idAfter(o.Key, "kols/"); ok && o.Modified.Before(cutoff) {
			avatars = append(avatars, avatarObj{id, o.Key})
		}
		return nil
	})
	if err != nil {
		return err
	}

	statuses, err := w.st.videoStatuses(ctx, mapKeys(videoKeys))
	if err != nil {
		return err
	}
	var orphanVideos []uint64
	for id := range videoKeys {
		// Queued videos may be uploading segments right now; playable ones are in use.
		if st := statuses[id]; st != videoQueued && st != videoPlayable {
			orphanVideos = append(orphanVideos, id)
		}
	}
	kolIDs := map[uint64][]string{}
	for _, a := range avatars {
		kolIDs[a.kolID] = nil
	}
	current, err := w.st.avatarKeys(ctx, mapKeys(kolIDs))
	if err != nil {
		return err
	}
	var orphanAvatars []string
	for _, a := range avatars {
		if key, ok := current[a.kolID]; !ok || key == "" || a.key != media.AvatarObject(a.kolID, key) {
			orphanAvatars = append(orphanAvatars, a.key)
		}
	}

	if n := len(orphanVideos) + len(orphanAvatars); n > maxOrphans {
		slog.Error("ALERT orphan sweep aborted: too many orphans, check for a bug before deleting anything",
			"videos", len(orphanVideos), "avatars", len(orphanAvatars), "cap", maxOrphans)
		return nil
	}
	for _, id := range orphanVideos {
		slog.Info("orphan video objects", "video_id", id, "objects", len(videoKeys[id]), "deleting", w.DeleteOrphans)
		if w.DeleteOrphans {
			if err := media.DeleteKeys(ctx, w.Videos, videoKeys[id]); err != nil {
				return err
			}
		}
	}
	for _, key := range orphanAvatars {
		slog.Info("orphan avatar", "key", key, "deleting", w.DeleteOrphans)
	}
	if w.DeleteOrphans && len(orphanAvatars) > 0 {
		return media.DeleteKeys(ctx, w.Public, orphanAvatars)
	}
	return nil
}

// idAfter parses the id in "<prefix><id>/...".
func idAfter(key, prefix string) (uint64, bool) {
	rest, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return 0, false
	}
	s, _, ok := strings.Cut(rest, "/")
	if !ok {
		return 0, false
	}
	return parseID(s)
}

func mapKeys[V any](m map[uint64]V) []uint64 {
	out := make([]uint64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
