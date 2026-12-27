package review

import (
	"context"
	"database/sql"
	"time"
)

// Figures is one KOL in one day, week or month. Grades counts the four grades, the highest first; nil for a KOL, who must
// not learn that there are any.
type Figures struct {
	From     string `json:"from"`
	Posts    int    `json:"posts"`
	Passed   int    `json:"passed"`
	Rejected int    `json:"rejected"`
	Fans     int    `json:"fans"`
	Saves    int    `json:"saves"`
	Grades   []int  `json:"grades,omitempty"`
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

// recent is how many periods a KOL's own page shows.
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

// Stats counts the rows themselves; no figure is kept anywhere. A folder counts once, when it was first sent in, with the
// verdict that stands now: of its last one, unless that only turned down an edit or new videos, which left the post as it
// was. Verdicts outlive what they were about, so no KOL gets rid of a no by deleting the post.
func (s *Store) Stats(ctx context.Context, starts []time.Time, end time.Time, kolIDs ...uint64) (map[uint64][]Figures, error) {
	out := map[uint64][]Figures{}
	for _, id := range kolIDs {
		for _, at := range starts {
			out[id] = append(out[id], Figures{From: at.Format(time.DateOnly), Grades: make([]int, 4)})
		}
	}
	if len(kolIDs) == 0 {
		return out, nil
	}
	in, ids := list(kolIDs)
	args := append(ids, starts[len(starts)-1].UTC(), end.UTC())
	for _, q := range []struct {
		kol, at, grade, from string
		add                  func(f *Figures, grade *int, n int)
	}{
		{"v.kol_id", "v.sent_at", `(SELECT l.grade FROM verdicts l WHERE l.folder_id = v.folder_id AND NOT (l.kind IN (3, 4) AND l.grade = 0) ORDER BY l.id DESC LIMIT 1)`,
			`verdicts v WHERE v.kind = 1`, func(f *Figures, grade *int, n int) {
				f.Posts += n
				if *grade == 0 {
					f.Rejected += n
				} else {
					f.Passed += n
					f.Grades[*grade-1] += n
				}
			}},
		{"p.kol_id", "p.created_at", `NULL`, `posts p WHERE p.status = 4 AND p.folder_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM verdicts v WHERE v.folder_id = p.folder_id)`,
			func(f *Figures, _ *int, n int) { f.Posts += n }},
		{"f.kol_id", "f.created_at", `NULL`, `follows f WHERE TRUE`, func(f *Figures, _ *int, n int) { f.Fans += n }},
		{"f.kol_id", "s.saved_at", `NULL`, `user_saves s JOIN folders f ON f.id = s.folder_id WHERE TRUE`, func(f *Figures, _ *int, n int) { f.Saves += n }},
	} {
		// By day, so that MySQL needs to know nothing of weeks.
		err := each(ctx, s.DB, `SELECT `+q.kol+`, DATE(`+q.at+` + INTERVAL 8 HOUR), `+q.grade+`, COUNT(*) FROM `+q.from+
			` AND `+q.kol+` IN `+in+` AND `+q.at+` >= ? AND `+q.at+` < ? GROUP BY 1, 2, 3`, args, func(rows *sql.Rows) error {
			var kol uint64
			var day time.Time
			var grade *int
			var n int
			if err := rows.Scan(&kol, &day, &grade, &n); err != nil {
				return err
			}
			i := 0
			for day.Format(time.DateOnly) < out[kol][i].From {
				i++
			}
			q.add(&out[kol][i], grade, n)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
