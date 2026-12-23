package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

// WebBuilderSubmission is one stored submit of a builder form (web_builder_form_submissions).
type WebBuilderSubmission struct {
	ID        int64
	PostID    int64
	SectionID string
	FormTitle string
	PageURL   string
	Fields    map[string]string
	IP        string
	Mailed    bool
	CreatedAt time.Time
	// EmailFields are the names of the form's e-mail fields (personal data export and erasure match
	// the address on them; stored as an empty list when nil, NULL marks rows of older releases). The
	// list does not read them back.
	EmailFields []string
	// UserID is the signed-in visitor, 0 for anonymous ones.
	UserID int64
	// Spam says why the submission looks like spam (it was not mailed), "" for a message.
	Spam string
}

// How much spam is kept: whichever is reached first.
const (
	wbSpamKeepDays = 30
	wbSpamKeepRows = 1000
)

const wbSubmissionCols = `id, post_id, section_id, form_title, page_url, fields, ip, mailed, created_at, spam, coalesce(user_id, 0)`

// AddSubmission stores a submission and fills ID and CreatedAt.
func (w WebBuilderDB) AddSubmission(ctx context.Context, s *WebBuilderSubmission) error {
	raw, err := json.Marshal(s.Fields)
	if err != nil {
		return err
	}
	emailFields := s.EmailFields
	if emailFields == nil {
		emailFields = []string{}
	}
	var uid *int64
	if s.UserID > 0 {
		uid = &s.UserID
	}
	if err := w.q.QueryRow(ctx, `INSERT INTO web_builder_form_submissions (post_id, section_id, form_title, page_url, fields, ip, mailed, email_fields, user_id, spam)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id, created_at`,
		s.PostID, s.SectionID, s.FormTitle, s.PageURL, raw, s.IP, s.Mailed, emailFields, uid, s.Spam).Scan(&s.ID, &s.CreatedAt); err != nil {
		return err
	}
	if s.Spam == "" {
		return nil
	}
	// Robots must not fill the database: old spam goes when new spam comes.
	_, err = w.q.Exec(ctx, `DELETE FROM web_builder_form_submissions WHERE spam <> '' AND (created_at < $1
		OR id <= coalesce((SELECT id FROM web_builder_form_submissions WHERE spam <> '' ORDER BY id DESC LIMIT 1 OFFSET $2), 0))`,
		time.Now().UTC().AddDate(0, 0, -wbSpamKeepDays), wbSpamKeepRows)
	return err
}

// SetSubmissionMailed records that the message of a stored submission was queued.
func (w WebBuilderDB) SetSubmissionMailed(ctx context.Context, id int64, mailed bool) error {
	_, err := w.q.Exec(ctx, `UPDATE web_builder_form_submissions SET mailed = $2 WHERE id = $1`, id, mailed)
	return err
}

// SetSubmissionNotSpam makes a message of a submission taken for spam; false when it was none.
func (w WebBuilderDB) SetSubmissionNotSpam(ctx context.Context, id int64) (bool, error) {
	tag, err := w.q.Exec(ctx, `UPDATE web_builder_form_submissions SET spam = '' WHERE id = $1 AND spam <> ''`, id)
	return tag.RowsAffected() > 0, err
}

// Submissions lists the stored messages, or the spam, newest first.
func (w WebBuilderDB) Submissions(ctx context.Context, spam bool, limit, offset int) ([]WebBuilderSubmission, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := w.q.Query(ctx, `SELECT `+wbSubmissionCols+` FROM web_builder_form_submissions
		WHERE (spam <> '') = $1 ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`, spam, limit, offset)
	return scanWBSubmissions(rows, err)
}

// SubmissionsByID loads the submissions with these ids.
func (w WebBuilderDB) SubmissionsByID(ctx context.Context, ids []int64) ([]WebBuilderSubmission, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := w.q.Query(ctx, `SELECT `+wbSubmissionCols+` FROM web_builder_form_submissions WHERE id = ANY($1) ORDER BY id`, ids)
	return scanWBSubmissions(rows, err)
}

func scanWBSubmissions(rows pgx.Rows, err error) ([]WebBuilderSubmission, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebBuilderSubmission{}
	for rows.Next() {
		var s WebBuilderSubmission
		var raw []byte
		if err := rows.Scan(&s.ID, &s.PostID, &s.SectionID, &s.FormTitle, &s.PageURL, &raw, &s.IP, &s.Mailed, &s.CreatedAt, &s.Spam, &s.UserID); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &s.Fields)
		out = append(out, s)
	}
	return out, rows.Err()
}

// CountSubmissions is the number of stored messages and of submissions taken for spam.
func (w WebBuilderDB) CountSubmissions(ctx context.Context) (messages, spam int, err error) {
	err = w.q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE spam = ''), count(*) FILTER (WHERE spam <> '') FROM web_builder_form_submissions`).Scan(&messages, &spam)
	return messages, spam, err
}

// DeleteSubmissions deletes the submissions with these ids and returns how many (no ids: none).
func (w WebBuilderDB) DeleteSubmissions(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := w.q.Exec(ctx, `DELETE FROM web_builder_form_submissions WHERE id = ANY($1)`, ids)
	return tag.RowsAffected(), err
}

// DeleteAllSubmissions empties the list of messages, or of spam, and returns how many rows went.
func (w WebBuilderDB) DeleteAllSubmissions(ctx context.Context, spam bool) (int64, error) {
	tag, err := w.q.Exec(ctx, `DELETE FROM web_builder_form_submissions WHERE (spam <> '') = $1`, spam)
	return tag.RowsAffected(), err
}
