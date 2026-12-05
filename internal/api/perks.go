package api

import (
	"net/http"
	"time"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

// Ambassador perks: checking homes earns free "Featured" spots for the verifier's own homes. The allowance
// starts again each calendar month (UTC).

const perkBoostDays = 7

func perkBoostsPerMonth(tier string) int {
	switch tier {
	case "bronze":
		return 1
	case "silver":
		return 2
	case "gold":
		return 4
	}
	return 0
}

func monthStart() time.Time {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// usePerkBoost: POST /verifier/boosts/{listing_id}.
func (s *Server) usePerkBoost(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = s.DB.InTx(ctx, func(tx db.Executor) error {
		// Taking the verifier's row first makes two taps at once queue up, so the allowance can't be overspent.
		if _, err := tx.Exec(ctx, `UPDATE verifiers SET verified_count = verified_count WHERE user_id = ?`, user.ID); err != nil {
			return err
		}
		v, err := store.VerifierFor(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		if v == nil {
			return httpErr(http.StatusForbidden, "Free boosts are for verifiers")
		}
		tier, _ := verifierTier(v.VerifiedCount)
		allowed := perkBoostsPerMonth(tier)
		if allowed == 0 {
			return httpErr(http.StatusForbidden, "Check 5 homes to earn free boosts")
		}
		used, err := store.PerkBoostsUsed(ctx, tx, user.ID, monthStart())
		if err != nil {
			return err
		}
		if used >= allowed {
			return httpErr(http.StatusConflict, "You've used this month's free boosts")
		}
		l, err := store.ListingByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if l == nil || l.OwnerID == nil || *l.OwnerID != user.ID {
			return httpErr(http.StatusNotFound, "Listing not found")
		}
		if l.Status != model.ListingApproved {
			return httpErr(http.StatusConflict, "Only a live home can be boosted")
		}
		active, err := store.ActiveBoosts(ctx, tx, []int{id})
		if err != nil {
			return err
		}
		if active[id] {
			return httpErr(http.StatusConflict, "This home is already featured")
		}
		until := db.Time{Time: time.Now().UTC().Add(perkBoostDays * 24 * time.Hour)}
		if err := store.SetListingBoost(ctx, tx, id, &until); err != nil {
			return err
		}
		return store.RecordPerkBoost(ctx, tx, user.ID, id)
	})
	if err != nil {
		return err
	}
	return s.verifierMe(w, r)
}
