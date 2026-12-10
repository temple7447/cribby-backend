package model

import "campus-backend/internal/db"

// Marketer is someone paid to bring people to Cribby. Their code counts who they brought.
type Marketer struct {
	UserID    int     `json:"user_id"`
	Code      string  `json:"code"`
	StartDate string  `json:"start_date"` // YYYY-MM-DD, day one of month 1
	CreatedAt db.Time `json:"created_at"`
	Name      string  `json:"name"`
	Email     string  `json:"email"`
}

// MarketerNumbers is used both for a month's targets and for what was actually done.
type MarketerNumbers struct {
	Homes   int `json:"homes"`
	Signups int `json:"signups"`
	Groups  int `json:"groups"`
	Stories int `json:"stories"`
}

type MarketerTask struct {
	ID        int     `json:"id"`
	UserID    int     `json:"user_id"`
	Title     string  `json:"title"`
	Details   string  `json:"details"`
	DueDate   string  `json:"due_date"` // YYYY-MM-DD, or empty
	Done      bool    `json:"done"`
	Note      string  `json:"note"` // the marketer's own note
	CreatedAt db.Time `json:"created_at"`
}

// MarketerEntry is work the marketer logs by hand: a group reached, a success story or a weekly report.
type MarketerEntry struct {
	ID        int     `json:"id"`
	UserID    int     `json:"user_id"`
	Kind      string  `json:"kind"` // group | story | report
	Title     string  `json:"title"`
	Detail    string  `json:"detail"`
	People    int     `json:"people"` // group members, or people reached that week
	CreatedAt db.Time `json:"created_at"`
}
