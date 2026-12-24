package server

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// forumMailTo is the body, subject and unsubscribe address of the newest mail of a kind to an address.
func forumMailTo(t *testing.T, srv *Server, kind, to string) (n int, subject, body, unsub string) {
	t.Helper()
	for _, m := range mailJobs(t, srv) {
		list, _ := m["To"].([]any)
		if m["Kind"] != kind || len(list) != 1 || list[0] != to {
			continue
		}
		n++
		subject, _ = m["Subject"].(string)
		body, _ = m["Body"].(string)
		unsub, _ = m["Unsubscribe"].(string)
	}
	return n, subject, body, unsub
}

// The weekly digest goes out once a week to the members who asked for it, in their language, with a way
// out that needs no login; nobody else gets one, and nobody gets an empty one.
func TestForumWeeklyDigest(t *testing.T) {
	fx := forumFrontStart(t, false)
	srv, ctx := fx.srv, fx.ctx
	srv.cfg.SMTPHost = "smtp.example.test"
	monday := time.Date(2026, 11, 9, forumDigestHour, 30, 0, 0, srv.loc())
	want := map[string]map[string]any{
		"anna":  {forumUMetaDigest: true, "locale": "de_DE"},
		"bob":   {forumUMetaDigest: true},
		"carl":  {},
		"dora":  {forumUMetaDigest: true, forumUMetaUnverified: true},
		"erik":  {forumUMetaDigest: true},
		"frida": {forumUMetaDigest: false},
	}
	ids := map[string]int64{}
	clients := map[string]*http.Client{}
	for login, meta := range want {
		clients[login], ids[login] = fx.member(t, login, "forum_participant")
		if err := srv.forumSetUserMeta(ctx, ids[login], meta); err != nil {
			t.Fatal(err)
		}
	}
	admin, err := srv.store.UserByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.forumSetBlocked(ctx, admin, ids["erik"], true); err != nil {
		t.Fatal(err)
	}
	topic := func(title string, at time.Time, pending bool) *forumTopic {
		tp, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: fx.forum.ID, AuthorID: 1, Title: title, Content: "<p>x</p>", IP: "192.0.2.1", At: at, Pending: pending})
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	busy := topic("Busy bees", monday.AddDate(0, 0, -20), false) // old, but talked about last week
	topic("Fresh paint", monday.AddDate(0, 0, -3), false)
	topic("Long ago", monday.AddDate(0, 0, -30), false)
	topic("Still held", monday.AddDate(0, 0, -2), true)
	for i := range 2 {
		if _, err := srv.forumCreateReply(ctx, forumNewReply{TopicID: busy.ID, AuthorID: 1, Content: "<p>y</p>", IP: "192.0.2.1", At: monday.AddDate(0, 0, -4).Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	run := func(at time.Time) {
		t.Helper()
		if err := srv.forumWeeklyDigest(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	count := func(login string) int {
		n, _, _, _ := forumMailTo(t, srv, "forum_digest", login+"@example.test")
		return n
	}

	run(monday.AddDate(0, 0, -7)) // the first run only starts the clock
	if count("bob") != 0 {
		t.Fatal("a digest went out on the first run")
	}
	run(monday.Add(-time.Hour)) // Monday, but too early
	if count("bob") != 0 {
		t.Fatal("a digest went out before Monday morning")
	}
	run(monday)
	run(monday.Add(time.Hour))
	run(monday.AddDate(0, 0, 3))
	for login, n := range map[string]int{"anna": 1, "bob": 1, "carl": 0, "dora": 0, "erik": 0, "frida": 0} {
		if got := count(login); got != n {
			t.Errorf("%s got %d digests, want %d", login, got, n)
		}
	}
	_, subject, body, unsub := forumMailTo(t, srv, "forum_digest", "bob@example.test")
	if !strings.Contains(subject, "The best topics of the week") || !strings.Contains(body, "1. Busy bees\n   2 new replies\n   "+srv.forumTopicURL(ctx, busy, 1)) || !strings.Contains(body, "2. Fresh paint") {
		t.Errorf("digest: %s\n%s", subject, body)
	}
	if strings.Contains(body, "Long ago") || strings.Contains(body, "Still held") {
		t.Errorf("the digest lists an old or a held topic:\n%s", body)
	}
	if unsub == "" || !strings.Contains(body, unsub) {
		t.Errorf("way out %q is not in the mail", unsub)
	}

	// The link asks first; the form behind it works without a login.
	code, page, _ := get(t, fx.anon, unsub)
	if code != http.StatusOK || !strings.Contains(page, "Stop getting the weekly digest") {
		t.Fatalf("unsubscribe page: %d", code)
	}
	if u, _ := srv.store.UserByID(ctx, ids["bob"]); !forumMetaBool(u.Meta, forumUMetaDigest) {
		t.Fatal("opening the link already unsubscribed")
	}
	key := srv.forumDigestUnsubKey(ids["bob"])
	form := url.Values{"forum_action": {"unsubscribe_link"}, "t": {"0"}, "u": {itoa64(ids["bob"])}, "k": {key}}
	if code, _, loc := post(t, fx.anon, fx.url("unsubscribe"), form); code != http.StatusFound || !strings.Contains(loc, "forum_msg=digest_off") {
		t.Errorf("unsubscribe form: %d %s", code, loc)
	}
	if u, _ := srv.store.UserByID(ctx, ids["bob"]); forumMetaBool(u.Meta, forumUMetaDigest) {
		t.Error("bob still gets the digest")
	}
	if _, page, _ := get(t, fx.anon, unsub); !strings.Contains(page, "You no longer get the weekly digest") {
		t.Error("the page does not say that it is done")
	}
	// The button of a mail program posts to the link itself; another member's key does nothing.
	_, _, _, unsub = forumMailTo(t, srv, "forum_digest", "anna@example.test")
	oneClick := url.Values{"List-Unsubscribe": {"One-Click"}}
	if code, _, _ := post(t, fx.anon, fx.url("unsubscribe")+"?u="+itoa64(ids["anna"])+"&k="+key, oneClick); code != http.StatusForbidden {
		t.Errorf("one click with a wrong key: %d", code)
	}
	if code, _, _ := post(t, fx.anon, unsub, oneClick); code != http.StatusOK {
		t.Errorf("one click: %d", code)
	}
	if u, _ := srv.store.UserByID(ctx, ids["anna"]); forumMetaBool(u.Meta, forumUMetaDigest) {
		t.Error("anna still gets the digest")
	}

	// A quiet week sends nothing, and an administrator can switch the digest off: the choice goes too.
	if err := srv.forumSetUserMeta(ctx, ids["bob"], map[string]any{forumUMetaDigest: true}); err != nil {
		t.Fatal(err)
	}
	run(monday.AddDate(0, 0, 14))
	if count("bob") != 1 {
		t.Error("a digest without topics went out")
	}
	account := func() string { _, body, _ := get(t, clients["bob"], fx.url("account")); return body }
	if !strings.Contains(account(), `name="digest"`) {
		t.Error("the account page does not offer the digest")
	}
	fx.settings(t, func(st *forumSettings) { st.Digest = false })
	if strings.Contains(account(), `name="digest"`) {
		t.Error("the account page offers a digest that is switched off")
	}
	if _, body, _ := get(t, fx.anon, fx.url("register")); strings.Contains(body, `name="digest"`) {
		t.Error("sign-up offers a digest that is switched off")
	}
	topic("Later on", monday.AddDate(0, 0, 18), false)
	run(monday.AddDate(0, 0, 21))
	if count("bob") != 1 {
		t.Error("a digest went out although it is switched off")
	}
}

// Without a mail server the digest waits instead of being written to a file and counted as sent.
func TestForumDigestWaitsForMail(t *testing.T) {
	fx := forumFrontStart(t, false)
	srv, ctx := fx.srv, fx.ctx
	monday := time.Date(2026, 11, 9, forumDigestHour, 30, 0, 0, srv.loc())
	_, id := fx.member(t, "bob", "forum_participant")
	if err := srv.forumSetUserMeta(ctx, id, map[string]any{forumUMetaDigest: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: fx.forum.ID, AuthorID: 1, Title: "News", Content: "<p>x</p>", At: monday.AddDate(0, 0, -1)}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{monday.AddDate(0, 0, -7), monday} {
		if err := srv.forumWeeklyDigest(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	if n, _, _, _ := forumMailTo(t, srv, "forum_digest", "bob@example.test"); n != 0 {
		t.Fatal("a digest was queued without a mail server")
	}
	srv.cfg.SMTPHost = "smtp.example.test"
	if err := srv.forumWeeklyDigest(ctx, monday.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n, _, _, _ := forumMailTo(t, srv, "forum_digest", "bob@example.test"); n != 1 {
		t.Errorf("%d digests once mail works, want 1", n)
	}
}

// A run that stops in the middle of a page of members (a restart) goes on with the rest of them: nobody is
// left out and nobody gets two.
func TestForumDigestCutShort(t *testing.T) {
	fx := forumFrontStart(t, false)
	srv, ctx := fx.srv, fx.ctx
	srv.cfg.SMTPHost = "smtp.example.test"
	monday := time.Date(2026, 11, 9, forumDigestHour, 30, 0, 0, srv.loc())
	logins := []string{"ada", "ben", "cem", "deb"}
	ids := map[string]int64{}
	for _, l := range logins {
		_, ids[l] = fx.member(t, l, "forum_participant")
		if err := srv.forumSetUserMeta(ctx, ids[l], map[string]any{forumUMetaDigest: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: fx.forum.ID, AuthorID: 1, Title: "News", Content: "<p>x</p>", At: monday.AddDate(0, 0, -1)}); err != nil {
		t.Fatal(err)
	}
	if err := srv.forumWeeklyDigest(ctx, monday.AddDate(0, 0, -7)); err != nil { // starts the clock
		t.Fatal(err)
	}
	// What a run leaves that stopped after its second member: both marked and written to, no progress saved.
	week := monday.Format("2006-01-02")
	topics, err := srv.forumDigestPick(ctx, monday.AddDate(0, 0, -7), monday)
	if err != nil || len(topics) != 1 {
		t.Fatalf("topics: %v %v", topics, err)
	}
	for _, l := range logins[:2] {
		if mine, err := srv.forumDigestClaim(ctx, ids[l], week); err != nil || !mine {
			t.Fatalf("claim: %v %v", mine, err)
		}
		u, err := srv.store.UserByID(ctx, ids[l])
		if err != nil {
			t.Fatal(err)
		}
		srv.forumDigestSend(ctx, u, topics)
	}
	for _, at := range []time.Time{monday.Add(time.Hour), monday.Add(2 * time.Hour)} {
		if err := srv.forumWeeklyDigest(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range logins {
		if n, _, _, _ := forumMailTo(t, srv, "forum_digest", l+"@example.test"); n != 1 {
			t.Errorf("%s got %d digests, want 1", l, n)
		}
	}
	// A new week starts from the beginning.
	if mine, err := srv.forumDigestClaim(ctx, ids["ada"], monday.AddDate(0, 0, 7).Format("2006-01-02")); err != nil || !mine {
		t.Errorf("next week: %v %v", mine, err)
	}
}

// Held and reported posts reach the moderators: a number in the menu, a row on the overview, and one mail
// for everything that came in, not one for each post.
func TestForumModeratorsHear(t *testing.T) {
	fx := forumFrontStart(t, false)
	srv, ctx := fx.srv, fx.ctx
	_, member := fx.member(t, "anna", "forum_participant")
	fx.member(t, "mod", "forum_moderator")
	waiting := func() int {
		return asCount(t, `SELECT count(*) FROM jobs WHERE name = '`+forumModMailJob+`' AND status = 'queued'`)
	}
	if _, body, _ := get(t, fx.admin, fx.base+"/wp-admin/"); strings.Contains(body, "waits for a moderator") {
		t.Error("the menu counts posts although nothing waits")
	}
	held := func(title string) *forumTopic {
		tp, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: fx.forum.ID, AuthorID: member, Title: title, Content: "<p>x</p>", IP: "192.0.2.1", Pending: true})
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	one := held("Cheap watches")
	held("More watches")
	open, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: fx.forum.ID, AuthorID: 1, Title: "Rude words", Content: "<p>x</p>", IP: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := srv.store.UserByID(ctx, member)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.forumReport(ctx, u, open.ID, "spam", ""); err != nil {
		t.Fatal(err)
	}
	if n := waiting(); n != 1 {
		t.Errorf("%d mails to moderators queued, want one for all", n)
	}
	if _, body, _ := get(t, fx.admin, fx.base+"/wp-admin/"); !strings.Contains(body, "3 posts wait for a moderator") {
		t.Error("the menu does not count the waiting posts")
	}
	if _, body, _ := get(t, fx.admin, fx.base+"/wp-admin/forum"); !strings.Contains(body, "view=reported\"><strong>1</strong>") {
		t.Error("the overview does not name the reported post")
	}
	if err := srv.forumModMail(ctx); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{"mod@example.test", "admin@example.com"} {
		n, _, body, _ := forumMailTo(t, srv, "forum_moderation", to)
		if n == 0 && to != "mod@example.test" {
			continue // the administrator's address is the installer's
		}
		if n != 1 || !strings.Contains(body, "Waiting for approval: 2") || !strings.Contains(body, "Reported by members: 1") || !strings.Contains(body, "“Cheap watches” by Anna") {
			t.Errorf("%s: %d mails\n%s", to, n, body)
		}
	}
	if n, _, _, _ := forumMailTo(t, srv, "forum_moderation", "anna@example.test"); n != 0 {
		t.Error("a member without the right to moderate got the mail")
	}
	// The next one waits for the hour to pass.
	if _, err := srv.store.Pool.Exec(ctx, `DELETE FROM jobs WHERE name = $1`, forumModMailJob); err != nil {
		t.Fatal(err)
	}
	held("Even more")
	var at time.Time
	if err := srv.store.Pool.QueryRow(ctx, `SELECT run_at FROM jobs WHERE name = $1`, forumModMailJob).Scan(&at); err != nil || time.Until(at) < 50*time.Minute {
		t.Errorf("the next mail goes out at %v (%v)", at, err)
	}
	// Nothing is left to do: no mail. Switched off: no job.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET status = 'publish' WHERE type = 'topic' AND status = 'pending'`); err != nil {
		t.Fatal(err)
	}
	srv.forumResolveReports(ctx, 1, open.ID)
	if err := srv.forumModMail(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _, _, _ := forumMailTo(t, srv, "forum_moderation", "mod@example.test"); n != 1 {
		t.Error("a mail went out although nothing waits")
	}
	if _, err := srv.store.Pool.Exec(ctx, `DELETE FROM jobs WHERE name = $1`, forumModMailJob); err != nil {
		t.Fatal(err)
	}
	fx.settings(t, func(st *forumSettings) { st.NotifyMods = false })
	held("Quiet")
	if waiting() != 0 {
		t.Error("a mail is queued although the setting is off")
	}
	_ = one
}

// A spammer goes with everything they wrote: from the Members screen, and when the account is deleted.
func TestForumRemoveMemberPosts(t *testing.T) {
	fx := forumFrontStart(t, false)
	srv, ctx := fx.srv, fx.ctx
	fill := func(login string) (int64, *forumTopic) {
		_, id := fx.member(t, login, "forum_participant")
		tp, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: fx.forum.ID, AuthorID: id, Title: "Offer of " + login, Content: "<p>x</p>", IP: "192.0.2.1"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := srv.forumCreateReply(ctx, forumNewReply{TopicID: tp.ID, AuthorID: id, Content: "<p>buy</p>", IP: "192.0.2.1"}); err != nil {
			t.Fatal(err)
		}
		return id, tp
	}
	status := func(tp *forumTopic) int { code, _, _ := get(t, fx.anon, srv.forumTopicURL(ctx, tp, 1)); return code }

	spammer, offer := fill("spammy")
	_, body, _ := get(t, fx.admin, fx.base+"/wp-admin/forum?tab=members&action=member&user="+itoa64(spammer))
	if !strings.Contains(body, `value="spam_all"`) {
		t.Fatal("the member screen has no button to remove all posts")
	}
	nonce := formNonce(t, body)
	if code, _, loc := post(t, fx.admin, fx.base+"/wp-admin/forum?tab=members", url.Values{"_wpnonce": {nonce}, "member_do": {"spam_all"}, "user": {itoa64(spammer)}}); code != http.StatusFound || !strings.Contains(loc, "msg=member_spam_all") {
		t.Fatalf("remove all posts: %d %s", code, loc)
	}
	if status(offer) != http.StatusNotFound {
		t.Error("the spammer's topic is still public")
	}
	if n := asCount(t, `SELECT count(*) FROM posts WHERE author_id = `+strconv.FormatInt(spammer, 10)+` AND status = 'trash' AND meta->>'`+forumMetaSpam+`' = 'true'`); n != 2 {
		t.Errorf("%d posts in the spam, want 2", n)
	}
	var blocked bool
	if err := srv.store.Pool.QueryRow(ctx, `SELECT `+forumSQLBlocked+` FROM users u WHERE u.id = $1`, spammer).Scan(&blocked); err != nil || !blocked {
		t.Errorf("the spammer is not blocked (%v)", err)
	}
	// Not for an administrator's own posts.
	if _, _, loc := post(t, fx.admin, fx.base+"/wp-admin/forum?tab=members", url.Values{"_wpnonce": {nonce}, "member_do": {"spam_all"}, "user": {"1"}}); !strings.Contains(loc, "error=") {
		t.Errorf("removing one's own posts: %s", loc)
	}

	remove := func(id int64, extra url.Values) {
		t.Helper()
		_, list, _ := get(t, fx.admin, fx.base+"/wp-admin/users")
		_, ask, _ := post(t, fx.admin, fx.base+"/wp-admin/users", url.Values{"_wpnonce": {formNonce(t, list)}, "action": {"delete"}, "users[]": {itoa64(id)}})
		if !strings.Contains(ask, "(1 topic, 1 reply)") || !strings.Contains(ask, `name="delete_forum"`) {
			t.Fatal("the deletion screen does not name the forum posts")
		}
		form := url.Values{"_wpnonce": {formNonce(t, ask)}, "action": {"dodelete"}, "users[]": {itoa64(id)}, "delete_option": {"delete"}}
		for k, v := range extra {
			form[k] = v
		}
		if code, _, loc := post(t, fx.admin, fx.base+"/wp-admin/users", form); code != http.StatusFound || !strings.Contains(loc, "update=del") {
			t.Fatalf("delete user: %d %s", code, loc)
		}
	}
	gone, goneTopic := fill("gone")
	remove(gone, url.Values{"delete_forum": {"1"}})
	if status(goneTopic) != http.StatusNotFound {
		t.Error("the topic of the deleted user is still public")
	}
	kept, keptTopic := fill("kept")
	remove(kept, nil)
	if status(keptTopic) != http.StatusOK {
		t.Error("the topic went although the box was not ticked")
	}
}
