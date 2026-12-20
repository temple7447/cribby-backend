package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"campus-backend/internal/country"
	"campus-backend/internal/db"
	"campus-backend/internal/model"
)

// Agent is a Cribby Agent application or membership.
type Agent struct {
	UserID       int       `json:"user_id"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Status       string    `json:"status"` // pending, active, suspended, rejected, removed
	School       string    `json:"school"`
	Phone        string    `json:"phone"`
	Area         string    `json:"area"`
	Why          string    `json:"why"`
	ReferralCode string    `json:"referral_code"`
	Rank         string    `json:"rank"`
	Country      string    `json:"country"` // the agent's country (rewards are paid in its currency)
	StaffNote    string    `json:"staff_note"`
	CreatedAt    db.Time   `json:"created_at"`
	DecidedAt    *db.Time  `json:"decided_at"`
	Areas        []AreaRef `json:"areas"` // the schools this agent covers (filled in by the admin list)
	// Filled in by AgentStats.
	Homes     int `json:"homes"`
	LiveHomes int `json:"live_homes"`
	Bookings  int `json:"bookings"`
	Owed      int `json:"owed"`
	Paid      int `json:"paid"`
}

const agentCols = `a.user_id, COALESCE(u.name, ''), COALESCE(u.email, ''), a.status, a.school, a.phone, a.area, a.why,
	a.referral_code, a.agent_rank, a.staff_note, a.created_at, a.decided_at, COALESCE(u.country, 'NG')`

func scanAgent(s rowScanner) (Agent, error) {
	var a Agent
	err := s.Scan(&a.UserID, &a.Name, &a.Email, &a.Status, &a.School, &a.Phone, &a.Area, &a.Why,
		&a.ReferralCode, &a.Rank, &a.StaffNote, &a.CreatedAt, &a.DecidedAt, &a.Country)
	return a, err
}

const agentFrom = ` FROM agents a LEFT JOIN users u ON u.id = a.user_id`

func AgentByUser(ctx context.Context, ex db.Executor, userID int) (*Agent, error) {
	return queryOne(ctx, ex, scanAgent, `SELECT `+agentCols+agentFrom+` WHERE a.user_id = ?`, userID)
}

// Agents lists applications or members by status ("" for all), newest first.
func Agents(ctx context.Context, ex db.Executor, status string) ([]Agent, error) {
	if status == "" {
		return queryList(ctx, ex, scanAgent, `SELECT `+agentCols+agentFrom+` ORDER BY a.created_at DESC LIMIT 500`)
	}
	return queryList(ctx, ex, scanAgent, `SELECT `+agentCols+agentFrom+` WHERE a.status = ? ORDER BY a.created_at DESC LIMIT 500`, status)
}

// ApplyAgent saves a new application, or a fresh one after a rejection.
func ApplyAgent(ctx context.Context, ex db.Executor, userID int, school, phone, area, why string) error {
	if _, err := ex.Exec(ctx, `DELETE FROM agents WHERE user_id = ? AND status = 'rejected'`, userID); err != nil {
		return err
	}
	_, err := ex.Exec(ctx, `INSERT INTO agents (user_id, status, school, phone, area, why, created_at) VALUES (?,?,?,?,?,?,?)`,
		userID, "pending", school, phone, area, why, db.Now())
	return err
}

func SetAgentStatus(ctx context.Context, ex db.Executor, userID int, status, note, code string) error {
	_, err := ex.Exec(ctx, `UPDATE agents SET status = ?, staff_note = ?, decided_at = ?,
		referral_code = CASE WHEN referral_code = '' THEN ? ELSE referral_code END WHERE user_id = ?`,
		status, note, db.Now(), code, userID)
	return err
}

// AgentStats fills in homes, bookings and money for each agent.
func AgentStats(ctx context.Context, ex db.Executor, a *Agent) error {
	return ex.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM listings WHERE owner_id = ?),
		(SELECT COUNT(*) FROM listings WHERE owner_id = ? AND status = 'approved'),
		(SELECT COUNT(*) FROM bookings b JOIN listings l ON l.id = b.listing_id WHERE l.owner_id = ? AND b.status = 'approved'),
		(SELECT COALESCE(SUM(amount), 0) FROM agent_earnings WHERE agent_id = ? AND status = 'owed'),
		(SELECT COALESCE(SUM(amount), 0) FROM agent_earnings WHERE agent_id = ? AND status = 'paid')`,
		a.UserID, a.UserID, a.UserID, a.UserID, a.UserID).Scan(&a.Homes, &a.LiveHomes, &a.Bookings, &a.Owed, &a.Paid)
}

// RankFor is the rank an agent has earned from approved bookings on their homes.
func RankFor(bookings int) string {
	switch {
	case bookings >= 20:
		return "lead"
	case bookings >= 5:
		return "senior"
	}
	return "agent"
}

