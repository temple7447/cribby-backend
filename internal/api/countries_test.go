package api_test

import "testing"

func TestCountriesFollowSchoolsHomesAndPrices(t *testing.T) {
	e := newEnv(t)
	all := list(e.expect(200, "GET", "/countries", "", nil))
	if len(all) != 54 {
		t.Fatalf("want 54 countries, got %d", len(all))
	}

	// Choosing a Ghanaian school makes you Ghanaian; your homes are priced in cedis.
	legon := schoolByName(t, e, "University of Ghana")
	if legon["country"] != "GH" {
		t.Fatalf("school %v", legon)
	}
	token, me := e.signup("ama@gmail.com")
	if me["country"] != "NG" {
		t.Fatalf("new accounts start Nigerian: %v", me)
	}
	u := e.expect(200, "PATCH", "/users/me", token, obj{"school_id": id(legon)}).(obj)
	if u["country"] != "GH" {
		t.Fatalf("user %v", u)
	}
	home := e.expect(201, "POST", "/listings", token, apartment("Legon hostel room")).(obj)
	if home["country"] != "GH" || home["currency"] != "GHS" {
		t.Fatalf("home %v", home)
	}

	// A country can be picked without a school, but only a real one.
	e.expect(422, "PATCH", "/users/me", token, obj{"country": "US"})
	if u := e.expect(200, "PATCH", "/users/me", token, obj{"country": "ke"}).(obj); u["country"] != "KE" {
		t.Fatalf("user %v", u)
	}

	// Old (Nigerian) homes keep naira, and a country filter keeps results apart.
	ng := e.createListingAt("Akoka flat", nil, nil)
	got := e.expect(200, "GET", path("/listings/%d", ng), "", nil).(obj)
	if got["country"] != "NG" || got["currency"] != "NGN" {
		t.Fatalf("nigerian home %v", got)
	}
	e.exec(`UPDATE listings SET status = 'approved'`)
	for _, l := range list(e.expect(200, "GET", "/listings?country=GH", "", nil)) {
		if l.(obj)["country"] != "GH" {
			t.Fatalf("country filter leaked %v", l)
		}
	}
}

func TestAgentsOpenCountryByCountry(t *testing.T) {
	e := newEnv(t)
	owner, me := e.signup("owner@gmail.com")
	e.makeAdmin(int(me["id"].(float64)))
	tok, u := e.signup("kofi@gmail.com")
	e.verifyUser(int(u["id"].(float64)))
	e.expect(200, "PATCH", "/users/me", tok, obj{"country": "GH"})
	apply := obj{"school": "University of Ghana", "phone": "0241234567", "area": "Legon, Madina", "why": "I know every hostel around Legon and help freshers every year."}

	// Ghana is closed until the team sets its rewards (in cedis); Nigeria keeps its defaults.
	gh := e.expect(200, "GET", "/agents/program?country=GH", "", nil).(obj)
	if gh["open"] != false || gh["rewards"].(obj)["currency"] != "GHS" {
		t.Fatalf("ghana %v", gh)
	}
	if ng := e.expect(200, "GET", "/agents/program", "", nil).(obj); ng["open"] != true || ng["rewards"].(obj)["booking_reward"].(float64) != 4000 {
		t.Fatalf("nigeria %v", ng)
	}
	e.expect(422, "POST", "/agents/apply", tok, apply)

	set := e.expect(200, "PUT", "/admin/agent-settings?country=GH", owner, obj{"booking_reward": 60, "home_bonus": 10, "landlord_bonus": 30, "referral_bonus": 30}).(obj)
	if set["open"] != true || set["currency"] != "GHS" {
		t.Fatalf("saved %v", set)
	}
	if ng := e.expect(200, "GET", "/admin/agent-settings", owner, nil).(obj); ng["booking_reward"].(float64) != 4000 {
		t.Fatalf("saving Ghana must not change Nigeria: %v", ng)
	}
	e.expect(201, "POST", "/agents/apply", tok, apply)
}
