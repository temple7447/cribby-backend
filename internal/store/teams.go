package store

import (
	"context"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
)

// Renting teams: people who matched as roommates look for a home together and keep one shortlist.
// Someone can be invited to several teams but belongs to one (uq_rent_team_members_joined).

// TeamIDFor is the team the person has joined, or 0.
func TeamIDFor(ctx context.Context, ex db.Executor, userID int) (int, error) {
	var id int
	err := ex.QueryRow(ctx, `SELECT COALESCE(MAX(team_id), 0) FROM rent_team_members WHERE user_id = ? AND joined = ?`, userID, true).Scan(&id)
	return id, err
}

func CreateTeam(ctx context.Context, ex db.Executor, userID int) (int, error) {
	id, err := ex.InsertID(ctx, `INSERT INTO rent_teams (created_at) VALUES (?)`, db.Now())
	if err != nil {
		return 0, err
	}
	return id, AddTeamMember(ctx, ex, id, userID, true)
}

func AddTeamMember(ctx context.Context, ex db.Executor, teamID, userID int, joined bool) error {
	_, err := ex.Exec(ctx, `INSERT INTO rent_team_members (team_id, user_id, joined, created_at) VALUES (?,?,?,?)
		ON CONFLICT (team_id, user_id) DO NOTHING`, teamID, userID, joined, db.Now())
	return err
}

// TeamMembers lists who is in the team and who has been asked. viewerID marks the viewer.
func TeamMembers(ctx context.Context, ex db.Executor, teamID, viewerID int) ([]model.TeamMember, error) {
	return queryList(ctx, ex, func(s rowScanner) (model.TeamMember, error) {
		var m model.TeamMember
		var display, name string
		err := s.Scan(&m.UserID, &display, &name, &m.School, &m.Joined, &m.BudgetMax)
		m.FirstName, m.Me = firstName(display, name), m.UserID == viewerID
		return m, err
	}, `SELECT u.id, u.display_name, u.name, u.school, tm.joined, COALESCE(rp.budget_max, 0)
		FROM rent_team_members tm JOIN users u ON u.id = tm.user_id LEFT JOIN roommate_profiles rp ON rp.user_id = u.id
		WHERE tm.team_id = ? ORDER BY tm.joined DESC, tm.created_at, u.id`, teamID)
}

// TeamHomes is the shortlist: every live home somebody in the team wants, the most wanted first.
func TeamHomes(ctx context.Context, ex db.Executor, teamID, viewerID int) ([]model.TeamHome, error) {
	type like struct {
		listing, user int
		name          string
	}
	likes, err := queryList(ctx, ex, func(s rowScanner) (like, error) {
		var l like
		var display, name string
		err := s.Scan(&l.listing, &l.user, &display, &name)
		l.name = firstName(display, name)
		return l, err
	}, `SELECT h.listing_id, h.user_id, u.display_name, u.name FROM rent_team_homes h JOIN users u ON u.id = h.user_id
		WHERE h.team_id = ? ORDER BY h.created_at, h.user_id`, teamID)
	if err != nil {
		return nil, err
	}
	listings, err := queryList(ctx, ex, scanListing, `SELECT `+prefix("l", listingCols)+` FROM listings l
		JOIN (SELECT listing_id, COUNT(*) AS wants FROM rent_team_homes WHERE team_id = ? GROUP BY listing_id) h ON h.listing_id = l.id
		WHERE l.status = 'approved' ORDER BY h.wants DESC, l.id`, teamID)
	if err != nil {
		return nil, err
	}
	out := make([]model.TeamHome, len(listings))
	for i, l := range listings {
		out[i] = model.TeamHome{Listing: l, LikedBy: []string{}}
		for _, k := range likes {
			if k.listing == l.ID {
				out[i].LikedBy = append(out[i].LikedBy, k.name)
				out[i].Mine = out[i].Mine || k.user == viewerID
			}
		}
	}
	return out, nil
}

func AddTeamHome(ctx context.Context, ex db.Executor, teamID, listingID, userID int) error {
	_, err := ex.Exec(ctx, `INSERT INTO rent_team_homes (team_id, listing_id, user_id, created_at) VALUES (?,?,?,?)
		ON CONFLICT (team_id, listing_id, user_id) DO NOTHING`, teamID, listingID, userID, db.Now())
	return err
}

func RemoveTeamHome(ctx context.Context, ex db.Executor, teamID, listingID, userID int) error {
	_, err := ex.Exec(ctx, `DELETE FROM rent_team_homes WHERE team_id = ? AND listing_id = ? AND user_id = ?`, teamID, listingID, userID)
	return err
}

// TeamInvites lists teams waiting for this person's answer.
func TeamInvites(ctx context.Context, ex db.Executor, userID int) ([]model.TeamInvite, error) {
	ids, err := queryList(ctx, ex, func(s rowScanner) (int, error) {
		var id int
		err := s.Scan(&id)
		return id, err
	}, `SELECT team_id FROM rent_team_members WHERE user_id = ? AND joined = ? ORDER BY created_at DESC`, userID, false)
	if err != nil {
		return nil, err
	}
	out := []model.TeamInvite{}
	for _, id := range ids {
		members, err := TeamMembers(ctx, ex, id, userID)
		if err != nil {
			return nil, err
		}
		inv := model.TeamInvite{TeamID: id, Members: []string{}}
		for _, m := range members {
			if m.Joined {
				inv.Members = append(inv.Members, m.FirstName)
			}
		}
		if len(inv.Members) > 0 {
			out = append(out, inv)
		}
	}
	return out, nil
}

// AcceptTeamInvite reports whether there was an invite to accept.
func AcceptTeamInvite(ctx context.Context, ex db.Executor, teamID, userID int) (bool, error) {
	res, err := ex.Exec(ctx, `UPDATE rent_team_members SET joined = ? WHERE team_id = ? AND user_id = ? AND joined = ?`, true, teamID, userID, false)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RemoveTeamMember takes someone off a team (leaving, declining, or an invite withdrawn) with the homes they
// picked, and deletes the team once nobody is in it.
func RemoveTeamMember(ctx context.Context, ex db.Executor, teamID, userID int, joined bool) (bool, error) {
	found, err := deleteWhere(ctx, ex, `DELETE FROM rent_team_members WHERE team_id = ? AND user_id = ? AND joined = ?`, teamID, userID, joined)
	if err != nil || !found {
		return false, err
	}
	if _, err := ex.Exec(ctx, `DELETE FROM rent_team_homes WHERE team_id = ? AND user_id = ?`, teamID, userID); err != nil {
		return false, err
	}
	var left int
	if err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM rent_team_members WHERE team_id = ? AND joined = ?`, teamID, true).Scan(&left); err != nil || left > 0 {
		return true, err
	}
	for _, q := range []string{`DELETE FROM rent_team_members WHERE team_id = ?`, `DELETE FROM rent_team_homes WHERE team_id = ?`, `DELETE FROM rent_teams WHERE id = ?`} {
		if _, err := ex.Exec(ctx, q, teamID); err != nil {
			return false, err
		}
	}
	return true, nil
}
