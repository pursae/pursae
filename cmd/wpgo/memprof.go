//go:build memprof

package main

// Development builds only (go build -tags "nodynamic memprof"): net/http/pprof on PURSAE_PPROF_ADDR and
// GET /mem, the runtime's memory numbers after an optional forced collection (?gc=1).

import (
	"encoding/json"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"runtime"
)

func init() {
	addr := os.Getenv("PURSAE_PPROF_ADDR")
	if addr == "" {
		return
	}
	http.HandleFunc("/mem", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("gc") != "" {
			runtime.GC()
			runtime.GC()
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		_ = json.NewEncoder(w).Encode(map[string]uint64{
			"heap_alloc": m.HeapAlloc, "heap_inuse": m.HeapInuse, "heap_idle": m.HeapIdle, "heap_released": m.HeapReleased,
			"stack": m.StackInuse, "gc_sys": m.GCSys, "other_sys": m.OtherSys, "sys": m.Sys,
			"next_gc": m.NextGC, "total_alloc": m.TotalAlloc, "mallocs": m.Mallocs, "num_gc": uint64(m.NumGC),
		})
	})
	go func() { log.Printf("pprof: %v", http.ListenAndServe(addr, nil)) }()
}
