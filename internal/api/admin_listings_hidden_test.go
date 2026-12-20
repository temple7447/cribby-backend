package api_test

import "testing"

func TestStaffCanFindAndUnhideAReportedHome(t *testing.T) {
	e, admin, _, listingID := adminAIFixture(t)
	student, _ := e.signup("seeker@gmail.com")
	hasListing := func(path, token string) bool {
		for _, x := range list(e.expect(200, "GET", path, token, nil)) {
			if int(x.(obj)["id"].(float64)) == listingID {
				return true
			}
		}
		return false
	}
	// The fixture's report hid the home: students and the public list don't see it, staff's full list does.
	if hasListing("/listings", "") {
		t.Fatal("a reported home should be hidden from the public list")
	}
	if !hasListing("/admin/listings/all", admin) {
		t.Fatal("staff should still find a hidden home")
	}
	e.expect(403, "GET", "/admin/listings/all", student, nil)
	e.expect(403, "PATCH", "/admin/listings/1/hidden", student, obj{"hidden": false})

	out := e.expect(200, "PATCH", "/admin/listings/"+itoa(listingID)+"/hidden", admin, obj{"hidden": false}).(obj)
	if out["is_hidden"] != false || !hasListing("/listings", "") {
		t.Fatalf("un-hiding should put it back in the public list: %v", out)
	}
	e.expect(404, "PATCH", "/admin/listings/99999/hidden", admin, obj{"hidden": true})
}
