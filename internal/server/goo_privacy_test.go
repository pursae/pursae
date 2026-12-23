package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"wpgo/web"
)

func TestGooReusableOrder(t *testing.T) {
	prev := &gooOrder{Status: "failed", CartHash: "abc", CustomerID: 7}
	if !gooReusableOrder(prev, &gooOrder{CartHash: "abc", CustomerID: 7}) {
		t.Error("a failed order with the same cart should be reused")
	}
	if gooReusableOrder(prev, &gooOrder{CartHash: "other", CustomerID: 7}) {
		t.Error("a changed cart must create a new order")
	}
	if gooReusableOrder(prev, &gooOrder{CartHash: "abc", CustomerID: 8}) {
		t.Error("another customer's order must not be reused")
	}
	prev.Status = "processing"
	if gooReusableOrder(prev, &gooOrder{CartHash: "abc", CustomerID: 7}) {
		t.Error("a paid order must not be reused")
	}
}

// runHarness runs testdata/forms_harness.js for a script and decodes what it prints.
func runHarness(t *testing.T, out any, mode, script string, args ...string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	file := filepath.Join(t.TempDir(), "script.js")
	if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.Command(node, append([]string{"testdata/forms_harness.js", mode, file}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("harness: %v %s", err, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
}

// The browser part: what is kept, and when consent allows it.
func TestGooAttributionScript(t *testing.T) {
	js := func(cfg string) string { return strings.Replace(gooAttributionJS, "__CONFIG__", cfg, 1) }
	const utm = `{"utm_source":"news","utm_medium":"e mail","source_type":"utm"}`
	got := map[string]string{}
	runHarness(t, &got, "attribution", js(`{"n":"goo_order_attribution","g":false,"c":"marketing","s":true}`), `{
		"utm": {"search": "?utm_source=news&utm_medium=e+mail&x=1", "referrer": "https://example.org/"},
		"referral": {"referrer": "https://example.org/post?email=a@b.test#x"},
		"direct": {},
		"internal": {"referrer": "https://shop.test/x"},
		"first source stays": {"search": "?utm_source=b", "cookies": {"goo_order_attribution": "old"}}}`)
	for name, want := range map[string]string{"utm": utm, "referral": `{"source_type":"referral","utm_source":"example.org","referrer":"https://example.org/post"}`,
		"direct": "", "internal": "", "first source stays": "old"} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	got = map[string]string{}
	runHarness(t, &got, "attribution", js(`{"n":"goo_order_attribution","g":true,"c":"marketing","s":false}`), `{
		"no consent script": {"search": "?utm_source=news&utm_medium=e+mail"},
		"undecided": {"search": "?utm_source=news&utm_medium=e+mail", "granted": false},
		"accepted later": {"search": "?utm_source=news&utm_medium=e+mail", "granted": false, "then": true},
		"withdrawn": {"cookies": {"goo_order_attribution": "old"}, "granted": true, "then": false},
		"back from the payment page": {"referrer": "https://pay.example/", "granted": true}}`)
	for name, want := range map[string]string{"no consent script": "", "undecided": "", "accepted later": utm, "withdrawn": "", "back from the payment page": ""} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
}

// A form counts once it is accepted, in Pursae Pixel (Lead) and in Pursae Analytics.
func TestFormEventsCountAcceptedForms(t *testing.T) {
	pixel, err := fs.ReadFile(web.FS(""), "pixelgo/pixelgo.js")
	if err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{"pixel": string(pixel), "analytics": strings.Replace(analyticsScript, "__CONFIG__", `{"u":"/x","f":true}`, 1)} {
		got := map[string]int{}
		runHarness(t, &got, "forms", script)
		for form, want := range map[string]int{"contact form refused": 0, "contact form sent": 1, "builder form refused, then sent": 1, "design form sent": 1,
			"other form with an empty field": 0, "other form refused by its script": 0, "other form sent": 1, "other form sent by its script": 1} {
			if n, ok := got[form]; !ok || n != want {
				t.Errorf("%s, %s: %d events, want %d", name, form, n, want)
			}
		}
	}
}

// The order takes the source only with consent, and only known fields; the endpoint that records a
// refusal deletes a cookie that page scripts cannot touch.
func TestGooAttributionConsent(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	order := func(cookies ...*http.Cookie) map[string]any {
		w := httptest.NewRecorder()
		gc, _ := gin.CreateTestContext(w)
		gc.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		for _, ck := range cookies {
			gc.Request.AddCookie(ck)
		}
		o := &gooOrder{Meta: map[string]any{}}
		srv.gooApplyAttribution(gc, o)
		return o.Meta
	}
	src := &http.Cookie{Name: gooAttrCookie, Value: url.QueryEscape(`{"utm_source":"news","source_type":"utm","admin":"x"}`)}
	choice := func(cats string) *http.Cookie {
		return &http.Cookie{Name: gooikeCookie, Value: url.QueryEscape(`{"id":"11111111-1111-4111-8111-111111111111","v":1,"c":[` + cats + `]}`)}
	}
	if m := order(src); m["_wc_order_attribution_utm_source"] != "news" || len(m) != 2 {
		t.Errorf("without a consent plugin: %v", m)
	}
	_, page, _ := get(t, c, base+"/")
	if !strings.Contains(page, `id="goo-order-attribution"`) || !strings.Contains(page, `"g":false`) {
		t.Error("the page has no attribution script")
	}
	if err := srv.settings.Set(ctx, map[string]any{gooikeSetting: "1"}); err != nil {
		t.Fatal(err)
	}
	if m := order(src); len(m) != 0 {
		t.Errorf("undecided visitor: %v", m)
	}
	if m := order(src, choice(`"necessary"`)); len(m) != 0 {
		t.Errorf("refused: %v", m)
	}
	if m := order(src, choice(`"necessary","marketing"`)); m["_wc_order_attribution_utm_source"] != "news" {
		t.Errorf("accepted: %v", m)
	}
	if resp := anonGet(t, base+"/?utm_source=x"); strings.Contains(strings.Join(resp.Header.Values("Set-Cookie"), ";"), gooAttrCookie) {
		t.Error("the server still sets the cookie, which keeps campaign links out of the page cache")
	}
	req, _ := http.NewRequest(http.MethodPost, base+"/wp-json/gooike/v1/consent", strings.NewReader(`{"consent_id":"11111111-1111-4111-8111-111111111111","action":"reject_all","categories":["necessary"],"policy_version":1}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(src)
	req.AddCookie(choice(`"necessary"`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if sc := strings.Join(resp.Header.Values("Set-Cookie"), ";"); !strings.Contains(sc, gooAttrCookie+"=;") || !strings.Contains(sc, "Max-Age=0") {
		t.Errorf("the refusal leaves the cookie: %q (%d)", sc, resp.StatusCode)
	}
}

// Cookies of the active plugins are declared, deleted on withdrawal and shown on the screen, without
// being saved; an ID in both plugins is reported on both screens.
func TestGooikeAutoCookies(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	for _, k := range []string{gooikeSetting, pixelSetting} {
		if err := srv.settings.Set(ctx, map[string]any{k: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	px := srv.pixelLoad()
	px.Platforms["meta"] = pixelPlatformCfg{Enabled: true, IDs: []string{"123456789012345"}}
	px.Platforms["ga4"] = pixelPlatformCfg{Enabled: true, IDs: []string{"G-ABC1234567"}}
	if err := srv.pixelSave(ctx, px); err != nil {
		t.Fatal(err)
	}
	st := srv.gooikeLoad()
	st.Cookies = append(st.Cookies, gooikeCookieRow{ID: "c-own", Name: "_fbp", Provider: "Meta", Category: "marketing", Purpose: "My own words."})
	st.Scripts = append(st.Scripts, gooikeScript{ID: "s-1", Name: "GA", Category: "statistics", Placement: "head", Service: "ga4", ServiceID: "G-ABC1234567", Enabled: true})
	if err := srv.gooikeSave(ctx, st); err != nil {
		t.Fatal(err)
	}
	_, page, _ := get(t, c, base+"/")
	m := regexp.MustCompile(`"cookies":(\{[^}]*\})`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no cookie list in the page")
	}
	list := map[string][]string{}
	if err := json.Unmarshal([]byte(m[1]), &list); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"goo_order_attribution", "_fbp", "_fbc", "pixelgo_attr"} {
		if !slices.Contains(list["marketing"], n) {
			t.Errorf("%s is not deleted with marketing: %v", n, list)
		}
	}
	if !slices.Contains(list["statistics"], "_ga") || !slices.Contains(list["statistics"], "_ga_*") {
		t.Errorf("statistics: %v", list)
	}
	if strings.Count(page, "<code>_fbp</code>") > 1 || !strings.Contains(page, "My own words.") {
		t.Error("the owner's own row does not replace the plugin's")
	}
	if saved := srv.gooikeLoad(); gooikeDeclared(&saved, "pixelgo_attr") {
		t.Error("the plugins' cookies were saved")
	}
	_, screen, _ := get(t, c, base+"/wp-admin/gooike?page=categories&tab=cookies")
	if !strings.Contains(screen, "Declared automatically") || !strings.Contains(screen, "pixelgo_attr") {
		t.Error("the screen does not list the plugins' cookies")
	}
	for _, u := range []string{"/wp-admin/gooike?page=scripts", "/wp-admin/pixelgo?page=pixels", "/wp-admin/pixelgo"} {
		if _, b, _ := get(t, c, base+u); !strings.Contains(b, "Counted twice:") || !strings.Contains(b, "G-ABC1234567") {
			t.Errorf("%s does not warn about the shared ID", u)
		}
	}
	if err := srv.settings.Set(ctx, map[string]any{pixelSetting: "0"}); err != nil {
		t.Fatal(err)
	}
	if d := srv.gooikeDeclare(srv.gooikeLoad()); gooikeDeclared(&d, "pixelgo_attr") {
		t.Error("the cookies stay declared after the plugin is off")
	}
}

// The CDN purge uses Pursae Cache's Cloudflare connection when its own fields are empty.
func TestGocdnSharedCloudflare(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	st := gocdnSettings{PurgeProvider: "cloudflare"}
	if srv.gocdnPurgeReady(st) {
		t.Fatal("ready without any connection")
	}
	raw, _ := json.Marshal(cfState{Host: srv.cfHost(), Zone: strings.Repeat("ab", 16), ZoneName: "shop.test"})
	for k, v := range map[string]string{"wpgo_cache_enabled": "1", "wpgo_cf_mode": cfModeAPI, "wpgo_cf_state": string(raw), "wpgo_cf_token": srv.sealSecret("cache-token")} {
		if err := srv.settings.Set(ctx, map[string]any{k: v}); err != nil {
			t.Fatal(err)
		}
	}
	var auth, path string
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer cf.Close()
	was := gocdnAllowPrivate.Swap(true)
	defer gocdnAllowPrivate.Store(was)
	old := gocdnCFBase
	gocdnCFBase = cf.URL
	defer func() { gocdnCFBase = old }()
	if !srv.gocdnPurgeReady(st) {
		t.Fatal("not ready although Pursae Cache is connected")
	}
	if err := srv.gocdnCDNPurge(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer cache-token" || !strings.Contains(path, strings.Repeat("ab", 16)) {
		t.Errorf("purged with %q at %s", auth, path)
	}
	own := srv.gocdnSharedCloudflare(gocdnPurgeConf{Provider: "cloudflare", Zone: strings.Repeat("cd", 16)})
	if own.Zone != strings.Repeat("cd", 16) || own.Secret != "" {
		t.Errorf("a zone of its own was replaced: %+v", own)
	}
}

// The built-in cookie descriptions follow the site language; the owner's own words stay.
func TestGooikeCookieTexts(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{gooikeSetting: "1", "WPLANG": "tr_TR"}); err != nil {
		t.Fatal(err)
	}
	st := srv.gooikeLoad()
	st.Cookies = append(st.Cookies, gooikeCookieRow{ID: "c-own", Name: "mine", Provider: "This site", Category: "marketing", Purpose: "My own words.", Duration: "1 year"})
	if err := srv.gooikeSave(ctx, st); err != nil {
		t.Fatal(err)
	}
	_, page, _ := get(t, c, base+"/")
	for _, want := range []string{"<td>Bu site</td><td>Sizi buraya getiren kampanyayı ya da siteyi hatırlar", "<td>6 ay</td>", "<td>Oturum / 14 gün</td>",
		"<td>This site</td><td>My own words.</td><td>1 year</td>"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q\n%v", want, regexp.MustCompile(`<tr><td><code>.*?</tr>`).FindAllString(page, -1))
		}
	}
	if saved := srv.gooikeLoad(); !strings.HasPrefix(saved.Cookies[0].Purpose, "Stores your cookie consent") {
		t.Errorf("the saved text was changed: %q", saved.Cookies[0].Purpose)
	}
}
