package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The catalog: what tables, columns and relations the database holds, and how big it is. Code
// outside internal/db asks these helpers, never pg_class / information_schema / pg_* SQL of its own
// (the dialect lint, plan §8.2 rule 3); the SQLite adapter answers from sqlite_schema and pragmas
// (Aşama 3.8).
//
// Every helper reads the site's schema "public" unless it says otherwise, as the queries it replaced did.

// Reader is what the catalog helpers need: a pool, a connection or a transaction.
type Reader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Tables lists the base tables of the public schema, sorted by name.
func Tables(ctx context.Context, q Reader) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Column is one column of a public table.
type Column struct {
	Table, Name string
	Generated   bool // GENERATED ALWAYS (a stored expression or an identity): never written directly
	Serial      bool // fed by a sequence (a nextval default or an identity)
}

// Columns lists the columns of every public table (views included), by table and position.
func Columns(ctx context.Context, q Reader) ([]Column, error) {
	rows, err := q.Query(ctx, `SELECT table_name, column_name,
			is_generated = 'ALWAYS' OR COALESCE(identity_generation, '') = 'ALWAYS',
			COALESCE(column_default, '') LIKE 'nextval(%' OR is_identity = 'YES'
		FROM information_schema.columns WHERE table_schema = 'public'
		ORDER BY table_name, ordinal_position`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Column, error) {
		var c Column
		err := r.Scan(&c.Table, &c.Name, &c.Generated, &c.Serial)
		return c, err
	})
}

// TextColumn is a text-like column (text, varchar, char, json, jsonb) of a public base table.
type TextColumn struct {
	Table, Name, Type string // Type as information_schema names it ("text", "character varying", "jsonb", …)
}

// TextColumns lists the text-like columns of the public base tables that are neither generated nor
// part of the primary key, by table and position.
func TextColumns(ctx context.Context, q Reader) ([]TextColumn, error) {
	rows, err := q.Query(ctx, `SELECT c.table_name, c.column_name, c.data_type
		FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name AND t.table_type = 'BASE TABLE'
		WHERE c.table_schema = 'public' AND c.is_generated = 'NEVER'
		  AND c.data_type IN ('text', 'character varying', 'character', 'json', 'jsonb')
		  AND NOT EXISTS (
			SELECT 1 FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
			WHERE i.indisprimary AND i.indrelid = (quote_ident(c.table_schema) || '.' || quote_ident(c.table_name))::regclass
			  AND a.attname = c.column_name)
		ORDER BY c.table_name, c.ordinal_position`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TextColumn, error) {
		var c TextColumn
		err := r.Scan(&c.Table, &c.Name, &c.Type)
		return c, err
	})
}

// ForeignKey is a foreign key between public tables, described by its first column.
type ForeignKey struct {
	Name              string
	Child, Col        string // the referencing table and (first) column
	Parent, ParentCol string // the referenced table and (first) column
	OnDelete          byte   // 'a' no action, 'r' restrict, 'c' cascade, 'n' set null, 'd' set default
	Nullable          bool   // the referencing column takes NULL
	Composite         bool   // more than one column
}

// ForeignKeys lists the foreign keys of the public tables, by child table and name.
func ForeignKeys(ctx context.Context, q Reader) ([]ForeignKey, error) {
	rows, err := q.Query(ctx, `SELECT con.conname, cl.relname, a.attname, pcl.relname, pa.attname, con.confdeltype::text,
			NOT a.attnotnull, array_length(con.conkey, 1) > 1
		FROM pg_constraint con
		JOIN pg_class cl ON cl.oid = con.conrelid JOIN pg_namespace n ON n.oid = cl.relnamespace
		JOIN pg_class pcl ON pcl.oid = con.confrelid
		JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = con.conkey[1]
		JOIN pg_attribute pa ON pa.attrelid = con.confrelid AND pa.attnum = con.confkey[1]
		WHERE con.contype = 'f' AND n.nspname = 'public' ORDER BY 2, 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ForeignKey, error) {
		var fk ForeignKey
		var rule string
		err := r.Scan(&fk.Name, &fk.Child, &fk.Col, &fk.Parent, &fk.ParentCol, &rule, &fk.Nullable, &fk.Composite)
		if rule != "" {
			fk.OnDelete = rule[0]
		}
		return fk, err
	})
}

// ConstraintDef returns the definition of constraint name on public table table, as
// "ALTER TABLE … ADD CONSTRAINT name <def>" takes it back.
func ConstraintDef(ctx context.Context, q Reader, table, name string) (string, error) {
	var def string
	err := q.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = $1 AND conrelid = $2::regclass`,
		name, pgx.Identifier{"public", table}.Sanitize()).Scan(&def)
	return def, err
}

// RelationExists reports whether the table, view or index name exists. name may be schema
// qualified ("public.users_login_ci"); unqualified, the search path decides.
func RelationExists(ctx context.Context, q Reader, name string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&ok)
	return ok, err
}

