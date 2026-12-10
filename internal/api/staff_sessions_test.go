package api_test

import (
	"net/http"

	"testing"
	"time"

	"campus-backend/internal/config"
)

// staffReq sends a request with both the sign-in token and a staff session.
func (e *env) staffReq(method, path, token, session string) int {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+"/api/v1"+path, nil)
	req.Header.Set("User-Agent", "TestBrowser/1.0")
	if session != "" {
		req.Header.Set("X-Staff-Session", session)
	}
	code, _ := e.send(req, token)
	return code
}

func (e *env) openSession(token, agent string) string {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/admin/session", nil)
	req.Header.Set("User-Agent", agent)
	code, out := e.send(req, token)
	if code != 200 {
		e.t.Fatalf("open session: %d %v", code, out)
	}
	return out.(obj)["session_token"].(string)
}

func TestStaffSessionsGuardTheDashboard(t *testing.T) {
	e := newEnvWith(t, func(c *config.Settings) { c.StaffSessions = true })
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	mod, modID := e.staffAs("mod@gmail.com", "moderator")
	student, _ := e.signup("student@gmail.com")

	// The 30-day app sign-in alone no longer opens admin pages.
	if c := e.staffReq("GET", "/users", owner, ""); c != 401 {
		t.Fatalf("no session: %d", c)
	}
	e.expect(403, "POST", "/admin/session", student, nil)

	s1 := e.openSession(owner, "TestBrowser/1.0")
	if c := e.staffReq("GET", "/users", owner, s1); c != 200 {
		t.Fatalf("with session: %d", c)
	}
	if c := e.staffReq("GET", "/users", mod, s1); c != 401 {
		t.Fatalf("someone else's session must not work: %d", c)
	}
	// A new device emails the person and the owners; a known one doesn't.
	waitFor(t, func() bool { return e.mail.countTo("owner@gmail.com") >= 1 })
	before := e.mail.total()
	e.openSession(owner, "TestBrowser/1.0")
	time.Sleep(50 * time.Millisecond)
	if e.mail.total() != before {
		t.Fatal("known device should not alert")
	}

	// Idle and expired sessions end.
	e.exec(`UPDATE staff_sessions SET last_seen_at = ?`, time.Now().UTC().Add(-3*time.Hour))
	if c := e.staffReq("GET", "/users", owner, s1); c != 401 {
		t.Fatalf("idle: %d", c)
	}

	// The owner can sign a staff member out everywhere.
	ms := e.openSession(mod, "ModPhone")
	if c := e.staffReq("GET", "/users", mod, ms); c != 200 {
		t.Fatalf("mod: %d", c)
	}
	s2 := e.openSession(owner, "TestBrowser/1.0")
	if c := e.staffReq("POST", "/admin/staff/"+itoa(modID)+"/logout-all", owner, s2); c != 200 {
		t.Fatalf("logout-all: %d", c)
	}
	if c := e.staffReq("GET", "/users", mod, ms); c != 401 {
		t.Fatalf("after owner sign-out: %d", c)
	}
	if c := e.staffReq("POST", "/admin/staff/"+itoa(modID)+"/logout-all", mod, e.openSession(mod, "ModPhone")); c != 403 {
		t.Fatalf("only owners: %d", c)
	}

	// Signing out ends just this session.
	if c := e.staffReq("POST", "/admin/session/logout", owner, s2); c != 204 {
		t.Fatalf("logout: %d", c)
	}
	if c := e.staffReq("GET", "/users", owner, s2); c != 401 {
		t.Fatalf("after logout: %d", c)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting")
}

func (f *fakeMail) countTo(addr string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, u := range f.orderUpdates {
		if u[0] == addr {
			n++
		}
	}
	return n
}

func (f *fakeMail) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.orderUpdates)
}
