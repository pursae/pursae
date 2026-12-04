package sqlite

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// AppliedMigrations lists schema_migrations in order; none when the table does not exist yet (a
// new file). dbopen.Migrate compares it before and after Migrate to report what was applied.
func (d *DB) AppliedMigrations(ctx context.Context) ([]string, error) {
	var n int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`).Scan(&n); err != nil || n == 0 {
		return nil, err
	}
	rows, err := d.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
