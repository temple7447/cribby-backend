package api

import (
	"net/http"

	"campus-backend/internal/db"
	"campus-backend/internal/store"
)

// Agent areas: each agent covers one or more schools. A home belongs to the nearest school (within 15 km),
// so the agent for that school is the one who visits it and marks it Verified.

// adminSetAgentAreas: PUT /admin/agents/{user_id}/areas {school_ids: [..]} replaces the schools an agent covers.
func (s *Server) adminSetAgentAreas(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	var b struct {
		SchoolIDs []int `json:"school_ids"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	if len(b.SchoolIDs) > 20 {
		return httpErr(http.StatusUnprocessableEntity, "An agent can cover at most 20 schools")
	}
	ctx := r.Context()
	a, err := store.AgentByUser(ctx, s.DB.Executor, id)
	if err != nil {
		return err
	}
	if a == nil {
		return httpErr(http.StatusNotFound, "Agent not found")
	}
	for _, sid := range b.SchoolIDs {
		if sc, err := store.SchoolByID(ctx, s.DB.Executor, sid); err != nil {
			return err
		} else if sc == nil {
			return httpErr(http.StatusUnprocessableEntity, "One of those schools doesn't exist")
		}
	}
	if err := s.DB.InTx(ctx, func(tx db.Executor) error { return store.SetAgentAreas(ctx, tx, id, b.SchoolIDs) }); err != nil {
		return err
	}
	areas, err := store.AgentAreas(ctx, s.DB.Executor)
	if err != nil {
		return err
	}
	list := areas[id]
	if list == nil {
		list = []store.AreaRef{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"areas": list})
	return nil
}

// adminCoverage: GET /admin/agents/coverage — per school area: live homes, homes waiting for a visit, and who
// covers it. Areas with homes waiting and no agent come first: that's where to recruit.
func (s *Server) adminCoverage(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	out, err := store.Coverage(r.Context(), s.DB.Executor, db.Now())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// agentVisits: GET /agents/me/visits — live, unchecked homes in the areas this agent covers (not their own).
func (s *Server) agentVisits(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	a, err := store.AgentByUser(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	if a == nil || a.Status != "active" {
		return httpErr(http.StatusForbidden, "This is for active Cribby Agents")
	}
	allAreas, err := store.AgentAreas(ctx, ex)
	if err != nil {
		return err
	}
	mine := map[int]bool{}
	areas := allAreas[user.ID]
	for _, ar := range areas {
		mine[ar.ID] = true
	}
	homes, err := store.HomesNeedingAVisit(ctx, ex)
	if err != nil {
		return err
	}
	out := []store.VisitHome{}
	for _, h := range homes {
		if mine[h.AreaID] && (h.OwnerID == nil || *h.OwnerID != user.ID) {
			out = append(out, h)
		}
	}
	if areas == nil {
		areas = []store.AreaRef{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"areas": areas, "homes": out})
	return nil
}
