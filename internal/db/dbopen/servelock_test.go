package dbopen

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestLockServe: a second serve on the same SQLite file is refused with the holder's pid; after
// release (or a crash, when the OS drops the lock) the next one gets it. PostgreSQL is never locked.
func TestLockServe(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "site.db")
	a, err := Open(ctx, "sqlite://"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer Close(a)
	b, err := Open(ctx, "sqlite://"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer Close(b)

	release, err := LockServe(a)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(ServeLockPath(path)); strings.TrimSpace(string(b)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("lock file holds %q", b)
	}
	_, err = LockServe(b)
	if !errors.Is(err, ErrServing) {
		t.Fatalf("second LockServe = %v, want ErrServing", err)
	}
	if !strings.Contains(err.Error(), "pid "+strconv.Itoa(os.Getpid())) || !strings.Contains(err.Error(), path) {
		t.Fatalf("message does not name the holder and the file: %v", err)
	}
	release()
	release() // twice is fine
	release2, err := LockServe(b)
	if err != nil {
		t.Fatalf("LockServe after release: %v", err)
	}
	release2()

	// The CLI does not take the lock: opening and writing while a server holds it works.
	release, err = LockServe(a)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := b.Exec(ctx, `CREATE TABLE t (x integer)`); err != nil {
		t.Fatalf("a second connection cannot write while serve holds the lock: %v", err)
	}
}

func TestLockServeNotSQLite(t *testing.T) {
	release, err := LockServe(nil)
	if err != nil || release == nil {
		t.Fatalf("LockServe(non-SQLite) = %v", err)
	}
	release()
}
