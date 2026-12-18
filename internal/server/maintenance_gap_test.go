package server

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"wpgo/internal/webbuilder"
)

func TestMaintPasswordOK(t *testing.T) {
	h, err := maintPasswordHash("open sesame")
	if err != nil || !strings.HasPrefix(h, "$2") || strings.Contains(h, "sesame") {
		t.Fatalf("hash %q %v", h, err)
	}
	if ok, legacy := maintPasswordOK(h, "open sesame"); !ok || legacy {
		t.Error("hash: right password")
	}
	if ok, _ := maintPasswordOK(h, "nope"); ok {
		t.Error("hash: wrong password")
	}
	if ok, legacy := maintPasswordOK("plain1", "plain1"); !ok || !legacy {
		t.Error("legacy plain text")
	}
	if ok, _ := maintPasswordOK("", ""); ok {
		t.Error("empty password accepted")
	}
}

func TestMaintenanceGapPasswordHashedAndNotPrinted(t *testing.T) {
	ts, c, srv := maintenanceSite(t)
	base := ts.URL
	maintSaveTab(t, c, base, "access", url.Values{"site_password": {"open sesame"}, "show_logged_in": {"1"}, "password_button": {"1"}})
	st := srv.maintLoad()
	if !strings.HasPrefix(st.SitePassword, "$2") {
		t.Fatalf("stored password %q is not a hash", st.SitePassword)
	}
	_, body, _ := get(t, c, base+"/wp-admin/admin?page=maintenance&tab=access")
	if strings.Contains(body, "open sesame") || strings.Contains(body, st.SitePassword) {
		t.Error("the password or its hash is printed in the form")
	}
	// An empty field keeps it, the remove box clears it.
	maintSaveTab(t, c, base, "access", url.Values{"show_logged_in": {"1"}, "password_button": {"1"}})
	if srv.maintLoad().SitePassword != st.SitePassword {
		t.Error("an empty field must keep the saved password")
	}
	maintEdit(t, srv, func(s *maintSettings) { s.Enabled = true })
	b := bodyOf(anonGet(t, base+"/"))
	nonce := regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`).FindStringSubmatch(b)
	if nonce == nil {
		t.Skip("no password form on the page (button off)")
	}
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, _ := anon.PostForm(base+"/wp-admin/admin-post?action=mtnc_unlock", url.Values{"_wpnonce": {nonce[1]}, "password": {"open sesame"}, "_wp_http_referer": {"/"}})
	resp.Body.Close()
	var got bool
	for _, ck := range resp.Cookies() {
		got = got || ck.Name == maintUnlockCookie
	}
	if !got {
		t.Error("the right password did not unlock")
	}
	maintSaveTab(t, c, base, "access", url.Values{"show_logged_in": {"1"}, "site_password_remove": {"1"}})
	if srv.maintLoad().SitePassword != "" {
		t.Error("remove did not clear the password")
	}
}

func TestMaintenanceGapSubscriberNotify(t *testing.T) {
	ts, c, srv := maintenanceSite(t)
	base := ts.URL
	maintSaveTab(t, c, base, "modules", url.Values{"subscribe": {"1"}, "double_optin": {"1"}, "notify_on_open": {"1"},
		"notify_subject": {"%sitetitle% is live"}, "notify_body": {"Come in: %siteurl%"}})
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled = true })
	b := bodyOf(anonGet(t, base+"/"))
	nonce := regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`).FindStringSubmatch(b)[1]
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := anon.PostForm(base+"/wp-admin/admin-post?action=mtnc_subscribe", url.Values{"_wpnonce": {nonce}, "email": {"gap@example.test"}, "_wp_http_referer": {"/"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	ctx := context.Background()
	subs, _ := srv.maintSubscribers(ctx)
	if len(subs) != 1 || !subs[0].Pending {
		t.Fatalf("subscribers %+v, want one pending", subs)
	}
	// Unconfirmed addresses are not mailed.
	if n, _ := srv.maintNotifySubscribers(ctx, "x", "y"); n != 0 {
		t.Errorf("notified %d unconfirmed subscribers", n)
	}
	// Wrong token refused, right one confirms.
	if r := anonGet(t, base+"/wp-admin/admin-post?action=mtnc_confirm&e=gap@example.test&t=bad"); r.StatusCode != http.StatusForbidden {
		t.Errorf("bad confirm token: %d", r.StatusCode)
	}
	if r := anonGet(t, srv.maintSubURL(ctx, "mtnc_confirm", "gap@example.test")); r.StatusCode != http.StatusOK {
		t.Fatalf("confirm: %d", r.StatusCode)
	}
	if subs, _ = srv.maintSubscribers(ctx); subs[0].Pending {
		t.Fatal("still pending after the link")
	}
	before := len(mailJobs(t, srv))
	if err := srv.maintSetMode(ctx, false); err != nil {
		t.Fatal(err)
	}
	jobs := mailJobs(t, srv)
	if len(jobs) != before+1 {
		t.Fatalf("mails queued on opening: %d, want 1", len(jobs)-before)
	}
	last := jobs[len(jobs)-1]
	if !strings.Contains(last["Subject"].(string), "is live") || !strings.Contains(last["Body"].(string), "mtnc_unsubscribe") {
		t.Errorf("mail %v", last)
	}
	if n, _ := srv.maintNotifySubscribers(ctx, "x", "y"); n != 0 {
		t.Error("a subscriber was told twice")
	}
	// Unsubscribe needs a POST.
	u := srv.maintSubURL(ctx, "mtnc_unsubscribe", "gap@example.test")
	anonGet(t, u)
	if subs, _ = srv.maintSubscribers(ctx); len(subs) != 1 {
		t.Fatal("a GET removed the subscriber")
	}
	pu, _ := url.Parse(u)
	resp, _ = anon.PostForm(u, pu.Query())
	resp.Body.Close()
	if subs, _ = srv.maintSubscribers(ctx); len(subs) != 0 {
		t.Error("unsubscribe did not remove the address")
	}
}

func TestMaintenanceGapAnalyticsConsentAndRESTStatus(t *testing.T) {
	ts, _, srv := maintenanceSite(t)
	base := ts.URL
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled, st.Analytics, st.BlockREST = true, "G-ABC12345", true })
	if b := bodyOf(anonGet(t, base+"/")); !strings.Contains(b, `<script async src="https://www.googletagmanager.com`) {
		t.Error("without Pursae Cookie the tag loads as before")
	}
	if err := srv.settings.Set(context.Background(), map[string]any{gooikeSetting: true}); err != nil {
		t.Fatal(err)
	}
	b := bodyOf(anonGet(t, base+"/"))
	if strings.Contains(b, `<script async src="https://www.googletagmanager.com`) || !strings.Contains(b, `data-gooike-category="statistics"`) ||
		!strings.Contains(b, "gooike-consent-mode") {
		t.Error("with Pursae Cookie the tag must be held back until consent")
	}
	// Coming Soon: REST is refused with 403, not 503; Maintenance keeps 503.
	if r := anonGet(t, base+"/wp-json/wp/v2/posts"); r.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("maintenance REST: %d", r.StatusCode)
	}
	maintEdit(t, srv, func(st *maintSettings) { st.Mode = "coming_soon" })
	r := anonGet(t, base+"/wp-json/wp/v2/posts")
	if r.StatusCode != http.StatusForbidden || r.Header.Get("Retry-After") != "" {
		t.Errorf("coming soon REST: %d retry-after %q", r.StatusCode, r.Header.Get("Retry-After"))
	}
}

