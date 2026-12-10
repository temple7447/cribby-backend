package api_test

import (
	"context"
	"testing"
	"time"
)

func TestWeeklyReportAndSummary(t *testing.T) {
	e := newEnv(t)
	owner, me := e.signup("owner@gmail.com")
	e.makeAdmin(int(me["id"].(float64)))
	student, _ := e.signup("student@gmail.com")

	e.expect(403, "GET", "/admin/reports/weekly", student, nil)
	d := e.expect(200, "GET", "/admin/reports/weekly?weeks=4", owner, nil).(obj)
	weeks := d["weeks"].([]any)
	if len(weeks) != 4 {
		t.Fatalf("want 4 weeks, got %d", len(weeks))
	}
	if n := weeks[3].(obj)["signups"].(float64); n != 2 {
		t.Fatalf("this week should have 2 sign-ups, got %v", n)
	}

	// The summary covers last week and goes out once, to the owner only.
	nextMonday := time.Now().UTC().AddDate(0, 0, 7)
	e.api.SendWeeklySummary(context.Background(), nextMonday)
	e.api.SendWeeklySummary(context.Background(), nextMonday)
	if got := e.mail.countTo("owner@gmail.com"); got != 1 {
		t.Fatalf("owner should get 1 summary, got %d", got)
	}
	if e.mail.countTo("student@gmail.com") != 0 {
		t.Fatal("students must not get the summary")
	}
}
