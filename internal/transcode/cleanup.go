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
		slog.Info("cleanup expired uploads", "videos_and_posts", n)
	}
	if err := w.removeLocalLeftovers(ctx); err != nil {
		slog.Error("cleanup local", "err", err.Error())
	}
	if err := w.sweepOrphans(ctx, cutoff); err != nil {
		slog.Error("cleanup orphans", "err", err.Error())
	}
}

// removeStaleTus deletes uploads not finished yet (data and .info, partial or pending) untouched for 24h;
// their tokens have expired.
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

// removeLocalLeftovers deletes originals, job directories and start counters of jobs no longer queued,
// e.g. deleted while waiting. Running jobs are left alone.
func (w *Worker) removeLocalLeftovers(ctx context.Context) error {
	seen := map[bool]map[uint64]bool{false: {}, true: {}} // post? -> ids
	for _, sub := range []string{"originals", "work", "starts"} {
		entries, err := os.ReadDir(filepath.Join(w.Dir, sub))
		if err != nil {
			return err
		}
		for _, e := range entries {
			if j, ok := parseJob(e.Name()); ok {
				seen[j.post][j.id] = true
			}
		}
	}
	for _, post := range []bool{false, true} {
		ids := mapKeys(seen[post])
		table := job{post: post}.table()
		statuses, err := w.st.statuses(ctx, table, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			j := job{post: post, id: id}
			if statuses[id] == rowQueued || w.isRunning(j) {
				continue
			}
			unlock := w.lockSlot(j.slot()) // not between an upload's link into originals/ and its 1 -> 2
			if st, err := w.st.statuses(ctx, table, []uint64{id}); err == nil && st[id] != rowQueued {
				w.cleanLocal(j)
			}
			unlock()
		}
	}
	// Image job directories are removed when the upload finishes; these are left by a crash. "avatar-*"
	// is the name M4 used; kept so directories left before the rename are removed too.
	dirs, _ := filepath.Glob(filepath.Join(w.Dir, "work", "image-*"))
	old, _ := filepath.Glob(filepath.Join(w.Dir, "work", "avatar-*"))
	dirs = append(dirs, old...)
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil && w.Now().Sub(fi.ModTime()) > time.Hour {
			w.box.removeTree(d)
		}
	}
	return nil
}

// sweepOrphans removes stored objects older than 24h that no database row accounts for: segments of a
// video that is gone, failed or never uploaded, avatar files that are not the KOL's current one, cover
// files that are not the video's current one, and media of posts that are gone or were never saved.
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
	coverKeys, err := w.orphanCovers(ctx, cutoff)
	if err != nil {
		return err
	}
	postKeys, err := w.orphanPosts(ctx, cutoff)
	if err != nil {
		return err
	}
	staticKeys := append(append(avatarKeys, coverKeys...), postKeys...)
	if n := len(videoKeys) + len(staticKeys); n > maxOrphans {
		slog.Error("ALERT orphan sweep aborted: too many orphan objects, check for a bug before deleting anything",
			"segments", len(videoKeys), "avatars", len(avatarKeys), "covers", len(coverKeys), "post_media", len(postKeys), "cap", maxOrphans)
		return nil
	}
	for _, key := range append(append([]string{}, videoKeys...), staticKeys...) {
		slog.Info("orphan object", "key", key, "deleting", w.DeleteOrphans)
	}
	if !w.DeleteOrphans {
		return nil
	}
	if err := media.DeleteKeys(ctx, w.Videos, videoKeys); err != nil {
		return err
	}
	return media.DeleteKeys(ctx, w.Static, staticKeys)
}

