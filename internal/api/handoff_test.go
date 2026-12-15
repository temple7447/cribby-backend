package api_test

import (
	"strings"
	"testing"
	"time"
)

func TestSignInOnTheWebsiteCarriesPeopleToTheirOwnDashboard(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.staffAs("owner@gmail.com", "owner")
	stu, su := e.signup("student@gmail.com")
	e.verifyUser(id(su))

	// An ordinary student has no dashboard, so nothing is shown or opened.
	if s := e.expect(200, "GET", "/auth/portals", stu, nil).(obj)["sites"].([]any); len(s) != 0 {
		t.Fatalf("student sites: %v", s)
	}
	e.expect(403, "POST", "/auth/handoff", stu, obj{})
	e.expect(401, "GET", "/auth/portals", "", nil)

	// Staff go to the staff address; the link is one-time and works only once.
	if s := e.expect(200, "GET", "/auth/portals", owner, nil).(obj)["sites"].([]any); len(s) != 1 || s[0] != "admin" {
		t.Fatalf("owner sites: %v", s)
	}
	h := e.expect(200, "POST", "/auth/handoff", owner, obj{}).(obj)
	url := h["url"].(string)
	if h["site"] != "admin" || !strings.HasPrefix(url, "https://admin.cribby.space/auth/handoff?code=") {
		t.Fatalf("handoff: %v", h)
	}
	code := url[strings.Index(url, "code=")+5:]
	got := e.expect(200, "POST", "/auth/handoff/exchange", "", obj{"code": code}).(obj)
	if got["access_token"] == "" || got["user"].(obj)["is_admin"] != true {
		t.Fatalf("exchange: %v", got)
	}
	e.expect(401, "POST", "/auth/handoff/exchange", "", obj{"code": code}) // used already
	e.expect(401, "POST", "/auth/handoff/exchange", "", obj{"code": "nonsense"})

	// Agents and marketers each get their own site; someone who is both is sent to marketing first.
	atok, au := e.signup("ada@gmail.com")
	e.verifyUser(id(au))
	e.expect(200, "PUT", path("/admin/agents/%d", id(au)), owner, obj{"status": "active"})
	if s := e.expect(200, "GET", "/auth/portals", atok, nil).(obj)["sites"].([]any); len(s) != 1 || s[0] != "agent" {
		t.Fatalf("agent sites: %v", s)
	}
	e.expect(200, "PUT", "/admin/marketers", owner, obj{"email": "ada@gmail.com", "code": "ada-m", "start_date": time.Now().Format("2006-01-02")})
	s := e.expect(200, "GET", "/auth/portals", atok, nil).(obj)["sites"].([]any)
	if len(s) != 2 || s[0] != "marketing" || s[1] != "agent" {
		t.Fatalf("both: %v", s)
	}
	if h := e.expect(200, "POST", "/auth/handoff", atok, obj{}).(obj); h["site"] != "marketing" {
		t.Fatalf("default site: %v", h)
	}
	if h := e.expect(200, "POST", "/auth/handoff", atok, obj{"site": "agent"}).(obj); h["site"] != "agent" {
		t.Fatalf("chosen site: %v", h)
	}
	e.expect(403, "POST", "/auth/handoff", atok, obj{"site": "admin"}) // not staff: can't ask for the staff site

	// Anyone signed in on a dashboard can open the website signed in, on a page of the same site only.
	w := e.expect(200, "POST", "/auth/handoff", stu, obj{"site": "web", "next": "/dashboard/new"}).(obj)
	if u := w["url"].(string); !strings.HasPrefix(u, "https://www.cribby.space/auth/handoff?code=") || !strings.HasSuffix(u, "&next=%2Fdashboard%2Fnew") {
		t.Fatalf("web handoff: %v", w)
	}
	wc := w["url"].(string)
	wc = wc[strings.Index(wc, "code=")+5 : strings.Index(wc, "&next")]
	if got := e.expect(200, "POST", "/auth/handoff/exchange", "", obj{"code": wc}).(obj); got["access_token"] == "" {
		t.Fatalf("web exchange: %v", got)
	}
	if u := e.expect(200, "POST", "/auth/handoff", stu, obj{"site": "web", "next": "https://evil.example"}).(obj)["url"].(string); strings.Contains(u, "next=") {
		t.Fatalf("unsafe next kept: %s", u)
	}
}
