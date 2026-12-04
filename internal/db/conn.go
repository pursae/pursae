package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier runs SQL: what a pool, one acquired connection and a transaction all offer. The
// signatures are pgx's, so code written against *pgxpool.Pool or pgx.Tx takes a Querier unchanged
// (and pgx.BeginFunc accepts one).
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Conn is one connection taken from the pool for a while (session-level advisory locks, a
// restore that must stay on one backend). Release gives it back.
type Conn interface {
	Querier
	Release()
}

// DB is the database the store, settings and sessions run on. Today the only implementation is
// Postgres; the SQLite adapter (plan §3, Aşama 3.1) will implement the same interface, so the
// ~1,500 Exec/Query/QueryRow call sites do not change.
//
// Opening and closing a database (Connect, Close, pool statistics) stay with the owner of the
// concrete pool (cmd/wpgo, the CLI), not with this interface.
type DB interface {
	Querier
	// BeginTx starts a transaction with options (a read-only, repeatable-read snapshot for backups).
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
	// Acquire takes one connection from the pool; the caller must Release it.
	Acquire(ctx context.Context) (Conn, error)
	// Ping checks that the database answers.
	Ping(ctx context.Context) error
}

// Postgres is DB on a pgx pool. The pool's own methods (Config, Stat, Close, Reset) stay
// reachable through the embedded field for PostgreSQL-only code; see PgxPool.
type Postgres struct {
	*pgxpool.Pool
}

// NewPostgres wraps a pool. A nil pool gives a nil DB, so "no database" stays testable as nil.
func NewPostgres(pool *pgxpool.Pool) DB {
	if pool == nil {
		return nil
	}
	return &Postgres{Pool: pool}
}

// Acquire takes one connection from the pool (*pgxpool.Conn satisfies Conn).
func (p *Postgres) Acquire(ctx context.Context) (Conn, error) {
	c, err := p.Pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// PgxPool returns the pgx pool behind d, or nil when d is not PostgreSQL. It is the one door for
// code that needs the pool itself (its connection config for LISTEN or for a sandbox schema pool,
// Reset in tests). Each caller is PostgreSQL-only today and moves into the dialect package in
// Aşama 2.2 (db.Notify / db.Listen) or gets a SQLite path in Aşama 3.
func PgxPool(d DB) *pgxpool.Pool {
	if p, ok := d.(*Postgres); ok {
		return p.Pool
	}
	return nil
}

// ErrNotPostgres is returned by PostgreSQL-only features (the theme preview's schema sandbox) on
// another database.
var ErrNotPostgres = errors.New("db: this feature needs PostgreSQL")

var _ DB = (*Postgres)(nil)
