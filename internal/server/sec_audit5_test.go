package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// Regression tests for the authentication / session / identity audit (group 5).

var crossSiteHdr = map[string]string{"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"}

// Login CSRF: the store's /my-account/ login and registration refuse another site's form; the
// logged-out nonce is the same for everyone, so it is no defence on its own.
func TestGooLoginRefusesCrossSitePost(t *testing.T) {
	base, _, srv := gooSite(t)
	if _, err := srv.gooCreateCustomer(context.Background(), "mallory@example.test", "mallory", asStrongPass, nil); err != nil {
		t.Fatal(err)
	}
	try := func(hdr map[string]string) bool {
		v := gooFrontClient()
		_, body, _ := get(t, v, base+"/my-account/")
		postHdr(t, v, base+"/my-account/", url.Values{"username": {"mallory"}, "password": {asStrongPass},
			"woocommerce-login-nonce": {gooHidden(t, body, "woocommerce-login-nonce")}, "login": {"Log in"}}, hdr)
		_, body, _ = get(t, v, base+"/my-account/")
		return strings.Contains(body, "customer-logout")
	}
	if try(crossSiteHdr) {
		t.Error("a cross-site POST to /my-account/ signed the visitor in")
	}
	if !try(map[string]string{"Origin": base, "Sec-Fetch-Site": "same-origin"}) {
		t.Error("a same-site store login failed")
	}
}

// Login CSRF: the forum's login and registration doors refuse another site's form.
func TestForumLoginRegisterRefuseCrossSitePost(t *testing.T) {
	ts, _, srv := forumAuthSetup(t)
	base := ts.URL
	asCreateUser(t, srv, "mallory", "subscriber", asStrongPass)
	anon := forumJarClient()
	_, body, _ := get(t, anon, base+"/forums/login/")
	nonce := forumAuthFormNonce(t, body, "login")
	login := url.Values{"forum_action": {"login"}, "_wpnonce": {nonce}, "log": {"mallory"}, "pwd": {asStrongPass}}
	if code, _, _ := postHdr(t, anon, base+"/forums/login/", login, crossSiteHdr); code != http.StatusForbidden {
		t.Errorf("cross-site forum login: %d", code)
	}
	if u, _ := url.Parse(base); len(anon.Jar.Cookies(u)) > 0 {
		for _, ck := range anon.Jar.Cookies(u) {
			if strings.HasPrefix(ck.Name, "wpgo_logged_in") {
				t.Error("cross-site forum login set a session cookie")
			}
		}
	}
	reg := forumRegisterForm(srv, nonce, "mallory2", "mallory2@example.test", "long enough pw")
	reg.Set("_wpnonce", forumAuthFormNonce(t, func() string { _, b, _ := get(t, anon, base+"/forums/register/"); return b }(), "register"))
	if code, _, _ := postHdr(t, anon, base+"/forums/register/", reg, crossSiteHdr); code != http.StatusForbidden {
		t.Errorf("cross-site forum register: %d", code)
	}
	if code, _, _ := postHdr(t, anon, base+"/forums/login/", login, map[string]string{"Origin": base}); code != http.StatusFound {
		t.Errorf("same-site forum login: %d", code)
	}
}

// Login CSRF: the Pursae Security second step issues a session, so it refuses another site's form.
func TestAdminSecChallengeRefusesCrossSitePost(t *testing.T) {
	base, c, srv := asStart(t)
	srv.cfg.SMTPHost = "smtp.example.test"
	asEnableMFA(t, c, base, "admin@example.test")
	step := func(hdr map[string]string) int {
		v := asNewClient()
		_, page, _ := asLogin(t, v, base, "/wp-login", "admin", "correct horse")
		code, _, _ := postHdr(t, v, base+"/wp-login?action=adminsec_2fa", url.Values{"adminsec_token": {asToken(t, page)}, "provider": {"email"},
			"authcode": {asMailedCode(t, "Your login code")}}, hdr)
		return code
	}
	if code := step(crossSiteHdr); code != http.StatusForbidden {
		t.Errorf("cross-site second step: %d", code)
	}
	if code := step(map[string]string{"Origin": base}); code != http.StatusFound {
		t.Errorf("same-site second step: %d", code)
	}
}

