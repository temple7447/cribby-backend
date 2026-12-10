package api_test

import (
	"fmt"
	"testing"
)

func TestStaffNotesTemplatesCounts(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	fin, _ := e.staffAs("fin@gmail.com", "finance")
	mod, _ := e.staffAs("mod@gmail.com", "moderator")
	student, me := e.signup("student@gmail.com")
	uid := int(me["id"].(float64))

	e.expect(403, "GET", "/admin/notes?type=user&id=1", student, nil)
	e.expect(422, "POST", "/admin/notes", owner, obj{"target_type": "user", "target_id": uid, "body": "  "})
	n := e.expect(201, "POST", "/admin/notes", owner, obj{"target_type": "user", "target_id": uid, "body": "Called them, ID looks fine"}).(obj)
	list := e.expect(200, "GET", fmt.Sprintf("/admin/notes?type=user&id=%d", uid), mod, nil).([]any)
	if len(list) != 1 || list[0].(obj)["body"] != "Called them, ID looks fine" {
		t.Fatalf("notes: %v", list)
	}
	// Finance can't open listing notes; a moderator can't delete the owner's note.
	e.expect(403, "GET", "/admin/notes?type=listing&id=1", fin, nil)
	e.expect(403, "DELETE", fmt.Sprintf("/admin/notes/%v", n["id"]), mod, nil)
	e.expect(204, "DELETE", fmt.Sprintf("/admin/notes/%v", n["id"]), owner, nil)

	tp := e.expect(201, "POST", "/admin/templates", mod, obj{"title": "Scam warning", "body": "Never pay before viewing."}).(obj)
	if l := e.expect(200, "GET", "/admin/templates", fin, nil).([]any); len(l) != 1 {
		t.Fatalf("templates: %v", l)
	}
	e.expect(204, "DELETE", fmt.Sprintf("/admin/templates/%v", tp["id"]), mod, nil)

	c := e.expect(200, "GET", "/admin/counts", fin, nil).(obj)
	if _, ok := c["/payouts"]; !ok {
		t.Fatalf("finance should see payouts count: %v", c)
	}
	if _, ok := c["/reports"]; ok {
		t.Fatalf("finance shouldn't see the reports count: %v", c)
	}
	e.expect(200, "GET", "/admin/counts", owner, nil)
}
