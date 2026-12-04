package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Notifications between the processes sharing one database (settings cache, page cache purges).
// Code outside internal/db sends and receives them through Notify and Listen, never with
// pg_notify/LISTEN SQL of its own (the dialect lint, plan §8.2 rule 3). On PostgreSQL they are
// NOTIFY/LISTEN; the SQLite adapter will use an in-process channel (Aşama 3.6), since one process
// owns a SQLite database.
//
// Triggers in migrations that NOTIFY (0047, settings) stay SQL: they are part of the PostgreSQL schema.

// Notifier is implemented by a DB (and its transactions) that delivers notifications itself, in
// process (SQLite: one process owns the database file). A transaction delivers at commit.
type Notifier interface {
	NotifyLocal(channel, payload string)
}

// LocalListener is implemented by a DB whose Listen is in process.
type LocalListener interface {
	ListenLocal(channel string) Listener
}

// Notify sends payload on channel. On a transaction it is delivered when the transaction commits.
func Notify(ctx context.Context, q Querier, channel, payload string) error {
	if n, ok := q.(Notifier); ok {
		n.NotifyLocal(channel, payload)
		return nil
	}
	_, err := q.Exec(ctx, `SELECT pg_notify($1, $2)`, channel, payload)
	return err
}

// Listener receives the notifications of one channel on its own connection, opened outside the
// pool so closing the pool never waits for it.
type Listener interface {
	// Wait blocks until a notification arrives and returns its payload, or until ctx ends or the
	// connection fails (an error: the caller reconnects with a new Listen).
	Wait(ctx context.Context) (string, error)
	// Close ends the session.
	Close(ctx context.Context)
}

// Listen starts listening on channel. Notifications sent before Listen returns are not delivered:
// callers reload what they cache after Listen succeeds. On a database without notifications Wait
// only returns when ctx ends, so a caller's periodic reload is what keeps it in step. A DB that
// implements LocalListener (SQLite) delivers what Notify sends in this process.
func Listen(ctx context.Context, d DB, channel string) (Listener, error) {
	if l, ok := d.(LocalListener); ok {
		return l.ListenLocal(channel), nil
	}
	pool := PgxPool(d)
	if pool == nil {
		return idleListener{}, nil
	}
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		conn.Close(context.WithoutCancel(ctx))
		return nil, err
	}
	return pgListener{conn}, nil
}

type pgListener struct{ conn *pgx.Conn }

func (l pgListener) Wait(ctx context.Context) (string, error) {
	n, err := l.conn.WaitForNotification(ctx)
	if err != nil {
		return "", err
	}
	return n.Payload, nil
}

func (l pgListener) Close(ctx context.Context) { _ = l.conn.Close(ctx) }

type idleListener struct{}

func (idleListener) Wait(ctx context.Context) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func (idleListener) Close(context.Context) {}
