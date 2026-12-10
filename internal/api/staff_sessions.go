package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"campus-backend/internal/model"
	"campus-backend/internal/security"
	"campus-backend/internal/store"
)

// Staff sessions: after the normal sign-in, the admin dashboard opens a short staff session and sends it
// in the X-Staff-Session header. It ends after 12 hours, after 2 hours without use, on sign-out, or when
// the owner signs that person out everywhere. The 30-day app sign-in alone never opens the dashboard.

const (
	staffSessionHeader = "X-Staff-Session"
	staffSessionTTL    = 12 * time.Hour
	staffSessionIdle   = 2 * time.Hour
)

var errStaffSessionEnded = httpErr(http.StatusUnauthorized, "Your staff session has ended. Please sign in again")

// checkStaffSession validates the session header for a staff member. With staff sessions switched off
// (tests), a request without the header is let through.
func (s *Server) checkStaffSession(r *http.Request, user *model.User) error {
	raw := strings.TrimSpace(r.Header.Get(staffSessionHeader))
	if raw == "" {
		if s.cfg.StaffSessions {
			return errStaffSessionEnded
		}
		return nil
	}
	ctx := r.Context()
	sess, err := store.StaffSessionByHash(ctx, s.DB.Executor, security.HashCode(raw))
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if sess == nil || sess.UserID != user.ID || sess.Revoked || now.After(sess.ExpiresAt.Time) || now.Sub(sess.LastSeenAt.Time) > staffSessionIdle {
		return errStaffSessionEnded
	}
	if now.Sub(sess.LastSeenAt.Time) > time.Minute { // don't write on every click
		if err := store.TouchStaffSession(ctx, s.DB.Executor, sess.ID); err != nil {
			s.log.Warn("touching staff session failed", "err", err)
		}
	}
	return nil
}

func newSessionToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func deviceOf(r *http.Request) string {
	d := strings.TrimSpace(r.UserAgent())
	if d == "" {
		d = "Unknown device"
	}
	return clipText(d, 200)
}

// adminOpenSession: POST /admin/session. Needs the normal sign-in token of a staff member.
func (s *Server) adminOpenSession(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	role := roleOf(user)
	if role == nil {
		return httpErr(http.StatusForbidden, "Admin access required")
	}
	ctx := r.Context()
	device, ip := deviceOf(r), clipText(clientIP(r), 64)
	known, err := store.KnownStaffDevice(ctx, s.DB.Executor, user.ID, device)
	if err != nil {
		return err
	}
	token := newSessionToken()
	if _, err := store.CreateStaffSession(ctx, s.DB.Executor, user.ID, security.HashCode(token), device, ip, staffSessionTTL); err != nil {
		return err
	}
	if !known {
		s.alertNewStaffDevice(user, role.Name, device, ip)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session_token": token, "expires_at": time.Now().UTC().Add(staffSessionTTL), "idle_minutes": int(staffSessionIdle.Minutes()),
	})
	return nil
}

// alertNewStaffDevice emails the person and every owner when a staff account signs in from a new device.
func (s *Server) alertNewStaffDevice(user *model.User, roleName, device, ip string) {
	ctx := context.WithoutCancel(context.Background())
	to := map[string]bool{user.Email: true}
	if owners, err := store.OwnerEmails(ctx, s.DB.Executor); err == nil {
		for _, e := range owners {
			to[e] = true
		}
	}
	when := time.Now().In(time.FixedZone("WAT", 3600)).Format("2 Jan 2006, 3:04 pm")
	item := fmt.Sprintf("%s (%s) · %s", user.Name, roleName, user.Email)
	callout := fmt.Sprintf("Device: %s\nIP address: %s\nTime: %s (Nigeria time)\n\nIf this wasn't them, open Staff & roles in the admin dashboard and choose Sign out everywhere, then change the password.", device, ip, when)
	for addr := range to {
		go func(addr string) {
			if err := s.mail.SendOrderUpdate(ctx, addr, "New staff sign-in to Cribby Admin",
				"A Cribby staff account just signed in to the admin dashboard from a device it hasn't used before.", item, callout); err != nil {
				s.log.Warn("staff sign-in alert failed", "err", err)
			}
		}(addr)
	}
}

// adminCloseSession: POST /admin/session/logout — ends the session making the request.
func (s *Server) adminCloseSession(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	raw := strings.TrimSpace(r.Header.Get(staffSessionHeader))
	if raw != "" {
		sess, err := store.StaffSessionByHash(r.Context(), s.DB.Executor, security.HashCode(raw))
		if err != nil {
			return err
		}
		if sess != nil && sess.UserID == user.ID {
			if err := store.RevokeStaffSession(r.Context(), s.DB.Executor, sess.ID); err != nil {
				return err
			}
		}
	}
	noContent(w)
	return nil
}

// adminMySessions: GET /admin/sessions — where I'm signed in.
func (s *Server) adminMySessions(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	return s.writeSessions(w, r, user.ID)
}

func (s *Server) writeSessions(w http.ResponseWriter, r *http.Request, userID int) error {
	list, err := store.StaffSessions(r.Context(), s.DB.Executor, userID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	type out struct {
		store.StaffSession
		Active bool `json:"active"`
	}
	res := make([]out, 0, len(list))
	for _, x := range list {
		res = append(res, out{x, !x.Revoked && now.Before(x.ExpiresAt.Time) && now.Sub(x.LastSeenAt.Time) <= staffSessionIdle})
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

// adminLogoutEverywhere: POST /admin/sessions/logout-all — ends all my sessions, this one included.
func (s *Server) adminLogoutEverywhere(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	n, err := store.RevokeAllStaffSessions(r.Context(), s.DB.Executor, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ended": n})
	return nil
}

// adminLogoutStaff: POST /admin/staff/{user_id}/logout-all — the owner ends someone's sessions at once,
// e.g. after a lost phone. Their next dashboard request asks them to sign in again.
func (s *Server) adminLogoutStaff(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	target, err := store.UserByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	if target == nil {
		return httpErr(http.StatusNotFound, "User not found")
	}
	n, err := store.RevokeAllStaffSessions(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ended": n})
	return nil
}

// adminStaffSessions: GET /admin/staff/{user_id}/sessions — the owner sees where someone is signed in.
func (s *Server) adminStaffSessions(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	return s.writeSessions(w, r, id)
}
