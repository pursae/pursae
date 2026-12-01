package main

import (
	"os"
	"strconv"
)

// gcFloorMB is how much untouched address space counts as live heap for the garbage collector.
//
// Go starts a collection when the heap grows to GOGC percent over the live heap. Parsing templates and
// compiling regular expressions on first use (instead of at start-up) made the idle live heap about
// 12 MiB smaller, so the collector's goal fell with it and it ran about 60% more often under load, which
// cost around 5% CPU per request. A []byte that is never touched stays virtual memory (it is not part of
// the resident set) and puts the goal back where it was, so the memory saved at idle is kept and the
// collector's rhythm under load is unchanged.
//
// PURSAE_GC_FLOOR_MB overrides the size: 0 turns the floor off (lowest memory at light load, more
// collections), larger values collect less often at the price of a higher heap between collections.
const gcFloorMB = 12

var gcFloor []byte // referenced by this package-level variable, so it stays live

// gcFloorBytes is the size of the allocated floor in bytes (0 when it is off).
func gcFloorBytes() int { return len(gcFloor) }

// gcFloorSize is the floor in MiB for a PURSAE_GC_FLOOR_MB value; empty or invalid keeps the default.
func gcFloorSize(env string) int {
	if n, err := strconv.Atoi(env); err == nil && n >= 0 && n <= 1024 {
		return n
	}
	return gcFloorMB
}

func init() {
	if mb := gcFloorSize(os.Getenv("PURSAE_GC_FLOOR_MB")); mb > 0 {
		gcFloor = make([]byte, mb<<20)
	}
}
