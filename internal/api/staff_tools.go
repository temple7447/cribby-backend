package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"campus-backend/internal/store"
)

// noteTargets maps what a note can be on to the permission needed to read and write notes there.
var noteTargets = map[string]perm{"user": PermUsersView, "listing": PermListings}

// adminNotes: GET /admin/notes?type=user&id=5 — the private staff notes on a user or home, newest first.
func (s *Server) adminNotes(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	q := newQuery(r)
	typ := q.str("type")
	id := q.optInt("id")
	if err := q.err(); err != nil {
		return err
	}
	need, ok := noteTargets[typ]
	if !ok || id == nil {
		return httpErr(422, "type must be user or listing, and id is required")
	}
	if !can(user, need) {
		return httpErr(403, "You don't have access to these notes")
	}
	list, err := store.StaffNotes(r.Context(), s.DB.Executor, typ, *id)
	if err != nil {
		return err
	}
	if list == nil {
		list = []store.StaffNote{}
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

// adminAddNote: POST /admin/notes {target_type, target_id, body}.
func (s *Server) adminAddNote(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	var b struct {
		TargetType string `json:"target_type"`
		TargetID   int    `json:"target_id"`
		Body       string `json:"body"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	need, ok := noteTargets[b.TargetType]
	if !ok || b.TargetID <= 0 {
		return httpErr(422, "target_type must be user or listing")
	}
	if !can(user, need) {
		return httpErr(403, "You don't have access to these notes")
	}
	body := strings.TrimSpace(b.Body)
	if body == "" || utf8.RuneCountInString(body) > 2000 {
		return httpErr(422, "Write a note of up to 2000 characters")
	}
	id, err := store.AddStaffNote(r.Context(), s.DB.Executor, b.TargetType, b.TargetID, user.ID, body)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

// adminDeleteNote: DELETE /admin/notes/{note_id} — by the person who wrote it, or an owner.
func (s *Server) adminDeleteNote(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "note_id")
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	author, found, err := store.StaffNoteAuthor(ctx, ex, id)
	if err != nil {
		return err
	}
	if !found {
		return httpErr(404, "Note not found")
	}
	if author != user.ID && !can(user, PermStaff) {
		return httpErr(403, "Only the person who wrote it or an owner can delete this note")
	}
	if err := store.DeleteStaffNote(ctx, ex, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// adminTemplates: GET /admin/templates — saved replies the whole team shares.
func (s *Server) adminTemplates(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	list, err := store.ReplyTemplates(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	if list == nil {
		list = []store.ReplyTemplate{}
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

// adminAddTemplate: POST /admin/templates {title, body}.
func (s *Server) adminAddTemplate(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	var b struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	title, body := strings.TrimSpace(b.Title), strings.TrimSpace(b.Body)
	if title == "" || utf8.RuneCountInString(title) > 80 || body == "" || utf8.RuneCountInString(body) > 2000 {
		return httpErr(422, "Give it a title (up to 80 characters) and a message (up to 2000)")
	}
	id, err := store.AddReplyTemplate(r.Context(), s.DB.Executor, title, body, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

// adminDeleteTemplate: DELETE /admin/templates/{template_id} — by its author or an owner.
func (s *Server) adminDeleteTemplate(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "template_id")
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	author, found, err := store.ReplyTemplateAuthor(ctx, ex, id)
	if err != nil {
		return err
	}
	if !found {
		return httpErr(404, "Template not found")
	}
	if author != user.ID && !can(user, PermStaff) {
		return httpErr(403, "Only the person who made it or an owner can delete this template")
	}
	if err := store.DeleteReplyTemplate(ctx, ex, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// adminCounts: GET /admin/counts — how many things wait in each queue, only for queues this person can open.
func (s *Server) adminCounts(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	c, err := store.CountStaffQueues(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	out := map[string]int{}
	add := func(p perm, key string, n int) {
		if can(user, p) {
			out[key] = n
		}
	}
	add(PermListings, "/listings/review", c.ListingReview)
	add(PermListings, "/bookings", c.Bookings)
	add(PermModeration, "/reports", c.Reports)
	add(PermUsersManage, "/landlords", c.LandlordIDs)
	add(PermUsersManage, "/students", c.StudentIDs)
	add(PermFinanceView, "/orders", c.Disputes)
	add(PermFinanceView, "/payouts", c.Payouts)
	add(PermMarketingView, "/agents", c.AgentApps)
	writeJSON(w, http.StatusOK, out)
	return nil
}
