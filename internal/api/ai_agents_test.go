package api_test

import (
	"context"
	"testing"
	"time"
)

func TestSupportChatForGuestsWithHandoff(t *testing.T) {
	e := newEnv(t)
	e.ai.reply = "Sorry that happened. Please contact the team on the Support page. [[staff]]"
	out := e.expect(200, "POST", "/support/chat", "", obj{"messages": []obj{{"role": "user", "content": "I paid a fake agent"}}}).(obj)
	if out["handoff"] != true || out["reply"] != "Sorry that happened. Please contact the team on the Support page." {
		t.Fatalf("got %v", out)
	}
	e.ai.reply = "Browse homes at www.cribby.space/listings."
	out = e.expect(200, "POST", "/support/chat", "", obj{"messages": []obj{{"role": "user", "content": "how do I find a room"}}}).(obj)
	if out["handoff"] != false {
		t.Fatalf("got %v", out)
	}
	e.expect(422, "POST", "/support/chat", "", obj{"messages": []obj{}})
}

func TestWeeklyPostsOnDemandAndByEmail(t *testing.T) {
	e := newEnv(t)
	student, _ := e.signup("student@gmail.com")
	owner, me := e.signup("owner@gmail.com")
	e.makeAdmin(int(me["id"].(float64)))
	e.ai.reply = `{"posts":[{"platform":"whatsapp","title":"Scam tip","text":"Never pay before you see 👉 www.cribby.space/scams"}]}`
	e.expect(403, "POST", "/admin/ai/weekly-posts", student, nil)
	out := e.expect(200, "POST", "/admin/ai/weekly-posts", owner, nil).(obj)
	if len(list(out["posts"])) != 1 {
		t.Fatalf("got %v", out)
	}
	monday := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
	e.api.SendWeeklyPosts(context.Background(), monday)
	e.api.SendWeeklyPosts(context.Background(), monday) // once per week only
	if got := e.mail.countTo("owner@gmail.com"); got != 1 {
		t.Fatalf("owner should get 1 email, got %d", got)
	}
	if e.mail.countTo("student@gmail.com") != 0 {
		t.Fatal("students must not get the posts")
	}
}

func TestWeeklyPostsRetryOnceOnABadAnswer(t *testing.T) {
	e := newEnv(t)
	owner, me := e.signup("owner@gmail.com")
	e.makeAdmin(int(me["id"].(float64)))
	good := `{"posts":[{"platform":"x","title":"Tip","text":"Never pay before you see www.cribby.space"}]}`

	// A cut-off first answer, then a good one: the owner gets posts and never sees the failure.
	e.ai.replies = []string{`{"posts":[{"platform":"x","title":"Ti`, good}
	out := e.expect(200, "POST", "/admin/ai/weekly-posts", owner, nil).(obj)
	if len(list(out["posts"])) != 1 || e.ai.calls != 2 {
		t.Fatalf("got %v after %d calls", out, e.ai.calls)
	}

	// Two bad answers: one clear error, after exactly two tries.
	e.ai.calls = 0
	e.ai.replies = []string{"nope", "still nope"}
	e.expect(502, "POST", "/admin/ai/weekly-posts", owner, nil)
	if e.ai.calls != 2 {
		t.Fatalf("expected 2 tries, got %d", e.ai.calls)
	}
}
