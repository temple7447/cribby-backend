package api_test

import "testing"

func TestVisitorsAreCountedWithoutAnAccount(t *testing.T) {
	e := newEnv(t)
	guestA, guestB, member := "guest-aaaaaaaaaaaaaaaa", "guest-bbbbbbbbbbbbbbbb", "member-cccccccccccccc"
	e.expect(204, "POST", "/visit", "", obj{"visitor": guestA, "platform": "app"})
	e.expect(204, "POST", "/visit", "", obj{"visitor": guestA, "platform": "app"}) // same day: still one
	e.expect(204, "POST", "/visit", "", obj{"visitor": guestB, "platform": "web"})
	token, _ := e.signup("member@gmail.com")
	e.expect(204, "POST", "/visit", token, obj{"visitor": member, "platform": "app"})
	e.expect(422, "POST", "/visit", "", obj{"visitor": "short", "platform": "app"})
	e.expect(422, "POST", "/visit", "", obj{"visitor": guestA, "platform": "tv"})

	adminTok, admin := e.signup("visits-boss@gmail.com")
	e.makeAdmin(id(admin))
	e.expect(403, "GET", "/admin/marketing/visitors", token, nil)
	out := e.expect(200, "GET", "/admin/marketing/visitors", adminTok, nil).(obj)
	today := out["today"].(obj)
	if today["active"].(float64) != 3 || today["new"].(float64) != 3 || today["guests"].(float64) != 2 || today["app"].(float64) != 2 || today["web"].(float64) != 1 {
		t.Fatalf("today=%v", today)
	}
	if out["all_time"].(float64) != 3 || out["all_guests"].(float64) != 2 || len(list(out["days"])) != 14 {
		t.Fatalf("totals=%v", out)
	}
	// a guest who later signs in stops counting as a guest
	e.expect(204, "POST", "/visit", token, obj{"visitor": guestA, "platform": "app"})
	out = e.expect(200, "GET", "/admin/marketing/visitors", adminTok, nil).(obj)
	if out["all_guests"].(float64) != 1 {
		t.Fatalf("guest should become a member: %v", out)
	}
}
