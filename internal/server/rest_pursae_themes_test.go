package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// TestPursaeNativeThemeInstall covers installing native themes by slug over pursae/v1 (what MCP's
// list_theme_library and install_theme reach): library install, update, demo import, a deleted
// bundled theme put back, the refusals and the scopes.
func TestPursaeNativeThemeInstall(t *testing.T) {
	t.Setenv("PURSAE_THEMES_DIR", t.TempDir())
	lib := libraryCopy(t)
	ts, c, srv := testServerBuilderOff(t)
	srv.themeLibrary = os.DirFS(lib)
	t.Cleanup(func() {
		unregisterTheme("wpgo-fixture")
		unregisterTheme("wpgo-fixture-two")
		unregisterTheme("wpgo-fixture-bad")
	})
	base := ts.URL
	if code, _, _ := post(t, c, base+"/wp-admin/install?step=2", url.Values{
		"weblog_title": {"Native"}, "user_name": {"admin"}, "admin_password": {"correct horse"}, "admin_email": {"admin@example.test"},
	}); code != http.StatusOK {
		t.Fatalf("install: %d", code)
	}
	if code, _, _ := post(t, c, base+"/wp-login", url.Values{"log": {"admin"}, "pwd": {"correct horse"}}); code != http.StatusFound {
		t.Fatalf("login: %d", code)
	}
	_, nonce, _ := get(t, c, base+"/wp-admin/admin-ajax?action=rest-nonce")
	do := func(client *http.Client, auth [2]string, method, path string, payload any) (int, map[string]any, []any) {
		t.Helper()
		var rd io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, base+"/wp-json"+path, rd)
		if auth[0] != "" {
			req.SetBasicAuth(auth[0], auth[1])
		} else {
			req.Header.Set("X-WP-Nonce", nonce)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out any
		_ = json.Unmarshal(raw, &out)
		obj, _ := out.(map[string]any)
		list, _ := out.([]any)
		return resp.StatusCode, obj, list
	}
	_, full, _ := do(c, [2]string{}, "POST", "/wp/v2/users/me/application-passwords", map[string]any{"name": "Claude", "full_access": true})
	_, content, _ := do(c, [2]string{}, "POST", "/wp/v2/users/me/application-passwords", map[string]any{"name": "Cursor", "scopes": []string{"content"}})
	anon := &http.Client{}
	api := func(method, path string, payload any) (int, map[string]any) {
		code, obj, _ := do(anon, [2]string{"admin", full["password"].(string)}, method, path, payload)
		return code, obj
	}
	entry := func(list map[string]any, slug string) map[string]any {
		for _, e := range list["themes"].([]any) {
			if m := e.(map[string]any); m["slug"] == slug {
				return m
			}
		}
		return nil
	}

	// The library: both fixture themes, nothing installed; filters.
	code, list := api("GET", "/pursae/v1/theme-library", nil)
	if code != http.StatusOK || list["library"] != "ok" {
		t.Fatalf("theme-library: %d %v", code, list)
	}
	one, two := entry(list, "wpgo-fixture"), entry(list, "wpgo-fixture-two")
	if one == nil || two == nil || one["has_demo"] != true || two["has_demo"] != false || one["installed"] != false || one["category"] != "blog" {
		t.Fatalf("library entries: %v / %v", one, two)
	}
	if _, l := api("GET", "/pursae/v1/theme-library?category=portfolio", nil); entry(l, "wpgo-fixture") != nil || entry(l, "wpgo-fixture-two") == nil {
		t.Errorf("category filter: %v", l)
	}
	if _, l := api("GET", "/pursae/v1/theme-library?search=serif", nil); entry(l, "wpgo-fixture") == nil || entry(l, "wpgo-fixture-two") != nil {
		t.Errorf("search: %v", l)
	}
	if code, _, _ := do(anon, [2]string{"admin", content["password"].(string)}, "GET", "/pursae/v1/theme-library", nil); code != http.StatusForbidden {
		t.Errorf("content-scoped password reached the theme library: %d", code)
	}

	// Refusals: unknown slug, demo on a theme without one, both slug and package, demo without slug.
	if code, body := api("POST", "/pursae/v1/themes", map[string]any{"slug": "no-such-theme"}); code != http.StatusNotFound {
		t.Errorf("unknown slug: %d %v", code, body)
	}
	if code, body := api("POST", "/pursae/v1/themes", map[string]any{"slug": "wpgo-fixture-two", "demo": true}); code != http.StatusBadRequest || body["code"] != "rest_theme_no_demo" {
		t.Errorf("demo without demo content: %d %v", code, body)
	}
	if themeBySlug("wpgo-fixture-two") != nil {
		t.Fatal("a refused demo install installed the theme")
	}
	if code, _ := api("POST", "/pursae/v1/themes", map[string]any{"slug": "wpgo-fixture-two", "package": "UEsFBg=="}); code != http.StatusBadRequest {
		t.Errorf("slug and package: %d", code)
	}
	if code, _ := api("POST", "/pursae/v1/themes", map[string]any{"package": "UEsFBg==", "demo": true}); code != http.StatusBadRequest {
		t.Errorf("demo with a package: %d", code)
	}

	// Install by slug: the site takes the package from the library; not activated.
	active := srv.activeTheme().Slug
	code, body := api("POST", "/pursae/v1/themes", map[string]any{"slug": "wpgo-fixture-two"})
	if code != http.StatusCreated || body["result"] != "installed" || body["version"] != "1.0.0" || body["package"] != true || body["active"] != false {
		t.Fatalf("install by slug: %d %v", code, body)
	}
	if srv.activeTheme().Slug != active {
		t.Fatal("install without activate switched the theme")
	}
	if code, body := api("POST", "/pursae/v1/themes", map[string]any{"slug": "wpgo-fixture-two"}); code != http.StatusOK || body["result"] != "current" {
		t.Errorf("reinstall of the same version: %d %v", code, body)
	}

	// A newer library version: listed as an update, installed by the same call.
	editFile(t, filepath.Join(lib, "wpgo-fixture-two", "theme.json"), map[string]string{`"version": "1.0.0"`: `"version": "1.2.0"`})
	if _, l := api("GET", "/pursae/v1/theme-library", nil); entry(l, "wpgo-fixture-two")["update_available"] != true || entry(l, "wpgo-fixture-two")["installed_version"] != "1.0.0" {
		t.Errorf("update not listed: %v", entry(l, "wpgo-fixture-two"))
	}
	if code, body := api("POST", "/pursae/v1/themes", map[string]any{"slug": "wpgo-fixture-two", "activate": true}); code != http.StatusOK || body["result"] != "updated" ||
		body["version"] != "1.2.0" || body["active"] != true {
		t.Errorf("update + activate: %d %v", code, body)
	}

	// Demo: installed, activated, content imported.
	code, body = api("POST", "/pursae/v1/themes", map[string]any{"slug": "wpgo-fixture", "demo": true})
	if code != http.StatusCreated || body["result"] != "installed" || body["active"] != true || body["demo_error"] != nil {
		t.Fatalf("install with demo: %d %v", code, body)
	}
	if d, _ := body["demo"].(map[string]any); d == nil || d["pages"].(float64) < 1 {
		t.Errorf("demo counts: %v", body["demo"])
	}

	// A deleted bundled theme: listed, put back by slug.
	var bundled string
	for _, th := range srv.installedThemes() {
		if th.Package == nil && th.Slug != srv.activeTheme().Slug {
			bundled = th.Slug
			break
		}
	}
	if bundled == "" {
		t.Fatal("no inactive bundled theme")
	}
	if code, body := api("DELETE", "/pursae/v1/themes/"+bundled, nil); code != http.StatusOK {
		t.Fatalf("delete %s: %d %v", bundled, code, body)
	}
	if _, l := api("GET", "/pursae/v1/theme-library", nil); entry(l, bundled) == nil || entry(l, bundled)["source"] != "bundled" {
		t.Errorf("deleted bundled theme not listed: %v", entry(l, bundled))
	}
	if code, body := api("POST", "/pursae/v1/themes", map[string]any{"slug": bundled}); code != http.StatusCreated || body["result"] != "restored" {
		t.Errorf("restore %s: %d %v", bundled, code, body)
	}
	if srv.installedTheme(bundled) == nil {
		t.Errorf("%s not back", bundled)
	}
}
