package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"wpgo/internal/auth"
	"wpgo/internal/cache"
)

// Pursae Cache › Cloudflare: lets Cloudflare answer visitors before this server is asked. Off by
// default; three ways to use it:
//
//   - proxy: only the orange cloud. Cloudflare keeps images, CSS and scripts; pages come from here.
//   - manual: the administrator adds one Cache Rule in Cloudflare's dashboard. Nothing can purge
//     Cloudflare, so a page is kept there for a few minutes only (wpgo_cf_ttl).
//   - api: an API token lets Pursae create that rule (wpgocache_cloudflare_api.go) and purge changed
//     pages by tag, so pages stay on Cloudflare for their full lifetime.
//
// In every mode except off, a request whose connection really comes from Cloudflare is attributed to
// the visitor Cloudflare names (CF-Connecting-IP), so statistics, the login throttle and the firewall
// see visitors and not Cloudflare's addresses.

const (
	cfPage       = "wpgo-cache-cloudflare"
	cfModeOff    = "off"
	cfModeProxy  = "proxy"
	cfModeManual = "manual"
	cfModeAPI    = "api"
)

func (s *Server) cfMode() string {
	if !s.settings.Bool("wpgo_cache_enabled") {
		return cfModeOff
	}
	switch m := s.settings.String("wpgo_cf_mode"); m {
	case cfModeProxy, cfModeManual, cfModeAPI:
		return m
	}
	return cfModeOff
}

// cfState is what the API mode remembers (option wpgo_cf_state).
type cfState struct {
	Host     string `json:"host"` // the site host the rule is for
	Zone     string `json:"zone"`
	ZoneName string `json:"zone_name"`
	Ruleset  string `json:"ruleset"`
	Rule     string `json:"rule"`
	Expr     string `json:"expr"` // the rule's expression, to notice changed exclusions
}

func (s *Server) cfLoadState() cfState {
	var st cfState
	_ = json.Unmarshal([]byte(s.settings.String("wpgo_cf_state")), &st)
	return st
}

// cfSharedZone is the zone Pursae Cache is connected to with an API token, and its name; "" when it is not.
func (s *Server) cfSharedZone() (id, name string) {
	st := s.cfLoadState()
	if s.cfMode() != cfModeAPI || st.Zone == "" || st.Host != s.cfHost() || s.settings.String("wpgo_cf_token") == "" {
		return "", ""
	}
	return st.Zone, st.ZoneName
}

func (s *Server) cfSaveState(ctx context.Context, st cfState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.settings.Set(ctx, map[string]any{"wpgo_cf_state": string(raw)})
}