// ResetSerial moves the sequence behind the serial or identity column table.col (public schema)
// past the column's largest value, so the next generated id clears the rows a restore wrote. On an
// empty table the next id is 1.
func ResetSerial(ctx context.Context, q Querier, table, col string) error {
	qt, qc := pgx.Identifier{"public", table}.Sanitize(), pgx.Identifier{col}.Sanitize()
	_, err := q.Exec(ctx, `SELECT setval(pg_get_serial_sequence($1, $2), GREATEST(COALESCE((SELECT MAX(`+qc+`) FROM `+qt+`), 0), 1), (SELECT MAX(`+qc+`) FROM `+qt+`) IS NOT NULL)`, qt, col)
	return err
}

// RaiseSerial makes the next id the serial column table.col generates larger than min: it moves the
// sequence to min when it stands below it, and leaves it alone otherwise (or when the column has no
// sequence). table is resolved through the search path, as an unqualified name.
func RaiseSerial(ctx context.Context, q Querier, table, col string, min int64) error {
	var seq string
	if err := q.QueryRow(ctx, `SELECT coalesce(pg_get_serial_sequence($1, $2), '')`, table, col).Scan(&seq); err != nil {
		return err
	}
	if seq == "" {
		return nil
	}
	// seq is pg_get_serial_sequence's answer, already a quoted, qualified name.
	_, err := q.Exec(ctx, `SELECT setval($1::regclass, $2) WHERE $2 > (SELECT last_value FROM `+seq+`)`, seq, min)
	return err
}

// ServerInfo describes the database server and the site's database.
type ServerInfo struct {
	Product     string // "PostgreSQL"
	Version     string // the short version ("17.2")
	VersionFull string // the server's own description (PostgreSQL: version())
	Database    string // the database name
	Bytes       int64  // the database's size on disk
}

// Server reads ServerInfo.
func Server(ctx context.Context, q Reader) (ServerInfo, error) {
	i := ServerInfo{Product: "PostgreSQL"}
	err := q.QueryRow(ctx, `SELECT current_setting('server_version'), version(), current_database(), pg_database_size(current_database())`).
		Scan(&i.Version, &i.VersionFull, &i.Database, &i.Bytes)
	return i, err
}

// TableStat is the size and estimated row count of one table.
type TableStat struct {
	Name  string
	Bytes int64 // table, indexes and TOAST
	Rows  int64 // the planner's estimate, 0 when unknown
}

// TableStats lists the base tables of schema whose names start with prefix ("" for all), with their
// sizes, by name. schema "" means the connection's current schema (a theme-preview sandbox reads
// its own).
func TableStats(ctx context.Context, q Reader, schema, prefix string) ([]TableStat, error) {
	rows, err := q.Query(ctx, `SELECT c.relname, pg_total_relation_size(c.oid), greatest(c.reltuples, 0)::bigint
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind = 'r' AND n.nspname = COALESCE(NULLIF($1, ''), current_schema()) AND starts_with(c.relname, $2)
		ORDER BY 1`, schema, prefix)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TableStat, error) {
		var t TableStat
		err := r.Scan(&t.Name, &t.Bytes, &t.Rows)
		return t, err
	})
}

// TablesSize is the total size on disk of the named tables (search path), indexes and TOAST included.
func TablesSize(ctx context.Context, q Reader, tables []string) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(pg_total_relation_size(quote_ident(t)::regclass)), 0)::bigint FROM unnest($1::text[]) t`, tables).Scan(&n)
	return n, err
}

// SchemaExists reports whether the schema name exists (theme preview sandboxes; PostgreSQL only).
func SchemaExists(ctx context.Context, q Reader, name string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, name).Scan(&ok)
	return ok, err
}

// SchemasWithPrefix lists the schemas whose names start with prefix.
func SchemasWithPrefix(ctx context.Context, q Reader, prefix string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT nspname FROM pg_namespace WHERE starts_with(nspname, $1)`, prefix)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// PrettySize formats a byte count the way PostgreSQL's pg_size_pretty does ("8192 bytes", "12 kB",
// "1234 MB"): a unit is used while the number stays under 10240 (bytes) or 20480 (larger units),
// halves round away from zero.
func PrettySize(size int64) string {
	units := []struct {
		name  string
		limit uint64
		round bool
		bits  uint
	}{
		{"bytes", 10 * 1024, false, 0},
		{"kB", 20*1024 - 1, true, 10},
		{"MB", 20*1024 - 1, true, 20},
		{"GB", 20*1024 - 1, true, 30},
		{"TB", 20*1024 - 1, true, 40},
		{"PB", 20*1024 - 1, true, 50},
	}
	b2i := func(b bool) uint {
		if b {
			return 1
		}
		return 0
	}
	for i, u := range units {
		abs := uint64(size)
		if size < 0 {
			abs = uint64(-size)
		}
		if i == len(units)-1 || abs < u.limit {
			if u.round {
				if size < 0 {
					size = (size - 1) / 2
				} else {
					size = (size + 1) / 2
				}
			}
			return fmt.Sprintf("%d %s", size, u.name)
		}
		next := units[i+1]
		bits := next.bits - u.bits - b2i(next.round) + b2i(u.round)
		size /= int64(1) << bits
	}
	return ""
}

// ServerVersion is the database server's short version ("17.2"), without the size query of Server.
func ServerVersion(ctx context.Context, q Reader) (string, error) {
	var v string
	err := q.QueryRow(ctx, `SHOW server_version`).Scan(&v)
	return v, err
}
