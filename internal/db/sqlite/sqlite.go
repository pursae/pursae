// Package sqlite runs Pursae on a SQLite database file (plan for #285, Aşama 3): it implements
// db.DB over modernc.org/sqlite (pure Go, no CGO, every release target), with the pgx result types
// (pgx.Rows, pgx.Row, pgx.Tx, pgconn.CommandTag) so the store and the handlers run unchanged.
//
// The SQL it receives is the PostgreSQL the code writes; every statement goes through Translate
// (translate.go) first, cached per statement text.
//
// Connection layout: one pool on one database file in WAL mode. Readers never block the writer or
// each other; SQLite serialises writers. Every read-write transaction starts with BEGIN IMMEDIATE, so
// it takes the write lock up front and waits (busy_timeout) instead of failing half way when it
// first writes. A small pool rather than a single connection: a handler that writes on the pool
// while it holds a transaction waits busy_timeout and gets an error instead of hanging for ever.
package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver

	"wpgo/internal/db"
)

// BusyTimeoutMS is how long a writer waits for the write lock before SQLITE_BUSY.
const BusyTimeoutMS = 5000

// DefaultMaxConns is the pool size: enough readers for a busy small site; writers queue on the lock.
const DefaultMaxConns = 8

// maxConnIdle is how long an unused connection stays open.
const maxConnIdle = 5 * time.Minute

// DB is a Pursae database on a SQLite file. It implements db.DB.
type DB struct {
	pool   *sql.DB
	path   string
	locks  locks
	broker *broker
	watch  watcher // what other processes changed (watch.go)

	closeOnce sync.Once
}

var _ db.DB = (*DB)(nil)

// DSN returns the driver data source name of the database file path with Pursae's pragmas.
func DSN(path string) string {
	q := url.Values{}
	for _, p := range []string{
		fmt.Sprintf("busy_timeout(%d)", BusyTimeoutMS),
		"journal_mode(WAL)",
		"synchronous(NORMAL)",
		"foreign_keys(ON)",
		"temp_store(MEMORY)",
		"cache_size(-1000)",       // about 1 MB of page cache per connection; the system's file cache is behind it
		"case_sensitive_like(ON)", // LIKE is case sensitive in PostgreSQL; ILIKE folds both sides (Translate)
	} {
		q.Add("_pragma", p)
	}
	return "file:" + path + "?" + q.Encode()
}

// Open opens (creating it when missing) the database file path.
func Open(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("sqlite: empty database path")
	}
	if err := createPrivate(path); err != nil {
		return nil, err
	}
	pool, err := sql.Open("sqlite", DSN(path))
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(DefaultMaxConns)
	pool.SetMaxIdleConns(DefaultMaxConns)
	pool.SetConnMaxIdleTime(maxConnIdle) // a quiet site does not keep eight page caches and schemas
	if err := pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	var mode string
	if err := pool.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		pool.Close()
		return nil, err
	}
	if !strings.EqualFold(mode, "wal") {
		pool.Close()
		return nil, fmt.Errorf("sqlite: %s is not in WAL mode (%s)", path, mode)
	}
	d := &DB{pool: pool, path: path, broker: &broker{}}
	d.broker.post = d.post
	return d, nil
}

// createPrivate creates the file path, empty and readable by its owner only (0600), when it does
// not exist, and its folder (0700) when that is missing. SQLite would create it with the process umask (usually 0644: every local user could
// read the site's users and settings) and gives its -wal and -shm files the main file's mode.
func createPrivate(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		f, err = os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// Path is the database file.
func (d *DB) Path() string { return d.path }

// Close closes the pool.
func (d *DB) Close() error {
	var err error
	d.closeOnce.Do(func() {
		d.stopWatch()
		err = d.pool.Close()
	})
	return err
}

// Ping checks the database answers.
func (d *DB) Ping(ctx context.Context) error { return d.pool.PingContext(ctx) }

// Exec runs a statement on the pool.
func (d *DB) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	return execOn(ctx, d.pool, query, args)
}

// Query runs a statement that returns rows.
func (d *DB) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	return queryOn(ctx, d.pool, query, args)
}

// QueryRow runs a statement and returns its first row.
func (d *DB) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	return queryRowOn(ctx, d.pool, query, args)
}

// Begin starts a read-write transaction (BEGIN IMMEDIATE).
func (d *DB) Begin(ctx context.Context) (pgx.Tx, error) {
	return d.BeginTx(ctx, pgx.TxOptions{})
}

// BeginTx starts a transaction. A read-only one is a deferred transaction (a WAL snapshot that
// takes no write lock); isolation is always serializable in SQLite.
func (d *DB) BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
	conn, err := d.pool.Conn(ctx)
	if err != nil {
		return nil, err
	}
	t := &tx{conn: conn, readOnly: opts.AccessMode == pgx.ReadOnly, broker: d.broker}
	begin := "BEGIN IMMEDIATE"
	if opts.AccessMode == pgx.ReadOnly {
		// PRAGMA query_only refuses writes as PostgreSQL's READ ONLY does (db query in the CLI relies
		// on it); tx.release turns it off before the connection goes back to the pool.
		begin = "BEGIN DEFERRED"
		if _, err := conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
			t.release(ctx)
			return nil, mapErr(err)
		}
	}
	if _, err := conn.ExecContext(ctx, begin); err != nil {
		// A cancelled BEGIN can report the cancellation although the transaction started. Such a
		// connection is discarded: back in the pool it would keep the write lock for ever.
		if ctx.Err() != nil {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK")
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			_ = conn.Close()
			return nil, mapErr(err)
		}
		t.release(ctx)
		return nil, mapErr(err)
	}
	return t, nil
}

