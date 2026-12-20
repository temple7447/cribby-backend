package store

import (
	"context"
	"sort"

	"campus-backend/internal/db"
	"campus-backend/internal/geo"
	"campus-backend/internal/model"
)

// AreaRadiusKM is how far a home can be from a school and still count as that school's area.
const AreaRadiusKM = 15.0

// AreaRef is a school an agent covers.
type AreaRef struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Town string `json:"town"`
}

// SetAgentAreas replaces the schools an agent covers.
func SetAgentAreas(ctx context.Context, tx db.Executor, agentID int, schoolIDs []int) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agent_areas WHERE agent_id = ?`, agentID); err != nil {
		return err
	}
	seen := map[int]bool{}
	for _, id := range schoolIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, err := tx.Exec(ctx, `INSERT INTO agent_areas (agent_id, school_id, created_at) VALUES (?,?,?)`, agentID, id, db.Now()); err != nil {
			return err
		}
	}
	return nil
}

// AgentAreas returns the schools each given agent covers (all agents when ids is empty).
func AgentAreas(ctx context.Context, ex db.Executor) (map[int][]AreaRef, error) {
	rows, err := queryList(ctx, ex, func(s rowScanner) (struct {
		Agent int
		Ref   AreaRef
	}, error) {
		var r struct {
			Agent int
			Ref   AreaRef
		}
		err := s.Scan(&r.Agent, &r.Ref.ID, &r.Ref.Name, &r.Ref.Town)
		return r, err
	}, `SELECT aa.agent_id, s.id, s.name, s.town FROM agent_areas aa JOIN schools s ON s.id = aa.school_id ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	out := map[int][]AreaRef{}
	for _, r := range rows {
		out[r.Agent] = append(out[r.Agent], r.Ref)
	}
	return out, nil
}

// ActiveAgentsBySchool maps a school to the ids of the active agents who cover it.
func ActiveAgentsBySchool(ctx context.Context, ex db.Executor) (map[int][]int, error) {
	rows, err := queryList(ctx, ex, func(s rowScanner) ([2]int, error) {
		var r [2]int
		err := s.Scan(&r[0], &r[1])
		return r, err
	}, `SELECT aa.school_id, aa.agent_id FROM agent_areas aa JOIN agents a ON a.user_id = aa.agent_id WHERE a.status = 'active'`)
	if err != nil {
		return nil, err
	}
	out := map[int][]int{}
	for _, r := range rows {
		out[r[0]] = append(out[r[0]], r[1])
	}
	return out, nil
}

// SchoolsWithCoords lists every school that has a pin, for working out which school a home belongs to.
func SchoolsWithCoords(ctx context.Context, ex db.Executor) ([]model.School, error) {
	return queryList(ctx, ex, scanSchool, `SELECT `+schoolCols+` FROM schools WHERE latitude IS NOT NULL AND longitude IS NOT NULL`)
}

// NearestSchool is the school whose pin is closest to the home, within AreaRadiusKM; nil if none (or no pin).
func NearestSchool(l *model.Listing, schools []model.School) (*model.School, float64) {
	if l.Latitude == nil || l.Longitude == nil {
		return nil, 0
	}
	var best *model.School
	bestKM := AreaRadiusKM
	for i := range schools {
		sc := &schools[i]
		if sc.Latitude == nil || sc.Longitude == nil || (sc.Country != "" && l.Country != "" && sc.Country != l.Country) {
			continue
		}
		if km := geo.HaversineKM(*l.Latitude, *l.Longitude, *sc.Latitude, *sc.Longitude); km <= bestKM {
			best, bestKM = sc, km
		}
	}
	return best, geo.Round2(bestKM)
}

// VisitHome is a live, unchecked home with the school area it falls in.
type VisitHome struct {
	model.Listing
	AreaID   int     `json:"area_id"`
	AreaName string  `json:"area_name"`
	AreaKM   float64 `json:"area_km"`
}

