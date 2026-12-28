// Package kol is the KOL back office: profile, posts, and the videos of their folders (M4).
package kol

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/review"
)

type Store struct{ DB *sql.DB }

type profile struct {
	ID             uint64
	Account, Name  string
	Bio            string
	AvatarKey      *string
	FansBase, Fans uint64
}

// Profile counts follows live: there is no counter column to drift (data rule 1).
func (s *Store) Profile(ctx context.Context, id uint64) (*profile, error) {
	var p profile
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, account, name, bio, avatar_key, fans_base, fans_base + (SELECT COUNT(*) FROM follows WHERE kol_id = k.id)
		 FROM kols k WHERE id = ?`, id).Scan(&p.ID, &p.Account, &p.Name, &p.Bio, &p.AvatarKey, &p.FansBase, &p.Fans)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, review.ErrNotFound
	}
	return &p, err
}

// UpdateProfile sets the fields that are not nil.
func (s *Store) UpdateProfile(ctx context.Context, id uint64, name, bio *string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE kols SET name = COALESCE(?, name), bio = COALESCE(?, bio) WHERE id = ?`, name, bio, id)
	return err
}

// RenameFolder reports ErrNotFound when the folder does not exist or is not this KOL's. No verdict is about the name, so it
// needs none of what LockFolder is for.
func (s *Store) RenameFolder(ctx context.Context, kolID, folderID uint64, name string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE folders SET name = ? WHERE id = ? AND kol_id = ?`, name, folderID, kolID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return s.ownsFolder(ctx, kolID, folderID) // 0 rows may only mean "same name"
}

func (s *Store) ownsFolder(ctx context.Context, kolID, folderID uint64) error {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM folders WHERE id = ? AND kol_id = ?`, folderID, kolID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return review.ErrNotFound
	}
	return err
}

// lockFolder starts a transaction with review.LockFolder.
func (s *Store) lockFolder(ctx context.Context, kolID, folderID uint64) (*sql.Tx, review.State, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, review.State{}, err
	}
	state, err := review.LockFolder(ctx, tx, kolID, folderID)
	if err != nil {
		tx.Rollback()
	}
	return tx, state, err
}

type videoRow struct {
	ID          uint64
	Position    uint32
	Title       string
	DurationSec *uint32
	Status      int
	SizeBytes   uint64
	CoverKey    *string
	Reason      *string
	CreatedAt   time.Time
}

const videoColumns = `v.id, v.position, v.title, v.duration_sec, v.status, v.size_bytes, v.cover_key, v.reason, v.created_at`

func scanVideo(sc interface{ Scan(...any) error }) (videoRow, error) {
	var v videoRow
	err := sc.Scan(&v.ID, &v.Position, &v.Title, &v.DurationSec, &v.Status, &v.SizeBytes, &v.CoverKey, &v.Reason, &v.CreatedAt)
	return v, err
}

// videoCursor is the sort key of a folder's video list: (position, id), both ascending.
type videoCursor struct {
	Position uint32
	ID       uint64
}

