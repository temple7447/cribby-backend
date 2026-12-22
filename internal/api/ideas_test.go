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

func ideaTitles(l []any) map[string]int {
	out := map[string]int{}
	for _, i := range l {
		out[i.(obj)["title"].(string)]++
	}
	return out
}

// An owner who opened the list before a newer idea was written still gets that idea, exactly once, and keeps
// whatever they changed: ideas they deleted stay deleted and their own ideas stay.
func TestNewStarterIdeaReachesAnExistingListOnce(t *testing.T) {
	f := newLandlordFixture(t)
	e := f.e
	const newOne = "Target visitors by time of day"
	const oldOne = "Lost and found"

	first := list(e.expect(200, "GET", "/admin/ideas", f.admin, nil))
	if ideaTitles(first)[newOne] != 1 || ideaTitles(first)[oldOne] != 1 {
		t.Fatalf("fresh list: %v", ideaTitles(first))
	}

	// Rewind to how the list looked before the newer idea existed.
	var newID int
	for _, i := range first {
		if i.(obj)["title"] == newOne {
			newID = id(i.(obj))
		}
	}
	e.expect(200, "DELETE", path("/admin/ideas/%d", newID), f.admin, nil)
	e.exec(`DELETE FROM go_migrations WHERE name = ?`, "seed_ideas_2026_12_22")
	// The owner has also deleted an older starter idea and written their own.
	var oldID int
	for _, i := range first {
		if i.(obj)["title"] == oldOne {
			oldID = id(i.(obj))
		}
	}
	e.expect(200, "DELETE", path("/admin/ideas/%d", oldID), f.admin, nil)
	e.expect(200, "POST", "/admin/ideas", f.admin, obj{"title": "My own idea"})

	got := ideaTitles(list(e.expect(200, "GET", "/admin/ideas", f.admin, nil)))
	if got[newOne] != 1 {
		t.Fatalf("new idea should arrive once, got %d", got[newOne])
	}
	if got[oldOne] != 0 {
		t.Fatalf("a deleted starter idea came back")
	}
	if got["My own idea"] != 1 {
		t.Fatalf("the owner's own idea was lost: %v", got)
	}

	// Opening the list again never adds it twice.
	for range 3 {
		again := ideaTitles(list(e.expect(200, "GET", "/admin/ideas", f.admin, nil)))
		if again[newOne] != 1 {
			t.Fatalf("duplicate after reopening: %d", again[newOne])
		}
	}

	// And once the owner deletes it, it stays gone.
	all := list(e.expect(200, "GET", "/admin/ideas", f.admin, nil))
	for _, i := range all {
		if i.(obj)["title"] == newOne {
			e.expect(200, "DELETE", path("/admin/ideas/%d", id(i.(obj))), f.admin, nil)
		}
	}
	if left := ideaTitles(list(e.expect(200, "GET", "/admin/ideas", f.admin, nil))); left[newOne] != 0 {
		t.Fatalf("a deleted idea came back")
	}
}

func TestOnlyTheOwnerCanTouchIdeas(t *testing.T) {
	f := newLandlordFixture(t)
	e := f.e
	// A staff member with the plain admin role (everything except staff and payroll) must not see the ideas list.
	tok, u := e.signup("plain-admin@gmail.com")
	e.makeAdmin(id(u))
	e.exec(`UPDATE users SET staff_role = ? WHERE id = ?`, "admin", id(u))
	e.expect(403, "GET", "/admin/ideas", tok, nil)
	e.expect(403, "POST", "/admin/ideas", tok, obj{"title": "sneaky"})
	e.expect(403, "PATCH", "/admin/ideas/1", tok, obj{"status": "next"})
	e.expect(403, "DELETE", "/admin/ideas/1", tok, nil)
	e.expect(200, "GET", "/admin/ideas", f.admin, nil)
}

// Every starter batch reaches a list that was opened before it existed, once, without disturbing the owner's changes.
func TestEachLaterStarterBatchArrivesOnceOnAnOlderList(t *testing.T) {
	batches := []struct {
		marker string
		titles []string
	}{
		{"seed_ideas_2026_12_22", []string{"Target visitors by time of day"}},
		{"seed_ideas_2026_12_22b", []string{"Light and water status by area", "Cheap food and services nearby", "Today on your campus screen"}},
		{"seed_ideas_2026_12_22c", []string{"Student poll: what do students need every day"}},
	}
	f := newLandlordFixture(t)
	e := f.e
	fresh := list(e.expect(200, "GET", "/admin/ideas", f.admin, nil))
	for _, b := range batches {
		for _, title := range b.titles {
			if n := ideaTitles(fresh)[title]; n != 1 {
				t.Fatalf("%q on a fresh list: %d", title, n)
			}
		}
	}
	// Titles are unique across the whole starter list.
	for title, n := range ideaTitles(fresh) {
		if n != 1 {
			t.Fatalf("%q appears %d times", title, n)
		}
	}
	// The owner moves one older idea along; that must survive every later batch arriving.
	var moved int
	for _, i := range fresh {
		if i.(obj)["title"] == "Notifications are back" {
			moved = id(i.(obj))
		}
	}
	e.expect(200, "PATCH", path("/admin/ideas/%d", moved), f.admin, obj{"status": "next"})
	for _, b := range batches {
		// Rewind to before this batch: remove its ideas and the record that it was added.
		for _, i := range list(e.expect(200, "GET", "/admin/ideas", f.admin, nil)) {
			for _, title := range b.titles {
				if i.(obj)["title"] == title {
					e.expect(200, "DELETE", path("/admin/ideas/%d", id(i.(obj))), f.admin, nil)
				}
			}
		}
		e.exec(`DELETE FROM go_migrations WHERE name = ?`, b.marker)
		got := ideaTitles(list(e.expect(200, "GET", "/admin/ideas", f.admin, nil)))
		for _, title := range b.titles {
			if got[title] != 1 {
				t.Fatalf("%q after its batch was re-run: %d", title, got[title])
			}
		}
	}
	for range 3 {
		got := ideaTitles(list(e.expect(200, "GET", "/admin/ideas", f.admin, nil)))
		for _, b := range batches {
			for _, title := range b.titles {
				if got[title] != 1 {
					t.Fatalf("%q after reopening: %d", title, got[title])
				}
			}
		}
	}
	for _, i := range list(e.expect(200, "GET", "/admin/ideas", f.admin, nil)) {
		if id(i.(obj)) == moved && i.(obj)["status"] != "next" {
			t.Fatalf("the owner's change was undone: %v", i)
		}
	}
}
