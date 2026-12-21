package db

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Advisory locks. Code outside internal/db takes them through these helpers, never with
// pg_advisory_* SQL of its own (the dialect lint, plan §8.2 rule 3), so the SQLite adapter can map
// them to its single writer and an in-process keyed mutex (Aşama 3.1).
//
// A LockKey names the lock exactly as the SQL it replaced did: the expression and its arguments are
// unchanged, so an old and a new binary running against one database during an update still take
// the same PostgreSQL lock.

type lockKind uint8

const (
	keyText   lockKind = iota + 1 // hashtextextended($1, 0): a bigint key from text
	keyText32                     // hashtext($1): an int4 key from text, as a bigint lock
	keyID                         // $1: a bigint key
	keyPair                       // $1, $2: the two-int4 form (class, id)
)

// LockKey identifies one advisory lock.
type LockKey struct {
	kind      lockKind
	text      string
	id        int64
	class, n2 int32
}

// KeyText is the lock hashtextextended(s, 0).
func KeyText(s string) LockKey { return LockKey{kind: keyText, text: s} }

// KeyText32 is the lock hashtext(s) (32-bit hash; kept for the keys that always used it).
func KeyText32(s string) LockKey { return LockKey{kind: keyText32, text: s} }

// KeyID is the lock with the bigint key id.
func KeyID(id int64) LockKey { return LockKey{kind: keyID, id: id} }

// KeyPair is the two-key lock (class, id).
func KeyPair(class, id int32) LockKey { return LockKey{kind: keyPair, class: class, n2: id} }

// sql returns the lock function's argument list and its arguments.
func (k LockKey) sql() (string, []any) {
	switch k.kind {
	case keyText:
		return `hashtextextended($1, 0)`, []any{k.text}
	case keyText32:
		return `hashtext($1)`, []any{k.text}
	case keyID:
		return `$1`, []any{k.id}
	case keyPair:
		return `$1, $2`, []any{k.class, k.n2}
	}
	panic("db: zero LockKey")
}

// String is a stable name of the lock, for dialects that keep locks in process (SQLite).
func (k LockKey) String() string {
	switch k.kind {
	case keyText:
		return "t:" + k.text
	case keyText32:
		return "t32:" + k.text
	case keyID:
		return "id:" + strconv.FormatInt(k.id, 10)
	case keyPair:
		return "p:" + strconv.FormatInt(int64(k.class), 10) + ":" + strconv.FormatInt(int64(k.n2), 10)
	}
	return ""
}

// Locker is implemented by a DB whose advisory locks are not PostgreSQL's (SQLite keeps them in
// process: one process owns the database file). LockKeys takes keys in order, waiting for each
// unless try is set; it returns ok false (and no error) when try finds one held, and release, which
// gives back what it took.
type Locker interface {
	LockKeys(ctx context.Context, keys []LockKey, try bool) (release func(), ok bool, err error)
}

// XactLocker is implemented by a transaction (or DB) whose dialect needs no transaction-scoped lock
// SQL: SQLite runs one write transaction at a time (BEGIN IMMEDIATE), which already serialises
// every section XactLock guards.
type XactLocker interface {
	XactLock(ctx context.Context, k LockKey) error
}

// XactLock takes the transaction-scoped lock k on tx, waiting for it. It is released when tx ends;
// on a bare pool it is released at once, so tx must be the transaction doing the guarded writes.
func XactLock(ctx context.Context, tx Querier, k LockKey) error {
	if x, ok := tx.(XactLocker); ok {
		return x.XactLock(ctx, k)
	}
	args, v := k.sql()
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+args+`)`, v...)
	return err
}

// Held is a set of session-level locks on one connection taken from the pool. The connection is
// usable for queries while the locks are held; Unlock releases the locks (in reverse order, even
// when ctx is already cancelled) and gives the connection back. Unlock is safe to call twice.
type Held struct {
	Conn
	release func()
	leave   func() // after the connection is back in the pool (lockGate)
	done    bool
}

// Unlock releases the locks and the connection.
func (h *Held) Unlock() {
	if h == nil || h.done {
		return
	}
	h.done = true
	h.release()
	h.Conn.Release()
	if h.leave != nil {
		h.leave()
	}
}

