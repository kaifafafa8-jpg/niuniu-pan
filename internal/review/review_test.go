package review

import (
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
)

// counts of videos by status: counts(3, 5) is one that plays and one that is new.
func counts(statuses ...int) (c Counts) {
	for _, status := range statuses {
		c[status]++
	}
	return c
}

func TestTodo(t *testing.T) {
	const complete, processing, failed = discover.StatusComplete, discover.StatusProcessing, discover.StatusFailed
	const online, hidden, refused, stopped = discover.StatusPublished, discover.StatusHidden, discover.StatusRefused, discover.StatusStopped
	for name, c := range map[string]struct {
		post, draft int
		videos      []int
		todo        string
		ready       bool // once it is sent in
	}{
		"a new post without videos":              {complete, 0, nil, "no_video", false},
		"with one":                               {complete, 0, []int{5}, "", true},
		"with one in transcoding":                {complete, 0, []int{2}, "", false},
		"with another one in transcoding":        {complete, 0, []int{5, 2}, "", false},
		"with one on its way":                    {complete, 0, []int{5, 1}, "video_uploading", false},
		"failed ones keep nobody":                {complete, 0, []int{5, 4, 6}, "", true},
		"but do not count":                       {complete, 0, []int{4, 6}, "no_video", false},
		"its own file is on its way":             {discover.StatusUploading, 0, []int{1}, "media", false},
		"its own file has failed":                {failed, 0, []int{5}, "media", false},
		"its own film is in transcoding":         {processing, 0, []int{5}, "", false},
		"refused, all as it was":                 {refused, 0, []int{5}, "", true},
		"refused, all videos turned down":        {refused, 0, []int{6}, "no_video", false},
		"refused, and rewritten":                 {refused, complete, []int{5}, "", true},
		"refused, the rewritten one has failed":  {refused, failed, []int{5}, "media", false},
		"online, nothing new":                    {online, 0, []int{3, 4, 6}, "nothing", false},
		"online, a new video":                    {online, 0, []int{3, 5}, "", true},
		"online, an edit":                        {online, complete, []int{3}, "", true},
		"online without videos, an edit":         {online, complete, nil, "", true},
		"online, an edit, its film in the works": {online, processing, []int{3}, "", false},
		"hidden, a new video":                    {hidden, 0, []int{5}, "", true},
		"stopped, nothing new":                   {stopped, 0, []int{3}, "nothing", false},
		"online, an edit that was turned down":   {online, refused, []int{3}, "", true},
	} {
		s := State{PostStatus: c.post, DraftStatus: c.draft, Count: counts(c.videos...)}
		if got := s.Todo(); got != c.todo || s.Waits() || s.ready() {
			t.Errorf("%s: %q, want %q; not sent in it waits: %v, is ready: %v", name, got, c.todo, s.Waits(), s.ready())
		}
		s.SentAt = new(time.Time)
		if s.Waits() != (c.todo == "") || s.ready() != c.ready {
			t.Errorf("%s, sent in: waits %v, ready %v, want %v, %v", name, s.Waits(), s.ready(), c.todo == "", c.ready)
		}
	}
}

func TestVersion(t *testing.T) {
	folderWith := func(change func(f *folder)) *folder {
		f := &folder{
			State:  State{new(time.Time), discover.StatusPublished, discover.StatusComplete, counts(videoPlayable, videoFresh)},
			Post:   &post{ID: 1, Status: discover.StatusPublished, Sizes: []byte("a")},
			Draft:  &post{ID: 2, Status: discover.StatusComplete, Sizes: []byte("b")},
			Videos: []video{{ID: 3, Status: videoPlayable}, {ID: 4, Status: videoFresh}},
		}
		change(f)
		return f
	}
	was := folderWith(func(*folder) {}).version()
	for name, c := range map[string]struct {
		change func(f *folder)
		same   bool
	}{
		"the order of the videos":       {func(f *folder) { f.Videos[0], f.Videos[1] = f.Videos[1], f.Videos[0] }, true},
		"a title":                       {func(f *folder) { f.Videos[0].Title = "x" }, true},
		"the grade":                     {func(f *folder) { f.Post.Grade = new(int) }, true},
		"sent in again as it was":       {func(f *folder) { f.SentAt = new(f.SentAt.Add(time.Hour)) }, true},
		"the files of what nobody sees": {func(f *folder) { f.Post.Sizes = []byte("c") }, true}, // the draft is what is judged
		"another draft":                 {func(f *folder) { f.Draft.ID = 5 }, false},
		"no draft":                      {func(f *folder) { f.Draft, f.DraftStatus = nil, 0 }, false},
		"the files of the draft":        {func(f *folder) { f.Draft.Sizes = []byte("c") }, false},
		"the draft was turned down":     {func(f *folder) { f.Draft.Status = discover.StatusRefused }, false},
		"the post was taken down":       {func(f *folder) { f.Post.Status = discover.StatusRefused }, false},
		"a video passed":                {func(f *folder) { f.Videos[1].Status = videoPlayable }, false},
		"a video is gone":               {func(f *folder) { f.Videos = f.Videos[:1] }, false},
		"not sent in":                   {func(f *folder) { f.SentAt = nil }, false}, // the post is what they see then
	} {
		if got := folderWith(c.change).version(); (got == was) != c.same {
			t.Errorf("%s: %s, before %s, want the same: %v", name, got, was, c.same)
		}
	}
	// What the KOL is still working on is nothing to those who judged the post.
	working := func(change func(f *folder)) string {
		return folderWith(func(f *folder) { f.SentAt = nil; change(f) }).version()
	}
	if a, b := working(func(*folder) {}), working(func(f *folder) { f.Draft.ID, f.Draft.Sizes = 9, []byte("z") }); a != b {
		t.Errorf("an unsent draft changed the version: %s, %s", a, b)
	}
}

