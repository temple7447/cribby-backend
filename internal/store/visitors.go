package store

import (
	"context"
	"time"

	"campus-backend/internal/db"
)

// RecordVisit notes that this visitor (a random id from their own device) opened the app or website today.
// signedIn only ever turns on: a visitor who made an account stops counting as a guest.
func RecordVisit(ctx context.Context, ex db.Executor, visitor, platform, day string, hour int, signedIn bool) error {
	if _, err := ex.Exec(ctx, `INSERT INTO visitors (visitor, platform, first_day, last_day, signed_in) VALUES (?,?,?,?,?)
		ON CONFLICT (visitor) DO UPDATE SET last_day = excluded.last_day,
		signed_in = (visitors.signed_in OR excluded.signed_in)`, visitor, platform, day, day, signedIn); err != nil {
		return err
	}
	_, err := ex.Exec(ctx, `INSERT INTO visitor_days (visitor, day, platform, hour) VALUES (?,?,?,?) ON CONFLICT (visitor, day) DO NOTHING`, visitor, day, platform, hour)
	return err
}

// VisitorWindow is one stretch of time: who was active, who was new, and how many never signed in.
type VisitorWindow struct {
	Active int `json:"active"`
	New    int `json:"new"`
	Guests int `json:"guests"` // active in the window and never signed in
	App    int `json:"app"`
	Web    int `json:"web"`
}

// VisitorDay is one day of the chart.
type VisitorDay struct {
	Day string `json:"day"`
	App int    `json:"app"`
	Web int    `json:"web"`
}

// VisitorStats is what the dashboard shows.
type VisitorStats struct {
	Today     VisitorWindow `json:"today"`
	Week      VisitorWindow `json:"week"`
	Month     VisitorWindow `json:"month"`
	AllTime   int           `json:"all_time"`
	AllGuests int           `json:"all_guests"`
	Days      []VisitorDay  `json:"days"`
	// Hours[h] is how many visitors first opened Cribby that day in hour h, West Africa Time (UTC+1), over 30 days.
	Hours [24]int `json:"hours"`
	// Frequency[n-1] is how many of the last 7 days' visitors came on n different days.
	Frequency [7]int `json:"frequency"`
}

func visitorWindow(ctx context.Context, ex db.Executor, since string) (VisitorWindow, error) {
	var w VisitorWindow
	err := ex.QueryRow(ctx, `SELECT
		COUNT(DISTINCT d.visitor),
		COUNT(DISTINCT CASE WHEN v.first_day >= ? THEN d.visitor END),
		COUNT(DISTINCT CASE WHEN v.signed_in = ? THEN d.visitor END),
		COUNT(DISTINCT CASE WHEN d.platform = 'app' THEN d.visitor END),
		COUNT(DISTINCT CASE WHEN d.platform = 'web' THEN d.visitor END)
		FROM visitor_days d JOIN visitors v ON v.visitor = d.visitor WHERE d.day >= ?`, since, false, since).
		Scan(&w.Active, &w.New, &w.Guests, &w.App, &w.Web)
	return w, err
}

// VisitorSummary counts visitors today, over 7 days and over 30 days, plus a 14-day chart.
func VisitorSummary(ctx context.Context, ex db.Executor, now time.Time) (*VisitorStats, error) {
	day := func(back int) string { return now.AddDate(0, 0, -back).Format("2006-01-02") }
	out := &VisitorStats{}
	var err error
	if out.Today, err = visitorWindow(ctx, ex, day(0)); err != nil {
		return nil, err
	}
	if out.Week, err = visitorWindow(ctx, ex, day(6)); err != nil {
		return nil, err
	}
	if out.Month, err = visitorWindow(ctx, ex, day(29)); err != nil {
		return nil, err
	}
	if err = ex.QueryRow(ctx, `SELECT COUNT(*), COUNT(CASE WHEN signed_in = ? THEN 1 END) FROM visitors`, false).Scan(&out.AllTime, &out.AllGuests); err != nil {
		return nil, err
	}
	byDay := map[string]*VisitorDay{}
	for i := 13; i >= 0; i-- {
		d := day(i)
		out.Days = append(out.Days, VisitorDay{Day: d})
		byDay[d] = &out.Days[len(out.Days)-1]
	}
	rows, err := ex.Query(ctx, `SELECT day, platform, COUNT(*) FROM visitor_days WHERE day >= ? GROUP BY day, platform`, day(13))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d, p string
		var n int
		if err := rows.Scan(&d, &p, &n); err != nil {
			return nil, err
		}
		if x := byDay[d]; x != nil {
			if p == "app" {
				x.App = n
			} else {
				x.Web = n
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hr, err := ex.Query(ctx, `SELECT hour, COUNT(*) FROM visitor_days WHERE day >= ? AND hour >= 0 GROUP BY hour`, day(29))
	if err != nil {
		return nil, err
	}
	defer hr.Close()
	for hr.Next() {
		var h, n int
		if err := hr.Scan(&h, &n); err != nil {
			return nil, err
		}
		out.Hours[(h+1)%24] += n // UTC -> West Africa Time
	}
	if err := hr.Err(); err != nil {
		return nil, err
	}
	fr, err := ex.Query(ctx, `SELECT n, COUNT(*) FROM (SELECT visitor, COUNT(*) AS n FROM visitor_days WHERE day >= ? GROUP BY visitor) t GROUP BY n`, day(6))
	if err != nil {
		return nil, err
	}
	defer fr.Close()
	for fr.Next() {
		var n, c int
		if err := fr.Scan(&n, &c); err != nil {
			return nil, err
		}
		if n >= 1 && n <= 7 {
			out.Frequency[n-1] = c
		}
	}
	return out, fr.Err()
}