// A delegated user manager (edit_users / delete_users without manage_options) cannot change an
// administrator's e-mail or password, mint application passwords for them, or delete them; it still
// manages users of its own rank.
func TestDelegatedUserManagerCannotManageAdministrator(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installUsersSite(t, c, base)
	ctx := context.Background()
	mgr := asCreateUser(t, srv, "usermgr", "editor", asStrongPass)
	sub := asCreateUser(t, srv, "sub1", "subscriber", asStrongPass)
	if err := srv.store.SetUserCapExceptions(ctx, mgr, map[string]string{"edit_users": "allow", "list_users": "allow", "delete_users": "allow"}); err != nil {
		t.Fatal(err)
	}
	m := asNewClient()
	if code, _, _ := asLogin(t, m, base, "/wp-login", "usermgr", asStrongPass); code != http.StatusFound {
		t.Fatal("usermgr login")
	}
	// The administrator's profile does not open for a delegated manager, so it holds no nonce to
	// send; the rank check answers before the nonce check, and a nonce-less post still gets 403.
	if code, _, _ := get(t, m, base+"/wp-admin/user-edit?user_id=1"); code != http.StatusForbidden {
		t.Errorf("administrator's profile opened for a delegated manager: %d", code)
	}
	edit := func(id int64, form url.Values) int {
		if code, page, _ := get(t, m, base+"/wp-admin/user-edit?user_id="+itoa64(id)); code == http.StatusOK {
			form.Set("_wpnonce", formNonce(t, page))
		}
		code, _, _ := post(t, m, base+"/wp-admin/user-edit?user_id="+itoa64(id), form)
		return code
	}
	if code := edit(1, url.Values{"nickname": {"admin"}, "email": {"attacker@example.test"}}); code != http.StatusForbidden {
		t.Errorf("e-mail change of an administrator: %d", code)
	}
	if code := edit(1, url.Values{"nickname": {"admin"}, "email": {"admin@example.test"}, "pass1": {"Other-Strong-Pass-55!"}, "pass2": {"Other-Strong-Pass-55!"}}); code != http.StatusForbidden {
		t.Errorf("password change of an administrator: %d", code)
	}
	if code := edit(1, url.Values{"do_new_application_password": {"1"}, "new_application_password_name": {"x"}}); code != http.StatusForbidden {
		t.Errorf("application password for an administrator: %d", code)
	}
	if a, _ := srv.store.UserByID(ctx, 1); a.Email != "admin@example.test" {
		t.Errorf("administrator e-mail changed to %q", a.Email)
	}
	if n := asCount(t, `SELECT count(*) FROM app_passwords WHERE user_id = 1`); n != 0 {
		t.Errorf("%d application passwords minted for the administrator", n)
	}
	actor, _ := srv.store.UserByID(ctx, mgr)
	admin, _ := srv.store.UserByID(ctx, 1)
	subscriber, _ := srv.store.UserByID(ctx, sub)
	if srv.actorMayManageUser(ctx, actor, admin) {
		t.Error("actorMayManageUser: a delegated manager may manage an administrator (deletion)")
	}
	if !srv.actorMayManageUser(ctx, actor, subscriber) || !srv.actorMayManageUser(ctx, admin, actor) {
		t.Error("actorMayManageUser refuses a legitimate action")
	}
	if code := edit(sub, url.Values{"nickname": {"sub1"}, "email": {"sub1.new@example.test"}}); code != http.StatusFound {
		t.Errorf("edit of a subscriber: %d", code)
	}
}

// Enrolling an authenticator app, or adding e-mailed codes to a passkey-only account, needs the current
// password: a session alone must not add a durable factor.
func TestAdminSecFactorAddNeedsPassword(t *testing.T) {
	lbase, c, srv := pkStart(t)
	srv.cfg.SMTPHost = "smtp.example.test"
	key := newFakeAuthenticator(t, lbase)
	if page := pkRegister(t, c, lbase, key, "Key", "correct horse"); !strings.Contains(page, "added") {
		t.Fatalf("register: %.400s", page)
	}
	if _, body, _ := asAccount(t, c, lbase, url.Values{"adminsec_do": {"mfa_send"}, "email": {"attacker@example.test"}}); !strings.Contains(body, "current password is incorrect") {
		t.Error("e-mailed codes added to a passkey account without the password")
	}
	asEnableMFA(t, c, lbase, "admin@example.test")
	if _, body, _ := asAccount(t, c, lbase, url.Values{"adminsec_do": {"totp_start"}}); !strings.Contains(body, "current password is incorrect") || asKeyRe.MatchString(body) {
		t.Error("totp_start without the password issued a key")
	}
	if _, body, _ := asAccount(t, c, lbase, url.Values{"adminsec_do": {"totp_start"}, "adminsec_password": {"correct horse"}}); !asKeyRe.MatchString(body) {
		t.Error("totp_start with the password failed")
	}
}

