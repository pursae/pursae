package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// rows is pgx.Rows over database/sql rows.
type rows struct {
	r      *sql.Rows
	query  string
	kinds  []colKind
	jsonb  []bool // jsonb columns: their text as PostgreSQL prints jsonb (jsonbOut)
	fields []pgconn.FieldDescription
	vals   []any
	ptrs   []any
	n      int64
	err    error
	closed bool
}

var _ pgx.Rows = (*rows)(nil)

func newRows(r *sql.Rows, query string) (*rows, error) {
	cts, err := r.ColumnTypes()
	if err != nil {
		r.Close()
		return nil, mapErr(err)
	}
	rs := &rows{r: r, query: query, kinds: make([]colKind, len(cts)), fields: make([]pgconn.FieldDescription, len(cts)),
		vals: make([]any, len(cts)), ptrs: make([]any, len(cts))}
	for i, ct := range cts {
		rs.kinds[i] = kindOf(ct.DatabaseTypeName())
		if t := strings.ToLower(ct.DatabaseTypeName()); t == "jsonb_text" || t == "jsonb" {
			if rs.jsonb == nil {
				rs.jsonb = make([]bool, len(cts))
			}
			rs.jsonb[i] = true
		}
		rs.fields[i] = pgconn.FieldDescription{Name: ct.Name()}
		rs.ptrs[i] = &rs.vals[i]
	}
	return rs, nil
}

func (rs *rows) Close() {
	if rs.closed {
		return
	}
	rs.closed = true
	if err := rs.r.Close(); err != nil && rs.err == nil {
		rs.err = mapErr(err)
	}
	if err := rs.r.Err(); err != nil && rs.err == nil {
		rs.err = mapErr(err)
	}
}

func (rs *rows) Err() error { return rs.err }

func (rs *rows) CommandTag() pgconn.CommandTag { return commandTag(rs.query, rs.n) }

func (rs *rows) FieldDescriptions() []pgconn.FieldDescription { return rs.fields }

func (rs *rows) Next() bool {
	if rs.closed || rs.err != nil {
		return false
	}
	if !rs.r.Next() {
		rs.Close()
		return false
	}
	if err := rs.r.Scan(rs.ptrs...); err != nil {
		rs.err = mapErr(err)
		rs.Close()
		return false
	}
	for i, on := range rs.jsonb {
		if on {
			rs.vals[i] = jsonbText(rs.vals[i])
		}
	}
	rs.n++
	return true
}

// jsonbText is a stored jsonb value as PostgreSQL returns it ({"k": 1}); a value that is not
// JSON is left as it is.
func jsonbText(v any) any {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case []byte:
		s = string(x)
	default:
		return v
	}
	out, err := jsonbOut(s)
	if err != nil {
		return v
	}
	if _, ok := v.([]byte); ok {
		return []byte(out)
	}
	return out
}

func (rs *rows) Scan(dest ...any) error {
	if len(dest) != len(rs.vals) {
		err := fmt.Errorf("number of field descriptions must equal number of destinations, got %d and %d", len(rs.vals), len(dest))
		rs.err = err
		rs.Close()
		return err
	}
	for i, d := range dest {
		if err := scanInto(rs.vals[i], rs.kinds[i], d); err != nil {
			err = fmt.Errorf("can't scan into dest[%d] (col: %s): %w", i, rs.fields[i].Name, err)
			rs.err = err
			rs.Close()
			return err
		}
	}
	return nil
}

func (rs *rows) Values() ([]any, error) {
	out := make([]any, len(rs.vals))
	for i, v := range rs.vals {
		out[i] = decode(v, rs.kinds[i])
	}
	return out, nil
}

// RawValues is not available: SQLite values are not PostgreSQL wire bytes.
func (rs *rows) RawValues() [][]byte { return nil }

// Conn is nil: there is no *pgx.Conn behind SQLite rows.
func (rs *rows) Conn() *pgx.Conn { return nil }

func (rs *rows) TypeMap() *pgtype.Map { return nil }

// row is pgx.Row: the first row of a query.
type row struct {
	rows pgx.Rows
	err  error
}

func (r *row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	rs := r.rows
	defer rs.Close()
	if !rs.Next() {
		if err := rs.Err(); err != nil {
			return err
		}
		return pgx.ErrNoRows
	}
	if err := rs.Scan(dest...); err != nil {
		return err
	}
	rs.Close()
	return rs.Err()
}

// tx is pgx.Tx on one connection; Begin on it opens a savepoint (pgx's pseudo nested transaction).
type tx struct {
	conn     *sql.Conn
	readOnly bool
	parent   *tx
	savepnt  string
	depth    int
	done     bool
	onCommit []func()
	broker   *broker // the DB's, on the outermost transaction
}

var _ pgx.Tx = (*tx)(nil)

func (t *tx) root() *tx {
	for t.parent != nil {
		t = t.parent
	}
	return t
}

func (t *tx) Begin(ctx context.Context) (pgx.Tx, error) {
	if t.done {
		return nil, pgx.ErrTxClosed
	}
	r := t.root()
	r.depth++
	name := fmt.Sprintf("sp_%d", r.depth)
	if _, err := t.conn.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return nil, mapErr(err)
	}
	return &tx{conn: t.conn, readOnly: t.readOnly, parent: t, savepnt: name}, nil
}

