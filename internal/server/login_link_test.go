package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"wpgo/internal/auth"
	"wpgo/internal/config"
)

// A one-time link signs in once, only within its time and only with the exact token; a bad link is the
// normal login page; --redirect takes a local path only.
func TestLoginLink(t *testing.T) {
	ts, _, srv := newTestServerSetup(t, false, "")
	cliTestInstalled(t, srv)
	cfg := srv.cfg
	cfg.DatabaseURL = config.Env("TEST_DB")
	ctx := context.Background()
	run := func(want int, args ...string) string {
		t.Helper()
		var out, errb bytes.Buffer
		if code := CLI(ctx, cfg, "pursae", args, strings.NewReader(""), &out, &errb); code != want {
			t.Fatalf("%v: exit %d, want %d\nstdout: %s\nstderr: %s", args, code, want, out.String(), errb.String())
		}
		return strings.TrimSpace(out.String())
	}
	run(0, "user", "create", "boss", "boss@example.com", "--role=administrator", "--user_pass=Very-long-pass-123", "--porcelain")
	client := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	signedIn := func(c *http.Client) bool {
		u, _ := url.Parse(ts.URL)
		for _, ck := range c.Jar.Cookies(u) {
			if ck.Name == auth.CookieName && ck.Value != "" {
				return true
			}
		}
		return false
	}

	link := run(0, "user", "login-link", "boss", "--porcelain")
	if !strings.HasPrefix(link, srv.cfg.SiteURL+"/wp-login?action=onetime&token=") {
		t.Fatalf("link %q", link)
	}
	c := client()
	if code, _, loc := get(t, c, link); code != http.StatusFound || loc != "/wp-admin/" || !signedIn(c) {
		t.Fatalf("first use: %d -> %q, signed in %v", code, loc, signedIn(c))
	}
	if code, _, _ := get(t, c, ts.URL+"/wp-admin/"); code != http.StatusOK {
		t.Errorf("the admin after a link sign-in: %d", code)
	}
	again := client()
	if code, body, _ := get(t, again, link); code != http.StatusOK || signedIn(again) || !strings.Contains(body, `name="pwd"`) {
		t.Errorf("second use: %d, signed in %v", code, signedIn(again))
	}
	tok := strings.SplitN(link, "token=", 2)[1]
	for _, bad := range []string{tok[:len(tok)-1] + "x", "short", ""} {
		if code, _, _ := get(t, client(), ts.URL+"/wp-login?action=onetime&token="+url.QueryEscape(bad)); code != http.StatusOK {
			t.Errorf("bad token %q: %d", bad, code)
		}
	}

	// expired
	link = run(0, "user", "login-link", "boss", "--porcelain")
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE transients SET expires_at = now() - interval '1 minute' WHERE key LIKE 'login_link_%'`); err != nil {
		t.Fatal(err)
	}
	if c := client(); func() bool { get(t, c, link); return signedIn(c) }() {
		t.Error("an expired link signed in")
	}

	// redirect
	link = run(0, "user", "login-link", "boss", "--redirect=/wp-admin/edit?post_type=page", "--porcelain")
	if code, _, loc := get(t, client(), link); code != http.StatusFound || loc != "/wp-admin/edit?post_type=page" {
		t.Errorf("redirect: %d -> %q", code, loc)
	}
	run(2, "user", "login-link", "boss", "--redirect=//evil.example")
	run(1, "user", "login-link", "nobody")

	// PURSAE_LOGIN_LINKS=off: no new link, and one made before does not sign in
	link = run(0, "user", "login-link", "boss", "--porcelain")
	off := cfg
	off.LoginLinksOff = true
	var out, errb bytes.Buffer
	if code := CLI(ctx, off, "pursae", []string{"user", "login-link", "boss"}, strings.NewReader(""), &out, &errb); code == 0 || !strings.Contains(errb.String(), "PURSAE_LOGIN_LINKS=off") {
		t.Errorf("login-link while off: %d %q", code, errb.String())
	}
	srv.cfg.LoginLinksOff = true
	if c := client(); func() bool { get(t, c, link); return signedIn(c) }() {
		t.Error("a link signed in while links are off")
	}
	srv.cfg.LoginLinksOff = false

	// Pursae Security on with a hidden login address: the link goes to the hidden address and signs in
	// (audited); /wp-login stays closed, also to a link.
	st := asDefaults()
	st.HideLogin, st.LoginSlug = true, "door"
	if err := srv.settings.Set(ctx, map[string]any{asSetting: true, asOption: st}); err != nil {
		t.Fatal(err)
	}
	link = run(0, "user", "login-link", "boss", "--porcelain")
	if !strings.HasPrefix(link, srv.cfg.SiteURL+"/door?action=onetime&token=") {
		t.Errorf("link with a hidden login: %q", link)
	}
	c = client()
	resp, err := c.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !signedIn(c) {
		t.Errorf("link with Pursae Security: %d -> %q", resp.StatusCode, loc)
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("Referrer-Policy %q, want no-referrer", resp.Header.Get("Referrer-Policy"))
	}
	resp.Body.Close()
	var n int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM adminsec_log WHERE event = 'login_success' AND message LIKE '%one-time%'`).Scan(&n)
	if n != 1 {
		t.Errorf("%d audit rows for the link sign-in", n)
	}
	if code, body, _ := get(t, client(), ts.URL+"/wp-login?action=onetime&token="+tok); code == http.StatusOK && strings.Contains(body, `name="pwd"`) {
		t.Error("a used link showed the hidden login form")
	}

	// An enabled second factor is asked: the link does not start a session, and the answer still
	// withholds the token from the next request's Referer.
	var bossID int64
	if err := srv.store.Pool.QueryRow(ctx, `SELECT id FROM users WHERE login = 'boss'`).Scan(&bossID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO adminsec_factors (user_id, email_enabled, email_address) VALUES ($1, true, 'boss@example.com')`, bossID); err != nil {
		t.Fatal(err)
	}
	link = run(0, "user", "login-link", "boss", "--porcelain")
	c = client()
	resp, err = c.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || signedIn(c) || !strings.Contains(string(body), `name="adminsec_token"`) {
		t.Fatalf("link with 2FA: %d, signed in %v, body %.200q", resp.StatusCode, signedIn(c), body)
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("2FA Referrer-Policy %q, want no-referrer", resp.Header.Get("Referrer-Policy"))
	}
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM adminsec_log WHERE event = 'login_success' AND message LIKE '%one-time%'`).Scan(&n)
	if n != 1 {
		t.Errorf("%d audit rows after a link that still needs a second factor", n)
	}
	// The help says so (it used to say no second factor is asked).
	if help := run(0, "help", "user", "login-link"); !strings.Contains(help, "asked for it") || strings.Contains(help, "no second factor") {
		t.Errorf("login-link help: %s", help)
	}

	// Factors that cannot be read do not count as none: the link does not sign in.
	link = run(0, "user", "login-link", "boss", "--porcelain")
	if _, err := srv.store.Pool.Exec(ctx, `ALTER TABLE adminsec_factors RENAME TO adminsec_factors_away`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = srv.store.Pool.Exec(ctx, `ALTER TABLE adminsec_factors_away RENAME TO adminsec_factors`)
	}()
	c = client()
	if resp, err = c.Get(link); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if signedIn(c) {
		t.Error("the link signed in while the second factors could not be read")
	}
}
