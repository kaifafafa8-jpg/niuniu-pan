package review

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/post"
)

// Beijing has had no summer time since 1991.
var Beijing = time.FixedZone("", 8*3600)

// Figures is one KOL in one day, week or month. Grades counts the three grades, the highest first.
type Figures struct {
	From     string `json:"from"`
	Posts    int    `json:"posts"`
	Passed   int    `json:"passed"`
	Rejected int    `json:"rejected"`
	Fans     int    `json:"fans"`
	Saves    int    `json:"saves"`
	Grades   []int  `json:"grades"`
}

// Periods returns where n days, weeks (from Monday on) or months begin in Beijing, the latest first, and where that one
// ends. The latest is the one that lies back before now's.
func Periods(by string, now time.Time, back, n int) (starts []time.Time, end time.Time, ok bool) {
	now = now.In(Beijing)
	y, m, d := now.Date()
	start := func(back int) time.Time {
		switch by {
		case "day":
			return time.Date(y, m, d-back, 0, 0, 0, 0, Beijing)
		case "week":
			return time.Date(y, m, d-(int(now.Weekday())+6)%7-7*back, 0, 0, 0, 0, Beijing)
		}
		return time.Date(y, m-time.Month(back), 1, 0, 0, 0, 0, Beijing)
	}
	for i := range n {
		starts = append(starts, start(back+i))
	}
	return starts, start(back - 1), by == "day" || by == "week" || by == "month"
}

// recent is how many periods the page of one KOL shows.
var recent = map[string]int{"day": 14, "week": 12, "month": 12}

// Recent is the figures of one KOL for the last 14 days, 12 weeks or 12 months; nil if by is none of these.
func (s *Store) Recent(ctx context.Context, by string, now time.Time, kolID uint64) ([]Figures, error) {
	starts, end, ok := Periods(by, now, 0, recent[by])
	if !ok {
		return nil, nil
	}
	all, err := s.Stats(ctx, starts, end, kolID)
	return all[kolID], err
}

// Stats counts the rows themselves; no figure is kept anywhere. A post counts once, in the period of the click that first
// sent it in, as what it is now: passed while it is online, with the grade it has now, refused if it was judged and is not.
// Verdicts outlive what they were about, so no KOL gets rid of a refusal by deleting the post.
func (s *Store) Stats(ctx context.Context, starts []time.Time, end time.Time, kolIDs ...uint64) (map[uint64][]Figures, error) {
	out := map[uint64][]Figures{}
	for _, id := range kolIDs {
		for _, at := range starts {
			out[id] = append(out[id], Figures{From: at.Format(time.DateOnly), Grades: make([]int, 3)})
		}
	}
	if len(kolIDs) == 0 {
		return out, nil
	}
	in, ids := list(kolIDs)
	args := append(ids, starts[len(starts)-1].UTC(), end.UTC())
	posts := func(f *Figures, grade *int, n int) {
		f.Posts += n
		if grade == nil { // not judged yet
			return
		}
		if *grade == 0 {
			f.Rejected += n
		} else {
			f.Passed += n
			f.Grades[*grade-1] += n
		}
	}
	for _, q := range []struct {
		kol, at, grade, from string
		add                  func(f *Figures, grade *int, n int)
	}{
		{"v.kol_id", "v.sent_at", `IF(EXISTS (SELECT 1 FROM verdicts e WHERE e.post_id = v.post_id AND e.action = 1 AND e.undone_at IS NULL),
				COALESCE((SELECT grade FROM posts WHERE id = v.post_id AND online = TRUE), 0), NULL)`,
			`verdicts v WHERE v.action = 1 AND NOT EXISTS (SELECT 1 FROM verdicts e WHERE e.post_id = v.post_id AND e.action = 1 AND e.id < v.id)`, posts},
		{"p.kol_id", "p.sent_at", `NULL`, `posts p WHERE NOT EXISTS (SELECT 1 FROM verdicts v WHERE v.post_id = p.id AND v.action = 1)`, posts},
		{"f.kol_id", "f.created_at", `NULL`, `follows f WHERE TRUE`, func(f *Figures, _ *int, n int) { f.Fans += n }},
		{"p.kol_id", "s.saved_at", `NULL`, `user_saves s JOIN posts p ON p.id = s.post_id WHERE TRUE`, func(f *Figures, _ *int, n int) { f.Saves += n }},
	} {
		type row struct {
			kol   uint64
			day   time.Time // by day, so that MySQL needs to know nothing of weeks
			grade *int
			n     int
		}
		rows, err := post.Each(ctx, s.DB, `SELECT `+q.kol+`, DATE(`+q.at+` + INTERVAL 8 HOUR), `+q.grade+` grade, COUNT(*) FROM `+q.from+
			` AND `+q.kol+` IN `+in+` AND `+q.at+` >= ? AND `+q.at+` < ? GROUP BY 1, 2, 3`, args,
			func(rows *sql.Rows, r *row) error { return rows.Scan(&r.kol, &r.day, &r.grade, &r.n) })
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			i := 0
			for r.day.Format(time.DateOnly) < out[r.kol][i].From {
				i++
			}
			q.add(&out[r.kol][i], r.grade, r.n)
		}
	}
	return out, nil
}

// list is ids for an IN.
func list(ids []uint64) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return "(" + strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + ")", args
}
