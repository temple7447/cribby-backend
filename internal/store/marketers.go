package store

import (
	"context"

	"campus-backend/internal/db"
	"campus-backend/internal/model"
)

const marketerSelect = `SELECT m.user_id, m.code, m.start_date, m.created_at, u.name, u.email
	FROM marketers m JOIN users u ON u.id = m.user_id `

func scanMarketer(s rowScanner) (model.Marketer, error) {
	var m model.Marketer
	err := s.Scan(&m.UserID, &m.Code, &m.StartDate, &m.CreatedAt, &m.Name, &m.Email)
	return m, err
}

func MarketerByUser(ctx context.Context, ex db.Executor, userID int) (*model.Marketer, error) {
	return queryOne(ctx, ex, scanMarketer, marketerSelect+`WHERE m.user_id = ?`, userID)
}

func ListMarketers(ctx context.Context, ex db.Executor) ([]model.Marketer, error) {
	return queryList(ctx, ex, scanMarketer, marketerSelect+`ORDER BY m.created_at, m.user_id`)
}

func SaveMarketer(ctx context.Context, ex db.Executor, userID int, code, start string) error {
	_, err := ex.Exec(ctx, `INSERT INTO marketers (user_id, code, start_date, created_at) VALUES (?,?,?,?)
		ON CONFLICT (user_id) DO UPDATE SET code = excluded.code, start_date = excluded.start_date`,
		userID, code, start, db.Now())
	return err
}