func TestMaintenanceUnlockRateLimitAndPasswordLength(t *testing.T) {
	ts, c, srv := maintenanceSite(t)
	base := ts.URL
	_, body, _ := get(t, c, base+"/wp-admin/admin?page=maintenance&tab=access")
	form := url.Values{"_wpnonce": {formNonce(t, body)}, "tab": {"access"}, "show_logged_in": {"1"}, "site_password": {"short12"}}
	if _, _, loc := post(t, c, base+"/wp-admin/admin?page=maintenance", form); !strings.Contains(loc, "mtnc-error") {
		t.Fatalf("a 7-character site password was accepted: %s", loc)
	}
	maintSaveTab(t, c, base, "access", url.Values{"site_password": {"open sesame"}, "show_logged_in": {"1"}, "password_button": {"1"}})
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled = true })
	nonce := regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`).FindStringSubmatch(bodyOf(anonGet(t, base+"/")))
	if nonce == nil {
		t.Fatal("no password form on the maintenance page")
	}
	defer func() { gooikeLimiter.Lock(); gooikeLimiter.hits = map[string]int{}; gooikeLimiter.Unlock() }()
	gooikeLimiter.Lock()
	gooikeLimiter.hits = map[string]int{}
	gooikeLimiter.window = time.Now()
	gooikeLimiter.Unlock()
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	try := func(pw string) *http.Response {
		resp, err := anon.PostForm(base+"/wp-admin/admin-post?action=mtnc_unlock", url.Values{"_wpnonce": {nonce[1]}, "password": {pw}, "_wp_http_referer": {"/"}})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	for i := 0; i < maintUnlockPerMinute; i++ {
		if r := try("wrong guess"); r.StatusCode != http.StatusSeeOther {
			t.Fatalf("attempt %d: %d", i+1, r.StatusCode)
		}
	}
	r := try("open sesame") // even the right password is refused once the limit is hit
	if r.StatusCode != http.StatusTooManyRequests || len(r.Cookies()) != 0 {
		t.Errorf("after %d attempts: %d, cookies %v", maintUnlockPerMinute, r.StatusCode, r.Cookies())
	}
}

func TestMaintenanceScheduledStartAndLoadCache(t *testing.T) {
	ts, _, srv := maintenanceSite(t)
	base := ts.URL
	fmtT := func(d time.Duration) string { return time.Now().In(srv.loc()).Add(d).Format("2006-01-02T15:04") }
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled, st.StartDate = true, fmtT(2*time.Hour) })
	if r := anonGet(t, base+"/"); r.StatusCode != http.StatusOK {
		t.Errorf("before the scheduled start the site must be open, got %d", r.StatusCode)
	}
	maintEdit(t, srv, func(st *maintSettings) { st.StartDate = fmtT(-time.Hour) })
	if r := anonGet(t, base+"/"); r.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("after the start the maintenance page is due, got %d", r.StatusCode)
	}
	// The scheduler tick alone (no visitor) switches the mode off when the countdown ended.
	maintEdit(t, srv, func(st *maintSettings) {
		st.StartDate, st.Countdown, st.AutoDisable, st.CountdownEnd = "", true, true, fmtT(-time.Minute)
	})
	srv.maintTick(context.Background())
	if srv.maintLoad().Enabled {
		t.Error("maintTick did not apply the auto-disable")
	}
	// The cached decode is invalidated by a save and not shared by reference.
	a := srv.maintLoad()
	a.Social["x"] = "mutated"
	if _, ok := srv.maintLoad().Social["x"]; ok {
		t.Error("a caller's change leaked into the cached settings")
	}
	maintEdit(t, srv, func(st *maintSettings) { st.Heading = "Fresh heading" })
	if srv.maintLoad().Heading != "Fresh heading" {
		t.Error("the settings cache returned stale data after a save")
	}
}

func TestMaintenanceTranslatedPage(t *testing.T) {
	ts, c, srv := maintenanceSite(t)
	base := ts.URL
	golylangToggle(t, c, base, "activate")
	pllAddLanguage(t, c, base, "English", "en_US", "en", "us")
	pllAddLanguage(t, c, base, "Türkçe", "tr_TR", "tr", "tr")
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled, st.Heading, st.Content = true, "Back soon", "We are upgrading." })
	ctx := context.Background()
	if err := srv.pllSetString(ctx, "tr", "Back soon", "Birazdan döneceğiz"); err != nil {
		t.Fatal(err)
	}
	srv.pllFlushStrings()
	get := func(accept, path string) string {
		req, _ := http.NewRequest(http.MethodGet, base+path, nil)
		if accept != "" {
			req.Header.Set("Accept-Language", accept)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return bodyOf(resp)
	}
	if b := get("tr-TR,tr;q=0.9", "/"); !strings.Contains(b, "Birazdan döneceğiz") || !strings.Contains(b, `lang="tr-TR"`) {
		t.Errorf("Turkish visitor did not get the translated page:\n%.600s", b)
	}
	if b := get("tr-TR", "/en/"); !strings.Contains(b, "Back soon") || strings.Contains(b, "Birazdan") {
		t.Error("the language code in the URL must win over Accept-Language")
	}
	if b := get("de", "/"); !strings.Contains(b, "Back soon") {
		t.Error("an untranslated or unknown language falls back to the original text")
	}
	if !strings.Contains(get("tr", "/"), "We are upgrading.") {
		t.Error("a string without a translation must stay as written")
	}
}

func TestMaintenanceWebBuilderPage(t *testing.T) {
	ts, c, srv := maintenanceSite(t)
	base := ts.URL
	tpl := wbtTemplate(t, srv, webbuilder.TemplateHeader, "Back soon design", nil, 0, "publish")
	draft := wbtTemplate(t, srv, webbuilder.TemplateHeader, "Draft design", nil, 0, "draft")
	// The select offers the published template only; a draft is refused on save.
	code0, body, _ := get(t, c, base+"/wp-admin/admin?page=maintenance&tab=general")
	_ = code0
	if !strings.Contains(body, "Back soon design") || strings.Contains(body, "Draft design") {
		t.Error("the Page Design select must list published templates only")
	}
	_, nbody, _ := get(t, c, base+"/wp-admin/admin?page=maintenance&tab=general")
	bad := url.Values{"_wpnonce": {formNonce(t, nbody)}, "tab": {"general"}, "status": {"1"}, "web_builder_page": {itoa64(draft.ID)}}
	if _, _, loc := post(t, c, base+"/wp-admin/admin?page=maintenance", bad); !strings.Contains(loc, "mtnc-error") {
		t.Errorf("a draft template was accepted: %s", loc)
	}
	maintSaveTab(t, c, base, "general", url.Values{"status": {"1"}, "web_builder_page": {itoa64(tpl.ID)}, "mode": {"maintenance"}})
	if srv.maintLoad().WBTemplate != tpl.ID {
		t.Fatal("the template was not saved")
	}
	r := anonGet(t, base+"/")
	b := bodyOf(r)
	if r.StatusCode != http.StatusServiceUnavailable || !strings.Contains(b, "Back soon design") || !strings.Contains(b, `data-wb-root`) || strings.Contains(b, "mtnc-") {
		t.Fatalf("Web Builder page: %d\n%.600s", r.StatusCode, b)
	}
	if r.Header.Get("Retry-After") == "" || !strings.Contains(r.Header.Get("Cache-Control"), "no-store") {
		t.Error("the Web Builder page must keep the maintenance headers")
	}
	// A template that stops being published falls back to the built-in page.
	if _, err := srv.store.Pool.Exec(context.Background(), `UPDATE posts SET status = 'draft' WHERE id = $1`, tpl.ID); err != nil {
		t.Fatal(err)
	}
	if b := bodyOf(anonGet(t, base+"/")); strings.Contains(b, "Back soon design") || !strings.Contains(b, "mtnc-") {
		t.Error("an unpublished template must fall back to the built-in page")
	}
}

// Payment providers' notifications and the return from the bank pass the gate in both modes: an
// answer with the maintenance page would lose the notification (Coming Soon even answers 200).
func TestMaintenancePaymentCallbacksPass(t *testing.T) {
	ts, _, srv := maintenanceSite(t)
	base := ts.URL
	if err := srv.settings.Set(context.Background(), map[string]any{gooSetting: true}); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"maintenance", "coming_soon"} {
		maintEdit(t, srv, func(st *maintSettings) { st.Enabled, st.Mode = true, mode })
		for _, u := range []string{"/wc-api/goo_nosuch/", "/?wc-api=goo_nosuch", "/wc-api/goo_nosuch/?pay=notify"} {
			resp, err := http.Post(base+u, "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			b := bodyOf(resp)
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest || strings.Contains(b, "mtnc-main") || strings.TrimSpace(b) != "-1" {
				t.Errorf("%s %s: %d %.80q, want the store's 400 -1", mode, u, resp.StatusCode, b)
			}
		}
		// Other pages stay closed, a wc-api parameter on a page path included.
		if r := anonGet(t, base+"/sample-page/?wc-api=x"); !strings.Contains(bodyOf(r), "mtnc-main") {
			t.Errorf("%s: a page with ?wc-api= passed the gate (%d)", mode, r.StatusCode)
		}
	}
	// Without Pursae Commerce the path is just a page and stays closed.
	_ = srv.settings.Set(context.Background(), map[string]any{gooSetting: false})
	if r := anonGet(t, base+"/wc-api/goo_nosuch/"); !strings.Contains(bodyOf(r), "mtnc-main") {
		t.Errorf("commerce off: /wc-api/ passed the gate (%d)", r.StatusCode)
	}
}

// A visitor let through a closed site (secret link, site password, IP list) gets the real page
// without it entering the page cache or a proxy / Cloudflare in front; the scheduled start purges.
func TestMaintenanceBypassIsPrivate(t *testing.T) {
	ts, _, srv := maintenanceSite(t)
	base := ts.URL
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cache_enabled": true, "wpgo_cf_mode": cfModeManual}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled, st.Mode, st.SecretKey = true, "coming_soon", "k" })
	var ck *http.Cookie
	for _, x := range anonGet(t, base+"/?k").Cookies() {
		if x.Name == maintAccessCookie {
			ck = x
		}
	}
	if ck == nil {
		t.Fatal("no access cookie")
	}
	for i := 0; i < 2; i++ {
		r := anonGet(t, base+"/", ck)
		if strings.Contains(bodyOf(r), "mtnc-main") || r.StatusCode != http.StatusOK {
			t.Fatalf("request %d: the access cookie did not open the site (%d)", i, r.StatusCode)
		}
		if cc := r.Header.Get("Cache-Control"); !strings.Contains(cc, "private") || !strings.Contains(cc, "no-store") {
			t.Errorf("request %d: Cache-Control %q, want private, no-store", i, cc)
		}
		if v := r.Header.Get("Cloudflare-CDN-Cache-Control"); v != "no-store" {
			t.Errorf("request %d: Cloudflare-CDN-Cache-Control %q", i, v)
		}
		if v := r.Header.Get("X-WPGo-Cache"); v == "hit" {
			t.Errorf("request %d: served from the page cache", i)
		}
	}
	// Visitors without access still get the maintenance page, never the page the cookie holder saw.
	if r := anonGet(t, base+"/"); !strings.Contains(bodyOf(r), "mtnc-main") {
		t.Fatal("the real page leaked to a visitor without access")
	}

	// Scheduled start: a page cached while the site was open is purged when the start arrives.
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled, st.StartDate = false, "" })
	anonGet(t, base+"/")
	if r := anonGet(t, base+"/"); r.Header.Get("X-WPGo-Cache") != "hit" {
		t.Fatalf("the open site's front page is not cached: %q", r.Header.Get("X-WPGo-Cache"))
	}
	start := time.Now().In(srv.loc()).Add(-time.Minute).Format("2006-01-02T15:04")
	// Written without maintSave (which purges itself), as if the setting had been saved long ago.
	st := srv.maintLoad()
	st.Enabled, st.StartDate = true, start
	if err := srv.settings.Set(ctx, map[string]any{maintOptions: st}); err != nil {
		t.Fatal(err)
	}
	purged := 0
	srv.onPurgeAll = func(context.Context) { purged++ }
	srv.maintTick(ctx)
	if purged != 1 {
		t.Errorf("maintTick at the scheduled start purged the cache %d times, want 1", purged)
	}
	if r := anonGet(t, base+"/"); !strings.Contains(bodyOf(r), "mtnc-main") {
		t.Error("the open site's cached page is served after the scheduled start")
	}
	srv.maintTick(ctx)
	if purged != 1 {
		t.Error("the scheduled start purged the cache more than once")
	}
}

// Ending maintenance from the settings screen tells the subscribers; requests that end the countdown
// at the same moment mail each subscriber once; an empty announcement is refused before anything is
// queued; an address told before is told again after subscribing again.
func TestMaintenanceSubscriberNotifyPaths(t *testing.T) {
	ts, c, srv := maintenanceSite(t)
	base := ts.URL
	ctx := context.Background()
	maintSaveTab(t, c, base, "modules", url.Values{"subscribe": {"1"}, "notify_on_open": {"1"},
		"notify_subject": {"Open"}, "notify_body": {"We are open"}})
	if err := maintEnsureTable(ctx, srv.store); err != nil {
		t.Fatal(err)
	}
	add := func(emails ...string) {
		for _, e := range emails {
			if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO maintenance_subscribers (email, consent, pending) VALUES ($1, true, false)`, e); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("a@example.test", "b@example.test", "c@example.test")
	openMails := func() int {
		n := 0
		for _, j := range mailJobs(t, srv) {
			if j["Subject"] == "Open" {
				n++
			}
		}
		return n
	}
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled = true })
	// The General tab's checkbox switched off: all three are told.
	maintSaveTab(t, c, base, "general", url.Values{"mode": {"maintenance"}})
	if srv.maintLoad().Enabled {
		t.Fatal("the form did not switch maintenance off")
	}
	if n := openMails(); n != 3 {
		t.Fatalf("mails after switching off on the settings screen: %d, want 3", n)
	}

	// Countdown end reached by many requests at once: one mail per subscriber.
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE maintenance_subscribers SET notified_at = NULL`)
	before := openMails()
	fmtT := time.Now().In(srv.loc()).Add(-time.Minute).Format("2006-01-02T15:04")
	maintEdit(t, srv, func(st *maintSettings) {
		st.Enabled, st.Countdown, st.AutoDisable, st.CountdownEnd = true, true, true, fmtT
	})
	done := make(chan struct{})
	for i := 0; i < 20; i++ {
		go func() { srv.maintClosed(ctx); done <- struct{}{} }()
	}
	for i := 0; i < 20; i++ {
		<-done
	}
	if n := openMails() - before; n != 3 {
		t.Fatalf("mails when the countdown ended under 20 requests: %d, want 3", n)
	}

	// An empty announcement is refused and nobody is marked as told.
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE maintenance_subscribers SET notified_at = NULL`)
	_, body, _ := get(t, c, base+"/wp-admin/admin?page=maintenance&tab=subscribers")
	_, _, loc := post(t, c, base+"/wp-admin/admin?page=maintenance", url.Values{"_wpnonce": {formNonce(t, body)}, "tab": {"subscribers"},
		"action": {"notify"}, "notify_subject": {""}, "notify_body": {"x"}})
	if !strings.Contains(loc, "mtnc-error") {
		t.Errorf("empty subject accepted: %s", loc)
	}
	var told int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM maintenance_subscribers WHERE notified_at IS NOT NULL`).Scan(&told)
	if told != 0 {
		t.Errorf("%d subscribers marked told by a refused announcement", told)
	}

	// Subscribing again after being told: told again at the next opening.
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE maintenance_subscribers SET notified_at = now()`)
	maintEdit(t, srv, func(st *maintSettings) { st.Enabled, st.Countdown, st.AutoDisable = true, false, false })
	b := bodyOf(anonGet(t, base+"/"))
	nonce := regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`).FindStringSubmatch(b)[1]
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := anon.PostForm(base+"/wp-admin/admin-post?action=mtnc_subscribe", url.Values{"_wpnonce": {nonce}, "email": {"a@example.test"}, "_wp_http_referer": {"/"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if n, _ := srv.maintNotifySubscribers(ctx, "Again", "x"); n != 1 {
		t.Errorf("re-subscribed address told %d times, want 1", n)
	}
}
