package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/mail"
	"wpgo/internal/store"
)

// The mails Pursae Forum sends on its own: the weekly digest members ask for at sign-up or in their
// account, and the note to moderators that posts wait for them.

const (
	forumDigestJob     = "forum_digest"          // hourly (scheduler.go); sends on Mondays
	forumDigestState   = "pursae_forum_digest"   // option: the week being sent and how far it got
	forumDigestTopics  = 7                       // topics in one digest
	forumDigestBatch   = 200                     // members per database page
	forumDigestHour    = 9                       // Monday, site time
	forumModMailJob    = "forum_mod_mail"        // one-off, queued when a post starts to wait
	forumModMailLast   = "pursae_forum_mod_mail" // option: when moderators were last written to
	forumModMailWait   = 5 * time.Minute         // collects what arrives together
	forumModMailEvery  = time.Hour               // at most one mail an hour
	forumModMailTopics = 10                      // posts named in the mail
	forumModMailMax    = 50                      // moderators written to
)

// Weekly digest -------------------------------------------------------------------------------------

type forumDigestProgress struct {
	Week  string `json:"week"`  // the Monday of the last digest, 2006-01-02
	After int64  `json:"after"` // members up to this ID have theirs
	Done  bool   `json:"done"`
}

// forumWeeklyDigest mails last week's best topics to the members who asked for it, on Monday morning, each
// in their own language. A member gets nothing when there is nothing to read, when they are blocked or
// never confirmed their address. A run that was cut short goes on where it stopped: each member is marked
// right before their mail, so nobody gets one twice and at most the member of that moment misses it.
func (s *Server) forumWeeklyDigest(ctx context.Context, now time.Time) error {
	if !s.forumOn() || !s.forumLoad().Digest {
		return nil
	}
	n := now.In(s.loc())
	monday := time.Date(n.Year(), n.Month(), n.Day()-(int(n.Weekday())+6)%7, forumDigestHour, 0, 0, 0, s.loc())
	if n.Before(monday) {
		monday = monday.AddDate(0, 0, -7)
	}
	var p forumDigestProgress
	if raw, err := json.Marshal(s.settings.Get(forumDigestState)); err == nil {
		_ = json.Unmarshal(raw, &p)
	}
	week := monday.Format("2006-01-02")
	switch {
	case p.Week == "": // the first run (a new forum, or the update that brought the digest): begin next Monday
		return s.settings.Set(ctx, map[string]any{forumDigestState: forumDigestProgress{Week: week, Done: true}})
	case p.Week == week && p.Done, p.Week > week:
		return nil
	case p.Week != week:
		p = forumDigestProgress{Week: week}
	}
	if ready, _ := s.asMailReady(); !ready {
		return nil // mail would only become a file on the server: tried again every hour of this week
	}
	topics, err := s.forumDigestPick(ctx, monday.AddDate(0, 0, -7), monday)
	if err != nil {
		return err
	}
	for len(topics) > 0 {
		ids, err := s.forumDigestMembers(ctx, p.After)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		for _, id := range ids {
			mine, err := s.forumDigestClaim(ctx, id, week)
			if err != nil {
				return err
			}
			if !mine {
				continue
			}
			if u, err := s.store.UserByID(ctx, id); err == nil {
				s.forumDigestSend(ctx, u, topics)
			}
		}
		p.After = ids[len(ids)-1]
		if err := s.settings.Set(ctx, map[string]any{forumDigestState: p}); err != nil {
			return err
		}
	}
	p.Done = true
	return s.settings.Set(ctx, map[string]any{forumDigestState: p})
}