// A remembered device does not replace the passkey a role requires.
func TestAdminSecRememberedDeviceDoesNotSkipRequiredPasskey(t *testing.T) {
	lbase, c, srv := pkStart(t)
	srv.cfg.SMTPHost = "smtp.example.test"
	asConfigure(t, srv, func(st *asSettings) { st.IPMaxFailures, st.UserMaxFailures = 100, 100 })
	key := newFakeAuthenticator(t, lbase)
	pkRegister(t, c, lbase, key, "Key", "correct horse")
	asEnableMFA(t, c, lbase, "admin@example.test")

	dev := asNewClient()
	_, page, _ := asLogin(t, dev, lbase, "/wp-login", "admin", "correct horse")
	_, page, _ = post(t, dev, lbase+"/wp-login?action=adminsec_2fa", url.Values{"adminsec_token": {asToken(t, page)}, "provider": {"email"}, "adminsec_do": {"switch"}})
	if code, _, _ := post(t, dev, lbase+"/wp-login?action=adminsec_2fa", url.Values{"adminsec_token": {asToken(t, page)}, "provider": {"email"},
		"authcode": {asMailedCode(t, "Your login code")}, "adminsec_remember": {"1"}}); code != http.StatusFound {
		t.Fatalf("remember the device: %d", code)
	}
	if code, _, _ := asLogin(t, dev, lbase, "/wp-login", "admin", "correct horse"); code != http.StatusFound {
		t.Fatalf("control: the remembered device skips the step: %d", code)
	}
	asConfigure(t, srv, func(st *asSettings) { st.RequireRoles = map[string]string{"administrator": "passkey"} })
	if code, page, _ := asLogin(t, dev, lbase, "/wp-login", "admin", "correct horse"); code == http.StatusFound || !strings.Contains(page, `id="adminsec-passkey-step"`) {
		t.Errorf("a remembered device replaced the required passkey: %d", code)
	}
}

