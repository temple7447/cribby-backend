package store

import (
	"context"
	"math/bits"

	"campus-backend/internal/db"
)

// photoHashSlack is how many of the 64 fingerprint bits may differ and still count as the same picture.
const photoHashSlack = 4

func SavePhotoHash(ctx context.Context, ex db.Executor, photoID string, listingID int, hash uint64) error {
	_, err := ex.Exec(ctx, `INSERT INTO listing_photo_hashes (photo_id, listing_id, hash) VALUES (?,?,?)`, photoID, listingID, int64(hash))
	return err
}

func DeletePhotoHash(ctx context.Context, ex db.Executor, photoID string) error {
	_, err := ex.Exec(ctx, `DELETE FROM listing_photo_hashes WHERE photo_id = ?`, photoID)
	return err
}

// FindPhotoOfOtherOwner finds an earlier live or waiting home, posted by someone else and not itself flagged
// as a copy, that has the same picture. 0 if there is none.
func FindPhotoOfOtherOwner(ctx context.Context, ex db.Executor, hash uint64, ownerID, listingID int) (int, error) {
	rows, err := ex.Query(ctx, `SELECT h.listing_id, h.hash FROM listing_photo_hashes h JOIN listings l ON l.id = h.listing_id
		WHERE l.status IN ('pending','approved') AND (l.owner_id IS NULL OR l.owner_id <> ?) AND l.id < ?
		AND NOT EXISTS (SELECT 1 FROM listing_flags f WHERE f.listing_id = l.id) ORDER BY l.id`, ownerID, listingID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var other int64
		if err := rows.Scan(&id, &other); err != nil {
			return 0, err
		}
		if bits.OnesCount64(hash^uint64(other)) <= photoHashSlack {
			return id, nil
		}
	}
	return 0, rows.Err()
}
