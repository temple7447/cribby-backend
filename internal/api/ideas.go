package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"campus-backend/internal/db"
	"campus-backend/internal/store"
)

// The ideas list (owner only): a place to keep things we may build later, in order, and move along as they are
// shaped. The first time it is opened it holds the ideas we have talked about so far.

// seedBatch is a group of ideas added to the list once, the first time the list is opened after it was written.
// A batch is never added twice, so an idea the owner deleted or changed does not come back.
type seedBatch struct {
	name  string
	ideas []store.Idea
}

var seedBatches = []seedBatch{
	{"seed_ideas_2026_12", []store.Idea{
		{Title: "Notifications are back", Notes: "Removed in October. An app can't pull students back without them: a new item near you, a reply, or \"your friend rented, you earned\". Needed before most other ideas work.", Impact: 3, Effort: 2},
		{Title: "Marketplace as the weekly habit", Notes: "Housing is needed once or twice a year; students buy, sell and give things away all semester. Make \"Free near you\" and \"Moving out?\" the reason to open Cribby every week.", Impact: 3, Effort: 2},
		{Title: "Campus notices and events", Notes: "Official and student notices for one campus, so there is a reason to open the app daily.", Impact: 2, Effort: 3},
		{Title: "Lost and found", Notes: "Post and find lost items on campus. Small, useful, shareable on WhatsApp.", Impact: 2, Effort: 1},
		{Title: "Textbooks and past questions", Notes: "Buy, sell and swap textbooks and past questions by course and level. Fits the marketplace.", Impact: 2, Effort: 2},
		{Title: "Student deals from local vendors", Notes: "Discounts from food, laundry and print shops near campus. Vendors pay to be listed.", Impact: 2, Effort: 2},
		{Title: "Move-in and move-out checklist", Notes: "A checklist that ties together the visit checklist, the marketplace and booking.", Impact: 1, Effort: 1},
		{Title: "Spot-check hold on agent visit fees", Notes: "Randomly hold some agent visit fees until staff has checked the visit, so fake visits don't get paid.", Impact: 2, Effort: 2},
		{Title: "Room facts on listing cards", Notes: "Show bedrooms, bathrooms, who it fits and when it is free on the cards in search results.", Impact: 1, Effort: 1},
	}},
	{"seed_ideas_2026_12_22", []store.Idea{
		{Title: "Target visitors by time of day", Notes: "Use the busiest hours and the come-back numbers on the Visitors card to time posts, offers and push messages for the hour people are most active. Needs notifications back first.", Impact: 2, Effort: 2},
	}},
	// What students need every single day: reasons to open Cribby daily, not only when house hunting.
	{"seed_ideas_2026_12_22b", []store.Idea{
		{Title: "Light and water status by area", Notes: "Students report whether there is light and water in their area (a daily question in Nigeria that no app owns). Agents and renters already know their areas. Needs notifications back to alert people when light returns.", Impact: 3, Effort: 2},
		{Title: "Cheap food and services nearby", Notes: "Food, laundry, printing and repairs near campus, listed by vendors who pay to be shown. Extends the Nearby map we already have.", Impact: 2, Effort: 2},
		{Title: "Today on your campus screen", Notes: "One daily screen that mixes light and water status, cheap food nearby, free and for-sale items near you, lost and found and campus notices. Housing is why people install Cribby; this is why they open it every day. Build the parts above first, then bring them together.", Impact: 3, Effort: 3},
	}},
	{"seed_ideas_2026_12_22c", []store.Idea{
		{Title: "Student poll: what do students need every day", Notes: "A five-question poll sent through agents and group leaders on WhatsApp, to learn what students open their phone for before we build any daily feature. Questions are written; send it, collect the replies, then rank the daily-use ideas by what students actually said.", Impact: 3, Effort: 1},
	}},
}

