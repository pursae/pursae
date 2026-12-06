package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/gocdn/s3fake"
)

func TestGoCDNEnvActiveParse(t *testing.T) {
	for _, c := range []struct {
		env  string
		want bool
	}{
		{"", false},
		{`{"bucket":"media"}`, false},
		{`{"active":false}`, false},
		{`{"active":"true"}`, false}, // a JSON true only
		{`{"active":true,"bucket":"media"}`, true},
		{`{"active":true`, false}, // invalid JSON
	} {
		t.Setenv(gocdnEnv, c.env)
		if got := gocdnEnvActive(); got != c.want {
			t.Errorf("%s: %v, want %v", c.env, got, c.want)
		}
	}
}

// TestGoCDNEnvActive: a deployment without a persistent disk (Cloudflare Containers) names the bucket
// and "active": true in PURSAE_CDN_SETTINGS. The plugin is on from the first upload without anyone
// activating it, uploads leave the local disk, are answered from the bucket, and the admin cannot
// deactivate it.
func TestGoCDNEnvActive(t *testing.T) {
	gocdnOffloadInline = true
	gocdnAllowPrivate.Store(true)
	t.Cleanup(func() {
		gocdnOffloadInline = false
		gocdnAllowPrivate.Store(false)
	})
	fake := s3fake.New(gocdnTestKey, gocdnTestSecret, "auto", "media")
	t.Cleanup(fake.Close)
	env, _ := json.Marshal(map[string]any{"active": true, "provider": "minio", "endpoint": fake.URL, "region": "auto", "bucket": "media",
		"access-key-id": gocdnTestKey, "secret-access-key": gocdnTestSecret, "use-path-style": true,
		"copy-to-s3": true, "remove-local-file": true, "local-delivery": "proxy"})
	t.Setenv(gocdnEnv, string(env))

	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	if !srv.gocdnOn() {
		t.Fatal("PURSAE_CDN_SETTINGS with \"active\": true does not turn Pursae CDN on")
	}
	s := &gocdnTestSite{t: t, ts: ts, c: c, srv: srv, fake: fake}
	_, s.rest, _ = get(t, c, ts.URL+"/wp-admin/admin-ajax?action=rest-nonce")

	att := s.upload("env-active.png", gocdnTestImage(200, 100, "png"))
	rel := gocdnRelOfURL(att["source_url"].(string))
	obj := fake.Object("media", "wp-content/uploads/"+rel)
	if obj == nil {
		t.Fatal("the upload is not in the bucket")
	}
	if p := srv.gocdnLocalPath(rel); p != "" {
		if _, err := os.Stat(p); err == nil {
			t.Error("the local copy is kept although remove-local-file is on")
		}
	}
	resp := doGet(t, gocdnAnon(), ts.URL+"/wp-content/uploads/"+rel, nil)
	if body := readAll(resp); resp.StatusCode != http.StatusOK || !bytes.Equal(body, obj.Body) {
		t.Fatalf("the file is not answered from the bucket: %d", resp.StatusCode)
	}

	if err := srv.gocdnDeactivate(context.Background()); !errors.Is(err, errGoCDNEnvActive) || !srv.gocdnOn() {
		t.Fatalf("deactivated although PURSAE_CDN_SETTINGS keeps it on: %v", err)
	}
	_, page, _ := get(t, c, ts.URL+"/wp-admin/plugins")
	m := regexp.MustCompile(`href="(/wp-admin/plugins\?action=deactivate&amp;plugin=gocdn[^"]*)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no Deactivate link for Pursae CDN on the Plugins screen: it does not show as active")
	}
	code, _, loc := get(t, c, ts.URL+html.UnescapeString(m[1])+"&gocdn-confirm=1")
	if code != http.StatusFound || !strings.Contains(loc, "error=") || !srv.gocdnOn() {
		t.Fatalf("Plugins › Deactivate: %d %s, on %v", code, loc, srv.gocdnOn())
	}
}