func TestVideoAfterVerdict(t *testing.T) {
	why, own, old := "why", "own", "old"
	const refused, online = discover.StatusRefused, discover.StatusPublished
	pass := map[uint64]*string{1: nil}
	for _, c := range []struct {
		name       string
		post       int // the status of the post
		draft      bool
		status     int
		marks      map[uint64]*string
		reason     *string
		want       int
		wantReason *string
	}{
		{"passes, playable", online, false, videoPlayable, nil, nil, videoPlayable, nil},
		{"passes, new", refused, false, videoFresh, nil, nil, videoPlayable, nil},
		{"passes, turned down before", refused, false, VideoRefused, nil, nil, VideoRefused, &old},
		{"passes, turned down before and let through", refused, false, VideoRefused, pass, nil, videoPlayable, nil},
		{"passes, turned down by itself", refused, false, videoFresh, map[uint64]*string{1: &own}, nil, VideoRefused, &own},
		{"passes, another one is marked", refused, false, VideoRefused, map[uint64]*string{2: nil}, nil, VideoRefused, &old},
		{"the post is refused, new", refused, false, videoFresh, nil, &why, videoFresh, nil},
		{"the post is refused, turned down by itself", refused, true, videoFresh, map[uint64]*string{1: &own}, &why, VideoRefused, &own},
		{"the post is refused, let through", refused, false, VideoRefused, pass, &why, videoFresh, nil},
		{"the post is refused, turned down before", refused, false, VideoRefused, nil, &why, VideoRefused, &old},
		{"new videos are refused, playable", online, false, videoPlayable, nil, &why, videoPlayable, nil},
		{"new videos are refused, new", online, false, videoFresh, nil, &why, VideoRefused, &why},
		{"an edit is refused, playable", online, true, videoPlayable, nil, &why, videoPlayable, nil},
		{"an edit is refused, new", online, true, videoFresh, nil, &why, videoFresh, nil},
		{"an edit is refused, turned down by itself", online, true, videoFresh, map[uint64]*string{1: &own}, &why, VideoRefused, &own},
		{"an edit is refused, let through", online, true, VideoRefused, pass, &why, VideoRefused, &old},
		{"an edit is refused, turned down before", online, true, VideoRefused, nil, &why, VideoRefused, &old},
	} {
		f := &folder{State: State{PostStatus: c.post}}
		if c.draft {
			f.Draft = &post{}
		}
		v := video{ID: 1, Status: c.status}
		if c.status == VideoRefused {
			v.Reason = &old
		}
		if got, reason := f.after(v, c.marks, c.reason); got != c.want || reason != c.wantReason {
			t.Errorf("%s: %d %v, want %d %v", c.name, got, reason, c.want, c.wantReason)
		}
	}
}

func TestPeriods(t *testing.T) {
	for _, c := range []struct {
		by, now string // UTC
		back    int
		want    [3]string // the end, the latest, the one before: midnight in Beijing
	}{
		{"day", "2027-01-01T15:59:59Z", 0, [3]string{"2027-01-02", "2027-01-01", "2026-12-31"}},
		{"day", "2027-01-01T16:00:00Z", 0, [3]string{"2027-01-03", "2027-01-02", "2027-01-01"}}, // a new day in Beijing
		{"day", "2027-03-01T00:00:00Z", 1, [3]string{"2027-03-01", "2027-02-28", "2027-02-27"}},
		{"week", "2027-01-01T00:00:00Z", 0, [3]string{"2027-01-04", "2026-12-28", "2026-12-21"}}, // a Friday
		{"week", "2027-01-03T15:59:59Z", 0, [3]string{"2027-01-04", "2026-12-28", "2026-12-21"}}, // the last second of Sunday
		{"week", "2027-01-03T16:00:00Z", 0, [3]string{"2027-01-11", "2027-01-04", "2026-12-28"}},
		{"month", "2027-01-31T00:00:00Z", 0, [3]string{"2027-02-01", "2027-01-01", "2026-12-01"}},
		{"month", "2027-01-31T00:00:00Z", 13, [3]string{"2026-01-01", "2025-12-01", "2025-11-01"}},
		{"month", "2027-03-31T00:00:00Z", 1, [3]string{"2027-03-01", "2027-02-01", "2027-01-01"}},
	} {
		now, err := time.Parse(time.RFC3339, c.now)
		if err != nil {
			t.Fatal(err)
		}
		starts, end, ok := Periods(c.by, now, c.back, 2)
		if !ok || len(starts) != 2 {
			t.Fatalf("%v: %v %v", c, starts, ok)
		}
		var got [3]string
		for i, at := range []time.Time{end, starts[0], starts[1]} {
			got[i] = at.Format(time.DateOnly)
			if y, m, d := at.In(Beijing).Date(); !at.Equal(time.Date(y, m, d, 0, 0, 0, 0, Beijing)) {
				t.Errorf("%v: %v is not midnight in Beijing", c, at)
			}
		}
		if got != c.want {
			t.Errorf("%s %s, %d back: %v, want %v", c.by, c.now, c.back, got, c.want)
		}
	}
	if _, _, ok := Periods("year", time.Now(), 0, 1); ok {
		t.Error("there are no years")
	}
}
