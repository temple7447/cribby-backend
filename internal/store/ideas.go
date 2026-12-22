package store

import (
	"context"

	"campus-backend/internal/db"
)

// Idea is one thing the owner may build later. Status moves idea -> next -> building -> shipped (or dropped).
type Idea struct {
	ID        int     `json:"id"`
	Title     string  `json:"title"`
	Notes     string  `json:"notes"`
	Status    string  `json:"status"`
	Impact    int     `json:"impact"` // 0 = not rated, 1 low, 2 medium, 3 high
	Effort    int     `json:"effort"` // 0 = not rated, 1 small, 2 medium, 3 big
	Position  int     `json:"position"`
	CreatedAt db.Time `json:"created_at"`
	UpdatedAt db.Time `json:"updated_at"`
}

var IdeaStatuses = []string{"idea", "next", "building", "shipped", "dropped"}

func scanIdea(s rowScanner) (Idea, error) {
	var i Idea
	err := s.Scan(&i.ID, &i.Title, &i.Notes, &i.Status, &i.Impact, &i.Effort, &i.Position, &i.CreatedAt, &i.UpdatedAt)
	return i, err
}

const ideaCols = `id, title, notes, status, impact, effort, position, created_at, updated_at`

func ListIdeas(ctx context.Context, ex db.Executor) ([]Idea, error) {
	return queryList(ctx, ex, scanIdea, `SELECT `+ideaCols+` FROM ideas ORDER BY position, id`)
}

func IdeaByID(ctx context.Context, ex db.Executor, id int) (*Idea, error) {
	return queryOne(ctx, ex, scanIdea, `SELECT `+ideaCols+` FROM ideas WHERE id = ?`, id)
}

// AddIdea puts a new idea at the end of its list.
func AddIdea(ctx context.Context, ex db.Executor, in Idea) (int, error) {
	var next int
	_ = ex.QueryRow(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM ideas`).Scan(&next)
	now := db.Now()
	return ex.InsertID(ctx, `INSERT INTO ideas (title, notes, status, impact, effort, position, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
		in.Title, in.Notes, in.Status, in.Impact, in.Effort, next, now, now)
}

func SaveIdea(ctx context.Context, ex db.Executor, in Idea) error {
	_, err := ex.Exec(ctx, `UPDATE ideas SET title = ?, notes = ?, status = ?, impact = ?, effort = ?, position = ?, updated_at = ? WHERE id = ?`,
		in.Title, in.Notes, in.Status, in.Impact, in.Effort, in.Position, db.Now(), in.ID)
	return err
}

func DeleteIdea(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `DELETE FROM ideas WHERE id = ?`, id)
	return err
}

// SwapIdeaPositions trades the places of two ideas (move up / move down).
func SwapIdeaPositions(ctx context.Context, ex db.Executor, a, b Idea) error {
	if _, err := ex.Exec(ctx, `UPDATE ideas SET position = ? WHERE id = ?`, b.Position, a.ID); err != nil {
		return err
	}
	_, err := ex.Exec(ctx, `UPDATE ideas SET position = ? WHERE id = ?`, a.Position, b.ID)
	return err
}
