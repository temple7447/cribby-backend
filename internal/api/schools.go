package api

import (
	"campus-backend/internal/country"
	"context"
	"net/http"

	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

// listSchools is the school directory behind the "choose your school" picker.
// Search by name/town/state with q, narrow with type (university | polytechnic |
// college_of_education) or state, and page with limit (default 100, max 500) and
// offset.
func (s *Server) listSchools(w http.ResponseWriter, r *http.Request) error {
	q := newQuery(r)
	f := store.SchoolSearch{Q: q.str("q"), Type: q.str("type"), State: q.str("state"), Country: q.str("country"), Limit: 100}
	if n := q.optInt("limit"); n != nil {
		f.Limit = *n
	}
	if n := q.optInt("offset"); n != nil {
		f.Offset = *n
	}
	if err := q.err(); err != nil {
		return err
	}
	if f.Limit < 1 || f.Limit > 500 {
		f.Limit = 100
	}
	// Schools in countries Cribby has not opened yet stay hidden.
	live, err := store.LiveCountries(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	f.Countries = live
	if f.Offset < 0 {
		f.Offset = 0
	}
	out, err := store.SearchSchools(r.Context(), s.DB.Executor, f)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) getSchool(w http.ResponseWriter, r *http.Request) error {
	id, err := pathInt(r, "school_id")
	if err != nil {
		return err
	}
	school, err := store.SchoolByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	if school == nil {
		return httpErr(http.StatusNotFound, "School not found")
	}
	writeJSON(w, http.StatusOK, s.refineSchool(r.Context(), school))
	return nil
}

// schoolOrigin resolves the optional ?school_id= used by the listing endpoints.
// It returns the school's coordinates, or nil when the parameter is absent or
// the school has no coordinates (distances are then simply not computed).
func (s *Server) schoolOrigin(ctx context.Context, id *int) (lat, lng *float64, err error) {
	if id == nil {
		return nil, nil, nil
	}
	school, err := store.SchoolByID(ctx, s.DB.Executor, *id)
	if err != nil {
		return nil, nil, err
	}
	if school == nil {
		return nil, nil, httpErr(http.StatusNotFound, "School not found")
	}
	return school.Latitude, school.Longitude, nil
}

var _ = model.School{}

// listCountries: GET /countries — the countries Cribby is open in (the owner switches them on in the dashboard).
func (s *Server) listCountries(w http.ResponseWriter, r *http.Request) error {
	live, err := store.LiveCountries(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	out := make([]country.Country, 0, len(live))
	for _, c := range live {
		out = append(out, country.Get(c))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// isLive reports whether Cribby is open in that country.
func (s *Server) isLive(ctx context.Context, code string) (bool, error) {
	if !country.Valid(code) {
		return false, nil
	}
	live, err := store.LiveCountries(ctx, s.DB.Executor)
	if err != nil {
		return false, err
	}
	for _, c := range live {
		if c == country.Normalize(code) {
			return true, nil
		}
	}
	return false, nil
}

type adminCountry struct {
	country.Country
	Live bool `json:"live"`
}

// adminCountries: GET /admin/countries — every African country, marked live or not.
func (s *Server) adminCountries(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	live, err := store.LiveCountries(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	on := map[string]bool{}
	for _, c := range live {
		on[c] = true
	}
	out := make([]adminCountry, 0, len(country.All))
	for _, c := range country.All {
		out = append(out, adminCountry{c, on[c.Code]})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// adminSaveCountries: PUT /admin/countries {"live": ["NG", ...]} — which countries Cribby is open in.
func (s *Server) adminSaveCountries(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	var b struct {
		Live []string `json:"live"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	valid := 0
	for _, c := range b.Live {
		if country.Valid(c) {
			valid++
		}
	}
	if valid == 0 {
		return httpErr(http.StatusUnprocessableEntity, "Keep at least one country open")
	}
	live, err := store.SetLiveCountries(r.Context(), s.DB.Executor, b.Live)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"live": live})
	return nil
}
