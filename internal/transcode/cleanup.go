package transcode

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

const (
	staleAfter = 24 * time.Hour
	// maxOrphans caps the objects one sweep may delete (contract). Deleted videos are normally removed by
	// the API right after commit, so the sweep only sees leftovers; a video of over ~33 minutes whose
	// delete failed exceeds the cap on its own and needs an operator, which is the point of the alert.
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
			unlock := w.lockSlot(videoSlot(id)) // not between an upload's move to originals/ and its 1 -> 2
			if st, err := w.st.videoStatus(ctx, id); err == nil && st != videoQueued {
				w.cleanLocal(id)
			}
			unlock()
		}
	}
	// Avatar job directories are removed when the upload finishes; these are left by a crash.
	dirs, _ := filepath.Glob(filepath.Join(w.Dir, "work", "avatar-*"))
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil && w.Now().Sub(fi.ModTime()) > time.Hour {
			w.box.removeTree(d)
		}
	}
	return nil
}

// sweepOrphans removes stored objects older than 24h that no database row accounts for: segments of a
// video that is gone or never became playable, and avatar files that are not the KOL's current one.
// Guard rails (contract): only objects older than 24h; above maxOrphans objects nothing is deleted and an
// alert is logged; with DeleteOrphans off it only logs what it would delete.
func (w *Worker) sweepOrphans(ctx context.Context, cutoff time.Time) error {
	videoKeys, err := w.orphanSegments(ctx, cutoff)
	if err != nil {
		return err
	}
	avatarKeys, err := w.orphanAvatars(ctx, cutoff)
	if err != nil {
		return err
	}
	if n := len(videoKeys) + len(avatarKeys); n > maxOrphans {
		slog.Error("ALERT orphan sweep aborted: too many orphan objects, check for a bug before deleting anything",
			"segments", len(videoKeys), "avatars", len(avatarKeys), "cap", maxOrphans)
		return nil
	}
	for _, key := range append(append([]string{}, videoKeys...), avatarKeys...) {
		slog.Info("orphan object", "key", key, "deleting", w.DeleteOrphans)
	}
	if !w.DeleteOrphans {
		return nil
	}
	if err := media.DeleteKeys(ctx, w.Videos, videoKeys); err != nil {
		return err
	}
	return media.DeleteKeys(ctx, w.Public, avatarKeys)
}

// errTooMany stops a listing once the sweep is over its cap anyway.
var errTooMany = errors.New("over the orphan cap")

// orphanSegments lists old segments of videos that are neither queued (segments may be uploading right
// now) nor playable. It resolves statuses page by page and keeps only orphan keys, so memory follows the
// orphans, not the library; past the cap it stops listing.
func (w *Worker) orphanSegments(ctx context.Context, cutoff time.Time) ([]string, error) {
	var out []string
	known := map[uint64]bool{} // id -> orphan
	var page []media.Object
	flush := func() error {
		var ids []uint64
		for _, o := range page {
			if id, _ := idAfter(o.Key, "videos/"); !hasKey(known, id) {
				ids = append(ids, id)
				known[id] = false
			}
		}
		statuses, err := w.st.videoStatuses(ctx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			st := statuses[id]
			known[id] = st != videoQueued && st != videoPlayable
		}
		for _, o := range page {
			if id, _ := idAfter(o.Key, "videos/"); known[id] {
				out = append(out, o.Key)
			}
		}
		page = page[:0]
		if len(out) > maxOrphans {
			return errTooMany
		}
		return nil
	}
	err := w.Videos.List(ctx, "videos/", func(o media.Object) error {
		if _, ok := idAfter(o.Key, "videos/"); ok && o.Modified.Before(cutoff) {
			page = append(page, o)
		}
		if len(page) >= 1000 {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	if errors.Is(err, errTooMany) {
		err = nil
	}
	return out, err
}

func hasKey(m map[uint64]bool, k uint64) bool {
	_, ok := m[k]
	return ok
}

// orphanAvatars lists old avatar files that are not their KOL's current avatar.
func (w *Worker) orphanAvatars(ctx context.Context, cutoff time.Time) ([]string, error) {
	byKol := map[uint64][]string{}
	err := w.Public.List(ctx, "kols/", func(o media.Object) error {
		if id, ok := idAfter(o.Key, "kols/"); ok && o.Modified.Before(cutoff) {
			byKol[id] = append(byKol[id], o.Key)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	current, err := w.st.avatarKeys(ctx, mapKeys(byKol))
	if err != nil {
		return nil, err
	}
	var out []string
	for id, keys := range byKol {
		for _, key := range keys {
			if cur, ok := current[id]; !ok || cur == "" || key != media.AvatarObject(id, cur) {
				out = append(out, key)
			}
		}
	}
	return out, nil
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
