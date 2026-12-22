package api_test

import (
	"context"
	"testing"
	"time"

	"campus-backend/internal/store"
)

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
	// busiest hours (24 slots, each first open counted once) and how many days people came
	sum := 0.0
	for _, h := range list(out["hours"]) {
		sum += h.(float64)
	}
	if len(list(out["hours"])) != 24 || sum != 3 || list(out["frequency"])[0].(float64) != 3 {
		t.Fatalf("hours=%v frequency=%v", out["hours"], out["frequency"])
	}
	// a guest who later signs in stops counting as a guest
	e.expect(204, "POST", "/visit", token, obj{"visitor": guestA, "platform": "app"})
	out = e.expect(200, "GET", "/admin/marketing/visitors", adminTok, nil).(obj)
	if out["all_guests"].(float64) != 1 {
		t.Fatalf("guest should become a member: %v", out)
	}
}

func TestVisitorHoursAreInWestAfricaTimeAndComeBacksAreCounted(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ex := e.db.Executor
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	day := func(back int) string { return now.AddDate(0, 0, -back).Format("2006-01-02") }
	visit := func(who, d string, hour int) {
		t.Helper()
		if err := store.RecordVisit(ctx, ex, who, "app", d, hour, false); err != nil {
			t.Fatal(err)
		}
	}
	// 10:00 UTC is 11:00 in Lagos; 23:00 UTC is 00:00 the next day in Lagos (the slot wraps to 0).
	visit("visitor-aaaaaaaaaaaaaaaa", day(0), 10)
	visit("visitor-bbbbbbbbbbbbbbbb", day(0), 23)
	visit("visitor-cccccccccccccccc", day(1), 10)
	visit("visitor-cccccccccccccccc", day(2), 10)
	visit("visitor-cccccccccccccccc", day(3), 10)
	visit("visitor-aaaaaaaaaaaaaaaa", day(1), 10)
	// a second open on the same day changes nothing: the first hour is the one that counts
	visit("visitor-aaaaaaaaaaaaaaaa", day(0), 3)
	// a visit older than 30 days is left out of the hours, and one without a known hour too
	visit("visitor-dddddddddddddddd", day(40), 10)
	visit("visitor-eeeeeeeeeeeeeeee", day(1), -1)

	out, err := store.VisitorSummary(ctx, ex, now)
	if err != nil {
		t.Fatal(err)
	}
	// day(0): a@10, b@23. day(1): c@10, a@10 (e unknown). day(2): c@10. day(3): c@10. => 10 UTC five times, 23 UTC once.
	if out.Hours[11] != 5 || out.Hours[0] != 1 {
		t.Fatalf("hours (WAT) = %v", out.Hours)
	}
	total := 0
	for _, n := range out.Hours {
		total += n
	}
	if total != 6 {
		t.Fatalf("hours should hold 6 first-opens, got %d: %v", total, out.Hours)
	}
	// last 7 days: a came on 2 days, b on 1, c on 3, e on 1 (day(40) is outside the week)
	if out.Frequency != [7]int{2, 1, 1, 0, 0, 0, 0} {
		t.Fatalf("frequency = %v", out.Frequency)
	}
}
