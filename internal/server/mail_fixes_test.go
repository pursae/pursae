package server

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
)

// The mails of the site are in the language of whoever reads them: the account's own language, else the
// site's.
func TestMailInReadersLanguage(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	gooTRSetup(t, srv)
	admin, err := srv.store.UserByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.mailTextFor(admin).F("[%s] Login lockout", "Site"); got != "[Site] Oturum açma kilidi" {
		t.Errorf("account without a language: %q, want the site's Turkish", got)
	}
	if got := srv.mailTextTo(ctx, "nobody@example.test").T("Review them:"); got == "Review them:" {
		t.Error("an address without an account does not get the site's language")
	}
	admin.Meta["locale"] = "en_US"
	if got := srv.mailTextFor(admin).F("[%s] Login lockout", "Site"); got != "[Site] Login lockout" {
		t.Errorf("account set to English: %q", got)
	}
	if got := srv.mailTextFor(nil).N("Currently %s comment is waiting for approval. Please visit the moderation panel:",
		"Currently %s comments are waiting for approval. Please visit the moderation panel:", 3); !strings.Contains(got, "3") {
		t.Errorf("plural: %q", got)
	}
}

// The moderation mail counts what is really waiting, and its links open a page that asks first: opening a
// link (a mail scanner does that) changes nothing.
func TestCommentModerationMailLinks(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"comment_moderation": true, "moderation_notify": true, "comment_previously_approved": false}); err != nil {
		t.Fatal(err)
	}
	p := &store.Post{Type: "post", Title: "Hello there", Slug: "hello-there", Status: "publish", AuthorID: 1, CommentStatus: "open"}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	add := func(name string) int64 {
		var id int64
		if err := srv.store.Pool.QueryRow(ctx, `INSERT INTO comments (post_id, author_name, author_email, content, status, created_at) VALUES ($1, $2, 'v@example.test', 'Nice <b>post</b>', 'pending', now()) RETURNING id`, p.ID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second := add("First"), add("Second")
	status := func(id int64) string {
		var s string
		_ = srv.store.Pool.QueryRow(ctx, `SELECT status FROM comments WHERE id = $1`, id).Scan(&s)
		return s
	}
	for action, want := range map[string]string{"approve": "You are about to approve the following comment:", "trash": "You are about to move the following comment to the Trash:",
		"spam": "You are about to mark the following comment as spam:"} {
		code, body, _ := get(t, c, ts.URL+"/wp-admin/comment?action="+action+"&c="+itoa64(first))
		if code != http.StatusOK || !strings.Contains(body, want) || !strings.Contains(body, "Nice &lt;b&gt;post&lt;/b&gt;") {
			t.Errorf("%s: %d, page lacks the question or the comment", action, code)
		}
		if st := status(first); st != "pending" {
			t.Fatalf("opening the %s link changed the comment to %q", action, st)
		}
	}
	confirm := func(action string, id int64) {
		_, body, _ := get(t, c, ts.URL+"/wp-admin/comment?action="+action+"&c="+itoa64(id))
		body = body[strings.Index(body, "comment-ays-submit"):]
		q := url.Values{}
		for _, m := range regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(body, -1) {
			q.Set(m[1], m[2])
		}
		get(t, c, ts.URL+"/wp-admin/comment?"+q.Encode())
	}
	confirm("approve", first)
	confirm("spam", second)
	if a, b := status(first), status(second); a != "approved" || b != "spam" {
		t.Errorf("after confirming: %q and %q, want approved and spam", a, b)
	}
	if code, _, _ := get(t, anonClient(), ts.URL+"/wp-admin/comment?action=approve&c="+itoa64(second)); code == http.StatusOK {
		t.Error("the page is open to visitors")
	}
}

// Without a mailer an entry says so in words, the Contact screens warn, and the menu counts new entries.
func TestGontactEntriesWithoutMail(t *testing.T) {
	base, c, srv, f, _, submit := gontactEntryEnv(t)
	ctx := context.Background()
	if _, out, raw := submit("your-name", "Zed", "your-message", "first line"); out["status"] != "mail_sent" {
		t.Fatalf("submission: %s", raw)
	}
	srv.runDueJobs(ctx, "test", srv.jobHandlers())
	_, dash, _ := get(t, c, base+"/wp-admin/")
	if !regexp.MustCompile(`page=wpcf7-entries[^>]*>Entries <span class="awaiting-mod count-1"`).MatchString(dash) {
		t.Error("the Contact menu does not count the new entry")
	}
	_, list, _ := get(t, c, base+"/wp-admin/admin?page="+gontactEntriesPage)
	for _, want := range []string{"Not sent: e-mail is not set up", "Form messages do not reach you by e-mail.", "Set up e-mail", "your-name: Zed | your-email: ann@example.org | your-message: first line"} {
		if !strings.Contains(list, want) {
			t.Errorf("Entries lacks %q", want)
		}
	}
	_, dash, _ = get(t, c, base+"/wp-admin/")
	if strings.Contains(dash, `Entries <span class="awaiting-mod`) {
		t.Error("the bubble stays after the entries were opened")
	}
	// Filter, and the entry in the order of the form.
	if _, body, _ := get(t, c, base+"/wp-admin/admin?page="+gontactEntriesPage+"&mail_status=file"); !strings.Contains(body, "Zed") {
		t.Error("the filter does not find the entry")
	}
	var id int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT max(id) FROM gontact_entries`).Scan(&id)
	_, body, _ := get(t, c, base+"/wp-admin/admin?page="+gontactEntriesPage+"&entry="+itoa64(id))
	last := -1
	for _, k := range []string{"your-name", "your-email", "your-subject", "your-message"} {
		at := strings.Index(body, `translate="no">`+k+`</th>`)
		if at <= last {
			t.Errorf("field %s is not in the form's order", k)
		}
		last = at
	}
	// An uploaded file is only a name here.
	tags := []*gfTag{{Name: "cv", BaseType: "file"}, {Name: "your-name", BaseType: "text"}}
	if got := gfEntryKeys(map[string]string{"your-name": "a", "cv": "b.pdf", "old": "x"}, tags); strings.Join(got, ",") != "cv,your-name,old" {
		t.Errorf("order: %v", got)
	}
	// With a mailer the warning is gone.
	srv.cfg.SMTPHost = "smtp.example.test"
	if _, body, _ := get(t, c, base+"/wp-admin/admin?page=wpcf7&post="+itoa64(f.ID)+"&action=edit"); strings.Contains(body, "do not reach you by e-mail") {
		t.Error("the warning stays with working e-mail")
	}
}

// A form made in one language answers in the language of the page under Pursae Multi Language; texts the
// owner wrote stay.
func TestGontactFormLanguage(t *testing.T) {
	base, c, srv := gontactSetup(t, true)
	ctx := context.Background()
	gooTRSetup(t, srv)
	_, body, _ := get(t, c, base+"/wp-admin/admin?page=wpcf7-new&locale=en_US")
	if !strings.Contains(body, "Thank you for your message. It has been sent.") || !strings.Contains(body, `id="wpcf7-new-locale"`) {
		t.Error("no form in English on a Turkish site")
	}
	tr := srv.gontactDefaultFormIn("tr_TR")
	tr.Messages["spam"] = "Kendi metnim"
	en := srv.gontactInLocale(tr, "en_US", true)
	if en.Messages["mail_sent_ok"] != "Thank you for your message. It has been sent." || en.Messages["spam"] != "Kendi metnim" || en.Form != gfDefaultFormTemplate || en.Locale != "en_US" {
		t.Errorf("Turkish form in English: %q %q %q", en.Messages["mail_sent_ok"], en.Messages["spam"], en.Locale)
	}
	if tr.Messages["mail_sent_ok"] == en.Messages["mail_sent_ok"] || tr.Locale != "tr_TR" {
		t.Error("the original form changed")
	}
	tr.Form = "[text* ad]"
	if got := srv.gontactInLocale(tr, "en_US", true); got.Form != "[text* ad]" {
		t.Errorf("the owner's form changed: %q", got.Form)
	}
	// On a page and through the REST route the script calls.
	golylangToggle(t, c, base, "activate")
	pllAddLanguage(t, c, base, "Türkçe", "tr_TR", "tr", "tr")
	pllAddLanguage(t, c, base, "English", "en_US", "en", "us")
	forms, _, _ := srv.gontactForms(ctx, "", "", "", 1, -1)
	route := base + "/wp-json/contact-form-7/v1/contact-forms/" + itoa64(forms[0].ID) + "/feedback/schema"
	for lang, want := range map[string]string{"en": "Please fill out this field.", "tr": "Lütfen bu alanı doldurun."} {
		if _, body, _ := get(t, anonClient(), route+"?lang="+lang); !strings.Contains(body, want) {
			t.Errorf("schema for %s lacks %q: %.300s", lang, want, body)
		}
	}
}

// Followers of a topic get the reply mail in their own language, whatever language the reply came from.
func TestForumReplyMailLanguage(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	forumActivateLink(t, c, ts.URL)
	golylangToggle(t, c, ts.URL, "activate")
	pllAddLanguage(t, c, ts.URL, "English", "en_US", "en", "us")
	pllAddLanguage(t, c, ts.URL, "Deutsch", "de_DE", "de", "de")
	ctx := context.Background()
	st := srv.forumLoad()
	st.Notify = true
	if err := srv.forumSave(ctx, st); err != nil {
		t.Fatal(err)
	}
	fid, err := srv.forumSaveForum(ctx, forumForumInput{Title: "General"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := srv.forumCreateTopic(ctx, forumNewTopic{ForumID: fid, AuthorID: 1, Title: "Plans", Content: "<p>plans</p>", IP: "192.0.2.1", At: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	for login, loc := range map[string]string{"anna": "de_DE", "bob": ""} {
		var id int64
		if err := srv.store.Pool.QueryRow(ctx, `INSERT INTO users (login, email, password_hash, nicename, display_name) VALUES ($1, $2, '', $1, $1) RETURNING id`, login, login+"@example.test").Scan(&id); err != nil {
			t.Fatal(err)
		}
		if loc != "" {
			if err := srv.forumSetUserMeta(ctx, id, map[string]any{"locale": loc}); err != nil {
				t.Fatal(err)
			}
		}
		if err := srv.forumSubscribe(ctx, id, tp.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	r, err := srv.forumCreateReply(ctx, forumNewReply{TopicID: tp.ID, AuthorID: 1, Content: "<p>more</p>", IP: "192.0.2.1", At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	srv.forumNotifyReply(ctx, r.ID)
	bodyOf := func(to string) string {
		for _, m := range mailJobs(t, srv) {
			if list, _ := m["To"].([]any); len(list) > 0 && list[0] == to {
				s, _ := m["Body"].(string)
				return s
			}
		}
		return ""
	}
	anna, bob := bodyOf("anna@example.test"), bodyOf("bob@example.test")
	if !strings.Contains(anna, "Hallo anna,") || !strings.Contains(anna, "/de/") {
		t.Errorf("German member: %s", anna)
	}
	if !strings.Contains(bob, "Hi bob,") || strings.Contains(bob, "/de/") {
		t.Errorf("member without a language: %s", bob)
	}
}

// Without e-mail the authenticator app can be set up once backup codes are saved: one has to be typed in
// before the app's key exists, and the codes really get the user back in.
func TestAdminSecTOTPWithoutMail(t *testing.T) {
	base, c, srv := asStart(t)
	if ok, _ := srv.asMailReady(); ok {
		t.Fatal("e-mail is set up")
	}
	do := func(v url.Values) string { _, body, _ := asAccount(t, c, base, v); return body }
	if body := do(url.Values{"adminsec_do": {"totp_start"}, "adminsec_password": {"wrong"}}); strings.Contains(body, "save your backup codes") {
		t.Fatal("setup started without the password")
	}
	body := do(url.Values{"adminsec_do": {"totp_start"}, "adminsec_password": {"correct horse"}})
	codes := regexp.MustCompile(`<li>([a-z0-9]{5}-[a-z0-9]{5})</li>`).FindAllStringSubmatch(body, -1)
	if len(codes) != 10 || asKeyRe.MatchString(body) {
		t.Fatalf("%d backup codes, app key shown: %v", len(codes), asKeyRe.MatchString(body))
	}
	// Neither skipping the step nor a made-up code gets to the app.
	if body := do(url.Values{"adminsec_do": {"totp_verify"}, "code": {"123456"}}); !strings.Contains(body, "The setup expired") {
		t.Error("the codes step can be skipped")
	}
	if asCount(t, `SELECT count(*) FROM adminsec_factors WHERE totp_enabled`) != 0 {
		t.Fatal("app on before the codes were confirmed")
	}
	body = do(url.Values{"adminsec_do": {"totp_codes"}, "code": {"aaaaa-bbbbb"}})
	if !strings.Contains(body, "This is not one of your new backup codes") || asKeyRe.MatchString(body) {
		t.Error("a wrong backup code was accepted")
	}
	body = do(url.Values{"adminsec_do": {"totp_codes"}, "code": {codes[0][1]}})
	m := asKeyRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no app key after confirming the codes: %.400s", body)
	}
	key := strings.ReplaceAll(m[1], " ", "")
	if body = do(url.Values{"adminsec_do": {"totp_verify"}, "code": {totpCode(key, time.Now())}}); !strings.Contains(body, "your backup codes are the only other way in") {
		t.Fatalf("totp_verify: %.500s", body)
	}
	if n := asCount(t, `SELECT count(*) FROM adminsec_factors WHERE totp_enabled AND NOT email_enabled`); n != 1 {
		t.Fatalf("app not on: %d", n)
	}
	// Login: the password alone is not enough, and the code typed to confirm still works once.
	anon := anonClient()
	_, body, _ = post(t, anon, base+"/wp-login", url.Values{"log": {"admin"}, "pwd": {"correct horse"}})
	tok := asToken(t, body)
	if strings.Contains(body, "Email me a code") {
		t.Error("login offers a code by e-mail")
	}
	code, body, loc := post(t, anon, base+"/wp-login?action=adminsec_2fa", url.Values{"adminsec_token": {tok}, "provider": {"backup"}, "authcode": {codes[0][1]}})
	if code != http.StatusFound || loc == "" {
		t.Errorf("backup code refused at login: %d %.300s", code, body)
	}
	if n := asCount(t, `SELECT count(*) FROM adminsec_factors WHERE email_enabled`); n != 0 {
		t.Error("e-mailed codes on: " + strconv.Itoa(n))
	}
}
