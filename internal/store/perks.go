package store

import (
	"context"
	"time"

	"campus-backend/internal/db"
)

// PerkBoostsUsed counts the free boosts a verifier has used since the given time.
func PerkBoostsUsed(ctx context.Context, ex db.Executor, userID int, since time.Time) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM perk_boosts WHERE user_id = ? AND created_at >= ?`, userID, db.Time{Time: since}).Scan(&n)
	return n, err
}

func RecordPerkBoost(ctx context.Context, ex db.Executor, userID, listingID int) error {
	_, err := ex.Exec(ctx, `INSERT INTO perk_boosts (user_id, listing_id, created_at) VALUES (?,?,?)`, userID, listingID, db.Now())
	return err
}
