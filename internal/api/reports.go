package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"campus-backend/internal/store"
)

// adminWeeklyReport: GET /admin/reports/weekly?weeks=12 — counts per week for the charts, and the top campuses.
func (s *Server) adminWeeklyReport(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	q := newQuery(r)
	weeks := 12
	if n := q.optInt("weeks"); n != nil && *n >= 1 && *n <= 52 {
		weeks = *n
	}
	if err := q.err(); err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	now := time.Now().UTC()
	counts, err := store.WeeklyCounts(ctx, ex, now, weeks)
	if err != nil {
		return err
	}
	campuses, err := store.SignupsByCampus(ctx, ex, now.AddDate(0, 0, -30), 10)
	if err != nil {
		return err
	}
	if campuses == nil {
		campuses = []store.CampusCount{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"weeks": counts, "campuses": campuses})
	return nil
}

// SendWeeklySummary emails the owners last week's numbers, once per week (safe across restarts and
// several servers, because the week is recorded before sending).
func (s *Server) SendWeeklySummary(ctx context.Context, now time.Time) {
	this := store.WeekStart(now)
	last := this.AddDate(0, 0, -7)
	key := "weekly_summary:" + last.Format("2006-01-02")
	ex := s.DB.Executor
	done, err := s.DB.MarkApplied(ctx, ex, key)
	if err != nil || done {
		return
	}
	cur, err := store.CountsBetween(ctx, ex, last, this)
	if err != nil {
		s.log.Error("weekly summary", "err", err)
		return
	}
	prev, _ := store.CountsBetween(ctx, ex, last.AddDate(0, 0, -7), last)
	campuses, _ := store.SignupsByCampus(ctx, ex, last, 5)
	owners, err := store.OwnerEmails(ctx, ex)
	if err != nil {
		return
	}
	line := func(name string, a, b int) string {
		return fmt.Sprintf("%s: %d (%s on the week before)", name, a, change(a, b))
	}
	var b strings.Builder
	b.WriteString(line("New sign-ups", cur.Signups, prev.Signups) + "\n")
	b.WriteString(line("New homes", cur.Homes, prev.Homes) + "\n")
	b.WriteString(line("Booking requests", cur.Bookings, prev.Bookings) + "\n")
	b.WriteString(line("Marketplace orders", cur.Orders, prev.Orders) + "\n")
	if len(campuses) > 0 {
		b.WriteString("\nBiggest campuses (new this week / total):\n")
		for _, c := range campuses {
			fmt.Fprintf(&b, "• %s: %d / %d\n", c.Name, c.Recent, c.Users)
		}
	}
	b.WriteString("\nSee the charts in the admin dashboard under Reports.")
	item := fmt.Sprintf("Week of %s", last.Format("2 Jan 2006"))
	for _, to := range owners {
		if err := s.mail.SendOrderUpdate(ctx, to, "Your Cribby week in numbers",
			"Here is how Cribby did last week.", item, b.String()); err != nil {
			s.log.Warn("weekly summary email failed", "err", err)
		}
	}
}

func change(a, b int) string {
	switch {
	case b == 0 && a == 0:
		return "same as"
	case b == 0:
		return "up from 0"
	case a >= b:
		return fmt.Sprintf("up %d%%", (a-b)*100/b)
	default:
		return fmt.Sprintf("down %d%%", (b-a)*100/b)
	}
}

// RunWeeklySummary checks every hour and sends the summary on Monday from 07:00 UTC (8 am in Nigeria).
func (s *Server) RunWeeklySummary(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := time.Now().UTC()
			if now.Weekday() == time.Monday && now.Hour() >= 7 {
				s.SendWeeklySummary(ctx, now)
			}
		}
	}
}
