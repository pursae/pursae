package sqlite

import (
	"context"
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
	rows, err := d.pool.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return nil, err
		}
		applied[v] = true
	}
	rows.Close()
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
		if err := d.execScript(ctx, string(sql), version); err != nil {
			return done, fmt.Errorf("sqlite migration %s: %w", version, err)
		}
		done = append(done, version)
	}
	return done, nil
}

// execScript runs a migration file and records it, in one BEGIN IMMEDIATE transaction.
func (d *DB) execScript(ctx context.Context, script, version string) error {
	conn, err := d.pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if strings.TrimSpace(stripComments(script)) != "" {
		if _, err := conn.ExecContext(ctx, script); err != nil {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
			return err
		}
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?1)`, version); err != nil {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		return err
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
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
