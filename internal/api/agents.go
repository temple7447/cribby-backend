package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"campus-backend/internal/country"
	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

// Cribby Agents: students who find, check and show homes on their campus. Cribby pays them; they must never
// charge students. Rewards are set in agent_settings and can be changed from the dashboard.

var agentRanks = []map[string]any{
	{"key": "agent", "name": "Cribby Agent", "from_bookings": 0, "booking_boost_percent": 0},
	{"key": "senior", "name": "Senior Agent", "from_bookings": 5, "booking_boost_percent": 25},
	{"key": "lead", "name": "Campus Lead", "from_bookings": 20, "booking_boost_percent": 50},
}

var agentRules = []string{
	"Never charge a student any fee. Breaking this ends your place at once.",
	"Only post homes you have seen in person, with real photos, the right price per person (per month or per year, as the rent is paid) and the right map pin.",
	"Never take a deposit or rent in cash or to your own account. Students pay only through Cribby.",
	"Be on time for viewings and treat students and landlords with respect.",
	"Three proven complaints and you are removed.",
}

func rankBoost(rank string) int {
	switch rank {
	case "lead":
		return 150
	case "senior":
		return 125
	}
	return 100
}

// agentProgramInfo is the programme in one country: its rewards (in its currency) and whether it is open there.
func (s *Server) agentProgramInfo(ctx context.Context, code string) (map[string]any, error) {
	set, err := store.GetAgentSettings(ctx, s.DB.Executor, code)
	if err != nil {
		return nil, err
	}
	c := country.Get(set.Country)
	return map[string]any{"rewards": set, "ranks": agentRanks, "rules": agentRules, "payout": "Paid by bank transfer once a month",
		"country": c, "open": set.Open}, nil
}

// userCountry is a person's country (Nigeria if they can't be found).
func (s *Server) userCountry(ctx context.Context, userID int) string {
	if u, err := store.UserByID(ctx, s.DB.Executor, userID); err == nil && u != nil {
		return country.Normalize(u.Country)
	}
	return country.Default
}

