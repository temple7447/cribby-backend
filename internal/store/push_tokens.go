package store

import (
	"context"

	"campus-backend/internal/db"
)

// SavePushToken links a phone's push token to a user. A token belongs to one user: whoever signed in last.
func SavePushToken(ctx context.Context, ex db.Executor, userID int, token, platform string) error {
	if _, err := ex.Exec(ctx, `DELETE FROM push_tokens WHERE token = ?`, token); err != nil {
		return err
	}
	_, err := ex.Exec(ctx, `INSERT INTO push_tokens (user_id, token, platform, created_at) VALUES (?,?,?,?)`, userID, token, platform, db.Now())
	return err
}

func DeletePushToken(ctx context.Context, ex db.Executor, token string) error {
	_, err := ex.Exec(ctx, `DELETE FROM push_tokens WHERE token = ?`, token)
	return err
}

func scanToken(s rowScanner) (string, error) {
	var t string
	err := s.Scan(&t)
	return t, err
}

func PushTokensForUser(ctx context.Context, ex db.Executor, userID int) ([]string, error) {
	return queryList(ctx, ex, scanToken, `SELECT token FROM push_tokens WHERE user_id = ? ORDER BY id DESC LIMIT 10`, userID)
}

func PushTokensForEmail(ctx context.Context, ex db.Executor, email string) ([]string, error) {
	return queryList(ctx, ex, scanToken, `SELECT t.token FROM push_tokens t JOIN users u ON u.id = t.user_id
		WHERE LOWER(u.email) = LOWER(?) ORDER BY t.id DESC LIMIT 10`, email)
}
