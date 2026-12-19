package store

import (
	"context"
	"errors"
	"time"

	"campus-backend/internal/db"
)

// Payroll: staff salaries, monthly pay runs and payslips, plus a read-only view of what Cribby owes
// its partners (agents and user listing rewards). Salary and payslip rows have no foreign key to
// users, so the pay record survives when an account is erased.

// ErrPayRunExists is returned when a pay run for the month was already made.
var ErrPayRunExists = errors.New("pay run exists")

type StaffSalary struct {
	UserID        int    `json:"user_id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	MonthlyAmount int    `json:"monthly_amount"`
	Currency      string `json:"currency"`
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
	Note          string `json:"note"`
	Active        bool   `json:"active"`
}

// ListStaffSalaries is every staff member with their salary settings (zero when none are set yet).
func ListStaffSalaries(ctx context.Context, ex db.Executor) ([]StaffSalary, error) {
	return queryList(ctx, ex, func(s rowScanner) (StaffSalary, error) {
		var v StaffSalary
		var amount *int
		var cur, bank, num, acct, note *string
		var active *bool
		err := s.Scan(&v.UserID, &v.Name, &v.Email, &v.Role, &amount, &cur, &bank, &num, &acct, &note, &active)
		v.Currency, v.Active = "NGN", true
		if amount != nil {
			v.MonthlyAmount = *amount
		}
		if cur != nil {
			v.Currency = *cur
		}
		if bank != nil {
			v.BankName, v.AccountNumber, v.AccountName, v.Note = *bank, *num, *acct, *note
		}
		if active != nil {
			v.Active = *active
		}
		return v, err
	}, `SELECT u.id, u.name, u.email, COALESCE(u.staff_role, ''), s.monthly_amount, s.currency, s.bank_name,
		s.account_number, s.account_name, s.note, s.active
		FROM users u LEFT JOIN staff_salaries s ON s.user_id = u.id WHERE u.is_admin = ? ORDER BY u.id`, true)
}

// SaveStaffSalary creates or updates one person's salary settings.
func SaveStaffSalary(ctx context.Context, ex db.Executor, v StaffSalary) error {
	res, err := ex.Exec(ctx, `UPDATE staff_salaries SET monthly_amount = ?, currency = ?, bank_name = ?, account_number = ?,
		account_name = ?, note = ?, active = ?, updated_at = ? WHERE user_id = ?`,
		v.MonthlyAmount, v.Currency, v.BankName, v.AccountNumber, v.AccountName, v.Note, v.Active, db.Now(), v.UserID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = ex.Exec(ctx, `INSERT INTO staff_salaries (user_id, monthly_amount, currency, bank_name, account_number, account_name, note, active, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`, v.UserID, v.MonthlyAmount, v.Currency, v.BankName, v.AccountNumber, v.AccountName, v.Note, v.Active, db.Now())
	return err
}

type PayRun struct {
	ID        int     `json:"id"`
	Period    string  `json:"period"` // YYYY-MM
	CreatedAt db.Time `json:"created_at"`
	Slips     int     `json:"slips"`
	Paid      int     `json:"paid"`
	Net       int     `json:"net"` // total of every payslip's net pay
}

func scanPayRun(s rowScanner) (PayRun, error) {
	var r PayRun
	err := s.Scan(&r.ID, &r.Period, &r.CreatedAt, &r.Slips, &r.Paid, &r.Net)
	return r, err
}

const payRunCols = `r.id, r.period, r.created_at, COUNT(p.id),
	COALESCE(SUM(CASE WHEN p.status = 'paid' THEN 1 ELSE 0 END), 0), COALESCE(SUM(p.base + p.bonus - p.deduction), 0)`

func ListPayRuns(ctx context.Context, ex db.Executor) ([]PayRun, error) {
	return queryList(ctx, ex, scanPayRun, `SELECT `+payRunCols+` FROM pay_runs r LEFT JOIN payslips p ON p.run_id = r.id
		GROUP BY r.id, r.period, r.created_at ORDER BY r.period DESC LIMIT 36`)
}

func PayRunByID(ctx context.Context, ex db.Executor, id int) (*PayRun, error) {
	return queryOne(ctx, ex, scanPayRun, `SELECT `+payRunCols+` FROM pay_runs r LEFT JOIN payslips p ON p.run_id = r.id
		WHERE r.id = ? GROUP BY r.id, r.period, r.created_at`, id)
}

// CreatePayRun starts the month's run: one payslip for every active staff member with a salary, with
// their bank details copied in so later changes don't rewrite history. Returns the new run's id.
func CreatePayRun(ctx context.Context, ex db.Executor, period string, createdBy int) (int, error) {
	var n int
	if err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM pay_runs WHERE period = ?`, period).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, ErrPayRunExists
	}
	runID, err := ex.InsertID(ctx, `INSERT INTO pay_runs (period, created_by, created_at) VALUES (?,?,?)`, period, createdBy, db.Now())
	if err != nil {
		if db.IsUniqueViolation(err) {
			return 0, ErrPayRunExists
		}
		return 0, err
	}
	_, err = ex.Exec(ctx, `INSERT INTO payslips (run_id, user_id, base, bonus, deduction, currency, note, bank_name, account_number, account_name, status, reference)
		SELECT CAST(? AS INTEGER), s.user_id, s.monthly_amount, 0, 0, s.currency, '', s.bank_name, s.account_number, s.account_name, 'owed', ''
		FROM staff_salaries s JOIN users u ON u.id = s.user_id
		WHERE s.active = ? AND s.monthly_amount > 0 AND u.is_admin = ?`, runID, true, true)
	return runID, err
}

