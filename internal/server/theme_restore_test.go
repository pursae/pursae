package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Packages on a host without a lasting disk (#339, theme_restore.go, plugin_restore.go): an instance
// that starts with the database but an empty data directory installs the recorded packages again.

// newInstance starts another Server on srv's database with an empty data directory (and themes
// directory), as Vercel does when it starts one more instance.
func newInstance(t *testing.T, srv *Server) *Server {
	t.Helper()
	t.Setenv("PURSAE_THEMES_DIR", t.TempDir())
	cfg := srv.cfg
	cfg.UploadsDir = filepath.Join(t.TempDir(), "uploads")
	s2, err := New(context.Background(), cfg, srv.store.Pool)
	if err != nil {
		t.Fatal(err)
	}
	closeTestServer(t, s2)
	return s2
}

// forgetThemeFailure lets the next pass try slug again at once. activeTheme wakes the server's own
// restore loop; a pass of it that read the old record would mark the theme as failed again after
// forget, so this waits for that pass first.
func forgetThemeFailure(s *Server, slug string) {
	s.themeRestore.mu.Lock()
	defer s.themeRestore.mu.Unlock()
	s.themeRestore.forget(slug)
}

func themeRow(t *testing.T, srv *Server, slug string) (version, status, source, sha string) {
	t.Helper()
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT version, status, source, package_sha256 FROM themes WHERE slug = $1`, slug).
		Scan(&version, &status, &source, &sha); err != nil {
		t.Fatalf("themes row of %s: %v", slug, err)
	}
	return
}

func TestThemeRestoreOnNewInstance(t *testing.T) {
	base, c, srv, hub := managerThemeSite(t)
	ctx := context.Background()
	const slug = "mgr-journal"
	hub.addTheme(t, slug, "Manager Journal", "1.0.0", "blog", "public", false)
	if code, _, loc := get(t, c, libraryInstallLink(t, c, base, slug)); !strings.Contains(loc, "installed="+slug) {
		t.Fatalf("install: %d %s", code, loc)
	}
	if err := srv.switchTheme(ctx, slug); err != nil {
		t.Fatal(err)
	}
	// The install is recorded with its source and the checksum of the package installed; activating
	// keeps both.
	hub.mu.Lock()
	want := sha256Hex(hub.themeLib.list[0].zips["1.0.0"])
	hub.mu.Unlock()
	if v, status, source, sha := themeRow(t, srv, slug); v != "1.0.0" || status != "active" || source != themeSourceHub || sha != want {
		t.Fatalf("themes row: %s %s %s %s", v, status, source, sha)
	}
	// The Manager has moved on: the restore still takes the installed version, not the latest.
	hub.addTheme(t, slug, "Manager Journal", "1.1.0", "blog", "public", false)

	// A new instance: same database, no files. The active theme is back before the first request.
	s2 := newInstance(t, srv)
	th := themeBySlug(slug)
	if th == nil || th.Version != "1.0.0" || themePackageSource(th) != themeSourceHub {
		t.Fatalf("restored theme: %+v", th)
	}
	if got := s2.activeTheme().Slug; got != slug {
		t.Fatalf("active theme on the new instance: %s", got)
	}
	if _, err := os.Stat(filepath.Join(s2.themesDir(), slug, "theme.json")); err != nil {
		t.Fatalf("the files are not on the new instance's disk: %v", err)
	}
	if !slices.ContainsFunc(hub.requests(), func(r managerReq) bool { return r.Path == "/api/v1/themes/"+slug+"/download/1.0.0" }) {
		t.Error("the recorded version was not fetched")
	}
	if slices.Contains(hub.eventTypes(), "theme_update") {
		t.Error("a restore was counted as an update")
	}

	// Updated to 1.1.0 on another instance (its record says so): this instance follows.
	hub.mu.Lock()
	sha11 := sha256Hex(hub.themeLib.list[0].zips["1.1.0"])
	hub.mu.Unlock()
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE themes SET version = '1.1.0', package_sha256 = $2 WHERE slug = $1`, slug, sha11); err != nil {
		t.Fatal(err)
	}
	s2.restoreThemePackages(ctx, slug)
	if th := themeBySlug(slug); th == nil || th.Version != "1.1.0" {
		t.Fatalf("after another instance's update: %+v", th)
	}
	if n := s2.restoreThemePackages(ctx, slug); n != 0 {
		t.Fatalf("up to date, installed again: %d", n)
	}
	// Back to the 1.0.0 record for the rest of the test.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE themes SET version = '1.0.0', package_sha256 = $2 WHERE slug = $1`, slug, want); err != nil {
		t.Fatal(err)
	}

	// A package that does not have the recorded checksum is refused: the site does not switch to
	// it, the stylesheet stays, and the reason is shown instead of a silent fallback.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE themes SET package_sha256 = $2 WHERE slug = $1`, slug, strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	s3 := newInstance(t, srv)
	if themeBySlug(slug) != nil {
		t.Fatal("a package with another checksum was installed")
	}
	if got := s3.activeTheme().Slug; got != defaultTheme {
		t.Fatalf("fallback: %s", got)
	}
	if got := s3.settings.String("stylesheet"); got != slug {
		t.Fatalf("the theme choice was changed to %s", got)
	}
	fails := s3.themeLoadFailures()
	if len(fails) != 1 || fails[0].Slug != slug || !strings.Contains(fails[0].Reason, "checksum") {
		t.Fatalf("load failures: %+v", fails)
	}
	// Not asked again on every page view.
	if n := s3.restoreThemePackages(ctx, ""); n != 0 {
		t.Fatalf("retried at once: %d", n)
	}

	// The Manager no longer has the recorded version. Its current package is a different zip, so
	// the restore refuses it instead of installing it over the recorded digest.
	hub.mu.Lock()
	delete(hub.themeLib.list[0].zips, "1.0.0")
	hub.mu.Unlock()
	forgetThemeFailure(s3, slug)
	s3.restoreThemePackages(ctx, "")
	if themeBySlug(slug) != nil {
		t.Fatal("a fallback package with a different digest was installed")
	}
	fails = s3.themeLoadFailures()
	if len(fails) != 1 || fails[0].Slug != slug || !strings.Contains(fails[0].Reason, "digest") {
		t.Fatalf("fallback failure: %+v", fails)
	}
	if v, _, _, sha := themeRow(t, srv, slug); v != "1.0.0" || sha != strings.Repeat("0", 64) {
		t.Errorf("record changed by a refused fallback: %s %s", v, sha)
	}
	// The same bytes under the current listing (the stored digest matches) are installed.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE themes SET package_sha256 = $2 WHERE slug = $1`, slug, sha11); err != nil {
		t.Fatal(err)
	}
	forgetThemeFailure(s3, slug)
	s3.restoreThemePackages(ctx, "")
	if th := themeBySlug(slug); th == nil || th.Version != "1.1.0" {
		t.Fatalf("matching fallback: %+v", th)
	}
	if s3.activeTheme().Slug != slug || len(s3.themeLoadFailures()) != 0 {
		t.Error("the theme is not back, or its failure is still shown")
	}

	// An uploaded package cannot be fetched again: it is reported, with what to do.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE themes SET source = 'upload' WHERE slug = $1`, slug); err != nil {
		t.Fatal(err)
	}
	s4 := newInstance(t, srv)
	if s4.activeTheme().Slug != defaultTheme {
		t.Fatal("an uploaded theme came back from nowhere")
	}
	fails = s4.themeLoadFailures()
	if len(fails) != 1 || !strings.Contains(fails[0].Reason, "upload the package again") {
		t.Fatalf("upload failure: %+v", fails)
	}

}

