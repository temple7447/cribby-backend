package api_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"campus-backend/internal/config"
)

// A verified student, a verified landlord (has a home) and a verified agent, plus someone not verified.
func emailMarketingFixture(t *testing.T) (landlordFixture, int, int) {
	t.Helper()
	f := newLandlordFixture(t)
	e := f.e
	e.verifyUser(f.landlordID)
	e.verifyUser(f.studentID)
	_, au := e.signup("agent@gmail.com")
	e.verifyUser(id(au))
	e.exec(`INSERT INTO agents (user_id, status, school, phone, area, why, created_at) VALUES (?, 'approved', 's', 'p', 'a', 'w', CURRENT_TIMESTAMP)`, id(au))
	_, nu := e.signup("new@gmail.com") // never verified
	return f, id(au), id(nu)
}

func TestMarketingEmailGoesToTheRightPeopleOnly(t *testing.T) {
	f, agentID, _ := emailMarketingFixture(t)
	e := f.e
	e.verifyUser(1) // the admin
	ctx := context.Background()
	e.api.SweepEmailCampaigns(ctx, time.Now()) // nothing sending: nothing happens
	if len(e.mail.marketing) != 0 {
		t.Fatalf("sent with no campaign: %v", e.mail.marketing)
	}

	body := obj{"subject": "Happy New Year from Cribby", "body": "Find a home you love in the new year.\n\nWe are here to help.", "audience": "landlords"}
	e.expect(401, "POST", "/admin/email/campaigns", "", body)
	e.expect(403, "POST", "/admin/email/campaigns", f.student, body)
	e.expect(422, "POST", "/admin/email/campaigns", f.admin, obj{"subject": "x", "body": "too short", "audience": "all"})
	e.expect(422, "POST", "/admin/email/campaigns", f.admin, obj{"subject": "Hello there", "body": strings.Repeat("a", 40), "audience": "nobody"})
	e.expect(422, "POST", "/admin/email/campaigns", f.admin, obj{"subject": "Hello there", "body": strings.Repeat("a", 40), "button": "Go", "button_url": "http://insecure.example"})
	c := e.expect(200, "POST", "/admin/email/campaigns", f.admin, body).(obj)
	cid := path("/admin/email/campaigns/%d", id(c))

	// a test goes only to the person who asked
	e.expect(200, "POST", cid+"/test", f.admin, nil)
	if len(e.mail.marketing) != 1 || e.mail.marketing[0].To != "boss@gmail.com" || !strings.HasPrefix(e.mail.marketing[0].Subject, "[Test]") {
		t.Fatalf("test email: %v", e.mail.marketing)
	}
	e.mail.marketing = nil

	// the dashboard shows how many people each group has
	info := e.expect(200, "GET", "/admin/email/campaigns", f.admin, nil).(obj)
	aud := info["audience"].(obj)
	if num(aud, "landlords") != 1 || num(aud, "agents") != 1 || num(aud, "students") < 1 || num(aud, "all") != num(aud, "landlords")+num(aud, "agents")+num(aud, "students") {
		t.Fatalf("audience counts: %v", aud)
	}

	e.expect(200, "POST", cid+"/send", f.admin, nil)
	e.expect(409, "POST", cid+"/send", f.admin, nil) // not twice
	e.expect(409, "PUT", cid, f.admin, body)         // a sent campaign cannot be edited
	e.api.SweepEmailCampaigns(ctx, time.Now())
	e.api.SweepEmailCampaigns(ctx, time.Now())
	if len(e.mail.marketing) != 1 || e.mail.marketing[0].To != "landlord@gmail.com" {
		t.Fatalf("landlords only: %v", e.mail.marketing)
	}
	if !strings.Contains(e.mail.marketing[0].Unsub, "/unsubscribe?u=") {
		t.Fatalf("no unsubscribe link: %q", e.mail.marketing[0].Unsub)
	}
	list0 := e.expect(200, "GET", "/admin/email/campaigns", f.admin, nil).(obj)["campaigns"].([]any)[0].(obj)
	if list0["status"] != "done" || num(list0, "sent") != 1 || num(list0, "total") != 1 {
		t.Fatalf("campaign after: %v", list0)
	}
	_ = agentID
}

// unsubPath turns the link inside an email into a path the test server answers.
func unsubPath(link string) string { return link[strings.Index(link, "/unsubscribe"):] }

