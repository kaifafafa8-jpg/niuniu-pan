// Package post is the rules of the contract's chapter "发帖、审核、用户看到什么": what a post with its folder is, and every
// write to it, by its KOL, by a reviewer and by the system. K1, R1, V1 and the like are the numbers of that chapter.
package post

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// Statuses of a version. Only the transcoder changes them.
const (
	Uploading  = 1
	Processing = 2
	Failed     = 3
	Complete   = 4
)

// Statuses of a video. The transcoder goes no further than VideoFresh; the rest is up to the reviewers.
const (
	VideoUploading  = 1
	VideoProcessing = 2
	VideoPassed     = 3
	VideoFailed     = 4
	VideoFresh      = 5 // processed, and has not passed
	VideoRefused    = 6
)

// Kind is what a post is for (rule 25), Media what its folder holds. Neither ever changes.
type (
	Kind  int
	Media int
)

const (
	Resource Kind = 1 // with a folder that users save for free
	Plain    Kind = 2 // without a folder
	Paid     Kind = 3 // with a folder that users buy

	NoFolder   Media = 0
	OfVideos   Media = 1
	OfPictures Media = 2
)

// Their names in all requests and answers, by number.
var (
	kinds  = []string{"", "resource", "plain", "paid"}
	medias = []string{"", "video", "picture"}
)

// ParseKind and ParseMedia are 0 and -1 for what is no name.
func ParseKind(name string) Kind   { return Kind(max(slices.Index(kinds, name), 0)) }
func ParseMedia(name string) Media { return Media(slices.Index(medias, name)) }

func (k Kind) MarshalText() ([]byte, error) { return []byte(kinds[k]), nil }

func (m Media) MarshalJSON() ([]byte, error) {
	if m == NoFolder {
		return []byte("null"), nil
	}
	return json.Marshal(medias[m])
}

// Version is what a KOL wrote, as saved once.
type Version struct {
	ID        uint64
	Status    int
	Text      string
	MediaType int
	Media     media.Files
	CreatedAt time.Time
}

// State is what the rules need of a video.
type State struct {
	ID       uint64
	Status   int
	Ready    bool // users could see it once
	Position uint32
	CoverKey *string
}

// UnmarshalJSON reads what the statement in Load makes: [id, status, ready, position, cover].
func (v *State) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&v.ID, &v.Status, &v.Ready, &v.Position, &v.CoverKey})
}

// Post is a post with its folder, both of its versions and the state of its videos, read in one statement.
type Post struct {
	ID, KolID   uint64
	KolName     string
	AvatarKey   *string
	Stopped     bool // its KOL
	HidePosts   bool // an admin has hidden all posts of the KOL
	Kind        Kind
	FolderMedia Media
	FolderName  string
	Price       *int     // in yuan, of a paid post
	FrontKey    *string  // the cover that the KOL has given the folder
	Live, Draft *Version // what users see, and what the KOL has saved since. At least one of them is there
	SentAt      *time.Time
	Reason      *string
	DownReason  *string
	Hidden      bool
	Grade       *int
	PublishedAt *time.Time
	PinnedAt    uint64
	CreatedAt   time.Time
	Videos      []State // in the KOL's order
}

// W is the version that the KOL saved last.
func (p *Post) W() *Version {
	if p.Draft != nil {
		return p.Draft
	}
	return p.Live
}

func (p *Post) Online() bool { return p.Live != nil && p.DownReason == nil }

// Count is how many videos there are in these statuses.
func (p *Post) Count(statuses ...int) (n int) {
	for _, v := range p.Videos {
		if slices.Contains(statuses, v.Status) {
			n++
		}
	}
	return n
}

// files are the names of the files of both versions.
func (p *Post) files() []string {
	var keys []string
	for _, v := range []*Version{p.Live, p.Draft} {
		if v != nil {
			keys = append(keys, v.Media.Keys()...)
		}
	}
	return keys
}

// video is the state of one video, nil when the post has no such video.
func (p *Post) video(id uint64) *State {
	i := slices.IndexFunc(p.Videos, func(v State) bool { return v.ID == id })
	if i < 0 {
		return nil
	}
	return &p.Videos[i]
}

// First is the video whose cover the folder has as long as the KOL has given it none of its own (rule 33). Before a video has
// passed it is the first that could: that is how the folder will look. The zero State when there is none.
func (p *Post) First() State {
	for _, status := range []int{VideoPassed, VideoFresh} {
		if i := slices.IndexFunc(p.Videos, func(v State) bool { return v.Status == status }); i >= 0 {
			return p.Videos[i]
		}
	}
	return State{}
}

