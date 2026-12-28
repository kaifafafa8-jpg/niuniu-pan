// Package review is what stands between a KOL and the users: what waits for a verdict, what a verdict does to a folder,
// and what follows from the verdicts (contract "审核").
package review

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
)

// Statuses of videos (contract table videos).
const (
	VideoUploading   = 1
	videoTranscoding = 2
	videoPlayable    = 3
	VideoFailed      = 4
	videoFresh       = 5 // transcoded, and has not passed
	VideoRefused     = 6
)

// Judged: a video of this status is part of what its KOL sends in.
func Judged(status int) bool { return status == videoTranscoding || status == videoFresh }

// Kinds of verdict (contract table verdicts): why there was one. The last is not from the desk.
const (
	kindNew    = 1
	kindEdit   = 3
	kindVideos = 4
	kindAgain  = 5
	kindChange = 6
)

var kinds = map[int]string{kindNew: "new", kindEdit: "edit", kindVideos: "videos", kindAgain: "again", kindChange: "change"}

// State is what decides whether a KOL may send a folder in, whether it waits for a verdict, and whether it can be judged.
// All three are worked out of it, everywhere and every time (contract "提交审核"): only the click is stored.
type State struct {
	SentAt      *time.Time // when the KOL sent it in; not nil does not mean that it waits
	PostStatus  int
	DraftStatus int // 0: no draft
	Count       Counts
}

// Counts is how many videos of a folder there are in each status.
type Counts [7]int

// Scan reads the JSON array of their statuses, NULL when there are none.
func (c *Counts) Scan(src any) error {
	*c = Counts{}
	b, _ := src.([]byte)
	if b == nil {
		return nil
	}
	var statuses []int
	err := json.Unmarshal(b, &statuses)
	for _, status := range statuses {
		c[status]++
	}
	return err
}

// Online: users see the post, or would if its KOL had not hidden it or were not stopped.
func Online(status int) bool {
	return status == discover.StatusPublished || status == discover.StatusHidden || status == discover.StatusStopped
}

// Saved is the status of what the KOL saved last.
func (s *State) Saved() int { return cmp.Or(s.DraftStatus, s.PostStatus) }

// Todo says what keeps the KOL from sending the folder in, "" when nothing does. A failed video keeps him from nothing: it
// is not part of what is judged.
func (s *State) Todo() string {
	switch {
	case s.Saved() == discover.StatusUploading || s.Saved() == discover.StatusFailed:
		return "media"
	case s.Count[VideoUploading] > 0:
		return "video_uploading"
	case s.Count[videoTranscoding]+s.Count[videoFresh] > 0:
		return ""
	case !Online(s.PostStatus):
		return "no_video"
	case s.DraftStatus == 0:
		return "nothing"
	}
	return ""
}

// Waits: the KOL has sent the folder in, and there still is something to judge.
func (s *State) Waits() bool { return s.SentAt != nil && s.Todo() == "" }

// ready: it waits, and all of it is processed. Reviewers see nothing of a folder that is not.
func (s *State) ready() bool {
	return s.Waits() && s.Count[videoTranscoding] == 0 && s.Saved() != discover.StatusProcessing
}

// folder is all that one verdict is about, as the database has it.
type folder struct {
	State
	ID, KolID uint64
	Name      string
	KolName   string
	AvatarKey *string
	Stopped   bool    // its KOL
	Post      *post   // what was judged last, or will be first
	Draft     *post   // what the KOL has saved since, nil when that is nothing
	Videos    []video // those that are transcoded, in the KOL's order
}

type post struct {
	ID                    uint64
	Status                int
	Text                  string
	MediaType, MediaCount int
	Sizes                 json.RawMessage // posts.media_sizes
	Grade                 *int
	PublishedAt           *time.Time
	PinnedAt              uint64
}

type video struct {
	ID          uint64
	Status      int
	Title       string
	DurationSec *uint32
	CoverKey    *string
	Reason      *string
	WasLive     bool       // users could see it once
	PublishedAt *time.Time // when it was sent in the time it passed
}

func (f *folder) online() bool { return Online(f.PostStatus) }

// hashes tell the post's files apart by what is in them: every edit gives them new names.
func (p *post) hashes() []string {
	var files []struct{ Hash string }
	json.Unmarshal(p.Sizes, &files) // written by the transcoder; null, while a file is missing, leaves its hash empty
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Hash
	}
	return out
}

// newest is what the KOL saved last.
func (f *folder) newest() *post {
	if f.Draft != nil {
		return f.Draft
	}
	return f.Post
}

