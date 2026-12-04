package dbtest

import (
	"context"
	"strings"
	"testing"

	"wpgo/internal/config"
	"wpgo/internal/db"
	"wpgo/internal/db/dbopen"
)

func TestDialect(t *testing.T) {
	for v, want := range map[string]dbopen.Dialect{
		"": dbopen.Postgres, "postgres": dbopen.Postgres, "PostgreSQL": dbopen.Postgres, "pg": dbopen.Postgres,
		"sqlite": dbopen.SQLite, " SQLite ": dbopen.SQLite,
	} {
		t.Setenv(DialectEnv, v)
		if got := Dialect(); got != want {
			t.Errorf("%s=%q: %v, want %v", DialectEnv, v, got, want)
		}
	}
	t.Setenv(DialectEnv, "mysql")
	defer func() {
		if recover() == nil {
			t.Error("an unknown dialect did not panic")
		}
	}()
	Dialect()
}

// TestFreshSQLite: on SQLite Fresh needs no environment, migrates, and points PURSAE_TEST_DB at the
// file for the test, so a second Open reaches the same database.
func TestFreshSQLite(t *testing.T) {
	t.Setenv(DialectEnv, "sqlite")
	t.Setenv(config.EnvName("TEST_DB"), "")
	t.Setenv(config.EnvName("TEST_ADMIN_DB"), "")
	d, u := Fresh(t)
	if !strings.HasPrefix(u, "sqlite://") || config.Env("TEST_DB") != u {
		t.Fatalf("url %q, PURSAE_TEST_DB %q", u, config.Env("TEST_DB"))
	}
	ctx := context.Background()
	if n, err := db.Pending(ctx, d); err != nil || n != 0 {
		t.Fatalf("Pending = %d, %v", n, err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('dbtest_probe', '"x"')`); err != nil {
		t.Fatal(err)
	}
	var v string
	if err := Open(t, u).QueryRow(ctx, `SELECT value #>> '{}' FROM settings WHERE key = 'dbtest_probe'`).Scan(&v); err != nil || v != "x" {
		t.Fatalf("second handle: %q, %v", v, err)
	}
}
