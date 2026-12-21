package db

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Each LockKey must take the very PostgreSQL lock the SQL it replaced took, so an old and a new
// binary on one database (during a core update) still exclude each other: while the helper holds
// the lock, the old expression on another connection cannot get it. Skipped without
// PURSAE_TEST_ADMIN_DB.
func TestLockKeysMatchTheOldSQL(t *testing.T) {
	url := tempDatabase(t, "wpgo_locktest")
	// A key that does not match leaves two different locks; the deadline turns a wait on a lock the
	// test itself still holds into a failure instead of a hang.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	d := NewPostgres(pool)
	other, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close(context.Background()) })

	cases := []struct {
		name string
		key  LockKey
		old  string // pg_try_advisory_lock argument list as the code used to write it
		args []any
	}{
		{"text", KeyText("post:page:hello"), `hashtextextended($1, 0)`, []any{"post:page:hello"}},
		{"text32", KeyText32("plugin-event:p:h"), `hashtext('plugin-event:' || $1 || ':' || $2)`, []any{"p", "h"}},
		{"id", KeyID(7_356_002), `$1`, []any{int64(7_356_002)}},
		{"pair", KeyPair(0x50460003, int32(int64(5_000_000_000)%2147483647)), `$1::int, ($2::bigint % 2147483647)::int`, []any{int32(0x50460003), int64(5_000_000_000)}},
	}
	tryOld := func(c struct {
		name string
		key  LockKey
		old  string
		args []any
	}) bool {
		var ok bool
		if err := other.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+c.old+`)`, c.args...).Scan(&ok); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if ok {
			_, _ = other.Exec(ctx, `SELECT pg_advisory_unlock(`+c.old+`)`, c.args...)
		}
		return ok
	}
	for _, c := range cases {
		// Session lock.
		h, err := Lock(ctx, d, c.key)
		if err != nil {
			t.Fatalf("%s: Lock: %v", c.name, err)
		}
		if tryOld(c) {
			t.Errorf("%s: the old SQL got the lock Lock holds", c.name)
		}
		h.Unlock()
		h.Unlock() // twice is harmless
		if !tryOld(c) {
			t.Errorf("%s: the lock stayed held after Unlock", c.name)
		}
		// TryLock: free, then busy while the old SQL holds it.
		if h, err := TryLock(ctx, d, c.key); err != nil || h == nil {
			t.Fatalf("%s: TryLock on a free lock: %v, %v", c.name, h, err)
		} else {
			h.Unlock()
		}
		var ok bool
		if err := other.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+c.old+`)`, c.args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: old SQL lock: %v %v", c.name, ok, err)
		}
		if h, err := TryLock(ctx, d, c.key); err != nil || h != nil {
			h.Unlock()
			t.Errorf("%s: TryLock got a lock the old SQL holds (%v, %v)", c.name, h, err)
		}
		_, _ = other.Exec(ctx, `SELECT pg_advisory_unlock(`+c.old+`)`, c.args...)
		// Transaction lock.
		err = pgx.BeginFunc(ctx, d, func(tx pgx.Tx) error {
			if err := XactLock(ctx, tx, c.key); err != nil {
				return err
			}
			if tryOld(c) {
				t.Errorf("%s: the old SQL got the lock XactLock holds", c.name)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: XactLock: %v", c.name, err)
		}
		if !tryOld(c) {
			t.Errorf("%s: the transaction lock outlived its transaction", c.name)
		}
	}
}

// Requests for a held key wait without a slot, other keys go on, and a wait that ends leaves nothing.
func TestLockGate(t *testing.T) {
	g := newLockGate(4) // two slots
	bg := context.Background()
	leaveA, err := g.enter(bg, []LockKey{KeyText("a")})
	if err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(bg, 20*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.enter(short, []LockKey{KeyText("a")}); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("a held key: %v", err)
			}
		}()
	}
	leaveB, err := g.enter(bg, []LockKey{KeyText("b"), KeyText("b")})
	if err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	full, cancel2 := context.WithTimeout(bg, 20*time.Millisecond)
	defer cancel2()
	if _, err := g.enter(full, []LockKey{KeyText("c")}); err == nil {
		t.Error("a third holder with two slots")
	}
	leaveA()
	leaveB()
	if len(g.keys) != 0 || len(g.slots) != 0 {
		t.Errorf("left behind: %d keys, %d slots", len(g.keys), len(g.slots))
	}
}

// Many requests for few locks on a small pool all finish, although each holder needs a second connection.
func TestLockLeavesConnectionsForTheHolder(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(tempDatabase(t, "wpgo_lockpool"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 4
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	d := NewPostgres(pool)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := Lock(ctx, d, KeyText("order:"+strconv.Itoa(i%3)))
			if err != nil {
				t.Errorf("lock: %v", err)
				return
			}
			defer h.Unlock()
			if _, err := pool.Exec(ctx, `SELECT pg_sleep(0.01)`); err != nil {
				t.Errorf("the holder's query: %v", err)
			}
		}()
	}
	wg.Wait()
}
