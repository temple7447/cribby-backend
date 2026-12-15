package store

import (
	"context"
	"time"

	"campus-backend/internal/db"
)

func SaveHandoff(ctx context.Context, ex db.Executor, codeHash string, userID int, site string, expires time.Time) error {
	_, _ = ex.Exec(ctx, `DELETE FROM login_handoffs WHERE expires_at < ?`, db.Time{Time: time.Now().UTC().Add(-time.Hour)})
	_, err := ex.Exec(ctx, `INSERT INTO login_handoffs (code_hash, user_id, site, expires_at, used) VALUES (?,?,?,?,false)`,
		codeHash, userID, site, db.Time{Time: expires.UTC()})
	return err
}

// UseHandoff spends a code once. It returns who it is for and which site, or ok=false.
func UseHandoff(ctx context.Context, ex db.Executor, codeHash string, now time.Time) (userID int, site string, ok bool, err error) {
	res, err := ex.Exec(ctx, `UPDATE login_handoffs SET used = true WHERE code_hash = ? AND used = false AND expires_at > ?`,
		codeHash, db.Time{Time: now.UTC()})
	if err != nil {
		return 0, "", false, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, "", false, nil
	}
	err = ex.QueryRow(ctx, `SELECT user_id, site FROM login_handoffs WHERE code_hash = ?`, codeHash).Scan(&userID, &site)
	return userID, site, err == nil, err
}
