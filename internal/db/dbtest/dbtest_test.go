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

// TestExecSQLiteTrigger: a trigger made past the translator fires on the pool's own statements.
func TestExecSQLiteTrigger(t *testing.T) {
	t.Setenv(DialectEnv, "sqlite")
	d, _ := Fresh(t)
	ctx := context.Background()
	ExecSQLite(t, d, `CREATE TRIGGER dbtest_fail BEFORE INSERT ON settings FOR EACH ROW WHEN NEW.key = 'dbtest_bad'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	if _, err := d.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('dbtest_bad', '1')`); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("trigger did not fire: %v", err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('dbtest_good', '1')`); err != nil {
		t.Fatal(err)
	}
	ExecSQLite(t, d, `DROP TRIGGER dbtest_fail`)
	if _, err := d.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('dbtest_bad', '1')`); err != nil {
		t.Fatalf("after DROP TRIGGER: %v", err)
	}
}

// TestWithoutSQLiteTrigger: inside fn the trigger does not fire; afterwards it is back and fires.
func TestWithoutSQLiteTrigger(t *testing.T) {
	t.Setenv(DialectEnv, "sqlite")
	d, _ := Fresh(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `INSERT INTO posts (type, slug, title, status) VALUES ('post', 'p', 'P', 'publish')`); err != nil {
		t.Fatal(err)
	}
	old := func() bool {
		var ok bool
		if err := d.QueryRow(ctx, `SELECT updated_at < now() - interval '300 days' FROM posts WHERE slug = 'p'`).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	backdate := func() {
		if _, err := d.Exec(ctx, `UPDATE posts SET updated_at = now() - interval '400 days' WHERE slug = 'p'`); err != nil {
			t.Fatal(err)
		}
	}
	backdate()
	if old() {
		t.Fatal("posts_updated_at did not fire: the test shows nothing")
	}
	WithoutSQLiteTrigger(t, d, "posts_updated_at", backdate)
	if !old() {
		t.Fatal("the backdated updated_at was overwritten while the trigger was dropped")
	}
	backdate()
	if old() {
		t.Fatal("posts_updated_at is not back")
	}
}
