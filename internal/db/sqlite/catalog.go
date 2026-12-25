package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"wpgo/internal/db"
)

// The catalog (db.Catalog) of a SQLite database: sqlite_schema, the table_xinfo, foreign_key_list
// and foreign_key_check pragmas, sqlite_sequence for the AUTOINCREMENT counters and dbstat for
// sizes. The statements here are SQLite's own and run without Translate.

// Catalog implements db.CatalogSource on the pool.
func (d *DB) Catalog() db.Catalog { return catalog{q: d.pool} }

// Catalog implements db.CatalogSource on a transaction: it reads (and resets counters) inside it.
func (t *tx) Catalog() db.Catalog { return catalog{q: t.conn} }

var (
	_ db.CatalogSource = (*DB)(nil)
	_ db.CatalogSource = (*tx)(nil)
)

type catalog struct{ q querier }

func (catalog) Dialect() string { return "sqlite" }

func (c catalog) strings(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := c.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// schemaTable is one table or view of sqlite_schema.
type schemaTable struct {
	name, sql string
	view      bool
}

// relations lists the site's tables (and views when views is set), by name: SQLite's own tables
// (sqlite_*), virtual tables and their shadow tables (an FTS index is rebuilt, not copied) are left
// out.
func (c catalog) relations(ctx context.Context, views bool) ([]schemaTable, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT name, type, coalesce(sql, '') FROM sqlite_schema
		WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var all []schemaTable
	var virtual []string
	for rows.Next() {
		var t schemaTable
		var typ string
		if err := rows.Scan(&t.name, &typ, &t.sql); err != nil {
			return nil, err
		}
		t.view = typ == "view"
		if virtualTableRe.MatchString(t.sql) {
			virtual = append(virtual, t.name)
			continue
		}
		all = append(all, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := all[:0]
	for _, t := range all {
		shadow := false
		for _, v := range virtual {
			if strings.HasPrefix(t.name, v+"_") {
				shadow = true
			}
		}
		if !shadow && (views || !t.view) {
			out = append(out, t)
		}
	}
	return out, nil
}

var virtualTableRe = regexp.MustCompile(`(?i)^\s*CREATE\s+VIRTUAL\s+TABLE`)

// Tables lists the base tables, by name.
func (c catalog) Tables(ctx context.Context) ([]string, error) {
	ts, err := c.relations(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.name
	}
	return out, nil
}

// columnInfo is a row of pragma_table_xinfo.
type columnInfo struct {
	name, typ string
	notNull   bool
	pk        int
	hidden    int // 0 plain, 1 hidden (virtual tables), 2 generated virtual, 3 generated stored
}

func (c catalog) tableColumns(ctx context.Context, table string) ([]columnInfo, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT name, type, "notnull", pk, hidden FROM pragma_table_xinfo(?1) ORDER BY cid`, table)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []columnInfo
	for rows.Next() {
		var ci columnInfo
		if err := rows.Scan(&ci.name, &ci.typ, &ci.notNull, &ci.pk, &ci.hidden); err != nil {
			return nil, err
		}
		ci.typ = strings.ToLower(strings.TrimSpace(ci.typ))
		out = append(out, ci)
	}
	return out, rows.Err()
}

var autoincrementRe = regexp.MustCompile(`(?i)\bAUTOINCREMENT\b`)

// Columns lists the columns of every table and view, by table and position. A column is Serial
// when it is the INTEGER PRIMARY KEY of an AUTOINCREMENT table (the schema's counterpart of a
// sequence-fed id), Generated when it is a generated column.
func (c catalog) Columns(ctx context.Context) ([]db.Column, error) {
	ts, err := c.relations(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []db.Column
	for _, t := range ts {
		cols, err := c.tableColumns(ctx, t.name)
		if err != nil {
			return nil, err
		}
		auto := !t.view && autoincrementRe.MatchString(t.sql)
		for _, ci := range cols {
			if ci.hidden == 1 {
				continue
			}
			out = append(out, db.Column{Table: t.name, Name: ci.name, Generated: ci.hidden >= 2,
				Serial: auto && ci.pk == 1 && ci.typ == "integer"})
		}
	}
	return out, nil
}

// textTypes maps the declared types of text-like columns to the names information_schema gives.
var textTypes = map[string]string{"text": "text", "varchar": "character varying", "json": "json", "jsonb": "jsonb", "char": "character"}

// TextColumns lists the text-like columns of the base tables that are neither generated nor part
// of the primary key.
func (c catalog) TextColumns(ctx context.Context) ([]db.TextColumn, error) {
	ts, err := c.relations(ctx, false)
	if err != nil {
		return nil, err
	}
	var out []db.TextColumn
	for _, t := range ts {
		cols, err := c.tableColumns(ctx, t.name)
		if err != nil {
			return nil, err
		}
		for _, ci := range cols {
			name, ok := textTypes[baseType(ci.typ)]
			if !ok || ci.pk > 0 || ci.hidden != 0 {
				continue
			}
			out = append(out, db.TextColumn{Table: t.name, Name: ci.name, Type: name})
		}
	}
	return out, nil
}

// fkConstraintRe finds the named table constraints of a CREATE TABLE: CONSTRAINT name FOREIGN KEY (cols) REFERENCES parent.
var fkConstraintRe = regexp.MustCompile(`(?is)CONSTRAINT\s+"?(\w+)"?\s+FOREIGN\s+KEY\s*\(([^)]*)\)\s*REFERENCES\s+"?(\w+)"?`)

// fkClauseRe captures a whole named foreign key clause, up to the next table element.
func fkClauseRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?is)CONSTRAINT\s+"?` + regexp.QuoteMeta(name) + `"?\s+(FOREIGN\s+KEY\s*\([^)]*\)\s*REFERENCES\s+[^,]*?)\s*(?:,\s*(?:CONSTRAINT|PRIMARY|UNIQUE|CHECK|FOREIGN)\b|,?\s*\)\s*(?:STRICT|WITHOUT\s+ROWID)?\s*;?\s*$)`)
}

type fkRow struct {
	id, seq          int
	parent, from, to string
	onDelete         string
}

func (c catalog) fkRows(ctx context.Context, table string) ([]fkRow, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT id, seq, "table", "from", coalesce("to", ''), on_delete FROM pragma_foreign_key_list(?1) ORDER BY id, seq`, table)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []fkRow
	for rows.Next() {
		var r fkRow
		if err := rows.Scan(&r.id, &r.seq, &r.parent, &r.from, &r.to, &r.onDelete); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

var onDeleteRule = map[string]byte{"NO ACTION": 'a', "RESTRICT": 'r', "CASCADE": 'c', "SET NULL": 'n', "SET DEFAULT": 'd'}

// ForeignKeys lists the foreign keys, by child table and name. Names come from the CONSTRAINT
// clauses of the table's SQL (the schema keeps PostgreSQL's); an unnamed key is called
// <child>_<col>_fkey, PostgreSQL's default.
func (c catalog) ForeignKeys(ctx context.Context) ([]db.ForeignKey, error) {
	ts, err := c.relations(ctx, false)
	if err != nil {
		return nil, err
	}
	var out []db.ForeignKey
	for _, t := range ts {
		rows, err := c.fkRows(ctx, t.name)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			continue
		}
		cols, err := c.tableColumns(ctx, t.name)
		if err != nil {
			return nil, err
		}
		notNull := map[string]bool{}
		for _, ci := range cols {
			notNull[ci.name] = ci.notNull || ci.pk > 0
		}
		named := map[string]string{} // "parent\x00first col" → constraint name
		for _, m := range fkConstraintRe.FindAllStringSubmatch(t.sql, -1) {
			first := strings.Trim(strings.TrimSpace(strings.Split(m[2], ",")[0]), `"`)
			named[strings.ToLower(m[3])+"\x00"+strings.ToLower(first)] = m[1]
		}
		var fks []db.ForeignKey
		for i := 0; i < len(rows); {
			j := i
			for j < len(rows) && rows[j].id == rows[i].id {
				j++
			}
			r := rows[i]
			to := r.to
			if to == "" { // REFERENCES parent with no column: the parent's primary key
				to = c.primaryKey(ctx, r.parent)
			}
			name := named[strings.ToLower(r.parent)+"\x00"+strings.ToLower(r.from)]
			if name == "" {
				name = t.name + "_" + r.from + "_fkey"
			}
			fks = append(fks, db.ForeignKey{Name: name, Child: t.name, Col: r.from, Parent: r.parent, ParentCol: to,
				OnDelete: onDeleteRule[strings.ToUpper(r.onDelete)], Nullable: !notNull[r.from], Composite: j-i > 1})
			i = j
		}
		sort.Slice(fks, func(a, b int) bool { return fks[a].Name < fks[b].Name })
		out = append(out, fks...)
	}
	return out, nil
}

