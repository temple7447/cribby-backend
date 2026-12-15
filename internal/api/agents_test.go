package api_test

import (
	"fmt"
	"testing"
)

func TestCribbyAgentsFromApplicationToPayout(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	mod, _ := e.staffAs("mod@gmail.com", "moderator")

	prog := e.expect(200, "GET", "/agents/program", "", nil).(obj)
	if prog["rewards"].(obj)["booking_reward"].(float64) != 4000 {
		t.Fatalf("program: %v", prog)
	}

	agentTok, au := e.signup("ada@gmail.com")
	aid := id(au)
	apply := obj{"school": "UNILAG", "phone": "0803 123 4567", "area": "Akoka, Yaba", "why": "I know every hostel around Akoka and I help freshers."}
	e.expect(403, "POST", "/agents/apply", agentTok, apply) // email not verified yet
	e.verifyUser(aid)
	e.expect(422, "POST", "/agents/apply", agentTok, obj{"school": "UNILAG", "phone": "abc", "area": "x", "why": "short"})
	e.expect(201, "POST", "/agents/apply", agentTok, apply)
	e.expect(403, "GET", "/agents/me/dashboard", agentTok, nil) // not approved yet
	e.expect(409, "POST", "/agents/apply", agentTok, apply)

	if c := e.expect(200, "GET", "/admin/counts", owner, nil).(obj); c["/agents"].(float64) != 1 {
		t.Fatalf("badge: %v", c)
	}
	e.expect(403, "PUT", path("/admin/agents/%d", aid), mod, obj{"status": "active"})
	e.expect(422, "PUT", path("/admin/agents/%d", aid), owner, obj{"status": "suspended"})
	a := e.expect(200, "PUT", path("/admin/agents/%d", aid), owner, obj{"status": "active"}).(obj)
	if a["referral_code"] != fmt.Sprintf("agent%d", aid) && a["referral_code"] == "" {
		t.Fatalf("code: %v", a)
	}

	// The agent posts a home; once approved it shows the agent badge.
	lid := id(e.expect(201, "POST", "/listings", agentTok, apartment("Akoka room")).(obj))
	e.expect(200, "PATCH", path("/admin/listings/%d/review", lid), owner, obj{"decision": "approve"})
	if l := e.expect(200, "GET", path("/listings/%d", lid), "", nil).(obj); l["agent_rank"] != "agent" {
		t.Fatalf("badge missing: %v", l["agent_rank"])
	}

	// A student books, the booking is approved: the agent earns ₦4,000, once.
	student, su := e.signup("stu@gmail.com")
	e.verifyUser(id(su))
	bid := id(e.expect(201, "POST", "/bookings", student, obj{"listing_id": lid, "move_in_date": "2027-01-10"}).(obj))
	e.expect(200, "PATCH", path("/bookings/%d", bid), owner, obj{"status": "approved"})
	me := e.expect(200, "GET", "/agents/me", agentTok, nil).(obj)
	ag := me["agent"].(obj)
	if ag["owed"].(float64) != 4000 || ag["bookings"].(float64) != 1 || me["link"] == nil {
		t.Fatalf("agent page: %v", me)
	}

	// Their dashboard: homes, bookings (student first name only), leaderboard with them on top.
	dash := e.expect(200, "GET", "/agents/me/dashboard", agentTok, nil).(obj)
	homes, books, board := dash["homes"].([]any), dash["bookings"].([]any), dash["leaderboard"].([]any)
	if len(homes) != 1 || homes[0].(obj)["bookings"].(float64) != 1 || len(books) != 1 || dash["month_earned"].(float64) != 4000 {
		t.Fatalf("dashboard: %v", dash)
	}
	if b := books[0].(obj); b["student"] == "" || b["move_in"] != "2027-01-10" {
		t.Fatalf("booking row: %v", b)
	}
	if len(board) != 1 || board[0].(obj)["you"] != true || board[0].(obj)["bookings"].(float64) != 1 {
		t.Fatalf("leaderboard: %v", board)
	}
	if dash["next_rank"] != "senior" || dash["bookings_to_next_rank"].(float64) != 4 || dash["agent"].(obj)["phone"] != "" {
		t.Fatalf("rank or privacy: %v", dash["agent"])
	}
	e.expect(403, "GET", "/agents/me/dashboard", student, nil)

	// Finance pays everything owed with a bank reference.
	owed := e.expect(200, "GET", "/admin/agent-earnings?status=owed", owner, nil).([]any)
	if len(owed) != 1 {
		t.Fatalf("owed: %v", owed)
	}
	e.expect(422, "POST", path("/admin/agents/%d/paid", aid), owner, obj{"reference": ""})
	if p := e.expect(200, "POST", path("/admin/agents/%d/paid", aid), owner, obj{"reference": "GTB-123"}).(obj); p["paid"].(float64) != 4000 {
		t.Fatalf("paid: %v", p)
	}
	ag = e.expect(200, "GET", "/agents/me", agentTok, nil).(obj)["agent"].(obj)
	if ag["owed"].(float64) != 0 || ag["paid"].(float64) != 4000 {
		t.Fatalf("after pay: %v", ag)
	}

	// Settings change the amounts; suspension removes the badge.
	e.expect(200, "PUT", "/admin/agent-settings", owner, obj{"booking_reward": 5000, "home_bonus": 500, "landlord_bonus": 1500, "referral_bonus": 1000})
	if s := e.expect(200, "GET", "/agents/program", "", nil).(obj)["rewards"].(obj); s["booking_reward"].(float64) != 5000 {
		t.Fatalf("settings: %v", s)
	}
	e.expect(200, "PUT", path("/admin/agents/%d", aid), owner, obj{"status": "suspended", "note": "Complaint under review"})
	if l := e.expect(200, "GET", path("/listings/%d", lid), "", nil).(obj); l["agent_rank"] != nil {
		t.Fatalf("suspended agent still badged: %v", l["agent_rank"])
	}
}

func TestStaffCanMakeAnyUserAnAgent(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	tok, u := e.signup("chidi@gmail.com")
	uid := id(u)
	e.expect(404, "PUT", path("/admin/agents/%d", uid), owner, obj{"status": "suspended", "note": "x"})
	a := e.expect(200, "PUT", path("/admin/agents/%d", uid), owner, obj{"status": "active"}).(obj)
	if a["status"] != "active" || a["referral_code"] == "" {
		t.Fatalf("agent: %v", a)
	}
	e.expect(200, "GET", "/agents/me/dashboard", tok, nil)
}
