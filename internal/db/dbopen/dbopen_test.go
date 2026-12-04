package dbopen

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"wpgo/internal/config"
	"wpgo/internal/db"
)

func TestSQLitePath(t *testing.T) {
	for _, c := range []struct{ url, want string }{
		{"sqlite:///var/lib/pursae/site.db", "/var/lib/pursae/site.db"},
		{"sqlite://./data/site.db", "data/site.db"},
		{"sqlite://./site.db", "site.db"},
		{"sqlite://data/site.db", "data/site.db"},
		{"sqlite:data/site.db", "data/site.db"},
		{"sqlite:/abs/site.db", "/abs/site.db"},
		{"SQLITE:///x/site.db", "/x/site.db"},
		{"sqlite:///tmp/my%20site.db", "/tmp/my site.db"},
		{"sqlite://../up/site.db", "../up/site.db"},
		{"sqlite:///C:/pursae/site.db", filepath.Clean("C:/pursae/site.db")},
	} {
		got, err := SQLitePath(c.url)
		if want := filepath.FromSlash(c.want); err != nil || got != want { // the path in the OS's form (\ on Windows)
			t.Errorf("SQLitePath(%q) = %q, %v; want %q", c.url, got, err, want)
		}
	}
	for _, bad := range []string{
		"sqlite://", "sqlite:", "sqlite:///", "sqlite://./", "sqlite:///tmp/dir/",
		"sqlite:///x.db?mode=ro", "sqlite:///x.db#f", "sqlite://:memory:", "sqlite:file:x.db",
		"sqlite:///bad%zz.db", "postgres://u:p@h/db",
	} {
		if got, err := SQLitePath(bad); err == nil {
			t.Errorf("SQLitePath(%q) = %q, want an error", bad, got)
		} else if strings.Contains(err.Error(), "p@") {
			t.Errorf("SQLitePath(%q): the error shows the password: %v", bad, err)
		}
	}
}

func TestDialectOf(t *testing.T) {
	for url, want := range map[string]Dialect{
		"postgres://wpgo:wpgo@localhost:5432/wpgo?sslmode=disable": Postgres,
		"postgresql://localhost/wpgo":                              Postgres,
		"host=localhost dbname=wpgo":                               Postgres,
		"":                                                         Postgres,
		"sqlite:///x.db":                                           SQLite,
		"Sqlite://./x.db":                                          SQLite,
		"sqlitex://x":                                              Postgres,
	} {
		if got := DialectOf(url); got != want {
			t.Errorf("DialectOf(%q) = %v, want %v", url, got, want)
		}
	}
}

// TestOpenMigrateSQLite opens a new SQLite file through a sqlite:// URL, migrates it, and checks what
// cmd/wpgo and the CLI rely on afterwards: nothing pending, the schema guard passes, a second
// Migrate applies nothing, and Close closes the file.
func TestOpenMigrateSQLite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "site.db")
	d, err := Open(ctx, "sqlite://"+path)
	if err != nil {
		t.Fatal(err)
	}
	if Of(d) != SQLite {
		t.Fatalf("Of = %v", Of(d))
	}
	applied, err := Migrate(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	versions, err := db.Versions()
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != len(versions) {
		t.Fatalf("applied %d migrations, the binary has %d", len(applied), len(versions))
	}
	if n, err := db.Pending(ctx, d); err != nil || n != 0 {
		t.Fatalf("Pending = %d, %v", n, err)
	}
	if _, err := db.GuardSchema(ctx, d, "0.0.1"); err != nil {
		t.Fatalf("GuardSchema: %v", err)
	}
	if again, err := Migrate(ctx, d); err != nil || len(again) != 0 {
		t.Fatalf("second Migrate = %v, %v", again, err)
	}
	Close(d)
	if err := d.Ping(ctx); err == nil {
		t.Fatal("Ping after Close succeeded")
	}
	Close(nil) // no-op
}

func TestOpenPostgres(t *testing.T) {
	// The admin database always exists; PURSAE_TEST_DB is created by the tests that use it.
	url := config.Env("TEST_ADMIN_DB")
	if url == "" {
		t.Skip("PURSAE_TEST_ADMIN_DB not set")
	}
	ctx := context.Background()
	d, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer Close(d)
	if Of(d) != Postgres || db.PgxPool(d) == nil {
		t.Fatalf("Open(%s) is not PostgreSQL: %T", DialectOf(url), d)
	}
	if err := d.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestConnectRefusesSQLite(t *testing.T) {
	if _, err := db.Connect(context.Background(), "sqlite:///x.db"); err == nil || !strings.Contains(err.Error(), "SQLite") {
		t.Fatalf("db.Connect(sqlite:) = %v", err)
	}
}
