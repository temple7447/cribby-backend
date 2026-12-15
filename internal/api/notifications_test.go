package api_test

import (
	"strings"
	"testing"
)

func TestNewStaffAndAgentsGetAWelcomeInTheirNotificationBox(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	tok, u := e.signup("ngozi@gmail.com")
	e.verifyUser(id(u))

	box := e.expect(200, "GET", "/notifications", tok, nil).(obj)
	if box["unread"].(float64) != 0 {
		t.Fatalf("empty box: %v", box)
	}
	e.expect(401, "GET", "/notifications", "", nil)

	e.expect(200, "PUT", "/admin/staff/"+itoa(id(u)), owner, obj{"role": "support"})
	e.expect(200, "PUT", path("/admin/agents/%d", id(u)), owner, obj{"status": "active"})
	box = e.expect(200, "GET", "/notifications", tok, nil).(obj)
	items := box["items"].([]any)
	if box["unread"].(float64) != 2 || len(items) != 2 {
		t.Fatalf("box: %v", box)
	}
	titles := items[0].(obj)["title"].(string) + " | " + items[1].(obj)["title"].(string)
	if !strings.Contains(titles, "Welcome to the Cribby team") || !strings.Contains(titles, "Cribby Agent") {
		t.Fatalf("titles: %s", titles)
	}

	e.expect(204, "POST", "/notifications/read", tok, nil)
	if b := e.expect(200, "GET", "/notifications", tok, nil).(obj); b["unread"].(float64) != 0 {
		t.Fatalf("still unread: %v", b)
	}

	// Removing staff access tells them too.
	e.expect(200, "PUT", "/admin/staff/"+itoa(id(u)), owner, obj{"role": ""})
	if b := e.expect(200, "GET", "/notifications", tok, nil).(obj); b["unread"].(float64) != 1 {
		t.Fatalf("removal: %v", b)
	}
}