func (c catalog) primaryKey(ctx context.Context, table string) string {
	cols, err := c.tableColumns(ctx, table)
	if err != nil {
		return ""
	}
	for _, ci := range cols {
		if ci.pk == 1 {
			return ci.name
		}
	}
	return "rowid"
}

func (c catalog) tableSQL(ctx context.Context, table string) (string, error) {
	var s string
	err := c.scalar(ctx, &s, `SELECT coalesce(sql, '') FROM sqlite_schema WHERE type = 'table' AND name = ?1`, table)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("sqlite: no table %q", table)
	}
	return s, err
}

// ConstraintDef returns the clause of the named constraint as the table's SQL writes it
// ("FOREIGN KEY (col) REFERENCES parent(id) ON DELETE CASCADE"). SQLite cannot add a constraint
// to an existing table, so it serves reading, not ALTER TABLE.
func (c catalog) ConstraintDef(ctx context.Context, table, name string) (string, error) {
	s, err := c.tableSQL(ctx, table)
	if err != nil {
		return "", err
	}
	m := fkClauseRe(name).FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("sqlite: no constraint %q on %s", name, table)
	}
	return strings.TrimSpace(m[1]), nil
}

// bareName strips a "public." (or "main.") qualifier and identifier quotes.
func bareName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	return strings.Trim(name, `"`)
}

