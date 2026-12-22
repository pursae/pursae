package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"wpgo/internal/cache"
)

func TestCFRangesAndExpression(t *testing.T) {
	if n := len(cfParseRanges(cfRanges)); n != len(cfRanges) {
		t.Fatalf("%d of %d built-in ranges parsed", n, len(cfRanges))
	}
	if got := cfParseRanges([]string{"0.0.0.0/0", "10.0.0.0/8", "127.0.0.0/8", "junk", "8.0.0.0/6"}); len(got) != 0 {
		t.Fatalf("unsafe ranges accepted: %v", got)
	}
	cfg := cache.DefaultConfig()
	cfg.ExcludePaths = append(cfg.ExcludePaths, "/cart*", "/?goo-ajax*", `/we"ird`)
	cfg.ExcludeCookies = []string{"my_session_*"}
	cfg.ExcludeUserAgents = []string{"MyMonitor"}
	expr := cfExpression("example.com", cfg, "wpgo_logged_in")
	for _, want := range []string{`http.host eq "example.com"`, `not http.cookie contains "wpgo_logged_in"`, `not http.cookie contains "comment_author"`,
		`not http.cookie contains "my_session_"`, `not starts_with(http.request.uri.path, "/wp-admin")`, `not starts_with(http.request.uri.path, "/cart")`,
		`"/we\"ird"`, `not lower(http.user_agent) contains "mymonitor"`} {
		if !strings.Contains(expr, want) {
			t.Errorf("missing %s in %s", want, expr)
		}
	}
	if strings.Contains(expr, "goo-ajax") || strings.Contains(expr, "comment_author_email") {
		t.Errorf("superfluous condition: %s", expr)
	}
	for i := 0; i < 500; i++ {
		cfg.ExcludePaths = append(cfg.ExcludePaths, "/long/path/"+itoa64(int64(i)))
	}
	if n := len(cfExpression("example.com", cfg, "wpgo_logged_in")); n > cfRuleMax {
		t.Fatalf("expression of %d characters", n)
	}
}

func TestCFRetryDelay(t *testing.T) {
	if cfRetryDelay(1) != 10*time.Second || cfRetryDelay(2) != 20*time.Second || cfRetryDelay(99) != cfPurgeMaxDelay {
		t.Fatal(cfRetryDelay(1), cfRetryDelay(2), cfRetryDelay(99))
	}
}

// fakeCF is Cloudflare's API for one zone.
type fakeCF struct {
	mu        sync.Mutex
	rules     []map[string]any
	have      bool // the zone has a cache ruleset
	purged    []string
	failPurge bool
	failRule  bool // deleting the rule fails
}

func (f *fakeCF) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(code int, v any) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	ok := func(v any) { answer(200, map[string]any{"success": true, "errors": []any{}, "result": v}) }
	bad := func(code int, msg string) {
		answer(code, map[string]any{"success": false, "errors": []any{map[string]any{"code": 10000, "message": msg}}})
	}
	if r.URL.Path == "/ips" {
		ok(map[string]any{"ipv4_cidrs": []string{}, "ipv6_cidrs": []string{}})
		return
	}
	if r.Header.Get("Authorization") != "Bearer good" {
		bad(403, "Authentication error")
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	set := func() { ok(map[string]any{"id": "rs1", "rules": f.rules}) }
	switch p := r.URL.Path; {
	case p == "/zones":
		if r.URL.Query().Get("name") == "example.com" {
			ok([]any{map[string]any{"id": "z1", "name": "example.com"}})
		} else {
			ok([]any{})
		}
	case p == "/zones/z1/purge_cache":
		if f.failPurge {
			bad(429, "slow down")
			return
		}
		for _, t := range body["tags"].([]any) {
			f.purged = append(f.purged, t.(string))
		}
		ok(map[string]any{"id": "z1"})
	case strings.HasSuffix(p, "/entrypoint"):
		if !f.have {
			bad(404, "could not find entrypoint ruleset")
			return
		}
		set()
	case p == "/zones/z1/rulesets" && r.Method == http.MethodPost:
		f.have = true
		for _, v := range body["rules"].([]any) {
			m := v.(map[string]any)
			m["id"] = "r1"
			f.rules = append(f.rules, m)
		}
		set()
	case p == "/zones/z1/rulesets/rs1/rules" && r.Method == http.MethodPost:
		body["id"] = "r2"
		f.rules = append(f.rules, body)
		set()
	case strings.HasPrefix(p, "/zones/z1/rulesets/rs1/rules/"):
		id := p[strings.LastIndex(p, "/")+1:]
		i := slices.IndexFunc(f.rules, func(m map[string]any) bool { return m["id"] == id })
		if i < 0 {
			bad(404, "no such rule")
			return
		}
		if r.Method == http.MethodDelete && f.failRule {
			bad(500, "internal error")
			return
		}
		if r.Method == http.MethodDelete {
			f.rules = slices.Delete(f.rules, i, i+1)
		} else {
			body["id"] = id
			f.rules[i] = body
		}
		set()
	default:
		bad(404, "unknown "+p)
	}
}

