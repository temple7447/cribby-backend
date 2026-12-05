package api

import (
	"context"
	"net/http"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

// Renting teams. You can only invite someone you already have a roommate chat with, and they must accept.

const maxTeamSize = 6 // members and open invites together

func (s *Server) respondTeam(w http.ResponseWriter, r *http.Request, user *model.User) error {
	ctx, ex := r.Context(), s.DB.Executor
	out := struct {
		Team    *model.Team        `json:"team"`
		Invites []model.TeamInvite `json:"invites"`
	}{}
	var err error
	if out.Invites, err = store.TeamInvites(ctx, ex, user.ID); err != nil {
		return err
	}
	id, err := store.TeamIDFor(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	if id != 0 {
		t := &model.Team{ID: id}
		if t.Members, err = store.TeamMembers(ctx, ex, id, user.ID); err != nil {
			return err
		}
		if t.Homes, err = store.TeamHomes(ctx, ex, id, user.ID); err != nil {
			return err
		}
		for _, m := range t.Members {
			if m.Joined && m.BudgetMax > 0 && (t.MaxPrice == 0 || m.BudgetMax < t.MaxPrice) {
				t.MaxPrice = m.BudgetMax
			}
		}
		out.Team = t
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) getTeam(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	return s.respondTeam(w, r, user)
}

// inviteToTeam: POST /team/invites. Starts a team if the person isn't in one yet.
func (s *Server) inviteToTeam(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	var p struct {
		UserID int `json:"user_id" validate:"required"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	ctx := r.Context()
	if p.UserID == user.ID {
		return httpErr(http.StatusBadRequest, "You can't invite yourself")
	}
	if err := s.rejectIfBlocked(ctx, user.ID, p.UserID); err != nil {
		return err
	}
	chat, err := store.RoommateChatBetween(ctx, s.DB.Executor, user.ID, p.UserID)
	if err != nil {
		return err
	}
	if chat == 0 {
		return httpErr(http.StatusForbidden, "Chat with them first, then invite them")
	}
	invited := false
	err = s.DB.InTx(ctx, func(tx db.Executor) error {
		team, err := store.TeamIDFor(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		if team == 0 {
			if team, err = store.CreateTeam(ctx, tx, user.ID); err != nil {
				return err
			}
		}
		members, err := store.TeamMembers(ctx, tx, team, user.ID)
		if err != nil {
			return err
		}
		for _, m := range members {
			if m.UserID == p.UserID {
				return nil // already asked, or already in
			}
		}
		if len(members) >= maxTeamSize {
			return httpErr(http.StatusConflict, "A team can have up to "+itoa(maxTeamSize)+" people")
		}
		invited = true
		return store.AddTeamMember(ctx, tx, team, p.UserID, false)
	})
	if err != nil {
		return err
	}
	if invited {
		s.sayInChat(ctx, chat, store.FirstName(user)+" wants to look for a home together. Open Profile, then My renting team, to answer.")
	}
	return s.respondTeam(w, r, user)
}

// sayInChat leaves a note both people see. Failing to is not worth undoing anything.
func (s *Server) sayInChat(ctx context.Context, conversationID int, text string) {
	if _, err := store.AddMessage(ctx, s.DB.Executor, conversationID, "system", text); err != nil {
		s.log.Warn("chat note not saved", "conversation", conversationID, "err", err)
	}
}

func (s *Server) acceptTeamInvite(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	team, err := pathInt(r, "team_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = s.DB.InTx(ctx, func(tx db.Executor) error {
		if current, err := store.TeamIDFor(ctx, tx, user.ID); err != nil {
			return err
		} else if current == team {
			return nil
		} else if current != 0 {
			members, err := store.TeamMembers(ctx, tx, current, user.ID)
			if err != nil {
				return err
			}
			for _, m := range members {
				if m.Joined && !m.Me {
					return httpErr(http.StatusConflict, "Leave the team you're in first")
				}
			}
			// Alone in a team they started (say, both invited each other): just move over.
			if _, err := store.RemoveTeamMember(ctx, tx, current, user.ID, true); err != nil {
				return err
			}
		}
		found, err := store.AcceptTeamInvite(ctx, tx, team, user.ID)
		if err == nil && !found {
			err = httpErr(http.StatusNotFound, "This invite is no longer open")
		}
		return err
	})
	if err != nil {
		return err
	}
	return s.respondTeam(w, r, user)
}

func (s *Server) declineTeamInvite(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	team, err := pathInt(r, "team_id")
	if err != nil {
		return err
	}
	return s.dropTeamMember(w, r, user, team, user.ID, false)
}

func (s *Server) leaveTeam(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	team, err := store.TeamIDFor(r.Context(), s.DB.Executor, user.ID)
	if err != nil {
		return err
	}
	return s.dropTeamMember(w, r, user, team, user.ID, true)
}

// withdrawTeamInvite: anyone in the team can take back an unanswered invite. Nobody can remove someone who joined.
func (s *Server) withdrawTeamInvite(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	who, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	team, err := store.TeamIDFor(r.Context(), s.DB.Executor, user.ID)
	if err != nil {
		return err
	}
	return s.dropTeamMember(w, r, user, team, who, false)
}

func (s *Server) dropTeamMember(w http.ResponseWriter, r *http.Request, user *model.User, team, who int, joined bool) error {
	ctx := r.Context()
	err := s.DB.InTx(ctx, func(tx db.Executor) error {
		_, err := store.RemoveTeamMember(ctx, tx, team, who, joined)
		return err
	})
	if err != nil {
		return err
	}
	return s.respondTeam(w, r, user)
}

// teamHome handles PUT and DELETE /team/homes/{listing_id}: say you want a home, or take that back.
func (s *Server) teamHome(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	listing, err := pathInt(r, "listing_id")
	if err != nil {
		return err
	}
	ctx, ex := r.Context(), s.DB.Executor
	team, err := store.TeamIDFor(ctx, ex, user.ID)
	if err != nil {
		return err
	}
	if team == 0 {
		return httpErr(http.StatusConflict, "You're not in a renting team yet")
	}
	if r.Method == http.MethodDelete {
		err = store.RemoveTeamHome(ctx, ex, team, listing, user.ID)
	} else {
		l, lerr := store.ListingByID(ctx, ex, listing)
		if lerr != nil {
			return lerr
		}
		if l == nil || l.Status != model.ListingApproved {
			return httpErr(http.StatusNotFound, "Listing not found")
		}
		err = store.AddTeamHome(ctx, ex, team, listing, user.ID)
	}
	if err != nil {
		return err
	}
	return s.respondTeam(w, r, user)
}
