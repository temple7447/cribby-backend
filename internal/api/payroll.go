package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"campus-backend/internal/store"
)

// Payroll is owner-only (PermPayroll). Staff salaries and monthly pay runs live here; what is owed to
// agents and to user listing rewards is shown for the month, and recorded as paid on their own pages.

var (
	periodRe  = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)
	currencyR = regexp.MustCompile(`^[A-Z]{3}$`)
	acctNumRe = regexp.MustCompile(`^[0-9]{6,20}$`)
)

const maxPay = 1_000_000_000

func (s *Server) payrollStaff(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	out, err := store.ListStaffSalaries(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) payrollSaveStaff(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "user_id")
	if err != nil {
		return err
	}
	var in store.StaffSalary
	if err := bindJSON(r, &in); err != nil {
		return err
	}
	in.UserID = id
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = "NGN"
	}
	in.BankName, in.AccountName, in.Note = strings.TrimSpace(in.BankName), strings.TrimSpace(in.AccountName), strings.TrimSpace(in.Note)
	in.AccountNumber = strings.ReplaceAll(strings.TrimSpace(in.AccountNumber), " ", "")
	switch {
	case in.MonthlyAmount < 0 || in.MonthlyAmount > maxPay:
		return httpErr(http.StatusUnprocessableEntity, "Enter a monthly salary between 0 and 1,000,000,000")
	case !currencyR.MatchString(in.Currency):
		return httpErr(http.StatusUnprocessableEntity, "Use a 3-letter currency code such as NGN")
	case in.AccountNumber != "" && !acctNumRe.MatchString(in.AccountNumber):
		return httpErr(http.StatusUnprocessableEntity, "The account number should be digits only")
	case utf8.RuneCountInString(in.BankName) > 80 || utf8.RuneCountInString(in.AccountName) > 120 || utf8.RuneCountInString(in.Note) > 200:
		return httpErr(http.StatusUnprocessableEntity, "One of the bank or note fields is too long")
	}
	target, err := store.UserByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	if target == nil || !target.IsAdmin {
		return httpErr(http.StatusNotFound, "That person isn't on the staff")
	}
	if err := store.SaveStaffSalary(r.Context(), s.DB.Executor, in); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, in)
	return nil
}

func (s *Server) payrollRuns(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	out, err := store.ListPayRuns(r.Context(), s.DB.Executor)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) payrollCreateRun(w http.ResponseWriter, r *http.Request) error {
	admin, err := s.currentAdmin(r)
	if err != nil {
		return err
	}
	var in struct {
		Period string `json:"period"`
	}
	if err := bindJSON(r, &in); err != nil {
		return err
	}
	in.Period = strings.TrimSpace(in.Period)
	if !periodRe.MatchString(in.Period) {
		return httpErr(http.StatusUnprocessableEntity, "Choose the month as year-month, for example 2027-01")
	}
	id, err := store.CreatePayRun(r.Context(), s.DB.Executor, in.Period, admin.ID)
	if errors.Is(err, store.ErrPayRunExists) {
		return httpErr(http.StatusConflict, "There is already a pay run for "+in.Period)
	}
	if err != nil {
		return err
	}
	return s.respondPayRun(w, r, id, http.StatusCreated)
}

func (s *Server) payrollRun(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "run_id")
	if err != nil {
		return err
	}
	return s.respondPayRun(w, r, id, http.StatusOK)
}

func (s *Server) respondPayRun(w http.ResponseWriter, r *http.Request, id, status int) error {
	run, err := store.PayRunByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	if run == nil {
		return httpErr(http.StatusNotFound, "Pay run not found")
	}
	slips, err := store.PayslipsForRun(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	writeJSON(w, status, map[string]any{"run": run, "payslips": slips})
	return nil
}

func (s *Server) payrollAdjust(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "slip_id")
	if err != nil {
		return err
	}
	var in struct {
		Bonus     int    `json:"bonus"`
		Deduction int    `json:"deduction"`
		Note      string `json:"note"`
	}
	if err := bindJSON(r, &in); err != nil {
		return err
	}
	in.Note = strings.TrimSpace(in.Note)
	slip, err := store.PayslipByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	if slip == nil {
		return httpErr(http.StatusNotFound, "Payslip not found")
	}
	switch {
	case in.Bonus < 0 || in.Bonus > maxPay || in.Deduction < 0 || in.Deduction > maxPay:
		return httpErr(http.StatusUnprocessableEntity, "Bonus and deduction must be positive amounts")
	case slip.Base+in.Bonus-in.Deduction < 0:
		return httpErr(http.StatusUnprocessableEntity, "The deduction can't be more than the pay")
	case utf8.RuneCountInString(in.Note) > 200:
		return httpErr(http.StatusUnprocessableEntity, "That note is too long")
	}
	ok, err := store.AdjustPayslip(r.Context(), s.DB.Executor, id, in.Bonus, in.Deduction, in.Note)
	if err != nil {
		return err
	}
	if !ok {
		return httpErr(http.StatusConflict, "This payslip is already paid and can't be changed")
	}
	return s.respondPayslip(w, r, id)
}

func (s *Server) payrollPaid(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	id, err := pathInt(r, "slip_id")
	if err != nil {
		return err
	}
	var in struct {
		Reference string `json:"reference"`
	}
	if err := bindJSON(r, &in); err != nil {
		return err
	}
	ref := strings.TrimSpace(in.Reference)
	if ref == "" {
		return httpErr(http.StatusUnprocessableEntity, "Add the bank transfer reference")
	}
	if utf8.RuneCountInString(ref) > 100 {
		return httpErr(http.StatusUnprocessableEntity, "That reference is too long")
	}
	ok, err := store.MarkPayslipPaid(r.Context(), s.DB.Executor, id, ref)
	if err != nil {
		return err
	}
	if !ok {
		return httpErr(http.StatusConflict, "This payslip is already paid, or doesn't exist")
	}
	return s.respondPayslip(w, r, id)
}

func (s *Server) respondPayslip(w http.ResponseWriter, r *http.Request, id int) error {
	slip, err := store.PayslipByID(r.Context(), s.DB.Executor, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, slip)
	return nil
}

// payrollPartners: what is owed to agents and to user listing rewards for the month (and any month
// before it), with each person's bank details. Recording the payment happens on those pages.
func (s *Server) payrollPartners(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentAdmin(r); err != nil {
		return err
	}
	period := newQuery(r).str("period")
	if period == "" {
		period = time.Now().UTC().Format("2006-01")
	}
	if !periodRe.MatchString(period) {
		return httpErr(http.StatusUnprocessableEntity, "Choose the month as year-month, for example 2027-01")
	}
	first, _ := time.Parse("2006-01", period)
	out, err := store.PartnersOwed(r.Context(), s.DB.Executor, first.AddDate(0, 1, 0))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"period": period, "owed": out})
	return nil
}