// HomesNeedingAVisit lists live homes nobody has verified yet, each tagged with its school area (0 when it
// has no area), oldest first.
func HomesNeedingAVisit(ctx context.Context, ex db.Executor) ([]VisitHome, error) {
	listings, err := queryList(ctx, ex, scanListing, `SELECT `+listingCols+` FROM listings
		WHERE status = 'approved' AND verified = ? AND is_hidden = ? ORDER BY created_at ASC LIMIT 2000`, false, false)
	if err != nil {
		return nil, err
	}
	schools, err := SchoolsWithCoords(ctx, ex)
	if err != nil {
		return nil, err
	}
	out := make([]VisitHome, 0, len(listings))
	for i := range listings {
		v := VisitHome{Listing: listings[i]}
		if sc, km := NearestSchool(&listings[i], schools); sc != nil {
			v.AreaID, v.AreaName, v.AreaKM = sc.ID, sc.Name, km
		}
		out = append(out, v)
	}
	return out, nil
}

// AgentCoversHome reports whether the active agent covers the school area this home falls in.
func AgentCoversHome(ctx context.Context, ex db.Executor, agentID int, l *model.Listing) (bool, error) {
	schools, err := SchoolsWithCoords(ctx, ex)
	if err != nil {
		return false, err
	}
	sc, _ := NearestSchool(l, schools)
	if sc == nil {
		return false, nil
	}
	var n int
	err = ex.QueryRow(ctx, `SELECT COUNT(*) FROM agent_areas aa JOIN agents a ON a.user_id = aa.agent_id
		WHERE aa.agent_id = ? AND aa.school_id = ? AND a.status = 'active'`, agentID, sc.ID).Scan(&n)
	return n > 0, err
}

// AreaCoverage is one school area with how many live homes wait for a visit and who covers it.
type AreaCoverage struct {
	AreaID     int    `json:"area_id"`
	AreaName   string `json:"area_name"`
	Town       string `json:"town"`
	Homes      int    `json:"homes"`       // live homes in the area
	NeedVisit  int    `json:"need_visit"`  // of those, not yet verified
	AgentCount int    `json:"agent_count"` // active agents covering it
	NeedsAgent bool   `json:"needs_agent"` // homes waiting and nobody covering
	OldestDays int    `json:"oldest_days"` // days the oldest unchecked home has waited
}

// Coverage works out, per school area, how many homes wait and whether an agent covers it. Homes with no
// school within AreaRadiusKM are counted under a single "no school area" row (AreaID 0).
func Coverage(ctx context.Context, ex db.Executor, now db.Time) ([]AreaCoverage, error) {
	listings, err := queryList(ctx, ex, scanListing, `SELECT `+listingCols+` FROM listings
		WHERE status = 'approved' AND is_hidden = ? LIMIT 5000`, false)
	if err != nil {
		return nil, err
	}
	schools, err := SchoolsWithCoords(ctx, ex)
	if err != nil {
		return nil, err
	}
	cover, err := ActiveAgentsBySchool(ctx, ex)
	if err != nil {
		return nil, err
	}
	byID := map[int]*AreaCoverage{}
	for i := range listings {
		l := &listings[i]
		sc, _ := NearestSchool(l, schools)
		id, name, town := 0, "No school nearby (or no pin)", ""
		if sc != nil {
			id, name, town = sc.ID, sc.Name, sc.Town
		}
		c := byID[id]
		if c == nil {
			c = &AreaCoverage{AreaID: id, AreaName: name, Town: town, AgentCount: len(cover[id])}
			byID[id] = c
		}
		c.Homes++
		if !l.Verified {
			c.NeedVisit++
			if days := int(now.Time.Sub(l.CreatedAt.Time).Hours() / 24); days > c.OldestDays {
				c.OldestDays = days
			}
		}
	}
	out := make([]AreaCoverage, 0, len(byID))
	for _, c := range byID {
		c.NeedsAgent = c.AreaID != 0 && c.NeedVisit > 0 && c.AgentCount == 0
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NeedsAgent != out[j].NeedsAgent {
			return out[i].NeedsAgent
		}
		return out[i].NeedVisit > out[j].NeedVisit
	})
	return out, nil
}