// Submission answers the four questions that decide whether a post can be sent in and whether it can be judged.
type Submission struct {
	Uploading  bool // something still is
	OwnFailed  bool // a picture or the film of the post itself is broken
	Processing bool // something still is
	Nothing    bool // there is nothing to judge
}

func (p *Post) Submission() Submission {
	w := p.W()
	s := Submission{
		Uploading:  w.Status == Uploading || p.Count(VideoUploading) > 0,
		OwnFailed:  w.Status == Failed,
		Processing: w.Status == Processing || p.Count(VideoProcessing) > 0,
		Nothing:    p.Draft == nil && p.DownReason == nil && p.Count(VideoProcessing, VideoFresh) == 0,
	}
	if p.Live == nil && p.Kind != Plain {
		s.Nothing = p.Count(VideoProcessing, VideoPassed, VideoFresh) == 0
	}
	return s
}

func (p *Post) canSend() bool {
	s := p.Submission()
	return p.SentAt == nil && !s.Uploading && !s.OwnFailed && !s.Nothing
}

// CanJudge: the queue is exactly these posts.
func (p *Post) CanJudge() bool {
	s := p.Submission()
	return p.SentAt != nil && !p.Stopped && !s.Processing && !s.OwnFailed && !s.Nothing
}

// dead: it waits, and nobody will ever be able to judge it.
func (p *Post) dead() bool {
	s := p.Submission()
	return p.SentAt != nil && !s.Processing && (s.OwnFailed || s.Nothing)
}

// Lists are the KOL's five lists of posts.
var Lists = []string{"draft", "waiting", "rejected", "published", "hidden"}

// List is the one of them that the post is in.
func (p *Post) List() string {
	switch {
	case p.Online() && !p.Hidden:
		return "published"
	case p.Online():
		return "hidden"
	case p.SentAt != nil:
		return "waiting"
	case p.Reason != nil || p.DownReason != nil:
		return "rejected"
	}
	return "draft"
}

// Red: something is wrong with the post that its KOL has to see to.
func (p *Post) Red() bool {
	return p.Count(VideoFailed, VideoRefused) > 0 || p.W().Status == Failed || p.DownReason != nil || p.SentAt == nil && p.Reason != nil
}

// Stamp says which submission a verdict is about: sent in at sentAt, with these versions and these videos. It is worked out
// every time: a counter would be wrong as soon as one write forgets to raise it.
func (p *Post) Stamp(sentAt time.Time) []byte {
	var live, draft uint64
	if p.Live != nil {
		live = p.Live.ID
	}
	if p.Draft != nil {
		draft = p.Draft.ID
	}
	down := ""
	if p.DownReason != nil {
		down = *p.DownReason
	}
	ids := []uint64{}
	for _, v := range p.Videos {
		if v.Status != VideoFailed { // reviewers never see those, and the KOL may delete them while the post waits
			ids = append(ids, v.ID)
		}
	}
	slices.Sort(ids)
	sum := sha256.Sum256(fmt.Appendf(nil, "%d|%d|%d|%q|%d", sentAt.UnixMicro(), live, draft, down, ids))
	return sum[:8]
}

// Seen is a video in the record of a verdict, stored as [id, title, status before, reason of its own or null].
type Seen struct {
	ID     uint64
	Title  string
	Before int
	Reason *string
}

func (s Seen) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{s.ID, s.Title, s.Before, s.Reason})
}

func (s *Seen) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&s.ID, &s.Title, &s.Before, &s.Reason})
}

// What a row of verdicts is about.
const (
	ActionJudge = 1 // from the desk, on all that waits in a post
	ActionDown  = 2
	ActionBack  = 3
	ActionGrade = 4
	ActionVideo = 5
)

// Verdict is one from the desk.
type Verdict struct {
	ID        uint64
	By        string
	Grade     int // 0: refused
	Reason    *string
	Text      string
	MediaType int
	Media     []string // the names of the post's files
	Videos    []Seen
	SentAt    time.Time
	Stamp     []byte
	UndoneAt  *time.Time
	CreatedAt time.Time
}

// Undo says whether a refusal can be taken back, "yes" or what is in the way. last is the latest verdict from the desk.
func (p *Post) Undo(last *Verdict) string {
	switch {
	case last.UndoneAt != nil:
		return "undone"
	case p.SentAt != nil:
		return "waiting"
	case !bytes.Equal(p.Stamp(last.SentAt), last.Stamp):
		return "changed"
	}
	return "yes"
}

// Grades are the names of posts.grade, and of what a verdict is.
var Grades = [4]string{"不通过", "顶级", "人上人", "NPC"}
