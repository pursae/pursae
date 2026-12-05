package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"sync"
	"time"
)

// What another process changed (plan for #285, Aşama 3.6). One process serves a SQLite site
// (dbopen.LockServe) but the CLI runs next to it, as a separate process with its own pool. On
// PostgreSQL the CLI's changes reach the server through NOTIFY: the settings trigger (migration
// 0047) and the page cache purges the CLI sends. On SQLite:
//
//   - Notifications a process sends while nobody in it listens on the channel (the CLI) go to a
//     small mailbox database next to the site's file (<file>-notify). The serving process polls it
//     every WatchInterval and delivers them to its own listeners, skipping its own.
//   - A listener that asked for changes too (db.ListenChanges: the settings cache) is also woken,
//     with an empty payload, whenever PRAGMA data_version says the database changed. That covers
//     what a trigger would announce on PostgreSQL, whichever statement made the change. data_version
//     also moves on this process's own writes (they use other connections): the woken listener
//     re-reads, which is cheap for what uses it.
//
// The watcher starts with the first listener and stops when the DB is closed.

// WatchInterval is how often the watcher polls. Tests shorten it.
var WatchInterval = 2 * time.Second

// mailboxKeep is how long a mailbox row is kept: long enough for a server that is busy or
// restarting to read it, short enough that the file stays tiny when no server runs.
const mailboxKeep = 10 * time.Minute

// MailboxPath is the mailbox database of a site database file.
func MailboxPath(dbPath string) string { return dbPath + "-notify" }

type watcher struct {
	mu      sync.Mutex
	started bool
	closed  bool
	stop    chan struct{}
	done    chan struct{}

	originOnce sync.Once
	origin     string // this DB's id in the mailbox

	mboxMu sync.Mutex
	mbox   *sql.DB // opened on first use

	changes map[string]int // channels whose listeners also want data_version wake-ups → count
}

func (d *DB) originID() string {
	d.watch.originOnce.Do(func() {
		var b [8]byte
		_, _ = rand.Read(b[:])
		d.watch.origin = hex.EncodeToString(b[:])
	})
	return d.watch.origin
}

// mailbox opens the mailbox database (creating it when create is set). Nil, nil when it does not
// exist and create is false.
func (d *DB) mailbox(create bool) (*sql.DB, error) {
	w := &d.watch
	w.mboxMu.Lock()
	defer w.mboxMu.Unlock()
	if w.mbox != nil {
		return w.mbox, nil
	}
	path := MailboxPath(d.path)
	if !create {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
	}
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", BusyTimeoutMS))
	if err := createPrivate(path); err != nil {
		return nil, err
	}
	m, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	m.SetMaxOpenConns(1)
	if _, err := m.Exec(`CREATE TABLE IF NOT EXISTS notifications (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		origin TEXT NOT NULL,
		channel TEXT NOT NULL,
		payload TEXT NOT NULL,
		at INTEGER NOT NULL)`); err != nil {
		m.Close()
		return nil, err
	}
	w.mbox = m
	return m, nil
}

// post leaves a notification in the mailbox for the serving process, and drops old rows.
func (d *DB) post(channel, payload string) {
	m, err := d.mailbox(true)
	if err == nil {
		now := time.Now()
		_, err = m.Exec(`INSERT INTO notifications (origin, channel, payload, at) VALUES (?, ?, ?, ?)`,
			d.originID(), channel, payload, now.UnixMilli())
		if err == nil {
			_, _ = m.Exec(`DELETE FROM notifications WHERE at < ?`, now.Add(-mailboxKeep).UnixMilli())
		}
	}
	if err != nil {
		slog.Warn("sqlite: could not leave a notification for the server", "channel", channel, "err", err)
	}
}