func cfTestSite(t *testing.T, f *fakeCF) (*httptest.Server, *http.Client, *Server) {
	t.Helper()
	api := httptest.NewServer(f)
	old := gocdnCFBase
	gocdnCFBase = api.URL
	gocdnAllowPrivate.Store(true)
	t.Cleanup(func() { api.Close(); gocdnCFBase = old; gocdnAllowPrivate.Store(false) })
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	return ts, c, srv
}

func cfPost(t *testing.T, ts *httptest.Server, c *http.Client, form url.Values) string {
	t.Helper()
	u := ts.URL + "/wp-admin/admin?page=" + cfPage
	code, body, _ := get(t, c, u)
	if code != http.StatusOK {
		t.Fatalf("screen: %d", code)
	}
	form.Set("_wpnonce", formNonce(t, body))
	code, _, loc := post(t, c, u, form)
	if code != http.StatusFound {
		t.Fatalf("save: %d", code)
	}
	loc, _ = url.QueryUnescape(loc)
	return loc
}

// serve sends a request to the site as if its connection came from peer.
func cfServe(srv *Server, peer, path string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "http://www.example.com"+path, nil)
	r.RemoteAddr = peer
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	return w
}

func TestCloudflareModes(t *testing.T) {
	f := &fakeCF{}
	ts, c, srv := cfTestSite(t, f)
	ctx := context.Background()
	const edgeHdr = "Cloudflare-CDN-Cache-Control"

	// Off by default: no header, nothing changes.
	if w := cfServe(srv, "127.0.0.1:1", "/"); w.Header().Get(edgeHdr) != "" || srv.cfMode() != cfModeOff {
		t.Fatalf("default: %q %s", w.Header().Get(edgeHdr), srv.cfMode())
	}
	if err := srv.settings.Set(ctx, map[string]any{"home": "http://www.example.com", "siteurl": "http://www.example.com"}); err != nil {
		t.Fatal(err)
	}

	if loc := cfPost(t, ts, c, url.Values{"wpgo_cf_mode": {"proxy"}}); !strings.Contains(loc, "settings-updated") {
		t.Fatal(loc)
	}
	if w := cfServe(srv, "127.0.0.1:1", "/"); w.Header().Get(edgeHdr) != "" {
		t.Fatalf("orange cloud only must not offer pages: %q", w.Header().Get(edgeHdr))
	}

	if loc := cfPost(t, ts, c, url.Values{"wpgo_cf_mode": {"manual"}, "wpgo_cf_ttl_min": {"10"}, "wpgo_cf_stale": {"1"}}); !strings.Contains(loc, "settings-updated") {
		t.Fatal(loc)
	}
	if got := cfServe(srv, "127.0.0.1:1", "/").Header().Get(edgeHdr); got != "public, max-age=600, stale-if-error=86400" {
		t.Fatalf("manual: %q", got)
	}

	// API mode set from outside the screen, without a connected zone: nothing could be purged, so nothing is offered.
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cf_mode": "api"}); err != nil {
		t.Fatal(err)
	}
	if srv.cfEdgeConfig().Enabled {
		t.Fatal("API mode offers pages to Cloudflare without a zone")
	}
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cf_mode": "manual"}); err != nil {
		t.Fatal(err)
	}

	// API: a bad token changes nothing.
	if loc := cfPost(t, ts, c, url.Values{"wpgo_cf_mode": {"api"}, "wpgo_cf_token": {"bad"}}); !strings.Contains(loc, "wpgo-cache-err") || srv.cfMode() != cfModeManual || srv.settings.String("wpgo_cf_token") != "" {
		t.Fatalf("bad token: %s %s", loc, srv.cfMode())
	}
	f.mu.Lock()
	f.have, f.rules = true, []map[string]any{{"id": "mine", "ref": "mine", "expression": "true"}}
	f.mu.Unlock()
	if loc := cfPost(t, ts, c, url.Values{"wpgo_cf_mode": {"api"}, "wpgo_cf_token": {"good"}, "wpgo_cf_stale": {"1"}}); !strings.Contains(loc, "settings-updated") {
		t.Fatal(loc)
	}
	if tok := srv.settings.String("wpgo_cf_token"); !secretLooksSealed(tok) {
		t.Fatal("the token is stored in clear")
	}
	f.mu.Lock()
	if len(f.rules) != 2 || f.rules[0]["id"] != "mine" || !strings.Contains(f.rules[1]["expression"].(string), "www.example.com") {
		t.Fatalf("rules: %v", f.rules)
	}
	f.mu.Unlock()
	w := cfServe(srv, "127.0.0.1:1", "/")
	if got := w.Header().Get(edgeHdr); !strings.HasPrefix(got, "public, max-age=6048") && !strings.HasPrefix(got, "public, max-age=6047") {
		t.Fatalf("api lifetime: %q", got)
	}
	prefix := cfTagPrefix("www.example.com")
	if !strings.Contains(w.Header().Get("Cache-Tag"), prefix+"home") {
		t.Fatalf("tags: %q", w.Header().Get("Cache-Tag"))
	}
	if _, body, _ := get(t, c, ts.URL+"/wp-admin/admin?page="+cfPage); strings.Contains(body, `value="good"`) || !strings.Contains(body, "Connected to") {
		t.Fatal("screen shows the token or not the zone")
	}

	// Purges reach Cloudflare by tag; a refused one stays queued.
	srv.rt.cf.drain(srv)
	f.mu.Lock()
	f.purged, f.failPurge = nil, true
	f.mu.Unlock()
	srv.purgeTags("post:7")
	srv.rt.cf.drain(srv)
	srv.rt.cf.mu.Lock()
	if !srv.rt.cf.tags[prefix+"post:7"] || srv.rt.cf.lastErr == "" {
		t.Fatalf("a refused purge was dropped: %v %q", srv.rt.cf.tags, srv.rt.cf.lastErr)
	}
	srv.rt.cf.mu.Unlock()
	f.mu.Lock()
	f.failPurge = false
	f.mu.Unlock()
	srv.rt.cf.drain(srv)
	f.mu.Lock()
	if !slices.Contains(f.purged, prefix+"post:7") {
		t.Fatalf("purged %v", f.purged)
	}
	f.mu.Unlock()

	// New exclusions reach the rule.
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cache_exclude_uri": "/private"}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	for i := 0; ; i++ {
		f.mu.Lock()
		e := f.rules[1]["expression"].(string)
		f.mu.Unlock()
		if strings.Contains(e, `"/private"`) {
			break
		}
		if i > 100 {
			t.Fatalf("rule not updated: %s", e)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Turning it off removes Pursae's rule only and empties Cloudflare.
	f.mu.Lock()
	f.purged = nil
	f.mu.Unlock()
	if loc := cfPost(t, ts, c, url.Values{"wpgo_cf_mode": {"off"}, "forget_token": {"1"}}); !strings.Contains(loc, "settings-updated") {
		t.Fatal(loc)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.rules) != 1 || f.rules[0]["id"] != "mine" || !slices.Contains(f.purged, prefix+"all") || srv.settings.String("wpgo_cf_token") != "" {
		t.Fatalf("after off: rules %v purged %v", f.rules, f.purged)
	}
}

