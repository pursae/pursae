package server

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"wpgo/internal/cspnonce"
)

const cspAdTag = `<script async src="https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?client=ca-pub-0000000000000000" crossorigin="anonymous"></script>`

// The literal <script> tags of a package's template files get the nonce placeholder; what the
// templates print at run time (post content, any data) does not, and a tag that already has a nonce
// is left alone.
func TestCSPNonceTemplateScripts(t *testing.T) {
	ph := cspnonce.Placeholder
	files := fstest.MapFS{
		"t/index.html": {Data: []byte(`<!doctype html><html><head>` + cspAdTag + `
<SCRIPT>window.dataLayer=window.dataLayer||[];</SCRIPT>
<script nonce="{{.CSPNonce}}">window.a=1</script>
<script {{cspNonce}}>window.b=1</script>
<script src="{{.Src}}" defer></script>
{{if .Flag}}<script data-x="a>b">window.c=1</script>{{end}}
<script>var s = "<script src=x>";</script>
<!-- <script>commented()</script> -->
<script type="application/ld+json">{"@type":"WebSite"}</script>
<scripts-not-a-script></scripts-not-a-script>
</head><body><ins class="adsbygoogle" data-ad-client="ca-pub-0000000000000000"></ins><script>(adsbygoogle = window.adsbygoogle || []).push({});</script>
{{.Content}}{{template "part" .}}</body></html>`)},
		"t/part.html": {Data: []byte(`<footer><script>window.part=1</script>{{.Content}}</footer>`)},
	}
	set, err := parsePackageTemplates(files, "t", template.FuncMap{
		"cspNonce": func() template.HTMLAttr { return template.HTMLAttr(strings.TrimSpace(cspNonceAttr())) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	data := struct {
		CSPNonce, Src string
		Flag          bool
		Content       template.HTML
	}{ph, "/x.js", true, `<p>post</p><script>window.injected=1</script>`}
	if err := set.ExecuteTemplate(&sb, "index", data); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	nonce := `nonce="` + ph + `"`
	for _, want := range []string{
		`<script ` + nonce + ` async src="https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js`,
		`<SCRIPT ` + nonce + `>window.dataLayer`,
		`<script ` + nonce + `>window.a=1`,
		`<script ` + nonce + `>window.b=1`,
		`<script ` + nonce + ` src="/x.js" defer>`,
		`<script ` + nonce + ` data-x="a>b">window.c=1`,
		`<script ` + nonce + `>var s = "`,
		`<script ` + nonce + ` type="application/ld+json">`,
		`<script ` + nonce + `>(adsbygoogle = window.adsbygoogle || []).push({});`,
		`<footer><script ` + nonce + `>window.part=1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Count(out, nonce) != 10 {
		t.Errorf("want 10 nonces (one per template script, none doubled), got %d:\n%s", strings.Count(out, nonce), out)
	}
	// Run-time content keeps its scripts as they are: no nonce for <script>window.injected.
	if strings.Count(out, "<script>window.injected=1</script>") != 2 {
		t.Errorf("printed content was changed:\n%s", out)
	}
	if strings.Contains(out, "<scripts-not-a-script nonce") || strings.Contains(out, "commented()") {
		t.Errorf("a non-script tag or an HTML comment was touched:\n%s", out)
	}
}

// cspAdsTheme installs a package theme ("cspads") whose header template carries an AdSense loader, an
// inline script and an ad unit, and activates it. PURSAE_THEMES_DIR must be set before the server
// starts.
func cspAdsTheme(t *testing.T, s *secSite) {
	t.Helper()
	files := map[string][]byte{}
	err := fs.WalkDir(os.DirFS(starterDir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(filepath.Join(starterDir, p))
		files[p] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	files["theme.json"] = []byte(strings.Replace(string(files["theme.json"]), `"slug": "starter"`, `"slug": "cspads"`, 1))
	head := string(files["templates/header.html"])
	if !strings.Contains(head, "{{.Head}}</head>") {
		t.Fatal("starter header.html changed: no {{.Head}}</head>")
	}
	files["templates/header.html"] = []byte(strings.Replace(head, "{{.Head}}</head>",
		cspAdTag+"\n<script>window.themeInline=1</script>\n{{.Head}}</head>", 1))
	c := s.admin.c
	_, body, _ := get(t, c, s.base+"/wp-admin/theme-install?browse=upload")
	code, body, loc := postZip(t, c, s.base+"/wp-admin/theme-install", formNonce(t, body), "themezip", "cspads.zip", zipFiles(t, files))
	if code != http.StatusFound || !strings.Contains(loc, "installed=cspads") {
		t.Fatalf("install: %d %q %s", code, loc, body)
	}
	t.Cleanup(func() { unregisterTheme("cspads") })
	if err := s.srv.switchTheme(context.Background(), "cspads"); err != nil {
		t.Fatal(err)
	}
}

var cspEnforcedNonce = regexp.MustCompile(`script-src 'nonce-([A-Za-z0-9_-]+)'`)

// The headers of every mode, the ad and analytics allowance, a theme's AdSense tag, a script an
// author without unfiltered_html put in a post, and a page-cache hit.
func TestCSPAdsAnalyticsPolicy(t *testing.T) {
	t.Setenv("PURSAE_THEMES_DIR", t.TempDir())
	s := secStart(t)
	ctx := context.Background()
	front := func(path string) (*http.Response, string) {
		t.Helper()
		resp := anonGet(t, s.base+path)
		return resp, bodyOf(resp)
	}

	// a) Default settings (report mode): the headers are exactly what they were before the option.
	const oldPolicy = "default-src 'self'; img-src 'self' data: https:; media-src 'self' https:; style-src 'self' 'unsafe-inline'; " +
		"font-src 'self' data:; script-src 'self' 'unsafe-inline'; frame-src 'self' https:; object-src 'none'; base-uri 'self'; " +
		"frame-ancestors 'self'; form-action 'self'"
	oldReportOnly := regexp.MustCompile(`^script-src 'nonce-[A-Za-z0-9_-]{22}' 'strict-dynamic' 'self'; object-src 'none'; base-uri 'self'; report-uri /wpgo-csp-report$`)
	checkOld := func(what string) {
		t.Helper()
		resp, _ := front("/")
		if p := resp.Header.Get("Content-Security-Policy"); p != oldPolicy {
			t.Fatalf("%s: policy changed:\n got %q\nwant %q", what, p, oldPolicy)
		}
		if ro := resp.Header.Get("Content-Security-Policy-Report-Only"); !oldReportOnly.MatchString(ro) {
			t.Fatalf("%s: report-only policy changed: %q", what, ro)
		}
	}
	checkOld("defaults")
	// The stored allowance does nothing outside Enforce.
	if err := s.srv.settings.Set(ctx, map[string]any{cspAdsOption: true}); err != nil {
		t.Fatal(err)
	}
	checkOld("ads stored on, report mode")
	if err := s.srv.settings.Set(ctx, map[string]any{"csp_mode": cspModeOff}); err != nil {
		t.Fatal(err)
	}
	if resp, _ := front("/"); resp.Header.Get("Content-Security-Policy") != oldPolicy || resp.Header.Get("Content-Security-Policy-Report-Only") != "" {
		t.Fatalf("off mode: %q / %q", resp.Header.Get("Content-Security-Policy"), resp.Header.Get("Content-Security-Policy-Report-Only"))
	}

	// An author (no unfiltered_html) saves a post with a script: the save filters it out, and nothing
	// of it reaches the page with a nonce.
	_, author := s.user("csp_author", "author")
	code, out, _, _ := author.do("POST", "/wp/v2/posts", map[string]any{"title": "Author post", "status": "publish",
		"content": `<p>hello</p><script>window.authorScript=1</script><ins class="adsbygoogle" data-ad-slot="1"></ins>`})
	if code != http.StatusCreated {
		t.Fatalf("author post: %d %v", code, out)
	}
	authorLink, _ := out["link"].(string)
	// An administrator's ad unit: <ins> passes KSES untouched and its inline push() gets the nonce.
	code, out, _, _ = s.admin.do("POST", "/wp/v2/posts", map[string]any{"title": "Admin ad", "status": "publish",
		"content": `<ins class="adsbygoogle" style="display:block" data-ad-client="ca-pub-0000000000000000" data-ad-slot="1234567890" data-ad-format="auto" data-full-width-responsive="true"></ins><script>(adsbygoogle = window.adsbygoogle || []).push({});</script>`})
	if code != http.StatusCreated {
		t.Fatalf("admin post: %d %v", code, out)
	}
	adminLink, _ := out["link"].(string)

	cspAdsTheme(t, s)

	// b) Enforce + the allowance: one policy, one script-src (nonce + 'strict-dynamic', the nonce of
	// the page), no host-based second rule, connect-src and font-src open to https:.
	if err := s.srv.settings.Set(ctx, map[string]any{"csp_mode": cspModeEnforce, "wpgo_cache_enabled": true}); err != nil {
		t.Fatal(err)
	}
	s.srv.configureCache()
	check := func(path string, ads bool) (string, string) {
		t.Helper()
		resp, body := front(path)
		if v := resp.Header.Values("Content-Security-Policy"); len(v) != 1 {
			t.Fatalf("%s: %d policy headers: %q", path, len(v), v)
		}
		if ro := resp.Header.Get("Content-Security-Policy-Report-Only"); ro != "" {
			t.Fatalf("%s: a report-only policy is sent as well: %q", path, ro)
		}
		p := resp.Header.Get("Content-Security-Policy")
		if strings.Count(p, "script-src") != 1 {
			t.Fatalf("%s: script-src rules: %q", path, p)
		}
		m := cspEnforcedNonce.FindStringSubmatch(p)
		if m == nil || !strings.Contains(p, "'nonce-"+m[1]+"' 'strict-dynamic' https: 'self' 'unsafe-inline'") {
			t.Fatalf("%s: script-src: %q", path, p)
		}
		if strings.Contains(p, "script-src 'self' 'unsafe-inline'") || strings.Contains(p, cspnonce.Placeholder) || strings.Contains(body, cspnonce.Placeholder) {
			t.Fatalf("%s: old script rule or placeholder left: %q", path, p)
		}
		if got := strings.Contains(p, "connect-src 'self' https:") && strings.Contains(p, "font-src 'self' data: https:"); got != ads {
			t.Fatalf("%s: ads=%v but policy %q", path, ads, p)
		}
		for _, d := range []string{"object-src 'none'", "base-uri 'self'", "frame-ancestors 'self'", "form-action 'self'", "img-src 'self' data: https:", "frame-src 'self' https:"} {
			if !strings.Contains(p, d) {
				t.Fatalf("%s: %s lost: %q", path, d, p)
			}
		}
		if !strings.Contains(body, `nonce="`+m[1]+`"`) {
			t.Fatalf("%s: the page does not carry the header's nonce %s", path, m[1])
		}
		return m[1], body
	}
	nonce, body := check("/", true)
	// c) The theme template's loader and inline script carry the response's nonce.
	n := `nonce="` + nonce + `"`
	for _, want := range []string{`<script ` + n + ` async src="https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js`, `<script ` + n + `>window.themeInline=1</script>`} {
		if !strings.Contains(body, want) {
			t.Fatalf("theme script without the nonce: %q", want)
		}
	}
	// d) A page-cache hit carries a fresh nonce, the same in the header and the HTML.
	nonce2, _ := check("/", true)
	resp, _ := front("/")
	if resp.Header.Get("X-WPGo-Cache") != "hit" {
		t.Logf("not a cache hit: %q", resp.Header.Get("X-WPGo-Cache"))
	}
	if nonce2 == nonce {
		t.Fatal("nonce reused")
	}
	if strings.Contains(resp.Header.Get("Content-Security-Policy"), "'nonce-"+nonce+"'") {
		t.Fatal("cache hit replays the stored nonce")
	}

	// The author's script is gone (KSES) and never carries a nonce; the administrator's ad unit keeps
	// its <ins> and its push() script gets the nonce.
	if authorLink == "" || adminLink == "" {
		t.Fatal("no post links")
	}
	au, _ := url.Parse(authorLink)
	an, abody := check(au.Path, true)
	if strings.Contains(abody, "window.authorScript") {
		t.Fatalf("the author's script reached the page: %s", abody)
	}
	if strings.Count(abody, `nonce="`+an+`"`) != strings.Count(body, `nonce="`+nonce+`"`) {
		t.Fatalf("the author's post added nonced scripts")
	}
	ad, _ := url.Parse(adminLink)
	dn, dbody := check(ad.Path, true)
	if !strings.Contains(dbody, `<ins class="adsbygoogle" style="display:block" data-ad-client="ca-pub-0000000000000000" data-ad-slot="1234567890" data-ad-format="auto" data-full-width-responsive="true"></ins>`) {
		t.Fatalf("the ad unit's <ins> was changed: %s", dbody)
	}
	if !strings.Contains(dbody, `<script nonce="`+dn+`">(adsbygoogle = window.adsbygoogle || []).push({});</script>`) {
		t.Fatalf("the ad unit's push() lacks the nonce: %s", dbody)
	}

	// The allowance off: the cached page is not served with the header it was stored under.
	if err := s.srv.settings.Set(ctx, map[string]any{cspAdsOption: false}); err != nil {
		t.Fatal(err)
	}
	check("/", false)
	check("/", false)
	if err := s.srv.settings.Set(ctx, map[string]any{cspAdsOption: true}); err != nil {
		t.Fatal(err)
	}
	check("/", true)

	// Back to report mode with the allowance still stored: the old headers again.
	if err := s.srv.settings.Set(ctx, map[string]any{"csp_mode": cspModeReport}); err != nil {
		t.Fatal(err)
	}
	checkOld("report mode after enforce")
}

// Settings › Script Security: the allowance is saved only with Enforce, and every change of the policy
// settings is logged.
func TestCSPAdsAnalyticsAdminForm(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	_, page, _ := get(t, c, ts.URL+"/wp-admin/options-security")
	if !strings.Contains(page, `name="csp_ads_analytics"`) || !strings.Contains(page, "Allow third-party ad and analytics scripts (AdSense, Tag Manager)") {
		t.Fatal("the screen lacks the ad and analytics option")
	}
	nonce := regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`).FindStringSubmatch(page)[1]
	save := func(mode string, ads bool) {
		t.Helper()
		v := "0"
		if ads {
			v = "1"
		}
		form := url.Values{"_wpnonce": {nonce}, "csp_mode": {mode}, "csp_admin_scripts": {"0", "1"}, "csp_ads_analytics": {"0", v}}
		code, _, loc := post(t, c, ts.URL+"/wp-admin/options-security", form)
		if code != http.StatusFound || !strings.Contains(loc, "settings-updated") {
			t.Fatalf("save %s/%v: %d %q", mode, ads, code, loc)
		}
	}
	save(cspModeReport, true)
	if srv.settings.Bool(cspAdsOption) || srv.cspAdsOn() {
		t.Fatal("the allowance was saved without Enforce")
	}
	save(cspModeEnforce, true)
	if !srv.settings.Bool(cspAdsOption) || !srv.cspAdsOn() {
		t.Fatal("the allowance was not saved with Enforce")
	}
	if !strings.Contains(srv.cspCacheState(), ":ads") {
		t.Fatalf("cache state lacks the allowance: %q", srv.cspCacheState())
	}
	_, page, _ = get(t, c, ts.URL+"/wp-admin/options-security")
	if !regexp.MustCompile(`id="csp_ads_analytics" value="1"[^>]*checked="checked"`).MatchString(page) {
		t.Fatal("the screen does not show the saved allowance")
	}
	save(cspModeEnforce, false)
	if srv.settings.Bool(cspAdsOption) {
		t.Fatal("the allowance was not turned off")
	}
	if asEventLabel("csp_policy_changed") == "csp_policy_changed" {
		t.Fatal("the activity log has no label for csp_policy_changed")
	}
}
