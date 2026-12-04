package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"wpgo/internal/db"
)

// Two *DB on one file stand for two processes (the server and the CLI): separate pools,
// brokers and mailbox origins, as two processes would have.
func openPair(t *testing.T) (server, cli *DB) {
	t.Helper()
	old := WatchInterval
	WatchInterval = 20 * time.Millisecond
	t.Cleanup(func() { WatchInterval = old })
	path := filepath.Join(t.TempDir(), "site.db")
	ctx := context.Background()
	var err error
	if server, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	if cli, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	return server, cli
}

func waitPayload(t *testing.T, l db.Listener, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		got, err := l.Wait(ctx)
		if err != nil {
			t.Fatalf("waiting for %q: %v", want, err)
		}
		if got == want {
			return
		}
	}
}

func expectNothing(t *testing.T, l db.Listener, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	if got, err := l.Wait(ctx); err == nil {
		t.Fatalf("unexpected notification %q", got)
	}
}

// TestChangeListenerSeesOtherProcess: a change committed through another pool (the CLI) wakes a
// db.ListenChanges listener with an empty payload; a plain listener is not woken by it.
func TestChangeListenerSeesOtherProcess(t *testing.T) {
	server, cli := openPair(t)
	ctx := context.Background()
	if _, err := server.Exec(ctx, `CREATE TABLE kv (k text PRIMARY KEY, v text)`); err != nil {
		t.Fatal(err)
	}
	changes, err := db.ListenChanges(ctx, server, "wpgo_settings")
	if err != nil {
		t.Fatal(err)
	}
	defer changes.Close(ctx)
	plain, err := db.Listen(ctx, server, "wpgo_cache_purge")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close(ctx)
	time.Sleep(3 * WatchInterval) // the watcher has read its first data_version
	if _, err := cli.Exec(ctx, `INSERT INTO kv VALUES ('a', '1')`); err != nil {
		t.Fatal(err)
	}
	waitPayload(t, changes, "")
	expectNothing(t, plain, 10*WatchInterval)

	// A closed change listener stops the wake-ups for its channel.
	changes.Close(ctx)
	server.watch.mu.Lock()
	n := len(server.watch.changes)
	server.watch.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d change channels left after Close", n)
	}
}

// TestMailboxDeliversToServer: what the CLI notifies, with nobody listening in its own process,
// reaches the server's listeners; a rolled back transaction sends nothing; the server's own
// notifications are delivered once (not again through the mailbox).
func TestMailboxDeliversToServer(t *testing.T) {
	server, cli := openPair(t)
	ctx := context.Background()
	l, err := db.Listen(ctx, server, "wpgo_cache_purge")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close(ctx)
	time.Sleep(3 * WatchInterval)

	if err := db.Notify(ctx, cli, "wpgo_cache_purge", "from-cli"); err != nil {
		t.Fatal(err)
	}
	waitPayload(t, l, "from-cli")

	tx, err := cli.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Notify(ctx, tx, "wpgo_cache_purge", "rolled-back")
	_ = tx.Rollback(ctx)
	tx, err = cli.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Notify(ctx, tx, "wpgo_cache_purge", "committed")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := l.Wait(ctx)
	if err != nil || got != "committed" {
		t.Fatalf("after the commit: %q, %v (the rolled back notification must not arrive)", got, err)
	}

	if err := db.Notify(ctx, server, "wpgo_cache_purge", "own"); err != nil {
		t.Fatal(err)
	}
	waitPayload(t, l, "own")
	expectNothing(t, l, 10*WatchInterval)
	if _, err := os.Stat(MailboxPath(server.Path())); err != nil {
		t.Fatalf("mailbox: %v", err)
	}
}

// TestMailboxSkipsOldNotifications: what the CLI sent while no server listened is not replayed
// when one starts (listeners re-read their cache when they start).
func TestMailboxSkipsOldNotifications(t *testing.T) {
	server, cli := openPair(t)
	ctx := context.Background()
	_ = db.Notify(ctx, cli, "wpgo_cache_purge", "stale")
	l, err := db.Listen(ctx, server, "wpgo_cache_purge")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close(ctx)
	expectNothing(t, l, 10*WatchInterval)
	_ = db.Notify(ctx, cli, "wpgo_cache_purge", "fresh")
	waitPayload(t, l, "fresh")
}

// TestCloseStopsWatcher: Close ends the watcher goroutine and is safe with listeners still open.
func TestCloseStopsWatcher(t *testing.T) {
	server, _ := openPair(t)
	ctx := context.Background()
	l, _ := db.ListenChanges(ctx, server, "x")
	done := server.watch.done
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("watcher still running after Close")
	}
	l.Close(ctx)
	server.startWatch() // after Close: a no-op
	if server.watch.started && server.watch.stop != nil {
		t.Fatal("watcher restarted after Close")
	}
}

// TestJobClaimsAreExclusive: the job runner's claim (scheduler.go runDueJobs: UPDATE … WHERE id IN
// (SELECT … FOR UPDATE SKIP LOCKED) RETURNING) gives every job to exactly one runner on SQLite,
// where the translation drops the row locks: the UPDATE runs under the database's write lock.
func TestJobClaimsAreExclusive(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	const jobs, runners = 300, 8
	for i := 0; i < jobs; i++ {
		if _, err := d.Exec(ctx, `INSERT INTO jobs (name, run_at) VALUES ($1, now() - interval '1 minute')`, "job"); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	claimed := map[int64]string{}
	var wg sync.WaitGroup
	errs := make(chan error, runners)
	for r := 0; r < runners; r++ {
		worker := string(rune('a' + r))
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				rows, err := d.Query(ctx, `UPDATE jobs SET status = 'running', locked_by = $1, locked_at = now()
		WHERE id IN (SELECT id FROM jobs WHERE status = 'queued' AND run_at <= now() ORDER BY run_at LIMIT 20 FOR UPDATE SKIP LOCKED)
		RETURNING id, name, payload, recurrence, attempts`, worker)
				if err != nil {
					errs <- err
					return
				}
				n := 0
				for rows.Next() {
					var id int64
					var name, rec string
					var payload map[string]any
					var attempts int
					if err := rows.Scan(&id, &name, &payload, &rec, &attempts); err != nil {
						errs <- err
						rows.Close()
						return
					}
					n++
					mu.Lock()
					if by, dup := claimed[id]; dup {
						errs <- &dupErr{id, by, worker}
					}
					claimed[id] = worker
					mu.Unlock()
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					errs <- err
					return
				}
				if n == 0 {
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(claimed) != jobs {
		t.Fatalf("claimed %d of %d jobs", len(claimed), jobs)
	}
}

type dupErr struct {
	id     int64
	by, to string
}

func (e *dupErr) Error() string {
	return "job claimed twice: " + e.by + " and " + e.to
}
