package dbopen

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"wpgo/internal/db"
	"wpgo/internal/db/sqlite"
)

// One process serves a SQLite site. Its advisory locks and notifications live in that process
// (internal/db/sqlite/local.go) and SQLite lets one writer in at a time, so a second `serve` on the
// same file would break the locks the code relies on (bookings, subscriptions, the job runner's
// session locks). The CLI is still welcome: its writes are short, and the server picks up what it
// changed (sqlite.DB's change watcher). PostgreSQL has no such limit.

// ErrServing is returned by LockServe when another process already serves the database.
var ErrServing = errors.New("dbopen: another process is serving this SQLite database")

// ServeLockPath is the lock file of a SQLite database file: next to it, not one of SQLite's own
// files (-wal, -shm, -journal).
func ServeLockPath(dbPath string) string { return dbPath + "-serve.lock" }

// LockServe makes sure only one `serve` runs on d: on SQLite it takes an exclusive, non-blocking
// lock on ServeLockPath and writes this process id into it; release drops the lock. The operating
// system drops it too when the process exits or execs (a core update's restart: the file is
// close-on-exec), so a crash never leaves a stale lock. On PostgreSQL it does nothing: any number
// of instances share one database.
func LockServe(d db.DB) (release func(), err error) {
	s, ok := d.(*sqlite.DB)
	if !ok {
		return func() {}, nil
	}
	path := ServeLockPath(s.Path())
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("serve lock: %w", err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		if errors.Is(err, errLocked) {
			by := ""
			if pid := readPID(path); pid > 0 {
				by = " (pid " + strconv.Itoa(pid) + ")"
			}
			return nil, fmt.Errorf("%w%s: %s. A SQLite site is served by one process; stop the other one first "+
				"(the CLI can run next to it), or move the site to PostgreSQL to run several instances", ErrServing, by, s.Path())
		}
		return nil, fmt.Errorf("serve lock %s: %w", path, err)
	}
	// Who holds it, for the message above. Best effort: the lock is what counts.
	if err := f.Truncate(0); err == nil {
		_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	released := false
	return func() {
		if released {
			return
		}
		released = true
		_ = f.Truncate(0)
		_ = unlockFile(f)
		_ = f.Close()
	}, nil
}

// errLocked is what lockFile returns when another process holds the lock.
var errLocked = errors.New("locked")

func readPID(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}
