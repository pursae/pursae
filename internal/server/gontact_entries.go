package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/mail"
	"wpgo/internal/store"
)

// Pursae Contact Form entries (the part of Flamingo that CF7 users expect): every accepted
// submission is stored before its mail is queued, so a message survives a failed delivery.
// Forms opt out with `do_not_store: true`; demo forms never store.

const (
	gontactRetentionOption = "gontact_entries_retention_days" // 0 = keep until deleted
	gontactEntriesPage     = "wpcf7-entries"
	gontactFeedbackPerMin  = 30 // submissions per IP and minute
	gontactRefillPerMin    = 30 // refills (CAPTCHA images) per IP and minute
)

// gontactMinFillSeconds is the quickest a human fills a form; faster posts with a valid signed
// timestamp are spam. A variable for tests.
var gontactMinFillSeconds = 3

// gontactTimestampField is the signed render time of a form ("unix.hmac").
const gontactTimestampField = "_wpcf7_ts"

// gontactHoneypotField is a text input humans never see; bots fill it.
const gontactHoneypotField = "_wpcf7_website"

func (s *Server) gontactSignTimestamp(unix int64) string {
	m := hmac.New(sha256.New, []byte(s.settings.String(gontactSecretKey)+"|ts"))
	m.Write([]byte(strconv.FormatInt(unix, 10)))
	return strconv.FormatInt(unix, 10) + "." + hex.EncodeToString(m.Sum(nil))[:24]
}

// gontactCheckTimestamp reports whether a timestamp was posted, whether its signature is valid and its age.
func (s *Server) gontactCheckTimestamp(v string, now time.Time) (present, valid bool, age int64) {
	if v == "" {
		return false, false, 0
	}
	unix, _, ok := strings.Cut(v, ".")
	n, err := strconv.ParseInt(unix, 10, 64)
	if !ok || err != nil || !hmac.Equal([]byte(s.gontactSignTimestamp(n)), []byte(v)) {
		return true, false, 0
	}
	return true, true, now.Unix() - n
}

// gontactRateOK counts one request of kind for the client's address.
func gontactRateOK(c *gin.Context, kind string, limit int) bool {
	return gooikeAllow("gontact-"+kind+":"+gooikeTruncateIP(clientIP(c)), limit)
}

// storeEntry writes the submission and remembers its id; nothing is stored for demo forms or do_not_store.
func (sub *gfSubmission) storeEntry() {
	if sub.form.demoMode() || sub.form.isTrue("do_not_store") {
		return
	}
	posted, _ := json.Marshal(sub.flatPosted())
	mailStatus := "queued"
	if sub.skipMail {
		mailStatus = "skipped"
	}
	err := sub.s.store.Pool.QueryRow(sub.ctx, `INSERT INTO gontact_entries (form_id, form_title, posted, ip, user_agent, page_url, status, mail_status,
		email_fields, user_id) VALUES ($1, $2, $3, $4, $5, $6, 'received', $7, $8, $9) RETURNING id`,
		sub.form.ID, sub.form.Title, posted, sub.remoteIP, truncate(sub.userAgent, 500), truncate(sub.pageURL, 2000), mailStatus,
		sub.emailFields(), sub.userID()).Scan(&sub.entryID)
	if err != nil {
		slog.Error("gontact form: store entry", "form", sub.form.ID, "err", err)
		sub.entryID = 0
	}
}

// emailFields are the names of the submission's e-mail fields, which the personal data exporter and
// eraser match the address on (privacy_sources.go): the email / email* fields and the fields the
// mails take their sender, Reply-To or (Mail (2), the autoresponder) recipient from. Other fields
// that may hold someone's address (a "friend's e-mail" text field, the message) are not the
// sender's. Never nil: an empty list (no e-mail field) is stored as such, NULL marks old entries.
func (sub *gfSubmission) emailFields() []string {
	return gfEmailFields(sub.form, sub.tags)
}

