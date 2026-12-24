package server

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/db"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// Personal data exporters and erasers of the built-in plugins that store what visitors and members
// type or leave behind (registered in privacy_registry.go):
//
//   - Pursae Contact Form entries (gontact_entries) and Web Builder form submissions
//     (web_builder_form_submissions, which the code-defined forms share): the submissions that carry
//     the address in one of the form's e-mail fields, or that the person's account sent while signed
//     in (formEntryMatch). Erased by deleting them, like Flamingo's eraser.
//   - Maintenance mode subscribers (maintenance_subscribers): deleted.
//   - Pursae Forum: the member's topics and replies, forum profile fields, likes, points,
//     subscriptions and the reports they filed. Erasure anonymizes, like WordPress's comment eraser:
//     the posts stay published as "Deleted user" without author or IP, likes they gave stay
//     anonymous (no other member's points change), and their points, subscriptions and forum
//     profile go; the account and its forum sign-in stay (forumPrivacyEraser).
//   - Pursae Commerce customer data (billing / shipping fields of the account), saved payment
//     methods and gift cards (WooCommerce's customer data and payment token exporters / erasers). A
//     saved card an open subscription renews with is kept (deleting the row would not stop the
//     renewal, which charges the token stored on the subscription).
//   - Queued jobs: finished wp_mail jobs addressed to the person (copies of the e-mail log) or
//     contact form notifications answering to them, and finished or failed contact form webhook
//     deliveries whose posted data holds the address (copies of the entry, with the visitor's IP).
//   - Security and activity logs of the account: exported, retained (legitimate interest; each has
//     its own retention period).
//
// Everything is matched on the e-mail address (case-insensitive, whole value) and, where rows hang
// off an account, on the id of the user with that address. No other person's rows are touched: form
// messages match on the form's e-mail fields only, so an address someone typed into another field
// (a "friend's e-mail" field, a message that is just an address) neither makes the message that
// person's nor hides it from its sender.
//
// Tables with visitor data that no exporter reads, and why:
//   - analytics_events: a daily-salted visitor hash, no IP, address or account; nothing links a row
//     to a person (Pursae Analytics, docs/analytics-features.md).
//   - gooike_consent_log: the cookie consent proof (random consent id, truncated IP, hashed user
//     agent). It cannot be matched to an address, and it is the record the site must keep to prove
//     consent; it is deleted after the configured retention.
//   - seogo_404, pixelgo_log, goo_webhook_deliveries, hg_webhook_deliveries, wpmailsmtp_debug_events:
//     technical logs with retention or size limits; no address column to match on.
//   - goo_sessions: carts of open sessions, deleted when they expire.
//   - goo_order_notes, goo_bookings, goo_gift_card_activity, goo_coupons.used_by: parts of orders and
//     their accounting, which follow the order erasure setting and the account.
//   - adminsec_challenges, adminsec_lockouts: short-lived sign-in challenges and lockouts.
//   - sessions, app_passwords, oauth_tokens, adminsec_devices, adminsec_factors: the account's
//     credentials; session tokens are exported by the core, all go with the account.
//   - privacy_requests: the request record itself, as WordPress keeps it.

