package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"campus-backend/internal/country"
	"campus-backend/internal/store"
)

// adminGetUserListingReward: GET /admin/user-listing-reward — the reward paid per confirmed listing.
func (s *Server) adminGetUserListingReward(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	amount, err := store.GetUserListingReward(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"amount": amount})
	return nil
}

// adminSaveUserListingReward: PUT /admin/user-listing-reward {amount} — set the reward per confirmed listing.
func (s *Server) adminSaveUserListingReward(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	var p struct {
		Amount int `json:"amount"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	if p.Amount < 0 || p.Amount > 100_000_000 {
		return httpErr(http.StatusUnprocessableEntity, "Amount must be between 0 and 100,000,000")
	}
	if err := store.SaveUserListingReward(r.Context(), s.DB.Executor, p.Amount); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "amount": p.Amount})
	return nil
}

// adminListUserEarnings: GET /admin/user-listing-earnings?status=owed|paid
func (s *Server) adminListUserEarnings(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	status := r.URL.Query().Get("status")
	if status != "paid" {
		status = "owed"
	}
	list, err := store.GetUserEarnings(r.Context(), s.DB.Executor, status)
	if err != nil {
		return err
	}
	if list == nil {
		list = []store.UserEarning{}
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

// adminPayUserEarning: POST /admin/user-listing-earnings/{id}/paid {reference}
func (s *Server) adminPayUserEarning(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	var b struct {
		Reference string `json:"reference"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	ref := strings.TrimSpace(b.Reference)
	if ref == "" || len(ref) > 100 {
		return httpErr(http.StatusUnprocessableEntity, "Enter the bank transfer reference")
	}
	amount, err := store.MarkUserEarningPaid(r.Context(), s.DB.Executor, id, ref)
	if err != nil {
		return err
	}
	if amount > 0 {
		// notify the user
		var userID int
		if err := s.DB.Executor.QueryRow(r.Context(), `SELECT user_id FROM user_earnings WHERE id = ?`, id).Scan(&userID); err == nil {
			s.notify("", userID, "You've been paid 💸", "Cribby sent you "+country.Money(country.Default, amount)+". Reference: "+ref, "/(tabs)/profile")
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"paid": amount})
	return nil
}

// creditUserListingReward pays the poster once their home has been verified in person (and is live). It is
// called when a home becomes Verified, or on approval if it already is. AddUserEarning makes it once per home.
func (s *Server) creditUserListingReward(ctx context.Context, listingID, ownerID int, title string) {
	ex := s.DB.Executor
	amount, err := store.GetUserListingReward(ctx, ex)
	if err != nil || amount <= 0 {
		return
	}
	countryCode := s.userCountry(ctx, ownerID)
	c := country.Get(countryCode)
	added, err := store.AddUserEarning(ctx, ex, ownerID, "listing_confirmed", listingID, amount, c.Code, "Home confirmed: "+clip(title, 150))
	if err != nil || !added {
		return
	}
	s.notify("", ownerID, fmt.Sprintf("You earned %s 🎉", country.Money(c.Code, amount)), "Your home was confirmed, so your reward is on its way.", fmt.Sprintf("/listing/%d", listingID))
}

// SweepPosterFallbackRewards pays posters whose approved home has stayed live and unreported for 30 days even
// though nobody has verified it yet (for example no agent covers that school). A home that is later verified
// can't pay twice, because the reward is recorded once per home.
func (s *Server) SweepPosterFallbackRewards(ctx context.Context, now time.Time) {
	ex := s.DB.Executor
	if amount, err := store.GetUserListingReward(ctx, ex); err != nil || amount <= 0 {
		return
	}
	due, err := store.HomesDueFallbackReward(ctx, ex, now)
	if err != nil {
		s.log.Warn("poster fallback rewards failed", "err", err)
		return
	}
	for _, d := range due {
		l, err := store.ListingByID(ctx, ex, d[0])
		if err != nil || l == nil {
			continue
		}
		s.creditUserListingReward(ctx, d[0], d[1], l.Title)
	}
}