// gfEmailFields is emailFields of a form with the form-tags tags: also what entries stored before
// the e-mail fields were recorded are matched on, from the form's current template.
func gfEmailFields(form *gfForm, tags []*gfTag) []string {
	fields := map[string]bool{}
	email := map[string]bool{}
	for _, t := range tags {
		if t.Name == "" {
			continue
		}
		fields[t.Name] = true
		if t.BaseType == "email" {
			email[t.Name] = true
		}
	}
	refs := func(v string) {
		for _, m := range gfMailTagRe.FindAllStringSubmatch(v, -1) {
			if m[1] == "[" && m[4] == "]" {
				continue
			}
			// [_raw_x] and [_format_x] are field x too, as the mail engine resolves them (mailTag).
			n := strings.TrimPrefix(strings.TrimPrefix(m[2], "_raw_"), "_format_")
			if fields[n] {
				email[n] = true
			}
		}
	}
	if form != nil {
		for _, m := range []gfMail{form.Mail, form.Mail2} {
			refs(m.Sender)
			for _, h := range strings.Split(m.AdditionalHeaders, "\n") {
				if k, v, ok := strings.Cut(h, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "reply-to") {
					refs(v)
				}
			}
		}
		if form.Mail2.Active {
			refs(form.Mail2.Recipient)
		}
	}
	out := make([]string, 0, len(email))
	for n := range email {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// userID is the signed-in visitor's id, or nil.
func (sub *gfSubmission) userID() *int64 {
	if sub.user == nil || sub.user.ID <= 0 {
		return nil
	}
	return &sub.user.ID
}

func truncate(v string, n int) string {
	if len(v) > n {
		return v[:n]
	}
	return v
}

func (s *Server) gontactEntryMailStatus(ctx context.Context, id int64, status string) {
	if id <= 0 {
		return
	}
	if _, err := s.store.Pool.Exec(ctx, `UPDATE gontact_entries SET mail_status = $2 WHERE id = $1`, id, status); err != nil {
		slog.Warn("gontact form: entry mail status", "entry", id, "err", err)
	}
}

// gontactMailJob is the queued wp_mail payload of a stored entry: the message plus the entry the
// job reports its result to.
type gontactMailJob struct {
	mail.Message
	Entry int64 `json:"gontact_entry,omitempty"`
}

// gontactJobFinished records the outcome of a wp_mail job on its contact form entry: a mail queued
// again by the rate limit leaves the entry queued (the new job carries the entry), one that was
// deliberately not sent marks it skipped, anything else is gontactJobDelivered.
func (s *Server) gontactJobFinished(ctx context.Context, p map[string]any, run *mailJobRun, err error) {
	if err == nil && run != nil {
		if run.requeued {
			return
		}
		if run.notSent {
			if id, _ := p["gontact_entry"].(float64); id > 0 {
				s.gontactEntryMailStatus(ctx, int64(id), map[bool]string{true: gontactMailFile, false: "skipped"}[run.fileOnly])
			}
			return
		}
	}
	s.gontactJobDelivered(ctx, p, err)
}

// gontactJobDelivered is called by the wp_mail handler with the job's result.
func (s *Server) gontactJobDelivered(ctx context.Context, p map[string]any, err error) {
	id, _ := p["gontact_entry"].(float64)
	if id <= 0 {
		return
	}
	if err != nil {
		slog.Warn("gontact form: mail delivery failed", "entry", int64(id), "err", err)
		s.gontactEntryMailStatus(ctx, int64(id), "failed")
		return
	}
	s.gontactEntryMailStatus(ctx, int64(id), "sent")
}

// gontactEntriesCleanup applies the retention setting.
func (s *Server) gontactEntriesCleanup(ctx context.Context) error {
	// Finished mails do not keep their (base64) attachments in the jobs table.
	if _, err := s.store.Pool.Exec(ctx, `UPDATE jobs SET payload = payload - 'Attachments' WHERE name = 'wp_mail' AND status = 'done' AND payload ? 'Attachments'`); err != nil {
		return err
	}
	days := s.settings.Int(gontactRetentionOption)
	if days <= 0 {
		return nil
	}
	// The entries' retention also covers the copies in mails that could not be delivered.
	if _, err := s.store.Pool.Exec(ctx, `DELETE FROM jobs WHERE name = 'wp_mail' AND status = 'failed' AND payload ? 'gontact_entry'
		AND updated_at < now() - make_interval(days => $1)`, days); err != nil {
		return err
	}
	_, err := s.store.Pool.Exec(ctx, `DELETE FROM gontact_entries WHERE created_at < now() - make_interval(days => $1)`, days)
	return err
}

// gontactMailFile is the mail status of an entry whose mail reached nobody because no mailer is set up.
const gontactMailFile = "file"

// gontactMailLabels are the mail statuses as the Entries screen names them.
var gontactMailLabels = map[string]string{"sent": "Sent", "failed": "Failed", "queued": "Queued", "skipped": "Not sent (switched off)",
	gontactMailCapped: "Held back (e-mail limit)", gontactMailFile: "Not sent: e-mail is not set up"}

// gontactMailNotice warns on the Contact screens that form messages reach nobody by e-mail.
func (s *Server) gontactMailNotice(c *gin.Context) []notice {
	if ready, _ := s.asMailReady(); ready {
		return nil
	}
	msg := `<strong>Form messages do not reach you by e-mail.</strong> <span>E-mail is not set up on this site. The messages are kept under <a href="` + gontactAdminURL(gontactEntriesPage, nil) + `">Entries</a>.</span>`
	if s.mailSMTPOn() && s.msLoad().General.DoNotSend {
		msg = `<strong>Form messages do not reach you by e-mail.</strong> <span>“Do Not Send” is switched on in Pursae SMTP. The messages are kept under <a href="` + gontactAdminURL(gontactEntriesPage, nil) + `">Entries</a>.</span>`
	}
	if u := currentUser(c); u != nil && u.Can("manage_options", nil) {
		msg += ` <a class="button button-small" href="` + template.HTMLEscapeString(s.asMailFixURL()) + `">Set up e-mail</a>`
	}
	return []notice{{Type: "warning", Message: template.HTML(msg)}}
}

// gontactSeenMeta is the user meta with the newest entry the user saw on the Entries screen.
const (
	gontactSeenMeta  = "gontact_entries_seen"
	gontactUnreadMax = 99
)

// gontactUnread counts the entries that came in since the user last opened the Entries screen (at most
// gontactUnreadMax+1); before the first visit, those of the last week.
func (s *Server) gontactUnread(u *store.User) int {
	var n int
	ctx := context.Background()
	if _, ok := u.Meta[gontactSeenMeta]; ok {
		_ = s.store.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM gontact_entries WHERE id > $1 LIMIT $2) x`, forumMetaInt64(u.Meta, gontactSeenMeta), gontactUnreadMax+1).Scan(&n)
	} else {
		_ = s.store.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM gontact_entries WHERE created_at > now() - interval '7 days' LIMIT $1) x`, gontactUnreadMax+1).Scan(&n)
	}
	return n
}