// RelationExists reports whether a table, view or index name exists ("public." is ignored).
func (c catalog) RelationExists(ctx context.Context, name string) (bool, error) {
	names, err := c.strings(ctx, `SELECT name FROM sqlite_schema WHERE type IN ('table', 'view', 'index') AND name = ?1`, bareName(name))
	return len(names) > 0, err
}

// sharedSeqRe recognises a trigger that keeps several AUTOINCREMENT counters together (posts and
// media share one id space): UPDATE sqlite_sequence SET seq = max(seq, NEW.id) WHERE name IN ('posts', 'media').
var sharedSeqRe = regexp.MustCompile(`(?is)UPDATE\s+sqlite_sequence\s+SET\s+seq\s*=\s*max\(\s*seq\s*,\s*NEW\.(\w+)\s*\)\s+WHERE\s+name\s+IN\s*\(([^)]*)\)`)

// counterGroup lists the tables whose AUTOINCREMENT counter moves together with table's (table
// included), with the id column of each.
func (c catalog) counterGroup(ctx context.Context, table, col string) ([][2]string, error) {
	group := [][2]string{{table, col}}
	sqls, err := c.strings(ctx, `SELECT coalesce(sql, '') FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ?1`, table)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{table: true}
	for _, s := range sqls {
		m := sharedSeqRe.FindStringSubmatch(s)
		if m == nil || !strings.EqualFold(m[1], col) {
			continue
		}
		for _, n := range strings.Split(m[2], ",") {
			n = strings.Trim(strings.TrimSpace(n), `'"`)
			if n != "" && !seen[n] {
				seen[n] = true
				group = append(group, [2]string{n, col})
			}
		}
	}
	return group, nil
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// isCounter reports whether table.col is the INTEGER PRIMARY KEY of an AUTOINCREMENT table.
func (c catalog) isCounter(ctx context.Context, table, col string) (bool, error) {
	s, err := c.tableSQL(ctx, table)
	if err != nil || !autoincrementRe.MatchString(s) {
		return false, nil //nolint:nilerr // a table that is not there has no counter (the PostgreSQL catalog answers the same)
	}
	cols, err := c.tableColumns(ctx, table)
	if err != nil {
		return false, err
	}
	for _, ci := range cols {
		if ci.pk == 1 && strings.EqualFold(ci.name, col) {
			return true, nil
		}
	}
	return false, nil
}

// setCounter writes the AUTOINCREMENT counter of table (sqlite_sequence), creating its row.
func (c catalog) setCounter(ctx context.Context, table string, seq int64, onlyRaise bool) error {
	cond := ""
	if onlyRaise {
		cond = " AND seq < ?2"
	}
	if _, err := c.q.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = ?2 WHERE name = ?1`+cond, table, seq); err != nil {
		return mapErr(err)
	}
	_, err := c.q.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) SELECT ?1, ?2 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = ?1)`, table, seq)
	return mapErr(err)
}

