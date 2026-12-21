package server

import (
	"context"
	"net/http"
	"testing"
)

// Tag Manager containers and self-hosted Matomo are changed over the settings API only by a credential
// with unfiltered_html, like custom script code; the other services need only the settings scope.
func TestOptionsTagManagerNeedsUnfilteredHTML(t *testing.T) {
	base, _, srv := gooikeSite(t)
	ctx := context.Background()
	scoped, _, err := srv.createAppPassword(ctx, 1, "Settings agent", "", "settings")
	if err != nil {
		t.Fatal(err)
	}
	full, _, err := srv.createAppPassword(ctx, 1, "Full agent", "", appScopeFullAccess)
	if err != nil {
		t.Fatal(err)
	}
	post := func(pass, group, body string) int {
		t.Helper()
		code, _ := secBasic(t, http.MethodPost, base+"/wp-json/pursae/v1/options/"+group, "admin", pass, body)
		return code
	}
	script := func(service, id, enabled string) string {
		return `{"scripts":[{"id":"s-1","name":"x","category":"statistics","placement":"head","service":"` + service + `","service_id":"` + id + `","enabled":` + enabled + `}]}`
	}
	for _, tc := range []struct {
		name, pass, group, body string
		want                    int
	}{
		{"cookie: GA4", scoped, "cookie", script("ga4", "G-ABCDEF12", "true"), 200},
		{"cookie: GTM", scoped, "cookie", script("gtm", "GTM-ABCDEF1", "true"), 400},
		{"cookie: Matomo", scoped, "cookie", script("matomo", "stats.example.test/1", "true"), 400},
		{"cookie: GTM, full access", full, "cookie", script("gtm", "GTM-ABCDEF1", "false"), 200},
		{"cookie: unrelated field", scoped, "cookie", `{"notice_url":"/n"}`, 200},
		{"cookie: enable GTM", scoped, "cookie", script("gtm", "GTM-ABCDEF1", "true"), 400},
		{"cookie: other container", scoped, "cookie", script("gtm", "GTM-ZZZZZZ1", "false"), 400},
		{"pixel: Meta", scoped, "pixel", `{"platforms":{"meta":{"enabled":true,"ids":["123456789012345"]}}}`, 200},
		{"pixel: GTM", scoped, "pixel", `{"platforms":{"gtm":{"enabled":true,"ids":["GTM-ABCDEF1"]}}}`, 400},
		{"pixel: GTM, full access", full, "pixel", `{"platforms":{"gtm":{"enabled":true,"ids":["GTM-ABCDEF1"]}}}`, 200},
		{"pixel: other container", scoped, "pixel", `{"platforms":{"gtm":{"ids":["GTM-ZZZZZZ1"]}}}`, 400},
		{"pixel: show it to administrators", scoped, "pixel", `{"exclude_roles":[]}`, 400},
		{"pixel: unrelated field", scoped, "pixel", `{"debug":true}`, 200},
		{"pixel: switch GTM off", scoped, "pixel", `{"platforms":{"gtm":{"enabled":false}}}`, 200},
		{"pixel: switch GTM on again", scoped, "pixel", `{"platforms":{"gtm":{"enabled":true}}}`, 400},
	} {
		if got := post(tc.pass, tc.group, tc.body); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}
