package store

import (
	"context"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
)

// The landlord trust badge is earned, never set by hand: the landlord's ID was approved, at least one of
// their live homes is marked Verified, and their homes together have enough good reviews. It is worked out
// when listings are read, so it disappears again if the reviews or checks do.
const (
	TrustMinReviews = 3
	TrustMinRating  = 4.0
)

// StampTrust sets LandlordTrusted on each listing whose landlord has earned the badge.
func StampTrust(ctx context.Context, ex db.Executor, listings []*model.Listing) error {
	if err := StampAgents(ctx, ex, listings); err != nil {
		return err
	}
	seen := map[int]bool{}
	var args []any
	for _, l := range listings {
		l.LandlordTrusted = false
		if l.OwnerID != nil && l.LandlordVerified && !seen[*l.OwnerID] {
			seen[*l.OwnerID] = true
			args = append(args, *l.OwnerID)
		}
	}
	if len(args) == 0 {
		return nil
	}
	owners := placeholders(len(args))
	args = append(args, "approved", true, TrustMinReviews, TrustMinRating)
	rows, err := ex.Query(ctx, `SELECT l.owner_id FROM listings l JOIN reviews r ON r.listing_id = l.id
		WHERE l.owner_id IN (`+owners+`)
		AND l.owner_id IN (SELECT owner_id FROM listings WHERE status = ? AND verified = ? AND owner_id IS NOT NULL)
		GROUP BY l.owner_id HAVING COUNT(r.id) >= ? AND AVG(r.rating) >= ?`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	trusted := map[int]bool{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return err
		}
		trusted[id] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range listings {
		l.LandlordTrusted = l.LandlordVerified && l.OwnerID != nil && trusted[*l.OwnerID]
	}
	return nil
}
