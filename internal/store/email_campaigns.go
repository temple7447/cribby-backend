package store

import (
	"context"
	"strings"

	"campus-backend/internal/db"
)

// EmailCampaign is one marketing email the team wrote. Status: draft -> sending -> done (or cancelled).
type EmailCampaign struct {
	ID         int      `json:"id"`
	Subject    string   `json:"subject"`
	Body       string   `json:"body"`
	Button     string   `json:"button"`
	ButtonURL  string   `json:"button_url"`
	Audience   string   `json:"audience"`
	Status     string   `json:"status"`
	Total      int      `json:"total"`
	Sent       int      `json:"sent"`
	Failed     int      `json:"failed"`
	CreatedAt  db.Time  `json:"created_at"`
	StartedAt  *db.Time `json:"started_at"`
	FinishedAt *db.Time `json:"finished_at"`
}

var EmailAudiences = []string{"all", "students", "landlords", "agents"}

const campaignCols = `id, subject, body, button, button_url, audience, status, total, sent, failed, created_at, started_at, finished_at`

func scanCampaign(s rowScanner) (EmailCampaign, error) {
	var c EmailCampaign
	err := s.Scan(&c.ID, &c.Subject, &c.Body, &c.Button, &c.ButtonURL, &c.Audience, &c.Status, &c.Total, &c.Sent, &c.Failed, &c.CreatedAt, &c.StartedAt, &c.FinishedAt)
	return c, err
}

// audienceWhere is who may be emailed: a verified email, not suspended, not unsubscribed, and in the chosen group.
func audienceWhere(audience string) string {
	where := `u.verification_status = 'verified' AND u.is_suspended = FALSE AND u.marketing_opt_out = FALSE`
	isLandlord := `u.id IN (SELECT owner_id FROM listings WHERE owner_id IS NOT NULL)`
	isAgent := `u.id IN (SELECT user_id FROM agents WHERE status = 'approved')`
	switch audience {
	case "landlords":
		where += ` AND ` + isLandlord
	case "agents":
		where += ` AND ` + isAgent
	case "students":
		where += ` AND NOT ` + isLandlord + ` AND NOT ` + isAgent
	}
	return where
}

func CountAudience(ctx context.Context, ex db.Executor, audience string) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM users u WHERE `+audienceWhere(audience)).Scan(&n)
	return n, err
}

func ListEmailCampaigns(ctx context.Context, ex db.Executor) ([]EmailCampaign, error) {
	return queryList(ctx, ex, scanCampaign, `SELECT `+campaignCols+` FROM email_campaigns ORDER BY id DESC LIMIT 100`)
}

func EmailCampaignByID(ctx context.Context, ex db.Executor, id int) (*EmailCampaign, error) {
	return queryOne(ctx, ex, scanCampaign, `SELECT `+campaignCols+` FROM email_campaigns WHERE id = ?`, id)
}

func AddEmailCampaign(ctx context.Context, ex db.Executor, c EmailCampaign, by int) (int, error) {
	return ex.InsertID(ctx, `INSERT INTO email_campaigns (subject, body, button, button_url, audience, status, created_by, created_at) VALUES (?,?,?,?,?,'draft',?,?)`,
		c.Subject, c.Body, c.Button, c.ButtonURL, c.Audience, by, db.Now())
}

// UpdateEmailDraft changes a campaign that has not been sent yet.
func UpdateEmailDraft(ctx context.Context, ex db.Executor, c EmailCampaign) error {
	_, err := ex.Exec(ctx, `UPDATE email_campaigns SET subject = ?, body = ?, button = ?, button_url = ?, audience = ? WHERE id = ? AND status = 'draft'`,
		c.Subject, c.Body, c.Button, c.ButtonURL, c.Audience, c.ID)
	return err
}

func DeleteEmailDraft(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `DELETE FROM email_campaigns WHERE id = ? AND status = 'draft'`, id)
	return err
}

// StartEmailCampaign moves a draft to sending and fixes how many people it is for.
func StartEmailCampaign(ctx context.Context, ex db.Executor, id, total int) error {
	_, err := ex.Exec(ctx, `UPDATE email_campaigns SET status = 'sending', total = ?, started_at = ? WHERE id = ? AND status = 'draft'`, total, db.Now(), id)
	return err
}

func CancelEmailCampaign(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `UPDATE email_campaigns SET status = 'cancelled', finished_at = ? WHERE id = ? AND status = 'sending'`, db.Now(), id)
	return err
}

func FinishEmailCampaign(ctx context.Context, ex db.Executor, id int) error {
	_, err := ex.Exec(ctx, `UPDATE email_campaigns SET status = 'done', finished_at = ? WHERE id = ? AND status = 'sending'`, db.Now(), id)
	return err
}

func SendingEmailCampaigns(ctx context.Context, ex db.Executor) ([]EmailCampaign, error) {
	return queryList(ctx, ex, scanCampaign, `SELECT `+campaignCols+` FROM email_campaigns WHERE status = 'sending' ORDER BY id`)
}

// EmailRecipient is one person still to get a campaign.
type EmailRecipient struct {
	ID    int
	Email string
}

// NextEmailRecipients is the next people in the audience who have not been tried for this campaign yet.
func NextEmailRecipients(ctx context.Context, ex db.Executor, campaignID int, audience string, limit int) ([]EmailRecipient, error) {
	scan := func(s rowScanner) (EmailRecipient, error) {
		var r EmailRecipient
		err := s.Scan(&r.ID, &r.Email)
		return r, err
	}
	return queryList(ctx, ex, scan, `SELECT u.id, u.email FROM users u WHERE `+audienceWhere(audience)+
		` AND NOT EXISTS (SELECT 1 FROM email_campaign_sends x WHERE x.campaign_id = ? AND x.user_id = u.id) ORDER BY u.id LIMIT ?`, campaignID, limit)
}

// RecordEmailSend notes that a person was tried, and bumps the campaign's sent or failed count.
func RecordEmailSend(ctx context.Context, ex db.Executor, campaignID, userID int, ok bool) error {
	if _, err := ex.Exec(ctx, `INSERT INTO email_campaign_sends (campaign_id, user_id, ok, sent_at) VALUES (?,?,?,?)`, campaignID, userID, ok, db.Now()); err != nil {
		return err
	}
	col := "sent"
	if !ok {
		col = "failed"
	}
	_, err := ex.Exec(ctx, `UPDATE email_campaigns SET `+col+` = `+col+` + 1 WHERE id = ?`, campaignID)
	return err
}

// EmailsSentSince counts marketing emails that went out at or after a time (the daily limit).
func EmailsSentSince(ctx context.Context, ex db.Executor, since db.Time) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM email_campaign_sends WHERE sent_at >= ?`, since).Scan(&n)
	return n, err
}

func SetMarketingOptOut(ctx context.Context, ex db.Executor, userID int, out bool) error {
	_, err := ex.Exec(ctx, `UPDATE users SET marketing_opt_out = ? WHERE id = ?`, out, userID)
	return err
}

func CountUnsubscribed(ctx context.Context, ex db.Executor) (int, error) {
	var n int
	err := ex.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE marketing_opt_out = TRUE`).Scan(&n)
	return n, err
}

// CleanLine trims one-line text.
func CleanLine(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")) }
