package store

import (
	"context"
	"strings"
	"time"

	"campus-backend/internal/db"
)

// What an agent sees on their own dashboard. Other people's details are kept short (first name only).

type AgentHome struct {
	ID         int     `json:"id"`
	Title      string  `json:"title"`
	Status     string  `json:"status"` // pending, approved, rejected
	ReviewNote string  `json:"review_note"`
	PricePer   int     `json:"price_per"`
	RentPeriod string  `json:"rent_period"`
	Country    string  `json:"country"`
	Hidden     bool    `json:"hidden"`
	Bookings   int     `json:"bookings"` // approved bookings
	Requests   int     `json:"requests"` // every booking request
	Saves      int     `json:"saves"`
	CreatedAt  db.Time `json:"created_at"`
}

func AgentHomes(ctx context.Context, ex db.Executor, agentID int) ([]AgentHome, error) {
	return queryList(ctx, ex, func(s rowScanner) (AgentHome, error) {
		var h AgentHome
		err := s.Scan(&h.ID, &h.Title, &h.Status, &h.ReviewNote, &h.PricePer, &h.RentPeriod, &h.Country, &h.Hidden, &h.Bookings, &h.Requests, &h.Saves, &h.CreatedAt)
		return h, err
	}, `SELECT l.id, l.title, l.status, COALESCE(l.review_note, ''), l.price_per, l.rent_period, l.country, l.is_hidden,
		(SELECT COUNT(*) FROM bookings b WHERE b.listing_id = l.id AND b.status = 'approved'),
		(SELECT COUNT(*) FROM bookings b WHERE b.listing_id = l.id),
		(SELECT COUNT(*) FROM favorites f WHERE f.listing_id = l.id),
		l.created_at
		FROM listings l WHERE l.owner_id = ? ORDER BY l.created_at DESC LIMIT 200`, agentID)
}

type AgentBooking struct {
	ID        int     `json:"id"`
	HomeID    int     `json:"home_id"`
	HomeTitle string  `json:"home_title"`
	Student   string  `json:"student"` // first name only
	Status    string  `json:"status"`
	MoveIn    string  `json:"move_in"`
	CreatedAt db.Time `json:"created_at"`
}

func agentFirstName(n string) string {
	f := strings.Fields(n)
	if len(f) == 0 {
		return "A student"
	}
	return f[0]
}

func AgentBookings(ctx context.Context, ex db.Executor, agentID int) ([]AgentBooking, error) {
	return queryList(ctx, ex, func(s rowScanner) (AgentBooking, error) {
		var b AgentBooking
		var name string
		var move any
		err := s.Scan(&b.ID, &b.HomeID, &b.HomeTitle, &name, &b.Status, &move, &b.CreatedAt)
		b.Student = agentFirstName(name)
		switch v := move.(type) {
		case time.Time:
			b.MoveIn = v.Format("2006-01-02")
		case string:
			b.MoveIn = v
		case []byte:
			b.MoveIn = string(v)
		}
		if len(b.MoveIn) > 10 {
			b.MoveIn = b.MoveIn[:10]
		}
		return b, err
	}, `SELECT b.id, l.id, l.title, COALESCE(u.name, ''), b.status, b.move_in_date, b.created_at
		FROM bookings b JOIN listings l ON l.id = b.listing_id LEFT JOIN users u ON u.id = b.user_id
		WHERE l.owner_id = ? ORDER BY b.created_at DESC LIMIT 100`, agentID)
}

type AgentReferral struct {
	Name      string  `json:"name"` // first name only
	Kind      string  `json:"kind"` // agent, landlord, student
	Status    string  `json:"status"`
	CreatedAt db.Time `json:"created_at"`
}

// AgentReferrals lists people who joined with the agent's code and how far they have got.
func AgentReferrals(ctx context.Context, ex db.Executor, agentID int) ([]AgentReferral, error) {
	return queryList(ctx, ex, func(s rowScanner) (AgentReferral, error) {
		var r AgentReferral
		var name, agentStatus, landlordStatus string
		err := s.Scan(&name, &agentStatus, &landlordStatus, &r.CreatedAt)
		r.Name = agentFirstName(name)
		switch {
		case agentStatus != "":
			r.Kind, r.Status = "agent", agentStatus
		case landlordStatus != "":
			r.Kind, r.Status = "landlord", landlordStatus
		default:
			r.Kind, r.Status = "student", "joined"
		}
		return r, err
	}, `SELECT COALESCE(u.name, ''), COALESCE(a.status, ''), COALESCE(v.status, ''), r.created_at
		FROM referrals r JOIN referral_codes c ON c.code = r.code
		LEFT JOIN users u ON u.id = r.user_id
		LEFT JOIN agents a ON a.user_id = r.user_id
		LEFT JOIN landlord_verifications v ON v.user_id = r.user_id
		WHERE c.owner_id = ? ORDER BY r.created_at DESC LIMIT 200`, agentID)
}

type LeaderRow struct {
	Place    int    `json:"place"`
	Name     string `json:"name"` // first name + initial
	School   string `json:"school"`
	Rank     string `json:"rank"`
	Bookings int    `json:"bookings"`
	Homes    int    `json:"homes"`
	You      bool   `json:"you"`
}

// AgentLeaderboard ranks active agents in a country by approved bookings on their homes since `since`.
func AgentLeaderboard(ctx context.Context, ex db.Executor, countryCode string, since time.Time, me int) ([]LeaderRow, error) {
	rows, err := queryList(ctx, ex, func(s rowScanner) (LeaderRow, error) {
		var r LeaderRow
		var id int
		var name string
		err := s.Scan(&id, &name, &r.School, &r.Rank, &r.Bookings, &r.Homes)
		f := strings.Fields(name)
		switch {
		case len(f) >= 2:
			r.Name = f[0] + " " + string([]rune(f[len(f)-1])[:1]) + "."
		case len(f) == 1:
			r.Name = f[0]
		default:
			r.Name = "Agent"
		}
		r.You = id == me
		return r, err
	}, `SELECT a.user_id, COALESCE(u.name, ''), a.school, a.agent_rank,
		(SELECT COUNT(*) FROM bookings b JOIN listings l ON l.id = b.listing_id
			WHERE l.owner_id = a.user_id AND b.status = 'approved' AND b.created_at >= ?) AS bk,
		(SELECT COUNT(*) FROM listings l WHERE l.owner_id = a.user_id AND l.status = 'approved' AND l.created_at >= ?) AS hm
		FROM agents a LEFT JOIN users u ON u.id = a.user_id
		WHERE a.status = 'active' AND COALESCE(u.country, 'NG') = ?
		ORDER BY bk DESC, hm DESC, a.created_at ASC LIMIT 500`, db.Time{Time: since}, db.Time{Time: since}, countryCode)
	if err != nil {
		return nil, err
	}
	out := []LeaderRow{}
	for i := range rows {
		rows[i].Place = i + 1
		if i < 10 || rows[i].You {
			out = append(out, rows[i])
		}
	}
	return out, nil
}
