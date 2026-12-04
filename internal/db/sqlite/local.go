package sqlite

import (
	"context"
	"log/slog"
	"sync"

	"wpgo/internal/db"
)

// One process owns a SQLite database (a second `serve` is refused, Aşama 3.6), so the advisory
// locks and notifications PostgreSQL keeps for all sessions live in this process.

// locks is a set of named locks; each is a one-slot channel, so a wait can give up when ctx ends.
type locks struct {
	mu sync.Mutex
	m  map[string]chan struct{}
}

func (l *locks) slot(name string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]chan struct{}{}
	}
	c := l.m[name]
	if c == nil {
		c = make(chan struct{}, 1)
		l.m[name] = c
	}
	return c
}

// LockKeys implements db.Locker: session-level advisory locks, in process.
func (d *DB) LockKeys(ctx context.Context, keys []db.LockKey, try bool) (func(), bool, error) {
	var held []chan struct{}
	release := func() {
		for i := len(held) - 1; i >= 0; i-- {
			<-held[i]
		}
	}
	for _, k := range keys {
		c := d.locks.slot(k.String())
		if try {
			select {
			case c <- struct{}{}:
			default:
				release()
				return nil, false, nil
			}
		} else {
			select {
			case c <- struct{}{}:
			case <-ctx.Done():
				release()
				return nil, false, ctx.Err()
			}
		}
		held = append(held, c)
	}
	return release, true, nil
}

// XactLock implements db.XactLocker on the pool (a lock on a bare pool ends at once in PostgreSQL
// too). See tx.XactLock.
func (d *DB) XactLock(context.Context, db.LockKey) error { return nil }

// XactLock implements db.XactLocker: nothing to do. Every read-write transaction starts with
// BEGIN IMMEDIATE and SQLite runs one at a time, so the section is already serialised. A read-only
// transaction cannot write, which is all a transaction lock guards.
func (t *tx) XactLock(context.Context, db.LockKey) error { return nil }

// broker delivers notifications to the listeners of a channel in this process.
type broker struct {
	mu   sync.Mutex
	subs map[string]map[*listener]struct{}
	// post hands a notification nobody here listens to to the serving process (DB.post, watch.go).
	post func(channel, payload string)
}

// listenerBuffer is how many notifications a slow listener may fall behind before new ones are
// dropped (logged): the listeners reload their whole cache on a reconnect anyway.
const listenerBuffer = 1024

type listener struct {
	b       *broker
	channel string
	c       chan string
	once    sync.Once
	onClose func() // set before the listener is handed out
}

func (b *broker) listen(channel string) *listener {
	l := &listener{b: b, channel: channel, c: make(chan string, listenerBuffer)}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[string]map[*listener]struct{}{}
	}
	if b.subs[channel] == nil {
		b.subs[channel] = map[*listener]struct{}{}
	}
	b.subs[channel][l] = struct{}{}
	return l
}

// notify delivers payload to this process's listeners on channel and returns how many there are.
func (b *broker) notify(channel, payload string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	for l := range b.subs[channel] {
		select {
		case l.c <- payload:
		default:
			slog.Warn("sqlite: a notification listener is behind; dropped one", "channel", channel)
		}
	}
	return len(b.subs[channel])
}

// send is what Notify does: deliver here, or when nobody here listens on the channel (the CLI),
// leave it for the serving process.
func (b *broker) send(channel, payload string) {
	if b.notify(channel, payload) == 0 && b.post != nil {
		b.post(channel, payload)
	}
}

func (l *listener) Wait(ctx context.Context) (string, error) {
	select {
	case p := <-l.c:
		return p, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (l *listener) Close(context.Context) {
	l.once.Do(func() {
		l.b.mu.Lock()
		delete(l.b.subs[l.channel], l)
		l.b.mu.Unlock()
		if l.onClose != nil {
			l.onClose()
		}
	})
}

// NotifyLocal implements db.Notifier on the pool: delivered at once (to another process through
// the mailbox, watch.go).
func (d *DB) NotifyLocal(channel, payload string) { d.broker.send(channel, payload) }

// ListenLocal implements db.LocalListener: this process's notifications, and the ones other
// processes left in the mailbox (polled every WatchInterval).
func (d *DB) ListenLocal(channel string) db.Listener {
	l := d.broker.listen(channel)
	d.startWatch()
	return l
}

// ListenChangesLocal implements db.ChangeListener: ListenLocal plus an empty notification whenever
// the database changed (PRAGMA data_version), from this process or another.
func (d *DB) ListenChangesLocal(channel string) db.Listener { return d.listenChanges(channel) }

// NotifyLocal implements db.Notifier on a transaction: delivered when the outermost transaction
// commits, as PostgreSQL does; dropped on rollback.
func (t *tx) NotifyLocal(channel, payload string) {
	b := t.root().broker
	t.AfterCommit(func() { b.send(channel, payload) })
}

var (
	_ db.Locker         = (*DB)(nil)
	_ db.XactLocker     = (*DB)(nil)
	_ db.XactLocker     = (*tx)(nil)
	_ db.Notifier       = (*DB)(nil)
	_ db.Notifier       = (*tx)(nil)
	_ db.LocalListener  = (*DB)(nil)
	_ db.ChangeListener = (*DB)(nil)
)
