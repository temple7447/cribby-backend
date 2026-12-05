package store

import (
	"context"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
)

const storyCols = `s.id, s.user_id, s.kind, s.campus, s.body, s.status, s.created_at, u.display_name, u.name, u.email`

func scanStory(r rowScanner) (model.Story, error) {
	var st model.Story
	var display, name string
	err := r.Scan(&st.ID, &st.UserID, &st.Kind, &st.Campus, &st.Body, &st.Status, &st.CreatedAt, &display, &name, &st.Email)
	st.FirstName = firstName(display, name)
	return st, err
}

func CreateStory(ctx context.Context, ex db.Executor, userID int, kind, campus, body string) (int, error) {
	return ex.InsertID(ctx, `INSERT INTO success_stories (user_id, kind, campus, body, status, created_at) VALUES (?,?,?,?,'pending',?)`,
		userID, kind, campus, body, db.Now())
}

func StoryByID(ctx context.Context, ex db.Executor, id int) (*model.Story, error) {
	return queryOne(ctx, ex, scanStory, `SELECT `+storyCols+` FROM success_stories s JOIN users u ON u.id = s.user_id WHERE s.id = ?`, id)
}

func ListStories(ctx context.Context, ex db.Executor, status string, limit int) ([]model.Story, error) {
	return queryList(ctx, ex, scanStory, `SELECT `+storyCols+` FROM success_stories s JOIN users u ON u.id = s.user_id
		WHERE s.status = ? ORDER BY s.created_at DESC, s.id DESC LIMIT ?`, status, limit)
}

// CountOpenStories is how many of the person's stories are waiting or published (rejected ones don't count).
func CountOpenStories(ctx context.Context, ex db.Executor, userID int) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM success_stories WHERE user_id = ? AND status <> 'rejected'`, userID).Scan(&n)
	return n, err
}

func SetStoryStatus(ctx context.Context, ex db.Executor, id int, status string) (bool, error) {
	res, err := ex.Exec(ctx, `UPDATE success_stories SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func DeleteStory(ctx context.Context, ex db.Executor, id int) (bool, error) {
	return deleteWhere(ctx, ex, `DELETE FROM success_stories WHERE id = ?`, id)
}