// ResetSerial moves the AUTOINCREMENT counter behind table.col to the column's largest value, so
// the next id is that plus one (1 on an empty table), as PostgreSQL's setval does. Tables that
// share an id space (posts and media) are moved together, to the largest id of any of them. A
// column without a counter is left alone.
func (c catalog) ResetSerial(ctx context.Context, table, col string) error {
	ok, err := c.isCounter(ctx, table, col)
	if err != nil || !ok {
		return err
	}
	group, err := c.counterGroup(ctx, table, col)
	if err != nil {
		return err
	}
	var top int64
	for _, g := range group {
		var n sql.NullInt64
		if err := c.scalar(ctx, &n, `SELECT max(`+quoteIdent(g[1])+`) FROM `+quoteIdent(g[0])); err != nil {
			return err
		}
		if n.Valid && n.Int64 > top {
			top = n.Int64
		}
	}
	for _, g := range group {
		if err := c.setCounter(ctx, g[0], top, false); err != nil {
			return err
		}
	}
	return nil
}

// RaiseSerial makes the next id of table.col larger than min: the counter moves up to min when it
// stands below it (with the tables sharing its id space), and is left alone otherwise.
func (c catalog) RaiseSerial(ctx context.Context, table, col string, min int64) error {
	table = bareName(table)
	ok, err := c.isCounter(ctx, table, col)
	if err != nil || !ok {
		return err
	}
	group, err := c.counterGroup(ctx, table, col)
	if err != nil {
		return err
	}
	for _, g := range group {
		if err := c.setCounter(ctx, g[0], min, true); err != nil {
			return err
		}
	}
	return nil
}

