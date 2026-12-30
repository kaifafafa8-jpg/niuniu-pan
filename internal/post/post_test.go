package post

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

var (
	noon = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	why  = "侵权"
)

// some is a post whose versions have these statuses, 0 for one that is not there, and so its videos.
func some(live, draft int, videos ...int) *Post {
	p := &Post{}
	if live > 0 {
		p.Live = &Version{ID: 1, Status: live}
	}
	if draft > 0 {
		p.Draft = &Version{ID: 2, Status: draft}
	}
	for i, status := range videos {
		p.Videos = append(p.Videos, State{ID: uint64(10 + i), Status: status})
	}
	return p
}

func down(p *Post) *Post { p.DownReason = &why; return p }

func waiting(p *Post) *Post { p.SentAt = &noon; return p }

func refused(p *Post) *Post { p.Reason = &why; return p }

func hidden(p *Post) *Post { p.Hidden = true; return p }

// The four answers, whether the KOL can send the post in, and what becomes of it when he has: it is processing, in the queue,
// or dead. One with something still uploading never waits.
func TestSubmission(t *testing.T) {
	for _, c := range []struct {
		post    *Post
		answers string
		sends   bool
		then    string
	}{
		// Never online: it needs a video, and a passed one will do. Failed and refused ones count for nothing.
		{some(0, Complete), "nothing", false, "dead"},
		{some(0, Complete, VideoUploading), "uploading nothing", false, ""},
		{some(0, Complete, VideoProcessing), "processing", true, "processing"},
		{some(0, Complete, VideoPassed), "", true, "queue"},
		{some(0, Complete, VideoFailed), "nothing", false, "dead"},
		{some(0, Complete, VideoFresh), "", true, "queue"},
		{some(0, Complete, VideoRefused), "nothing", false, "dead"},
		{some(0, Complete, VideoFailed, VideoRefused, VideoFresh), "", true, "queue"},
		{some(0, Complete, VideoFresh, VideoUploading), "uploading", false, ""},
		{some(0, Complete, VideoFresh, VideoProcessing), "processing", true, "processing"},
		{some(0, Uploading, VideoFresh), "uploading", false, ""},
		{some(0, Processing, VideoFresh), "processing", true, "processing"},
		{some(0, Processing, VideoFailed), "processing nothing", false, "processing"},
		{some(0, Failed, VideoFresh), "own_failed", false, "dead"},
		{some(0, Failed, VideoProcessing), "own_failed processing", false, "processing"},

		// Once online: a draft, a video that nobody has judged, or a takedown.
		{some(Complete, 0), "nothing", false, "dead"},
		{some(Complete, 0, VideoUploading), "uploading nothing", false, ""},
		{some(Complete, 0, VideoProcessing), "processing", true, "processing"},
		{some(Complete, 0, VideoPassed), "nothing", false, "dead"},
		{some(Complete, 0, VideoFailed), "nothing", false, "dead"},
		{some(Complete, 0, VideoFresh), "", true, "queue"},
		{some(Complete, 0, VideoRefused), "nothing", false, "dead"},
		{some(Complete, Complete), "", true, "queue"},
		{some(Complete, Complete, VideoFailed), "", true, "queue"},
		{some(Complete, Uploading), "uploading", false, ""},
		{some(Complete, Processing), "processing", true, "processing"},
		{some(Complete, Failed, VideoFresh), "own_failed", false, "dead"},
		{down(some(Complete, 0)), "", true, "queue"},
		{down(some(Complete, 0, VideoRefused)), "", true, "queue"},
		{down(some(Complete, Failed)), "own_failed", false, "dead"},
	} {
		s := c.post.Submission()
		var words []string
		for _, a := range []struct {
			yes  bool
			word string
		}{{s.Uploading, "uploading"}, {s.OwnFailed, "own_failed"}, {s.Processing, "processing"}, {s.Nothing, "nothing"}} {
			if a.yes {
				words = append(words, a.word)
			}
		}
		if got := strings.Join(words, " "); got != c.answers || c.post.canSend() != c.sends {
			t.Errorf("%+v: %q, can be sent in %v; want %q %v", c.post, got, c.post.canSend(), c.answers, c.sends)
		}
		if c.post.CanJudge() || c.post.dead() {
			t.Errorf("%+v does not wait, and can be judged %v or is dead %v", c.post, c.post.CanJudge(), c.post.dead())
		}
		if c.then == "" {
			continue
		}
		p := waiting(c.post)
		if p.CanJudge() != (c.then == "queue") || p.dead() != (c.then == "dead") || p.canSend() {
			t.Errorf("%+v waits: judged %v, dead %v, sent in again %v; want %s", p, p.CanJudge(), p.dead(), p.canSend(), c.then)
		}
		p.Stopped = true // nobody judges the posts of a stopped KOL; dead they are all the same
		if p.CanJudge() || p.dead() != (c.then == "dead") {
			t.Errorf("%+v of a stopped KOL: judged %v, dead %v; want %s", p, p.CanJudge(), p.dead(), c.then)
		}
	}
}

