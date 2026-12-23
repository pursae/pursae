package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"wpgo/internal/config"
	"wpgo/internal/gocdn/s3fake"
)

// recoveryCommands are the `pursae backup …` lines of "Disaster recovery on a new server" in the docs, with
// name in place of <name>.
func recoveryCommands(t *testing.T, name string) [][]string {
	t.Helper()
	b, err := os.ReadFile("../../docs/developer/operations/backups.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sec, ok := strings.Cut(string(b), "### Disaster recovery on a new server")
	if !ok {
		t.Fatal("the section is gone from the docs")
	}
	sec, _, _ = strings.Cut(sec, "\n## ")
	var out [][]string
	for _, m := range regexp.MustCompile(`(?m)^pursae (backup [^#\n]+)`).FindAllStringSubmatch(sec, -1) {
		out = append(out, strings.Fields(strings.ReplaceAll(m[1], "<name>", name)))
	}
	if len(out) < 2 {
		t.Fatalf("commands in the docs: %q", out)
	}
	return out
}

// The recovery steps of the docs, literally, on a server without a site: an empty database, an empty data
// folder, the bucket. The running server then serves the restored site instead of the installer.
func TestBackupDisasterRecovery(t *testing.T) {
	const access, secret, pass = "AKIAPURSAETEST", "s3cr3t-Key/With+Chars-0123456789", "correct horse battery staple"
	fake := s3fake.New(access, secret, "eu-central-1", "site-backups")
	defer fake.Close()
	for k, v := range map[string]string{"S3_ENDPOINT": fake.URL, "S3_REGION": "eu-central-1", "S3_BUCKET": "site-backups", "S3_ACCESS_KEY": access,
		"S3_SECRET_KEY": secret, "S3_PATH_STYLE": "1", "PASSPHRASE": pass, "S3_ALLOW_PRIVATE": "1"} {
		t.Setenv("PURSAE_BACKUP_"+k, v)
	}
	cfgOf := func(s *Server) config.Config {
		return config.Config{DatabaseURL: config.Env("TEST_DB"), SiteURL: s.cfg.SiteURL, UploadsDir: s.cfg.UploadsDir, WebDir: s.cfg.WebDir, HubURL: "off"}
	}
	run := func(cfg config.Config, args ...string) string {
		t.Helper()
		code, out, errOut := runOpsCLI(t, cfg, args...)
		if code != 0 {
			t.Fatalf("pursae %s: %d\n%s\n%s", strings.Join(args, " "), code, out, errOut)
		}
		return out + errOut
	}

	// The site that is lost.
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{"blogname": "The lost site", bmgrOptSchedule: "daily"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.UploadsDir, "lost.txt"), []byte("found"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := run(cfgOf(srv), "backup", "create", "--porcelain")
	name := strings.TrimSpace(strings.Split(out, "\n")[0])
	run(cfgOf(srv), "backup", "remote", "push", name)
	oldURL := ts.URL

	// The new server.
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	ts2, c2, srv2 := newTestServer(t, false)
	if code, _, loc := get(t, c2, ts2.URL+"/"); code != http.StatusFound || !strings.Contains(loc, "install") {
		t.Fatalf("before: %d %s", code, loc)
	}
	for _, args := range recoveryCommands(t, strings.TrimSuffix(name, ".zip")) {
		out = run(cfgOf(srv2), args...)
	}
	if strings.Contains(out, "WARNING") || !strings.Contains(out, "Success: Restored") {
		t.Errorf("restore says:\n%s", out)
	}
	if err := srv2.settings.Load(ctx); err != nil { // main's server hears of it from the database
		t.Fatal(err)
	}
	if srv2.settings.String("home") != ts2.URL || srv2.settings.String("siteurl") != ts2.URL {
		t.Errorf("address: %q", srv2.settings.String("home"))
	}
	if code, body, _ := get(t, c2, ts2.URL+"/"); code != http.StatusOK || !strings.Contains(body, "The lost site") || strings.Contains(body, oldURL) {
		t.Errorf("front page: %d, old address in it: %v", code, strings.Contains(body, oldURL))
	}
	if code, _, loc := post(t, c2, ts2.URL+"/wp-login", url.Values{"log": {"admin"}, "pwd": {"correct horse"}}); code != http.StatusFound || !strings.Contains(loc, "wp-admin") {
		t.Errorf("login with the old password: %d %s", code, loc)
	}
	if b, err := os.ReadFile(filepath.Join(srv2.cfg.UploadsDir, "lost.txt")); err != nil || string(b) != "found" {
		t.Errorf("uploads: %q %v", b, err)
	}
	if !srv2.bmgrOn() || srv2.bmgrSchedule().Freq != "daily" || srv2.bmgrNextRun(ctx).IsZero() {
		t.Errorf("the backup schedule did not come back: %+v", srv2.bmgrSchedule())
	}

	// Without PURSAE_SITE_URL the site keeps its address; without the users nobody could log in.
	_, _, srv3 := newTestServer(t, false)
	cfg := cfgOf(srv3)
	cfg.SiteURL, cfg.SiteURLFromRequest = "http://localhost:8080", true
	if code, out, errOut := runOpsCLI(t, cfg, "backup", "restore", name, "--parts=content", "--yes"); code == 0 || !strings.Contains(errOut, "restore the users part too") {
		t.Errorf("content only on an empty server: %d %s %s", code, out, errOut)
	}
	run(cfg, "backup", "restore", name, "--yes")
	_ = srv3.settings.Load(ctx)
	if got := srv3.settings.String("home"); got != oldURL {
		t.Errorf("address without PURSAE_SITE_URL: %q, want %q", got, oldURL)
	}
}

// A restore that replaces the users ends the session of the page that follows it: the page still learns
// how it went, and only that.
func TestRestoreStatusSignedOut(t *testing.T) {
	ts, c, srv := newTestServer(t, false)
	installAndLogin(t, ts, c)
	if err := srv.bmgrPluginAction(context.Background(), "activate"); err != nil {
		t.Fatal(err)
	}
	status := func(client *http.Client, id string) (int, string, string) {
		t.Helper()
		return get(t, client, ts.URL+"/wp-admin/admin?page=backup-manager&action=status&job="+id)
	}
	anon := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	j, err := srv.bmgrStart("restore")
	if err != nil {
		t.Fatal(err)
	}
	srv.bmgrLog(j, "a line about /srv/secret-folder")
	code, body, _ := status(anon, j.ID)
	var got map[string]any
	if json.Unmarshal([]byte(body), &got) != nil || code != http.StatusOK || got["state"] != "running" || got["signed_out"] != true || strings.Contains(body, "secret-folder") {
		t.Errorf("signed out: %d %s", code, body)
	}
	srv.bmgrFinish(j, os.ErrPermission)
	if _, body, _ = status(anon, j.ID); !strings.Contains(body, `"state":"error"`) || strings.Contains(body, "permission") {
		t.Errorf("failed restore, signed out: %s", body)
	}
	if _, body, _ = status(c, j.ID); !strings.Contains(body, "secret-folder") || strings.Contains(body, "signed_out") {
		t.Errorf("administrator: %s", body)
	}
	// Any other ID, any other job and any other action get the login screen.
	b, err := srv.bmgrStart("backup")
	if err != nil {
		t.Fatal(err)
	}
	srv.bmgrFinish(b, nil)
	for _, u := range []string{"&action=status&job=" + b.ID, "&action=status&job=00", "&action=status", "&job=" + j.ID} {
		if code, _, loc := get(t, anon, ts.URL+"/wp-admin/admin?page=backup-manager"+u); code != http.StatusFound || !strings.Contains(loc, "wp-login") {
			t.Errorf("%s: %d %s", u, code, loc)
		}
	}
}

// A backup without the site's media says so, and the command line does not work on another folder than
// the server.
func TestBackupMissingMedia(t *testing.T) {
	ts, c, srv := newTestServer(t, false)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO media(slug, file_path, mime_type) VALUES ('a', '2026/01/a.jpg', 'image/jpeg'), ('b', '2026/01/b.jpg', 'image/jpeg')`); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DatabaseURL: config.Env("TEST_DB"), UploadsDir: srv.cfg.UploadsDir, WebDir: srv.cfg.WebDir, HubURL: "off"}
	code, out, errOut := runOpsCLI(t, cfg, "backup", "create", "--parts=media")
	if code != 0 || strings.Contains(out, "Success") || !strings.Contains(out+errOut, "NO media files") {
		t.Errorf("no file at all: %d\n%s\n%s", code, out, errOut)
	}
	if err := os.MkdirAll(filepath.Join(srv.cfg.UploadsDir, "2026/01"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.cfg.UploadsDir, "2026/01/a.jpg"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runOpsCLI(t, cfg, "backup", "create", "--parts=media")
	if code != 0 || !strings.Contains(out, "Success: Backup written") || !strings.Contains(out+errOut, "1 of the 2 files") {
		t.Errorf("one file: %d\n%s\n%s", code, out, errOut)
	}

	srv.recordUploadsDir(ctx)
	other := cfg
	other.UploadsDir = t.TempDir()
	for _, args := range [][]string{{"backup", "create"}, {"media", "import", "x.jpg"}} {
		if code, out, errOut := runOpsCLI(t, other, args...); code == 0 || !strings.Contains(errOut, srv.cfg.UploadsDir) || !strings.Contains(errOut, "PURSAE_UPLOADS_DIR") {
			t.Errorf("%v in another folder: %d %s %s", args, code, out, errOut)
		}
	}
	t.Setenv("PURSAE_UPLOADS_DIR", other.UploadsDir) // said out loud: it is meant
	if code, _, errOut := runOpsCLI(t, other, "backup", "create", "--parts=settings"); code != 0 {
		t.Errorf("explicit folder: %d %s", code, errOut)
	}
	// The path belongs to this machine, not to the site.
	for _, l := range [][]string{bmgrKeepSettings, bmgrKeepNewSite, bmgrNoExportSettings} {
		if !contains(l, uploadsDirSetting) {
			t.Errorf("%s is missing from %v", uploadsDirSetting, l)
		}
	}
}

// A site whose language came without its pack (a restore on a new server) downloads it, and the Updates
// screen does not call it up to date.
func TestMissingLanguagePack(t *testing.T) {
	ts, c, srv := newTestServer(t, false)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	hits := make(chan string, 20)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case hits <- r.URL.Path:
		default:
		}
		http.NotFound(w, r)
	}))
	defer api.Close()
	srv.cfg.TranslationsAPI = api.URL
	if _, body, _ := get(t, c, ts.URL+"/wp-admin/update-core"); !strings.Contains(body, "Your translations are all up to date.") {
		t.Error("English site: not up to date")
	}
	srv.fetchMissingLanguages(ctx)
	if err := srv.settings.Set(ctx, map[string]any{"WPLANG": "tr_TR"}); err != nil {
		t.Fatal(err)
	}
	if got := srv.missingLanguages(ctx); len(got) != 1 || got[0] != "tr_TR" {
		t.Fatalf("missing: %v", got)
	}
	_, body, _ := get(t, c, ts.URL+"/wp-admin/update-core")
	if strings.Contains(body, "Your translations are all up to date.") || !strings.Contains(body, "do-translation-upgrade") || !strings.Contains(body, "Türkçe") {
		t.Error("Updates does not name the missing pack")
	}
	if len(hits) != 0 {
		t.Fatal("something was downloaded before the server looked")
	}
	srv.langRetryAt = time.Time{}
	srv.fetchMissingLanguages(ctx)
	select {
	case <-hits:
	case <-time.After(10 * time.Second):
		t.Error("no download was tried")
	}
	if !srv.langRetryAt.After(time.Now().Add(time.Hour)) {
		t.Errorf("next try: %v", srv.langRetryAt)
	}
}

// "cron event run" right after a backup makes another one; a stray call of the action does not.
func TestScheduledBackupOnDemand(t *testing.T) {
	ts, c, srv := newTestServer(t, false)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{bmgrOptSchedule: "daily", bmgrOptCats: []string{"settings"}}); err != nil {
		t.Fatal(err)
	}
	if err := srv.bmgrSyncSchedule(ctx, true); err != nil {
		t.Fatal(err)
	}
	for i, step := range []struct {
		status string
		want   int
	}{{"queued", 1}, {"queued", 1}, {"running", 2}} {
		if _, err := srv.store.Pool.Exec(ctx, `UPDATE jobs SET status = $2 WHERE name = $1`, bmgrScheduleJob, step.status); err != nil {
			t.Fatal(err)
		}
		if err := srv.bmgrScheduledRun(ctx); err != nil {
			t.Fatal(err)
		}
		if n := len(srv.bmgrList()); n != step.want {
			t.Errorf("run %d (%s): %d archives, want %d", i+1, step.status, n, step.want)
		}
	}
}