// cfHost is the host visitors use, without a port.
func (s *Server) cfHost() string {
	u, err := url.Parse(s.links(context.Background()).HomeURL("/"))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// cfTagPrefix tells the sites of one Cloudflare zone apart.
func cfTagPrefix(host string) string { return "pursae-" + cache.EdgeTag("", host) + "-" }

func (s *Server) cfEdgeConfig() cache.EdgeConfig {
	ec := cache.EdgeConfig{TagPrefix: cfTagPrefix(s.cfHost())}
	switch s.cfMode() {
	case cfModeManual:
		ec.Enabled = true
		ec.MaxAge = time.Duration(cfTTL(s.settings.Int("wpgo_cf_ttl"))) * time.Second
	case cfModeAPI:
		// The week-long lifetime is only safe while purges reach the zone: not before the screen connected it.
		st := s.cfLoadState()
		ec.Enabled = st.Zone != "" && st.Host == s.cfHost() && s.settings.String("wpgo_cf_token") != ""
	}
	if s.settings.Bool("wpgo_cf_stale") {
		ec.StaleIfError = 24 * time.Hour
	}
	return ec
}

// cfTTL keeps the manual lifetime between half a minute and a day.
func cfTTL(n int) int { return min(max(n, 30), 86400) }

// The visitor behind Cloudflare --------------------------------------------------------------

// cfRanges are Cloudflare's published addresses (https://www.cloudflare.com/ips/, read 2026-12-15).
// Ranges Cloudflare adds later are fetched weekly while a mode is on (cfRefreshRanges).
var cfRanges = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18", "108.162.192.0/18",
	"190.93.240.0/20", "188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32", "2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

var (
	cfNets        atomic.Pointer[[]*net.IPNet]
	cfRangesAsked atomic.Int64 // unix time of the last fetch
)

func init() {
	nets := cfParseRanges(cfRanges)
	cfNets.Store(&nets)
}

// cfParseRanges parses CIDRs, leaving out private, reserved and implausibly wide ones.
func cfParseRanges(list []string) []*net.IPNet {
	var out []*net.IPNet
	for _, v := range list {
		_, n, err := net.ParseCIDR(strings.TrimSpace(v))
		if err != nil || !publicIP(n.IP) {
			continue
		}
		ones, bits := n.Mask.Size()
		if (bits == 32 && ones < 10) || (bits == 128 && ones < 24) {
			continue
		}
		out = append(out, n)
	}
	return out
}

func cfAddress(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, n := range *cfNets.Load() {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// cfRefreshRanges fetches Cloudflare's current addresses, at most weekly; the built-in ones always stay.
func (s *Server) cfRefreshRanges() {
	now, last := time.Now().Unix(), cfRangesAsked.Load()
	if s.cfMode() == cfModeOff || now-last < 7*86400 || !cfRangesAsked.CompareAndSwap(last, now) {
		return
	}
	safeGo("wpgocache_cloudflare.ranges", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var res struct {
			V4 []string `json:"ipv4_cidrs"`
			V6 []string `json:"ipv6_cidrs"`
		}
		if err := cfCall(ctx, "", http.MethodGet, "/ips", nil, &res); err != nil {
			slog.Debug("cloudflare addresses", "err", err)
			return
		}
		nets := cfParseRanges(append(append(append([]string{}, cfRanges...), res.V4...), res.V6...))
		cfNets.Store(&nets)
	})
}

// cfVisit is a request that verifiably came through Cloudflare.
type cfVisit struct {
	ip     string // the visitor
	direct bool   // Cloudflare itself is the connection's peer (no other proxy in between)
}

type cfVisitKey struct{}

func cfVisitOf(r *http.Request) *cfVisit {
	if r == nil {
		return nil
	}
	v, _ := r.Context().Value(cfVisitKey{}).(*cfVisit)
	return v
}

// cfResolve reports the visitor when r came through Cloudflare. The evidence is the address the
// connection came from (or the one a trusted proxy next to this server saw), never a header alone: anyone can send
// CF-Connecting-IP.
func (s *Server) cfResolve(r *http.Request) *cfVisit {
	if !cfAddress(net.ParseIP(s.requestIP(r))) {
		return nil
	}
	ip := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP")))
	if ip == nil {
		return nil
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = r.RemoteAddr
	}
	return &cfVisit{ip: ip.String(), direct: cfAddress(net.ParseIP(peer))}
}

// protoTrusted reports whether X-Forwarded-Proto may be believed: a trusted proxy or Cloudflare sent it.
func (s *Server) protoTrusted(r *http.Request) bool {
	if v := cfVisitOf(r); v != nil && v.direct {
		return true
	}
	return s.peerTrusted(r)
}

// cfFront is the outermost handler: it marks requests that came through Cloudflare and, with the
// server lock on, refuses the others.
func (s *Server) cfFront(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := s.cfMode()
		var v *cfVisit
		if mode != cfModeOff {
			if v = s.cfResolve(r); v != nil {
				r = r.WithContext(context.WithValue(r.Context(), cfVisitKey{}, v))
			}
		}
		if !strings.HasPrefix(r.URL.Path, "/wp-admin") && !cfProbePath(r.URL.Path) {
			s.cfSeen.add(time.Now().Unix(), v != nil)
		}
		if v == nil && mode != cfModeOff && s.settings.Bool("wpgo_cf_lock") && !cfProbePath(r.URL.Path) {
			// Addresses of the server's own network stay allowed: health checks, cron, a tunnel.
			if ip := net.ParseIP(s.requestIP(r)); ip != nil && publicIP(ip) {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("403 Forbidden: this server only answers through Cloudflare.\n"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// cfProbePath lists what must work without Cloudflare: health probes and certificate validation.
func cfProbePath(p string) bool {
	return p == "/healthz" || p == "/readyz" || p == "/metrics" || strings.HasPrefix(p, "/.well-known/acme-challenge/")
}

// cfTraffic counts the requests of the last minute in one-second slots.
type cfTraffic struct {
	mu    sync.Mutex
	slots [60]struct {
		at          int64
		via, direct int
	}
}

func (t *cfTraffic) add(now int64, via bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	sl := &t.slots[now%60]
	if sl.at != now {
		sl.at, sl.via, sl.direct = now, 0, 0
	}
	if via {
		sl.via++
	} else {
		sl.direct++
	}
}

// reset forgets the minute, e.g. when a mode is turned on: requests from before were not looked at.
func (t *cfTraffic) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	clear(t.slots[:])
}

func (t *cfTraffic) lastMinute(now int64) (via, direct int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, sl := range t.slots {
		if sl.at > now-60 && sl.at <= now {
			via, direct = via+sl.via, direct+sl.direct
		}
	}
	return via, direct
}

// The Cache Rule -----------------------------------------------------------------------------

// cfRuleMax is Cloudflare's limit on a rule expression.
const cfRuleMax = 4096

// cfExpression is the Cache Rule's filter: this site's pages, without what Pursae Cache leaves out.
// Every condition only narrows the rule. The cookies matter most, because Cloudflare answers from its
// copy without asking this server, so a signed-in visitor must never match. Excluded paths are also
// marked no-store by the server and may be dropped to fit the limit.
func cfExpression(host string, cfg cache.Config, loginCookie string) string {
	base := `http.host eq ` + cfQuote(host) + ` and http.request.method in {"GET" "HEAD"}`
	var cookies []string
	for _, c := range append([]string{loginCookie}, append(append([]string{}, cfg.BypassCookies...), cfg.ExcludeCookies...)...) {
		name, _, _ := strings.Cut(c, "*")
		if name == "" {
			continue
		}
		covered := false
		for _, have := range cookies {
			covered = covered || strings.Contains(name, have)
		}
		if !covered {
			cookies = append(cookies, name)
		}
	}
	for _, c := range cookies {
		base += ` and not http.cookie contains ` + cfQuote(c)
	}
	for _, ua := range cfg.ExcludeUserAgents {
		if ua != "" {
			base += ` and not lower(http.user_agent) contains ` + cfQuote(strings.ToLower(ua))
		}
	}
	seen := map[string]bool{}
	for _, p := range cfg.ExcludePaths {
		p, _, _ = strings.Cut(p, "*")
		if p == "" || strings.ContainsAny(p, "?#") || seen[p] {
			continue
		}
		seen[p] = true
		cond := ` and not starts_with(http.request.uri.path, ` + cfQuote(p) + `)`
		if len(base)+len(cond)+2 > cfRuleMax {
			break
		}
		base += cond
	}
	return "(" + base + ")"
}

func cfQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func (s *Server) cfCurrentExpression() string {
	return cfExpression(s.cfHost(), s.cacheConfig(), auth.CookieName)
}
