package api_test

import "testing"

func TestInvitingAFriendPaysOnTheirFirstApprovedRental(t *testing.T) {
	f := newLandlordFixture(t)
	e := f.e
	inviter, _ := e.signup("inviter@gmail.com")

	me := e.expect(200, "GET", "/referrals/me", inviter, nil).(obj)
	code, _ := me["code"].(string)
	if code == "" || num(me, "reward") != 1000 || num(me, "joined") != 0 {
		t.Fatalf("invite card: %v", me)
	}
	// the same code every time, and it stays out of the group-leader lists
	if again := e.expect(200, "GET", "/referrals/me", inviter, nil).(obj); again["code"] != code {
		t.Fatalf("code changed: %v", again)
	}
	if got := list(e.expect(200, "GET", "/referrals/mine", inviter, nil)); len(got) != 0 {
		t.Fatalf("personal code showed as a group code: %v", got)
	}
	e.expect(401, "GET", "/referrals/me", "", nil)

	friend, _ := signupWithRef(e, "friend@gmail.com", code)
	if me = e.expect(200, "GET", "/referrals/me", inviter, nil).(obj); num(me, "joined") != 1 || num(me, "rented") != 0 {
		t.Fatalf("after join: %v", me)
	}
	// nothing is paid until a rental is approved
	b1 := e.createBooking(friend, f.listing)
	if me = e.expect(200, "GET", "/referrals/me", inviter, nil).(obj); num(me, "earned_owed") != 0 {
		t.Fatalf("paid too early: %v", me)
	}
	e.expect(200, "PATCH", path("/bookings/%d", id(b1)), f.landlord, obj{"status": "approved"})
	if me = e.expect(200, "GET", "/referrals/me", inviter, nil).(obj); num(me, "earned_owed") != 1000 || num(me, "rented") != 1 {
		t.Fatalf("after rental: %v", me)
	}
	// a second rental by the same friend does not pay again
	b2 := e.createBooking(friend, f.listing)
	e.expect(200, "PATCH", path("/bookings/%d", id(b2)), f.landlord, obj{"status": "approved"})
	if me = e.expect(200, "GET", "/referrals/me", inviter, nil).(obj); num(me, "earned_owed") != 1000 {
		t.Fatalf("paid twice: %v", me)
	}
	// the owner sees it in user payouts
	if owed := list(e.expect(200, "GET", "/admin/user-listing-earnings?status=owed", f.admin, nil)); len(owed) != 1 {
		t.Fatalf("payouts: %v", owed)
	}

	// admin sets the amount; others cannot
	e.expect(403, "PUT", "/admin/friend-reward", inviter, obj{"amount": 500})
	e.expect(422, "PUT", "/admin/friend-reward", f.admin, obj{"amount": -5})
	e.expect(200, "PUT", "/admin/friend-reward", f.admin, obj{"amount": 1500})
	if got := e.expect(200, "GET", "/admin/friend-reward", f.admin, nil).(obj); num(got, "amount") != 1500 {
		t.Fatalf("setting: %v", got)
	}
}
