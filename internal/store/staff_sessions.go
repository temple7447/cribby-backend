package store

import (
	"context"
	"time"

	"campus-backend/internal/db"
)

type StaffSession struct {
	ID         int     `json:"id"`
	UserID     int     `json:"user_id"`
	Device     string  `json:"device"`
	IP         string  `json:"ip"`
	CreatedAt  db.Time `json:"created_at"`
	LastSeenAt db.Time `json:"last_seen_at"`
	ExpiresAt  db.Time `json:"expires_at"`
	Revoked    bool    `json:"revoked"`
}

const staffSessionCols = `id, user_id, device, ip, created_at, last_seen_at, expires_at, revoked`

func scanStaffSession(s rowScanner) (StaffSession, error) {
	var x StaffSession
	err := s.Scan(&x.ID, &x.UserID, &x.Device, &x.IP, &x.CreatedAt, &x.LastSeenAt, &x.ExpiresAt, &x.Revoked)
	return x, err
}

func CreateStaffSession(ctx context.Context, ex db.Executor, userID int, tokenHash, device, ip string, ttl time.Duration) (int, error) {
	now := time.Now().UTC()
	return ex.InsertID(ctx, `INSERT INTO staff_sessions (user_id, token_hash, device, ip, created_at, last_seen_at, expires_at, revoked)
		VALUES (?,?,?,?,?,?,?,?)`, userID, tokenHash, device, ip, db.Time{Time: now}, db.Time{Time: now}, db.Time{Time: now.Add(ttl)}, false)
}

func StaffSessionByHash(ctx context.Context, ex db.Executor, tokenHash string) (*StaffSession, error) {
	return queryOne(ctx, ex, scanStaffSession, `SELECT `+staffSessionCols+` FROM staff_sessions WHERE token_hash = ?`, tokenHash)
}

func TouchStaffSession(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `UPDATE staff_sessions SET last_seen_at = ? WHERE id = ?`, db.Now(), id)
	return err
}

func RevokeStaffSession(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `UPDATE staff_sessions SET revoked = ? WHERE id = ?`, true, id)
	return err
}

// RevokeAllStaffSessions ends every open session of one person. Returns how many were open.
func RevokeAllStaffSessions(ctx context.Context, ex db.Executor, userID int) (int64, error) {
	res, err := ex.Exec(ctx, `UPDATE staff_sessions SET revoked = ? WHERE user_id = ? AND revoked = ?`, true, userID, false)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// StaffSessions lists one person's recent sessions, newest first.
func StaffSessions(ctx context.Context, ex db.Executor, userID int) ([]StaffSession, error) {
	return queryList(ctx, ex, scanStaffSession, `SELECT `+staffSessionCols+` FROM staff_sessions WHERE user_id = ?
		ORDER BY created_at DESC, id DESC LIMIT 20`, userID)
}

// KnownStaffDevice reports whether this person has signed in from this device before.
func KnownStaffDevice(ctx context.Context, ex db.Executor, userID int, device string) (bool, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM staff_sessions WHERE user_id = ? AND device = ?`, userID, device).Scan(&n)
	return n > 0, err
}

func OwnerEmails(ctx context.Context, ex db.Executor) ([]string, error) {
	return queryList(ctx, ex, func(s rowScanner) (string, error) {
		var e string
		err := s.Scan(&e)
		return e, err
	}, `SELECT email FROM users WHERE is_admin = ? AND (staff_role = 'owner' OR staff_role IS NULL OR staff_role = '') ORDER BY id`, true)
}
