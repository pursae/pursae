package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// fwAsk sends a GET with the headers a browser adds.
func fwAsk(t *testing.T, c *http.Client, u string, head map[string]string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	for k, v := range head {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode, bodyOf(resp), resp.Header.Get("Content-Type")
}

// A blocked request gets a page a person understands, in the site's language; programs get plain text.
func TestFirewallPage(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	browser := map[string]string{"Accept": "text/html,application/xhtml+xml,*/*;q=0.8"}
	anon := &http.Client{}
	q := "/?s=" + url.QueryEscape("union select kursu")
	code, body, ct := fwAsk(t, anon, base+q, browser)
	if code != http.StatusForbidden || !strings.HasPrefix(ct, "text/html") || !strings.Contains(body, "Your search contains text that looks like program code") || !strings.Contains(body, `href="`) {
		t.Errorf("blocked search: %d %s %s", code, ct, body)
	}
	if strings.Contains(body, "union select") {
		t.Error("the page repeats what was sent")
	}
	code, body, _ = fwAsk(t, anon, base+"/?id="+url.QueryEscape("1 union select 2"), browser)
	if code != http.StatusForbidden || !strings.Contains(body, "looks like an attack on the site") {
		t.Errorf("blocked address: %d %s", code, body)
	}
	code, body, ct = fwAsk(t, anon, base+q, map[string]string{"Accept": "application/json"})
	if code != http.StatusForbidden || !strings.HasPrefix(ct, "text/plain") || strings.Contains(body, "<") {
		t.Errorf("a program: %d %s %s", code, ct, body)
	}
	gooTRSetup(t, srv)
	if _, body, _ = fwAsk(t, anon, base+q, browser); !strings.Contains(body, `<html lang="tr-TR"`) || strings.Contains(body, "Your search contains") {
		t.Errorf("Turkish site: %s", body)
	}
}

// Only an administrator's own search box in the admin may look for such words; everything else stays blocked.
func TestFirewallAdminSearch(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	own := map[string]string{"Sec-Fetch-Site": "same-origin"}
	words := url.QueryEscape("union select")
	list := base + "/wp-admin/edit?post_type=post&s="
	if code, body, _ := fwAsk(t, c, list+words, own); code != http.StatusOK || !strings.Contains(body, "union select") {
		t.Errorf("the administrator's search: %d", code)
	}
	editor := hgSecondUser(t, srv, base, "editor2", "editor")
	for name, ask := range map[string]struct {
		c    *http.Client
		url  string
		head map[string]string
	}{
		"a link on another site":     {c, list + words, map[string]string{"Sec-Fetch-Site": "cross-site"}},
		"a sibling host":             {c, list + words, map[string]string{"Sec-Fetch-Site": "same-site"}},
		"no word about the origin":   {c, list + words, nil},
		"another parameter":          {c, base + "/wp-admin/edit?post_type=post&s=x&m=" + words, own},
		"search and another":         {c, list + words + "&m=" + words, own},
		"two searches":               {c, list + words + "&s=" + words, own},
		"a script tag":               {c, list + url.QueryEscape("<script>alert(1)</script>"), own},
		"a script tag encoded twice": {c, list + url.QueryEscape(url.QueryEscape("<script>alert(1)</script>")), own},
		"an event handler":           {c, list + url.QueryEscape(`x" onmouseover=alert(1) union select`), own},
		"the public search":          {c, base + "/?s=" + words, own},
		"an editor":                  {editor, list + words, own},
		"a visitor":                  {&http.Client{}, list + words, own},
	} {
		if code, _, _ := fwAsk(t, ask.c, ask.url, ask.head); code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, code)
		}
	}
}

// An admin address without a screen says so, inside the admin.
func TestUnknownAdminScreen(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	code, body, _ := get(t, c, base+"/wp-admin/asdf")
	if code != http.StatusNotFound || !strings.Contains(body, "There is no admin page at this address.") || !strings.Contains(body, `id="adminmenu"`) || strings.Contains(body, "milestone") {
		t.Errorf("/wp-admin/asdf: %d", code)
	}
	if code, _, _ := get(t, c, base+"/wp-admin/plugins"); code != http.StatusOK {
		t.Errorf("an existing screen: %d", code)
	}
}