func TestListAndRed(t *testing.T) {
	for _, c := range []struct {
		post *Post
		list string
		red  bool
	}{
		{some(0, Complete, VideoUploading, VideoProcessing, VideoPassed, VideoFresh), "draft", false},
		{some(0, Uploading), "draft", false},
		{some(0, Failed), "draft", true},
		{some(0, Complete, VideoFailed), "draft", true},
		{some(0, Complete, VideoRefused), "draft", true},
		{waiting(some(0, Complete, VideoFresh)), "waiting", false},
		{waiting(some(0, Complete, VideoFresh, VideoFailed)), "waiting", true},
		{refused(some(0, Complete, VideoFresh)), "rejected", true},
		{waiting(refused(some(0, Complete, VideoFresh))), "waiting", false}, // the reason is no news while he waits for the next one
		{some(Complete, 0, VideoPassed), "published", false},
		{some(Complete, Failed), "published", true},
		{waiting(some(Complete, Complete)), "published", false},
		{refused(some(Complete, Complete)), "published", true},
		{hidden(some(Complete, 0)), "hidden", false},
		{hidden(waiting(refused(some(Complete, Complete)))), "hidden", false},
		{down(some(Complete, 0)), "rejected", true},
		{hidden(down(some(Complete, 0))), "rejected", true},
		{waiting(down(some(Complete, 0))), "waiting", true},
	} {
		if c.post.List() != c.list || c.post.Red() != c.red {
			t.Errorf("%+v: %s, red %v; want %s %v", c.post, c.post.List(), c.post.Red(), c.list, c.red)
		}
	}
}

func TestStamp(t *testing.T) {
	stamp := func(change func(p *Post)) []byte {
		p := some(Complete, Complete, VideoPassed, VideoFresh, VideoRefused, VideoFailed)
		change(p)
		return p.Stamp(noon)
	}
	was := stamp(func(p *Post) {})
	if len(was) != 8 {
		t.Fatalf("%x is not 8 bytes", was)
	}
	for name, change := range map[string]func(p *Post){
		"videos in another order":  func(p *Post) { p.Videos[0], p.Videos[2] = p.Videos[2], p.Videos[0] },
		"the failed video is gone": func(p *Post) { p.Videos = p.Videos[:3] },
		"one more failed video":    func(p *Post) { p.Videos = append(p.Videos, State{ID: 20, Status: VideoFailed}) },
		"a video judged alone":     func(p *Post) { p.Videos[0].Status = VideoRefused },
		"a video seen by users":    func(p *Post) { p.Videos[0].Ready = true },
		"name, hidden, grade, pin": func(p *Post) { p.FolderName, p.Hidden, p.Grade, p.PinnedAt = "x", true, new(int), 1 },
		"KOL stopped, reason":      func(p *Post) { p.Stopped, p.HidePosts, p.Reason = true, true, &why },
	} {
		if !bytes.Equal(stamp(change), was) {
			t.Errorf("%s: another stamp", name)
		}
	}
	seen := map[string]string{string(was): "as it was"}
	differs := func(name string, stamp []byte) {
		if same, ok := seen[string(stamp)]; ok {
			t.Errorf("%s: the stamp of %q", name, same)
		}
		seen[string(stamp)] = name
	}
	for name, change := range map[string]func(p *Post){
		"another live version": func(p *Post) { p.Live.ID = 9 },
		"never online":         func(p *Post) { p.Live = nil },
		"another draft":        func(p *Post) { p.Draft.ID = 9 },
		"no draft":             func(p *Post) { p.Draft = nil },
		"taken down":           func(p *Post) { down(p) },
		"for another reason":   func(p *Post) { p.DownReason = new("画质差") },
		"a passed video gone":  func(p *Post) { p.Videos = p.Videos[1:] },
		"a refused video gone": func(p *Post) { p.Videos = append(p.Videos[:2:2], p.Videos[3]) },
		"one more video":       func(p *Post) { p.Videos = append(p.Videos, State{ID: 20, Status: VideoFresh}) },
	} {
		differs(name, stamp(change))
	}
	differs("sent in again", some(Complete, Complete, VideoPassed, VideoFresh, VideoRefused, VideoFailed).Stamp(noon.Add(time.Microsecond)))
	differs("a draft", some(0, Complete).Stamp(noon))
	differs("the same version online", (&Post{Live: &Version{ID: 2}}).Stamp(noon))
}

func TestUndo(t *testing.T) {
	refusal := func() *Verdict {
		return &Verdict{SentAt: noon, Stamp: some(0, Complete, VideoFresh).Stamp(noon)}
	}
	undone := refusal()
	undone.UndoneAt = &noon
	for _, c := range []struct {
		post *Post
		last *Verdict
		want string
	}{
		{some(0, Complete, VideoFresh), refusal(), "yes"},
		{some(0, Complete, VideoRefused), refusal(), "yes"},
		{some(0, Complete, VideoFresh, VideoFailed), refusal(), "yes"},
		{some(0, Complete, VideoFresh, VideoUploading), refusal(), "changed"},
		{waiting(some(0, Complete, VideoFresh)), refusal(), "waiting"},
		{waiting(some(0, Complete, VideoFresh)), undone, "undone"},
	} {
		if got := c.post.Undo(c.last); got != c.want {
			t.Errorf("%+v: %s, want %s", c.post, got, c.want)
		}
	}
}