// agentProgram: GET /agents/program — public: what agents earn, the ranks and the rules.
func (s *Server) agentProgram(w http.ResponseWriter, r *http.Request) error {
	info, err := s.agentProgramInfo(r.Context(), r.URL.Query().Get("country"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, info)
	return nil
}

// applyAgent: POST /agents/apply {school, phone, area, why}.
func (s *Server) applyAgent(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	if user.VerificationStatus != "verified" {
		return httpErr(http.StatusForbidden, "Verify your email first, then apply")
	}
	var b struct {
		School string `json:"school"`
		Phone  string `json:"phone"`
		Area   string `json:"area"`
		Why    string `json:"why"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	school, area, why := strings.TrimSpace(b.School), strings.TrimSpace(b.Area), strings.TrimSpace(b.Why)
	phone := normalizePhone(b.Phone)
	switch {
	case school == "" || utf8.RuneCountInString(school) > 150:
		return httpErr(422, "Tell us your school or campus")
	case phone == "":
		return httpErr(422, "Enter a phone number we can call")
	case area == "" || utf8.RuneCountInString(area) > 200:
		return httpErr(422, "Tell us the areas you know well (up to 200 characters)")
	case utf8.RuneCountInString(why) < 20 || utf8.RuneCountInString(why) > 1000:
		return httpErr(422, "Tell us a little about yourself and why you'd be a good agent (20 to 1000 characters)")
	}
	ctx, ex := r.Context(), s.DB.Executor
	if set, err := store.GetAgentSettings(ctx, ex, user.Country); err != nil {
		return err
	} else if !set.Open {
		return httpErr(http.StatusUnprocessableEntity, "Cribby Agents isn't open in "+country.Get(user.Country).Name+" yet. We'll let you know when it is")
	}
	cur, err := store.AgentByUser(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	if cur != nil && cur.Status != "rejected" {
		return httpErr(http.StatusConflict, "You have already applied")
	}
	if err := store.ApplyAgent(ctx, ex, user.ID, school, phone, area, why); err != nil {
		return err
	}
	a, err := store.AgentByUser(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, a)
	return nil
}

// myAgent: GET /agents/me — the signed-in person's application or agent dashboard.
func (s *Server) myAgent(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	info, err := s.agentProgramInfo(ctx, user.Country)
	if err != nil {
		return err
	}
	a, err := store.AgentByUser(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	out := map[string]any{"agent": nil, "program": info, "earnings": []store.AgentEarning{}}
	if a != nil {
		if err := store.AgentStats(ctx, ex, a); err != nil {
			return err
		}
		a.Phone = "" // they know it; keep it out of the page
		out["agent"] = a
		e, err := store.EarningsFor(ctx, ex, user.ID)
		if err != nil {
			return err
		}
		if e != nil {
			out["earnings"] = e
		}
		if a.ReferralCode != "" {
			out["link"] = "https://www.cribby.space/listings?ref=" + a.ReferralCode
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

/* ---------- staff ---------- */

// adminAgents: GET /admin/agents?status=pending
func (s *Server) adminAgents(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	status := r.URL.Query().Get("status")
	ctx, ex := r.Context(), s.DB.Executor
	list, err := store.Agents(ctx, ex, status)
	if err != nil {
		return err
	}
	areas, err := store.AgentAreas(ctx, ex)
	if err != nil {
		return err
	}
	for i := range list {
		if err := store.AgentStats(ctx, ex, &list[i]); err != nil {
			return err
		}
		list[i].Areas = areas[list[i].UserID]
		if list[i].Areas == nil {
			list[i].Areas = []store.AreaRef{}
		}
	}
	if list == nil {
		list = []store.Agent{}
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

var codeSafe = regexp.MustCompile(`[^a-z0-9]+`)

// adminSetAgent: PUT /admin/agents/{user_id} {status: active|suspended|rejected|removed, note}.
func (s *Server) adminSetAgent(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	var b struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	note := strings.TrimSpace(b.Note)
	if !map[string]bool{"active": true, "suspended": true, "rejected": true, "removed": true}[b.Status] {
		return httpErr(422, "status must be active, suspended, rejected or removed")
	}
	if b.Status != "active" && note == "" {
		return httpErr(422, "Add a short reason; the person sees it")
	}
	if utf8.RuneCountInString(note) > 500 {
		return httpErr(422, "Reason is too long (500 characters max)")
	}
	ctx, ex := r.Context(), s.DB.Executor
	a, err := store.AgentByUser(ctx, ex, id)
	if err != nil {
		return err
	}
	if a == nil {
		// Staff can make anyone an agent straight away, without an application.
		if b.Status != "active" {
			return httpErr(404, "No agent application from this person")
		}
		u, err := store.UserByID(ctx, ex, id)
		if err != nil {
			return err
		}
		if u == nil {
			return httpErr(404, "User not found")
		}
		if err := store.ApplyAgent(ctx, ex, id, u.School, "", "", "Added by the Cribby team"); err != nil {
			return err
		}
		if a, err = store.AgentByUser(ctx, ex, id); err != nil {
			return err
		}
	}
	code := ""
	if b.Status == "active" && a.ReferralCode == "" {
		first := strings.Fields(strings.ToLower(a.Name))
		base := "agent"
		if len(first) > 0 {
			if c := codeSafe.ReplaceAllString(first[0], ""); c != "" {
				base = c
			}
		}
		code = fmt.Sprintf("%s%d", base, id)
		if len(code) > 30 {
			code = fmt.Sprintf("agent%d", id)
		}
		if err := store.SaveReferralCode(ctx, ex, code, id, "Cribby Agent", "", true); err != nil {
			return err
		}
	}
	if err := store.SetAgentStatus(ctx, ex, id, b.Status, note, code); err != nil {
		return err
	}
	title, body := "", ""
	switch b.Status {
	case "active":
		title, body = "Welcome, Cribby Agent 🎉", "You're in. Sign in at cribby.space and tap Agent dashboard to see your link, homes, money and rules."
	case "rejected":
		title, body = "About your Cribby Agent application", note
	default:
		title, body = "Your Cribby Agent status changed", note
	}
	s.notify("", id, title, body, "/(tabs)/profile")
	if a.Email != "" {
		_ = s.rawMail().SendOrderUpdate(context.WithoutCancel(ctx), a.Email, title, body, "Cribby Agent programme", "Sign in at https://www.cribby.space/login with your Cribby email and password and you will be taken straight to your agent dashboard")
	}
	a, err = store.AgentByUser(ctx, ex, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, a)
	return nil
}

// adminAgentEarnings: GET /admin/agent-earnings?status=owed|paid
func (s *Server) adminAgentEarnings(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	status := r.URL.Query().Get("status")
	if status != "paid" {
		status = "owed"
	}
	list, err := store.EarningsByStatus(r.Context(), s.DB.Executor, status)
	if err != nil {
		return err
	}
	if list == nil {
		list = []store.AgentEarning{}
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

// adminPayAgent: POST /admin/agents/{user_id}/paid {reference} — marks everything owed to one agent as paid.
func (s *Server) adminPayAgent(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	var b struct {
		Reference string `json:"reference"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	ref := strings.TrimSpace(b.Reference)
	if ref == "" || utf8.RuneCountInString(ref) > 100 {
		return httpErr(422, "Enter the bank transfer reference")
	}
	total, err := store.MarkEarningsPaid(r.Context(), s.DB.Executor, id, ref)
	if err != nil {
		return err
	}
	if total > 0 {
		s.notify("", id, "You've been paid 💸", fmt.Sprintf("Cribby sent you %s. Reference: %s", country.Money(s.userCountry(r.Context(), id), total), ref), "/(tabs)/profile")
	}
	writeJSON(w, http.StatusOK, map[string]int{"paid": total})
	return nil
}

// adminAgentSettings: GET /admin/agent-settings
func (s *Server) adminAgentSettings(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	set, err := store.GetAgentSettings(r.Context(), s.DB.Executor, r.URL.Query().Get("country"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, set)
	return nil
}

// adminSaveAgentSettings: PUT /admin/agent-settings — new reward amounts (they apply to new rewards only).
func (s *Server) adminSaveAgentSettings(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	var b store.AgentSettings
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	code := r.URL.Query().Get("country")
	if code == "" {
		code = b.Country
	}
	if code != "" && !country.Valid(code) {
		return httpErr(422, "Choose a country from the list")
	}
	for _, v := range []int{b.BookingReward, b.HomeBonus, b.LandlordBonus, b.ReferralBonus, b.VisitFee} {
		if v < 0 || v > 100_000_000 {
			return httpErr(422, "Amounts must be between 0 and 100,000,000")
		}
	}
	if err := store.SaveAgentSettings(r.Context(), s.DB.Executor, code, b); err != nil {
		return err
	}
	saved, err := store.GetAgentSettings(r.Context(), s.DB.Executor, code)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, saved)
	return nil
}

/* ---------- rewards ---------- */

// rewardAgentBooking runs after a booking is approved: if a Cribby Agent posted the home, they earn the
// booking reward (more at higher ranks), and the agent who brought them in earns the referral bonus on
// their first one.
func (s *Server) rewardAgentBooking(ctx context.Context, bookingID, ownerID int, title string) {
	ex := s.DB.Executor
	a, err := store.AgentByUser(ctx, ex, ownerID)
	if err != nil || a == nil || a.Status != "active" {
		return
	}
	set, err := store.GetAgentSettings(ctx, ex, a.Country)
	if err != nil || !set.Open {
		return
	}
	amount := set.BookingReward * rankBoost(a.Rank) / 100
	added, err := store.AddEarning(ctx, ex, ownerID, "booking", bookingID, amount, set.Currency, "Booking approved: "+clip(title, 150))
	if err != nil || !added {
		return
	}
	s.notify("", ownerID, fmt.Sprintf("You earned %s 🎉", country.Money(set.Country, amount)), "A student's booking for "+title+" was approved.", "/(tabs)/profile")
	if err := store.AgentStats(ctx, ex, a); err == nil {
		if rank := store.RankFor(a.Bookings); rank != a.Rank && rankBoost(rank) > rankBoost(a.Rank) {
			_ = store.SetAgentRank(ctx, ex, ownerID, rank)
			s.notify("", ownerID, "You've moved up a rank ⭐", "You're now a "+map[string]string{"senior": "Senior Agent", "lead": "Campus Lead"}[rank]+". Your booking reward just went up.", "/(tabs)/profile")
		}
		if a.Bookings == 1 {
			if ref, err := store.ReferrerAgent(ctx, ex, ownerID); err == nil && ref > 0 {
				rset, err := store.GetAgentSettings(ctx, ex, s.userCountry(ctx, ref)) // paid in the referrer's own currency
				if err != nil || !rset.Open {
					return
				}
				if ok, _ := store.AddEarning(ctx, ex, ref, "referral", ownerID, rset.ReferralBonus, rset.Currency, "Agent you brought in got their first booking"); ok {
					s.notify("", ref, fmt.Sprintf("You earned %s", country.Money(rset.Country, rset.ReferralBonus)), "An agent you brought to Cribby got their first booking.", "/(tabs)/profile")
				}
			}
		}
	}
}

// rewardAgentLandlord runs when a landlord's ID check is approved: the agent who brought them in earns the bonus.
func (s *Server) rewardAgentLandlord(ctx context.Context, landlordID int) {
	ex := s.DB.Executor
	ref, err := store.ReferrerAgent(ctx, ex, landlordID)
	if err != nil || ref == 0 {
		return
	}
	set, err := store.GetAgentSettings(ctx, ex, s.userCountry(ctx, ref))
	if err != nil || !set.Open {
		return
	}
	if ok, _ := store.AddEarning(ctx, ex, ref, "landlord", landlordID, set.LandlordBonus, set.Currency, "A landlord you brought in got verified"); ok {
		s.notify("", ref, fmt.Sprintf("You earned %s", country.Money(set.Country, set.LandlordBonus)), "A landlord you brought to Cribby got verified.", "/(tabs)/profile")
	}
}

// SweepAgentHomeBonuses pays the home bonus for agent homes that have stayed live and real for 30 days.
func (s *Server) SweepAgentHomeBonuses(ctx context.Context, now time.Time) {
	ex := s.DB.Executor
	due, err := store.HomesDueBonus(ctx, ex, now)
	if err != nil || len(due) == 0 {
		return
	}
	for _, d := range due {
		set, err := store.GetAgentSettings(ctx, ex, s.userCountry(ctx, d[1]))
		if err != nil || !set.Open {
			continue
		}
		if ok, _ := store.AddEarning(ctx, ex, d[1], "home", d[0], set.HomeBonus, set.Currency, fmt.Sprintf("Home #%d live for 30 days", d[0])); ok {
			s.notify("", d[1], fmt.Sprintf("You earned %s", country.Money(set.Country, set.HomeBonus)), "One of your homes has been live and real for 30 days.", "/(tabs)/profile")
		}
	}
}

// RunAgentRewards checks for home bonuses every 6 hours.
func (s *Server) RunAgentRewards(ctx context.Context) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.SweepAgentHomeBonuses(ctx, time.Now().UTC())
			s.SweepPosterFallbackRewards(ctx, time.Now().UTC())
		}
	}
}