// A theme installed before the source was recorded (no themes row source) is recorded from its
// .pursae-source file at start-up, and an active theme without any record is taken from the Manager.
func TestThemeRestoreWithoutRecord(t *testing.T) {
	base, c, srv, hub := managerThemeSite(t)
	ctx := context.Background()
	const slug = "mgr-folio"
	hub.addTheme(t, slug, "Manager Folio", "1.0.0", "portfolio", "public", false)
	if _, _, loc := get(t, c, libraryInstallLink(t, c, base, slug)); !strings.Contains(loc, "installed="+slug) {
		t.Fatalf("install: %s", loc)
	}
	if err := srv.switchTheme(ctx, slug); err != nil {
		t.Fatal(err)
	}
	// As a site installed before #339 has it.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE themes SET source = '', package_sha256 = '' WHERE slug = $1`, slug); err != nil {
		t.Fatal(err)
	}
	if have, err := srv.themeRecords(ctx); err != nil || len(have) != 0 {
		t.Fatalf("records: %v %v", have, err)
	} else {
		srv.backfillThemeRecords(ctx, have)
	}
	if _, _, source, sha := themeRow(t, srv, slug); source != themeSourceHub || sha != "" {
		t.Fatalf("backfilled row: %q %q", source, sha)
	}
	// Even without the backfill, the active theme comes from the Manager's listing.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE themes SET source = '' WHERE slug = $1`, slug); err != nil {
		t.Fatal(err)
	}
	s2 := newInstance(t, srv)
	if th := themeBySlug(slug); th == nil || th.Version != "1.0.0" {
		t.Fatalf("restored: %+v", th)
	}
	if s2.activeTheme().Slug != slug {
		t.Fatal("the active theme is not back")
	}
}