func TestCloudflareVisitorAndLock(t *testing.T) {
	ts, c, srv := cfTestSite(t, &fakeCF{})
	ctx := context.Background()
	const edge, visitor = "104.16.1.1", "203.0.113.9"
	req := func(peer string, hdr ...string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
		r.RemoteAddr = peer
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		return r
	}
	seen := func(r *http.Request) (ip string, https bool) {
		srv.cfFront(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ip, https = srv.requestIP(r), srv.requestHTTPS(r) })).ServeHTTP(httptest.NewRecorder(), r)
		return
	}
	if ip, https := seen(req(edge+":443", "CF-Connecting-IP", visitor, "X-Forwarded-Proto", "https")); ip != edge || https {
		t.Fatalf("off: %s %v", ip, https)
	}
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cf_mode": "proxy"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, want string
		https      bool
		r          *http.Request
	}{
		{"direct", visitor, true, req(edge+":443", "CF-Connecting-IP", visitor, "X-Forwarded-Proto", "https")},
		{"nginx appends", visitor, false, req("127.0.0.1:1", "CF-Connecting-IP", visitor, "X-Forwarded-For", visitor+", "+edge)},
		{"caddy replaces", visitor, false, req("127.0.0.1:1", "CF-Connecting-IP", visitor, "X-Forwarded-For", edge)},
		{"forged header", "8.8.8.8", false, req("8.8.8.8:1", "CF-Connecting-IP", visitor, "X-Forwarded-For", edge, "X-Forwarded-Proto", "https")},
		{"forged through nginx", "8.8.8.8", false, req("127.0.0.1:1", "CF-Connecting-IP", visitor, "X-Forwarded-For", edge+", 8.8.8.8")},
	} {
		if ip, https := seen(tc.r); ip != tc.want || https != tc.https {
			t.Errorf("%s: %s %v", tc.name, ip, https)
		}
	}

	// The lock cannot be turned on from a connection that bypasses Cloudflare.
	if loc := cfPost(t, ts, c, url.Values{"wpgo_cf_mode": {"proxy"}, "wpgo_cf_lock": {"1"}}); !strings.Contains(loc, "wpgo-cache-err") || srv.settings.Bool("wpgo_cf_lock") {
		t.Fatalf("lock: %s", loc)
	}
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cf_lock": true}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		peer, path string
		hdr        []string
		refused    bool
	}{
		{"8.8.8.8:1", "/", nil, true},
		{"8.8.8.8:1", "/", []string{"CF-Connecting-IP", visitor, "Cf-Ray", "x-IST"}, true},
		{"8.8.8.8:1", "/healthz", nil, false},
		{edge + ":1", "/", []string{"CF-Connecting-IP", visitor}, false},
		{"127.0.0.1:1", "/", nil, false},
	} {
		if w := cfServe(srv, tc.peer, tc.path, tc.hdr...); (w.Code == http.StatusForbidden) != tc.refused {
			t.Errorf("%s %s %v: %d", tc.peer, tc.path, tc.hdr, w.Code)
		}
	}

	// The status the picture polls.
	resp, err := c.Get(ts.URL + "/wp-admin/admin?page=" + cfPage + "&status=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var st map[string]any
	if json.Unmarshal(raw, &st) != nil || st["mode"] != "proxy" || st["via"].(float64) < 1 || st["direct"].(float64) < 1 {
		t.Fatalf("status: %s", raw)
	}
}

