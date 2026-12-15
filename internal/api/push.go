package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"campus-backend/internal/email"
	"campus-backend/internal/model"
	"campus-backend/internal/push"
	"campus-backend/internal/store"
)

// WithPush swaps the push sender (tests use a fake).
func (s *Server) WithPush(p push.Sender) *Server {
	s.push = p
	return s
}

// registerPushToken: POST /push-tokens {token, platform} — this phone should get the signed-in user's notifications.
func (s *Server) registerPushToken(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	var b struct {
		Token    string `json:"token"`
		Platform string `json:"platform"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	if !push.IsExpoToken(b.Token) {
		return httpErr(422, "Not a valid push token")
	}
	platform := b.Platform
	if platform != "ios" && platform != "android" {
		platform = "other"
	}
	if err := store.SavePushToken(r.Context(), s.DB.Executor, user.ID, b.Token, platform); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// removePushToken: POST /push-tokens/remove {token} — on sign-out, so the phone stops getting this account's alerts.
// It needs no sign-in: knowing the token is enough, and it can only switch notifications off.
func (s *Server) removePushToken(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Token string `json:"token"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	if push.IsExpoToken(b.Token) {
		if err := store.DeletePushToken(r.Context(), s.DB.Executor, b.Token); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// notify sends a push to every phone of the person with this email (or user id), in the background.
func (s *Server) notify(toEmail string, userID int, title, body, url string) {
	ctx := context.WithoutCancel(context.Background())
	var u *model.User
	if userID > 0 {
		u, _ = store.UserByID(ctx, s.DB.Executor, userID)
	} else if toEmail != "" {
		u, _ = store.UserByEmail(ctx, s.DB.Executor, toEmail)
	}
	// Chat messages carry other people's words and have their own inbox: never rewritten or copied.
	chat := strings.Contains(url, "messages") || strings.Contains(url, "inbox")
	deliver := func(title, body string, save bool) {
		if save && u != nil && !chat {
			if err := store.AddNotification(ctx, s.DB.Executor, u.ID, clip(title, 120), clip(body, 400), url); err != nil {
				s.log.Warn("save notification", "err", err)
			}
		}
		if s.push == nil {
			return
		}
		ex := s.DB.Executor
		var tokens []string
		var err error
		if u != nil {
			tokens, err = store.PushTokensForUser(ctx, ex, u.ID)
		} else {
			tokens, err = store.PushTokensForEmail(ctx, ex, toEmail)
		}
		if err != nil || len(tokens) == 0 {
			return
		}
		msgs := make([]push.Message, 0, len(tokens))
		for _, t := range tokens {
			msgs = append(msgs, push.Message{To: t, Title: clip(title, 80), Body: clip(body, 180), Data: map[string]any{"url": url}})
		}
		dead, err := s.push.Send(ctx, msgs)
		if err != nil {
			s.log.Warn("push failed", "err", err)
		}
		for _, t := range dead {
			_ = store.DeletePushToken(ctx, ex, t)
		}
	}
	if s.cfg.PersonalMessages && !chat && u != nil {
		// The AI takes a few seconds, so write it in the background; the original is the fallback.
		go func() {
			t, b := s.personalize(ctx, u, title, body)
			deliver(t, b, true)
		}()
		return
	}
	if u != nil && !chat {
		if err := store.AddNotification(ctx, s.DB.Executor, u.ID, clip(title, 120), clip(body, 400), url); err != nil {
			s.log.Warn("save notification", "err", err)
		}
	}
	if s.push == nil {
		return
	}
	go func() { deliver(title, body, false) }()
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// pushingMailer sends each user-facing email as usual and also a phone notification for it.
type pushingMailer struct {
	email.Sender
	s *Server
}

func (m pushingMailer) SendBookingDecision(ctx context.Context, to, listingTitle, status string) error {
	word := map[string]string{"approved": "approved 🎉", "rejected": "declined", "canceled": "canceled"}[status]
	if word == "" {
		word = status
	}
	m.s.notify(to, 0, "Booking "+word, "Your booking for "+listingTitle+" was "+word+".", "/(tabs)/profile")
	return m.Sender.SendBookingDecision(ctx, to, listingTitle, status)
}

func (m pushingMailer) SendOwnerBookingRequest(ctx context.Context, to, studentName, listingTitle, moveIn string) error {
	m.s.notify(to, 0, "New booking request", fmt.Sprintf("%s wants to book %s.", studentName, listingTitle), "/owner/requests")
	return m.Sender.SendOwnerBookingRequest(ctx, to, studentName, listingTitle, moveIn)
}

func (m pushingMailer) SendNewMessage(ctx context.Context, to, fromName, listingTitle, preview string, toLandlord bool) error {
	url := "/(tabs)/messages"
	if toLandlord {
		url = "/owner/inbox"
	}
	m.s.notify(to, 0, fromName, preview, url)
	return m.Sender.SendNewMessage(ctx, to, fromName, listingTitle, preview, toLandlord)
}

func (m pushingMailer) SendRoommateMessage(ctx context.Context, to, fromName, preview string) error {
	m.s.notify(to, 0, fromName, preview, "/(tabs)/messages")
	return m.Sender.SendRoommateMessage(ctx, to, fromName, preview)
}

func (m pushingMailer) SendLandlordVerification(ctx context.Context, to string, approved bool, note string) error {
	if approved {
		m.s.notify(to, 0, "You're verified ✓", "Your homes now show the verified badge.", "/(tabs)/profile")
	} else {
		m.s.notify(to, 0, "ID check needs another look", note, "/owner/verify")
	}
	return m.Sender.SendLandlordVerification(ctx, to, approved, note)
}

func (m pushingMailer) SendOrderUpdate(ctx context.Context, to, title, intro, item, callout string) error {
	m.s.notify(to, 0, title, item, "/orders")
	return m.Sender.SendOrderUpdate(ctx, to, title, intro, item, callout)
}

func (m pushingMailer) SendSearchAlert(ctx context.Context, to, searchName string, titles []string, total int) error {
	m.s.notify(to, 0, "New homes for “"+searchName+"”", fmt.Sprintf("%d new home(s) match your saved search.", total), "/saved-searches")
	return m.Sender.SendSearchAlert(ctx, to, searchName, titles, total)
}

// myNotifications: GET /notifications — the signed-in person's notification box.
func (s *Server) myNotifications(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	list, unread, err := store.Notifications(r.Context(), s.DB.Executor, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "unread": unread})
	return nil
}

// readNotifications: POST /notifications/read — mark everything as read.
func (s *Server) readNotifications(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	if err := store.MarkNotificationsRead(r.Context(), s.DB.Executor, user.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// rawMail sends email without the automatic phone notification, for callers that send their own.
func (s *Server) rawMail() email.Sender {
	if pm, ok := s.mail.(pushingMailer); ok {
		return pm.Sender
	}
	return s.mail
}