// FolderVideos lists every video of the folder, any status, in the KOL's order; after is the last
// (position, id) of the previous page, zero on the first.
func (s *Store) FolderVideos(ctx context.Context, kolID, folderID uint64, after videoCursor, limit int) ([]videoRow, error) {
	if err := s.ownsFolder(ctx, kolID, folderID); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+videoColumns+` FROM videos v WHERE v.folder_id = ? AND (v.position > ? OR v.position = ? AND v.id > ?)
		 ORDER BY v.position, v.id LIMIT ?`,
		folderID, after.Position, after.Position, after.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []videoRow{}
	for rows.Next() {
		v, err := scanVideo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CreateVideo inserts an uploading video at the end of the folder. Nothing is added to what waits for a verdict.
func (s *Store) CreateVideo(ctx context.Context, kolID, folderID uint64, title string, size uint64, now time.Time) (videoRow, error) {
	v := videoRow{Title: title, Status: review.VideoUploading, SizeBytes: size, CreatedAt: now}
	tx, state, err := s.lockFolder(ctx, kolID, folderID)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	if state.SentAt != nil {
		return v, review.ErrInvalidState
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM videos WHERE folder_id = ?`, folderID).Scan(&v.Position)
	if err != nil {
		return v, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO videos (folder_id, position, title, status, size_bytes, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		folderID, v.Position, title, v.Status, size, now)
	if err != nil {
		return v, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return v, err
	}
	v.ID = uint64(id)
	return v, tx.Commit()
}

// lockVideoFolder is lockFolder for the folder of a video. Which one that is never changes, so it is read before.
func (s *Store) lockVideoFolder(ctx context.Context, kolID, videoID uint64) (*sql.Tx, uint64, review.State, error) {
	var folderID uint64
	err := s.DB.QueryRowContext(ctx, `SELECT folder_id FROM videos WHERE id = ?`, videoID).Scan(&folderID)
	if errors.Is(err, sql.ErrNoRows) {
		err = review.ErrNotFound
	}
	if err != nil {
		return nil, 0, review.State{}, err
	}
	tx, state, err := s.lockFolder(ctx, kolID, folderID)
	return tx, folderID, state, err
}

// RenameVideo sets the title of one of this KOL's videos and returns the row.
func (s *Store) RenameVideo(ctx context.Context, kolID, videoID uint64, title string) (videoRow, error) {
	tx, _, _, err := s.lockVideoFolder(ctx, kolID, videoID)
	if err != nil {
		return videoRow{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE videos SET title = ? WHERE id = ?`, title, videoID); err != nil {
		return videoRow{}, err
	}
	v, err := scanVideo(tx.QueryRowContext(ctx, `SELECT `+videoColumns+` FROM videos v WHERE v.id = ?`, videoID))
	if errors.Is(err, sql.ErrNoRows) {
		return v, review.ErrNotFound // deleted between the lookup and the lock
	}
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

// DeleteVideo removes one of this KOL's videos, except those that wait for a verdict. A transcode still running finds the
// row gone at its conditional update and removes what it uploaded (concurrency rule 1). Without the newest video users
// could see, the publish time falls back to that of the one before.
func (s *Store) DeleteVideo(ctx context.Context, kolID, videoID uint64) error {
	tx, folderID, state, err := s.lockVideoFolder(ctx, kolID, videoID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status int // of now: the transcoder does not ask for the folder
	err = tx.QueryRowContext(ctx, `SELECT status FROM videos WHERE id = ? FOR UPDATE`, videoID).Scan(&status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return review.ErrNotFound
	case err != nil:
		return err
	case state.SentAt != nil && review.Judged(status):
		return review.ErrInvalidState
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM videos WHERE id = ?`, videoID); err != nil {
		return err
	}
	if review.Online(state.PostStatus) {
		// Only a verdict puts a post online or takes it offline, and that needs the folder too, so no lock is needed here.
		var postID uint64
		err = tx.QueryRowContext(ctx, `SELECT id FROM posts WHERE folder_id = ?`, folderID).Scan(&postID)
		if err == nil {
			err = review.SetPublishedAt(ctx, tx, folderID, postID)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetVideoOrder stores the KOL's order of a folder: ids must be exactly the folder's videos, in any status,
// each once; otherwise the list on the KOL's screen is stale and nothing changes (ErrInvalidState). The
// folder lock keeps the set fixed meanwhile, since creating and deleting a video take it too, so the
// videos are read without locks and then locked one by one through the primary key: only this folder's
// rows, no gaps (concurrency rule 2). Locking them through the folder index took them in position order
// with gap locks into the next folder, and deadlocked with the next folder's reorder and the daily expiry.
func (s *Store) SetVideoOrder(ctx context.Context, kolID, folderID uint64, ids []uint64) error {
	tx, _, err := s.lockFolder(ctx, kolID, folderID)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := videoIDs(ctx, tx, folderID)
	if err != nil {
		return err
	}
	slices.Sort(current)
	if !slices.Equal(current, slices.Sorted(slices.Values(ids))) {
		return review.ErrInvalidState
	}
	if len(ids) == 0 {
		return nil
	}
	// FIELD gives each id its 1-based place in the list, all in one statement. FORCE INDEX: when the folder
	// holds a good part of a small table, MySQL would rather scan the whole primary key and lock every row
	// of every folder. No folder_id condition either: the ids are the folder's.
	args := []any{}
	for _, id := range ids {
		args = append(args, id)
	}
	list := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	_, err = tx.ExecContext(ctx, `UPDATE videos FORCE INDEX (PRIMARY) SET position = FIELD(id, `+list+`) WHERE id IN (`+list+`)`,
		append(args, args...)...)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func videoIDs(ctx context.Context, tx *sql.Tx, folderID uint64) ([]uint64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM videos WHERE folder_id = ?`, folderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// OwnsVideo reports ErrNotFound unless the video is in one of this KOL's folders.
func (s *Store) OwnsVideo(ctx context.Context, kolID, videoID uint64) error {
	var one int
	err := s.DB.QueryRowContext(ctx,
		`SELECT 1 FROM videos v JOIN folders f ON f.id = v.folder_id WHERE v.id = ? AND f.kol_id = ?`, videoID, kolID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return review.ErrNotFound
	}
	return err
}

// Film is what playing one of this KOL's videos takes, as review.Store.Film.
func (s *Store) Film(ctx context.Context, kolID, videoID uint64) (playlist string, key []byte, err error) {
	if err = s.OwnsVideo(ctx, kolID, videoID); err != nil {
		return "", nil, err
	}
	return (&review.Store{DB: s.DB}).Film(ctx, videoID)
}

// summary is what puts a post into one of the KOL's lists, and in its place there.
type summary struct {
	review.State
	ID          uint64 // of the folder: every save gives the post another one
	Turned      bool   // the draft, or the one before it, was turned down
	Pinned      bool
	SavedAt     time.Time  // when the KOL saved last
	PublishedAt *time.Time // nil unless the post is online
}

const summaryColumns = review.StateColumns + `, f.id, d.reason IS NOT NULL, p.pinned_at > 0, COALESCE(d.created_at, p.created_at), p.published_at`

func (s *summary) fields() []any {
	return append(s.State.Fields(), &s.ID, &s.Turned, &s.Pinned, &s.SavedAt, &s.PublishedAt)
}

// lists are the five of the page. A post is in exactly one.
var lists = []string{"draft", "waiting", "rejected", "published", "hidden"}

func (s *summary) list() string {
	switch {
	case s.PostStatus == discover.StatusHidden:
		return "hidden"
	case review.Online(s.PostStatus):
		return "published"
	case s.Waits():
		return "waiting"
	case s.PostStatus == discover.StatusRefused:
		return "rejected"
	}
	return "draft"
}

// alert: something of it came to nothing, which its KOL learns nowhere else, because it has not changed the list, or has
// without a click of his.
func (s *summary) alert() bool {
	return s.Turned && !s.Waits() || s.Count[review.VideoRefused] > 0 || s.Count[review.VideoFailed] > 0 || s.Saved() == discover.StatusFailed
}

// place is where a post stands in its list, the latest first. A pin changes the order for users only.
type place struct {
	At time.Time
	ID uint64
}

func (s *summary) place() place {
	switch s.list() {
	case "published", "hidden":
		return place{*s.PublishedAt, s.ID}
	case "waiting":
		return place{*s.SentAt, s.ID}
	}
	return place{s.SavedAt, s.ID}
}

func (p place) compare(q place) int { return cmp.Or(p.At.Compare(q.At), cmp.Compare(p.ID, q.ID)) }

// Summaries reads all posts of a KOL. Which list a post is in is worked out, by the function that also works out whether it
// can be sent in and judged. SQL that says the same would be a second truth, and a KOL has hundreds of posts, not millions.
func (s *Store) Summaries(ctx context.Context, kolID uint64) ([]summary, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+summaryColumns+review.StateFrom+` WHERE f.kol_id = ?`, kolID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []summary
	for rows.Next() {
		var p summary
		if err := rows.Scan(p.fields()...); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// content is one version of a post: what was judged last, or what the KOL has saved since.
type content struct {
	ID                    uint64 // of the row, and so of the directory of its files
	Reason                *string
	Text                  string
	MediaType, MediaCount int
	Sizes                 json.RawMessage // posts.media_sizes
}

// postRow is a post with its folder.
type postRow struct {
	summary
	KolID       uint64
	Name        string // of the folder
	WasLive     bool
	Post, Draft content // Draft is empty when DraftStatus is 0
}

// saved is what the KOL saved last.
func (p *postRow) saved() content {
	if p.DraftStatus != 0 {
		return p.Draft
	}
	return p.Post
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// posts reads those of this KOL's posts that are there, by the id of the folder.
func posts(ctx context.Context, q queryer, kolID uint64, folderIDs ...uint64) (map[uint64]postRow, error) {
	out := map[uint64]postRow{}
	if len(folderIDs) == 0 {
		return out, nil
	}
	args := []any{kolID}
	for _, id := range folderIDs {
		args = append(args, id)
	}
	rows, err := q.QueryContext(ctx, `SELECT `+summaryColumns+`, f.kol_id, f.name, EXISTS (SELECT 1 FROM verdicts WHERE folder_id = f.id AND grade > 0),
			p.id, p.reason, p.text, p.media_type, p.media_count, p.media_sizes,
			COALESCE(d.id, 0), d.reason, COALESCE(d.text, ''), COALESCE(d.media_type, 0), COALESCE(d.media_count, 0), COALESCE(d.media_sizes, JSON_ARRAY())`+
		review.StateFrom+` WHERE f.kol_id = ? AND f.id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(folderIDs)), ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p postRow
		to := append(p.fields(), &p.KolID, &p.Name, &p.WasLive)
		for _, c := range []*content{&p.Post, &p.Draft} {
			to = append(to, &c.ID, &c.Reason, &c.Text, &c.MediaType, &c.MediaCount, &c.Sizes)
		}
		if err := rows.Scan(to...); err != nil {
			return nil, err
		}
		out[p.ID] = p
	}
	return out, rows.Err()
}

func post(ctx context.Context, q queryer, kolID, folderID uint64) (postRow, error) {
	found, err := posts(ctx, q, kolID, folderID)
	p, ok := found[folderID]
	if err == nil && !ok {
		err = review.ErrNotFound
	}
	return p, err
}

func (s *Store) Posts(ctx context.Context, kolID uint64, folderIDs ...uint64) (map[uint64]postRow, error) {
	return posts(ctx, s.DB, kolID, folderIDs...)
}

func (s *Store) Post(ctx context.Context, kolID, folderID uint64) (postRow, error) {
	return post(ctx, s.DB, kolID, folderID)
}

// CreatePost makes a folder and its post, which stay together for good. A text post has no files to wait for.
func (s *Store) CreatePost(ctx context.Context, kolID uint64, folderName string, c content, now time.Time) (postRow, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return postRow{}, err
	}
	defer tx.Rollback()
	folderID, err := insert(ctx, tx, `INSERT INTO folders (kol_id, name, created_at) VALUES (?, ?, ?)`, kolID, folderName, now)
	if err != nil {
		return postRow{}, err
	}
	status := discover.StatusUploading
	if c.MediaCount == 0 {
		status = discover.StatusComplete
	}
	if _, err := insertPost(ctx, tx, kolID, &folderID, c, status, now); err != nil {
		return postRow{}, err
	}
	p, err := post(ctx, tx, kolID, folderID)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insert(ctx context.Context, q execer, query string, args ...any) (uint64, error) {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return uint64(id), err
}

func insertPost(ctx context.Context, q execer, kolID uint64, folderID *uint64, c content, status int, now time.Time) (uint64, error) {
	return insert(ctx, q, `INSERT INTO posts (kol_id, folder_id, text, media_type, media_count, media_sizes, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		kolID, folderID, c.Text, c.MediaType, c.MediaCount, string(c.Sizes), status, now)
}

// InsertVersion makes the row of what a KOL saves, which belongs to nothing until Attach, so nobody sees it.
func (s *Store) InsertVersion(ctx context.Context, kolID uint64, c content, now time.Time) (uint64, error) {
	return insertPost(ctx, s.DB, kolID, nil, c, discover.StatusUploading, now)
}

// DropVersion deletes such a row. false: it is attached after all, because only the answer of the commit was lost.
func (s *Store) DropVersion(ctx context.Context, id uint64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM posts WHERE id = ? AND folder_id IS NULL AND edit_of IS NULL`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// held is a folder that a transaction holds with its post and the draft of that. The rows are as they are now, State as it
// was once the folder was held: what the transcoder has done since makes no difference (concurrency rule 2).
type held struct {
	*sql.Tx
	review.State
	kolID, folderID uint64
	post, draft     heldRow // draft is empty when there is none
}

type heldRow struct {
	ID       uint64
	Status   int
	Reason   *string
	Sizes    json.RawMessage
	PinnedAt uint64
}

// saved is what the KOL saved last.
func (f *held) saved() heldRow {
	if f.draft.ID != 0 {
		return f.draft
	}
	return f.post
}

// hold starts a transaction with the locks of concurrency rules 2 and 4: the folder, its post through folder_id, as saves
// do, and the draft by its id. That is read without a lock, for a locking read by edit_of would, for a post without a draft,
// lock the gap where the drafts of other posts go. It cannot be out of date: whoever changes it needs the folder.
func (s *Store) hold(ctx context.Context, kolID, folderID uint64) (*held, error) {
	tx, state, err := s.lockFolder(ctx, kolID, folderID)
	if err != nil {
		return nil, err
	}
	f := &held{Tx: tx, State: state, kolID: kolID, folderID: folderID}
	read := func(where string, id uint64) (r heldRow, err error) {
		err = tx.QueryRowContext(ctx, `SELECT id, status, reason, media_sizes, pinned_at FROM posts WHERE `+where+` = ? FOR UPDATE`, id).
			Scan(&r.ID, &r.Status, &r.Reason, &r.Sizes, &r.PinnedAt)
		return r, err
	}
	f.post, err = read("folder_id", folderID)
	if err == nil && state.DraftStatus != 0 {
		var id uint64
		if err = tx.QueryRowContext(ctx, `SELECT id FROM posts WHERE edit_of = ?`, f.post.ID).Scan(&id); err == nil {
			f.draft, err = read("id", id)
		}
	}
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return f, nil
}

// commit ends the transaction and returns the post as its KOL now sees it.
func (f *held) commit(ctx context.Context) (postRow, error) {
	p, err := post(ctx, f.Tx, f.kolID, f.folderID)
	if err != nil {
		return p, err
	}
	return p, f.Commit()
}

// Attach makes the version that InsertVersion made the last saved one, now that the files it keeps are in place. from is
// the one it was made from, keep has the files it took from there, sizes what they were. A post that was never judged has
// one row only, and the new one takes its place. One that was judged stays as it is, for its readers and for the
// reviewers, and the new row takes the place of its draft, with the reason for which that was turned down: it stands until
// the next verdict. It returns the id of the row that is gone, 0 for none; its files are the caller's to delete.
func (s *Store) Attach(ctx context.Context, kolID, folderID, from, id uint64, keep []*int, sizes json.RawMessage) (p postRow, gone uint64, err error) {
	f, err := s.hold(ctx, kolID, folderID)
	if err != nil {
		return p, 0, err
	}
	defer f.Rollback()
	if f.SentAt != nil || f.saved().ID != from || string(keptSizes(f.saved().Sizes, keep)) != string(sizes) {
		return p, 0, review.ErrInvalidState
	}
	status := discover.StatusComplete
	if slices.Contains(keep, nil) {
		status = discover.StatusUploading
	}
	if review.Online(f.PostStatus) || f.PostStatus == discover.StatusRefused {
		if gone = f.draft.ID; gone != 0 {
			_, err = f.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, gone)
		}
		if err == nil {
			_, err = f.ExecContext(ctx, `UPDATE posts SET edit_of = ?, reason = ? WHERE id = ?`, f.post.ID, f.draft.Reason, id)
		}
	} else {
		gone = f.post.ID
		err = review.Replace(ctx, f.Tx, folderID, gone, id, f.post.PinnedAt)
	}
	if err == nil {
		_, err = f.ExecContext(ctx, `UPDATE posts SET status = ? WHERE id = ?`, status, id)
	}
	if err == nil {
		p, err = f.commit(ctx)
	}
	return p, gone, err
}

// keptSizes is posts.media_sizes of a new version: of the files it keeps from an old one, null for those to upload.
func keptSizes(old json.RawMessage, keep []*int) json.RawMessage {
	var from []json.RawMessage
	json.Unmarshal(old, &from)                // written by the transcoder and by this API only
	out := make([]json.RawMessage, len(keep)) // nil encodes as null
	for i, n := range keep {
		if n != nil {
			out[i] = from[*n]
		}
	}
	b, _ := json.Marshal(out) // cannot fail: all of it was just decoded
	return b
}

// SetSent sends a folder in, or takes that back. from is the version on the KOL's screen: nobody sends in what he has not
// seen. Sending in twice does no harm, but taking back what does not wait must not look like a success.
func (s *Store) SetSent(ctx context.Context, kolID, folderID uint64, sent bool, from string, now time.Time) (postRow, error) {
	f, err := s.hold(ctx, kolID, folderID)
	if err != nil {
		return postRow{}, err
	}
	defer f.Rollback()
	switch {
	case !sent && f.SentAt != nil:
		_, err = f.ExecContext(ctx, `UPDATE folders SET sent_at = NULL WHERE id = ?`, folderID)
	case !sent:
		err = review.ErrInvalidState
	case f.SentAt != nil:
	case from != id(f.saved().ID) || f.Todo() != "":
		err = review.ErrInvalidState
	default:
		_, err = f.ExecContext(ctx, `UPDATE folders SET sent_at = ? WHERE id = ?`, now, folderID)
	}
	if err != nil {
		return postRow{}, err
	}
	return f.commit(ctx)
}

// DropDraft gives up what the KOL has saved since the last verdict. It returns the id of the row that is gone.
func (s *Store) DropDraft(ctx context.Context, kolID, folderID uint64) (postRow, uint64, error) {
	f, err := s.hold(ctx, kolID, folderID)
	if err != nil {
		return postRow{}, 0, err
	}
	defer f.Rollback()
	if f.draft.ID == 0 || f.SentAt != nil {
		return postRow{}, 0, review.ErrInvalidState
	}
	if _, err := f.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, f.draft.ID); err != nil {
		return postRow{}, 0, err
	}
	p, err := f.commit(ctx)
	return p, f.draft.ID, err
}

// DeletePost removes a post that users have never seen, with its folder and everything in it. It returns the ids of the
// rows, whose files are the caller's to delete. What the transcoder still has in hand finds its row gone at the conditional
// update, and it removes what it stored (concurrency rule 1). Nobody can have saved the folder.
func (s *Store) DeletePost(ctx context.Context, kolID, folderID uint64) (postIDs, videos []uint64, err error) {
	f, err := s.hold(ctx, kolID, folderID)
	if err != nil {
		return nil, nil, err
	}
	defer f.Rollback()
	wasLive, err := review.WasLive(ctx, f.Tx, folderID)
	if err == nil && (wasLive || f.SentAt != nil) {
		err = review.ErrInvalidState
	}
	if err == nil {
		videos, err = videoIDs(ctx, f.Tx, folderID)
	}
	remove := func(table string, id uint64) { // one by one: by folder_id it would lock the gaps to the next folder
		if err == nil {
			_, err = f.ExecContext(ctx, `DELETE FROM `+table+` WHERE id = ?`, id)
		}
	}
	postIDs = []uint64{f.post.ID, f.draft.ID}
	for _, id := range postIDs {
		remove("posts", id)
	}
	for _, id := range videos {
		remove("videos", id)
	}
	remove("folders", folderID)
	if err != nil {
		return nil, nil, err
	}
	return postIDs, videos, f.Commit()
}

// SetHidden switches a post between published (5) and hidden (6) only; published_at stays. The post's row is held, which a
// save holds FOR SHARE while it checks the status: no save lands after a hide committed. It is the row that counts and not
// State: stopping a KOL changes posts without holding their folders.
func (s *Store) SetHidden(ctx context.Context, kolID, folderID uint64, hidden bool) (postRow, error) {
	to := discover.StatusPublished
	if hidden {
		to = discover.StatusHidden
	}
	f, err := s.hold(ctx, kolID, folderID)
	if err != nil {
		return postRow{}, err
	}
	defer f.Rollback()
	if f.post.Status != discover.StatusPublished && f.post.Status != discover.StatusHidden {
		return postRow{}, review.ErrInvalidState
	}
	return f.setPost(ctx, `status = ?`, to)
}

// SetPinned pins a post above the KOL's other pinned posts, or unpins it. A post already pinned keeps its place.
func (s *Store) SetPinned(ctx context.Context, kolID, folderID uint64, pinned bool, now time.Time) (postRow, error) {
	f, err := s.hold(ctx, kolID, folderID)
	if err != nil {
		return postRow{}, err
	}
	defer f.Rollback()
	var at uint64
	if pinned {
		at = cmp.Or(f.post.PinnedAt, uint64(now.UnixMicro()))
	}
	return f.setPost(ctx, `pinned_at = ?`, at)
}

func (f *held) setPost(ctx context.Context, set string, value any) (postRow, error) {
	if _, err := f.ExecContext(ctx, `UPDATE posts SET `+set+` WHERE id = ?`, value, f.post.ID); err != nil {
		return postRow{}, err
	}
	return f.commit(ctx)
}
