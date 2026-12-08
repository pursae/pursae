package server

import (
	"context"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
	"time"
)

// safeGo runs fn on a new goroutine that cannot take the process down. A panic in a goroutine
// is not caught by gin's recovery or the scheduler's: it ends the whole server, and background
// work handles visitors' and plugins' data (images to optimize, webhook payloads, imports,
// remote responses). The panic is logged with its stack under name and the goroutine ends;
// fn's deferred calls still run. Every go statement in this package goes through safeGo or
// goBackground, except the few that only wait on a WaitGroup.
func safeGo(name string, fn func()) {
	safeGoRunning.Add(1)
	go func() {
		defer safeGoRunning.Add(-1)
		defer recoverGoroutine(name)
		fn()
	}()
}

// safeGoRunning counts the safeGo goroutines still running; Close waits for it to reach zero
// (bounded by its context) before the database pool closes. A counter rather than a WaitGroup:
// safeGo may start work while Close waits, which a WaitGroup forbids.
var safeGoRunning atomic.Int64

// closeDrainsSafeGo says whether Close waits for safeGoRunning. The counter is the process's, not
// one Server's: a process serves one Server, but the package tests start ~1000, and one test's
// leftover goroutine would hold every later test's Close for its whole deadline. The tests turn it
// off (server_test.go); TestWaitSafeGo checks waitSafeGo itself.
var closeDrainsSafeGo = true

// waitSafeGo waits until no safeGo goroutine runs or ctx ends; it reports whether they finished.
// Long work started with safeGo must stop on its own context; this only gives it the chance.
func waitSafeGo(ctx context.Context) bool {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for safeGoRunning.Load() > 0 {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
	}
	return true
}

// recoverGoroutine is the deferred recover of safeGo and goBackground: it must be the deferred
// function itself for recover to stop the panic.
func recoverGoroutine(name string) {
	if r := recover(); r != nil {
		slog.Error("background goroutine panicked", "goroutine", name, "panic", r, "stack", string(debug.Stack()))
	}
}

// safeAfterFunc is time.AfterFunc whose callback cannot take the process down: the callback runs on
// its own goroutine like a go statement, so a panic in it is logged under name instead of ending the
// server (the same rule as safeGo).
func safeAfterFunc(name string, d time.Duration, fn func()) *time.Timer {
	return time.AfterFunc(d, func() {
		defer recoverGoroutine(name)
		fn()
	})
}