func SetAgentRank(ctx context.Context, ex db.Executor, userID int, rank string) error {
	_, err := ex.Exec(ctx, `UPDATE agents SET agent_rank = ? WHERE user_id = ?`, rank, userID)
	return err
}

// ActiveAgentRanks maps each of these users who is an active agent to their rank.
func ActiveAgentRanks(ctx context.Context, ex db.Executor, userIDs []int) (map[int]string, error) {
	out := map[int]string{}
	if len(userIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(userIDs))
	for _, id := range userIDs {
		args = append(args, id)
	}
	rows, err := ex.Query(ctx, `SELECT user_id, agent_rank FROM agents WHERE status = 'active' AND user_id IN (`+placeholders(len(args))+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var rank string
		if err := rows.Scan(&id, &rank); err != nil {
			return nil, err
		}
		out[id] = rank
	}
	return out, rows.Err()
}

// StampAgents marks listings posted by an active Cribby Agent with that agent's rank.
func StampAgents(ctx context.Context, ex db.Executor, listings []*model.Listing) error {
	var ids []int
	for _, l := range listings {
		if l.OwnerID != nil {
			ids = append(ids, *l.OwnerID)
		}
	}
	ranks, err := ActiveAgentRanks(ctx, ex, ids)
	if err != nil {
		return err
	}
	for _, l := range listings {
		l.AgentRank = ""
		if l.OwnerID != nil {
			l.AgentRank = ranks[*l.OwnerID]
		}
	}
	return nil
}