// The Stripe return with a session_id accepts only a session (and PaymentIntent) carrying this
// order's key: another store on the same Stripe account has the same order ids.
func TestGooStripeReturnSessionNeedsOrderKey(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	fake := newGooFakeStripe(t)
	gooStripeEnable(t, srv)
	p := gooMakeSimple(t, srv, "Stripe Mug", 20, func(p *gooProduct) { p.Virtual = true })
	gc := gooTestCtx()
	if _, err := srv.gooCartFor(gc).Add(ctx, p.ID, 1, 0, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	form := map[string][]string{}
	for k, v := range gxCheckoutForm {
		form[k] = v
	}
	form["payment_method"] = []string{gooStripeID}
	_, o, errs := srv.gooProcessCheckout(gc, form)
	if len(errs) > 0 || o == nil {
		t.Fatalf("checkout: %v", errs)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	own := gxaStr(o.Meta, "_stripe_session_id")
	ownPI := gxaStr(fake.sessions[own], "payment_intent")
	amt := fake.intents[ownPI]["amount"]
	foreignMD := map[string]any{"order_id": itoa64(o.ID), "order_key": "wc_order_OtherSiteKey1"}
	fake.mu.Lock()
	fake.intents["pi_foreign"] = map[string]any{"id": "pi_foreign", "object": "payment_intent", "status": "succeeded", "amount": amt, "amount_received": amt,
		"currency": fake.intents[ownPI]["currency"], "metadata": foreignMD}
	fake.sessions["cs_test_foreign"] = map[string]any{"id": "cs_test_foreign", "object": "checkout.session", "mode": "payment", "status": "complete",
		"client_reference_id": itoa64(o.ID), "metadata": foreignMD, "payment_intent": "pi_foreign"}
	fake.mu.Unlock()
	ret := func(sid string) string {
		return base + "/wc-api/goo_stripe/?order_id=" + itoa64(o.ID) + "&key=" + url.QueryEscape(o.OrderKey) + "&session_id=" + sid
	}
	get(t, gooGuestClient(), ret("cs_test_foreign"))
	if got, _ := srv.gooGetOrder(ctx, o.ID); got.IsPaid() {
		t.Fatalf("another store's Checkout Session paid the order (txn %s)", got.TransactionID)
	}
	fake.succeed(ownPI, false)
	if _, _, loc := get(t, gooGuestClient(), ret(own)); !strings.Contains(loc, "order-received") {
		t.Errorf("the order's own paid session did not complete it: %s", loc)
	}
}

// Logins and e-mail addresses are one namespace: a new e-mail may not be somebody's e-mail-shaped
// username (and a new username not somebody's e-mail); an account may still take its own login.
func TestLoginOrEmailTakenCrossNamespace(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	vic, err := srv.store.CreateUser(ctx, store.NewUser{Login: "vic@corp.test", Email: "vic.real@example.test", PasswordHash: "x", Role: "subscriber"})
	if err != nil {
		t.Fatal(err)
	}
	if _, et, _ := srv.store.LoginOrEmailTaken(ctx, "shadow1", "vic@corp.test"); !et {
		t.Error("a new e-mail equal to an existing username is not taken (registration)")
	}
	if lt, _, _ := srv.store.LoginOrEmailTaken(ctx, "vic.real@example.test", "new@example.test"); !lt {
		t.Error("a new username equal to an existing e-mail is not taken")
	}
	if _, et, _ := srv.store.LoginOrEmailTakenExcept(ctx, "", "vic@corp.test", 1); !et {
		t.Error("another account's self-update may take an e-mail-shaped username (REST users/me)")
	}
	if _, et, _ := srv.store.LoginOrEmailTakenExcept(ctx, "", "vic@corp.test", vic); et {
		t.Error("an account may not take its own username as its e-mail")
	}
	if lt, et, _ := srv.store.LoginOrEmailTaken(ctx, "fresh", "fresh@example.test"); lt || et {
		t.Error("free identifiers reported taken")
	}
}

// The forum confirmation key proves only the address it was mailed to: once the account's e-mail
// changed, the old link confirms nothing.
func TestForumVerifyKeyBoundToMailedAddress(t *testing.T) {
	ts, _, srv := forumAuthSetup(t)
	base := ts.URL
	ctx := context.Background()
	anon := forumJarClient()
	_, body, _ := get(t, anon, base+"/forums/register/")
	if code, _, _ := post(t, anon, base+"/forums/register/", forumRegisterForm(srv, forumAuthFormNonce(t, body, "register"), "eve", "eve@example.test", "long enough pw")); code != http.StatusOK {
		t.Fatalf("sign-up: %d", code)
	}
	_, _, mail := forumLastMail(t, srv, "forum_verify")
	m := regexp.MustCompile(`/forums/verify/\?u=(\d+)&k=([A-Za-z0-9_-]+)`).FindStringSubmatch(mail)
	if m == nil {
		t.Fatal("no link")
	}
	// The address changes (change_email's first write) before the key rotates.
	uid, _ := strconv.ParseInt(m[1], 10, 64)
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET email = 'victim@example.test' WHERE id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := get(t, anon, base+"/forums/verify/?u="+m[1]+"&k="+m[2]); code != http.StatusUnprocessableEntity {
		t.Errorf("old key after an e-mail change: %d", code)
	}
	u, _ := srv.store.UserByID(ctx, uid)
	if v := forumMetaStr(u.Meta, forumUMetaEmailVerified); v != "" || !forumMetaBool(u.Meta, forumUMetaUnverified) {
		t.Errorf("unowned address marked proven: %q", v)
	}
	// Back on the mailed address the link works.
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE users SET email = 'eve@example.test' WHERE id = $1`, uid)
	if code, _, _ := get(t, anon, base+"/forums/verify/?u="+m[1]+"&k="+m[2]); code != http.StatusFound {
		t.Errorf("valid key: %d", code)
	}
}

// A guest session cookie the site never issued is not adopted, and a guest session is re-keyed when it
// places an order, so a key planted in the browser stops naming the checkout data.
func TestGooGuestSessionNotFixated(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	newGooFakeStripe(t)
	gooStripeEnable(t, srv)
	withCookie := func(key string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Request.AddCookie(&http.Cookie{Name: gooSessionCookie, Value: key})
		return c
	}
	planted := "deadbeefcafebabe0011223344556677"
	if k := srv.gooSessionFor(withCookie(planted)).Key; k == planted {
		t.Fatal("an unknown guest key was adopted")
	}
	// An issued key (a real session row) is kept until checkout, then replaced.
	p := gooMakeSimple(t, srv, "Guest Lamp", 10, func(p *gooProduct) { p.Virtual = true })
	gc := withCookie(planted)
	if _, err := srv.gooCartFor(gc).Add(ctx, p.ID, 1, 0, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	srv.gooSaveSession(gc)
	issued := srv.gooSessionFor(gc).Key
	gc = withCookie(issued)
	if k := srv.gooSessionFor(gc).Key; k != issued {
		t.Fatalf("an issued key was not kept: %s", k)
	}
	form := map[string][]string{}
	for k, v := range gxCheckoutForm {
		form[k] = v
	}
	form["payment_method"] = []string{gooStripeID}
	if _, o, errs := srv.gooProcessCheckout(gc, form); len(errs) > 0 || o == nil {
		t.Fatalf("checkout: %v", errs)
	}
	srv.gooSaveSession(gc)
	if k := srv.gooSessionFor(gc).Key; k == issued {
		t.Error("the guest session was not re-keyed at order placement")
	}
	var n int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_sessions WHERE session_key = $1`, issued).Scan(&n)
	if n != 0 {
		t.Error("the old guest key still names the session")
	}
}
