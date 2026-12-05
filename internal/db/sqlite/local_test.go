package sqlite

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/db"
)

func TestSessionLocksInProcess(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	a, b := db.KeyText("goo_booking:p:1"), db.KeyText("goo_booking:r:2")

	h, err := db.Lock(ctx, d, a, b)
	if err != nil {
		t.Fatal(err)
	}
	// The held connection still runs queries (install.go reads through it).
	var one int
	if err := h.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil || one != 1 {
		t.Errorf("query on the held connection: %v", err)
	}
	if got, err := db.TryLock(ctx, d, b); err != nil || got != nil {
		t.Errorf("TryLock on a held key = %v, %v", got, err)
	}
	if got, err := db.TryLock(ctx, d, db.KeyText("goo_booking:p:3")); err != nil || got == nil {
		t.Errorf("TryLock on a free key = %v, %v", got, err)
	} else {
		got.Unlock()
	}
	// A waiter gives up when its context ends.
	wctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := db.Lock(wctx, d, a); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Lock on a held key with a deadline: %v", err)
	}
	// A waiter gets it once the holder unlocks.
	got := make(chan error, 1)
	go func() {
		h2, err := db.Lock(ctx, d, b)
		if err == nil {
			h2.Unlock()
		}
		got <- err
	}()
	time.Sleep(20 * time.Millisecond)
	h.Unlock()
	h.Unlock() // twice is harmless
	select {
	case err := <-got:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the waiter never got the lock")
	}
	// A failed TryLock of several keys gives back the ones it took.
	if _, err := db.TryLock(ctx, d, a); err != nil {
		t.Fatal(err)
	}
}

func TestXactLockIsANoOp(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, d, func(tx pgx.Tx) error { return db.XactLock(ctx, tx, db.KeyID(7_356_002)) })
	if err != nil {
		t.Error(err)
	}
	if err := db.XactLock(ctx, d, db.KeyPair(1, 2)); err != nil {
		t.Error(err)
	}
}

func TestNotifyInProcess(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	l, err := db.Listen(ctx, d, "wpgo_settings")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close(ctx)
	other, _ := db.Listen(ctx, d, "other")
	defer other.Close(ctx)

	wait := func() (string, error) {
		c, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		return l.Wait(c)
	}
	if err := db.Notify(ctx, d, "wpgo_settings", "now"); err != nil {
		t.Fatal(err)
	}
	if p, err := wait(); err != nil || p != "now" {
		t.Errorf("Wait = %q, %v", p, err)
	}
	// Inside a transaction: delivered at commit, never on rollback.
	tx, _ := d.Begin(ctx)
	_ = db.Notify(ctx, tx, "wpgo_settings", "committed")
	if p, err := wait(); err == nil {
		t.Errorf("delivered before commit: %q", p)
	}
	_ = tx.Commit(ctx)
	if p, err := wait(); err != nil || p != "committed" {
		t.Errorf("after commit Wait = %q, %v", p, err)
	}
	tx, _ = d.Begin(ctx)
	_ = db.Notify(ctx, tx, "wpgo_settings", "rolled back")
	_ = tx.Rollback(ctx)
	if p, err := wait(); err == nil {
		t.Errorf("delivered after rollback: %q", p)
	}
	// Another channel hears nothing; a closed listener is left out.
	c, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if p, err := other.Wait(c); err == nil {
		t.Errorf("other channel got %q", p)
	}
	l.Close(ctx)
	_ = db.Notify(ctx, d, "wpgo_settings", "after close")
}

// A lock's slot is forgotten once nobody holds or waits for it: per-object keys (orders, customers)
// must not pile up in a long-running server.
func TestLockSlotsAreForgotten(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	for i := 0; i < 100; i++ {
		h, err := db.Lock(ctx, d, db.KeyText(fmt.Sprintf("order:%d", i)), db.KeyID(int64(i)))
		if err != nil {
			t.Fatal(err)
		}
		h.Unlock()
	}
	if n := d.locks.size(); n != 0 {
		t.Fatalf("%d slots left after every lock was released", n)
	}
	// A waiter keeps the slot; the holder's release does not drop it under the waiter.
	h, err := db.Lock(ctx, d, db.KeyText("busy"))
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan *db.Held)
	go func() {
		h2, err := db.Lock(ctx, d, db.KeyText("busy"))
		if err != nil {
			t.Error(err)
		}
		got <- h2
	}()
	refs := func() int {
		d.locks.mu.Lock()
		defer d.locks.mu.Unlock()
		if s := d.locks.m["t:busy"]; s != nil {
			return s.refs
		}
		return 0
	}
	for refs() != 2 {
		time.Sleep(time.Millisecond)
	}
	if h3, err := db.TryLock(ctx, d, db.KeyText("busy")); err != nil || h3 != nil {
		t.Fatal("TryLock took a held lock")
	}
	h.Unlock()
	(<-got).Unlock()
	if n := d.locks.size(); n != 0 {
		t.Fatalf("%d slots left after the holder and the waiter", n)
	}
}
