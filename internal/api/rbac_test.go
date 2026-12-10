package api_test

import (
	"slices"
	"testing"
)

// staffAs signs up a verified person and gives them a staff role directly in the database.
func (e *env) staffAs(email, role string) (string, int) {
	e.t.Helper()
	tok, u := e.signup(email)
	uid := id(u)
	e.verifyUser(uid)
	e.exec(`UPDATE users SET is_admin = ?, staff_role = ? WHERE id = ?`, true, role, uid)
	return tok, uid
}

func TestStaffRolesLimitWhatEachPersonCanDo(t *testing.T) {
	e := newEnv(t)
	owner, ownerID := e.staffAs("owner@gmail.com", "owner")
	mkt, _ := e.staffAs("mkt@gmail.com", "marketing")
	mod, _ := e.staffAs("mod@gmail.com", "moderator")
	fin, _ := e.staffAs("fin@gmail.com", "finance")
	view, _ := e.staffAs("view@gmail.com", "viewer")
	student, studentObj := e.signup("student@gmail.com")
	sid := id(studentObj)

	me := e.expect(200, "GET", "/admin/me", mkt, nil).(obj)
	if me["role"] != "marketing" || !slices.Contains(list(me["permissions"]), any("marketing.manage")) {
		t.Fatalf("me: %v", me)
	}
	e.expect(403, "GET", "/admin/me", student, nil)

	// Marketing: growth yes, user data and money no.
	e.expect(200, "GET", "/admin/referrals", mkt, nil)
	e.expect(403, "GET", "/users", mkt, nil)
	e.expect(403, "GET", "/admin/orders", mkt, nil)
	e.expect(403, "PATCH", "/users/"+itoa(sid)+"/suspend", mkt, obj{"is_suspended": true})

	// Moderator: users and homes yes, money and erasing no.
	e.expect(200, "GET", "/users", mod, nil)
	e.expect(200, "GET", "/admin/listings", mod, nil)
	e.expect(403, "GET", "/admin/payouts", mod, nil)
	e.expect(403, "DELETE", "/admin/users/"+itoa(sid), mod, nil)

	// Finance: money yes, homes no.
	e.expect(200, "GET", "/admin/orders", fin, nil)
	e.expect(403, "GET", "/admin/listings", fin, nil)

	// Viewer: reads only.
	e.expect(200, "GET", "/admin/referrals", view, nil)
	e.expect(403, "PUT", "/admin/referrals/NEWCODE", view, obj{"label": "x"})

	// Only owners manage staff.
	e.expect(403, "GET", "/admin/staff", mod, nil)
	e.expect(403, "PUT", "/admin/staff/"+itoa(sid), mod, obj{"role": "admin"})
	list0 := e.expect(200, "GET", "/admin/staff", owner, nil).(obj)
	if len(list(list0["staff"])) != 5 || len(list(list0["roles"])) != 7 {
		t.Fatalf("staff list: %v", list0)
	}

	// Granting needs a verified email; then the role works at once.
	e.expect(409, "PUT", "/admin/staff/"+itoa(sid), owner, obj{"role": "support"})
	e.verifyUser(sid)
	e.expect(400, "PUT", "/admin/staff/"+itoa(sid), owner, obj{"role": "superhero"})
	got := e.expect(200, "PUT", "/admin/staff/"+itoa(sid), owner, obj{"role": "support"}).(obj)
	if got["role"] != "support" {
		t.Fatalf("set role: %v", got)
	}
	e.expect(200, "GET", "/users", student, nil)
	e.expect(403, "GET", "/admin/referrals", student, nil)

	// Removing access takes effect on the next request.
	e.expect(200, "PUT", "/admin/staff/"+itoa(sid), owner, obj{"role": ""})
	e.expect(403, "GET", "/users", student, nil)

	// An owner can't change their own role, and the last owner can't be removed.
	e.expect(400, "PUT", "/admin/staff/"+itoa(ownerID), owner, obj{"role": "viewer"})
	_, owner2ID := e.staffAs("owner2@gmail.com", "owner")
	e.expect(200, "PUT", "/admin/staff/"+itoa(owner2ID), owner, obj{"role": "admin"})

	// The audit log records successful changes, not reads or refusals.
	log := list(e.expect(200, "GET", "/admin/audit", owner, nil))
	if len(log) != 3 {
		t.Fatalf("audit: %v", log)
	}
	first := log[0].(obj)
	if first["action"] != "PUT /admin/staff/{user_id}" || first["email"] != "owner@gmail.com" || first["role"] != "owner" {
		t.Fatalf("audit entry: %v", first)
	}
	e.expect(403, "GET", "/admin/audit", mkt, nil)
}

func TestStaffCanVerifySomeonesEmail(t *testing.T) {
	e := newEnv(t)
	mod, _ := e.staffAs("mod@gmail.com", "moderator")
	mkt, _ := e.staffAs("mkt@gmail.com", "marketing")
	_, u := e.signup("nocode@gmail.com")
	path := "/admin/users/" + itoa(id(u)) + "/verify-email"
	e.expect(403, "POST", path, mkt, nil)
	got := e.expect(200, "POST", path, mod, nil).(obj)
	if got["verification_status"] != "verified" {
		t.Fatalf("got %v", got)
	}
	e.expect(404, "POST", "/admin/users/99999/verify-email", mod, nil)
	if log := list(e.expect(200, "GET", "/admin/audit", e.ownerToken(), nil)); len(log) != 1 {
		t.Fatalf("audit: %v", log)
	}
}

func (e *env) ownerToken() string { tok, _ := e.staffAs("theowner@gmail.com", "owner"); return tok }

func TestLegacyAdminToggleAndOldAdminsStillWork(t *testing.T) {
	e := newEnv(t)
	tok, u := e.signup("legacy@gmail.com")
	e.makeAdmin(id(u)) // an admin from before roles: no role saved, counts as owner
	e.expect(200, "GET", "/admin/staff", tok, nil)
	_, other := e.signup("other@gmail.com")
	e.verifyUser(id(other))
	e.expect(200, "PATCH", "/users/"+itoa(id(other))+"/admin", tok, obj{"is_admin": true})
	var role string
	if err := e.db.QueryRow(t.Context(), `SELECT staff_role FROM users WHERE id = ?`, id(other)).Scan(&role); err != nil || role != "admin" {
		t.Fatalf("legacy toggle gave role %q (%v)", role, err)
	}
}
