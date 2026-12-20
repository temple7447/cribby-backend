package api_test

import "testing"

func TestPosterIsPaidWhenTheirHomeIsVerifiedNotWhenApproved(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	e.expect(200, "PUT", "/admin/user-listing-reward", owner, obj{"amount": 1000})
	e.exec(`INSERT INTO schools (name, type, state, town, funding, latitude, longitude, confidence, source, country) VALUES
		('Reward University','university','Edo','Benin','federal',6.5180,3.3910,'high','test','NG')`)
	school := e.count(`SELECT id FROM schools WHERE name = 'Reward University'`)
	agent, aid := activeAgent(e, owner, "agent@gmail.com")
	e.expect(200, "PUT", path("/admin/agents/%d/areas", aid), owner, obj{"school_ids": []int{school}})

	poster, pu := e.signup("poster@gmail.com")
	lid := id(e.expect(201, "POST", "/listings", poster, apartment("Reward room")).(obj))
	e.exec(`UPDATE listings SET latitude = 6.52, longitude = 3.40 WHERE id = ?`, lid)
	e.expect(200, "PATCH", path("/admin/listings/%d/review", lid), owner, obj{"decision": "approve"})
	owed := func() int {
		return e.count(`SELECT COUNT(*) FROM user_earnings WHERE user_id = ?`, id(pu))
	}
	if owed() != 0 {
		t.Fatal("approval alone must not pay the poster")
	}

	e.expect(200, "PATCH", path("/listings/%d/verified", lid), agent, obj{"verified": true})
	if owed() != 1 || e.count(`SELECT amount FROM user_earnings WHERE user_id = ?`, id(pu)) != 1000 {
		t.Fatalf("verifying should pay the poster once, got %d rows", owed())
	}
	// Un-verifying and verifying again does not pay twice.
	e.expect(200, "PATCH", path("/listings/%d/verified", lid), agent, obj{"verified": false})
	e.expect(200, "PATCH", path("/listings/%d/verified", lid), agent, obj{"verified": true})
	if owed() != 1 {
		t.Fatalf("a home pays its poster only once, got %d", owed())
	}
}
