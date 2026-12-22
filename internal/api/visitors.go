package api

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"campus-backend/internal/store"
)

var visitorIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// visit: POST /visit — the app and website say "someone opened me" once a day. The body is only a random id the
// device made for itself and which one it is (app or web). No account, name, email or IP is stored, so guests count too.
func (s *Server) visit(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Visitor  string `json:"visitor"`
		Platform string `json:"platform"`
	}
	if err := bindJSON(r, &in); err != nil {
		return err
	}
	in.Platform = strings.ToLower(strings.TrimSpace(in.Platform))
	if !visitorIDRe.MatchString(in.Visitor) || (in.Platform != "app" && in.Platform != "web") {
		return httpErr(http.StatusUnprocessableEntity, "Not a valid visit")
	}
	now := time.Now().UTC()
	if err := store.RecordVisit(r.Context(), s.DB.Executor, in.Visitor, in.Platform, now.Format("2006-01-02"), now.Hour(), s.signedInUser(r) != nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// adminVisitors: GET /admin/marketing/visitors.
func (s *Server) adminVisitors(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	out, err := store.VisitorSummary(r.Context(), s.DB.Executor, time.Now().UTC())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