// Deactivating Pursae Cache in automatic mode takes the rule and the pages out of Cloudflare first:
// nothing would purge them afterwards. Activating it again puts the rule back.
func TestCloudflareDeactivate(t *testing.T) {
	f := &fakeCF{}
	ts, c, srv := cfTestSite(t, f)
	ctx := context.Background()
	toggle := func(action string) string {
		t.Helper()
		screen := "/wp-admin/plugins"
		if action == "activate" { // inactive built-ins are listed under Add Plugin › Pursae
			screen = "/wp-admin/plugin-install?tab=pursae"
		}
		_, body, _ := get(t, c, ts.URL+screen)
		m := regexp.MustCompile(`action=` + action + `(?:&amp;|&#38;|&)plugin=wpgo-cache[^"]*_wpnonce=([0-9a-zA-Z]+)`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("no %s link", action)
		}
		_, _, loc := get(t, c, ts.URL+"/wp-admin/plugins?action="+action+"&plugin=wpgo-cache&_wpnonce="+m[1])
		loc, _ = url.QueryUnescape(loc)
		return loc
	}
	rules := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.rules) }
	if err := srv.settings.Set(ctx, map[string]any{"wpgo_cache_enabled": true, "home": "http://www.example.com", "siteurl": "http://www.example.com"}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	if loc := cfPost(t, ts, c, url.Values{"wpgo_cf_mode": {"api"}, "wpgo_cf_token": {"good"}}); !strings.Contains(loc, "settings-updated") {
		t.Fatal(loc)
	}
	if rules() != 1 {
		t.Fatalf("rules after connecting: %d", rules())
	}
	f.mu.Lock()
	f.purged = nil
	f.mu.Unlock()
	if loc := toggle("deactivate"); !strings.Contains(loc, "deactivate=true") {
		t.Fatal(loc)
	}
	f.mu.Lock()
	if len(f.rules) != 0 || !slices.Contains(f.purged, cache.EdgeAllTag(cfTagPrefix("www.example.com"))) {
		t.Errorf("after deactivation: rules %v, purged %v", f.rules, f.purged)
	}
	f.mu.Unlock()
	toggle("activate")
	for i := 0; rules() != 1; i++ {
		if i > 200 {
			t.Fatal("activating again did not put the rule back")
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.mu.Lock()
	f.failPurge = true
	f.mu.Unlock()
	if loc := toggle("deactivate"); !strings.Contains(loc, "could not be cleaned up") || srv.settings.Bool("wpgo_cache_enabled") {
		t.Errorf("a failed clean-up: %s", loc)
	}

	// The rule cannot be deleted; the user deletes it by hand. Turning the cache on writes it again.
	f.mu.Lock()
	f.failPurge = false
	f.mu.Unlock()
	toggle("activate")
	for i := 0; rules() != 1; i++ {
		if i > 200 {
			t.Fatal("activating again did not put the rule back")
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.mu.Lock()
	f.failRule = true
	f.mu.Unlock()
	toggle("deactivate")
	f.mu.Lock()
	f.failRule, f.rules = false, nil
	f.mu.Unlock()
	toggle("activate")
	for i := 0; rules() != 1; i++ {
		if i > 200 {
			t.Fatal("a rule deleted by hand after a failed removal was not written again")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