// orphansByPage lists old objects under prefix and hands them to orphans 1000 at a time, which returns
// the page's orphan keys: the database is asked once per page and memory follows the orphans, not the
// library. Past the cap it stops listing, since the sweep aborts anyway.
func orphansByPage(ctx context.Context, b media.Bucket, prefix string, cutoff time.Time,
	orphans func(page []media.Object) ([]string, error)) ([]string, error) {
	var out []string
	var page []media.Object
	flush := func() error {
		keys, err := orphans(page)
		if err != nil {
			return err
		}
		out = append(out, keys...)
		page = page[:0]
		if len(out) > maxOrphans {
			return errTooMany
		}
		return nil
	}
	err := b.List(ctx, prefix, func(o media.Object) error {
		if o.Modified.Before(cutoff) {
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

// errTooMany stops a listing once the sweep is over its cap anyway.
var errTooMany = errors.New("over the orphan cap")

// orphanPosts lists old post media whose post is gone, or is a version that was never saved, because saving it broke off.
// Every other post keeps its own, a failed or a refused one too, since its KOL goes on from there. An object of a live post outside the post's directory (posts/{id}-{dir}/) is
// not deleted but alerted: it means POST_DIR_SIGN_KEY is wrong, and deleting would take every post's
// media. A key with no post id in it is an orphan.
func (w *Worker) orphanPosts(ctx context.Context, cutoff time.Time) ([]string, error) {
	return orphansByPage(ctx, w.Static, "posts/", cutoff, func(page []media.Object) ([]string, error) {
		var ids []uint64
		for _, o := range page {
			if id, ok := postIDOf(o.Key); ok {
				ids = append(ids, id)
			}
		}
		owners, err := w.st.postOwners(ctx, ids)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, o := range page {
			id, ok := postIDOf(o.Key)
			switch {
			case !ok || owners[id] == "":
				out = append(out, o.Key)
			case !strings.HasPrefix(o.Key, w.postPrefix(id)):
				slog.Error("ALERT post object outside its post's directory, not deleted: check POST_DIR_SIGN_KEY", "key", o.Key)
			}
		}
		return out, nil
	})
}

// postIDOf parses the id in "posts/{id}-{dir}/...".
func postIDOf(key string) (uint64, bool) {
	rest, _ := strings.CutPrefix(key, "posts/")
	s, _, ok := strings.Cut(rest, "-")
	if !ok {
		return 0, false
	}
	return parseID(s)
}

// orphanSegments lists old segments of videos that are gone, failed or were never uploaded. While a video is queued its
// segments may be on their way right now, and one that was turned down is still looked at by its reviewer. A video's segments span pages, so its verdict is kept across them. Keys with no
// video id are left alone.
func (w *Worker) orphanSegments(ctx context.Context, cutoff time.Time) ([]string, error) {
	known := map[uint64]bool{} // id -> orphan
	return orphansByPage(ctx, w.Videos, "videos/", cutoff, func(page []media.Object) ([]string, error) {
		var ids []uint64
		for _, o := range page {
			if id, ok := idAfter(o.Key, "videos/"); ok && !hasKey(known, id) {
				ids = append(ids, id)
				known[id] = false
			}
		}
		statuses, err := w.st.statuses(ctx, "videos", ids)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			st := statuses[id] // 0 when it is gone
			known[id] = st < videoQueued || st == videoFailed
		}
		var out []string
		for _, o := range page {
			if id, ok := idAfter(o.Key, "videos/"); ok && known[id] {
				out = append(out, o.Key)
			}
		}
		return out, nil
	})
}

func hasKey(m map[uint64]bool, k uint64) bool {
	_, ok := m[k]
	return ok
}

// orphanAvatars lists old avatar files that are not their KOL's current avatar.
func (w *Worker) orphanAvatars(ctx context.Context, cutoff time.Time) ([]string, error) {
	byKol := map[uint64][]string{}
	err := w.Static.List(ctx, "kols/", func(o media.Object) error {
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

// orphanCovers lists old cover files that are not their video's current cover, including every cover of
// a video that is gone. Keys with no video id are left alone.
func (w *Worker) orphanCovers(ctx context.Context, cutoff time.Time) ([]string, error) {
	return orphansByPage(ctx, w.Static, "covers/", cutoff, func(page []media.Object) ([]string, error) {
		var ids []uint64
		for _, o := range page {
			if id, ok := idAfter(o.Key, "covers/"); ok {
				ids = append(ids, id)
			}
		}
		current, err := w.st.coverKeys(ctx, ids)
		if err != nil {
			return nil, err
		}
		var out []string
		for _, o := range page {
			id, ok := idAfter(o.Key, "covers/")
			if cur := current[id]; ok && (cur == "" || o.Key != media.CoverObject(id, cur)) {
				out = append(out, o.Key)
			}
		}
		return out, nil
	})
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
