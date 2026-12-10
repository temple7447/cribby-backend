package store

import (
	"context"
	"database/sql"
	"errors"

	"campus-backend/internal/db"
)

// StaffNote is a private note staff leave on a user or a home. Users never see these.
type StaffNote struct {
	ID         int     `json:"id"`
	TargetType string  `json:"target_type"`
	TargetID   int     `json:"target_id"`
	AuthorID   int     `json:"author_id"`
	AuthorName string  `json:"author_name"`
	Body       string  `json:"body"`
	CreatedAt  db.Time `json:"created_at"`
}

func AddStaffNote(ctx context.Context, ex db.Executor, targetType string, targetID, authorID int, body string) (int, error) {
	return ex.InsertID(ctx, `INSERT INTO staff_notes (target_type, target_id, author_id, body, created_at) VALUES (?,?,?,?,?)`,
		targetType, targetID, authorID, body, db.Now())
}

func StaffNotes(ctx context.Context, ex db.Executor, targetType string, targetID int) ([]StaffNote, error) {
	return queryList(ctx, ex, func(s rowScanner) (StaffNote, error) {
		var n StaffNote
		err := s.Scan(&n.ID, &n.TargetType, &n.TargetID, &n.AuthorID, &n.AuthorName, &n.Body, &n.CreatedAt)
		return n, err
	}, `SELECT n.id, n.target_type, n.target_id, n.author_id, COALESCE(u.name, ''), n.body, n.created_at
		FROM staff_notes n LEFT JOIN users u ON u.id = n.author_id
		WHERE n.target_type = ? AND n.target_id = ? ORDER BY n.created_at DESC, n.id DESC LIMIT 200`, targetType, targetID)
}

// StaffNoteAuthor is who wrote note id, and false if there is no such note.
func StaffNoteAuthor(ctx context.Context, ex db.Executor, id int) (int, bool, error) {
	var a int
	err := ex.QueryRow(ctx, `SELECT author_id FROM staff_notes WHERE id = ?`, id).Scan(&a)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return a, err == nil, err
}

func DeleteStaffNote(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `DELETE FROM staff_notes WHERE id = ?`, id)
	return err
}

// ReplyTemplate is a saved message staff can paste into replies.
type ReplyTemplate struct {
	ID        int     `json:"id"`
	Title     string  `json:"title"`
	Body      string  `json:"body"`
	AuthorID  int     `json:"author_id"`
	CreatedAt db.Time `json:"created_at"`
}

func ReplyTemplates(ctx context.Context, ex db.Executor) ([]ReplyTemplate, error) {
	return queryList(ctx, ex, func(s rowScanner) (ReplyTemplate, error) {
		var t ReplyTemplate
		err := s.Scan(&t.ID, &t.Title, &t.Body, &t.AuthorID, &t.CreatedAt)
		return t, err
	}, `SELECT id, title, body, author_id, created_at FROM reply_templates ORDER BY title, id LIMIT 200`)
}

func AddReplyTemplate(ctx context.Context, ex db.Executor, title, body string, authorID int) (int, error) {
	return ex.InsertID(ctx, `INSERT INTO reply_templates (title, body, author_id, created_at) VALUES (?,?,?,?)`, title, body, authorID, db.Now())
}

func ReplyTemplateAuthor(ctx context.Context, ex db.Executor, id int) (int, bool, error) {
	var a int
	err := ex.QueryRow(ctx, `SELECT author_id FROM reply_templates WHERE id = ?`, id).Scan(&a)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return a, err == nil, err
}

func DeleteReplyTemplate(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `DELETE FROM reply_templates WHERE id = ?`, id)
	return err
}

// StaffCounts are the queues waiting for staff, for the badges in the dashboard menu.
type StaffCounts struct {
	ListingReview, Bookings, Reports, LandlordIDs, StudentIDs, Disputes, Payouts, AgentApps int
}

func CountStaffQueues(ctx context.Context, ex db.Executor) (StaffCounts, error) {
	var c StaffCounts
	err := ex.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM listings WHERE status = 'pending'),
		(SELECT COUNT(*) FROM bookings WHERE status = 'pending'),
		(SELECT COUNT(*) FROM reports WHERE status IN ('pending','reviewing')),
		(SELECT COUNT(*) FROM landlord_verifications WHERE status = 'pending'),
		(SELECT COUNT(*) FROM student_verifications WHERE status = 'pending'),
		(SELECT COUNT(*) FROM orders WHERE status = 'disputed') + (SELECT COUNT(*) FROM deposits WHERE status = 'disputed'),
		(SELECT COUNT(*) FROM orders WHERE payout_status = 'queued') + (SELECT COUNT(*) FROM deposits WHERE payout_status = 'queued'),
		(SELECT COUNT(*) FROM agents WHERE status = 'pending')`).
		Scan(&c.ListingReview, &c.Bookings, &c.Reports, &c.LandlordIDs, &c.StudentIDs, &c.Disputes, &c.Payouts, &c.AgentApps)
	return c, err
}
