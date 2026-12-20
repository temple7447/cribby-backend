package store

import (
	"context"
	"crypto/rand"
	"math/big"
	"strings"
	"time"

	"campus-backend/internal/db"
)

// DefaultFriendReward is what a person earns when a friend they invited gets a rental approved.
var DefaultFriendReward = 1000 // NGN

// MaxFriendRewardsPerMonth keeps invite rewards fair: nobody is paid for more than this many friends a month.
const MaxFriendRewardsPerMonth = 10

func GetFriendReward(ctx context.Context, ex db.Executor) int {
	var amount int
	if err := ex.QueryRow(ctx, `SELECT amount FROM user_listing_reward_settings WHERE name = 'friend_rented'`).Scan(&amount); err != nil {
		return DefaultFriendReward
	}
	return amount
}

func SaveFriendReward(ctx context.Context, ex db.Executor, amount int) error {
	if amount < 0 {
		amount = 0
	}
	if _, err := ex.Exec(ctx, `DELETE FROM user_listing_reward_settings WHERE name = 'friend_rented'`); err != nil {
		return err
	}
	_, err := ex.Exec(ctx, `INSERT INTO user_listing_reward_settings (name, amount) VALUES ('friend_rented', ?)`, amount)
	return err
}

const codeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func codeSlug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			break // first word only
		}
		if b.Len() == 8 {
			break
		}
	}
	if b.Len() < 3 {
		return "friend"
	}
	return b.String()
}

// PersonalCode is a person's own invite code; it is made the first time they ask for it.
func PersonalCode(ctx context.Context, ex db.Executor, userID int, name string) (string, error) {
	var code string
	if err := ex.QueryRow(ctx, `SELECT code FROM referral_codes WHERE owner_id = ? AND personal = TRUE ORDER BY created_at LIMIT 1`, userID).Scan(&code); err == nil {
		return code, nil
	}
	for i := 0; i < 8; i++ {
		suffix := make([]byte, 4)
		for j := range suffix {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
			if err != nil {
				return "", err
			}
			suffix[j] = codeAlphabet[n.Int64()]
		}
		code = codeSlug(name) + "-" + string(suffix)
		_, err := ex.Exec(ctx, `INSERT INTO referral_codes (code, owner_id, label, campus_slug, active, personal, created_at) VALUES (?,?,?,?,TRUE,TRUE,?)`,
			code, userID, "Friend invite", "", db.Now())
		if err == nil {
			return code, nil
		}
		if !db.IsUniqueViolation(err) {
			return "", err
		}
	}
	return "", context.DeadlineExceeded
}

// FriendInviteStats counts the people who joined through a personal code, how many of them have had a rental
// approved, and the invite rewards owed and paid.
type FriendInviteStats struct {
	Joined int `json:"joined"`
	Rented int `json:"rented"`
	Owed   int `json:"earned_owed"`
	Paid   int `json:"earned_paid"`
}

func FriendStats(ctx context.Context, ex db.Executor, userID int, code string) (FriendInviteStats, error) {
	var s FriendInviteStats
	if err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM referrals WHERE code = ?`, code).Scan(&s.Joined); err != nil {
		return s, err
	}
	if err := ex.QueryRow(ctx, `SELECT COUNT(DISTINCT r.user_id) FROM referrals r JOIN bookings b ON b.user_id = r.user_id
		WHERE r.code = ? AND b.status = 'approved'`, code).Scan(&s.Rented); err != nil {
		return s, err
	}
	err := ex.QueryRow(ctx, `SELECT COALESCE(SUM(CASE WHEN status = 'owed' THEN amount ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 'paid' THEN amount ELSE 0 END), 0)
		FROM user_earnings WHERE user_id = ? AND kind = 'friend_rented'`, userID).Scan(&s.Owed, &s.Paid)
	return s, err
}

// InviterOf returns who invited this person with a personal code (0 if nobody did).
func InviterOf(ctx context.Context, ex db.Executor, userID int) (int, error) {
	var owner int
	err := ex.QueryRow(ctx, `SELECT c.owner_id FROM referrals r JOIN referral_codes c ON c.code = r.code
		WHERE r.user_id = ? AND c.personal = TRUE AND c.active = TRUE`, userID).Scan(&owner)
	if err != nil {
		return 0, nil // not invited, or no row
	}
	return owner, nil
}

// FriendRewardsSince is how many invite rewards a person was given since a moment (for the monthly limit).
func FriendRewardsSince(ctx context.Context, ex db.Executor, userID int, since time.Time) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM user_earnings WHERE user_id = ? AND kind = 'friend_rented' AND created_at >= ?`, userID, since).Scan(&n)
	return n, err
}
