package store

import (
	"context"
	"time"

	"campus-backend/internal/db"
)

// WeekCounts is what happened on Cribby in one week (Monday 00:00 UTC to the next Monday).
type WeekCounts struct {
	Start    time.Time `json:"start"`
	Signups  int       `json:"signups"`
	Homes    int       `json:"homes"`
	Bookings int       `json:"bookings"`
	Orders   int       `json:"orders"`
}

// WeekStart is the Monday 00:00 UTC on or before t.
func WeekStart(t time.Time) time.Time {
	t = t.UTC()
	d := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-d, 0, 0, 0, 0, time.UTC)
}

// CountsBetween counts sign-ups, new homes, booking requests and orders made in [from, to).
func CountsBetween(ctx context.Context, ex db.Executor, from, to time.Time) (WeekCounts, error) {
	c := WeekCounts{Start: from}
	f, t := db.Time{Time: from}, db.Time{Time: to}
	err := ex.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM users WHERE created_at >= ? AND created_at < ?),
		(SELECT COUNT(*) FROM listings WHERE created_at >= ? AND created_at < ?),
		(SELECT COUNT(*) FROM bookings WHERE created_at >= ? AND created_at < ?),
		(SELECT COUNT(*) FROM orders WHERE created_at >= ? AND created_at < ?)`,
		f, t, f, t, f, t, f, t).Scan(&c.Signups, &c.Homes, &c.Bookings, &c.Orders)
	return c, err
}

// WeeklyCounts is the last `weeks` weeks, oldest first, the current (unfinished) week last.
func WeeklyCounts(ctx context.Context, ex db.Executor, now time.Time, weeks int) ([]WeekCounts, error) {
	cur := WeekStart(now)
	out := make([]WeekCounts, 0, weeks)
	for i := weeks - 1; i >= 0; i-- {
		from := cur.AddDate(0, 0, -7*i)
		c, err := CountsBetween(ctx, ex, from, from.AddDate(0, 0, 7))
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// CampusCount is how many people picked a school, all time and since a date.
type CampusCount struct {
	SchoolID int    `json:"school_id"`
	Name     string `json:"name"`
	Users    int    `json:"users"`
	Recent   int    `json:"recent"`
}

// SignupsByCampus is the schools with the most people, with how many joined since `since`.
func SignupsByCampus(ctx context.Context, ex db.Executor, since time.Time, limit int) ([]CampusCount, error) {
	return queryList(ctx, ex, func(s rowScanner) (CampusCount, error) {
		var c CampusCount
		err := s.Scan(&c.SchoolID, &c.Name, &c.Users, &c.Recent)
		return c, err
	}, `SELECT s.id, s.name, COUNT(*),
		SUM(CASE WHEN u.created_at >= ? THEN 1 ELSE 0 END)
		FROM users u JOIN schools s ON s.id = u.school_id
		GROUP BY s.id, s.name ORDER BY COUNT(*) DESC, s.id LIMIT ?`, db.Time{Time: since}, limit)
}
