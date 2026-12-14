package api

import (
	"net/http"
	"time"

	"campus-backend/internal/store"
)

// agentDashboard: GET /agents/me/dashboard — everything an onboarded agent sees on their dashboard:
// their numbers, homes, bookings, the people they brought in, money, and this month's leaderboard.
func (s *Server) agentDashboard(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	a, err := store.AgentByUser(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	if a == nil || a.Status != "active" {
		return httpErr(http.StatusForbidden, "This dashboard is for active Cribby Agents. Apply at cribby.space/agents.")
	}
	if err := store.AgentStats(ctx, ex, a); err != nil {
		return err
	}
	a.Phone = ""
	a.StaffNote = ""
	info, err := s.agentProgramInfo(ctx, user.Country)
	if err != nil {
		return err
	}
	earnings, err := store.EarningsFor(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	if earnings == nil {
		earnings = []store.AgentEarning{}
	}
	homes, err := store.AgentHomes(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	bookings, err := store.AgentBookings(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	refs, err := store.AgentReferrals(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	board, err := store.AgentLeaderboard(ctx, ex, a.Country, monthStart, user.ID)
	if err != nil {
		return err
	}
	month := 0
	for _, e := range earnings {
		if !e.CreatedAt.Before(monthStart) {
			month += e.Amount
		}
	}
	next, need := "", 0
	switch a.Rank {
	case "agent":
		next, need = "senior", 5-a.Bookings
	case "senior":
		next, need = "lead", 20-a.Bookings
	}
	if need < 0 {
		need = 0
	}
	out := map[string]any{
		"agent": a, "program": info, "earnings": earnings, "homes": nonNil(homes), "bookings": nonNil(bookings),
		"referrals": nonNil(refs), "leaderboard": board, "month_earned": month,
		"next_rank": next, "bookings_to_next_rank": need,
	}
	if a.ReferralCode != "" {
		out["link"] = "https://www.cribby.space/listings?ref=" + a.ReferralCode
		out["agent_invite_link"] = "https://www.cribby.space/agents?ref=" + a.ReferralCode
		out["landlord_invite_link"] = "https://www.cribby.space/list-your-property?ref=" + a.ReferralCode
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}
