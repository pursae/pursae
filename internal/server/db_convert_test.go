package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wpgo/internal/db/sqlite"
)

func TestSQLiteURLPathAndRedaction(t *testing.T) {
	for raw, want := range map[string]string{
		"sqlite:///var/lib/p/site.db": "/var/lib/p/site.db",
		"sqlite://./data/site.db":     "data/site.db",
		"sqlite:data/site.db":         "data/site.db",
		"SQLITE://a%20b.db":           "a b.db",
	} {
		if p, ok, err := sqliteURLPath(raw); err != nil || !ok || p != filepath.Clean(want) {
			t.Errorf("sqliteURLPath(%q) = %q, %v, %v", raw, p, ok, err)
		}
	}
	for _, raw := range []string{"sqlite://", "sqlite:///x.db?mode=ro", "sqlite:///dir/"} {
		if _, _, err := sqliteURLPath(raw); err == nil {
			t.Errorf("sqliteURLPath(%q) accepted", raw)
		}
	}
	if _, ok, _ := sqliteURLPath("postgres://a/b"); ok {
		t.Error("postgres URL taken for SQLite")
	}
	for raw, secret := range map[string]string{
		"postgres://u:s3cret@h:5432/db":          "s3cret",
		"host=h user=u password=s3cret dbname=x": "s3cret",
		"host=h password='se cret' dbname=x":     "se cret",
	} {
		if r := redactDBURL(raw); strings.Contains(r, secret) {
			t.Errorf("redactDBURL(%q) = %q", raw, r)
		}
	}
	if !sameDatabase("postgres://a:b@h:5432/x", "postgres://c@H:5432/x?sslmode=disable") || sameDatabase("postgres://h/x", "postgres://h/y") {
		t.Error("sameDatabase on PostgreSQL URLs")
	}
	if !sameDatabase("sqlite://./a.db", "sqlite:a.db") || sameDatabase("sqlite:a.db", "sqlite:b.db") {
		t.Error("sameDatabase on SQLite URLs")
	}
}

// TestDBConvertBothWays converts a PostgreSQL site to SQLite and back: every table arrives with the
// same rows (options included: it is the same site), the source is never written, a target that
// holds a site needs --force, and a SQLite target outside the served directories is created 0600.
func TestDBConvertBothWays(t *testing.T) {
	ctx := context.Background()
	pg1, pgURL := bmgrTestPGURL(t)
	if _, err := pg1.Exec(ctx, bmgrTestFixture+`INSERT INTO settings (key, value) VALUES
		('auth_secret', '"the-secret"'), ('siteurl', '"https://old.test"'), ('blogname', '"Blog"')`); err != nil {
		t.Fatal(err)
	}
	// maintenance_subscribers belongs to the plugin (not a migration): the target lacks it at first.
	if err := maintEnsureTableOn(ctx, pg1); err != nil {
		t.Fatal(err)
	}
	if _, err := pg1.Exec(ctx, `INSERT INTO maintenance_subscribers (email, consent) VALUES ('m@x.test', true)`); err != nil {
		t.Fatal(err)
	}
	before := bmgrTestExport(t, pg1)

	dir := t.TempDir()
	served := filepath.Join(dir, "uploads")
	if _, err := dbConvert(ctx, pg1, pgURL, "sqlite://"+filepath.Join(served, "x.db"), []string{served}, convertOpts{}); err == nil || !strings.Contains(err.Error(), "web root") {
		t.Errorf("a target inside the uploads directory: %v", err)
	}
	if _, err := dbConvert(ctx, pg1, pgURL, pgURL, nil, convertOpts{}); err == nil {
		t.Error("converting a database onto itself was accepted")
	}

	liteURL := "sqlite://" + filepath.Join(dir, "db", "site.db")
	counts, err := dbConvert(ctx, pg1, pgURL, liteURL, []string{served}, convertOpts{Log: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	checkCounts := func(counts []convertCount) {
		t.Helper()
		seen := map[string]bool{}
		for _, c := range counts {
			seen[c.Table] = true
			if c.Source != c.Target {
				t.Errorf("%s: %d rows in the source, %d in the target", c.Table, c.Source, c.Target)
			}
		}
		for _, tbl := range []string{"posts", "users", "settings", "goo_coupons", "maintenance_subscribers", "sessions", "jobs"} {
			if !seen[tbl] {
				t.Errorf("table %s not converted", tbl)
			}
		}
	}
	checkCounts(counts)
	for p, want := range map[string]os.FileMode{filepath.Join(dir, "db", "site.db"): 0o600, filepath.Join(dir, "db"): 0o700} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %v", p, fi.Mode().Perm(), err, want)
		}
	}
	bmgrTestCompare(t, "source untouched", before, bmgrTestExport(t, pg1))

	lite, err := sqlite.Open(ctx, filepath.Join(dir, "db", "site.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer lite.Close()
	var secret string
	if err := lite.QueryRow(ctx, `SELECT value::text FROM settings WHERE key = 'auth_secret'`).Scan(&secret); err != nil || secret != `"the-secret"` {
		t.Errorf("auth_secret on SQLite = %s, %v", secret, err)
	}

	if _, err := dbConvert(ctx, pg1, pgURL, liteURL, nil, convertOpts{}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("a target holding a site without --force: %v", err)
	}
	if counts, err = dbConvert(ctx, pg1, pgURL, liteURL, nil, convertOpts{Force: true}); err != nil {
		t.Fatal(err)
	}
	checkCounts(counts)

	// And back to PostgreSQL.
	pg2, pg2URL := bmgrTestPGURL(t)
	counts, err = dbConvert(ctx, lite, liteURL, pg2URL, nil, convertOpts{})
	if err != nil {
		t.Fatal(err)
	}
	checkCounts(counts)
	after := bmgrTestExport(t, pg2)
	// The options a backup restore keeps are this site's own; a conversion moves them too.
	for k, v := range map[string]string{"auth_secret": "the-secret", "siteurl": "https://old.test"} {
		var got string
		if err := pg2.QueryRow(ctx, `SELECT value #>> '{}' FROM settings WHERE key = $1`, k).Scan(&got); err != nil || got != v {
			t.Errorf("setting %s on the converted PostgreSQL = %q, %v", k, got, err)
		}
	}
	bmgrTestCompare(t, "PostgreSQL → SQLite → PostgreSQL by db convert", before, after)
	var id int64
	if err := pg2.QueryRow(ctx, `INSERT INTO media (file_path, mime_type) VALUES ('n.png', 'image/png') RETURNING id`).Scan(&id); err != nil || id != 121 {
		t.Errorf("next media id on the converted PostgreSQL = %d, %v; want 121", id, err)
	}
}
