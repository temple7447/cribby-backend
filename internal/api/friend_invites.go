package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"campus-backend/internal/country"
	"campus-backend/internal/store"
)

// Invite a friend: everyone has a personal code. When a friend who joined with it gets a rental approved, the
// person who invited them earns a reward (once per friend, up to a monthly limit), paid by bank transfer.

// myInvite: GET /referrals/me — my personal code, the link to share, and how it is going.
func (s *Server) myInvite(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	code, err := store.PersonalCode(ctx, ex, user.ID, user.Name)
	if err != nil {
		return err
	}
	stats, err := store.FriendStats(ctx, ex, user.ID, code)
	if err != nil {
		return err
	}
	c := country.Get(user.Country)
	writeJSON(w, http.StatusOK, map[string]any{
		"code": code, "link": "https://www.cribby.space/?ref=" + code,
		"reward": store.GetFriendReward(ctx, ex), "currency": c.Currency, "symbol": c.Symbol,
		"monthly_limit": store.MaxFriendRewardsPerMonth,
		"joined":        stats.Joined, "rented": stats.Rented, "earned_owed": stats.Owed, "earned_paid": stats.Paid,
	})
	return nil
}

// rewardFriendInvite runs when a booking is approved: the first rental a friend gets earns the person who
// invited them a reward. Booking a home you invited yourself to is blocked at sign-up (own codes are ignored).
func (s *Server) rewardFriendInvite(ctx context.Context, friendID int) {
	ex := s.DB.Executor
	amount := store.GetFriendReward(ctx, ex)
	if amount <= 0 {
		return
	}
	inviter, err := store.InviterOf(ctx, ex, friendID)
	if err != nil || inviter == 0 || inviter == friendID {
		return
	}
	now := time.Now().UTC()
	if n, err := store.FriendRewardsSince(ctx, ex, inviter, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)); err != nil || n >= store.MaxFriendRewardsPerMonth {
		return
	}
	cc := s.userCountry(ctx, inviter)
	added, err := store.AddUserEarning(ctx, ex, inviter, "friend_rented", friendID, amount, country.Get(cc).Currency, "A friend you invited rented a home")
	if err != nil || !added {
		return
	}
	s.notify("", inviter, fmt.Sprintf("You earned %s 🎉", country.Money(cc, amount)), "A friend you invited just had their rental approved.", "/(tabs)/profile")
}

// adminGetFriendReward / adminSaveFriendReward: the invite reward amount.
func (s *Server) adminGetFriendReward(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"amount": store.GetFriendReward(r.Context(), s.DB.Executor), "monthly_limit": store.MaxFriendRewardsPerMonth})
	return nil
}

func (s *Server) adminSaveFriendReward(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	var p struct {
		Amount int `json:"amount"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	if p.Amount < 0 || p.Amount > 10_000_000 {
		return httpErr(http.StatusUnprocessableEntity, "Amount must be between 0 and 10,000,000")
	}
	if err := store.SaveFriendReward(r.Context(), s.DB.Executor, p.Amount); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "amount": p.Amount})
	return nil
}