// seedIdeasOnce adds every batch that has not been added yet. A batch and its record that it was added are saved
// together, so a failure part way leaves it to be tried again.
func (s *Server) seedIdeasOnce(ctx context.Context) error {
	for _, batch := range seedBatches {
		err := s.DB.InTx(ctx, func(tx db.Executor) error {
			if done, err := s.DB.MarkApplied(ctx, tx, batch.name); err != nil || done {
				return err
			}
			for _, i := range batch.ideas {
				i.Status = "idea"
				if _, err := store.AddIdea(ctx, tx, i); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

type ideaInput struct {
	Title  string  `json:"title"`
	Notes  *string `json:"notes"`
	Status string  `json:"status"`
	Impact *int    `json:"impact"`
	Effort *int    `json:"effort"`
}

func cleanRating(n int) int { return min(max(n, 0), 3) }

// adminIdeas: GET /admin/ideas
func (s *Server) adminIdeas(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	if err := s.seedIdeasOnce(ctx); err != nil {
		s.log.Warn("could not add the starter ideas", "err", err)
	}
	out, err := store.ListIdeas(ctx, ex)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// adminAddIdea: POST /admin/ideas {title, notes, status, impact, effort}
func (s *Server) adminAddIdea(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	var p ideaInput
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	title := strings.TrimSpace(p.Title)
	if title == "" || len([]rune(title)) > 160 {
		return httpErr(http.StatusUnprocessableEntity, "Give the idea a short title (160 characters max)")
	}
	in := store.Idea{Title: title, Status: "idea"}
	if p.Notes != nil {
		in.Notes = clipText(strings.TrimSpace(*p.Notes), 4000)
	}
	if p.Status != "" {
		if !slices.Contains(store.IdeaStatuses, p.Status) {
			return httpErr(http.StatusUnprocessableEntity, "Unknown status")
		}
		in.Status = p.Status
	}
	if p.Impact != nil {
		in.Impact = cleanRating(*p.Impact)
	}
	if p.Effort != nil {
		in.Effort = cleanRating(*p.Effort)
	}
	if _, err := store.AddIdea(r.Context(), s.DB.Executor, in); err != nil {
		return err
	}
	return s.adminIdeas(w, r)
}

// adminUpdateIdea: PATCH /admin/ideas/{id}. Send only what changes. {"move": "up"|"down"} reorders.
func (s *Server) adminUpdateIdea(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	var p struct {
		ideaInput
		Move string `json:"move"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	cur, err := store.IdeaByID(ctx, ex, id)
	if err != nil {
		return err
	}
	if cur == nil {
		return httpErr(http.StatusNotFound, "Idea not found")
	}
	if p.Move != "" {
		all, err := store.ListIdeas(ctx, ex)
		if err != nil {
			return err
		}
		// move among ideas that are in the same column
		var column []store.Idea
		for _, i := range all {
			if i.Status == cur.Status {
				column = append(column, i)
			}
		}
		at := slices.IndexFunc(column, func(i store.Idea) bool { return i.ID == cur.ID })
		to := at - 1
		if p.Move == "down" {
			to = at + 1
		}
		if at >= 0 && to >= 0 && to < len(column) {
			if err := store.SwapIdeaPositions(ctx, ex, column[at], column[to]); err != nil {
				return err
			}
		}
		return s.adminIdeas(w, r)
	}
	if t := strings.TrimSpace(p.Title); t != "" {
		if len([]rune(t)) > 160 {
			return httpErr(http.StatusUnprocessableEntity, "Title is too long (160 characters max)")
		}
		cur.Title = t
	}
	if p.Notes != nil {
		cur.Notes = clipText(strings.TrimSpace(*p.Notes), 4000)
	}
	if p.Status != "" {
		if !slices.Contains(store.IdeaStatuses, p.Status) {
			return httpErr(http.StatusUnprocessableEntity, "Unknown status")
		}
		cur.Status = p.Status
	}
	if p.Impact != nil {
		cur.Impact = cleanRating(*p.Impact)
	}
	if p.Effort != nil {
		cur.Effort = cleanRating(*p.Effort)
	}
	if err := store.SaveIdea(ctx, ex, *cur); err != nil {
		return err
	}
	return s.adminIdeas(w, r)
}

// adminDeleteIdea: DELETE /admin/ideas/{id}
func (s *Server) adminDeleteIdea(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "id")
	if err != nil {
		return err
	}
	if err := store.DeleteIdea(r.Context(), s.DB.Executor, id); err != nil {
		return err
	}
	return s.adminIdeas(w, r)
}