// maxVisitFeesPerDay keeps one agent from claiming a pile of visits in a day.
const maxVisitFeesPerDay = 10

// rewardAgentVisit pays the visit fee when an active agent marks a home Verified in the school area they
// cover, after saving the visit checklist with the landlord's permission. Once per home, up to a daily cap.
func (s *Server) rewardAgentVisit(ctx context.Context, agentID int, l *model.Listing) {
	ex := s.DB.Executor
	a, err := store.AgentByUser(ctx, ex, agentID)
	if err != nil || a == nil || a.Status != "active" {
		return
	}
	if l.OwnerID != nil && *l.OwnerID == agentID {
		return
	}
	set, err := store.GetAgentSettings(ctx, ex, a.Country)
	if err != nil || set.VisitFee <= 0 {
		return
	}
	if covers, err := store.AgentCoversHome(ctx, ex, agentID, l); err != nil || !covers {
		return
	}
	if c, err := store.ChecklistFor(ctx, ex, l.ID); err != nil || c == nil || !c.Permission {
		return
	}
	now := time.Now().UTC()
	if n, err := store.VisitFeesSince(ctx, ex, agentID, now.Add(-24*time.Hour)); err != nil || n >= maxVisitFeesPerDay {
		return
	}
	if ok, _ := store.AddEarning(ctx, ex, agentID, "visit", l.ID, set.VisitFee, set.Currency, fmt.Sprintf("Visited home #%d", l.ID)); ok {
		s.notify("", agentID, fmt.Sprintf("You earned %s", country.Money(set.Country, set.VisitFee)), "Thanks for visiting and verifying a home.", "/(tabs)/profile")
	}
}
