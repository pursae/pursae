package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"wpgo/internal/config"
)

// installSiteURL: PURSAE_SITE_URL wins; without it the install request's scheme and Host, and only a
// plain host[:port] is taken.
func TestInstallSiteURL(t *testing.T) {
	nets, err := trustedProxyNets("") // the default: loopback and private networks
	if err != nil {
		t.Fatal(err)
	}
	const def = "http://localhost:8080"
	cases := []struct {
		name    string
		fromReq bool
		host    string
		peer    string
		proto   string
		want    string
	}{
		{"configured address wins", false, "attacker.example", "203.0.113.9:1234", "", def},
		{"plain host", true, "example.com", "203.0.113.9:1234", "", "http://example.com"},
		{"lower-cased, port kept", true, "Example.COM:8443", "203.0.113.9:1234", "", "http://example.com:8443"},
		{"default http port dropped", true, "example.com:80", "203.0.113.9:1234", "", "http://example.com"},
		{"https from a trusted proxy", true, "example.com:443", "10.0.0.5:1234", "https", "https://example.com"},
		{"https from a trusted proxy, other port", true, "example.com:8443", "10.0.0.5:1234", "https", "https://example.com:8443"},
		{"X-Forwarded-Proto from a stranger is ignored", true, "example.com", "203.0.113.9:1234", "https", "http://example.com"},
		{"IPv4 literal", true, "192.0.2.10:8080", "203.0.113.9:1234", "", "http://192.0.2.10:8080"},
		{"IPv6 literal", true, "[::1]:8080", "127.0.0.1:1234", "", "http://[::1]:8080"},
		{"IPv6 literal, default port dropped", true, "[2001:db8::1]:80", "203.0.113.9:1234", "", "http://[2001:db8::1]"},
		{"empty host", true, "", "203.0.113.9:1234", "", def},
		{"path in host", true, "evil.example/x", "203.0.113.9:1234", "", def},
		{"user info", true, "user@evil.example", "203.0.113.9:1234", "", def},
		{"space", true, "exa mple.com", "203.0.113.9:1234", "", def},
		{"quote", true, `example.com"><script>`, "203.0.113.9:1234", "", def},
		{"bad port", true, "example.com:http", "203.0.113.9:1234", "", def},
		{"too long", true, strings.Repeat("a", 256), "203.0.113.9:1234", "", def},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &Server{cfg: config.Config{SiteURL: def, SiteURLFromRequest: tc.fromReq}, trustedNets: nets}
			r := httptest.NewRequest(http.MethodPost, "/wp-admin/install?step=2", nil)
			r.Host, r.RemoteAddr = tc.host, tc.peer
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if got := s.installSiteURL(r); got != tc.want {
				t.Fatalf("installSiteURL(Host %q) = %q, want %q", tc.host, got, tc.want)
			}
		})
	}
}

// Without PURSAE_SITE_URL the installer stores the address it was opened at as siteurl and home; with
// it, a different Host on the install request changes nothing.
func TestInstallStoresRequestAddress(t *testing.T) {
	for _, fromReq := range []bool{true, false} {
		name := "PURSAE_SITE_URL set"
		if fromReq {
			name = "PURSAE_SITE_URL not set"
		}
		t.Run(name, func(t *testing.T) {
			ts, _, srv := testServerBuilderOff(t)
			srv.cfg.SiteURLFromRequest = fromReq // before any install request
			form := withSetupToken(setupTokenInstallForm, testSetupToken)
			req, err := http.NewRequest(http.MethodPost, ts.URL+"/wp-admin/install?step=2", strings.NewReader(form.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Host = "site.example.test:8443"
			resp, err := newJarClient().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !srv.settings.Installed() {
				t.Fatalf("install: %d, installed %v", resp.StatusCode, srv.settings.Installed())
			}
			want := srv.cfg.SiteURL
			if fromReq {
				want = "http://site.example.test:8443"
			}
			ctx := context.Background()
			if err := srv.settings.Load(ctx); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"siteurl", "home"} {
				if got := srv.settings.String(key); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
			if u, err := url.Parse(want); err != nil || u.Host == "" {
				t.Fatalf("stored address %q does not parse", want)
			}
		})
	}
}
