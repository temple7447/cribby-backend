package store

import (
	"context"
	"time"

	"campus-backend/internal/db"
)

// MarketingTotals is the whole funnel in one place: who joined, what there is to find, and what people did.
type MarketingTotals struct {
	Users           int `json:"users"`
	Users7d         int `json:"users_7d"`
	UsersPrev7d     int `json:"users_prev_7d"`
	Users30d        int `json:"users_30d"`
	VerifiedUsers   int `json:"verified_users"`
	Active7d        int `json:"active_7d"` // signed in during the last 7 days
	Referred30d     int `json:"referred_30d"`
	LiveHomes       int `json:"live_homes"`
	VerifiedHomes   int `json:"verified_homes"`
	PendingHomes    int `json:"pending_homes"`
	NewHomes30d     int `json:"new_homes_30d"`
	Landlords       int `json:"landlords"` // accounts with at least one live home
	RoommatePosts   int `json:"roommate_posts"`
	RoommateChats   int `json:"roommate_chats_30d"`
	Teams           int `json:"teams"`
	Requests30d     int `json:"requests_30d"`
	Rentals30d      int `json:"rentals_30d"`
	MarketItems     int `json:"market_items"`
	Stories         int `json:"stories"`
	ScamAlerts      int `json:"scam_alerts"`
	Searches30d     int `json:"searches_30d"`
	LiveCampusPages int `json:"live_campus_pages"`
}

func MarketingSummary(ctx context.Context, ex db.Executor, now time.Time) (MarketingTotals, error) {
	var t MarketingTotals
	d7 := db.Time{Time: now.Add(-7 * 24 * time.Hour)}
	d14 := db.Time{Time: now.Add(-14 * 24 * time.Hour)}
	d30 := db.Time{Time: now.Add(-30 * 24 * time.Hour)}
	err := ex.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM users WHERE NOT is_admin),
		(SELECT COUNT(*) FROM users WHERE NOT is_admin AND created_at >= ?),
		(SELECT COUNT(*) FROM users WHERE NOT is_admin AND created_at >= ? AND created_at < ?),
		(SELECT COUNT(*) FROM users WHERE NOT is_admin AND created_at >= ?),
		(SELECT COUNT(*) FROM users WHERE NOT is_admin AND verification_status = 'verified'),
		(SELECT COUNT(*) FROM users WHERE NOT is_admin AND last_login_at >= ?),
		(SELECT COUNT(*) FROM referrals WHERE created_at >= ?),
		(SELECT COUNT(*) FROM listings WHERE status = 'approved'),
		(SELECT COUNT(*) FROM listings WHERE status = 'approved' AND verified),
		(SELECT COUNT(*) FROM listings WHERE status = 'pending'),
		(SELECT COUNT(*) FROM listings WHERE status = 'approved' AND created_at >= ?),
		(SELECT COUNT(DISTINCT owner_id) FROM listings WHERE status = 'approved' AND owner_id IS NOT NULL),
		(SELECT COUNT(*) FROM roommate_profiles WHERE visibility = 'live'),
		(SELECT COUNT(*) FROM conversations c WHERE c.kind = 'roommate' AND c.created_at >= ?
			AND EXISTS (SELECT 1 FROM messages m WHERE m.conversation_id = c.id)),
		(SELECT COUNT(DISTINCT team_id) FROM rent_team_members WHERE joined),
		(SELECT COUNT(*) FROM bookings WHERE created_at >= ?),
		(SELECT COUNT(*) FROM bookings WHERE status = 'approved' AND created_at >= ?),
		(SELECT COUNT(*) FROM market_items WHERE status = 'active'),
		(SELECT COUNT(*) FROM success_stories WHERE status = 'approved'),
		(SELECT COUNT(*) FROM scam_alerts WHERE status = 'approved'),
		(SELECT COUNT(*) FROM search_events WHERE created_at >= ?),
		(SELECT COUNT(*) FROM campuses WHERE active)`,
		d7, d14, d7, d30, d7, d30, d30, d30, d30, d30, d30).Scan(
		&t.Users, &t.Users7d, &t.UsersPrev7d, &t.Users30d, &t.VerifiedUsers, &t.Active7d, &t.Referred30d,
		&t.LiveHomes, &t.VerifiedHomes, &t.PendingHomes, &t.NewHomes30d, &t.Landlords,
		&t.RoommatePosts, &t.RoommateChats, &t.Teams, &t.Requests30d, &t.Rentals30d,
		&t.MarketItems, &t.Stories, &t.ScamAlerts, &t.Searches30d, &t.LiveCampusPages)
	return t, err
}