// privacyUserID is the id of the account with the address, or 0 (a visitor without an account).
func privacyUserID(ctx context.Context, s *Server, email string) int64 {
	var id int64
	_ = s.store.Pool.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1) ORDER BY id LIMIT 1`, email).Scan(&id)
	return id
}

// privacyDate formats t with the site's date and time format and zone.
func (s *Server) privacyDate(t time.Time) string {
	return wp.FormatDate(t.In(s.loc()), s.settings.String("date_format")+" "+s.settings.String("time_format"))
}

// privacyTableExists reports whether a table a plugin creates on activation is there.
func privacyTableExists(ctx context.Context, s *Server, table string) bool {
	ok, _ := db.RelationExists(ctx, s.store.Pool, table)
	return ok
}

// privacyCollect runs sql with args and appends one item per row to g; the group is returned only
// when it has items.
func privacyCollect(ctx context.Context, s *Server, g exportGroup, sql string, args []any, scan func(pgxRows) []exportItem) []exportGroup {
	rows, err := s.store.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil
	}
	for rows.Next() {
		if item := scan(rows); item != nil {
			g.Items = append(g.Items, item)
		}
	}
	rows.Close()
	if len(g.Items) == 0 {
		return nil
	}
	return []exportGroup{g}
}

// formEmailFallbackNames are the field names that count as the sender's e-mail field in a stored
// form message without e-mail field metadata (stored before the release that records it, migration
// 0110): the default e-mail field of Pursae Contact Form ("your-email") and of Web Builder and code
// forms ("email"), and the common spellings. Such a message also matches on the names the Contact
// Form tag generator gives e-mail fields (formEmailFallbackPattern: "email-391") and, for a Contact
// Form entry or webhook delivery, on the e-mail fields of its form's current template
// (gontactLegacyEmailFields). A field with any other name is not matched, because matching every
// field would hand one person's message to whoever's address appears in it.
var formEmailFallbackNames = []string{"email", "e-mail", "your-email", "eposta"}

// formEmailFallbackPattern is the name the Contact Form tag generator gives a new email field
// (web/admin/assets/gontact/admin.js: type + "-" + a number), matched case-insensitively.
const formEmailFallbackPattern = `^e-?mail-[0-9]+$`

// formEntryMatch is the SQL condition "the form message is the person's": an address field of the
// JSON object fieldsCol is the address $1, or the message was sent by the account $2 (0: no account)
// while signed in (userCol). The address fields are the names in emailFieldsCol (a text[] or a
// JSON array; NULL for old messages, which fall back to formEmailFallbackNames and
// formEmailFallbackPattern, case-insensitive, and, when formCol is set, to the names $3 (a JSON
// object of form id to e-mail fields, gontactLegacyEmailFields) lists for the message's form).
func formEntryMatch(fieldsCol, emailFieldsCol, userCol, formCol string) string {
	legacy := ""
	if formCol != "" {
		legacy = ` OR kv.key IN (SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof($3::jsonb -> ((` + formCol + `)::text)) = 'array'
				THEN $3::jsonb -> ((` + formCol + `)::text) ELSE '[]'::jsonb END))`
	}
	return `((` + userCol + `) IS NOT NULL AND $2::bigint <> 0 AND (` + userCol + `) = $2::bigint
		OR EXISTS (SELECT 1 FROM jsonb_each_text(CASE WHEN jsonb_typeof(` + fieldsCol + `) = 'object' THEN ` + fieldsCol + ` ELSE '{}'::jsonb END) kv
		WHERE lower(btrim(kv.value)) = lower($1) AND CASE WHEN (` + emailFieldsCol + `) IS NULL
			THEN lower(kv.key) = ANY('{` + strings.Join(formEmailFallbackNames, ",") + `}'::text[])
				OR lower(kv.key) ~ '` + formEmailFallbackPattern + `'` + legacy + `
			ELSE kv.key = ANY(` + emailFieldsCol + `) END))`
}

// gontactEntryMatch and wbSubmissionMatch are formEntryMatch of the two tables.
var (
	gontactEntryMatch = formEntryMatch("posted", "email_fields", "user_id", "form_id")
	wbSubmissionMatch = formEntryMatch("fields", "email_fields", "user_id", "")
)

// gontactLegacyEmailFields is the $3 of gontactEntryMatch and webhookJobMatch: a JSON object of each
// Contact Form's id to the e-mail fields of its current template and mails (gfEmailFields), which
// entries and webhook deliveries stored without their own list are matched on. Trashed forms count:
// their old entries are still stored.
func gontactLegacyEmailFields(ctx context.Context, s *Server) string {
	out := map[string][]string{}
	rows, err := s.store.Pool.Query(ctx, `SELECT id FROM posts WHERE type = $1`, gontactPostType)
	if err == nil {
		var ids []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			p, err := s.store.GetPost(ctx, id)
			if err != nil {
				continue
			}
			f := gontactFormFromPost(p)
			_, tags := gfScan(f.Form, nil)
			if names := gfEmailFields(f, tags); len(names) > 0 {
				out[strconv.FormatInt(id, 10)] = names
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// fieldItems appends the posted fields, sorted by name, as export rows.
func fieldItems(item []exportItem, raw []byte) []exportItem {
	var fields map[string]string
	if json.Unmarshal(raw, &fields) != nil {
		var loose map[string]any
		if json.Unmarshal(raw, &loose) != nil {
			return item
		}
		fields = map[string]string{}
		for k, v := range loose {
			fields[k] = fmt.Sprint(v)
		}
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		item = append(item, exportItem{k, fields[k]})
	}
	return item
}

// ---- Pursae Contact Form entries ---------------------------------------------------------------

func gontactEntriesExporter(ctx context.Context, s *Server, email string) []exportGroup {
	return privacyCollect(ctx, s, exportGroup{ID: "pursae-contact-form-entries", Label: "Contact form submissions",
		Description: "Messages sent through the contact forms of this site."},
		`SELECT id, form_title, posted, ip, user_agent, page_url, created_at FROM gontact_entries WHERE `+gontactEntryMatch+` ORDER BY id`,
		[]any{email, privacyUserID(ctx, s, email), gontactLegacyEmailFields(ctx, s)}, func(r pgxRows) []exportItem {
			var id int64
			var form, ip, ua, page string
			var posted []byte
			var at time.Time
			if r.Scan(&id, &form, &posted, &ip, &ua, &page, &at) != nil {
				return nil
			}
			item := []exportItem{{"Entry ID", strconv.FormatInt(id, 10)}, {"Form", form}, {"Submitted", s.privacyDate(at)},
				{"Page", page}, {"IP Address", ip}, {"User Agent", ua}}
			return fieldItems(item, posted)
		})
}

func gontactEntriesEraser(ctx context.Context, s *Server, email string) eraseResult {
	tag, err := s.store.Pool.Exec(ctx, `DELETE FROM gontact_entries WHERE `+gontactEntryMatch, email, privacyUserID(ctx, s, email), gontactLegacyEmailFields(ctx, s))
	if err != nil {
		return eraseResult{Err: err}
	}
	return eraseResult{Removed: int(tag.RowsAffected())}
}

// ---- Web Builder form submissions (section forms and code-defined forms) ----------------------

func wbSubmissionsExporter(ctx context.Context, s *Server, email string) []exportGroup {
	return privacyCollect(ctx, s, exportGroup{ID: "pursae-web-builder-submissions", Label: "Web Builder form submissions",
		Description: "Messages sent through the forms of Web Builder pages."},
		`SELECT id, form_title, page_url, fields, ip, created_at FROM web_builder_form_submissions WHERE `+wbSubmissionMatch+` ORDER BY id`,
		[]any{email, privacyUserID(ctx, s, email)}, func(r pgxRows) []exportItem {
			var id int64
			var form, page, ip string
			var fields []byte
			var at time.Time
			if r.Scan(&id, &form, &page, &fields, &ip, &at) != nil {
				return nil
			}
			item := []exportItem{{"Submission ID", strconv.FormatInt(id, 10)}, {"Form", form}, {"Submitted", s.privacyDate(at)},
				{"Page", page}, {"IP Address", ip}}
			return fieldItems(item, fields)
		})
}

func wbSubmissionsEraser(ctx context.Context, s *Server, email string) eraseResult {
	tag, err := s.store.Pool.Exec(ctx, `DELETE FROM web_builder_form_submissions WHERE `+wbSubmissionMatch, email, privacyUserID(ctx, s, email))
	if err != nil {
		return eraseResult{Err: err}
	}
	return eraseResult{Removed: int(tag.RowsAffected())}
}

// ---- Maintenance mode subscribers --------------------------------------------------------------

func maintSubscribersExporter(ctx context.Context, s *Server, email string) []exportGroup {
	if !privacyTableExists(ctx, s, "maintenance_subscribers") {
		return nil
	}
	return privacyCollect(ctx, s, exportGroup{ID: "pursae-maintenance-subscribers", Label: "Launch notification sign-up",
		Description: "The address left on the maintenance page to hear when the site opens."},
		`SELECT email, consent, pending, notified_at, created_at FROM maintenance_subscribers WHERE lower(email) = lower($1) ORDER BY id`,
		[]any{email}, func(r pgxRows) []exportItem {
			var addr string
			var consent, pending bool
			var notified *time.Time
			var at time.Time
			if r.Scan(&addr, &consent, &pending, &notified, &at) != nil {
				return nil
			}
			yesNo := func(b bool) string {
				if b {
					return "Yes"
				}
				return "No"
			}
			sent := "No"
			if notified != nil {
				sent = s.privacyDate(*notified)
			}
			return []exportItem{{"Email", addr}, {"Subscribed", s.privacyDate(at)}, {"Consent given", yesNo(consent)},
				{"Confirmed", yesNo(!pending)}, {"Notified", sent}}
		})
}

func maintSubscribersEraser(ctx context.Context, s *Server, email string) eraseResult {
	if !privacyTableExists(ctx, s, "maintenance_subscribers") {
		return eraseResult{}
	}
	tag, err := s.store.Pool.Exec(ctx, `DELETE FROM maintenance_subscribers WHERE lower(email) = lower($1)`, email)
	if err != nil {
		return eraseResult{Err: err}
	}
	return eraseResult{Removed: int(tag.RowsAffected())}
}

// ---- Pursae Forum ------------------------------------------------------------------------------

// forumPrivacyMeta are the users.meta keys the forum keeps for a member, with export labels.
var forumPrivacyMeta = [][2]string{
	{forumUMetaGoogleEmail, "Linked Google address"}, {forumUMetaEmailVerified, "Verified e-mail address"},
	{forumUMetaRules, "Community rules accepted"}, {forumUMetaDigest, "Weekly digest"}, {forumUMetaBadges, "Badges"},
	{forumUMetaAvatar, "Avatar attachment ID"}, {forumUMetaDraft, "Saved topic draft"},
}

func forumPrivacyExporter(ctx context.Context, s *Server, email string) []exportGroup {
	uid := privacyUserID(ctx, s, email)
	if uid == 0 {
		return nil
	}
	args := []any{uid}
	var groups []exportGroup
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-forum-posts", Label: "Forum topics and replies",
		Description: "Topics and replies the member wrote in the forum."},
		`SELECT id, type, slug, title, content, status, created_at, coalesce(meta->>'`+forumMetaIP+`', '') FROM posts
		WHERE author_id = $1 AND type IN ('topic', 'reply') ORDER BY id`, args, func(r pgxRows) []exportItem {
			var id int64
			var typ, slug, title, content, status, ip string
			var at time.Time
			if r.Scan(&id, &typ, &slug, &title, &content, &status, &at, &ip) != nil {
				return nil
			}
			kind, link := "Reply", s.forumURL(ctx, "r", strconv.FormatInt(id, 10))
			if typ == "topic" {
				kind, link = "Topic", s.forumURL(ctx, "t", strconv.FormatInt(id, 10), slug)
			}
			return []exportItem{{"Type", kind}, {"Title", title}, {"Content", content}, {"Status", status},
				{"Date", s.privacyDate(at)}, {"IP Address", ip}, {"URL", link}}
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-forum-profile", Label: "Forum profile",
		Description: "Forum settings of the member's account."},
		`SELECT nicename, coalesce(meta, '{}') FROM users WHERE id = $1`, args, func(r pgxRows) []exportItem {
			var nicename string
			var meta map[string]any
			if r.Scan(&nicename, &meta) != nil {
				return nil
			}
			item := []exportItem{{"Profile URL", s.forumProfileURL(ctx, nicename)}}
			for _, k := range forumPrivacyMeta {
				v, ok := meta[k[0]]
				if !ok || v == nil {
					continue
				}
				val, isStr := v.(string)
				if !isStr {
					b, _ := json.Marshal(v)
					val = string(b)
				}
				if val != "" {
					item = append(item, exportItem{k[1], val})
				}
			}
			return item
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-forum-subscriptions", Label: "Forum subscriptions",
		Description: "Topics the member gets an e-mail about when someone replies."},
		`SELECT f.topic_id, coalesce(p.title, ''), f.created_at FROM forum_subscriptions f LEFT JOIN posts p ON p.id = f.topic_id
		WHERE f.user_id = $1 ORDER BY f.created_at, f.topic_id`, args, func(r pgxRows) []exportItem {
			var id int64
			var title string
			var at time.Time
			if r.Scan(&id, &title, &at) != nil {
				return nil
			}
			return []exportItem{{"Topic ID", strconv.FormatInt(id, 10)}, {"Topic", title}, {"Subscribed", s.privacyDate(at)}}
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-forum-likes", Label: "Forum likes",
		Description: "Posts the member liked."},
		`SELECT post_id, created_at FROM forum_likes WHERE user_id = $1 ORDER BY created_at, post_id`, args, func(r pgxRows) []exportItem {
			var id int64
			var at time.Time
			if r.Scan(&id, &at) != nil {
				return nil
			}
			return []exportItem{{"Post ID", strconv.FormatInt(id, 10)}, {"Liked", s.privacyDate(at)}}
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-forum-reports", Label: "Forum reports",
		Description: "Posts the member reported to the moderators."},
		`SELECT post_id, reason, note, status, created_at FROM forum_reports WHERE user_id = $1 ORDER BY id`, args, func(r pgxRows) []exportItem {
			var id int64
			var reason, note, status string
			var at time.Time
			if r.Scan(&id, &reason, &note, &status, &at) != nil {
				return nil
			}
			return []exportItem{{"Post ID", strconv.FormatInt(id, 10)}, {"Reason", reason}, {"Note", note}, {"Status", status}, {"Reported", s.privacyDate(at)}}
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-forum-points", Label: "Forum points",
		Description: "Points the member earned in the forum."},
		`SELECT kind, points, coalesce(post_id, 0), note, created_at FROM forum_points WHERE user_id = $1 ORDER BY id`, args, func(r pgxRows) []exportItem {
			var kind, note string
			var points int
			var post int64
			var at time.Time
			if r.Scan(&kind, &points, &post, &note, &at) != nil {
				return nil
			}
			return []exportItem{{"Event", kind}, {"Points", strconv.Itoa(points)}, {"Post ID", strconv.FormatInt(post, 10)}, {"Note", note}, {"Date", s.privacyDate(at)}}
		})...)
	return groups
}

// forumPrivacyEraseMeta are the users.meta keys the forum eraser removes: what the member set up or
// was given in the forum. The sign-in keys (linked Google account, verified address, confirmation
// state) stay with the account, which still signs in with them.
var forumPrivacyEraseMeta = []string{forumUMetaDraft, forumUMetaRules, forumUMetaDigest, forumUMetaDigestWk, forumUMetaBadges, forumUMetaAvatar}

// forumPrivacySignInMeta are the users.meta keys of the account's forum sign-in, kept by the eraser.
var forumPrivacySignInMeta = []string{forumUMetaGoogleSub, forumUMetaGoogleEmail, forumUMetaEmailVerified}

// forumPrivacyEraseSteps run in order, in one transaction, with $1 the member's user id; each row
// they change counts as one item removed.
var forumPrivacyEraseSteps = []string{
	// Revisions of forum posts (an edit in the post editor) they authored.
	`UPDATE post_revisions SET author_id = NULL WHERE author_id = $1 AND post_id IN (SELECT id FROM posts WHERE type IN ('topic', 'reply'))`,
	// Forum post meta that names them: last poster of a topic or forum, who accepted a solution, who
	// moderated a post last, the moderators shown on a forum.
	`UPDATE posts SET meta = jsonb_set(meta, '{` + forumMetaLastAuthor + `}', '0') WHERE type IN ('topic', 'forum') AND meta->>'` + forumMetaLastAuthor + `' = $1::bigint::text`,
	`UPDATE posts SET meta = meta - '` + forumMetaSolvedBy + `' WHERE type = 'topic' AND meta->>'` + forumMetaSolvedBy + `' = $1::bigint::text`,
	`UPDATE posts SET meta = jsonb_set(meta, '{_forum_mod,by}', '0') WHERE type IN ('topic', 'reply') AND meta->'_forum_mod'->>'by' = $1::bigint::text`,
	`UPDATE posts SET meta = jsonb_set(meta, '{` + forumMetaModerators + `}', (SELECT coalesce(jsonb_agg(e), '[]'::jsonb)
		FROM jsonb_array_elements(meta->'` + forumMetaModerators + `') e WHERE e <> to_jsonb($1::bigint)))
		WHERE type = 'forum' AND jsonb_typeof(meta->'` + forumMetaModerators + `') = 'array' AND meta->'` + forumMetaModerators + `' @> jsonb_build_array($1::bigint)`,
	// Likes they gave stay, anonymous: the post's count and its author's points do not change.
	store.ForumAnonymizeLikesSQL,
	// Their own points go: the posts that earned them are no longer theirs.
	`DELETE FROM forum_points WHERE user_id = $1`,
	// Ledger rows they caused for other members (a like, a manual adjustment they made) stay without
	// them. An event is recorded once per (kind, post, actor), so their like of a post that already
	// has an anonymous like ledger row is merged into that row: the author's points stay the same.
	store.ForumAnonymizeActorSQLs[0], store.ForumAnonymizeActorSQLs[1], store.ForumAnonymizeActorSQLs[2],
	`DELETE FROM forum_subscriptions WHERE user_id = $1`,
	// A report stays in the moderation queue, without its reporter or the reporter's note.
	`UPDATE forum_reports SET user_id = NULL, note = '' WHERE user_id = $1`,
	`UPDATE forum_reports SET resolved_by = NULL WHERE resolved_by = $1`,
}

// forumPrivacyEraser anonymizes the member's forum presence, the way WordPress anonymizes comments:
// their topics and replies stay published (threads must not break) but lose every link to the
// account and show as "Deleted user"; the stored author IP goes, and so does the authorship of the
// edit history of those posts. Likes they gave stay as anonymous likes and the points ledger rows
// they caused for other members stay without them, so no other member's points change. Their own
// points, subscriptions, saved draft and forum profile (bio, the photo the forum uploaded, badges,
// rules and digest settings) are removed; their reports stay in the moderation queue without
// reporter or note. The account's forum sign-in (linked Google account, verified address) stays.
func forumPrivacyEraser(ctx context.Context, s *Server, email string) eraseResult {
	uid := privacyUserID(ctx, s, email)
	if uid == 0 {
		return eraseResult{}
	}
	var posts, avatar int64
	removed := 0
	signIn := false
	err := pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		// The topics and replies: no author, no IP. The text stays.
		tag, err := tx.Exec(ctx, `UPDATE posts SET author_id = NULL, meta = coalesce(meta, '{}') - '`+forumMetaIP+`'
			WHERE author_id = $1 AND type IN ('topic', 'reply')`, uid)
		if err != nil {
			return err
		}
		posts = tag.RowsAffected()
		removed += int(posts)
		for _, q := range forumPrivacyEraseSteps {
			tag, err := tx.Exec(ctx, q, uid)
			if err != nil {
				return err
			}
			removed += int(tag.RowsAffected())
		}
		// The forum profile: bio, the photo the forum uploaded (its file is deleted after the commit),
		// badges, settings and the saved draft; each value is one item.
		var meta map[string]any
		var bio string
		if err := tx.QueryRow(ctx, `SELECT coalesce(meta, '{}'), coalesce(profile->>'description', '') FROM users WHERE id = $1 FOR UPDATE`,
			uid).Scan(&meta, &bio); err != nil {
			return err
		}
		del := []string{}
		for _, k := range forumPrivacyEraseMeta {
			if _, ok := meta[k]; ok {
				del = append(del, k)
			}
		}
		avatar = forumMetaInt64(meta, forumUMetaAvatar)
		if avatar > 0 && forumMetaInt64(meta, "avatar_id") == avatar {
			del = append(del, "avatar_id")
		}
		if bio != "" {
			removed++
		}
		removed += len(del)
		if _, err := tx.Exec(ctx, `UPDATE users SET meta = coalesce(meta, '{}') - $2::text[], profile = coalesce(profile, '{}') - 'description'
			WHERE id = $1`, uid, del); err != nil {
			return err
		}
		for _, k := range forumPrivacySignInMeta {
			if v, ok := meta[k]; ok && v != nil && v != "" {
				signIn = true
			}
		}
		return nil
	})
	if err != nil {
		return eraseResult{Err: err}
	}
	res := eraseResult{Removed: removed}
	if avatar > 0 {
		s.forumDeleteOwnAttachment(ctx, avatar, uid)
	}
	if posts > 0 {
		res.Messages = append(res.Messages, "Forum topics and replies stay published without their author; they show as “Deleted user”.")
	}
	if signIn {
		res.Retained++
		res.Messages = append(res.Messages, "The forum sign-in of the account (linked Google account, verified address) stays with the account until it is deleted.")
	}
	if removed > 0 {
		s.forumPurge(ctx)
	}
	return res
}

// ---- Pursae Commerce: customer data, payment methods, gift cards ------------------------------

// gooCustomerMetaKeys is the SQL list of the account's billing and shipping fields.
const gooCustomerMetaKeys = `ARRAY(SELECT k FROM jsonb_object_keys(coalesce(meta, '{}')) k WHERE k LIKE 'billing\_%' OR k LIKE 'shipping\_%')`

func gooCustomerDataExporter(ctx context.Context, s *Server, email string) []exportGroup {
	uid := privacyUserID(ctx, s, email)
	if uid == 0 {
		return nil
	}
	var groups []exportGroup
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "woocommerce-customer-data", Label: "Customer Data",
		Description: "User&#8217;s WooCommerce customer data."},
		`SELECT coalesce(meta, '{}') FROM users WHERE id = $1`, []any{uid}, func(r pgxRows) []exportItem {
			var meta map[string]any
			if r.Scan(&meta) != nil {
				return nil
			}
			var keys []string
			for k, v := range meta {
				if str, ok := v.(string); ok && str != "" && (strings.HasPrefix(k, "billing_") || strings.HasPrefix(k, "shipping_")) {
					keys = append(keys, k)
				}
			}
			if len(keys) == 0 {
				return nil
			}
			sort.Strings(keys)
			var item []exportItem
			for _, k := range keys {
				item = append(item, exportItem{gooCustomerFieldLabel(k), meta[k].(string)})
			}
			return item
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "woocommerce-customer-tokens", Label: "Payment Tokens",
		Description: "User&#8217;s saved payment methods."},
		`SELECT gateway_id, type, brand, last4, exp_month, exp_year, created_at FROM goo_payment_tokens WHERE user_id = $1 ORDER BY id`,
		[]any{uid}, func(r pgxRows) []exportItem {
			var gateway, typ, brand, last4 string
			var month, year int
			var at time.Time
			if r.Scan(&gateway, &typ, &brand, &last4, &month, &year, &at) != nil {
				return nil
			}
			return []exportItem{{"Payment gateway", gateway}, {"Type", typ}, {"Card", strings.TrimSpace(brand + " ending in " + last4)},
				{"Expires", fmt.Sprintf("%02d/%d", month, year)}, {"Saved", s.privacyDate(at)}}
		})...)
	return groups
}

// gooCustomerFieldLabel turns billing_first_name into "Billing First Name".
func gooCustomerFieldLabel(k string) string {
	parts := strings.Split(k, "_")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

func gooCustomerDataEraser(ctx context.Context, s *Server, email string) eraseResult {
	var res eraseResult
	uid := privacyUserID(ctx, s, email)
	if uid == 0 {
		return res
	}
	tag, err := s.store.Pool.Exec(ctx, `UPDATE users SET meta = meta - `+gooCustomerMetaKeys+` WHERE id = $1 AND cardinality(`+gooCustomerMetaKeys+`) > 0`, uid)
	if err != nil {
		return eraseResult{Err: err}
	}
	res.Removed += int(tag.RowsAffected())
	// WooCommerce's eraser removes saved payment methods (the gateway keeps its own customer record).
	// A card an open subscription renews with stays: the renewal charges the token stored on the
	// subscription, so deleting the row would only hide a card that is still being charged.
	tag, err = s.store.Pool.Exec(ctx, `DELETE FROM goo_payment_tokens t WHERE user_id = $1 AND NOT `+gooTokenInUse, uid)
	if err != nil {
		res.Err = err
		return res
	}
	res.Removed += int(tag.RowsAffected())
	var kept int
	if err := s.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_payment_tokens t WHERE user_id = $1 AND `+gooTokenInUse, uid).Scan(&kept); err != nil {
		res.Err = err
		return res
	}
	if kept > 0 {
		res.Retained += kept
		res.Messages = append(res.Messages, "Saved payment methods used by active subscriptions have been retained; they are removed when the subscription ends or the customer changes its payment method.")
	}
	return res
}

