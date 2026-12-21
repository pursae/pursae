package plugins

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
)

func TestSDKImports(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "./sdk/go/wpgo")
	cmd.Dir = moduleRoot
	cmd.Env = append(cmd.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("go list: %v", err)
	}
	for _, dep := range strings.Fields(string(out)) {
		if dep == "net/http" || dep == "crypto/tls" {
			t.Errorf("the SDK links %s into every plugin", dep)
		}
	}
}

// memoryImage instantiates wasm without running it and returns its initial linear memory.
func memoryImage(t *testing.T, wasm []byte) []byte {
	t.Helper()
	ctx := context.Background()
	rt := newTestRuntime(t, Config{})
	c, err := rt.wz.CompileModule(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	mod, err := rt.wz.InstantiateModule(ctx, c, wazero.NewModuleConfig().WithName("image").WithStartFunctions())
	if err != nil {
		t.Fatal(err)
	}
	view, _ := mod.Memory().Read(0, mod.Memory().Size())
	return bytes.Clone(view)
}

func TestMergeDataSegmentsKeepsMemoryImage(t *testing.T) {
	wasm := buildPlugin(t, "examples/plugins/hello-gopher")
	merged := mergeDataSegments(wasm)
	if bytes.Equal(merged, wasm) {
		t.Fatal("nothing was merged")
	}
	if !bytes.Equal(memoryImage(t, wasm), memoryImage(t, merged)) {
		t.Fatal("the merged module starts with different memory")
	}
	if again := mergeDataSegments(merged); !bytes.Equal(again, merged) {
		t.Fatal("merging twice changed the module")
	}
}

func TestMergeDataSegmentsEdges(t *testing.T) {
	module := func(sections ...[]byte) []byte {
		return append([]byte("\x00asm\x01\x00\x00\x00"), bytes.Join(sections, nil)...)
	}
	section := func(id byte, body ...byte) []byte { return append([]byte{id, byte(len(body))}, body...) }
	seg := func(off byte, data string) []byte {
		return append([]byte{0, 0x41, off, 0x0b, byte(len(data))}, data...)
	}
	data := func(segs ...[]byte) []byte {
		return section(11, append([]byte{byte(len(segs))}, bytes.Join(segs, nil)...)...)
	}
	memory := section(5, 1, 0, 1)
	for _, c := range []struct {
		name     string
		in, want []byte
	}{
		{"gap", module(memory, data(seg(1, "ab"), seg(5, "c"))), module(memory, data(seg(1, "ab\x00\x00c")))},
		{"unsorted", module(memory, data(seg(5, "c"), seg(1, "ab"))), module(memory, data(seg(1, "ab\x00\x00c")))},
		{"overlap", module(memory, data(seg(1, "ab"), seg(2, "c"))), nil},
		{"negative offset", module(memory, data(seg(0x7f, "a"), seg(1, "b"))), nil},
		{"passive", module(memory, section(11, 2, 1, 1, 'a', 1, 1, 'b')), nil},
		{"data count", module(memory, section(12, 2), data(seg(1, "a"), seg(3, "b"))), nil},
		{"imported memory", module(section(2, 1, 1, 'm', 1, 'n', 2, 0, 1), data(seg(1, "a"), seg(3, "b"))), nil},
		{"no data", module(memory), nil},
		{"empty", nil, nil},
	} {
		want := c.want
		if want == nil {
			want = c.in
		}
		if got := mergeDataSegments(c.in); !bytes.Equal(got, want) {
			t.Errorf("%s: got %x, want %x", c.name, got, want)
		}
	}
	whole := module(memory, data(seg(1, "ab"), seg(5, "c")))
	for i := range whole { // truncated input must not panic
		mergeDataSegments(whole[:i])
	}
}

// slowHost answers get_option only after the plugin's time budget has run out.
type slowHost struct {
	*MemoryHost
	delay time.Duration
}

func (h *slowHost) GetOption(ctx context.Context, plugin, name string) (any, bool, error) {
	time.Sleep(h.delay)
	return h.MemoryHost.GetOption(ctx, plugin, name)
}

// The instance is closed while the guest still has to return from the host call: its memory must
// stay mapped until then, and the next call gets a new instance.
func TestTimeoutInsideHostCallKeepsMemoryMapped(t *testing.T) {
	rt := newTestRuntime(t, Config{CallTimeout: 100 * time.Millisecond, MaxFailures: 100})
	host := &slowHost{MemoryHost: NewMemoryHost()}
	p := loadPlugin(t, rt, "internal/plugins/testdata/hostbench", host)
	ctx := context.Background()
	for range 5 {
		host.delay = 150 * time.Millisecond
		old := p.mem
		rt.Hooks().ApplyFilters(ctx, "hostbench", "x", "option", 3)
		if !p.mod.IsClosed() {
			t.Fatal("the call did not time out")
		}
		host.delay = 0
		if got := rt.Hooks().ApplyFilters(ctx, "hostbench", "x", "option", 3); got != "x" {
			t.Fatalf("got %v", got)
		}
		if old.buf != nil || p.mem == old {
			t.Fatal("the memory of the closed instance was not released")
		}
	}
	mem := p.mem
	if err := rt.Unload(ctx, p.Slug()); err != nil {
		t.Fatal(err)
	}
	if mem.buf != nil {
		t.Fatal("Unload did not release the memory")
	}
}
