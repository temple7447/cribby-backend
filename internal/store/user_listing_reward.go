package store

import (
	"context"

	"campus-backend/internal/db"
)

// DefaultUserListingReward is the amount paid to any user when Cribby confirms their posted home.
var DefaultUserListingReward = 2000 // NGN

// UserListingRewardSetting is the admin-set reward per confirmed listing.
type UserListingRewardSetting struct {
	Name   string `json:"name"`
	Amount int    `json:"amount"`
}

// GetUserListingReward returns the admin-set reward, falling back to the default.
func GetUserListingReward(ctx context.Context, ex db.Executor) (int, error) {
	amount := DefaultUserListingReward
	var name string
	var stored int
	err := ex.QueryRow(ctx, `SELECT name, amount FROM user_listing_reward_settings WHERE name = 'listing_confirmed'`).Scan(&name, &stored)
	if err == nil {
		amount = stored
	}
	return amount, nil
}

// SaveUserListingReward upserts the admin-set reward amount.
func SaveUserListingReward(ctx context.Context, ex db.Executor, amount int) error {
	if amount < 0 {
		amount = 0
	}
	if _, err := ex.Exec(ctx, `DELETE FROM user_listing_reward_settings WHERE name = 'listing_confirmed'`); err != nil {
		return err
	}
	_, err := ex.Exec(ctx, `INSERT INTO user_listing_reward_settings (name, amount) VALUES ('listing_confirmed', ?)`, amount)
	return err
}

// UserEarning is money Cribby owes (or has paid) a regular user for a confirmed listing.
type UserEarning struct {
	ID        int      `json:"id"`
	UserID    int      `json:"user_id"`
	UserName  string   `json:"user_name"`
	Kind      string   `json:"kind"` // listing_confirmed
	RefID     int      `json:"ref_id"`
	Amount    int      `json:"amount"`
	Currency  string   `json:"currency"`
	Note      string   `json:"note"`
	Status    string   `json:"status"` // owed, paid
	Reference string   `json:"reference"`
	CreatedAt db.Time  `json:"created_at"`
	PaidAt    *db.Time `json:"paid_at"`
}

// AddUserEarning records one reward for a user; a second one for the same thing is ignored.
func AddUserEarning(ctx context.Context, ex db.Executor, userID int, kind string, refID, amount int, currency, note string) (bool, error) {
	var n int
	if err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM user_earnings WHERE kind = ? AND ref_id = ?`, kind, refID).Scan(&n); err != nil || n > 0 {
		return false, err
	}
	_, err := ex.Exec(ctx, `INSERT INTO user_earnings (user_id, kind, ref_id, amount, currency, note, status, created_at) VALUES (?,?,?,?,?,?,'owed',?)`,
		userID, kind, refID, amount, currency, note, db.Now())
	if db.IsUniqueViolation(err) {
		return false, nil
	}
	return err == nil, err
}

// GetUserEarnings lists user earnings by status.
func GetUserEarnings(ctx context.Context, ex db.Executor, status string) ([]UserEarning, error) {
	return queryList(ctx, ex, scanUserEarning, `SELECT e.id, e.user_id, COALESCE(u.name, ''), e.kind, e.ref_id, e.amount, e.currency, e.note, e.status, e.reference, e.created_at, e.paid_at
		FROM user_earnings e LEFT JOIN users u ON u.id = e.user_id
		WHERE e.status = ? ORDER BY e.created_at DESC, e.id DESC LIMIT 1000`, status)
}

// MarkUserEarningPaid marks one user earning as paid with a bank reference.
func MarkUserEarningPaid(ctx context.Context, ex db.Executor, earningID int, reference string) (int, error) {
	var amount int
	if err := ex.QueryRow(ctx, `SELECT amount FROM user_earnings WHERE id = ? AND status = 'owed'`, earningID).Scan(&amount); err != nil {
		return 0, err
	}
	_, err := ex.Exec(ctx, `UPDATE user_earnings SET status = 'paid', reference = ?, paid_at = ? WHERE id = ? AND status = 'owed'`,
		reference, db.Now(), earningID)
	return amount, err
}

func scanUserEarning(s rowScanner) (UserEarning, error) {
	var e UserEarning
	err := s.Scan(&e.ID, &e.UserID, &e.UserName, &e.Kind, &e.RefID, &e.Amount, &e.Currency, &e.Note, &e.Status, &e.Reference, &e.CreatedAt, &e.PaidAt)
	return e, err
}