// gontactMailCapped is the mail status of an entry whose mail the flood limit (notifyMailAllowed) held back.
const gontactMailCapped = "capped"

// gontactFailedMails counts entries whose mail failed, or was held back by the flood limit, in the last 7 days.
func (s *Server) gontactFailedMails(ctx context.Context) int {
	var n int
	_ = s.store.Pool.QueryRow(ctx, `SELECT count(*) FROM gontact_entries WHERE mail_status IN ('failed', 'capped') AND created_at > now() - interval '7 days'`).Scan(&n)
	return n
}

// Admin: Contact > Entries ----------------------------------------------------------

type gfEntryRow struct {
	ID                                                int64
	Form, Summary, Date, ISODate, IP, MailStatus, URL string
	ViewURL                                           string
}

type gfEntriesData struct {
	Rows                 []gfEntryRow
	Pagination           pagination
	Search, MailFilter   string
	FormFilter           int64
	Forms                []gfEntryFormOpt
	BulkNonce, ExportURL string
	Total, Failed        int
	Detail               *gfEntryDetail
	RetentionDays        int
	RetentionNonce       string
	CanManage            bool
	BackURL              string
	ColCount             int
}

type gfEntryFormOpt struct {
	ID       int64
	Title    string
	Selected bool
}

type gfEntryDetail struct {
	Form, Date, IP, UserAgent, PageURL, MailStatus string
	Fields                                         []gfEntryField
}

// gfEntryField is a field of an entry; File: an uploaded file, of which only the name is kept.
type gfEntryField struct {
	Name, Value string
	File        bool
}

