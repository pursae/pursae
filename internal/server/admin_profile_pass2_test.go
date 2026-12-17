package server

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

// TestProfilePasswordMustBeTypedTwice: edit_user() refuses a password unless pass1 and pass2 are
// identical, so a value in only one of the two fields (a form posted without the script that
// copies pass1 into pass2) must not change the password.
func TestProfilePasswordMustBeTypedTwice(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	base := ts.URL
	hash := func() string { u, _ := srv.store.UserByID(context.Background(), 1); return u.PasswordHash }
	before := hash()
	_, page, _ := get(t, c, base+"/wp-admin/profile")
	nonce := formNonce(t, page)
	send := func(p1, p2 string) string {
		_, body, _ := post(t, c, base+"/wp-admin/profile", url.Values{"_wpnonce": {nonce}, "nickname": {"admin"}, "email": {"admin@example.test"}, "pass1": {p1}, "pass2": {p2}})
		return body
	}
	for _, tc := range []struct{ name, p1, p2 string }{
		{"mismatch", "Control-Pass-81!x", "Other-Pass-82!y"},
		{"pass2 empty", "Typo-Pass-83!z", ""},
		{"pass1 empty", "", "Typo-Pass-83!z"},
	} {
		body := send(tc.p1, tc.p2)
		if hash() != before {
			t.Errorf("%s: the password changed", tc.name)
		}
		if !strings.Contains(body, "Passwords do not match") {
			t.Errorf("%s: no mismatch error shown", tc.name)
		}
	}
	send("Good-Pass-84!w", "Good-Pass-84!w")
	if hash() == before {
		t.Error("two identical passwords did not change the password")
	}
}
