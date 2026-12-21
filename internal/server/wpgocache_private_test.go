package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// "Cache Logged-in Users" keeps a signed-in visitor's pages in that session's own bucket. The copies are
// private, visitors never get them, and pages that are not stored keep no-store.
func TestPageCacheForSignedInVisitors(t *testing.T) {
	ts, c, srv := newTestServer(t, false)
	installClassic(t, c, ts.URL)
	ctx := context.Background()
	set := func(loggedIn bool) {
		t.Helper()
		if err := srv.settings.Set(ctx, map[string]any{"wpgo_cache_enabled": true, "wpgo_cache_logged_in": loggedIn}); err != nil {
			t.Fatal(err)
		}
		srv.configureCache()
	}
	load := func(cl *http.Client, path string) (string, string) {
		t.Helper()
		resp, err := cl.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		for k := range resp.Header {
			if strings.Contains(k, "Private-Default") {
				t.Errorf("%s: internal header %s reached the client", path, k)
			}
		}
		return resp.Header.Get("X-WPGo-Cache"), resp.Header.Get("Cache-Control")
	}
	set(true)
	load(c, "/")
	if st, cc := load(c, "/"); st != "hit" || !strings.Contains(cc, "private") || strings.Contains(cc, "public") {
		t.Errorf("second signed-in request: cache %q, Cache-Control %q", st, cc)
	}
	if st, _ := load(http.DefaultClient, "/"); st == "hit" {
		t.Error("a visitor got the signed-in copy")
	}
	if _, cc := load(c, "/wp-admin/"); cc != noStoreCacheControl {
		t.Errorf("admin screen: %q", cc)
	}
	set(false)
	load(c, "/")
	if st, cc := load(c, "/"); st == "hit" || cc != noStoreCacheControl {
		t.Errorf("option off: cache %q, Cache-Control %q", st, cc)
	}
}