func (s *Server) gontactEntriesScreen(c *gin.Context) {
	u := currentUser(c)
	if !u.Can("publish_pages", nil) {
		c.String(http.StatusForbidden, "Sorry, you are not allowed to access this page.")
		return
	}
	if c.Request.Method == http.MethodPost {
		s.gontactEntriesPost(c)
		return
	}
	formID, _ := strconv.ParseInt(c.Query("form"), 10, 64)
	mailFilter := c.Query("mail_status")
	search := strings.TrimSpace(c.Query("s"))
	where, args := gontactEntryWhere(formID, mailFilter, search)
	if c.Query("action") == "export" {
		if !s.checkNonce(c, "wpcf7-entries-export") {
			s.denyNonce(c)
			return
		}
		s.gontactEntriesCSV(c, where, args)
		return
	}
	d := gfEntriesData{Search: search, MailFilter: mailFilter, FormFilter: formID, CanManage: u.Can("manage_options", nil), ColCount: 6,
		BulkNonce: s.nonce(c, "wpcf7-entries-bulk"), RetentionNonce: s.nonce(c, "wpcf7-entries-retention"), RetentionDays: s.settings.Int(gontactRetentionOption),
		Failed: s.gontactFailedMails(c)}
	d.ExportURL = gontactAdminURL(gontactEntriesPage, url.Values{"action": {"export"}, "form": {c.Query("form")}, "mail_status": {mailFilter}, "s": {search},
		"_wpnonce": {s.nonce(c, "wpcf7-entries-export")}})
	if id, _ := strconv.ParseInt(c.Query("entry"), 10, 64); id > 0 {
		d.Detail = s.gontactEntryDetail(c, id)
		d.BackURL = gontactAdminURL(gontactEntriesPage, nil)
		if d.Detail == nil {
			c.String(http.StatusNotFound, "This entry does not exist.")
			return
		}
		s.adminPage(c, "admin?page="+gontactEntriesPage, "Entry", "contact_page_wpcf7-entries", "admin/gontact-entries", d, s.gontactMailNotice(c)...)
		return
	}
	var newest int64 // opening the list marks everything as seen: the menu's bubble starts over
	_ = s.store.Pool.QueryRow(c, `SELECT coalesce(max(id), 0) FROM gontact_entries`).Scan(&newest)
	if _, ok := u.Meta[gontactSeenMeta]; !ok || forumMetaInt64(u.Meta, gontactSeenMeta) != newest {
		_ = s.setUserMeta(c, u, gontactSeenMeta, newest)
	}
	page, _ := strconv.Atoi(c.DefaultQuery("paged", "1"))
	// Capped so (page-1)*perPage cannot overflow into a negative OFFSET.
	page = min(max(page, 1), store.MaxPage)
	const perPage = 20
	_ = s.store.Pool.QueryRow(c, `SELECT count(*) FROM gontact_entries `+where, args...).Scan(&d.Total)
	base := url.URL{Path: "/wp-admin/admin", RawQuery: url.Values{"page": {gontactEntriesPage}, "form": {c.Query("form")}, "mail_status": {mailFilter}, "s": {search}}.Encode()}
	d.Pagination = newPagination(d.Total, perPage, page, base)
	tagsOf := s.gontactEntryTags(c)
	q := fmt.Sprintf(`SELECT id, form_id, form_title, posted, ip, mail_status, created_at FROM gontact_entries %s ORDER BY created_at DESC, id DESC LIMIT %d OFFSET %d`, where, perPage, (page-1)*perPage)
	if rows, err := s.store.Pool.Query(c, q, args...); err == nil {
		for rows.Next() {
			var r gfEntryRow
			var raw []byte
			var at time.Time
			var fid int64
			if rows.Scan(&r.ID, &fid, &r.Form, &raw, &r.IP, &r.MailStatus, &at) != nil {
				continue
			}
			var m map[string]string
			_ = json.Unmarshal(raw, &m)
			r.Summary, r.MailStatus = gontactEntrySummary(m, tagsOf(fid)), defaultStr(gontactMailLabels[r.MailStatus], r.MailStatus)
			r.Date = s.adminStamp(c, at.In(s.loc()), "Y/m/d", "g:i a")
			r.ISODate = at.Format("2006-01-02T15:04:05Z07:00")
			r.ViewURL = gontactAdminURL(gontactEntriesPage, url.Values{"entry": {itoa64(r.ID)}})
			d.Rows = append(d.Rows, r)
		}
		rows.Close()
	}
	forms, _, _ := s.gontactForms(c, "", "title", "asc", 1, -1)
	for _, f := range forms {
		d.Forms = append(d.Forms, gfEntryFormOpt{ID: f.ID, Title: f.Title, Selected: f.ID == formID})
	}
	notes := s.gontactMailNotice(c)
	switch c.Query("message") {
	case "deleted":
		notes = append(notes, notice{Type: "success", Message: "Entries deleted.", Dismissible: true})
	case "retention":
		notes = append(notes, notice{Type: "success", Message: "Settings saved.", Dismissible: true})
	}
	if d.Failed > 0 {
		notes = append(notes, notice{Type: "warning", Message: template.HTML(fmt.Sprintf("%d form submission(s) in the last 7 days could not be delivered by e-mail. Their data is kept below.", d.Failed))})
	}
	s.adminPage(c, "admin?page="+gontactEntriesPage, "Entries", "contact_page_wpcf7-entries", "admin/gontact-entries", d, notes...)
}

