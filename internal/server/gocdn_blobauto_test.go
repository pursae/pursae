package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wpgo/internal/gocdn/blobfake"
)

// The Deploy with Vercel button connects a public Blob store, so Vercel sets BLOB_READ_WRITE_TOKEN
// and nothing else: Pursae CDN must then be on and send uploads to the store without a setting
// saved by hand or PURSAE_CDN_SETTINGS (gocdnBlobDefaults), and stay the admin's to change.
func TestGoCDNVercelBlobDefaultsFromToken(t *testing.T) {
	gocdnOffloadInline = true
	gocdnAllowPrivate.Store(true) // the fake store listens on 127.0.0.1
	t.Cleanup(func() {
		gocdnOffloadInline = false
		gocdnAllowPrivate.Store(false)
	})
	f := blobfake.New("teststore", true)
	t.Cleanup(f.Close)
	gocdnBlobAPI, gocdnBlobContent = f.API(), f.ContentBase()
	t.Cleanup(func() { gocdnBlobAPI, gocdnBlobContent = "", "" })
	t.Setenv(gocdnEnv, "")
	t.Setenv(gocdnBlobTokenEnv, f.Token)
	t.Setenv(gocdnBlobStoreEnv, "")

	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	s := &gocdnTestSite{t: t, ts: ts, c: c, srv: srv}
	_, s.rest, _ = get(t, c, ts.URL+"/wp-admin/admin-ajax?action=rest-nonce")

	if !srv.gocdnOn() {
		t.Fatal("Pursae CDN is off although a Blob store is connected")
	}
	st := srv.gocdnLoad()
	if st.Provider != gocdnBlobProvider || !st.PublicRead || !st.RemoveLocal || st.Bucket != "teststore" || !srv.gocdnConfigured(st) {
		t.Fatalf("settings: provider %q public %v remove-local %v bucket %q configured %v",
			st.Provider, st.PublicRead, st.RemoveLocal, st.Bucket, srv.gocdnConfigured(st))
	}

	att := s.upload("Auto Blob.jpg", gocdnTestImage(400, 300, "jpeg"))
	src := att["source_url"].(string)
	rel := src[strings.Index(src, "/wp-content/uploads/")+len("/wp-content/uploads/"):]
	if f.Object("wp-content/uploads/"+rel) == nil {
		t.Fatalf("%s not in the store (have %v)", rel, f.Keys())
	}
	_, view, _ := s.restJSON(http.MethodGet, "/wp-json/wp/v2/media/"+itoa64(int64(att["id"].(float64))), nil)
	if want := f.ContentBase() + "/wp-content/uploads/" + rel; view["source_url"] != want {
		t.Errorf("source_url %v, want %s", view["source_url"], want)
	}
	if _, err := os.Stat(filepath.Join(srv.cfg.UploadsDir, filepath.FromSlash(rel))); !os.IsNotExist(err) {
		t.Errorf("local copy kept: %v", err)
	}

	_, page, _ := get(t, c, ts.URL+"/wp-admin/gocdn")
	if !strings.Contains(page, "A Vercel Blob store is connected") || strings.Contains(page, f.Token) || len(gocdnLocked()) != 0 {
		t.Fatal("the Storage screen does not say the Blob store is used, shows the token, or locks fields")
	}

	// Saving the Storage screen keeps the Blob store (the token stays in the environment) and the
	// removal of local copies; the notice goes, the admin now owns the settings.
	if code, loc := s.configureBlob(nil); code != http.StatusFound || !strings.Contains(loc, "gocdn-msg") {
		t.Fatalf("save: %d %s", code, loc)
	}
	if st := srv.gocdnLoad(); st.Provider != gocdnBlobProvider || !st.RemoveLocal || st.SecretKey != "" || !srv.gocdnOn() {
		t.Fatalf("after a save: provider %q remove-local %v secret saved %v on %v", st.Provider, st.RemoveLocal, st.SecretKey != "", srv.gocdnOn())
	}
	if _, page, _ = get(t, c, ts.URL+"/wp-admin/gocdn"); strings.Contains(page, "A Vercel Blob store is connected") {
		t.Fatal("the default notice stays after the settings were saved")
	}

	// The admin can turn it off, unlike a PURSAE_CDN_SETTINGS "active": true.
	if err := srv.gocdnDeactivate(context.Background()); err != nil || srv.gocdnOn() {
		t.Fatalf("deactivate: %v, on %v", err, srv.gocdnOn())
	}

	if len(f.Errors) != 0 {
		t.Fatalf("protocol problems: %v", f.Errors)
	}
}

// Settings saved before a Blob store was connected (an S3 bucket set up on the Storage screen) are
// kept: connecting a store does not move a site's media behind the admin's back.
func TestGoCDNVercelBlobKeepsSavedStorage(t *testing.T) {
	s := gocdnSite(t)
	s.configure(nil)
	f := blobfake.New("teststore", true)
	t.Cleanup(f.Close)
	t.Setenv(gocdnEnv, "")
	t.Setenv(gocdnBlobTokenEnv, f.Token)
	if st := s.srv.gocdnLoad(); st.Provider != "minio" || st.Bucket != "media" || s.srv.gocdnBlobByDefault() {
		t.Fatalf("saved storage replaced: provider %q bucket %q", st.Provider, st.Bucket)
	}
}

// PURSAE_CDN_SETTINGS decides alone, and without a token nothing changes.
func TestGoCDNVercelBlobDefaultsNeedTokenOnly(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	t.Setenv(gocdnBlobTokenEnv, "")
	t.Setenv(gocdnBlobStoreEnv, "")
	t.Setenv(gocdnEnv, "")
	if srv.gocdnOn() || srv.gocdnLoad().Provider == gocdnBlobProvider {
		t.Fatal("Blob defaults apply without BLOB_READ_WRITE_TOKEN")
	}
	t.Setenv(gocdnBlobTokenEnv, "vercel_blob_rw_teststore_x")
	t.Setenv(gocdnEnv, `{"provider":"r2"}`)
	if srv.gocdnOn() || srv.gocdnLoad().Provider != "r2" {
		t.Fatal("Blob defaults apply although PURSAE_CDN_SETTINGS is set")
	}
}
