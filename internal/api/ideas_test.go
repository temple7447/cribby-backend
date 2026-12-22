package api_test

import "testing"

func TestIdeasListIsOwnerOnlyAndKeepsOrder(t *testing.T) {
	f := newLandlordFixture(t)
	e := f.e
	e.expect(401, "GET", "/admin/ideas", "", nil)
	e.expect(403, "GET", "/admin/ideas", f.student, nil)

	seeded := list(e.expect(200, "GET", "/admin/ideas", f.admin, nil))
	if len(seeded) < 5 || seeded[0].(obj)["status"] != "idea" {
		t.Fatalf("seed: %v", seeded)
	}
	// opening it again does not seed twice
	if again := list(e.expect(200, "GET", "/admin/ideas", f.admin, nil)); len(again) != len(seeded) {
		t.Fatalf("seeded twice: %d vs %d", len(again), len(seeded))
	}

	e.expect(422, "POST", "/admin/ideas", f.admin, obj{"title": "  "})
	e.expect(422, "POST", "/admin/ideas", f.admin, obj{"title": "x", "status": "nope"})
	all := list(e.expect(200, "POST", "/admin/ideas", f.admin, obj{"title": "Ride sharing", "notes": "Split taxis to campus", "impact": 9}))
	added := all[len(all)-1].(obj)
	if added["title"] != "Ride sharing" || num(added, "impact") != 3 {
		t.Fatalf("added: %v", added)
	}
	pid := path("/admin/ideas/%d", id(added))

	// move along: next, then reorder, then clear notes
	e.expect(200, "PATCH", pid, f.admin, obj{"status": "next", "effort": 2})
	all = list(e.expect(200, "PATCH", pid, f.admin, obj{"notes": ""}))
	var got obj
	for _, i := range all {
		if id(i.(obj)) == id(added) {
			got = i.(obj)
		}
	}
	if got["status"] != "next" || num(got, "effort") != 2 || got["notes"] != "" {
		t.Fatalf("patched: %v", got)
	}
	// a second idea in the same column, then move the first one down and the order flips
	second := list(e.expect(200, "POST", "/admin/ideas", f.admin, obj{"title": "Lost and found board", "status": "next"}))
	secondID := id(second[len(second)-1].(obj))
	all = list(e.expect(200, "PATCH", pid, f.admin, obj{"move": "down"}))
	var order []int
	for _, i := range all {
		if i.(obj)["status"] == "next" {
			order = append(order, id(i.(obj)))
		}
	}
	if len(order) != 2 || order[0] != secondID {
		t.Fatalf("order after move: %v (want %d first)", order, secondID)
	}
	e.expect(404, "PATCH", "/admin/ideas/99999", f.admin, obj{"status": "next"})
	after := list(e.expect(200, "DELETE", pid, f.admin, nil))
	for _, i := range after {
		if id(i.(obj)) == id(added) {
			t.Fatalf("not deleted")
		}
	}
}
