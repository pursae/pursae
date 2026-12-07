package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"wpgo/internal/db"
)

// Migrate applies the SQLite migrations (db.SQLiteMigrationFS) the database has not applied yet,
// each in its own write transaction, recorded in schema_migrations as PostgreSQL's are. The files
// are SQLite SQL and run as written (not through Translate).
func Migrate(ctx context.Context, d *DB) error {
	// A binary below the floor a newer one recorded must not touch the schema, as on PostgreSQL
	// (db.Migrate, schema_guard.go).
	if _, err := db.GuardSchema(ctx, d, db.BinaryVersion); err != nil {
		return err
	}
	applied, err := migrateFS(ctx, d, db.SQLiteMigrationFS, "migrations_sqlite")
	if len(applied) > 0 {
		slog.Info("sqlite: applied migrations", "count", len(applied), "first", applied[0], "last", applied[len(applied)-1])
	}
	if err != nil {
		return err
	}
	// schema_meta as PostgreSQL's Migrate keeps it: the schema guard (db.GuardSchema) and db.Pending
	// then work on this database unchanged, through the translator.
	if err := db.RecordMigrationMeta(ctx, d); err != nil {
		return fmt.Errorf("schema_meta: %w", err)
	}
	return nil
}

func migrateFS(ctx context.Context, d *DB, fsys fs.FS, dir string) ([]string, error) {
	if _, err := d.pool.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT (now()))`); err != nil {
		return nil, err
	}
	names, err := fs.Glob(fsys, dir+"/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	applied := map[string]bool{}
	if err := eachRow(ctx, d.pool, `SELECT version FROM schema_migrations`, nil, func(rows *sql.Rows) error {
		var v string
		if err := rows.Scan(&v); err != nil {
			return err
		}
		applied[v] = true
		return nil
	}); err != nil {
		return nil, err
	}
	var done []string
	for _, n := range names {
		version := strings.TrimSuffix(n[strings.LastIndexByte(n, '/')+1:], ".sql")
		if applied[version] {
			continue
		}
		sql, err := fs.ReadFile(fsys, n)
		if err != nil {
			return done, err
		}
		ran, err := d.execScript(ctx, string(sql), version)
		if err != nil {
			return done, fmt.Errorf("sqlite migration %s: %w", version, err)
		}
		if ran {
			done = append(done, version)
		}
	}
	return done, nil
}

// execScript runs a migration file and records it, in one BEGIN IMMEDIATE transaction. The
// applied list migrateFS read came before the write lock: another process (a second instance
// starting on the same file) may have applied this version since, so it is checked again under the
// lock, and ran is false when it already was.
func (d *DB) execScript(ctx context.Context, script, version string) (ran bool, err error) {
	conn, err := d.pool.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return false, err
	}
	rollback := func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK") }
	var n int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version = ?1`, version).Scan(&n); err != nil {
		rollback()
		return false, err
	}
	if n > 0 {
		rollback()
		return false, nil
	}
	if strings.TrimSpace(stripComments(script)) != "" {
		if _, err := conn.ExecContext(ctx, script); err != nil {
			rollback()
			return false, err
		}
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?1)`, version); err != nil {
		rollback()
		return false, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return false, err
	}
	return true, nil
}

func stripComments(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}
