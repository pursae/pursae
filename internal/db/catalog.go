package db

import (
	"context"
	"fmt"
	"slices"
	"strings"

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

// CatalogSource is implemented by a database, connection or transaction whose catalog is not
// PostgreSQL's (the SQLite adapter answers from sqlite_schema and pragmas). Every helper below asks
// it first and keeps its PostgreSQL SQL for everything else; internal/db never imports the adapter.
type CatalogSource interface {
	Catalog() Catalog
}

// Catalog is the dialect side of the helpers in this file, for a database that is not PostgreSQL.
// Each method answers what the helper of the same name answers.
type Catalog interface {
	Dialect() string // "sqlite"
	Tables(ctx context.Context) ([]string, error)
	Columns(ctx context.Context) ([]Column, error)
	TextColumns(ctx context.Context) ([]TextColumn, error)
	ForeignKeys(ctx context.Context) ([]ForeignKey, error)
	ConstraintDef(ctx context.Context, table, name string) (string, error)
	RelationExists(ctx context.Context, name string) (bool, error)
	ResetSerial(ctx context.Context, table, col string) error
	RaiseSerial(ctx context.Context, table, col string, min int64) error
	Server(ctx context.Context) (ServerInfo, error)
	TableStats(ctx context.Context, schema, prefix string) ([]TableStat, error)
	TablesSize(ctx context.Context, tables []string) (int64, error)
	ServerVersion(ctx context.Context) (string, error)

	// RowJSON is the SQL expression that renders a row of table (aliased alias in the FROM) as
	// the JSON text PostgreSQL's to_jsonb(row) gives: booleans as true/false, json columns as JSON,
	// times as RFC 3339, bytea as "\\x…" hex. Backups are written in this one form on every dialect.
	RowJSON(ctx context.Context, table, alias string) (string, error)
	// InsertJSON inserts rows, a JSON array of objects in RowJSON's form keyed by column name,
	// into cols of table; a missing key writes NULL. Rows whose key column is in skipKeys are left
	// out (settings: this site's own options).
	InsertJSON(ctx context.Context, table string, cols []string, rows string, skipKeys []string) (int64, error)
	// UpsertJSON is InsertJSON replacing the cols of a row that exists already (the same value in
	// the unique column key) instead of failing on it.
	UpsertJSON(ctx context.Context, table, key string, cols []string, rows string) (int64, error)
	// DeferForeignKeys postpones foreign key checks to the end of the current transaction.
	DeferForeignKeys(ctx context.Context) error
	// ForeignKeyViolations lists the rows that break a foreign key now ("child.rowid → parent").
	ForeignKeyViolations(ctx context.Context) ([]string, error)
	// KeepLinks lets the rows of child keep their col values across a delete and re-insert of
	// parent in the current transaction, which a foreign key ON DELETE SET NULL / SET DEFAULT would
	// otherwise reset (PostgreSQL drops such a key for the duration; SQLite cannot). It saves the
	// links and lifts child's update triggers (an updated_at trigger would stamp every relinked row);
	// restore puts back each link whose parent row exists again, then the triggers.
	KeepLinks(ctx context.Context, child, col, parent, parentCol string) (restore func(context.Context) error, err error)
}

// CatalogOf returns q's Catalog, nil on PostgreSQL. Code with a dialect-specific path (a restore
// that cannot alter constraints on SQLite) asks it; the helpers below ask it themselves.
func CatalogOf(q any) Catalog { return catalogOf(q) }

// catalogOf returns q's Catalog when q is not PostgreSQL.
func catalogOf(q any) Catalog {
	if c, ok := q.(CatalogSource); ok {
		return c.Catalog()
	}
	return nil
}

// Dialect names the database q runs on: "postgres" or "sqlite".
func Dialect(q any) string {
	if c := catalogOf(q); c != nil {
		return c.Dialect()
	}
	return "postgres"
}

// IsSQLite reports whether q runs on SQLite.
func IsSQLite(q any) bool { return Dialect(q) == "sqlite" }

// RowJSONSQL is the SQL expression that renders a row of public table table, aliased alias, as
// JSON text (PostgreSQL: to_jsonb(alias)::text). See Catalog.RowJSON.
func RowJSONSQL(ctx context.Context, q Reader, table, alias string) (string, error) {
	if c := catalogOf(q); c != nil {
		return c.RowJSON(ctx, table, alias)
	}
	return `to_jsonb(` + alias + `)::text`, nil
}

// InsertJSONRows inserts rows (a JSON array of objects as RowJSONSQL renders them) into the cols
// of public table table, as jsonb_populate_recordset reads them; rows whose "key" is one of skipKeys
// are left out when skipKeys is non-nil. A JSON null for a jsonb column that is NOT NULL is the value
// null, not a missing one: the row it was rendered from held it. See Catalog.InsertJSON.
func InsertJSONRows(ctx context.Context, q Querier, table string, cols []string, rows string, skipKeys []string) (int64, error) {
	if c := catalogOf(q); c != nil {
		return c.InsertJSON(ctx, table, cols, rows, skipKeys)
	}
	stmt, err := insertJSONStmt(ctx, q, table, cols)
	if err != nil {
		return 0, err
	}
	args := []any{rows}
	if skipKeys != nil {
		stmt += ` WHERE r.key <> ALL($2::text[])`
		args = append(args, skipKeys)
	}
	tag, err := q.Exec(ctx, stmt, args...)
	return tag.RowsAffected(), err
}

// insertJSONStmt is the PostgreSQL INSERT of a JSON array ($1) of rows into cols of table.
func insertJSONStmt(ctx context.Context, q Querier, table string, cols []string) (string, error) {
	qt := pgx.Identifier{"public", table}.Sanitize()
	// jsonb_populate_recordset turns a JSON null into SQL NULL, which these columns refuse.
	rows, err := q.Query(ctx, `SELECT attname::text FROM pg_attribute
		WHERE attrelid = to_regclass($1) AND attnum > 0 AND NOT attisdropped AND attnotnull AND atttypid = 'jsonb'::regtype`, qt)
	if err != nil {
		return "", err
	}
	required, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	list, vals := make([]string, len(cols)), make([]string, len(cols))
	for j, c := range cols {
		list[j] = pgx.Identifier{c}.Sanitize()
		vals[j] = "r." + list[j]
		if slices.Contains(required, c) {
			vals[j] = "COALESCE(" + vals[j] + ", 'null'::jsonb)"
		}
	}
	return `INSERT INTO ` + qt + ` (` + strings.Join(list, ",") + `) SELECT ` + strings.Join(vals, ",") +
		` FROM jsonb_populate_recordset(NULL::` + qt + `, $1::jsonb) r`, nil
}

// UpsertJSONRows is InsertJSONRows for rows that may exist already: a row whose unique column key
// has the same value gets the new values of cols in place, so what refers to it is left alone.
func UpsertJSONRows(ctx context.Context, q Querier, table, key string, cols []string, rows string) (int64, error) {
	if c := catalogOf(q); c != nil {
		return c.UpsertJSON(ctx, table, key, cols, rows)
	}
	stmt, err := insertJSONStmt(ctx, q, table, cols)
	if err != nil {
		return 0, err
	}
	tag, err := q.Exec(ctx, stmt+OnConflictUpdate(key, cols), rows)
	return tag.RowsAffected(), err
}

// OnConflictUpdate is the ON CONFLICT clause of UpsertJSONRows (the same text on both dialects).
func OnConflictUpdate(key string, cols []string) string {
	var set []string
	for _, c := range cols {
		if c != key {
			id := pgx.Identifier{c}.Sanitize()
			set = append(set, id+` = excluded.`+id)
		}
	}
	return ` ON CONFLICT (` + pgx.Identifier{key}.Sanitize() + `) DO UPDATE SET ` + strings.Join(set, ", ")
}

// Tables lists the base tables of the public schema, sorted by name.
func Tables(ctx context.Context, q Reader) ([]string, error) {
	if c := catalogOf(q); c != nil {
		return c.Tables(ctx)
	}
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
	if c := catalogOf(q); c != nil {
		return c.Columns(ctx)
	}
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
	if c := catalogOf(q); c != nil {
		return c.TextColumns(ctx)
	}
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
	if c := catalogOf(q); c != nil {
		return c.ForeignKeys(ctx)
	}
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
	if c := catalogOf(q); c != nil {
		return c.ConstraintDef(ctx, table, name)
	}
	var def string
	err := q.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = $1 AND conrelid = $2::regclass`,
		name, pgx.Identifier{"public", table}.Sanitize()).Scan(&def)
	return def, err
}

// RelationExists reports whether the table, view or index name exists. name may be schema
// qualified ("public.users_login_ci"); unqualified, the search path decides.
func RelationExists(ctx context.Context, q Reader, name string) (bool, error) {
	if c := catalogOf(q); c != nil {
		return c.RelationExists(ctx, name)
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&ok)
	return ok, err
}

// ResetSerial moves the sequence behind the serial or identity column table.col (public schema)
// past the column's largest value, so the next generated id clears the rows a restore wrote. On an
// empty table the next id is 1.
func ResetSerial(ctx context.Context, q Querier, table, col string) error {
	if c := catalogOf(q); c != nil {
		return c.ResetSerial(ctx, table, col)
	}
	qt, qc := pgx.Identifier{"public", table}.Sanitize(), pgx.Identifier{col}.Sanitize()
	_, err := q.Exec(ctx, `SELECT setval(pg_get_serial_sequence($1, $2), GREATEST(COALESCE((SELECT MAX(`+qc+`) FROM `+qt+`), 0), 1), (SELECT MAX(`+qc+`) FROM `+qt+`) IS NOT NULL)`, qt, col)
	return err
}

// standaloneSequences are the statements that move each sequence no column owns past the largest
// value its rows hold (pg_get_serial_sequence does not find these, so ResetSerial misses them).
// SQLite's translator seeds its nextval from the same columns (internal/db/sqlite sequenceSeeds).
var standaloneSequences = []string{
	`SELECT setval('pll_translation_groups', GREATEST(COALESCE(m, 0), 1), m IS NOT NULL)
		FROM (SELECT max(g) AS m FROM (SELECT max(grp) AS g FROM pll_post_langs UNION ALL SELECT max(grp) FROM pll_term_langs
			UNION ALL SELECT max(grp) FROM pll_media_langs) a) s`,
}

// ResetStandaloneSequences moves every standalone sequence past the values its rows hold, after a
// restore or a conversion loaded rows with their own numbers. SQLite reads the rows each time and
// needs nothing.
func ResetStandaloneSequences(ctx context.Context, q Querier) error {
	if catalogOf(q) != nil {
		return nil
	}
	for _, stmt := range standaloneSequences {
		if _, err := q.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("resetting a standalone sequence: %w", err)
		}
	}
	return nil
}

// RaiseSerial makes the next id the serial column table.col generates larger than min: it moves the
// sequence to min when it stands below it, and leaves it alone otherwise (or when the column has no
// sequence). table is resolved through the search path, as an unqualified name.
func RaiseSerial(ctx context.Context, q Querier, table, col string, min int64) error {
	if c := catalogOf(q); c != nil {
		return c.RaiseSerial(ctx, table, col, min)
	}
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
	Product     string // "PostgreSQL" or "SQLite"
	Version     string // the short version ("17.2", "3.54.1")
	VersionFull string // the server's own description (PostgreSQL: version())
	Database    string // the database name (SQLite: the file name)
	Bytes       int64  // the database's size on disk
}

// Server reads ServerInfo.
func Server(ctx context.Context, q Reader) (ServerInfo, error) {
	if c := catalogOf(q); c != nil {
		return c.Server(ctx)
	}
	i := ServerInfo{Product: "PostgreSQL"}
	err := q.QueryRow(ctx, `SELECT current_setting('server_version'), version(), current_database(), pg_database_size(current_database())`).
		Scan(&i.Version, &i.VersionFull, &i.Database, &i.Bytes)
	return i, err
}

// TableStat is the size and estimated row count of one table.
type TableStat struct {
	Name  string
	Bytes int64 // table, indexes and TOAST
	Rows  int64 // the planner's estimate, 0 when unknown (SQLite: the exact count)
}

// TableStats lists the base tables of schema whose names start with prefix ("" for all), with their
// sizes, by name. schema "" means the connection's current schema (a theme-preview sandbox reads
// its own).
func TableStats(ctx context.Context, q Reader, schema, prefix string) ([]TableStat, error) {
	if c := catalogOf(q); c != nil {
		return c.TableStats(ctx, schema, prefix)
	}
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
	if c := catalogOf(q); c != nil {
		return c.TablesSize(ctx, tables)
	}
	var n int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(pg_total_relation_size(quote_ident(t)::regclass)), 0)::bigint FROM unnest($1::text[]) t`, tables).Scan(&n)
	return n, err
}

// SchemaExists reports whether the schema name exists (theme preview sandboxes; PostgreSQL only).
func SchemaExists(ctx context.Context, q Reader, name string) (bool, error) {
	if catalogOf(q) != nil {
		return false, nil // schemas are PostgreSQL's
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)`, name).Scan(&ok)
	return ok, err
}

// SchemasWithPrefix lists the schemas whose names start with prefix.
func SchemasWithPrefix(ctx context.Context, q Reader, prefix string) ([]string, error) {
	if catalogOf(q) != nil {
		return nil, nil
	}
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
	if c := catalogOf(q); c != nil {
		return c.ServerVersion(ctx)
	}
	var v string
	err := q.QueryRow(ctx, `SHOW server_version`).Scan(&v)
	return v, err
}