// A Manager plugin whose package is missing is fetched again (same version, signature and digest
// checked) when it is loaded; an uploaded one is reported with what to do.
func TestPluginRestoreOnNewInstance(t *testing.T) {
	base, c, srv, hub := managerSite(t)
	ctx := context.Background()
	const slug = "word-counter"
	hubInstallWordCounter(t, base, c)
	if _, ok := srv.plugins.rt.Plugin(slug); !ok {
		t.Fatal("word-counter is not loaded")
	}

	s2 := newInstance(t, srv)
	if _, ok := s2.plugins.rt.Plugin(slug); !ok {
		var why string
		_ = srv.store.Pool.QueryRow(ctx, `SELECT disabled_reason FROM plugins WHERE slug = $1`, slug).Scan(&why)
		t.Fatalf("not loaded on the new instance: %s", why)
	}
	if _, err := os.Stat(filepath.Join(s2.plugins.dir, slug+".zip")); err != nil {
		t.Fatalf("the package is not on the new instance's disk: %v", err)
	}
	if !slices.ContainsFunc(hub.requests(), func(r managerReq) bool { return r.Path == "/api/v1/plugins/"+slug+"/download/1.0.0" }) {
		t.Error("the installed version was not fetched")
	}

	// Another package than the one installed is refused.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE plugins SET signature = 'feed' WHERE slug = $1`, slug); err != nil {
		t.Fatal(err)
	}
	s3 := newInstance(t, srv)
	if _, ok := s3.plugins.rt.Plugin(slug); ok {
		t.Fatal("a package with another digest was loaded")
	}

	// An uploaded plugin cannot be fetched again.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE plugins SET source = 'upload' WHERE slug = $1`, slug); err != nil {
		t.Fatal(err)
	}
	s4 := newInstance(t, srv)
	if _, ok := s4.plugins.rt.Plugin(slug); ok {
		t.Fatal("an uploaded plugin came back from nowhere")
	}
	var why string
	_ = srv.store.Pool.QueryRow(ctx, `SELECT disabled_reason FROM plugins WHERE slug = $1`, slug).Scan(&why)
	if !strings.Contains(why, "upload it again") {
		t.Fatalf("reason: %q", why)
	}
}
