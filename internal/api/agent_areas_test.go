package api_test

import "testing"

func activeAgent(e *env, owner, email string) (string, int) {
	tok, u := e.signup(email)
	aid := id(u)
	e.verifyUser(aid)
	e.expect(201, "POST", "/agents/apply", tok, obj{"school": "UNIBEN", "phone": "0803 123 4567", "area": "Ekosodin", "why": "I know every hostel around campus and help freshers."})
	e.expect(200, "PUT", path("/admin/agents/%d", aid), owner, obj{"status": "active"})
	return tok, aid
}

func TestAgentsCoverSchoolAreasAndVisitHomes(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	mod, _ := e.staffAs("mod@gmail.com", "moderator")
	// Two campuses far apart; a home near the first.
	e.exec(`INSERT INTO schools (name, type, state, town, funding, latitude, longitude, confidence, source, country) VALUES
		('Area One University','university','Edo','Benin','federal',6.5180,3.3910,'high','test','NG'),
		('Faraway College','university','Kano','Kano','federal',12.0,8.5,'high','test','NG')`)
	one := e.count(`SELECT id FROM schools WHERE name = 'Area One University'`)
	far := e.count(`SELECT id FROM schools WHERE name = 'Faraway College'`)

	poster, _ := e.signup("poster@gmail.com")
	lid := id(e.expect(201, "POST", "/listings", poster, apartment("Akoka room")).(obj))
	e.expect(200, "PATCH", path("/admin/listings/%d/review", lid), owner, obj{"decision": "approve"})
	e.exec(`UPDATE listings SET latitude = 6.52, longitude = 3.40 WHERE id = ?`, lid) // about 1 km from the first school

	findArea := func(areaID int) obj {
		for _, c := range list(e.expect(200, "GET", "/admin/agents/coverage", owner, nil)) {
			if int(c.(obj)["area_id"].(float64)) == areaID {
				return c.(obj)
			}
		}
		return nil
	}
	// Nobody covers the area yet: it is flagged as needing an agent.
	if c := findArea(one); c == nil || c["needs_agent"] != true || c["need_visit"].(float64) != 1 {
		t.Fatalf("coverage before: %v", c)
	}

	agent, aid := activeAgent(e, owner, "agent1@gmail.com")
	other, oid := activeAgent(e, owner, "agent2@gmail.com")
	e.expect(403, "PUT", path("/admin/agents/%d/areas", aid), agent, obj{"school_ids": []int{one}})
	e.expect(403, "PUT", path("/admin/agents/%d/areas", aid), mod, obj{"school_ids": []int{one}}) // moderators can't manage agents
	e.expect(422, "PUT", path("/admin/agents/%d/areas", aid), owner, obj{"school_ids": []int{99999}})
	e.expect(200, "PUT", path("/admin/agents/%d/areas", aid), owner, obj{"school_ids": []int{one}})
	e.expect(200, "PUT", path("/admin/agents/%d/areas", oid), owner, obj{"school_ids": []int{far}})

	if c := findArea(one); c["needs_agent"] != false || c["agent_count"].(float64) != 1 {
		t.Fatalf("coverage after: %v", c)
	}
	var seen bool
	for _, a := range list(e.expect(200, "GET", "/admin/agents", owner, nil)) {
		if int(a.(obj)["user_id"].(float64)) == aid && len(list(a.(obj)["areas"])) == 1 {
			seen = true
		}
	}
	if !seen {
		t.Fatal("the agent list should show the areas")
	}

	// The covering agent sees the home to visit; the other area's agent does not.
	v := e.expect(200, "GET", "/agents/me/visits", agent, nil).(obj)
	if len(list(v["homes"])) != 1 || len(list(v["areas"])) != 1 {
		t.Fatalf("visits: %v", v)
	}
	if len(list(e.expect(200, "GET", "/agents/me/visits", other, nil).(obj)["homes"])) != 0 {
		t.Fatal("an agent must only see homes in their own areas")
	}
	student, _ := e.signup("student@gmail.com")
	e.expect(403, "GET", "/agents/me/visits", student, nil)

	// Only the area's agent can fill in the visit checklist and mark it Verified.
	check := obj{"condition": "good", "water": "tap", "power": "always"}
	e.expect(403, "PUT", path("/listings/%d/checklist", lid), other, check)
	e.expect(403, "PATCH", path("/listings/%d/verified", lid), other, obj{"verified": true})
	e.expect(200, "PUT", path("/listings/%d/checklist", lid), agent, check)
	out := e.expect(200, "PATCH", path("/listings/%d/verified", lid), agent, obj{"verified": true}).(obj)
	if out["verified"] != true {
		t.Fatalf("verified: %v", out)
	}
	if len(list(e.expect(200, "GET", "/agents/me/visits", agent, nil).(obj)["homes"])) != 0 {
		t.Fatal("a verified home leaves the to-visit list")
	}
}