func rawStatus(t *testing.T, e *env, method, p string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+"/api/v1"+p, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestUnsubscribeStopsMarketingAndCannotBeForged(t *testing.T) {
	f, _, _ := emailMarketingFixture(t)
	e := f.e
	ctx := context.Background()
	send := func(subject string) {
		c := e.expect(200, "POST", "/admin/email/campaigns", f.admin, obj{"subject": subject, "body": strings.Repeat("Find a home. ", 5), "audience": "students"}).(obj)
		e.expect(200, "POST", path("/admin/email/campaigns/%d/send", id(c)), f.admin, nil)
		e.api.SweepEmailCampaigns(ctx, time.Now())
		e.api.SweepEmailCampaigns(ctx, time.Now())
	}
	send("First hello")
	var link string
	for _, m := range e.mail.marketing {
		if m.To == "student@stateuniversity.edu" {
			link = m.Unsub
		}
	}
	if link == "" {
		t.Fatalf("student was not mailed: %v", e.mail.marketing)
	}
	e.mail.marketing = nil

	// a forged link does nothing
	forged := unsubPath(link)[:strings.Index(unsubPath(link), "&t=")] + "&t=00000000000000000000000000000000"
	if code, _ := rawStatus(t, e, "GET", forged); code != 400 {
		t.Fatalf("forged link: %d", code)
	}
	if e.count(`SELECT COUNT(*) FROM users WHERE marketing_opt_out = TRUE`) != 0 {
		t.Fatal("a forged link unsubscribed someone")
	}
	// the real link, opened in a browser, unsubscribes; the mail app's one-click POST does too
	if code, page := rawStatus(t, e, "GET", unsubPath(link)); code != 200 || !strings.Contains(page, "unsubscribed") {
		t.Fatalf("unsubscribe page: %d %q", code, page)
	}
	if e.count(`SELECT COUNT(*) FROM users WHERE marketing_opt_out = TRUE`) != 1 {
		t.Fatal("not unsubscribed")
	}
	if code, _ := rawStatus(t, e, "POST", unsubPath(link)); code != 204 {
		t.Fatalf("one-click: %d", code)
	}
	// nobody is left in the group, so a second campaign cannot even start
	c2 := e.expect(200, "POST", "/admin/email/campaigns", f.admin, obj{"subject": "Second hello", "body": strings.Repeat("Find a home. ", 5), "audience": "students"}).(obj)
	e.expect(422, "POST", path("/admin/email/campaigns/%d/send", id(c2)), f.admin, nil)
	for _, m := range e.mail.marketing {
		if m.To == "student@stateuniversity.edu" {
			t.Fatalf("unsubscribed person was mailed again: %v", m)
		}
	}
}

func TestMarketingEmailRespectsTheDailyLimitAndKeepsGoingTomorrow(t *testing.T) {
	e := newEnvWith(t, func(c *config.Settings) { c.MarketingEmailsPerDay = 3 })
	ctx := context.Background()
	admin, au := e.signup("boss@gmail.com")
	e.makeAdmin(id(au))
	for i := 0; i < 6; i++ {
		_, u := e.signup(strings.Repeat("s", i+1) + "x@campus.edu")
		e.verifyUser(id(u))
	}
	c := e.expect(200, "POST", "/admin/email/campaigns", admin, obj{"subject": "Hello students", "body": strings.Repeat("Find a home. ", 5), "audience": "students"}).(obj)
	e.expect(200, "POST", path("/admin/email/campaigns/%d/send", id(c)), admin, nil)
	now := time.Now()
	e.api.SweepEmailCampaigns(ctx, now)
	e.api.SweepEmailCampaigns(ctx, now)
	if len(e.mail.marketing) != 3 {
		t.Fatalf("daily limit of 3: sent %d", len(e.mail.marketing))
	}
	next := now.Add(25 * time.Hour) // the next day
	e.api.SweepEmailCampaigns(ctx, next)
	e.api.SweepEmailCampaigns(ctx, next)
	seen := map[string]bool{}
	for _, m := range e.mail.marketing {
		if seen[m.To] {
			t.Fatalf("mailed twice: %s", m.To)
		}
		seen[m.To] = true
	}
	if len(e.mail.marketing) != 6 {
		t.Fatalf("did not carry on the next day: %d", len(e.mail.marketing))
	}
}

func TestMarketingEmailFailureIsCountedAndDoesNotStopTheRest(t *testing.T) {
	f, _, _ := emailMarketingFixture(t)
	e := f.e
	e.mail.failMarketingTo = "student@stateuniversity.edu"
	_, u := e.signup("other@campus.edu")
	e.verifyUser(id(u))
	c := e.expect(200, "POST", "/admin/email/campaigns", f.admin, obj{"subject": "Hello students", "body": strings.Repeat("Find a home. ", 5), "audience": "students"}).(obj)
	cid := path("/admin/email/campaigns/%d", id(c))
	e.expect(200, "POST", cid+"/send", f.admin, nil)
	e.api.SweepEmailCampaigns(context.Background(), time.Now())
	e.api.SweepEmailCampaigns(context.Background(), time.Now())
	row := e.expect(200, "GET", "/admin/email/campaigns", f.admin, nil).(obj)["campaigns"].([]any)[0].(obj)
	if num(row, "failed") != 1 || num(row, "sent") < 1 || row["status"] != "done" {
		t.Fatalf("after a failure: %v", row)
	}
}

func TestAIEmailDraftNeedsAnIdeaAndStaff(t *testing.T) {
	f := newLandlordFixture(t)
	e := f.e
	e.ai.reply = `{"subject":"New year, new home","body":"Start 2027 in a place you love.\n\nLook early.","button":"Find a home"}`
	e.expect(403, "POST", "/admin/email/draft", f.student, obj{"idea": "a new year email for students"})
	e.expect(422, "POST", "/admin/email/draft", f.admin, obj{"idea": "short"})
	d := e.expect(200, "POST", "/admin/email/draft", f.admin, obj{"idea": "a new year email for students", "audience": "students"}).(obj)
	if d["subject"] != "New year, new home" || d["button"] != "Find a home" {
		t.Fatalf("draft: %v", d)
	}
}
