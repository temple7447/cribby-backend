package api

import (
	"net/http"
	"strings"

	"campus-backend/internal/store"
)

// Success stories: students who found a home or a roommate tell others, in a few lines. Nothing is public until
// an admin approves it, and only the first name and campus are shown.

const maxOpenStories = 2

func (s *Server) listStories(w http.ResponseWriter, r *http.Request) error {
	rows, err := store.ListStories(r.Context(), s.DB.Executor, "approved", 20)
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].Email = ""
	}
	writeJSON(w, http.StatusOK, rows)
	return nil
}

func (s *Server) createStory(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	var p struct {
		Kind   string `json:"kind" validate:"required,oneof=home|roommate"`
		Campus string `json:"campus"`
		Body   string `json:"body" validate:"required"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	campus, body := strings.TrimSpace(p.Campus), strings.TrimSpace(p.Body)
	if n := len([]rune(body)); n < 20 || n > 500 {
		return httpErr(http.StatusUnprocessableEntity, "Write between 20 and 500 characters")
	}
	if len([]rune(campus)) > 120 {
		return httpErr(http.StatusUnprocessableEntity, "The campus name is too long")
	}
	ctx, ex := r.Context(), s.DB.Executor
	if n, err := store.CountOpenStories(ctx, ex, user.ID); err != nil {
		return err
	} else if n >= maxOpenStories {
		return httpErr(http.StatusConflict, "You've already shared your story. Thank you!")
	}
	id, err := store.CreateStory(ctx, ex, user.ID, p.Kind, campus, body)
	if err != nil {
		return err
	}
	st, err := store.StoryByID(ctx, ex, id)
	if err != nil {
		return err
	}
	st.Email = ""
	writeJSON(w, http.StatusCreated, st)
	return nil
}

func (s *Server) adminStories(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	status := newQuery(r).str("status")
	if status == "" {
		status = "pending"
	}
	if status != "pending" && status != "approved" && status != "rejected" {
		return httpErr(http.StatusUnprocessableEntity, "status must be pending, approved or rejected")
	}
	rows, err := store.ListStories(r.Context(), s.DB.Executor, status, 200)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, rows)
	return nil
}

func (s *Server) adminDecideStory(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "story_id")
	if err != nil {
		return err
	}
	var p struct {
		Decision string `json:"decision" validate:"required,oneof=approve|reject"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	status := "rejected"
	if p.Decision == "approve" {
		status = "approved"
	}
	found, err := store.SetStoryStatus(r.Context(), s.DB.Executor, id, status)
	if err != nil {
		return err
	}
	if !found {
		return httpErr(http.StatusNotFound, "Story not found")
	}
	noContent(w)
	return nil
}

func (s *Server) adminDeleteStory(w http.ResponseWriter, r *http.Request) error {
	return s.simpleErase(w, r, "story_id", func(id int) (bool, error) { return store.DeleteStory(r.Context(), s.DB.Executor, id) })
}