type Payslip struct {
	ID            int      `json:"id"`
	RunID         int      `json:"run_id"`
	UserID        int      `json:"user_id"`
	Name          string   `json:"name"`
	Email         string   `json:"email"`
	Role          string   `json:"role"`
	Base          int      `json:"base"`
	Bonus         int      `json:"bonus"`
	Deduction     int      `json:"deduction"`
	Net           int      `json:"net"`
	Currency      string   `json:"currency"`
	Note          string   `json:"note"`
	BankName      string   `json:"bank_name"`
	AccountNumber string   `json:"account_number"`
	AccountName   string   `json:"account_name"`
	Status        string   `json:"status"` // owed | paid
	Reference     string   `json:"reference"`
	PaidAt        *db.Time `json:"paid_at"`
}

const payslipCols = `p.id, p.run_id, p.user_id, COALESCE(u.name, ''), COALESCE(u.email, ''), COALESCE(u.staff_role, ''),
	p.base, p.bonus, p.deduction, p.currency, p.note, p.bank_name, p.account_number, p.account_name, p.status, p.reference, p.paid_at`

func scanPayslip(s rowScanner) (Payslip, error) {
	var p Payslip
	err := s.Scan(&p.ID, &p.RunID, &p.UserID, &p.Name, &p.Email, &p.Role, &p.Base, &p.Bonus, &p.Deduction, &p.Currency,
		&p.Note, &p.BankName, &p.AccountNumber, &p.AccountName, &p.Status, &p.Reference, &p.PaidAt)
	p.Net = p.Base + p.Bonus - p.Deduction
	return p, err
}

func PayslipsForRun(ctx context.Context, ex db.Executor, runID int) ([]Payslip, error) {
	return queryList(ctx, ex, scanPayslip, `SELECT `+payslipCols+` FROM payslips p LEFT JOIN users u ON u.id = p.user_id
		WHERE p.run_id = ? ORDER BY u.name, p.id`, runID)
}

func PayslipByID(ctx context.Context, ex db.Executor, id int) (*Payslip, error) {
	return queryOne(ctx, ex, scanPayslip, `SELECT `+payslipCols+` FROM payslips p LEFT JOIN users u ON u.id = p.user_id WHERE p.id = ?`, id)
}

// AdjustPayslip sets the bonus, deduction and note of an unpaid payslip. False when it is already paid.
func AdjustPayslip(ctx context.Context, ex db.Executor, id, bonus, deduction int, note string) (bool, error) {
	res, err := ex.Exec(ctx, `UPDATE payslips SET bonus = ?, deduction = ?, note = ? WHERE id = ? AND status = 'owed'`, bonus, deduction, note, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// MarkPayslipPaid records the bank reference. False when it was already paid.
func MarkPayslipPaid(ctx context.Context, ex db.Executor, id int, reference string) (bool, error) {
	res, err := ex.Exec(ctx, `UPDATE payslips SET status = 'paid', reference = ?, paid_at = ? WHERE id = ? AND status = 'owed'`, reference, db.Now(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// PartnerOwed is what Cribby owes one partner for the month, with where to send it.
type PartnerOwed struct {
	Kind          string `json:"kind"` // agent | listing
	UserID        int    `json:"user_id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Currency      string `json:"currency"`
	Amount        int    `json:"amount"`
	Items         int    `json:"items"`
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
}

// PartnersOwed lists every agent and user-listing-reward earning still owed that was earned before
// the end of the given month (the first day of the next month), one row per person and currency.
func PartnersOwed(ctx context.Context, ex db.Executor, monthEnd time.Time) ([]PartnerOwed, error) {
	scan := func(kind string) func(rowScanner) (PartnerOwed, error) {
		return func(s rowScanner) (PartnerOwed, error) {
			p := PartnerOwed{Kind: kind}
			err := s.Scan(&p.UserID, &p.Name, &p.Email, &p.Currency, &p.Amount, &p.Items, &p.BankName, &p.AccountNumber, &p.AccountName)
			return p, err
		}
	}
	q := func(table, idCol string) string {
		return `SELECT e.` + idCol + `, COALESCE(u.name, ''), COALESCE(u.email, ''), e.currency, SUM(e.amount), COUNT(*),
			COALESCE(pa.bank_name, ''), COALESCE(pa.account_number, ''), COALESCE(pa.account_name, '')
			FROM ` + table + ` e LEFT JOIN users u ON u.id = e.` + idCol + ` LEFT JOIN payout_accounts pa ON pa.user_id = e.` + idCol + `
			WHERE e.status = 'owed' AND e.created_at < ?
			GROUP BY e.` + idCol + `, u.name, u.email, e.currency, pa.bank_name, pa.account_number, pa.account_name ORDER BY u.name`
	}
	end := db.Time{Time: monthEnd}
	agents, err := queryList(ctx, ex, scan("agent"), q("agent_earnings", "agent_id"), end)
	if err != nil {
		return nil, err
	}
	users, err := queryList(ctx, ex, scan("listing"), q("user_earnings", "user_id"), end)
	if err != nil {
		return nil, err
	}
	return append(agents, users...), nil
}
