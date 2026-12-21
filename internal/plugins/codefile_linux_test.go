package plugins

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// mappingAt returns the /proc/self/maps line that starts at the address of code.
func mappingAt(t *testing.T, code []byte) string {
	t.Helper()
	maps, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		t.Skip(err)
	}
	start := fmt.Sprintf("%x-", uintptr(unsafe.Pointer(unsafe.SliceData(code))))
	for _, line := range strings.Split(string(maps), "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, "0"), start) {
			return line
		}
	}
	return ""
}

func TestCodeIsFileBacked(t *testing.T) {
	dir := t.TempDir()
	rt := newTestRuntime(t, Config{CodeDir: dir, CallTimeout: 100 * time.Millisecond, MaxFailures: 100})
	host := &slowHost{MemoryHost: NewMemoryHost()}
	p := loadPlugin(t, rt, "internal/plugins/testdata/hostbench", host)
	code, err := executableOf(p.mod)
	if err != nil {
		t.Fatal(err)
	}
	if err := fileBackCode(p.mod, dir); errors.Is(err, errNoCodeFile) {
		t.Skip(err) // the temporary directory is on tmpfs
	} else if err != nil {
		t.Fatal(err)
	}
	if line := mappingAt(t, code); !strings.Contains(line, "r-xp") || !strings.Contains(line, "(deleted)") {
		t.Fatalf("code mapping: %q", line)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("files left behind: %v", left)
	}
	ctx := context.Background()
	for range 3 { // calls, a timeout and a new instance all run on the mapped code
		if got := rt.Hooks().ApplyFilters(ctx, "hostbench", "x", "translate", 5); got != "x" {
			t.Fatalf("got %v", got)
		}
		host.delay = 150 * time.Millisecond
		rt.Hooks().ApplyFilters(ctx, "hostbench", "x", "option", 1)
		host.delay = 0
		runtime.GC()
	}
	if err := rt.Unload(ctx, p.Slug()); err != nil {
		t.Fatal(err)
	}
	p = nil
	for range 5 { // wazero's finalizer unmaps the code
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCodeStaysInMemoryWithoutDirectory(t *testing.T) {
	rt := newTestRuntime(t, Config{CodeDir: "/nonexistent"})
	p := loadPlugin(t, rt, "internal/plugins/testdata/hostbench", NewMemoryHost())
	if got := rt.Hooks().ApplyFilters(context.Background(), "hostbench", "x", "option", 1); got != "x" {
		t.Fatalf("got %v", got)
	}
	_ = p
}