// subject is what the reviewer sees: the newest version when that is to be judged, else what was judged last.
func (f *folder) subject() *post {
	if f.ready() {
		return f.newest()
	}
	return f.Post
}

// kind says why the folder waits; latest is its last verdict of any kind, nil before the first.
func (f *folder) kind(latest *verdict) int {
	switch {
	case f.online() && f.Draft != nil:
		return kindEdit
	case f.online():
		return kindVideos
	case latest == nil:
		return kindNew
	}
	return kindAgain
}

// version changes with everything a reviewer judges, so a verdict on what is no longer there can be refused. It is worked
// out, not counted: a counter would be wrong as soon as one place forgets to raise it. When the folder was sent in is no
// part of it: sent in again as it was, it is the same thing to judge.
func (f *folder) version() string {
	h, j := sha256.New(), f.subject()
	fmt.Fprint(h, f.Post.ID, ":", f.Post.Status, "|", j.ID, ":", j.Status, "|")
	h.Write(j.Sizes)
	for _, v := range slices.SortedFunc(slices.Values(f.Videos), func(a, b video) int { return int(a.ID) - int(b.ID) }) {
		fmt.Fprint(h, "|", v.ID, ":", v.Status)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// after is what a verdict from the desk makes of a video; reason is nil when it passes. marks has the videos judged on their
// own: turned down for a reason, or let through again (nil).
func (f *folder) after(v video, marks map[uint64]*string, reason *string) (status int, why *string) {
	mark, marked := marks[v.ID]
	switch {
	case mark != nil:
		return VideoRefused, mark
	case v.Status == videoPlayable || v.Status == VideoRefused && !marked:
		return v.Status, v.Reason
	case reason == nil:
		return videoPlayable, nil
	case !f.online(): // the no is about the post; they stay for the next time
		return videoFresh, nil
	case f.Draft != nil: // about the edit. A video that users saw once must not become fresh, or its folder reads as taken down
		return v.Status, v.Reason
	}
	return VideoRefused, reason // there is nothing but new videos, so it is about them
}

// restores tells whether putting a post back online puts this video back with it: what its takedown took away, or, for a
// post that never was online, what the reviewer had before him. Not what has come or was turned down since.
func (v video) restores(wasLive bool, last *verdict) bool {
	return v.Status == videoFresh && (v.WasLive || !wasLive && last.saw(v.ID))
}

// publishAt is the publish time that a post which is not online gets if all that waits passes: what SetPublishedAt will say
// then. first is when the post that passed first was sent in, nil when none has.
func (f *folder) publishAt(first *time.Time) *time.Time {
	var at *time.Time
	for _, v := range f.Videos {
		if t := cmp.Or(v.PublishedAt, f.SentAt); v.Status == videoFresh && (at == nil || t.After(*at)) {
			at = t
		}
	}
	return cmp.Or(at, first, f.SentAt)
}

// again tells whether what was turned down last can go back into the queue as it is: its KOL has not touched it since, and
// the reviewer who puts it there has it before him. last is the last verdict from the desk.
func (f *folder) again(last *verdict) bool {
	n := f.newest()
	return !f.Waits() && f.Todo() == "" && n.Status == discover.StatusRefused && (n == f.Post || f.online()) &&
		f.Count[videoTranscoding] == 0 && len(f.Videos) == len(last.Videos) &&
		!slices.ContainsFunc(f.Videos, func(v video) bool { return !last.saw(v.ID) })
}

// verdict is one row of the table.
type verdict struct {
	FolderID, KolID, StaffID uint64
	Kind, Grade              int
	Reason                   *string
	Text                     string
	Media                    []string // hashes
	Videos                   []seenVideo
	SentAt, CreatedAt        time.Time
	By                       string
}

// seenVideo is stored as [id, title].
type seenVideo struct {
	ID    uint64
	Title string
}

func (v seenVideo) MarshalJSON() ([]byte, error) { return json.Marshal([]any{v.ID, v.Title}) }

func (v *seenVideo) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &[]any{&v.ID, &v.Title}) }

func (v *verdict) saw(id uint64) bool {
	return v != nil && slices.ContainsFunc(v.Videos, func(s seenVideo) bool { return s.ID == id })
}

var gradeNames = [4]string{"不通过", "顶级", "人上人", "NPC"}

// said is a verdict in the words of the log.
func said(grade int, reason *string) string {
	if grade == 0 {
		return "不通过（" + *reason + "）"
	}
	return gradeNames[grade]
}

// Beijing has had no summer time since 1991.
var Beijing = time.FixedZone("", 8*3600)