// pgRelease unlocks keys on conn in reverse order, even when ctx is already cancelled.
func pgRelease(ctx context.Context, conn Conn, keys []LockKey) func() {
	return func() {
		ctx := context.WithoutCancel(ctx)
		for i := len(keys) - 1; i >= 0; i-- {
			args, v := keys[i].sql()
			_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock(`+args+`)`, v...)
		}
	}
}

// Lock takes the session-level locks keys, in the order given, on one connection, waiting for each
// (on PostgreSQL at most lockWait, then ErrLockBusy). Callers that take several locks pass them in a
// fixed order so two of them cannot deadlock. On an error the locks already taken are released.
func Lock(ctx context.Context, d DB, keys ...LockKey) (*Held, error) {
	if len(keys) == 0 {
		return nil, errors.New("db: Lock without a key")
	}
	return lock(ctx, d, keys, false)
}

// TryLock takes the session-level lock k without waiting. It returns nil, nil when another session
// holds it.
func TryLock(ctx context.Context, d DB, k LockKey) (*Held, error) {
	return lock(ctx, d, []LockKey{k}, true)
}

func lock(ctx context.Context, d DB, keys []LockKey, try bool) (*Held, error) {
	if pool := PgxPool(d); pool != nil && !try {
		wait, cancel := context.WithTimeoutCause(ctx, lockWait, ErrLockBusy)
		defer cancel()
		leave, err := gateOf(pool).enter(wait, keys)
		if err != nil {
			return nil, lockErr(wait, err)
		}
		h, err := lockConn(wait, d, keys, false)
		if err != nil {
			leave()
			return nil, lockErr(wait, err)
		}
		h.leave = leave
		return h, nil
	}
	return lockConn(ctx, d, keys, try)
}

// ErrLockBusy is returned by Lock when the lock could not be taken within lockWait.
var ErrLockBusy = errors.New("The site is busy. Please try again in a moment.")

// lockWait bounds the wait for a lock on PostgreSQL.
var lockWait = 30 * time.Second

// lockErr is ErrLockBusy when lockWait ended the wait, else err.
func lockErr(wait context.Context, err error) error {
	if errors.Is(context.Cause(wait), ErrLockBusy) {
		return ErrLockBusy
	}
	return err
}

// lockGate keeps session locks from using up a PostgreSQL pool. A lock holder keeps one connection and
// usually needs a second one for its queries; if requests waited for locks while holding a connection
// each, they could take the whole pool and the holder would never finish. So requests of this process
// wait for each other here, without a connection, and at most half of the pool holds or waits for locks.
type lockGate struct {
	mu    sync.Mutex
	keys  map[string]*gateKey
	slots chan struct{}
}

type gateKey struct {
	held chan struct{} // capacity 1: full while the key is taken
	refs int
}

var lockGates sync.Map // *pgxpool.Pool → *lockGate

func gateOf(pool *pgxpool.Pool) *lockGate {
	if g, ok := lockGates.Load(pool); ok {
		return g.(*lockGate)
	}
	g, _ := lockGates.LoadOrStore(pool, newLockGate(int(pool.Config().MaxConns)))
	return g.(*lockGate)
}

func newLockGate(maxConns int) *lockGate {
	return &lockGate{keys: map[string]*gateKey{}, slots: make(chan struct{}, max(maxConns/2, 1))}
}

// enter takes the keys in order, then a slot, waiting until ctx ends. The returned func gives them back.
func (g *lockGate) enter(ctx context.Context, keys []LockKey) (func(), error) {
	var taken []string
	dropKeys := func() {
		for i := len(taken) - 1; i >= 0; i-- {
			g.unlockKey(taken[i], true)
		}
	}
	for _, k := range keys {
		name := k.String()
		if slices.Contains(taken, name) {
			continue
		}
		g.mu.Lock()
		e := g.keys[name]
		if e == nil {
			e = &gateKey{held: make(chan struct{}, 1)}
			g.keys[name] = e
		}
		e.refs++
		g.mu.Unlock()
		select {
		case e.held <- struct{}{}:
			taken = append(taken, name)
		case <-ctx.Done():
			g.unlockKey(name, false)
			dropKeys()
			return nil, ctx.Err()
		}
	}
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		dropKeys()
		return nil, ctx.Err()
	}
	return func() { <-g.slots; dropKeys() }, nil
}

// unlockKey drops one reference to the key, and the key itself when the caller held it.
func (g *lockGate) unlockKey(name string, held bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.keys[name]
	if held {
		<-e.held
	}
	if e.refs--; e.refs == 0 {
		delete(g.keys, name)
	}
}

func lockConn(ctx context.Context, d DB, keys []LockKey, try bool) (*Held, error) {
	conn, err := d.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	if l, ok := d.(Locker); ok {
		release, got, err := l.LockKeys(ctx, keys, try)
		if err != nil || !got {
			conn.Release()
			return nil, err
		}
		return &Held{Conn: conn, release: release}, nil
	}
	var taken []LockKey
	for _, k := range keys {
		args, v := k.sql()
		if try {
			var ok bool
			if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+args+`)`, v...).Scan(&ok); err != nil || !ok {
				pgRelease(ctx, conn, taken)()
				conn.Release()
				return nil, err
			}
		} else if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(`+args+`)`, v...); err != nil {
			pgRelease(ctx, conn, taken)()
			conn.Release()
			return nil, err
		}
		taken = append(taken, k)
	}
	return &Held{Conn: conn, release: pgRelease(ctx, conn, taken)}, nil
}
