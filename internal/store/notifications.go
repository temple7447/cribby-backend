package store

import (
	"context"

	"campus-backend/internal/db"
)

// Notification is one message in a person's notification box.
type Notification struct {
	ID        int      `json:"id"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	URL       string   `json:"url"`
	ReadAt    *db.Time `json:"read_at"`
	CreatedAt db.Time  `json:"created_at"`
}

func AddNotification(ctx context.Context, ex db.Executor, userID int, title, body, url string) error {
	_, err := ex.Exec(ctx, `INSERT INTO notifications (user_id, title, body, url, created_at) VALUES (?,?,?,?,?)`,
		userID, title, body, url, db.Now())
	return err
}

// Notifications are the newest 50, plus how many are unread.
func Notifications(ctx context.Context, ex db.Executor, userID int) ([]Notification, int, error) {
	list, err := queryList(ctx, ex, func(s rowScanner) (Notification, error) {
		var n Notification
		err := s.Scan(&n.ID, &n.Title, &n.Body, &n.URL, &n.ReadAt, &n.CreatedAt)
		return n, err
	}, `SELECT id, title, body, url, read_at, created_at FROM notifications WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT 50`, userID)
	if err != nil {
		return nil, 0, err
	}
	var unread int
	err = ex.QueryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND read_at IS NULL`, userID).Scan(&unread)
	if list == nil {
		list = []Notification{}
	}
	return list, unread, err
}

func MarkNotificationsRead(ctx context.Context, ex db.Executor, userID int) error {
	_, err := ex.Exec(ctx, `UPDATE notifications SET read_at = ? WHERE user_id = ? AND read_at IS NULL`, db.Now(), userID)
	return err
}
