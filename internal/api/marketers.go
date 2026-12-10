package api

import (
	"net/http"
	"strings"
	"time"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
	"campus-backend/internal/store"
)

// Marketers: someone paid to bring people to Cribby. An admin adds them, sets targets and gives tasks; they
// see their own progress on the website and log the work that can't be counted automatically. This is not an
// admin role: a marketer only ever reads and changes their own rows.

// Month boundaries are midnight in Nigeria.
var lagos = time.FixedZone("WAT", 3600)

// The monthly targets in the marketing agreement. The admin can change any month afterwards.
var defaultMarketerTargets = []model.MarketerNumbers{
	{Homes: 10, Signups: 50, Groups: 15, Stories: 3},
	{Homes: 15, Signups: 150, Groups: 25, Stories: 5},
	{Homes: 20, Signups: 200, Groups: 35, Stories: 8},
}

type marketerMonth struct {
	Month  int                   `json:"month"`
	From   string                `json:"from"`
	To     string                `json:"to"` // last day of the month, inclusive
	Target model.MarketerNumbers `json:"target"`
	Done   model.MarketerNumbers `json:"done"`
	Met    bool                  `json:"met"`
}

type marketerDashboard struct {
	Marketer model.Marketer        `json:"marketer"`
	Current  int                   `json:"current"` // month number now; 0 before the start date
	Months   []marketerMonth       `json:"months"`  // every month so far, plus the agreed ones still to come
	Tasks    []model.MarketerTask  `json:"tasks"`
	Entries  []model.MarketerEntry `json:"entries"`
}

func (s *Server) marketerDashboardFor(r *http.Request, m model.Marketer, now time.Time) (*marketerDashboard, error) {
	ctx, ex := r.Context(), s.DB.Executor
	start, err := time.ParseInLocation("2006-01-02", m.StartDate, lagos)
	if err != nil {
		return nil, err
	}
	targets, err := store.MarketerTargets(ctx, ex, m.UserID)
	if err != nil {
		return nil, err
	}
	out := &marketerDashboard{Marketer: m, Months: []marketerMonth{}}
	var target model.MarketerNumbers
	for n := 1; n <= 36; n++ {
		from, to := start.AddDate(0, n-1, 0), start.AddDate(0, n, 0)
		if now.Before(from) && n > len(defaultMarketerTargets) {
			break
		}
		if t, ok := targets[n]; ok {
			target = t // months with nothing set keep the month before's
		}
		month := marketerMonth{Month: n, From: from.Format("2006-01-02"), To: to.AddDate(0, 0, -1).Format("2006-01-02"), Target: target}
		if !now.Before(from) {
			if month.Done, err = store.MarketerDone(ctx, ex, m, db.Time{Time: from.UTC()}, db.Time{Time: to.UTC()}); err != nil {
				return nil, err
			}
			d := month.Done
			month.Met = d.Homes >= target.Homes && d.Signups >= target.Signups && d.Groups >= target.Groups && d.Stories >= target.Stories
			if now.Before(to) {
				out.Current = n
			}
		}
		out.Months = append(out.Months, month)
	}
	if out.Tasks, err = store.MarketerTasks(ctx, ex, m.UserID); err != nil {
		return nil, err
	}
	if out.Entries, err = store.MarketerEntries(ctx, ex, m.UserID); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) currentMarketer(r *http.Request) (*model.Marketer, error) {
	user, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	m, err := store.MarketerByUser(r.Context(), s.DB.Executor, user.ID)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, httpErr(http.StatusForbidden, "This page is for Cribby marketers")
	}
	return m, nil
}

func (s *Server) writeMarketer(w http.ResponseWriter, r *http.Request, m model.Marketer) error {
	out, err := s.marketerDashboardFor(r, m, time.Now())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// marketerMe: GET /marketer/me. {"dashboard": null} for everyone who isn't a marketer.
func (s *Server) marketerMe(w http.ResponseWriter, r *http.Request) error {
	user, err := s.currentUser(r)
	if err != nil {
		return err
	}
	m, err := store.MarketerByUser(r.Context(), s.DB.Executor, user.ID)
	if err != nil {
		return err
	}
	var out *marketerDashboard
	if m != nil {
		if out, err = s.marketerDashboardFor(r, *m, time.Now()); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"dashboard": out})
	return nil
}

func tooLong(s string, max int) bool { return len([]rune(s)) > max }