func TestAreaAgentEarnsAVisitFeeOncePerVerifiedHome(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	e.exec(`INSERT INTO schools (name, type, state, town, funding, latitude, longitude, confidence, source, country) VALUES
		('Fee University','university','Edo','Benin','federal',6.5180,3.3910,'high','test','NG')`)
	school := e.count(`SELECT id FROM schools WHERE name = 'Fee University'`)
	agent, aid := activeAgent(e, owner, "agent@gmail.com")
	e.expect(200, "PUT", path("/admin/agents/%d/areas", aid), owner, obj{"school_ids": []int{school}})
	poster, _ := e.signup("poster@gmail.com")
	home := func(title string) int {
		lid := id(e.expect(201, "POST", "/listings", poster, apartment(title)).(obj))
		e.exec(`UPDATE listings SET latitude = 6.52, longitude = 3.40 WHERE id = ?`, lid)
		e.expect(200, "PATCH", path("/admin/listings/%d/review", lid), owner, obj{"decision": "approve"})
		return lid
	}
	fee := func() (n, amount int) {
		return e.count(`SELECT COUNT(*) FROM agent_earnings WHERE agent_id = ? AND kind = 'visit'`, aid),
			e.count(`SELECT COALESCE(SUM(amount), 0) FROM agent_earnings WHERE agent_id = ? AND kind = 'visit'`, aid)
	}
	check := obj{"condition": "good", "water": "tap", "power": "always", "permission": true}

	// Verifying without a saved checklist (and the landlord's permission) earns nothing.
	bare := home("Bare room")
	e.expect(200, "PATCH", path("/listings/%d/verified", bare), agent, obj{"verified": true})
	if n, _ := fee(); n != 0 {
		t.Fatalf("no checklist, no fee: got %d", n)
	}

	visited := home("Visited room")
	e.expect(200, "PUT", path("/listings/%d/checklist", visited), agent, check)
	e.expect(200, "PATCH", path("/listings/%d/verified", visited), agent, obj{"verified": true})
	if n, amount := fee(); n != 1 || amount != 500 {
		t.Fatalf("one visit should earn the default fee once: %d rows, %d", n, amount)
	}
	// Un-verify and verify again: still one fee for the home.
	e.expect(200, "PATCH", path("/listings/%d/verified", visited), agent, obj{"verified": false})
	e.expect(200, "PATCH", path("/listings/%d/verified", visited), agent, obj{"verified": true})
	if n, _ := fee(); n != 1 {
		t.Fatalf("a home pays its visit fee once, got %d", n)
	}

	// The amount is editable, and staff verifying a home earns no agent fee.
	e.expect(200, "PUT", "/admin/agent-settings", owner, obj{"booking_reward": 4000, "home_bonus": 750, "landlord_bonus": 2000, "referral_bonus": 2000, "visit_fee": 800})
	second := home("Second room")
	e.expect(200, "PUT", path("/listings/%d/checklist", second), agent, check)
	e.expect(200, "PATCH", path("/listings/%d/verified", second), agent, obj{"verified": true})
	if n, amount := fee(); n != 2 || amount != 1300 {
		t.Fatalf("the new fee applies to new visits: %d rows, %d", n, amount)
	}
	staffHome := home("Staff room")
	e.expect(200, "PATCH", path("/listings/%d/verified", staffHome), owner, obj{"verified": true})
	if n, _ := fee(); n != 2 {
		t.Fatalf("staff verifying pays no agent fee, got %d", n)
	}
}
