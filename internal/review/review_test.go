package review

import (
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/discover"
)

func TestVersion(t *testing.T) {
	folderWith := func(change func(f *folder)) *folder {
		f := &folder{
			Post:   &post{ID: 1, Status: discover.StatusPublished, Sizes: []byte("a")},
			Edit:   &post{ID: 2, Status: discover.StatusWaiting, Sizes: []byte("b")},
			Videos: []video{{ID: 3, Status: videoPlayable}, {ID: 4, Status: videoWaiting}},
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
		"the files of what nobody sees": {func(f *folder) { f.Post.Sizes = []byte("c") }, true}, // the edit is what is judged
		"another edit":                  {func(f *folder) { f.Edit.ID = 5 }, false},
		"no edit":                       {func(f *folder) { f.Edit = nil }, false},
		"the files of the edit":         {func(f *folder) { f.Edit.Sizes = []byte("c") }, false},
		"the edit was turned down":      {func(f *folder) { f.Edit.Status = discover.StatusRefused }, false},
		"the post was taken down":       {func(f *folder) { f.Post.Status = discover.StatusRefused }, false},
		"a video passed":                {func(f *folder) { f.Videos[1].Status = videoPlayable }, false},
		"a video is gone":               {func(f *folder) { f.Videos = f.Videos[:1] }, false},
		"the post is gone":              {func(f *folder) { f.Post, f.Edit = nil, nil }, false},
	} {
		if got := folderWith(c.change).version(); (got == was) != c.same {
			t.Errorf("%s: %s, before %s, want the same: %v", name, got, was, c.same)
		}
	}
}

func TestVideoAfterVerdict(t *testing.T) {
	why, own, old := "why", "own", "old"
	for _, c := range []struct {
		name       string
		status     int
		marks      map[uint64]*string
		reason     *string
		was, is    bool // the post is online
		want       int
		wantReason *string
	}{
		{"playable, the post passes", videoPlayable, nil, nil, true, true, videoPlayable, nil},
		{"waiting, the post passes", videoWaiting, nil, nil, false, true, videoPlayable, nil},
		{"turned down before, the post passes", videoRefused, nil, nil, true, true, videoRefused, &old},
		{"turned down before, let through", videoRefused, map[uint64]*string{1: nil}, nil, true, true, videoPlayable, nil},
		{"turned down by itself", videoPlayable, map[uint64]*string{1: &own}, nil, true, true, videoRefused, &own},
		{"playable, what was added is turned down", videoPlayable, nil, &why, true, true, videoPlayable, nil},
		{"waiting, what was added is turned down", videoWaiting, nil, &why, true, true, videoRefused, &why},
		{"waiting, the post is turned down", videoWaiting, nil, &why, false, false, videoWaiting, nil},
		{"playable, the post is turned down", videoPlayable, nil, &why, false, false, videoWaiting, nil},
		{"let through, the post is turned down", videoRefused, map[uint64]*string{1: nil}, &why, false, false, videoWaiting, nil},
		{"another one is marked", videoRefused, map[uint64]*string{2: nil}, nil, true, true, videoRefused, &old},
	} {
		v := video{ID: 1, Status: c.status}
		if c.status == videoRefused {
			v.Reason = &old
		}
		if got, reason := v.after(c.marks, c.reason, c.was, c.is); got != c.want || reason != c.wantReason {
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
