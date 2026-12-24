package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// The message of a REST error is in the language of the person who reads it; a program that signs in with
// an application password gets the English it knows. The code is the same for everyone.
func TestRESTErrorLanguage(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	base, ctx := ts.URL, context.Background()
	_, body, _ := get(t, c, base+"/wp-admin/profile")
	_, body, _ = post(t, c, base+"/wp-admin/profile", url.Values{"_wpnonce": {formNonce(t, body)}, "do_new_application_password": {"1"}, "new_application_password_name": {"App"}})
	pass := regexp.MustCompile(`id="new-application-password-value" type="text" class="code" readonly="readonly" value="([^"]+)"`).FindStringSubmatch(body)
	if pass == nil {
		t.Fatal("no application password")
	}
	if err := srv.settings.Set(ctx, map[string]any{"WPLANG": "tr_TR"}); err != nil {
		t.Fatal(err)
	}
	srv.lang.Reset()
	const (
		bad     = "/wp-json/wp/v2/posts?per_page=0"
		english = "Invalid parameter(s): per_page"
		turkish = "Geçersiz parametre: per_page"
	)
	check := func(who, message string, obj map[string]any) {
		t.Helper()
		if obj["code"] != "rest_invalid_param" || obj["message"] != message {
			t.Errorf("%s: %v %q, want %q", who, obj["code"], obj["message"], message)
		}
	}
	ask := func(client *http.Client, path, password string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+path, nil)
		if password != "" {
			req.SetBasicAuth("admin", password)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var obj map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}
	_, obj, _ := pllREST(t, c, base, http.MethodGet, bad, nil)
	check("the admin", turkish, obj)
	check("a visitor", turkish, ask(http.DefaultClient, bad, ""))
	check("a program", english, ask(http.DefaultClient, bad, pass[1]))
	check("a program that asks for the user's language", turkish, ask(http.DefaultClient, bad+"&_locale=user", pass[1]))

	// A batch answers its items one by one.
	_, obj, _ = pllREST(t, c, base, http.MethodPost, "/wp-json/batch/v1", map[string]any{"requests": []any{
		map[string]any{"method": "POST", "path": "/wp/v2/categories", "body": map[string]any{}},
	}})
	if raw, _ := json.Marshal(obj); !strings.Contains(string(raw), "Eksik parametre: name") {
		t.Errorf("batch: %s", raw)
	}

	// The user's own language wins over the site's.
	u, err := srv.store.UserByLoginOrEmail(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.forumSetUserMeta(ctx, u.ID, map[string]any{"locale": "en_US"}); err != nil {
		t.Fatal(err)
	}
	_, obj, _ = pllREST(t, c, base, http.MethodGet, bad, nil)
	check("an admin who reads English", english, obj)
	check("a visitor of the same site", turkish, ask(http.DefaultClient, bad, ""))
}
