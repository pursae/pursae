package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A login whose second factors cannot be read stops with an error and creates no session; once they can
// be read again the same account gets its second step.
func TestLoginStopsWhenFactorsCannotBeRead(t *testing.T) {
	base, c, srv := asStart(t)
	srv.cfg.SMTPHost = "smtp.example.test"
	asEnableMFA(t, c, base, "admin@example.test")
	asEnableTOTP(t, c, base)
	ctx := context.Background()
	site, _ := url.Parse(base)
	login := func() (code int, body string, session bool) {
		a := asNewClient()
		code, body, _ = asLogin(t, a, base, "/wp-login", "admin", "correct horse")
		for _, k := range a.Jar.Cookies(site) {
			session = session || (k.Name == "wpgo_logged_in" && k.Value != "")
		}
		return code, body, session
	}
	for _, table := range []string{"adminsec_factors", "adminsec_passkeys"} {
		if _, err := srv.store.Pool.Exec(ctx, `ALTER TABLE `+table+` RENAME TO `+table+`_away`); err != nil {
			t.Fatal(err)
		}
		if code, _, session := login(); code != http.StatusServiceUnavailable || session {
			t.Errorf("%s unreadable: status %d, session %v", table, code, session)
		}
		// The Security screen does not offer forms that would be saved over the unread factors.
		if code, _, _ := get(t, c, base+"/wp-admin/admin?page=adminsecgo-account"); code != http.StatusServiceUnavailable {
			t.Errorf("%s unreadable: Security screen %d", table, code)
		}
		if _, err := srv.store.Pool.Exec(ctx, `ALTER TABLE `+table+`_away RENAME TO `+table); err != nil {
			t.Fatal(err)
		}
	}
	if code, body, session := login(); code != http.StatusOK || !strings.Contains(body, "adminsec_token") || session {
		t.Errorf("control: status %d, session %v", code, session)
	}
}
