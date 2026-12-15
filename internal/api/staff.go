package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

type roleOut struct {
	staffRole
	Permissions []perm `json:"permissions"`
}

func rolesOut() []roleOut {
	out := make([]roleOut, len(staffRoles))
	for i, r := range staffRoles {
		out[i] = roleOut{r, r.perms}
	}
	return out
}

type staffMember struct {
	ID           int      `json:"id"`
	Name         string   `json:"name"`
	DisplayName  string   `json:"display_name"`
	Email        string   `json:"email"`
	Role         string   `json:"role"`
	IsAdmin      bool     `json:"is_admin"`
	IsSuspended  bool     `json:"is_suspended"`
	LastActiveAt *db.Time `json:"last_active_at"`
}

func toStaffMember(u model.User) staffMember {
	role := ""
	if r := roleOf(&u); r != nil {
		role = r.Key
	}
	return staffMember{u.ID, u.Name, u.DisplayName, u.Email, role, u.IsAdmin, u.IsSuspended, u.LastActiveAt}
}

// adminMe tells the dashboard who is signed in, their role and what they may do, so it shows only those pages.
func (s *Server) adminMe(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	role := roleOf(user)
	writeJSON(w, http.StatusOK, map[string]any{
		"id": user.ID, "name": user.Name, "email": user.Email,
		"role": role.Key, "role_name": role.Name, "permissions": role.perms,
	})
	return nil
}

func (s *Server) adminListStaff(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	users, err := store.Staff(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	staff := make([]staffMember, len(users))
	for i, u := range users {
		staff[i] = toStaffMember(u)
	}
	writeJSON(w, http.StatusOK, map[string]any{"staff": staff, "roles": rolesOut()})
	return nil
}

// adminSetStaffRole gives a person a role, changes it, or removes their staff access (role "").
// The person is found by id in the path; the dashboard looks them up by email first.
func (s *Server) adminSetStaffRole(w http.ResponseWriter, r *http.Request) error {
	owner, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	var p struct {
		Role string `json:"role"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	return s.changeStaffRole(w, r, owner, id, strings.TrimSpace(p.Role))
}

func (s *Server) changeStaffRole(w http.ResponseWriter, r *http.Request, owner *model.User, id int, role string) error {
	if role != "" && findRole(role) == nil {
		return httpErr(http.StatusBadRequest, "Unknown staff role")
	}
	if id == owner.ID {
		return httpErr(http.StatusBadRequest, "You can't change your own staff role. Ask another owner")
	}
	ctx := r.Context()
	target, err := store.UserByID(ctx, s.DB.Executor, id)
	if err != nil {
		return err
	}
	if target == nil {
		return httpErr(http.StatusNotFound, "User not found")
	}
	if role != "" && target.VerificationStatus != "verified" {
		return httpErr(http.StatusConflict, "They need to verify their email before they can be staff")
	}
	if role != "" && target.IsSuspended {
		return httpErr(http.StatusConflict, "Unsuspend this account before giving it a staff role")
	}
	if cur := roleOf(target); cur != nil && cur.Key == "owner" && role != "owner" {
		n, err := store.CountOwners(ctx, s.DB.Executor)
		if err != nil {
			return err
		}
		if n <= 1 {
			return httpErr(http.StatusConflict, "Cribby must always have at least one owner")
		}
	}
	if err := store.SetStaffRole(ctx, s.DB.Executor, id, role); err != nil {
		return err
	}
	if role == "" {
		if _, err := store.RevokeAllStaffSessions(ctx, s.DB.Executor, id); err != nil {
			return err
		}
	}
	if prev := roleOf(target); role != "" && (prev == nil || prev.Key != role) {
		s.welcomeStaff(ctx, target, findRole(role), prev != nil)
	} else if role == "" && prev != nil {
		s.notify("", id, "Your Cribby staff access has ended", "You can no longer sign in to the Cribby admin dashboard. Thank you for your help.", "")
	}
	updated, err := store.UserByID(ctx, s.DB.Executor, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toStaffMember(*updated))
	return nil
}

// adminStaffAudit is the staff activity log: who changed what, newest first.
func (s *Server) adminStaffAudit(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	staffID, _ := strconv.Atoi(r.URL.Query().Get("staff_id"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	entries, err := store.StaffAudit(r.Context(), s.DB.Executor, staffID, limit)
	if err != nil {
		return err
	}
	if entries == nil {
		entries = []store.StaffAuditEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
	return nil
}

// welcomeStaff tells a new (or re-roled) staff member by email and in their notification box.
func (s *Server) welcomeStaff(ctx context.Context, u *model.User, role *staffRole, changed bool) {
	if role == nil {
		return
	}
	first := strings.Fields(u.Name)
	name := "there"
	if len(first) > 0 {
		name = first[0]
	}
	title := "Welcome to the Cribby team, " + name + " 🎉"
	if changed {
		title = "Your Cribby staff role changed"
	}
	body := fmt.Sprintf("You are now %s. %s", role.Name, role.Description)
	s.notify("", u.ID, title, body+" Sign in at cribby.space and you will be taken straight to your dashboard.", "https://www.cribby.space/login")
	if u.Email == "" {
		return
	}
	intro := fmt.Sprintf("Hi %s, you have been given the %s role on Cribby. %s", name, role.Name, role.Description)
	steps := "Sign in at https://www.cribby.space/login with your usual Cribby email and password and you will be taken straight to your dashboard. " +
		"Never share your password, sign out on shared computers, and never ask students or landlords for money. " +
		"Questions? Reply to this email or talk to the owner."
	go func() {
		if err := s.rawMail().SendOrderUpdate(context.WithoutCancel(ctx), u.Email, title, intro, "Role: "+role.Name, steps); err != nil {
			s.log.Warn("staff welcome email", "err", err)
		}
	}()
}
