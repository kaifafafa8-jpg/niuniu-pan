// Package review is what stands between a KOL and the users: what waits for a verdict, what a verdict does to a folder,
// and what follows from the verdicts (contract "审核").
package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
)

// Statuses of videos that count here (contract table videos).
const (
	videoTranscoding = 2
	videoPlayable    = 3
	videoWaiting     = 5
	videoRefused     = 6
)

// Kinds of verdict (contract table verdicts): why there was one. The last is not from the desk.
const (
	kindNew    = 1
	kindRepost = 2
	kindEdit   = 3
	kindVideos = 4
	kindAgain  = 5
	kindChange = 6
)

var kinds = map[int]string{kindNew: "new", kindRepost: "repost", kindEdit: "edit", kindVideos: "videos", kindAgain: "again", kindChange: "change"}

// folder is all that one verdict is about, as the database has it.
type folder struct {
	ID, KolID   uint64
	Name        string
	KolName     string
	AvatarKey   *string
	Stopped     bool // its KOL
	Post, Edit  *post
	Videos      []video // transcoded, in the KOL's order
	Transcoding bool    // others are on their way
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
	CreatedAt             time.Time
}

type video struct {
	ID          uint64
	Status      int
	Title       string
	DurationSec *uint32
	CoverKey    *string
	Reason      *string
	CreatedAt   time.Time
}

// online: users see the post, or would if its KOL had not hidden it or were not stopped.
func (p *post) online() bool {
	return p != nil && (p.Status == discover.StatusPublished || p.Status == discover.StatusHidden || p.Status == discover.StatusStopped)
}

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

// subject is the row that is to be judged: the new version while one waits, else the post.
func (f *folder) subject() *post {
	if f.Edit != nil && f.Edit.Status == discover.StatusWaiting {
		return f.Edit
	}
	return f.Post
}

// waiting returns since when the folder waits for a verdict; not ok when it does not. It does not while a new version is
// still being uploaded: that will be the one to judge. If that fails, a post that is not online goes on waiting for its
// KOL and not for a verdict: what is there is what the KOL no longer wants.
func (f *folder) waiting() (since time.Time, ok bool) {
	j := f.subject()
	if j == nil {
		return since, false
	}
	if j.Status == discover.StatusWaiting && (j == f.Edit || f.Edit == nil || f.Edit.Status == discover.StatusRefused) {
		return j.CreatedAt, true
	}
	if j.online() && (f.Edit == nil || f.Edit.Status > discover.StatusProcessing) {
		for _, v := range f.Videos {
			if v.Status == videoWaiting && (!ok || v.CreatedAt.Before(since)) {
				since, ok = v.CreatedAt, true
			}
		}
	}
	return since, ok
}

// kind says why the folder waits; latest is its last verdict of any kind, nil before the first.
func (f *folder) kind(latest *verdict) int {
	switch {
	case f.Post.online() && f.subject() == f.Edit:
		return kindEdit
	case f.Post.online():
		return kindVideos
	case latest == nil:
		return kindNew
	case latest.Grade == 0 && latest.Kind != kindEdit && latest.Kind != kindVideos: // those left the post online
		return kindAgain
	}
	return kindRepost
}

// version changes with everything a reviewer judges, so a verdict on what is no longer there can be refused. It is worked
// out, not counted: a counter would be wrong as soon as one place forgets to raise it.
func (f *folder) version() string {
	h := sha256.New()
	for _, p := range []*post{f.Post, f.Edit} {
		if p != nil {
			fmt.Fprint(h, p.ID, ":", p.Status)
		}
		fmt.Fprint(h, "|")
	}
	if j := f.subject(); j != nil {
		h.Write(j.Sizes)
	}
	for _, v := range slices.SortedFunc(slices.Values(f.Videos), func(a, b video) int { return int(a.ID) - int(b.ID) }) {
		fmt.Fprint(h, "|", v.ID, ":", v.Status)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// after is what a verdict from the desk makes of a video. marks has the videos judged on their own: turned down for a
// reason, or let through again (nil). was and is: the post is online before and after the verdict.
func (v video) after(marks map[uint64]*string, reason *string, was, is bool) (status int, why *string) {
	mark, marked := marks[v.ID]
	switch {
	case mark != nil:
		return videoRefused, mark
	case v.Status == videoWaiting && reason != nil && was: // the post stays online, so this is about what was added
		return videoRefused, reason
	case v.Status == videoRefused && !marked:
		return v.Status, v.Reason
	case is:
		return videoPlayable, nil
	}
	return videoWaiting, nil // also what savers could see: what is turned down is there for nobody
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

var gradeNames = [5]string{"不通过", "夯", "顶级", "人上人", "NPC"}

// said is a verdict in the words of the log.
func said(grade int, reason *string) string {
	if grade == 0 {
		return "不通过（" + *reason + "）"
	}
	return gradeNames[grade]
}

// Beijing has had no summer time since 1991.
var Beijing = time.FixedZone("", 8*3600)