func gontactEntryWhere(formID int64, mailStatus, search string) (string, []any) {
	var conds []string
	var args []any
	if formID > 0 {
		args = append(args, formID)
		conds = append(conds, "form_id = $"+strconv.Itoa(len(args)))
	}
	if mailStatus == "queued" || mailStatus == "sent" || mailStatus == "failed" || mailStatus == "skipped" || mailStatus == gontactMailCapped || mailStatus == gontactMailFile {
		args = append(args, mailStatus)
		conds = append(conds, "mail_status = $"+strconv.Itoa(len(args)))
	}
	if search != "" {
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search)+"%")
		n := strconv.Itoa(len(args))
		conds = append(conds, "(posted::text ILIKE $"+n+" OR ip ILIKE $"+n+")")
	}
	if len(conds) == 0 {
		return "", nil
	}
	return "WHERE " + strings.Join(conds, " AND "), args
}

func gfSortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// gontactEntryTags returns the fields of a form by its id, read once per form ("" for a deleted form).
func (s *Server) gontactEntryTags(ctx context.Context) func(int64) []*gfTag {
	known := map[int64][]*gfTag{}
	return func(id int64) []*gfTag {
		tags, ok := known[id]
		if !ok {
			if f, err := s.gontactForm(ctx, id); err == nil {
				_, tags = gfScan(f.Form, nil)
			}
			known[id] = tags
		}
		return tags
	}
}