// forumDigestClaim marks that a member gets the digest of week now; false when an earlier run, cut short,
// did it already.
func (s *Server) forumDigestClaim(ctx context.Context, userID int64, week string) (bool, error) {
	raw, err := json.Marshal(map[string]string{forumUMetaDigestWk: week})
	if err != nil {
		return false, err
	}
	tag, err := s.store.Pool.Exec(ctx, `UPDATE users SET meta = coalesce(meta, '{}'::jsonb) || $2::jsonb
		WHERE id = $1 AND coalesce(meta->>'`+forumUMetaDigestWk+`', '') < $3`, userID, raw, week)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// forumDigestMembers are the next members who want the digest and may get it.
func (s *Server) forumDigestMembers(ctx context.Context, after int64) ([]int64, error) {
	rows, err := s.store.Pool.Query(ctx, `SELECT u.id FROM users u WHERE u.id > $1 AND u.email <> ''
		AND u.meta->>'`+forumUMetaDigest+`' = 'true' AND coalesce(u.meta->>'`+forumUMetaUnverified+`','') <> 'true' AND NOT `+forumSQLBlocked+`
		ORDER BY u.id LIMIT $2`, after, forumDigestBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

type forumDigestTopic struct {
	*forumTopic
	Replies, Likes int // in the week
}

// forumDigestPick are the topics with the most going on between from and to, best first: more than one
// digest shows, because a member may not see all of them.
func (s *Server) forumDigestPick(ctx context.Context, from, to time.Time) ([]forumDigestTopic, error) {
	rows, err := s.store.Pool.Query(ctx, `SELECT p.id, p.created_at >= $1 AND p.created_at < $2,
			(SELECT count(*) FROM posts r WHERE r.type = 'reply' AND r.parent_id = p.id AND r.status = 'publish' AND `+forumNotSpam("r")+`
				AND r.created_at >= $1 AND r.created_at < $2),
			(SELECT count(*) FROM forum_likes l WHERE l.post_id = p.id AND l.created_at >= $1 AND l.created_at < $2)
		FROM posts p WHERE p.type = 'topic' AND p.status = 'publish' AND `+forumNotSpam("p")+` AND `+forumPublishedForumsSQL("p")+`
			AND p.meta->>'`+forumMetaLastActive+`' >= $3
		ORDER BY p.meta->>'`+forumMetaLastActive+`' DESC, p.id DESC LIMIT 500`, from.UTC(), to.UTC(), forumStamp(from))
	if err != nil {
		return nil, err
	}
	type pick struct {
		id                    int64
		score, replies, likes int
	}
	var picks []pick
	for rows.Next() {
		var x pick
		var fresh bool
		if err := rows.Scan(&x.id, &fresh, &x.replies, &x.likes); err != nil {
			rows.Close()
			return nil, err
		}
		x.score = 3*x.replies + 2*x.likes
		if fresh {
			x.score++
		}
		if x.score > 0 {
			picks = append(picks, x)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(picks, func(a, b pick) int { return b.score - a.score })
	if len(picks) > 5*forumDigestTopics {
		picks = picks[:5*forumDigestTopics]
	}
	var out []forumDigestTopic
	for _, x := range picks {
		t, err := s.forumTopicByID(ctx, x.id)
		if err != nil {
			continue
		}
		out = append(out, forumDigestTopic{forumTopic: t, Replies: x.replies, Likes: x.likes})
	}
	return out, nil
}

// forumDigestSend mails u the best topics they may read.
func (s *Server) forumDigestSend(ctx context.Context, u *store.User, topics []forumDigestTopic) {
	tx, mctx := s.mailTextFor(u), s.memberCtx(ctx, u)
	var list strings.Builder
	n := 0
	for _, t := range topics {
		if n == forumDigestTopics {
			break
		}
		if !s.forumTopicReadable(ctx, u, t.forumTopic, true) {
			continue
		}
		n++
		list.WriteString(strconv.Itoa(n) + ". " + t.Title + "\n")
		var facts []string
		if t.Replies > 0 {
			facts = append(facts, tx.N("%s new reply", "%s new replies", t.Replies))
		}
		if t.Likes > 0 {
			facts = append(facts, tx.N("%s like", "%s likes", t.Likes))
		}
		if len(facts) > 0 {
			list.WriteString("   " + strings.Join(facts, " · ") + "\n")
		}
		list.WriteString("   " + s.forumTopicURL(mctx, t.forumTopic, 1) + "\n\n")
	}
	if n == 0 {
		return
	}
	stop := s.forumDigestUnsubLink(mctx, u.ID)
	site := s.mailSiteName()
	body := tx.F("Hi %s,", defaultStr(strings.TrimSpace(u.DisplayName), u.Login)) + "\n\n" +
		tx.F("The best topics of the week at %s:", site) + "\n\n" + list.String() +
		tx.T("All topics:") + " " + s.forumURL(mctx) + "\n\n" +
		tx.T("You get this email because you asked for a weekly digest. Stop it with one click:") + "\n" + stop + "\n"
	s.sendMail(ctx, mail.Message{Kind: "forum_digest", To: []string{u.Email}, Subject: tx.F("[%s] The best topics of the week", site), Body: body, Unsubscribe: stop})
}

// mailSiteName is the site's title for a subject line.
func (s *Server) mailSiteName() string { return defaultStr(s.settings.String("blogname"), "Pursae") }

// forumDigestUnsubKey signs "member userID wants no digest any more".
func (s *Server) forumDigestUnsubKey(userID int64) string {
	mac := hmac.New(sha256.New, []byte(s.siteSecret()+"|forum-digest-unsubscribe"))
	mac.Write([]byte(strconv.FormatInt(userID, 10)))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// forumDigestUnsubLink is the link in every digest: the unsubscribe page without a topic.
func (s *Server) forumDigestUnsubLink(ctx context.Context, userID int64) string {
	return s.forumURL(ctx, "unsubscribe") + "?u=" + strconv.FormatInt(userID, 10) + "&k=" + s.forumDigestUnsubKey(userID)
}

// forumUnsubAsked are the topic (0: the weekly digest), member and key of an unsubscribe link or its form,
// and whether the key is right.
func (s *Server) forumUnsubAsked(get func(string) string) (topicID, userID int64, key string, ok bool) {
	topicID, _ = strconv.ParseInt(get("t"), 10, 64)
	userID, _ = strconv.ParseInt(get("u"), 10, 64)
	key = get("k")
	if topicID == 0 {
		return 0, userID, key, userID > 0 && hmac.Equal([]byte(key), []byte(s.forumDigestUnsubKey(userID)))
	}
	return topicID, userID, key, s.forumCheckUnsub(topicID, userID, key)
}

// forumUnsubDo stops what the link stands for.
func (s *Server) forumUnsubDo(ctx context.Context, topicID, userID int64) error {
	if topicID == 0 {
		return s.forumSetUserMeta(ctx, userID, map[string]any{forumUMetaDigest: false})
	}
	return s.forumSubscribe(ctx, userID, topicID, false)
}

// forumOneClickUnsub answers the "Unsubscribe" button of a mail program (RFC 8058): it posts to the link
// itself, without cookies, and expects no page.
func (s *Server) forumOneClickUnsub(c *gin.Context) {
	forumNoStore(c)
	topicID, userID, _, ok := s.forumUnsubAsked(c.Query)
	if !ok {
		c.String(http.StatusForbidden, "This link is invalid.")
		return
	}
	if err := s.forumUnsubDo(c.Request.Context(), topicID, userID); err != nil {
		c.String(http.StatusServiceUnavailable, "Something went wrong. Please try again.")
		return
	}
	c.String(http.StatusOK, "OK")
}

// Moderators ----------------------------------------------------------------------------------------

// forumWaiting counts the posts that wait for a moderator: held for approval, and reported by members.
func (s *Server) forumWaiting(ctx context.Context) (pending, reported int) {
	if err := s.store.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM posts p WHERE p.type IN ('topic','reply') AND `+forumPendingSQL()+`),
		(SELECT count(*) FROM posts p WHERE p.id IN (SELECT post_id FROM forum_reports WHERE status = 'open') AND p.type IN ('topic','reply')
			AND `+forumReportedSQL()+`)`).Scan(&pending, &reported); err != nil {
		log.Printf("forum: count the moderation queue: %v", err)
	}
	return pending, reported
}

// forumTellModerators queues a mail to the moderators: a post waits for approval or was reported. What
// comes in meanwhile goes into the same mail, and there is at most one an hour.
func (s *Server) forumTellModerators(ctx context.Context) {
	if !s.forumLoad().NotifyMods {
		return
	}
	at := time.Now().Add(forumModMailWait)
	if last, err := time.Parse(time.RFC3339, s.settings.String(forumModMailLast)); err == nil {
		if next := last.Add(forumModMailEvery); next.After(at) {
			at = next
		}
	}
	if _, err := s.store.Pool.Exec(context.WithoutCancel(ctx), `INSERT INTO jobs(name, run_at) SELECT $1, $2
		WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE name = $1 AND status = 'queued')`, forumModMailJob, at); err != nil {
		log.Printf("forum: queue the mail to moderators: %v", err)
	}
}

// forumModMail writes to the moderators and administrators, each in their language, what waits now.
// Nothing when somebody has dealt with it already.
func (s *Server) forumModMail(ctx context.Context) error {
	if !s.forumOn() || !s.forumLoad().NotifyMods {
		return nil
	}
	pending, reported := s.forumWaiting(ctx)
	if pending+reported == 0 {
		return nil
	}
	rows, err := s.store.Pool.Query(ctx, `SELECT p.type, coalesce(nullif(p.title,''), t.title, ''), p.status,
			coalesce(nullif(btrim(u.display_name),''), u.login, '')
		FROM posts p LEFT JOIN posts t ON t.id = p.parent_id AND p.type = 'reply' LEFT JOIN users u ON u.id = p.author_id
		WHERE p.type IN ('topic','reply') AND ((`+forumPendingSQL()+`) OR (`+forumReportedSQL()+`))
		ORDER BY p.created_at DESC, p.id DESC LIMIT $1`, forumModMailTopics)
	if err != nil {
		return err
	}
	type item struct{ typ, title, status, author string }
	var items []item
	for rows.Next() {
		var x item
		if err := rows.Scan(&x.typ, &x.title, &x.status, &x.author); err != nil {
			rows.Close()
			return err
		}
		items = append(items, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	to, err := s.store.Pool.Query(ctx, `SELECT u.id FROM users u WHERE u.email <> '' AND `+forumSQLModerator+` ORDER BY u.id LIMIT $1`, forumModMailMax)
	if err != nil {
		return err
	}
	var ids []int64
	for to.Next() {
		var id int64
		if to.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	to.Close()
	if err := s.settings.Set(ctx, map[string]any{forumModMailLast: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		return err
	}
	site, home := s.mailSiteName(), strings.TrimRight(s.configuredHome(), "/")
	for _, id := range ids {
		u, err := s.store.UserByID(ctx, id)
		if err != nil {
			continue
		}
		tx := s.mailTextFor(u)
		var b strings.Builder
		b.WriteString(tx.F("Hi %s,", defaultStr(strings.TrimSpace(u.DisplayName), u.Login)) + "\n\n" + tx.F("Posts in the forum of %s wait for a moderator.", site) + "\n\n")
		if pending > 0 {
			b.WriteString(tx.F("Waiting for approval: %s", strconv.Itoa(pending)) + "\n" + home + forumAdminURL(forumTabModeration, "view", "pending") + "\n\n")
		}
		if reported > 0 {
			b.WriteString(tx.F("Reported by members: %s", strconv.Itoa(reported)) + "\n" + home + forumAdminURL(forumTabModeration, "view", "reported") + "\n\n")
		}
		for _, x := range items {
			format := "- Topic “%1$s” by %2$s"
			if x.typ == "reply" {
				format = "- Reply in “%1$s” by %2$s"
			}
			b.WriteString(tx.F(format, x.title, defaultStr(x.author, tx.T("Someone"))) + "\n")
		}
		b.WriteString("\n" + tx.T("An administrator can switch these emails off under Forums › Settings.") + "\n")
		s.sendMail(ctx, mail.Message{Kind: "forum_moderation", To: []string{u.Email}, Subject: tx.F("[%s] Forum posts wait for a moderator", site), Body: b.String()})
	}
	return nil
}

// Removing a member's posts -------------------------------------------------------------------------

// forumMemberPosts are the topics (first) and replies of a member that visitors or moderators still see.
func (s *Server) forumMemberPosts(ctx context.Context, userID int64) (topics, replies []int64, err error) {
	rows, err := s.store.Pool.Query(ctx, `SELECT p.id, p.type FROM posts p WHERE p.author_id = $1 AND p.type IN ('topic','reply') AND p.status <> 'trash' ORDER BY p.id`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var typ string
		if err := rows.Scan(&id, &typ); err != nil {
			return nil, nil, err
		}
		if typ == "topic" {
			topics = append(topics, id)
		} else {
			replies = append(replies, id)
		}
	}
	return topics, replies, rows.Err()
}

// forumRemovePosts moves everything a member wrote to the forum's Trash (op "trash") or spam ("spam"),
// where a moderator can bring it back.
func (s *Server) forumRemovePosts(ctx context.Context, userID int64, op string, actorID int64) (int, error) {
	topics, replies, err := s.forumMemberPosts(ctx, userID)
	if err != nil {
		return 0, err
	}
	ctx = context.WithoutCancel(ctx) // a closed browser tab does not stop half way
	for i, id := range append(topics, replies...) {
		if err := s.forumModerate(ctx, id, op, actorID); err != nil {
			return i, err
		}
	}
	return len(topics) + len(replies), nil
}

// forumSpamMember blocks a member and marks all they wrote as spam. Who may do it is decided by
// forumSetBlocked: never oneself, an administrator, or (for a moderator) another moderator.
func (s *Server) forumSpamMember(ctx context.Context, actor *store.User, targetID int64) error {
	if err := s.forumSetBlocked(ctx, actor, targetID, true); err != nil {
		return err
	}
	_, err := s.forumRemovePosts(ctx, targetID, "spam", actor.ID)
	return err
}
