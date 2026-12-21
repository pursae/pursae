// Command plugin-mem measures what loaded Wasm plugins cost in memory, phase by phase.
//
//	go run ./internal/plugins/cmd/plugin-mem [-calls n] [-settle d] name=plugin.wasm ...
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"strconv"
	"strings"
	"time"

	"wpgo/internal/plugins"
)

func mb(n uint64) float64 { return float64(n) / (1 << 20) }

// footprint is the physical memory of the process (macOS phys_footprint, Linux RSS), and its peak.
func footprint() (cur, peak float64) {
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		get := func(k string) float64 {
			m := regexp.MustCompile(k + `:\s+(\d+) kB`).FindSubmatch(b)
			if m == nil {
				return 0
			}
			n, _ := strconv.ParseFloat(string(m[1]), 64)
			return n / 1024
		}
		return get("VmRSS"), get("VmHWM")
	}
	out, _ := exec.Command("/usr/bin/footprint", "-f", "bytes", "-p", strconv.Itoa(os.Getpid())).Output() //nolint:gosec // G204: a fixed command and our own pid
	get := func(k string) float64 {
		m := regexp.MustCompile(k + `:\s+(\d+) B`).FindSubmatch(out)
		if m == nil {
			return 0
		}
		n, _ := strconv.ParseFloat(string(m[1]), 64)
		return n / (1 << 20)
	}
	return get("phys_footprint"), get("phys_footprint_peak")
}

func report(phase string) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	cur, peak := footprint()
	fmt.Printf("%-26s phys %7.1f  peak %7.1f | heap live %7.1f  inuse %7.1f  sys-released %7.1f MB\n",
		phase, cur, peak, mb(m.HeapAlloc), mb(m.HeapInuse), mb(m.Sys-m.HeapReleased))
}

func main() {
	calls := flag.Int("calls", 200, "the_content calls after loading")
	settle := flag.Duration("settle", 0, "wait before the last reading")
	prof := flag.String("heap", "", "write a heap profile here")
	codeDir := flag.String("codedir", "", "page machine code through files in this directory (Linux)")
	manifests := flag.String("manifests", "examples/plugins", "directory with <name>/plugin.json")
	flag.Parse()
	ctx := context.Background()
	report("start")
	rt, err := plugins.NewRuntime(ctx, plugins.NewRegistry(), plugins.Config{CodeDir: *codeDir})
	if err != nil {
		panic(err)
	}
	report("runtime")
	host := plugins.NewMemoryHost()
	start := time.Now()
	for _, path := range flag.Args() {
		slug := strings.TrimSuffix(filepath.Base(path), ".wasm")
		wasm, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		raw, err := os.ReadFile(filepath.Join(*manifests, slug, "plugin.json"))
		if err != nil {
			panic(err)
		}
		var m plugins.Manifest
		if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&m); err != nil {
			panic(err)
		}
		if _, err := rt.Load(ctx, &plugins.Package{Manifest: &m, Wasm: wasm}, m.Permissions, host); err != nil {
			panic(err)
		}
		debug.FreeOSMemory() // as the server does after each load
	}
	fmt.Printf("loaded %d plugins in %s\n", flag.NArg(), time.Since(start).Round(time.Millisecond))
	report("loaded (no gc)")
	runtime.GC()
	runtime.GC()
	report("loaded + gc")
	body := "<p>" + strings.Repeat("lorem ipsum dolor ", 500) + "</p>"
	t := time.Now()
	for i := 0; i < *calls; i++ {
		rt.Hooks().ApplyFilters(ctx, "the_content", body)
	}
	if *calls > 0 {
		fmt.Printf("%d the_content calls, %s each\n", *calls, time.Since(t)/time.Duration(*calls))
	}
	runtime.GC()
	time.Sleep(*settle)
	report("after calls + gc")
	if *prof != "" {
		f, _ := os.Create(*prof)
		_ = pprof.WriteHeapProfile(f)
		_ = f.Close()
	}
	runtime.KeepAlive(rt)
}