func (c catalog) scalar(ctx context.Context, dst any, query string, args ...any) error {
	rows, err := c.q.QueryContext(ctx, query, args...)
	if err != nil {
		return mapErr(err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return rows.Scan(dst)
}

// ServerVersion is the SQLite library's version ("3.54.1").
func (c catalog) ServerVersion(ctx context.Context) (string, error) {
	var v string
	err := c.scalar(ctx, &v, `SELECT sqlite_version()`)
	return v, err
}

// Server describes the SQLite library and the database file: its name, and its size (the pages
// in use plus the write-ahead log not yet checkpointed into it).
func (c catalog) Server(ctx context.Context) (db.ServerInfo, error) {
	i := db.ServerInfo{Product: "SQLite"}
	var err error
	if i.Version, err = c.ServerVersion(ctx); err != nil {
		return i, err
	}
	i.VersionFull = "SQLite " + i.Version + " (modernc.org/sqlite, pure Go)"
	var path string
	if err := c.scalar(ctx, &path, `SELECT file FROM pragma_database_list WHERE name = 'main'`); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return i, err
	}
	i.Database = filepath.Base(path)
	var pages, size int64
	if err := c.scalar(ctx, &pages, `SELECT page_count FROM pragma_page_count`); err != nil {
		return i, err
	}
	if err := c.scalar(ctx, &size, `SELECT page_size FROM pragma_page_size`); err != nil {
		return i, err
	}
	i.Bytes = pages * size
	if path != "" {
		if fi, err := os.Stat(path + "-wal"); err == nil {
			i.Bytes += fi.Size()
		}
	}
	return i, nil
}

// tableSizes is the bytes each table uses on disk, its indexes included (dbstat).
func (c catalog) tableSizes(ctx context.Context) (map[string]int64, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT coalesce(s.tbl_name, d.name), sum(d.pgsize)
		FROM dbstat('main', 1) d LEFT JOIN sqlite_schema s ON s.name = d.name GROUP BY 1`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var n string
		var b int64
		if err := rows.Scan(&n, &b); err != nil {
			return nil, err
		}
		out[n] = b
	}
	return out, rows.Err()
}

// TableStats lists the base tables whose names start with prefix, with their sizes (dbstat) and
// exact row counts, by name. schema is ignored: a SQLite database has one.
func (c catalog) TableStats(ctx context.Context, _ string, prefix string) ([]db.TableStat, error) {
	names, err := c.Tables(ctx)
	if err != nil {
		return nil, err
	}
	sizes, err := c.tableSizes(ctx)
	if err != nil {
		return nil, err
	}
	var out []db.TableStat
	for _, n := range names {
		if !strings.HasPrefix(n, prefix) {
			continue
		}
		st := db.TableStat{Name: n, Bytes: sizes[n]}
		if err := c.scalar(ctx, &st.Rows, `SELECT count(*) FROM `+quoteIdent(n)); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// TablesSize is the total size on disk of the named tables, indexes included.
func (c catalog) TablesSize(ctx context.Context, tables []string) (int64, error) {
	sizes, err := c.tableSizes(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, t := range tables {
		n += sizes[bareName(t)]
	}
	return n, nil
}

// baseType is a declared column type without its modifiers, lower case ("numeric(19,4)" → "numeric").
func baseType(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	if i := strings.IndexByte(t, '('); i >= 0 {
		t = strings.TrimSpace(t[:i])
	}
	return strings.TrimSuffix(t, "_text") // jsonb_text / json_text: JSON columns (TEXT affinity, convert.go)
}

// RowJSON renders a row as PostgreSQL's to_jsonb does, column by declared type: boolean as
// true/false, jsonb/json as JSON, timestamptz/timestamp as RFC 3339 in UTC, bytea as "\x…" hex,
// everything else as stored (numbers stay numbers).
func (c catalog) RowJSON(ctx context.Context, table, alias string) (string, error) {
	cols, err := c.tableColumns(ctx, bareName(table))
	if err != nil {
		return "", err
	}
	if len(cols) == 0 {
		return "", fmt.Errorf("sqlite: no table %q", table)
	}
	parts := make([]string, 0, 2*len(cols))
	for _, ci := range cols {
		if ci.hidden == 1 {
			continue
		}
		ref := alias + "." + quoteIdent(ci.name)
		var expr string
		switch baseType(ci.typ) {
		case "boolean", "bool":
			expr = `json(CASE WHEN ` + ref + ` IS NULL THEN NULL WHEN ` + ref + ` THEN 'true' ELSE 'false' END)`
		case "jsonb", "json":
			expr = `json(` + ref + `)`
		case "timestamptz", "timestamp", "timestamp with time zone", "timestamp without time zone":
			expr = `replace(pursae_ts(` + ref + `), ' ', 'T') || '+00:00'`
		case "bytea", "blob":
			expr = `CASE WHEN ` + ref + ` IS NULL THEN NULL ELSE '\x' || lower(hex(` + ref + `)) END`
		default:
			expr = ref
		}
		parts = append(parts, "'"+strings.ReplaceAll(ci.name, "'", "''")+"'", expr)
	}
	return `json_object(` + strings.Join(parts, ", ") + `)`, nil
}

// InsertJSON inserts rows (a JSON array of objects) into cols of table: each value is read back by
// the column's declared type, the reverse of RowJSON, so an archive written by PostgreSQL's to_jsonb
// loads the same way (times with any offset are stored in UTC).
func (c catalog) InsertJSON(ctx context.Context, table string, cols []string, rows string, skipKeys []string) (int64, error) {
	return c.insertJSON(ctx, table, cols, rows, skipKeys, "")
}

// UpsertJSON implements db.Catalog.UpsertJSON.
func (c catalog) UpsertJSON(ctx context.Context, table, key string, cols []string, rows string) (int64, error) {
	return c.insertJSON(ctx, table, cols, rows, nil, ` WHERE true`+db.OnConflictUpdate(key, cols)) // "WHERE true": SQLite would read ON as a join's
}

func (c catalog) insertJSON(ctx context.Context, table string, cols []string, rows string, skipKeys []string, onConflict string) (int64, error) {
	table = bareName(table)
	info, err := c.tableColumns(ctx, table)
	if err != nil {
		return 0, err
	}
	types, required := map[string]string{}, map[string]bool{}
	for _, ci := range info {
		types[ci.name], required[ci.name] = baseType(ci.typ), ci.notNull
	}
	list := make([]string, len(cols))
	vals := make([]string, len(cols))
	for i, col := range cols {
		typ, ok := types[col]
		if !ok {
			return 0, fmt.Errorf("sqlite: %s has no column %q", table, col)
		}
		list[i] = quoteIdent(col)
		path := `'$.` + jsonPathKey(col) + `'`
		get := `json_extract(r.value, ` + path + `)`
		switch typ {
		case "jsonb", "json":
			// the value's JSON text; a JSON null is SQL NULL, as jsonb_populate_recordset reads it, but the
			// value null in a column that is NOT NULL (db.InsertJSONRows)
			null := `NULL`
			if required[col] {
				null = `'null'`
			}
			vals[i] = `CASE json_type(r.value, ` + path + `) WHEN 'null' THEN ` + null + ` ELSE r.value -> ` + path + ` END`
		case "boolean", "bool":
			vals[i] = `CASE json_type(r.value, ` + path + `) WHEN 'true' THEN 1 WHEN 'false' THEN 0 WHEN 'null' THEN NULL ELSE ` + get + ` END`
		case "timestamptz", "timestamp", "timestamp with time zone", "timestamp without time zone":
			vals[i] = `pursae_ts(` + get + `)`
		case "bytea", "blob":
			vals[i] = `CASE WHEN ` + get + ` LIKE '\x%' THEN unhex(substr(` + get + `, 3)) ELSE ` + get + ` END`
		default:
			vals[i] = get
		}
	}
	stmt := `INSERT INTO ` + quoteIdent(table) + ` (` + strings.Join(list, ", ") + `) SELECT ` + strings.Join(vals, ", ") +
		` FROM json_each(?1) r`
	args := []any{rows}
	if skipKeys != nil {
		skip, err := jsonArray(skipKeys)
		if err != nil {
			return 0, err
		}
		stmt += ` WHERE json_extract(r.value, '$.key') NOT IN (SELECT value FROM json_each(?2))`
		args = append(args, skip)
	}
	res, err := c.q.ExecContext(ctx, stmt+onConflict, args...)
	if err != nil {
		return 0, mapErr(err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// jsonPathKey quotes a column name for a JSON path ($."name").
func jsonPathKey(col string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `'`, `''`).Replace(col) + `"`
}

func jsonArray(ss []string) (string, error) {
	var b strings.Builder
	b.WriteByte('[')
	for i, s := range ss {
		if i > 0 {
			b.WriteByte(',')
		}
		q, err := json.Marshal(s)
		if err != nil {
			return "", err
		}
		b.Write(q)
	}
	b.WriteByte(']')
	return b.String(), nil
}

// DeferForeignKeys sets defer_foreign_keys for the current transaction (SQLite clears it at the
// end). Actions (ON DELETE CASCADE / SET NULL) still run at once, as they do in PostgreSQL.
func (c catalog) DeferForeignKeys(ctx context.Context) error {
	_, err := c.q.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`)
	return mapErr(err)
}

// ForeignKeyViolations lists the rows that break a foreign key now (at most 20).
func (c catalog) ForeignKeyViolations(ctx context.Context) ([]string, error) {
	rows, err := c.q.QueryContext(ctx, `SELECT "table", coalesce(rowid, 0), parent FROM pragma_foreign_key_check LIMIT 20`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t, p string
		var id int64
		if err := rows.Scan(&t, &id, &p); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("%s row %d → %s", t, id, p))
	}
	return out, rows.Err()
}

// updateTriggerRe recognises a trigger that fires on UPDATE.
var updateTriggerRe = regexp.MustCompile(`(?is)^\s*CREATE\s+(?:TEMP\w*\s+)?TRIGGER\s+(?:IF\s+NOT\s+EXISTS\s+)?\S+\s+(?:BEFORE\s+|AFTER\s+|INSTEAD\s+OF\s+)?UPDATE\b`)

// KeepLinks implements db.Catalog.KeepLinks with the links held as JSON ([[rowid, value], …]).
func (c catalog) KeepLinks(ctx context.Context, child, col, parent, parentCol string) (func(context.Context) error, error) {
	child, parent = bareName(child), bareName(parent)
	qc, qcol := quoteIdent(child), quoteIdent(col)
	var links string
	if err := c.scalar(ctx, &links, `SELECT coalesce(json_group_array(json_array(rowid, `+qcol+`)), '[]') FROM `+qc+` WHERE `+qcol+` IS NOT NULL`); err != nil {
		return nil, err
	}
	var lifted [][2]string
	if err := eachRow(ctx, c.q, `SELECT name, sql FROM sqlite_schema WHERE type = 'trigger' AND tbl_name = ?1 ORDER BY name`, []any{child}, func(rows *sql.Rows) error {
		var name, def string
		if err := rows.Scan(&name, &def); err != nil {
			return err
		}
		if updateTriggerRe.MatchString(def) {
			lifted = append(lifted, [2]string{name, def})
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, tr := range lifted {
		if _, err := c.q.ExecContext(ctx, `DROP TRIGGER `+quoteIdent(tr[0])); err != nil {
			return nil, mapErr(err)
		}
	}
	return func(ctx context.Context) error {
		if _, err := c.q.ExecContext(ctx, `UPDATE `+qc+` SET `+qcol+` = l.v
			FROM (SELECT json_extract(value, '$[0]') AS rid, json_extract(value, '$[1]') AS v FROM json_each(?1)) AS l
			WHERE `+qc+`.rowid = l.rid AND `+qc+`.`+qcol+` IS NOT l.v
			  AND EXISTS (SELECT 1 FROM `+quoteIdent(parent)+` p WHERE p.`+quoteIdent(parentCol)+` = l.v)`, links); err != nil {
			return mapErr(err)
		}
		for _, tr := range lifted {
			if _, err := c.q.ExecContext(ctx, tr[1]); err != nil {
				return mapErr(err)
			}
		}
		return nil
	}, nil
}