// gooTokenInUse is "the saved payment method t is the renewal token of an open subscription of $1".
const gooTokenInUse = `EXISTS (SELECT 1 FROM goo_subscriptions sub WHERE sub.customer_id = $1 AND sub.status IN ` + gooOpenSubscriptionStatuses + `
	AND sub.meta->>'_payment_token' = t.token)`

// gooGiftCardMatch is the gift cards the person bought ($1 sender e-mail) or received ($1 recipient,
// or $2 the account that redeemed it).
const gooGiftCardMatch = `(lower(sender_email) = lower($1) OR lower(recipient) = lower($1) OR ($2 <> 0 AND redeemed_by = $2))`

// gooGiftCardOpen is a card that still holds money (a disabled one may be enabled again).
const gooGiftCardOpen = `(status IN ('active', 'disabled') AND balance > 0 AND (expires IS NULL OR expires >= current_date))`

func gooGiftCardsExporter(ctx context.Context, s *Server, email string) []exportGroup {
	uid := privacyUserID(ctx, s, email)
	return privacyCollect(ctx, s, exportGroup{ID: "woocommerce-gift-cards", Label: "Gift cards",
		Description: "Gift cards bought by or sent to the address."},
		`SELECT code, balance::text, currency, status, recipient, recipient_name, sender, sender_email, message, created,
		lower(sender_email) = lower($1) OR lower(recipient) = lower($1) FROM goo_gift_cards
		WHERE `+gooGiftCardMatch+` ORDER BY id`, []any{email, uid}, func(r pgxRows) []exportItem {
			var code, balance, currency, status, to, toName, from, fromEmail, msg string
			var at time.Time
			var party bool
			if r.Scan(&code, &balance, &currency, &status, &to, &toName, &from, &fromEmail, &msg, &at, &party) != nil {
				return nil
			}
			// The code is a bearer credential: the export shows its end only.
			if len(code) > 4 {
				code = "…" + code[len(code)-4:]
			}
			item := []exportItem{{"Card", code}, {"Balance", balance + " " + currency}, {"Status", status}}
			// A card the person only redeemed: the sender, the recipient and their message are
			// other people's data.
			if party {
				item = append(item, exportItem{"Recipient", to}, exportItem{"Recipient name", toName}, exportItem{"Sender", from},
					exportItem{"Sender email", fromEmail}, exportItem{"Message", msg})
			}
			return append(item, exportItem{"Created", s.privacyDate(at)})
		})
}

