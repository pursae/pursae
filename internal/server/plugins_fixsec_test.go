package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"wpgo/internal/plugins"
)

// A permission revoked (or granted) on another replica is applied by the sync loop, not only
// after a restart.
func TestPluginSyncAppliesPermissionChanges(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	installDemo(t, srv)
	ctx := context.Background()
	pending := map[string]string{}
	if p, _ := srv.plugins.rt.Plugin("shortcode-demo"); !p.HasPermission(plugins.PermStorage) {
		t.Fatal("demo loaded without storage")
	}
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE plugins SET permissions = '["options:read"]' WHERE slug = 'shortcode-demo'`)
	srv.syncPluginsOnce(ctx, pending)
	srv.syncPluginsOnce(ctx, pending)
	p, ok := srv.plugins.rt.Plugin("shortcode-demo")
	if !ok {
		t.Fatal("unloaded instead of reloaded")
	}
	if got := p.Permissions(); len(got) != 1 || got[0] != "options:read" {
		t.Fatalf("permissions after revoke elsewhere: %v", got)
	}
	// Steady state: no reload loop.
	srv.syncPluginsOnce(ctx, pending)
	srv.syncPluginsOnce(ctx, pending)
	if again, _ := srv.plugins.rt.Plugin("shortcode-demo"); again != p {
		t.Fatal("reloaded although nothing changed")
	}
}

// Activating, replacing or deleting a plugin takes seconds on a small server (its code is compiled),
// and its row and the runtime differ meanwhile: the sync loop must not undo the change halfway.
func TestPluginSyncLeavesChangesInProgressAlone(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	installDemo(t, srv)
	ctx := context.Background()
	const slug = "shortcode-demo"
	pending := map[string]string{}
	// during runs change while the sync loop ticks far more often than it ever does.
	during := func(name string, change func() error) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- change() }()
		for ticks := 0; ; ticks++ {
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if ticks < 2 {
					t.Errorf("%s: the sync loop ran %d times meanwhile, want 2 or more", name, ticks)
				}
				return
			default:
				srv.syncPluginsOnce(ctx, pending)
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
	running := func(name, version string) {
		t.Helper()
		if p, ok := srv.plugins.rt.Plugin(slug); !ok || p.Manifest().Version != version {
			t.Errorf("%s: version %s is not running", name, version)
		}
		var reason string
		if err := srv.store.Pool.QueryRow(ctx, `SELECT disabled_reason FROM plugins WHERE slug = $1 AND status = 'active'`, slug).Scan(&reason); err != nil || reason != "" {
			t.Errorf("%s: row after the change: reason %q, %v", name, reason, err)
		}
	}
	pass, _ := mcpTestAgent(t, ts.URL, c, "Plugins full", nil)
	call := func(action string) func() error {
		return func() error {
			if code, out := fscCall(t, ts.URL, pass, http.MethodPost, "/pursae/v1/plugins/"+slug+"/"+action, map[string]any{}); code != http.StatusOK {
				return fmt.Errorf("%d %v", code, out)
			}
			return nil
		}
	}
	if err := call("deactivate")(); err != nil {
		t.Fatal(err)
	}
	during("activate", call("activate"))
	old, ok := srv.plugins.rt.Plugin(slug)
	if !ok {
		t.Fatal("not running after the activation")
	}
	version := old.Manifest().Version
	running("activate", version)

	// A new version of the active plugin.
	data := demoPackage(t)
	pkg, err := plugins.LoadPackage(bytes.NewReader(data), int64(len(data)), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	manifest := bytes.Replace(pkg.ManifestJSON, []byte(`"`+version+`"`), []byte(`"9.0.0"`), 1)
	extras := map[string][]byte{}
	for k, v := range pkg.Assets {
		extras["assets/"+strings.TrimPrefix(k, "assets/")] = v
	}
	var buf bytes.Buffer
	if err := plugins.WritePackage(&buf, manifest, pkg.Wasm, extras, nil); err != nil {
		t.Fatal(err)
	}
	during("replace", func() error {
		_, _, err := srv.installAndReload(ctx, buf.Bytes(), pluginSourceUpload, slug, true)
		return err
	})
	running("replace", "9.0.0")

	// Once the change is done the loop follows the database again.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE plugins SET status = 'inactive' WHERE slug = $1`, slug); err != nil {
		t.Fatal(err)
	}
	srv.syncPluginsOnce(ctx, pending)
	srv.syncPluginsOnce(ctx, pending)
	if _, ok := srv.plugins.rt.Plugin(slug); ok {
		t.Error("a plugin deactivated on another instance still runs")
	}
}