func (s *Server) addMarketerEntry(w http.ResponseWriter, r *http.Request) error {
	m, err := s.currentMarketer(r)
	if err != nil {
		return err
	}
	var p struct {
		Kind    string `json:"kind" validate:"required"`
		Title   string `json:"title" validate:"required"`
		Detail  string `json:"detail"`
		People  int    `json:"people"`
		Consent bool   `json:"consent"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	p.Title, p.Detail = strings.TrimSpace(p.Title), strings.TrimSpace(p.Detail)
	switch {
	case p.Kind != "group" && p.Kind != "story" && p.Kind != "report":
		return httpErr(http.StatusUnprocessableEntity, "Unknown kind of work")
	case p.Title == "" || tooLong(p.Title, 200):
		return httpErr(http.StatusUnprocessableEntity, "Give it a name of up to 200 characters")
	case tooLong(p.Detail, 4000):
		return httpErr(http.StatusUnprocessableEntity, "Keep the details under 4000 characters")
	case p.People < 0 || p.People > 10_000_000:
		return httpErr(http.StatusUnprocessableEntity, "Check the number of people")
	case p.Kind != "group" && p.Detail == "":
		return httpErr(http.StatusUnprocessableEntity, "Write the details first")
	case p.Kind == "story" && !p.Consent:
		return httpErr(http.StatusUnprocessableEntity, "Only add a story if the person agreed to share it")
	}
	ctx, ex := r.Context(), s.DB.Executor
	if p.Kind != "report" {
		if dup, err := store.MarketerLogged(ctx, ex, m.UserID, p.Kind, p.Title); err != nil {
			return err
		} else if dup {
			return httpErr(http.StatusConflict, "You've already added that one")
		}
	}
	if err := store.AddMarketerEntry(ctx, ex, m.UserID, p.Kind, p.Title, p.Detail, p.People); err != nil {
		return err
	}
	return s.writeMarketer(w, r, *m)
}

func (s *Server) deleteMyMarketerEntry(w http.ResponseWriter, r *http.Request) error {
	m, err := s.currentMarketer(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "entry_id")
	if err != nil {
		return err
	}
	if ok, err := store.DeleteMarketerEntry(r.Context(), s.DB.Executor, id, m.UserID); err != nil {
		return err
	} else if !ok {
		return httpErr(http.StatusNotFound, "Not found")
	}
	return s.writeMarketer(w, r, *m)
}

func (s *Server) updateMyMarketerTask(w http.ResponseWriter, r *http.Request) error {
	m, err := s.currentMarketer(r)
	if err != nil {
		return err
	}
	id, err := pathInt(r, "task_id")
	if err != nil {
		return err
	}
	var p struct {
		Done bool   `json:"done"`
		Note string `json:"note"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	p.Note = strings.TrimSpace(p.Note)
	if tooLong(p.Note, 1000) {
		return httpErr(http.StatusUnprocessableEntity, "Keep the note under 1000 characters")
	}
	if ok, err := store.UpdateMarketerTask(r.Context(), s.DB.Executor, id, m.UserID, p.Done, p.Note); err != nil {
		return err
	} else if !ok {
		return httpErr(http.StatusNotFound, "Task not found")
	}
	return s.writeMarketer(w, r, *m)
}

func (s *Server) adminListMarketers(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	marketers, err := store.ListMarketers(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	now := time.Now()
	out := []*marketerDashboard{}
	for _, m := range marketers {
		d, err := s.marketerDashboardFor(r, m, now)
		if err != nil {
			return err
		}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// adminSaveMarketer: PUT /admin/marketers {email, code, start_date}. Creates the referral code if needed.
func (s *Server) adminSaveMarketer(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	var p struct {
		Email     string `json:"email" validate:"required"`
		Code      string `json:"code" validate:"required"`
		StartDate string `json:"start_date" validate:"required"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	code := cleanCode(p.Code)
	if !referralCodeRe.MatchString(code) {
		return httpErr(http.StatusUnprocessableEntity, "A code is 3-30 letters, numbers or dashes")
	}
	if _, err := time.Parse("2006-01-02", p.StartDate); err != nil {
		return httpErr(http.StatusUnprocessableEntity, "Pick a start date")
	}
	ctx := r.Context()
	email, _ := normalizeEmail(p.Email)
	user, err := store.UserByEmail(ctx, s.DB.Executor, email)
	if err != nil {
		return err
	}
	if user == nil {
		return httpErr(http.StatusNotFound, "No account with that email. They need to sign up to Cribby first.")
	}
	existing, err := store.ReferralCodeByCode(ctx, s.DB.Executor, code)
	if err != nil {
		return err
	}
	if existing != nil && existing.OwnerID != user.ID {
		return httpErr(http.StatusConflict, "That code belongs to someone else. Pick another")
	}
	err = s.DB.InTx(ctx, func(tx db.Executor) error {
		if existing == nil {
			label := "Marketer: " + user.Name
			if tooLong(label, 120) {
				label = string([]rune(label)[:120])
			}
			if err := store.SaveReferralCode(ctx, tx, code, user.ID, label, "", true); err != nil {
				return err
			}
		}
		if err := store.SaveMarketer(ctx, tx, user.ID, code, p.StartDate); err != nil {
			return err
		}
		for i, t := range defaultMarketerTargets {
			if err := store.SetMarketerTarget(ctx, tx, user.ID, i+1, t, true); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.adminListMarketers(w, r)
}

// adminMarketer checks the admin and finds the marketer named in the path.
func (s *Server) adminMarketer(r *http.Request) (*model.Marketer, error) {
	if _, err := s.currentAdmin(r); err != nil {
		return nil, err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return nil, err
	}
	m, err := store.MarketerByUser(r.Context(), s.DB.Executor, id)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, httpErr(http.StatusNotFound, "Marketer not found")
	}
	return m, nil
}

func (s *Server) adminRemoveMarketer(w http.ResponseWriter, r *http.Request) error {
	m, err := s.adminMarketer(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := s.DB.InTx(ctx, func(tx db.Executor) error { return store.RemoveMarketer(ctx, tx, m.UserID) }); err != nil {
		return err
	}
	noContent(w)
	return nil
}

func (s *Server) adminSaveMarketerTargets(w http.ResponseWriter, r *http.Request) error {
	m, err := s.adminMarketer(r)
	if err != nil {
		return err
	}
	month, err := pathInt(r, "month")
	if err != nil {
		return err
	}
	var p model.MarketerNumbers
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	if month < 1 || month > 36 {
		return httpErr(http.StatusUnprocessableEntity, "Month must be between 1 and 36")
	}
	for _, n := range []int{p.Homes, p.Signups, p.Groups, p.Stories} {
		if n < 0 || n > 100_000 {
			return httpErr(http.StatusUnprocessableEntity, "Targets must be between 0 and 100000")
		}
	}
	if err := store.SetMarketerTarget(r.Context(), s.DB.Executor, m.UserID, month, p, false); err != nil {
		return err
	}
	return s.writeMarketer(w, r, *m)
}

func (s *Server) adminAddMarketerTask(w http.ResponseWriter, r *http.Request) error {
	m, err := s.adminMarketer(r)
	if err != nil {
		return err
	}
	var p struct {
		Title   string `json:"title" validate:"required"`
		Details string `json:"details"`
		DueDate string `json:"due_date"`
	}
	if err := bindJSON(r, &p); err != nil {
		return err
	}
	p.Title, p.Details = strings.TrimSpace(p.Title), strings.TrimSpace(p.Details)
	if p.Title == "" || tooLong(p.Title, 200) || tooLong(p.Details, 4000) {
		return httpErr(http.StatusUnprocessableEntity, "Give the task a title (200 characters max) and shorter details")
	}
	if p.DueDate != "" {
		if _, err := time.Parse("2006-01-02", p.DueDate); err != nil {
			return httpErr(http.StatusUnprocessableEntity, "The due date isn't a date")
		}
	}
	if err := store.AddMarketerTask(r.Context(), s.DB.Executor, m.UserID, p.Title, p.Details, p.DueDate); err != nil {
		return err
	}
	return s.writeMarketer(w, r, *m)
}

func (s *Server) adminDeleteMarketerTask(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "task_id")
	if err != nil {
		return err
	}
	if ok, err := store.DeleteMarketerTask(r.Context(), s.DB.Executor, id); err != nil {
		return err
	} else if !ok {
		return httpErr(http.StatusNotFound, "Task not found")
	}
	noContent(w)
	return nil
}

func (s *Server) adminDeleteMarketerEntry(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "entry_id")
	if err != nil {
		return err
	}
	if ok, err := store.DeleteMarketerEntry(r.Context(), s.DB.Executor, id, 0); err != nil {
		return err
	} else if !ok {
		return httpErr(http.StatusNotFound, "Not found")
	}
	noContent(w)
	return nil
}
