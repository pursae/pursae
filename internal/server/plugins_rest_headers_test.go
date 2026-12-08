package server

import (
	"net/http"
	"testing"

	"wpgo/internal/plugins"
)

// Plugin REST handlers may set only an allow-list of response headers (and their own X-<Slug>-*).
func TestPluginRestHeaderAllowed(t *testing.T) {
	cases := []struct {
		k, v string
		want bool
	}{
		{"cache-control", "no-store", true},
		{"x-wp-total", "3", true},
		{"x-shortcode-demo-count", "1", true},
		{"x-other-plugin-count", "1", false},
		{"location", "/wp-json/shortcode-demo/v1/facts", true},
		{"location", "https://evil.example/", false},
		{"location", "//evil.example/", false},
		{"location", "/\\evil.example/", false},
		{"location", "/\t/evil.example/", false},
		{"location", "/a\x00b", false},
		{"location", "/a\x7fb", false},
		{"clear-site-data", `"cookies"`, false},
		{"x-accel-redirect", "/internal/", false},
		{"access-control-allow-origin", "*", false},
		{"content-security-policy", "default-src *", false},
		{"content-encoding", "gzip", false},
		{"set-cookie", "a=b", false},
		{"refresh", "0;url=https://evil.example/", false},
	}
	for _, c := range cases {
		if got := pluginRestHeaderAllowed("shortcode-demo", http.CanonicalHeaderKey(c.k), c.v); got != c.want {
			t.Errorf("%s: %q = %v, want %v", c.k, c.v, got, c.want)
		}
	}
}

// Every plugin REST content type a browser may render as a document is sandboxed, not only text/html:
// XHTML served as text/xml or application/xml would otherwise run script in the site origin.
func TestPluginRestDocumentTypesSandboxed(t *testing.T) {
	for ct := range plugins.RestContentTypes {
		want := ct != "text/plain" && ct != "text/csv"
		if got := pluginRestSandboxed(ct); got != want {
			t.Errorf("%s: sandboxed=%v, want %v", ct, got, want)
		}
	}
	for _, ct := range []string{"text/xml", "application/xml", "application/rss+xml", "application/atom+xml", "text/html"} {
		if !pluginRestSandboxed(ct) {
			t.Errorf("%s is served without the CSP sandbox", ct)
		}
	}
}

// Plugin SVG assets get the sandbox CSP whatever the extension's letter case.
func TestPluginAssetNeedsSandbox(t *testing.T) {
	for rel, want := range map[string]bool{"a.svg": true, "x.SVG": true, "img/b.Svg": true, "a.png": false, "a.css": false, "svg": false} {
		if got := pluginAssetNeedsSandbox(rel); got != want {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
}