func gooGiftCardsEraser(ctx context.Context, s *Server, email string) eraseResult {
	var res eraseResult
	uid := privacyUserID(ctx, s, email)
	args := []any{email, uid}
	// Only the person's side of a card is cleared; the other party's name and address stay. The
	// message goes with the sender or the recipient (their correspondence), not with a redeemer.
	tag, err := s.store.Pool.Exec(ctx, `UPDATE goo_gift_cards SET
		sender = CASE WHEN lower(sender_email) = lower($1) THEN '' ELSE sender END,
		sender_email = CASE WHEN lower(sender_email) = lower($1) THEN '' ELSE sender_email END,
		recipient_name = CASE WHEN lower(recipient) = lower($1) THEN '' ELSE recipient_name END,
		recipient = CASE WHEN lower(recipient) = lower($1) THEN '' ELSE recipient END,
		redeemed_by = CASE WHEN $2 <> 0 AND redeemed_by = $2 THEN 0 ELSE redeemed_by END,
		message = CASE WHEN lower(sender_email) = lower($1) OR lower(recipient) = lower($1) THEN '' ELSE message END
		WHERE `+gooGiftCardMatch+` AND NOT `+gooGiftCardOpen, args...)
	if err != nil {
		return eraseResult{Err: err}
	}
	res.Removed += int(tag.RowsAffected())
	var open int
	if err := s.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_gift_cards WHERE `+gooGiftCardMatch+` AND `+gooGiftCardOpen, args...).Scan(&open); err != nil {
		res.Err = err
		return res
	}
	if open > 0 {
		res.Retained += open
		res.Messages = append(res.Messages, "Gift cards with a remaining balance keep their sender and recipient until they are used up or expire.")
	}
	return res
}

// ---- Queued jobs -------------------------------------------------------------------------------

// mailJobMatch is a wp_mail job (a mail.Message payload) sent to the address $1, or a contact form
// notification answering to it (Kind gontactVisitorReplyKind; see smtpLogMatch for why other mail
// is not matched by Reply-To).
const mailJobMatch = `(name = 'wp_mail' AND (EXISTS (SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(payload->'To') = 'array'
	THEN payload->'To' ELSE '[]'::jsonb END) a WHERE lower(a) = lower($1))
	OR (payload->>'Kind' = '` + gontactVisitorReplyKind + `' AND (lower(coalesce(payload->>'ReplyTo', '')) = lower($1)
		OR position(lower('<' || $1 || '>') IN lower(coalesce(payload->>'ReplyTo', ''))) > 0))))`

// webhookJobMatch is a contact form webhook delivery of the person: the same match as the entries
// (formEntryMatch), with the e-mail fields and the account the payload records (deliveries queued
// before it recorded them have neither and fall back to the field names).
var webhookJobMatch = `(name = '` + gontactWebhookJob + `' AND CASE WHEN pg_input_is_valid(payload->>'body', 'jsonb')
	THEN ` + formEntryMatch(`((payload->>'body')::jsonb->'posted_data')`,
	`CASE WHEN jsonb_typeof(payload->'email_fields') = 'array' THEN ARRAY(SELECT jsonb_array_elements_text(payload->'email_fields')) END`,
	`CASE WHEN jsonb_typeof(payload->'user_id') = 'number' THEN (payload->>'user_id')::bigint END`,
	`payload->>'form'`) + ` ELSE false END)`

// mailJobsEraser deletes the finished jobs of the address: mail (copies of messages the e-mail log
// covers) and contact form webhook deliveries (copies of the entry, with the visitor's IP; a failed
// one is never purged by the scheduler). Queued ones are left to run: among them may be this very
// request's notices.
func mailJobsEraser(ctx context.Context, s *Server, email string) eraseResult {
	tag, err := s.store.Pool.Exec(ctx, `DELETE FROM jobs WHERE status IN ('done', 'failed') AND (`+mailJobMatch+` OR `+webhookJobMatch+`)`, email, privacyUserID(ctx, s, email),
		gontactLegacyEmailFields(ctx, s))
	if err != nil {
		return eraseResult{Err: err}
	}
	return eraseResult{Removed: int(tag.RowsAffected())}
}

// ---- Security and activity logs ----------------------------------------------------------------

// privacyLogLimit caps each log in an export (newest first).
const privacyLogLimit = 1000

func securityLogExporter(ctx context.Context, s *Server, email string) []exportGroup {
	uid := privacyUserID(ctx, s, email)
	var login string
	if uid != 0 {
		_ = s.store.Pool.QueryRow(ctx, `SELECT login FROM users WHERE id = $1`, uid).Scan(&login)
	}
	lim := strconv.Itoa(privacyLogLimit)
	var groups []exportGroup
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-login-attempts", Label: "Login attempts",
		Description: "Sign-in attempts made with the address or the account's username."},
		`SELECT ip, success, attempted_at FROM login_attempts WHERE lower(login) = lower($1) OR ($2 <> '' AND lower(login) = lower($2))
		ORDER BY attempted_at DESC LIMIT `+lim, []any{email, login}, func(r pgxRows) []exportItem {
			var ip string
			var ok bool
			var at time.Time
			if r.Scan(&ip, &ok, &at) != nil {
				return nil
			}
			result := "Failed"
			if ok {
				result = "Succeeded"
			}
			return []exportItem{{"Date", s.privacyDate(at)}, {"IP Address", ip}, {"Result", result}}
		})...)
	if uid == 0 {
		return groups
	}
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-security-log", Label: "Security log",
		Description: "Security events of the account."},
		`SELECT created_at, event, ip, user_agent, message FROM adminsec_log WHERE user_id = $1 OR ($2 <> '' AND lower(username) = lower($2))
		ORDER BY id DESC LIMIT `+lim, []any{uid, login}, func(r pgxRows) []exportItem {
			var event, ip, ua, msg string
			var at time.Time
			if r.Scan(&at, &event, &ip, &ua, &msg) != nil {
				return nil
			}
			return []exportItem{{"Date", s.privacyDate(at)}, {"Event", event}, {"IP Address", ip}, {"User Agent", ua}, {"Message", msg}}
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-known-ips", Label: "Known sign-in addresses",
		Description: "IP addresses the account signed in from."},
		`SELECT ip, first_seen, last_seen FROM adminsec_known_ips WHERE user_id = $1 ORDER BY last_seen DESC LIMIT `+lim, []any{uid}, func(r pgxRows) []exportItem {
			var ip string
			var first, last time.Time
			if r.Scan(&ip, &first, &last) != nil {
				return nil
			}
			return []exportItem{{"IP Address", ip}, {"First seen", s.privacyDate(first)}, {"Last seen", s.privacyDate(last)}}
		})...)
	groups = append(groups, privacyCollect(ctx, s, exportGroup{ID: "pursae-ai-activity", Label: "AI connector activity",
		Description: "Requests AI clients made with the account."},
		`SELECT created_at, client, tool, ip FROM mcp_activity WHERE user_id = $1 ORDER BY id DESC LIMIT `+lim, []any{uid}, func(r pgxRows) []exportItem {
			var client, tool, ip string
			var at time.Time
			if r.Scan(&at, &client, &tool, &ip) != nil {
				return nil
			}
			return []exportItem{{"Date", s.privacyDate(at)}, {"Client", client}, {"Tool", tool}, {"IP Address", ip}}
		})...)
	return groups
}

// securityLogEraser keeps the logs: they protect the site and the account (legitimate interest) and
// each is deleted after its own retention period (login attempts after a day, the security log and
// AI activity after their configured periods).
func securityLogEraser(ctx context.Context, s *Server, email string) eraseResult {
	var res eraseResult
	uid := privacyUserID(ctx, s, email)
	var login string
	if uid != 0 {
		_ = s.store.Pool.QueryRow(ctx, `SELECT login FROM users WHERE id = $1`, uid).Scan(&login)
	}
	var n int
	if err := s.store.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM login_attempts WHERE lower(login) = lower($1) OR ($3 <> '' AND lower(login) = lower($3))) +
		(SELECT count(*) FROM adminsec_log WHERE $2 <> 0 AND (user_id = $2 OR ($3 <> '' AND lower(username) = lower($3)))) +
		(SELECT count(*) FROM adminsec_known_ips WHERE $2 <> 0 AND user_id = $2) +
		(SELECT count(*) FROM mcp_activity WHERE $2 <> 0 AND user_id = $2)`, email, uid, login).Scan(&n); err != nil {
		res.Err = err
		return res
	}
	if n > 0 {
		res.Retained = n
		res.Messages = append(res.Messages, "Security logs (login attempts, security events, known sign-in addresses, AI connector activity) are kept for the site's security and deleted after their retention period.")
	}
	return res
}