// RemoveMarketer takes the role away with its targets, tasks and logged work. Their referral code and the
// people who joined through it are kept. Run inside a transaction.
func RemoveMarketer(ctx context.Context, tx db.Executor, userID int) error {
	for _, table := range []string{"marketer_entries", "marketer_tasks", "marketer_targets", "marketers"} {
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE user_id = ?`, userID); err != nil {
			return err
		}
	}
	return nil
}

// SetMarketerTarget sets one month's targets. With keep set, a month that already has targets is left alone.
func SetMarketerTarget(ctx context.Context, ex db.Executor, userID, month int, t model.MarketerNumbers, keep bool) error {
	conflict := `DO UPDATE SET homes = excluded.homes, signups = excluded.signups,
		groups_reached = excluded.groups_reached, stories = excluded.stories`
	if keep {
		conflict = `DO NOTHING`
	}
	_, err := ex.Exec(ctx, `INSERT INTO marketer_targets (user_id, month_no, homes, signups, groups_reached, stories)
		VALUES (?,?,?,?,?,?) ON CONFLICT (user_id, month_no) `+conflict,
		userID, month, t.Homes, t.Signups, t.Groups, t.Stories)
	return err
}

// MarketerTargets returns the targets that were set, keyed by month number.
func MarketerTargets(ctx context.Context, ex db.Executor, userID int) (map[int]model.MarketerNumbers, error) {
	type row struct {
		month int
		n     model.MarketerNumbers
	}
	rows, err := queryList(ctx, ex, func(s rowScanner) (row, error) {
		var r row
		err := s.Scan(&r.month, &r.n.Homes, &r.n.Signups, &r.n.Groups, &r.n.Stories)
		return r, err
	}, `SELECT month_no, homes, signups, groups_reached, stories FROM marketer_targets WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	out := map[int]model.MarketerNumbers{}
	for _, r := range rows {
		out[r.month] = r.n
	}
	return out, nil
}

// MarketerDone counts what was achieved in [from, to). Homes are approved listings posted by the marketer or
// by someone who joined with their code.
func MarketerDone(ctx context.Context, ex db.Executor, m model.Marketer, from, to db.Time) (model.MarketerNumbers, error) {
	var n model.MarketerNumbers
	err := ex.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM listings WHERE status = 'approved' AND created_at >= ? AND created_at < ?
			AND (owner_id = ? OR owner_id IN (SELECT user_id FROM referrals WHERE code = ?))),
		(SELECT COUNT(*) FROM referrals WHERE code = ? AND created_at >= ? AND created_at < ?),
		(SELECT COUNT(*) FROM marketer_entries WHERE user_id = ? AND kind = 'group' AND created_at >= ? AND created_at < ?),
		(SELECT COUNT(*) FROM marketer_entries WHERE user_id = ? AND kind = 'story' AND created_at >= ? AND created_at < ?)`,
		from, to, m.UserID, m.Code,
		m.Code, from, to,
		m.UserID, from, to,
		m.UserID, from, to).Scan(&n.Homes, &n.Signups, &n.Groups, &n.Stories)
	return n, err
}

func MarketerTasks(ctx context.Context, ex db.Executor, userID int) ([]model.MarketerTask, error) {
	return queryList(ctx, ex, func(s rowScanner) (model.MarketerTask, error) {
		var t model.MarketerTask
		err := s.Scan(&t.ID, &t.UserID, &t.Title, &t.Details, &t.DueDate, &t.Done, &t.Note, &t.CreatedAt)
		return t, err
	}, `SELECT id, user_id, title, details, due_date, done, note, created_at FROM marketer_tasks
		WHERE user_id = ? ORDER BY done, CASE WHEN due_date = '' THEN 1 ELSE 0 END, due_date, id`, userID)
}

func AddMarketerTask(ctx context.Context, ex db.Executor, userID int, title, details, due string) error {
	_, err := ex.Exec(ctx, `INSERT INTO marketer_tasks (user_id, title, details, due_date, done, note, created_at)
		VALUES (?,?,?,?,?,'',?)`, userID, title, details, due, false, db.Now())
	return err
}

// UpdateMarketerTask lets the marketer tick off their own task and leave a note on it.
func UpdateMarketerTask(ctx context.Context, ex db.Executor, id, userID int, done bool, note string) (bool, error) {
	res, err := ex.Exec(ctx, `UPDATE marketer_tasks SET done = ?, note = ? WHERE id = ? AND user_id = ?`, done, note, id, userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func DeleteMarketerTask(ctx context.Context, ex db.Executor, id int) (bool, error) {
	return deleteWhere(ctx, ex, `DELETE FROM marketer_tasks WHERE id = ?`, id)
}

// MarketerEntries returns the newest logged work first.
func MarketerEntries(ctx context.Context, ex db.Executor, userID int) ([]model.MarketerEntry, error) {
	return queryList(ctx, ex, func(s rowScanner) (model.MarketerEntry, error) {
		var e model.MarketerEntry
		err := s.Scan(&e.ID, &e.UserID, &e.Kind, &e.Title, &e.Detail, &e.People, &e.CreatedAt)
		return e, err
	}, `SELECT id, user_id, kind, title, detail, people, created_at FROM marketer_entries
		WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT 300`, userID)
}

// MarketerLogged reports whether this person already logged the same group or story, so it can't count twice.
func MarketerLogged(ctx context.Context, ex db.Executor, userID int, kind, title string) (bool, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM marketer_entries WHERE user_id = ? AND kind = ? AND LOWER(title) = LOWER(?)`,
		userID, kind, title).Scan(&n)
	return n > 0, err
}

func AddMarketerEntry(ctx context.Context, ex db.Executor, userID int, kind, title, detail string, people int) error {
	_, err := ex.Exec(ctx, `INSERT INTO marketer_entries (user_id, kind, title, detail, people, created_at) VALUES (?,?,?,?,?,?)`,
		userID, kind, title, detail, people, db.Now())
	return err
}

// DeleteMarketerEntry removes logged work; userID 0 (an admin) removes anyone's.
func DeleteMarketerEntry(ctx context.Context, ex db.Executor, id, userID int) (bool, error) {
	if userID == 0 {
		return deleteWhere(ctx, ex, `DELETE FROM marketer_entries WHERE id = ?`, id)
	}
	return deleteWhere(ctx, ex, `DELETE FROM marketer_entries WHERE id = ? AND user_id = ?`, id, userID)
}