// listenChanges registers a listener that also wants data_version wake-ups and starts the watcher.
func (d *DB) listenChanges(channel string) *listener {
	l := d.broker.listen(channel)
	d.watch.mu.Lock()
	if d.watch.changes == nil {
		d.watch.changes = map[string]int{}
	}
	d.watch.changes[channel]++
	d.watch.mu.Unlock()
	l.onClose = func() {
		d.watch.mu.Lock()
		if d.watch.changes[channel]--; d.watch.changes[channel] <= 0 {
			delete(d.watch.changes, channel)
		}
		d.watch.mu.Unlock()
	}
	d.startWatch()
	return l
}

// startWatch starts the polling goroutine once (not after Close).
func (d *DB) startWatch() {
	w := &d.watch
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started || w.closed {
		return
	}
	w.started = true
	w.stop, w.done = make(chan struct{}), make(chan struct{})
	go d.runWatch(w.stop, w.done)
}

// stopWatch ends the watcher and closes the mailbox (DB.Close).
func (d *DB) stopWatch() {
	w := &d.watch
	w.mu.Lock()
	w.closed = true
	stop, done := w.stop, w.done
	w.stop = nil
	w.mu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
	w.mboxMu.Lock()
	if w.mbox != nil {
		_ = w.mbox.Close()
		w.mbox = nil
	}
	w.mboxMu.Unlock()
}

func (d *DB) runWatch(stop, done chan struct{}) {
	defer close(done)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	// data_version is per connection: hold one, outside the pool so the pool keeps its size.
	ver, err := sql.Open("sqlite", DSN(d.path))
	if err != nil {
		slog.Warn("sqlite: change watcher not started", "err", err)
		return
	}
	defer ver.Close()
	ver.SetMaxOpenConns(1)
	ver.SetConnMaxIdleTime(0)
	ver.SetConnMaxLifetime(0)
	conn, err := ver.Conn(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("sqlite: change watcher not started", "err", err)
		}
		return
	}
	defer conn.Close()
	dataVersion := func() (int64, error) {
		var v int64
		err := conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&v)
		return v, err
	}
	lastVer, err := dataVersion()
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("sqlite: change watcher not started", "err", err)
		}
		return
	}
	// Mailbox rows from before the first listener are not delivered: listeners re-read what they
	// cache when they start (db.Listen).
	lastID := d.mailboxMaxID(ctx)

	t := time.NewTicker(WatchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if v, err := dataVersion(); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("sqlite: change watcher", "err", err)
		} else if v != lastVer {
			lastVer = v
			d.watch.mu.Lock()
			channels := make([]string, 0, len(d.watch.changes))
			for ch := range d.watch.changes {
				channels = append(channels, ch)
			}
			d.watch.mu.Unlock()
			for _, ch := range channels {
				d.broker.notify(ch, "")
			}
		}
		lastID = d.deliverMailbox(ctx, lastID)
	}
}

func (d *DB) mailboxMaxID(ctx context.Context) int64 {
	m, err := d.mailbox(false)
	if err != nil || m == nil {
		return 0
	}
	var id sql.NullInt64
	_ = m.QueryRowContext(ctx, `SELECT max(id) FROM notifications`).Scan(&id)
	return id.Int64
}

// deliverMailbox hands the other processes' notifications newer than after to this process's
// listeners and returns the newest id seen.
func (d *DB) deliverMailbox(ctx context.Context, after int64) int64 {
	m, err := d.mailbox(false)
	if err != nil || m == nil {
		return after
	}
	rows, err := m.QueryContext(ctx, `SELECT id, origin, channel, payload FROM notifications WHERE id > ? ORDER BY id`, after)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("sqlite: reading the notification mailbox", "err", err)
		}
		return after
	}
	defer rows.Close()
	self := d.originID()
	for rows.Next() {
		var id int64
		var origin, channel, payload string
		if err := rows.Scan(&id, &origin, &channel, &payload); err != nil {
			return after
		}
		after = id
		if origin != self {
			d.broker.notify(channel, payload)
		}
	}
	if err := rows.Err(); err != nil && ctx.Err() == nil {
		slog.Warn("sqlite: reading the notification mailbox", "err", err)
	}
	return after
}
