// Package dbtest gives tests a fresh, migrated site database on the dialect PURSAE_TEST_DIALECT
// names (plan for #285, Aşama 3.7):
//
//   - postgres (the default): PURSAE_TEST_DB is dropped and created again through
//     PURSAE_TEST_ADMIN_DB (an existing database), as the integration tests always did; without
//     both variables the test is skipped, so `go test ./...` on a machine without PostgreSQL (the
//     race and Windows CI jobs) runs only the unit tests.
//   - sqlite: a new database file in the test's temporary directory; nothing else is needed. For
//     the duration of the test PURSAE_TEST_DB is set to that file's sqlite:// URL, so a test that
//     opens the database a second time (the CLI tests: config.Env("TEST_DB")) reaches the same one.
//
// make test-pg and make test-sqlite run the suite in one dialect; make test runs both.
package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/config"
	"wpgo/internal/db"
	"wpgo/internal/db/dbopen"
	"wpgo/internal/db/sqlite"
)

// DialectEnv selects the dialect of the integration tests.
const DialectEnv = "PURSAE_TEST_DIALECT"

// Dialect is the dialect the integration tests run on: sqlite when PURSAE_TEST_DIALECT says so,
// postgres otherwise (unset, empty or "postgres"). Another value panics: a typo must not quietly
// run the suite on the other database.
func Dialect() dbopen.Dialect {
	switch v := strings.ToLower(strings.TrimSpace(os.Getenv(DialectEnv))); v {
	case "", "postgres", "postgresql", "pg":
		return dbopen.Postgres
	case "sqlite":
		return dbopen.SQLite
	default:
		panic(fmt.Sprintf("%s=%q: want sqlite or postgres", DialectEnv, v))
	}
}

// SQLite reports whether the tests run on SQLite.
func SQLite() bool { return Dialect() == dbopen.SQLite }

// RequirePostgres skips a test that only makes sense on PostgreSQL (pg_dump, schemas, LISTEN, pgx
// pool settings) when the suite runs on SQLite.
func RequirePostgres(t testing.TB) {
	t.Helper()
	if SQLite() {
		t.Skip("PostgreSQL only (" + DialectEnv + "=sqlite)")
	}
}

// Empty recreates the test database without migrating it and returns its URL (for code that opens
// it itself: the CLI, cmd/wpgo). See the package comment for each dialect.
func Empty(t testing.TB) string {
	t.Helper()
	if SQLite() {
		path := filepath.Join(t.TempDir(), "site.db")
		u := "sqlite://" + filepath.ToSlash(path)
		t.Setenv(config.EnvName("TEST_DB"), u)
		return u
	}
	adminURL, testURL := config.Env("TEST_ADMIN_DB"), config.Env("TEST_DB")
	if adminURL == "" || testURL == "" {
		t.Skip("PURSAE_TEST_ADMIN_DB / PURSAE_TEST_DB not set")
	}
	ctx := context.Background()
	u, err := url.Parse(testURL)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(u.Path, "/")
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS `+pgx.Identifier{name}.Sanitize()+` WITH (FORCE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	return testURL
}

// Open opens the database at url (from Empty) and closes it when the test ends.
func Open(t testing.TB, url string) db.DB {
	t.Helper()
	d, err := dbopen.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dbopen.Close(d) })
	return d
}

// Fresh is Empty, Open and the migrations of the dialect: a new, migrated site database, closed
// when the test ends. Its URL is returned too.
func Fresh(t testing.TB) (db.DB, string) {
	t.Helper()
	u := Empty(t)
	d := Open(t, u)
	if _, err := dbopen.Migrate(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return d, u
}

// ExecSQLite runs SQLite statements on d's file through a connection of its own, past the PostgreSQL
// translator: for test fixtures only SQLite can express, such as a trigger (CREATE TRIGGER … BEGIN
// … END, which the translator does not take). The schema change is seen by d's connections. d must
// be a SQLite database (dbopen.Of).
func ExecSQLite(t testing.TB, d db.DB, stmts string) {
	t.Helper()
	sd, ok := d.(*sqlite.DB)
	if !ok {
		t.Fatalf("dbtest.ExecSQLite: %T is not a SQLite database", d)
	}
	raw, err := sql.Open("sqlite", sqlite.DSN(sd.Path()))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.ExecContext(context.Background(), stmts); err != nil {
		t.Fatalf("dbtest.ExecSQLite: %v", err)
	}
}

// WithoutSQLiteTrigger runs fn with the SQLite trigger name dropped, then puts it back as it was
// (its CREATE TRIGGER text from sqlite_schema): SQLite has no ALTER TABLE … DISABLE TRIGGER. For
// fixtures that must write what the trigger would overwrite, such as a backdated updated_at.
func WithoutSQLiteTrigger(t testing.TB, d db.DB, name string, fn func()) {
	t.Helper()
	sd, ok := d.(*sqlite.DB)
	if !ok {
		t.Fatalf("dbtest.WithoutSQLiteTrigger: %T is not a SQLite database", d)
	}
	raw, err := sql.Open("sqlite", sqlite.DSN(sd.Path()))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	ctx := context.Background()
	var def string
	if err := raw.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema WHERE type = 'trigger' AND name = ?`, name).Scan(&def); err != nil {
		t.Fatalf("dbtest.WithoutSQLiteTrigger %s: %v", name, err)
	}
	if _, err := raw.ExecContext(ctx, `DROP TRIGGER `+name); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := raw.ExecContext(ctx, def); err != nil {
			t.Fatalf("dbtest.WithoutSQLiteTrigger: restoring %s: %v", name, err)
		}
	}()
	fn()
}
