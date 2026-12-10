package api_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"campus-backend/internal/push"
)

type fakePush struct {
	mu   sync.Mutex
	sent []push.Message
	dead map[string]bool
}

func (f *fakePush) Send(_ context.Context, msgs []push.Message) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var dead []string
	for _, m := range msgs {
		if f.dead[m.To] {
			dead = append(dead, m.To)
			continue
		}
		f.sent = append(f.sent, m)
	}
	return dead, nil
}

func (f *fakePush) to(token string) []push.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []push.Message
	for _, m := range f.sent {
		if m.To == token {
			out = append(out, m)
		}
	}
	return out
}

func TestPushNotificationsReachThePhone(t *testing.T) {
	e := newEnv(t)
	poster, _ := e.signup("poster@gmail.com")
	phone := "ExponentPushToken[abc123]"

	e.expect(401, "POST", "/push-tokens", "", obj{"token": phone})
	e.expect(422, "POST", "/push-tokens", poster, obj{"token": "nonsense"})
	e.expect(204, "POST", "/push-tokens", poster, obj{"token": phone, "platform": "android"})

	lid := id(e.expect(201, "POST", "/listings", poster, apartment("Akoka self-contain")).(obj))
	adminTok, admin := e.signup("boss@gmail.com")
	e.makeAdmin(id(admin))
	e.expect(200, "PATCH", path("/admin/listings/%d/review", lid), adminTok, obj{"decision": "approve"})

	waitFor(t, func() bool { return len(e.push.to(phone)) == 1 })
	m := e.push.to(phone)[0]
	if m.Title != "Your home is live 🎉" || m.Data["url"] != path("/listing/%d", lid) {
		t.Fatalf("got %+v", m)
	}

	// Signing out removes the phone; nothing more arrives.
	e.expect(204, "POST", "/push-tokens/remove", "", obj{"token": phone})
	e.expect(200, "PATCH", path("/admin/listings/%d/review", lid), adminTok, obj{"decision": "reject", "note": "Add photos"})
	time.Sleep(100 * time.Millisecond)
	if n := len(e.push.to(phone)); n != 1 {
		t.Fatalf("removed phone still got %d", n)
	}
}

func TestDeadPushTokensAreDeleted(t *testing.T) {
	e := newEnv(t)
	poster, _ := e.signup("poster@gmail.com")
	phone := "ExponentPushToken[gone]"
	e.push.dead = map[string]bool{phone: true}
	e.expect(204, "POST", "/push-tokens", poster, obj{"token": phone})
	lid := id(e.expect(201, "POST", "/listings", poster, apartment("Room")).(obj))
	adminTok, admin := e.signup("boss@gmail.com")
	e.makeAdmin(id(admin))
	e.expect(200, "PATCH", path("/admin/listings/%d/review", lid), adminTok, obj{"decision": "approve"})
	waitFor(t, func() bool {
		var n int
		_ = e.db.QueryRow(context.Background(), `SELECT COUNT(*) FROM push_tokens`).Scan(&n)
		return n == 0
	})
}
