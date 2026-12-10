package store

import (
	"context"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
)

// SetStaffRole gives the person a staff role, or removes staff access when role is "".
// is_admin stays in step: it is true for every staff member.
func SetStaffRole(ctx context.Context, ex db.Executor, id int, role string) error {
	if role == "" {
		_, err := ex.Exec(ctx, `UPDATE users SET is_admin = ?, staff_role = NULL WHERE id = ?`, false, id)
		return err
	}
	_, err := ex.Exec(ctx, `UPDATE users SET is_admin = ?, staff_role = ? WHERE id = ?`, true, role, id)
	return err
}

// Staff lists everyone with staff access, oldest first.
func Staff(ctx context.Context, ex db.Executor) ([]model.User, error) {
	return queryList(ctx, ex, scanUser, `SELECT `+userCols+` FROM users WHERE is_admin = ? ORDER BY id`, true)
}

// CountOwners counts staff who are owners, including admins from before roles existed.
func CountOwners(ctx context.Context, ex db.Executor) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE is_admin = ? AND (staff_role = 'owner' OR staff_role IS NULL OR staff_role = '')`, true).Scan(&n)
	return n, err
}

func AddStaffAudit(ctx context.Context, ex db.Executor, staffID int, role, action, path string, status int) error {
	_, err := ex.Exec(ctx, `INSERT INTO staff_audit (staff_id, role, action, path, status, created_at) VALUES (?,?,?,?,?,?)`,
		staffID, role, action, path, status, db.Now())
	return err
}

type StaffAuditEntry struct {
	ID        int     `json:"id"`
	StaffID   int     `json:"staff_id"`
	StaffName string  `json:"staff_name"`
	Email     string  `json:"email"`
	Role      string  `json:"role"`
	Action    string  `json:"action"`
	Path      string  `json:"path"`
	Status    int     `json:"status"`
	CreatedAt db.Time `json:"created_at"`
}

// StaffAudit returns the newest staff changes first, optionally for one staff member (staffID 0 = everyone).
func StaffAudit(ctx context.Context, ex db.Executor, staffID, limit int) ([]StaffAuditEntry, error) {
	q := `SELECT a.id, a.staff_id, COALESCE(u.name, ''), COALESCE(u.email, ''), a.role, a.action, a.path, a.status, a.created_at
		FROM staff_audit a LEFT JOIN users u ON u.id = a.staff_id`
	args := []any{}
	if staffID > 0 {
		q += ` WHERE a.staff_id = ?`
		args = append(args, staffID)
	}
	q += ` ORDER BY a.created_at DESC, a.id DESC LIMIT ?`
	args = append(args, limit)
	return queryList(ctx, ex, func(s rowScanner) (StaffAuditEntry, error) {
		var e StaffAuditEntry
		err := s.Scan(&e.ID, &e.StaffID, &e.StaffName, &e.Email, &e.Role, &e.Action, &e.Path, &e.Status, &e.CreatedAt)
		return e, err
	}, q, args...)
}