func (t *tx) Commit(ctx context.Context) error {
	if t.done {
		return pgx.ErrTxClosed
	}
	t.done = true
	if t.parent != nil {
		_, err := t.conn.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepnt)
		if err == nil {
			t.parent.onCommit = append(t.parent.onCommit, t.onCommit...)
		}
		return mapErr(err)
	}
	defer t.release(ctx)
	if _, err := t.conn.ExecContext(ctx, "COMMIT"); err != nil {
		_, _ = t.conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
		return mapErr(err)
	}
	for _, f := range t.onCommit {
		f()
	}
	return nil
}

func (t *tx) Rollback(ctx context.Context) error {
	if t.done {
		return pgx.ErrTxClosed
	}
	t.done = true
	ctx = context.WithoutCancel(ctx)
	if t.parent != nil {
		_, err := t.conn.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+t.savepnt)
		if err == nil {
			_, err = t.conn.ExecContext(ctx, "RELEASE SAVEPOINT "+t.savepnt)
		}
		return mapErr(err)
	}
	defer t.release(ctx)
	_, err := t.conn.ExecContext(ctx, "ROLLBACK")
	return mapErr(err)
}

// release hands the connection back to the pool, writable again after a read-only transaction; a
// connection that cannot be reset is discarded rather than left read-only for the next user.
func (t *tx) release(ctx context.Context) {
	if t.readOnly {
		if _, err := t.conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA query_only = OFF"); err != nil {
			_ = t.conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}
	_ = t.conn.Close()
}

// AfterCommit runs f when the outermost transaction commits (db.Notify inside a transaction).
func (t *tx) AfterCommit(f func()) { t.onCommit = append(t.onCommit, f) }

func (t *tx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errors.New("sqlite: COPY is not supported")
}

func (t *tx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults {
	panic("sqlite: SendBatch is not supported")
}

func (t *tx) LargeObjects() pgx.LargeObjects { panic("sqlite: large objects are not supported") }

func (t *tx) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, errors.New("sqlite: named prepared statements are not supported")
}

func (t *tx) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	if t.done {
		return pgconn.CommandTag{}, pgx.ErrTxClosed
	}
	return execOn(ctx, t.conn, query, args)
}

func (t *tx) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	if t.done {
		return nil, pgx.ErrTxClosed
	}
	return queryOn(ctx, t.conn, query, args)
}

func (t *tx) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	if t.done {
		return &row{err: pgx.ErrTxClosed}
	}
	return queryRowOn(ctx, t.conn, query, args)
}

func (t *tx) Conn() *pgx.Conn { return nil }

// mapErr turns SQLite errors into the *pgconn.PgError codes the code checks (unique violation,
// foreign key, not null, check), keeping the SQLite message.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return err
	}
	if msg := se.Error(); strings.Contains(msg, "no such table") {
		return &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: msg} // undefined_table (db.IsUndefinedTable)
	}
	code := ""
	switch se.Code() {
	case sqlite3.SQLITE_CONSTRAINT_UNIQUE, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY:
		code = "23505" // unique_violation
	case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
		code = "23503" // foreign_key_violation
	case sqlite3.SQLITE_CONSTRAINT_NOTNULL:
		code = "23502" // not_null_violation
	case sqlite3.SQLITE_CONSTRAINT_CHECK:
		code = "23514" // check_violation
	default:
		switch se.Code() & 0xff { // the primary code of an extended one (SQLITE_BUSY_SNAPSHOT, …)
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			code = "55P03" // lock_not_available
		case sqlite3.SQLITE_READONLY:
			// a write in a read-only transaction (PRAGMA query_only): PostgreSQL's words and code
			return &pgconn.PgError{Severity: "ERROR", Code: "25006", Message: "cannot execute a write in a read-only transaction (" + se.Error() + ")"}
		default:
			return err
		}
	}
	pe := &pgconn.PgError{Severity: "ERROR", Code: code, Message: se.Error()}
	if code == "23505" {
		pe.TableName, pe.ColumnName, pe.ConstraintName = uniqueConstraint(se.Error(), se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
	}
	return pe
}

var (
	uniqueIndexRe = regexp.MustCompile(`constraint failed: index '([^']+)'`)
	uniqueColsRe  = regexp.MustCompile(`UNIQUE constraint failed: ([\w.]+(?:, [\w.]+)*)`)
)

// uniqueConstraint reads the constraint a SQLite unique violation names, as PostgreSQL reports it
// (code reads PgError.ConstraintName, store.userUniqueErr): an expression index by its name
// ("index 'users_lower_login_key'"); columns ("users.login") by PostgreSQL's default constraint name,
// which the schema keeps: <table>_<columns>_key, or <table>_pkey for the primary key.
func uniqueConstraint(msg string, pk bool) (table, column, name string) {
	if m := uniqueIndexRe.FindStringSubmatch(msg); m != nil {
		return "", "", m[1]
	}
	m := uniqueColsRe.FindStringSubmatch(msg)
	if m == nil {
		return "", "", ""
	}
	var cols []string
	for _, tc := range strings.Split(m[1], ", ") {
		t, c, ok := strings.Cut(tc, ".")
		if !ok {
			return "", "", ""
		}
		table = t
		cols = append(cols, c)
	}
	if pk {
		return table, strings.Join(cols, ","), table + "_pkey"
	}
	return table, strings.Join(cols, ","), table + "_" + strings.Join(cols, "_") + "_key"
}