// ReferrerAgent is the active agent whose referral code brought userID in, or 0.
func ReferrerAgent(ctx context.Context, ex db.Executor, userID int) (int, error) {
	var id int
	err := ex.QueryRow(ctx, `SELECT a.user_id FROM referrals r JOIN referral_codes c ON c.code = r.code
		JOIN agents a ON a.user_id = c.owner_id WHERE r.user_id = ? AND a.status = 'active' AND a.user_id <> ?`, userID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

/* ---------- money ---------- */

// AgentSettings are the reward amounts for one country, in its currency, editable from the dashboard.
// Nigeria has defaults; any other country is closed to agents until its amounts are set.
type AgentSettings struct {
	Country       string `json:"country"`
	Currency      string `json:"currency"`
	Open          bool   `json:"open"` // agents can apply in this country
	BookingReward int    `json:"booking_reward"`
	HomeBonus     int    `json:"home_bonus"`
	LandlordBonus int    `json:"landlord_bonus"`
	ReferralBonus int    `json:"referral_bonus"`
	VisitFee      int    `json:"visit_fee"` // per home an area agent visits and marks Verified
}

var DefaultAgentSettings = AgentSettings{BookingReward: 4000, HomeBonus: 750, LandlordBonus: 2000, ReferralBonus: 2000, VisitFee: 500}

// settingKey is how a reward is stored: Nigeria keeps the original plain names, others are "GH:booking_reward".
func settingKey(code, name string) string {
	if code == country.Default {
		return name
	}
	return code + ":" + name
}

func GetAgentSettings(ctx context.Context, ex db.Executor, code string) (AgentSettings, error) {
	code = country.Normalize(code)
	s := AgentSettings{}
	if code == country.Default {
		s = DefaultAgentSettings
	}
	s.Country, s.Currency = code, country.Get(code).Currency
	prefix := ""
	if code != country.Default {
		prefix = code + ":"
	}
	rows, err := ex.Query(ctx, `SELECT name, amount FROM agent_settings`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var amount int
		if err := rows.Scan(&name, &amount); err != nil {
			return s, err
		}
		if prefix != "" {
			if !strings.HasPrefix(name, prefix) {
				continue
			}
			name = strings.TrimPrefix(name, prefix)
		} else if strings.Contains(name, ":") {
			continue
		}
		switch name {
		case "booking_reward":
			s.BookingReward = amount
		case "home_bonus":
			s.HomeBonus = amount
		case "landlord_bonus":
			s.LandlordBonus = amount
		case "referral_bonus":
			s.ReferralBonus = amount
		case "visit_fee":
			s.VisitFee = amount
		}
	}
	s.Open = s.BookingReward > 0
	return s, rows.Err()
}

func SaveAgentSettings(ctx context.Context, ex db.Executor, code string, s AgentSettings) error {
	code = country.Normalize(code)
	for n, v := range map[string]int{"booking_reward": s.BookingReward, "home_bonus": s.HomeBonus, "landlord_bonus": s.LandlordBonus, "referral_bonus": s.ReferralBonus, "visit_fee": s.VisitFee} {
		name := settingKey(code, n)
		if _, err := ex.Exec(ctx, `DELETE FROM agent_settings WHERE name = ?`, name); err != nil {
			return err
		}
		if _, err := ex.Exec(ctx, `INSERT INTO agent_settings (name, amount) VALUES (?, ?)`, name, v); err != nil {
			return err
		}
	}
	return nil
}

// AgentEarning is money Cribby owes (or has paid) an agent for one thing they did.
type AgentEarning struct {
	ID        int      `json:"id"`
	AgentID   int      `json:"agent_id"`
	AgentName string   `json:"agent_name"`
	Kind      string   `json:"kind"` // booking, home, landlord, referral, visit
	RefID     int      `json:"ref_id"`
	Amount    int      `json:"amount"`
	Currency  string   `json:"currency"` // ISO 4217
	Note      string   `json:"note"`
	Status    string   `json:"status"` // owed, paid
	Reference string   `json:"reference"`
	CreatedAt db.Time  `json:"created_at"`
	PaidAt    *db.Time `json:"paid_at"`
}

// AddEarning records one reward; a second one for the same thing is ignored. Reports whether it was new.
func AddEarning(ctx context.Context, ex db.Executor, agentID int, kind string, refID, amount int, currency, note string) (bool, error) {
	var n int
	if err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM agent_earnings WHERE kind = ? AND ref_id = ?`, kind, refID).Scan(&n); err != nil || n > 0 {
		return false, err
	}
	_, err := ex.Exec(ctx, `INSERT INTO agent_earnings (agent_id, kind, ref_id, amount, note, status, created_at, currency) VALUES (?,?,?,?,?,?,?,?)`,
		agentID, kind, refID, amount, note, "owed", db.Now(), currency)
	if db.IsUniqueViolation(err) {
		return false, nil
	}
	return err == nil, err
}

const earningCols = `e.id, e.agent_id, COALESCE(u.name, ''), e.kind, e.ref_id, e.amount, e.note, e.status, e.reference, e.created_at, e.paid_at, e.currency`

func scanEarning(s rowScanner) (AgentEarning, error) {
	var e AgentEarning
	err := s.Scan(&e.ID, &e.AgentID, &e.AgentName, &e.Kind, &e.RefID, &e.Amount, &e.Note, &e.Status, &e.Reference, &e.CreatedAt, &e.PaidAt, &e.Currency)
	return e, err
}

func EarningsFor(ctx context.Context, ex db.Executor, agentID int) ([]AgentEarning, error) {
	return queryList(ctx, ex, scanEarning, `SELECT `+earningCols+` FROM agent_earnings e LEFT JOIN users u ON u.id = e.agent_id
		WHERE e.agent_id = ? ORDER BY e.created_at DESC, e.id DESC LIMIT 100`, agentID)
}

func EarningsByStatus(ctx context.Context, ex db.Executor, status string) ([]AgentEarning, error) {
	return queryList(ctx, ex, scanEarning, `SELECT `+earningCols+` FROM agent_earnings e LEFT JOIN users u ON u.id = e.agent_id
		WHERE e.status = ? ORDER BY e.agent_id, e.created_at LIMIT 1000`, status)
}

// MarkEarningsPaid marks every owed earning of one agent as paid with a bank reference. Returns the total.
func MarkEarningsPaid(ctx context.Context, ex db.Executor, agentID int, reference string) (int, error) {
	var total int
	if err := ex.QueryRow(ctx, `SELECT COALESCE(SUM(amount), 0) FROM agent_earnings WHERE agent_id = ? AND status = 'owed'`, agentID).Scan(&total); err != nil {
		return 0, err
	}
	_, err := ex.Exec(ctx, `UPDATE agent_earnings SET status = 'paid', reference = ?, paid_at = ? WHERE agent_id = ? AND status = 'owed'`,
		reference, db.Now(), agentID)
	return total, err
}

// HomesDueBonus are approved homes by active agents, posted at least 30 days ago, with no home bonus yet.
func HomesDueBonus(ctx context.Context, ex db.Executor, now time.Time) ([][2]int, error) {
	rows, err := ex.Query(ctx, `SELECT l.id, l.owner_id FROM listings l JOIN agents a ON a.user_id = l.owner_id
		WHERE a.status = 'active' AND l.status = 'approved' AND l.created_at <= ?
		AND NOT EXISTS (SELECT 1 FROM agent_earnings e WHERE e.kind = 'home' AND e.ref_id = l.id) LIMIT 500`,
		db.Time{Time: now.AddDate(0, 0, -30)})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]int
	for rows.Next() {
		var l, o int
		if err := rows.Scan(&l, &o); err != nil {
			return nil, err
		}
		out = append(out, [2]int{l, o})
	}
	return out, rows.Err()
}

// VisitFeesSince counts the visit fees an agent has earned since the given time (the daily cap).
func VisitFeesSince(ctx context.Context, ex db.Executor, agentID int, since time.Time) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM agent_earnings WHERE agent_id = ? AND kind = 'visit' AND created_at >= ?`,
		agentID, db.Time{Time: since}).Scan(&n)
	return n, err
}
