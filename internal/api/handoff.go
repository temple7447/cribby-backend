package api

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"campus-backend/internal/model"
	"campus-backend/internal/security"
	"campus-backend/internal/store"
)

// The three dashboards, each on its own address. People sign in once on cribby.space and are sent to
// the one that is theirs, so the staff address is never shown to anyone who isn't staff.
var siteURLs = map[string]string{
	"admin":     "https://admin.cribby.space",
	"marketing": "https://marketing.cribby.space",
	"agent":     "https://agent.cribby.space",
	// "web" is the public website: anyone signed in on a dashboard can open it signed in too.
	"web": "https://www.cribby.space",
}

// sitesOrder is who wins when a person belongs to several: staff first, then marketers, then agents.
var sitesOrder = []string{"admin", "marketing", "agent"}

func (s *Server) portalsFor(r *http.Request, u *model.User) ([]string, error) {
	ctx, ex := r.Context(), s.DB.Executor
	var out []string
	for _, site := range sitesOrder {
		ok := false
		switch site {
		case "admin":
			ok = u.IsAdmin
		case "marketing":
			m, err := store.MarketerByUser(ctx, ex, u.ID)
			if err != nil {
				return nil, err
			}
			ok = m != nil
		case "agent":
			a, err := store.AgentByUser(ctx, ex, u.ID)
			if err != nil {
				return nil, err
			}
			ok = a != nil && a.Status == "active"
		}
		if ok {
			out = append(out, site)
		}
	}
	return out, nil
}

// myPortals: GET /auth/portals — which dashboards this person may open (empty for ordinary users).
func (s *Server) myPortals(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	sites, err := s.portalsFor(r, user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": nonNil(sites)})
	return nil
}

// startHandoff: POST /auth/handoff {site} — a one-time link into that dashboard, valid for a minute.
func (s *Server) startHandoff(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	var b struct {
		Site string `json:"site"`
		// Next is the page to open on the site (website only), e.g. /dashboard/new.
		Next string `json:"next"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	sites, err := s.portalsFor(r, user)
	if err != nil {
		return err
	}
	site := b.Site
	if site != "web" {
		if len(sites) == 0 {
			return httpErr(http.StatusForbidden, "This account has no dashboard")
		}
		if site == "" {
			site = sites[0]
		}
		allowed := false
		for _, x := range sites {
			allowed = allowed || x == site
		}
		if !allowed {
			return httpErr(http.StatusForbidden, "This account can't open that dashboard")
		}
	}
	code := security.NewUUID() + security.NewUUID()
	if err := store.SaveHandoff(r.Context(), s.DB.Executor, security.HashCode(code), user.ID, site, time.Now().Add(time.Minute)); err != nil {
		return err
	}
	base := siteURLs[site]
	if o := r.Header.Get("X-Handoff-Base"); o != "" && s.cfg.AllowLocalHandoff {
		base = o
	}
	link := base + "/auth/handoff?code=" + code
	if site == "web" && safeNext(b.Next) {
		link += "&next=" + url.QueryEscape(b.Next)
	}
	writeJSON(w, http.StatusOK, map[string]any{"site": site, "url": link})
	return nil
}

// exchangeHandoff: POST /auth/handoff/exchange {code} — turns the one-time code into a normal sign-in.
func (s *Server) exchangeHandoff(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Code string `json:"code" validate:"required"`
	}
	if err := bindJSON(r, &b); err != nil {
		return err
	}
	ctx := r.Context()
	uid, site, ok, err := store.UseHandoff(ctx, s.DB.Executor, security.HashCode(b.Code), time.Now())
	if err != nil {
		return err
	}
	if !ok {
		return httpErr(http.StatusUnauthorized, "That sign-in link has expired. Sign in again.")
	}
	user, err := store.UserByID(ctx, s.DB.Executor, uid)
	if err != nil {
		return err
	}
	if user == nil || user.IsSuspended {
		return httpErr(http.StatusForbidden, "Your account has been suspended")
	}
	sites, err := s.portalsFor(r, user)
	if err != nil {
		return err
	}
	if site == "web" {
		sites = append(sites, "web")
	}
	for _, x := range sites {
		if x == site {
			s.recordLogin(ctx, user)
			resp, err := s.tokenFor(user)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusOK, resp)
			return nil
		}
	}
	return httpErr(http.StatusForbidden, "This account can't open that dashboard")
}

// safeNext allows only a path on the same site, never another address.
func safeNext(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.Contains(p, "\\") && len(p) <= 200
}
