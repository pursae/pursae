// Package memtrim gives memory back to the operating system once the server goes quiet.
//
// After a burst of traffic the Go heap keeps the garbage of the last cycle and its free pages: the next
// collection comes only when the heap doubles or after two minutes, and the background scavenger returns
// pages slowly. Run notices that the process has stopped allocating much and collects then, when nobody
// waits for the CPU. It never runs under load and drops no cached data.
package memtrim

import (
	"context"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

const (
	// Interval is how often Run looks.
	Interval = 20 * time.Second
	// quietRate is the allocation rate (bytes per second) below which the server counts as quiet.
	quietRate = 1 << 20
	// minGain is the least reclaimable memory worth a collection.
	minGain = 16 << 20
)

// usage is what the runtime reports: bytes allocated since the start, bytes that are live after the last
// collection, and heap bytes held from the operating system.
type usage struct{ allocated, live, held uint64 }

func read() usage {
	s := []metrics.Sample{
		{Name: "/gc/heap/allocs:bytes"},
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
	}
	metrics.Read(s)
	return usage{s[0].Value.Uint64(), s[1].Value.Uint64(), s[2].Value.Uint64() + s[3].Value.Uint64() + s[4].Value.Uint64()}
}

// worth reports whether to collect now: quiet since prev, and enough to gain.
func worth(prev, cur usage, elapsed time.Duration) bool {
	if elapsed <= 0 || float64(cur.allocated-prev.allocated)/elapsed.Seconds() > quietRate {
		return false
	}
	return cur.held > cur.live+minGain
}

// Run looks every Interval until ctx ends.
func Run(ctx context.Context) {
	t := time.NewTicker(Interval)
	defer t.Stop()
	prev, at := read(), time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cur, now := read(), time.Now()
		if worth(prev, cur, now.Sub(at)) {
			debug.FreeOSMemory()
			cur = read()
		}
		prev, at = cur, now
	}
}