func TestPluginStorageQuota(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	installDemo(t, srv)
	ctx := context.Background()
	h := &pluginHost{s: srv}
	oldKeys, oldBytes := pluginStorageMaxKeys, pluginStorageMaxBytes
	t.Cleanup(func() { pluginStorageMaxKeys, pluginStorageMaxBytes = oldKeys, oldBytes })
	pluginStorageMaxKeys, pluginStorageMaxBytes = 3, 1000
	for _, k := range []string{"a", "b", "c"} {
		if err := h.StorageSet(ctx, "shortcode-demo", k, "v"); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.StorageSet(ctx, "shortcode-demo", "d", "v"); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("4th key: %v", err)
	}
	if err := h.StorageSet(ctx, "shortcode-demo", "a", "updated"); err != nil {
		t.Fatalf("overwriting an existing key at the key limit: %v", err)
	}
	if err := h.StorageSet(ctx, "shortcode-demo", "b", strings.Repeat("x", 1000)); err == nil || !strings.Contains(err.Error(), "MiB") {
		t.Fatalf("over the size limit: %v", err)
	}
}

func TestPluginKeysOperatorLock(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := srv.changeTrustedKeys(ctx, "add", plugins.EncodeKey(pub), "pre-lock", ""); err != nil {
		t.Fatal(err)
	}
	_, page, _ := get(t, c, ts.URL+"/wp-admin/plugin-keys")
	nonce := ""
	if i := strings.Index(page, `name="_wpnonce" value="`); i >= 0 {
		nonce = page[i+len(`name="_wpnonce" value="`):]
		nonce = nonce[:strings.Index(nonce, `"`)]
	}
	before := len(srv.plugins.trusted())
	t.Setenv("PURSAE_PLUGIN_KEYS", "locked")
	srv.applySiteKeys()
	if got := len(srv.plugins.trusted()); got != before-1 {
		t.Errorf("an admin-added key is still trusted under the lock: %d -> %d", before, got)
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := srv.changeTrustedKeys(ctx, "add", plugins.EncodeKey(other), "", ""); err == nil {
		t.Fatal("key added while locked")
	}
	_, body, _ := get(t, c, ts.URL+"/wp-admin/plugin-keys")
	if strings.Contains(body, "Trust a new key") || !strings.Contains(body, "managed by the server operator") {
		t.Error("locked screen still offers to add keys")
	}
	code, _, loc := post(t, c, ts.URL+"/wp-admin/plugin-keys", url.Values{"_wpnonce": {nonce}, "action": {"add"}, "key": {plugins.EncodeKey(other)}})
	if code != 302 || !strings.Contains(loc, "error=") {
		t.Errorf("POST while locked: %d %s", code, loc)
	}
	t.Setenv("PURSAE_PLUGIN_KEYS", "")
	t.Setenv("PURSAE_PLUGIN_KEYS_LOCKED", "true")
	if !pluginKeysLocked() {
		t.Error("PURSAE_PLUGIN_KEYS_LOCKED=true not honoured")
	}
	t.Setenv("PURSAE_PLUGIN_KEYS_LOCKED", "")
	if pluginKeysLocked() {
		t.Error("locked by default")
	}
}

// Transients and options count against the same per-plugin quota as storage, and one option value
// is capped.
func TestPluginQuotaCoversTransientsAndOptions(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	installDemo(t, srv)
	ctx := context.Background()
	h := &pluginHost{s: srv}
	oldKeys, oldBytes := pluginStorageMaxKeys, pluginStorageMaxBytes
	t.Cleanup(func() { pluginStorageMaxKeys, pluginStorageMaxBytes = oldKeys, oldBytes })
	pluginStorageMaxKeys, pluginStorageMaxBytes = 3, 1<<30
	if err := h.StorageSet(ctx, "shortcode-demo", "a", "v"); err != nil {
		t.Fatal(err)
	}
	if err := h.TransientSet(ctx, "shortcode-demo", "t1", json.RawMessage(`"v"`), 0); err != nil {
		t.Fatal(err)
	}
	if err := h.UpdateOption(ctx, "shortcode-demo", "shortcode_demo_o1", "v"); err != nil {
		t.Fatal(err)
	}
	if err := h.TransientSet(ctx, "shortcode-demo", "t2", json.RawMessage(`"v"`), 0); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("4th key as a transient: %v", err)
	}
	if err := h.UpdateOption(ctx, "shortcode-demo", "shortcode_demo_o2", "v"); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("4th key as an option: %v", err)
	}
	if err := h.TransientSet(ctx, "shortcode-demo", "t1", json.RawMessage(`"w"`), 0); err != nil {
		t.Fatalf("overwriting a transient at the limit: %v", err)
	}
	pluginStorageMaxKeys = 100
	if err := h.UpdateOption(ctx, "shortcode-demo", "shortcode_demo_big", strings.Repeat("x", 2<<20)); err == nil {
		t.Fatal("a 2 MiB option was accepted")
	}
}