// gfEntryKeys are the fields of an entry in the order of the form; fields the form no longer has follow
// in alphabetical order.
func gfEntryKeys(m map[string]string, tags []*gfTag) []string {
	var out []string
	for _, t := range tags {
		if _, ok := m[t.Name]; ok && t.Name != "" && !slices.Contains(out, t.Name) {
			out = append(out, t.Name)
		}
	}
	for _, k := range gfSortedKeys(m) {
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// gontactEntrySummary is the line of an entry in the list: who wrote (name and e-mail address) and the
// message first, then the other fields in the form's order.
func gontactEntrySummary(m map[string]string, tags []*gfTag) string {
	first := func(ok func(*gfTag) bool) string {
		for _, t := range tags {
			if m[t.Name] != "" && ok(t) {
				return t.Name
			}
		}
		return ""
	}
	keys := []string{
		first(func(t *gfTag) bool {
			return t.BaseType == "text" && (strings.Contains(strings.ToLower(t.Name), "name") || slices.Contains(t.Options, "autocomplete:name"))
		}),
		first(func(t *gfTag) bool { return t.BaseType == "email" }),
		first(func(t *gfTag) bool { return t.BaseType == "textarea" }),
	}
	for _, k := range gfEntryKeys(m, tags) {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	var parts []string
	for _, k := range keys {
		if m[k] != "" {
			parts = append(parts, k+": "+truncate(m[k], 60))
		}
		if len(parts) == 3 {
			break
		}
	}
	return strings.Join(parts, " | ")
}

func (s *Server) gontactEntryDetail(c *gin.Context, id int64) *gfEntryDetail {
	var raw []byte
	var at time.Time
	d := &gfEntryDetail{}
	var fid int64
	err := s.store.Pool.QueryRow(c, `SELECT form_id, form_title, posted, ip, user_agent, page_url, mail_status, created_at FROM gontact_entries WHERE id = $1`, id).
		Scan(&fid, &d.Form, &raw, &d.IP, &d.UserAgent, &d.PageURL, &d.MailStatus, &at)
	if err != nil {
		return nil
	}
	d.Date = s.adminDate(c, at.In(s.loc()), "Y/m/d") + " " + s.adminDate(c, at.In(s.loc()), "g:i a")
	var m map[string]string
	_ = json.Unmarshal(raw, &m)
	d.MailStatus = defaultStr(gontactMailLabels[d.MailStatus], d.MailStatus)
	tags := s.gontactEntryTags(c)(fid)
	for _, k := range gfEntryKeys(m, tags) {
		d.Fields = append(d.Fields, gfEntryField{Name: k, Value: m[k], File: m[k] != "" && slices.ContainsFunc(tags, func(t *gfTag) bool { return t.Name == k && t.BaseType == "file" })})
	}
	return d
}

func (s *Server) gontactEntriesPost(c *gin.Context) {
	switch c.PostForm("action") {
	case "retention":
		if !currentUser(c).Can("manage_options", nil) || !s.checkNonce(c, "wpcf7-entries-retention") {
			s.denyNonce(c)
			return
		}
		days, _ := strconv.Atoi(c.PostForm("retention_days"))
		if days < 0 {
			days = 0
		}
		_ = s.settings.Set(c, map[string]any{gontactRetentionOption: days})
		c.Redirect(http.StatusFound, gontactAdminURL(gontactEntriesPage, url.Values{"message": {"retention"}}))
	case "delete":
		if !s.checkNonce(c, "wpcf7-entries-bulk") {
			s.denyNonce(c)
			return
		}
		var ids []int64
		for _, v := range c.PostFormArray("entry[]") {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				ids = append(ids, n)
			}
		}
		if len(ids) > 0 {
			_, _ = s.store.Pool.Exec(c, `DELETE FROM gontact_entries WHERE id = ANY($1)`, ids)
		}
		c.Redirect(http.StatusFound, gontactAdminURL(gontactEntriesPage, url.Values{"message": {"deleted"}}))
	default:
		c.Redirect(http.StatusFound, gontactAdminURL(gontactEntriesPage, nil))
	}
}

// gontactEntriesCSV streams the filtered entries; cells starting with = + - @ are prefixed so a
// spreadsheet does not run a visitor's text as a formula.
func (s *Server) gontactEntriesCSV(c *gin.Context, where string, args []any) {
	rows, err := s.store.Pool.Query(c, `SELECT id, form_title, posted, ip, mail_status, created_at FROM gontact_entries `+where+` ORDER BY created_at, id LIMIT 50000`, args...)
	if err != nil {
		c.String(http.StatusInternalServerError, "Could not read the entries.")
		return
	}
	defer rows.Close()
	type rec struct {
		id         int64
		form, ip   string
		mailStatus string
		at         time.Time
		posted     map[string]string
	}
	var all []rec
	cols := map[string]string{}
	for rows.Next() {
		var r rec
		var raw []byte
		if rows.Scan(&r.id, &r.form, &raw, &r.ip, &r.mailStatus, &r.at) != nil {
			continue
		}
		_ = json.Unmarshal(raw, &r.posted)
		for k := range r.posted {
			cols[k] = ""
		}
		all = append(all, r)
	}
	names := gfSortedKeys(cols)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="contact-form-entries.csv"`)
	w := csv.NewWriter(c.Writer)
	safe := func(v string) string {
		if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
			return "'" + v
		}
		return v
	}
	_ = w.Write(append([]string{"ID", "Form", "Date", "IP", "Mail status"}, names...))
	for _, r := range all {
		line := []string{itoa64(r.id), safe(r.form), r.at.UTC().Format(time.RFC3339), r.ip, r.mailStatus}
		for _, n := range names {
			line = append(line, safe(r.posted[n]))
		}
		_ = w.Write(line)
	}
	w.Flush()
}
