package api_test

import (
	"strings"
	"testing"
	"time"

	"campus-backend/internal/config"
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

func TestNotificationsAreWrittenForThePersonButNeverChangeFacts(t *testing.T) {
	e := newEnvWith(t, func(c *config.Settings) { c.PersonalMessages = true })
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	tok, u := e.signup("kofi@gmail.com")
	e.verifyUser(id(u))
	e.expect(200, "PATCH", "/users/me", tok, obj{"country": "NG"})

	// A good rewrite is used, and the prompt carries the person's name, country and time of day.
	e.ai.mu.Lock()
	e.ai.reply = `{"title":"Welcome aboard, Cribby Agent 🎉","body":"Your agent dashboard is ready. Sign in at admin.cribby.space."}`
	e.ai.mu.Unlock()
	e.expect(200, "PUT", path("/admin/agents/%d", id(u)), owner, obj{"status": "active"})
	var items []any
	for i := 0; i < 50; i++ {
		items = e.expect(200, "GET", "/notifications", tok, nil).(obj)["items"].([]any)
		if len(items) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(items) != 1 || items[0].(obj)["title"] != "Welcome aboard, Cribby Agent 🎉" {
		t.Fatalf("personalised: %v", items)
	}
	prompt := e.ai.messages()[0]["content"].(string)
	if !strings.Contains(prompt, "Kofi") && !strings.Contains(prompt, "kofi") && !strings.Contains(prompt, "Nigeria") {
		t.Fatalf("prompt lacks person: %s", prompt)
	}

	// A rewrite that changes an amount is thrown away: the original text is kept.
	e.ai.mu.Lock()
	e.ai.reply = `{"title":"About your agent status","body":"Case 9999 needs a look."}`
	e.ai.mu.Unlock()
	e.expect(200, "PUT", path("/admin/agents/%d", id(u)), owner, obj{"status": "suspended", "note": "Case 4821 needs a look."})
	for i := 0; i < 50; i++ {
		items = e.expect(200, "GET", "/notifications", tok, nil).(obj)["items"].([]any)
		if len(items) > 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(items) != 2 || items[0].(obj)["body"] != "Case 4821 needs a look." {
		t.Fatalf("facts changed: %v", items)
	}
}