// Acquire returns a handle on the pool: SQLite has no per-session state Pursae relies on (session
// advisory locks are in-process here, see db.Lock), so statements still run on any connection.
func (d *DB) Acquire(ctx context.Context) (db.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return poolConn{d}, nil
}

type poolConn struct{ *DB }

func (poolConn) Release() {}

// querier is what both *sql.DB and *sql.Conn offer.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// eachRow runs query on q and calls scan for every row; the rows are closed and their error is
// returned.
func eachRow(ctx context.Context, q querier, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return mapErr(rows.Err())
}

func execOn(ctx context.Context, q querier, query string, args []any) (pgconn.CommandTag, error) {
	if tbl, cols, ok := addColumnsIfNotExists(query); ok {
		return addMissingColumns(ctx, q, tbl, cols)
	}
	a, err := bindArgs(args)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	res, err := q.ExecContext(ctx, Translate(query), a...)
	if err != nil {
		return pgconn.CommandTag{}, mapErr(err)
	}
	n, _ := res.RowsAffected()
	return commandTag(query, n), nil
}

func queryOn(ctx context.Context, q querier, query string, args []any) (pgx.Rows, error) {
	a, err := bindArgs(args)
	if err != nil {
		return nil, err
	}
	r, err := q.QueryContext(ctx, Translate(query), a...)
	if err != nil {
		return nil, mapErr(err)
	}
	return newRows(r, query)
}

func queryRowOn(ctx context.Context, q querier, query string, args []any) pgx.Row {
	rows, err := queryOn(ctx, q, query, args)
	return &row{rows: rows, err: err}
}

// commandTag builds the PostgreSQL-style tag pgx callers read RowsAffected (and Insert(), Update(),
// …) from: "INSERT 0 n", "UPDATE n", "DELETE n", "SELECT n" or the statement's first keyword.
func commandTag(query string, n int64) pgconn.CommandTag {
	verb := strings.ToUpper(firstKeyword(query))
	switch verb {
	case "INSERT", "REPLACE":
		return pgconn.NewCommandTag(fmt.Sprintf("INSERT 0 %d", n))
	case "UPDATE", "DELETE", "SELECT":
		return pgconn.NewCommandTag(fmt.Sprintf("%s %d", verb, n))
	case "WITH":
		// WITH … INSERT/UPDATE/DELETE: report the data-changing verb when there is one.
		up := strings.ToUpper(query)
		for _, v := range []string{"INSERT", "UPDATE", "DELETE"} {
			if strings.Contains(up, v+" ") {
				if v == "INSERT" {
					return pgconn.NewCommandTag(fmt.Sprintf("INSERT 0 %d", n))
				}
				return pgconn.NewCommandTag(fmt.Sprintf("%s %d", v, n))
			}
		}
		return pgconn.NewCommandTag(fmt.Sprintf("SELECT %d", n))
	}
	return pgconn.NewCommandTag(verb)
}

func firstKeyword(query string) string {
	s := strings.TrimLeft(query, " \t\r\n(")
	for strings.HasPrefix(s, "--") || strings.HasPrefix(s, "/*") {
		if strings.HasPrefix(s, "--") {
			i := strings.IndexByte(s, '\n')
			if i < 0 {
				return ""
			}
			s = strings.TrimLeft(s[i+1:], " \t\r\n(")
		} else {
			i := strings.Index(s, "*/")
			if i < 0 {
				return ""
			}
			s = strings.TrimLeft(s[i+2:], " \t\r\n(")
		}
	}
	end := strings.IndexFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') })
	if end < 0 {
		return s
	}
	return s[:end]
}

var (
	alterAddRe = regexp.MustCompile(`(?is)^\s*ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(\w+)\s+(ADD\s+COLUMN\s+IF\s+NOT\s+EXISTS\s.*)$`)
	addColRe   = regexp.MustCompile(`(?i)^ADD\s+COLUMN\s+IF\s+NOT\s+EXISTS\s+(\w+)\s+(.*)$`)
)

// addColumnsIfNotExists recognises ALTER TABLE t ADD COLUMN IF NOT EXISTS c type …[, ADD COLUMN IF NOT
// EXISTS …] (features that own their tables use it): SQLite has no IF NOT EXISTS there and adds one
// column per statement.
func addColumnsIfNotExists(query string) (string, [][2]string, bool) {
	m := alterAddRe.FindStringSubmatch(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	if m == nil {
		return "", nil, false
	}
	var cols [][2]string
	for _, part := range splitArgs(lex(m[2])) {
		cm := addColRe.FindStringSubmatch(strings.TrimSpace(join(part)))
		if cm == nil {
			return "", nil, false
		}
		cols = append(cols, [2]string{cm[1], cm[2]})
	}
	return m[1], cols, true
}

func addMissingColumns(ctx context.Context, q querier, tbl string, cols [][2]string) (pgconn.CommandTag, error) {
	have := map[string]bool{}
	if err := eachRow(ctx, q, `SELECT name FROM pragma_table_info(?1)`, []any{tbl}, func(rows *sql.Rows) error {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		have[strings.ToLower(n)] = true
		return nil
	}); err != nil {
		return pgconn.CommandTag{}, err
	}
	for _, c := range cols {
		if have[strings.ToLower(c[0])] {
			continue
		}
		if _, err := q.ExecContext(ctx, Translate("ALTER TABLE "+tbl+" ADD COLUMN "+c[0]+" "+c[1])); err != nil {
			return pgconn.CommandTag{}, mapErr(err)
		}
	}
	return pgconn.NewCommandTag("ALTER TABLE"), nil
}
