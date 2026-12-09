package webbuilder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// Server render: the editor's own renderStatic (upstream live/renderStatic, patch 0002), built by
// `make builder` into web/web-builder/render/render.js (builder/host/ssr.ts, one IIFE with React and a
// small prelude of the globals React's server build touches), runs here in an embedded JS engine. A
// page can then be published without a browser — Pursae MCP, REST documents/{id}/publish with
// "render": "server" — and the snapshot is the one the editor would have posted: same code, same
// RendererVersion. Remote SVGs whose colors the editor recolors (svgTint) keep their own colors, as
// renderStatic does wherever there is no DOM.

// RenderFile is the server render bundle under EmbedDir.
const RenderFile = "render/render.js"

// ErrNoServerRender means the build has no server render bundle (a dist from before it existed).
var ErrNoServerRender = errors.New("webbuilder: the server render bundle is missing (run make builder)")

// ServerRenderOptions are the host options of one render (contract RenderOptions).
type ServerRenderOptions struct {
	PostID int64 `json:"postId"`
	// SiteURL is the home URL without a trailing slash.
	SiteURL string `json:"siteUrl"`
	// FormActionPrefix + url-escaped section id is a form section's action.
	FormActionPrefix string `json:"formActionPrefix"`
	// Sample is the DynContext a template preview fills dynamic widgets with (nil = placeholders).
	Sample any `json:"sample,omitempty"`
}

// ServerRenderer runs the render bundle. Runtimes are pooled (a goja runtime serves one goroutine at a
// time); the compiled program is shared.
type ServerRenderer struct {
	prog    *goja.Program
	pool    chan *goja.Runtime
	timeout time.Duration

	catMu     sync.Mutex
	catFilled bool
	cat       json.RawMessage
	catGate   chan struct{} // one caller renders the catalog at a time; the others wait for its answer

	lastUse atomicTime
	waiting atomic.Int32 // callers queued for a runtime (ssrMaxWaiting)
}

// ssrMaxWaiting bounds the callers queued for a pooled runtime: past it a render is refused
// (ErrServerRenderBusy) instead of piling up behind one user's long renders.
const ssrMaxWaiting = 8

// ssrMaxCallStack bounds the JS call depth of one render (goja's default is unbounded).
const ssrMaxCallStack = 4096

// ssrMaxWait bounds how long a caller waits for a pooled runtime.
var ssrMaxWait = 30 * time.Second

// ErrServerRenderBusy is returned when no pooled runtime frees up in time.
var ErrServerRenderBusy = errors.New("webbuilder: the server renderer is busy, try again")

// atomicTime is a time read and written from several goroutines.
type atomicTime struct {
	mu sync.Mutex
	t  time.Time
}

func (a *atomicTime) set(t time.Time) { a.mu.Lock(); a.t = t; a.mu.Unlock() }
func (a *atomicTime) get() time.Time  { a.mu.Lock(); defer a.mu.Unlock(); return a.t }

// reapIdle drops the JS runtimes (about 7.5 MB each) after idle without a render; the next render
// creates one again (a few ms, the program stays compiled).
func (r *ServerRenderer) reapIdle(every, idle time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for range t.C {
		if last := r.lastUse.get(); last.IsZero() || time.Since(last) < idle {
			continue
		}
		n := cap(r.pool)
		for i := 0; i < n; i++ {
			select {
			case <-r.pool:
				r.pool <- nil
			default:
			}
		}
	}
}

var (
	ssrOnce sync.Once
	ssrInst *ServerRenderer
	ssrErr  error
)

// SharedServerRenderer loads the bundle from webFS once per process.
func SharedServerRenderer(webFS fs.FS) (*ServerRenderer, error) {
	ssrOnce.Do(func() {
		b, err := fs.ReadFile(webFS, EmbedDir+"/"+RenderFile)
		if err != nil {
			ssrErr = ErrNoServerRender
			return
		}
		ssrInst, ssrErr = NewServerRenderer(b, 2)
		if ssrErr == nil {
			go ssrInst.reapIdle(time.Minute, 5*time.Minute)
		}
	})
	return ssrInst, ssrErr
}

// NewServerRenderer compiles a render bundle; size is the number of pooled runtimes.
func NewServerRenderer(bundle []byte, size int) (*ServerRenderer, error) {
	prog, err := goja.Compile(RenderFile, string(bundle), false)
	if err != nil {
		return nil, fmt.Errorf("webbuilder: compile server render bundle: %w", err)
	}
	if size < 1 {
		size = 1
	}
	r := &ServerRenderer{prog: prog, pool: make(chan *goja.Runtime, size), timeout: 20 * time.Second, catGate: make(chan struct{}, 1)}
	for i := 0; i < size; i++ {
		r.pool <- nil // runtimes are created lazily
	}
	return r, nil
}

func (r *ServerRenderer) runtime() (*goja.Runtime, error) {
	vm := goja.New()
	// Deep recursion (a hostile or broken document) throws a catchable StackOverflowError instead of
	// growing the Go stack until the process dies.
	vm.SetMaxCallStackSize(ssrMaxCallStack)
	// rich.ts sanitizes with the DOM; without one the bundle asks the host (builder/scripts/live.mjs).
	_ = vm.Set("__wbHostRich", func(src string, lists bool) string { return SanitizeRichLists(src, lists) })
	_ = vm.Set("__wbHostDecode", html.UnescapeString)
	if _, err := vm.RunProgram(r.prog); err != nil {
		return nil, fmt.Errorf("webbuilder: load server render bundle: %w", err)
	}
	if _, ok := goja.AssertFunction(vm.Get("__wbRender")); !ok {
		return nil, errors.New("webbuilder: the server render bundle defines no __wbRender")
	}
	return vm, nil
}

// Render draws doc (the DocState JSON) like the editor's publish does.
func (r *ServerRenderer) Render(doc []byte, opts ServerRenderOptions) (*RenderResult, error) {
	return r.RenderContext(context.Background(), doc, opts)
}

// RenderContext is Render bound to ctx: a caller that goes away stops waiting for a runtime and
// interrupts its render.
func (r *ServerRenderer) RenderContext(ctx context.Context, doc []byte, opts ServerRenderOptions) (*RenderResult, error) {
	optsJSON, _ := json.Marshal(opts)
	out, err := r.invokeCtx(ctx, "__wbRender", string(doc), string(optsJSON))
	if err != nil {
		return nil, err
	}
	var rr RenderResult
	if err := json.Unmarshal([]byte(out), &rr); err != nil {
		return nil, fmt.Errorf("webbuilder: server render result: %w", err)
	}
	return &rr, nil
}

// Catalog is what the builder can draw (bundle __wbCatalog): section kinds with fields, item lists,
// options, designs and defaults, plus palettes, font pairs, corners, icons and layout structures.
func (r *ServerRenderer) Catalog() (json.RawMessage, error) {
	return r.CatalogContext(context.Background())
}

// CatalogContext is Catalog bound to ctx. Only a successful answer is kept: a caller that goes away,
// or one refused because the queue is full, leaves the cache empty so the next caller asks again.
// One caller renders the catalog at a time (catGate) and the others wait for its answer, each still
// free to leave when its own ctx ends.
func (r *ServerRenderer) CatalogContext(ctx context.Context) (json.RawMessage, error) {
	if cat, ok := r.cachedCatalog(); ok {
		return cat, nil
	}
	select {
	case r.catGate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-r.catGate }()
	if cat, ok := r.cachedCatalog(); ok { // filled while this caller waited
		return cat, nil
	}
	out, err := r.invokeCtx(ctx, "__wbCatalog")
	if err != nil {
		return nil, err
	}
	cat := json.RawMessage(out)
	r.catMu.Lock()
	r.cat, r.catFilled = cat, true
	r.catMu.Unlock()
	return cat, nil
}

func (r *ServerRenderer) cachedCatalog() (json.RawMessage, bool) {
	r.catMu.Lock()
	defer r.catMu.Unlock()
	return r.cat, r.catFilled
}

// CreateSection builds one complete section from a short spec (bundle __wbCreate): the editor's own
// defaults for the kind and design, the spec's content, items and style on top, ids filled in.
func (r *ServerRenderer) CreateSection(spec []byte) (json.RawMessage, error) {
	return r.CreateSectionContext(context.Background(), spec)
}

// CreateSectionContext is CreateSection bound to ctx.
func (r *ServerRenderer) CreateSectionContext(ctx context.Context, spec []byte) (json.RawMessage, error) {
	out, err := r.invokeCtx(ctx, "__wbCreate", string(spec))
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}

// ApplyDesign switches a section to another design of its kind (bundle __wbDesign, upstream
// applyVariant): content and items are kept, the design's presets replace the old design's.
func (r *ServerRenderer) ApplyDesign(section []byte, design string) (json.RawMessage, error) {
	return r.ApplyDesignContext(context.Background(), section, design)
}

// ApplyDesignContext is ApplyDesign bound to ctx.
func (r *ServerRenderer) ApplyDesignContext(ctx context.Context, section []byte, design string) (json.RawMessage, error) {
	out, err := r.invokeCtx(ctx, "__wbDesign", string(section), design)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}

// invoke calls a global function of the bundle with string arguments on a pooled runtime.
func (r *ServerRenderer) invoke(name string, args ...string) (string, error) {
	return r.invokeCtx(context.Background(), name, args...)
}

// invokeCtx is invoke bound to ctx. Taking a runtime is bounded too: at most ssrMaxWaiting callers
// queue, each for at most ssrMaxWait, so one user's long renders cannot hold everyone else's.
func (r *ServerRenderer) invokeCtx(ctx context.Context, name string, args ...string) (string, error) {
	r.lastUse.set(time.Now())
	var vm *goja.Runtime
	select {
	case vm = <-r.pool:
	default:
		if r.waiting.Add(1) > ssrMaxWaiting {
			r.waiting.Add(-1)
			return "", ErrServerRenderBusy
		}
		wait := time.NewTimer(ssrMaxWait)
		select {
		case vm = <-r.pool:
		case <-ctx.Done():
			r.waiting.Add(-1)
			wait.Stop()
			return "", ctx.Err()
		case <-wait.C:
			r.waiting.Add(-1)
			return "", ErrServerRenderBusy
		}
		r.waiting.Add(-1)
		wait.Stop()
	}
	if err := ctx.Err(); err != nil {
		r.pool <- vm
		return "", err
	}
	if vm == nil {
		var err error
		if vm, err = r.runtime(); err != nil {
			r.pool <- nil
			return "", err
		}
	}
	// The two callbacks below read the runtime that is running this call; they must not see the pool
	// slot cleared afterwards, so they get it through on its own variable.
	on := vm
	timer := time.AfterFunc(r.timeout, func() { on.Interrupt("timeout") })
	stop := context.AfterFunc(ctx, func() { on.Interrupt("canceled") }) // the caller went away
	out, err := r.call(on, name, args)
	timedOut := !timer.Stop()
	canceled := !stop()
	if timedOut || canceled || err != nil {
		// Interrupted, thrown or panicked: module state may be half-updated, so the runtime is never
		// reused; the next call starts a clean one.
		vm = nil
	}
	r.pool <- vm
	if err != nil && errors.Is(err, errSSRInterrupted) {
		if canceled && !timedOut && ctx.Err() != nil {
			return "", fmt.Errorf("webbuilder: server render canceled: %w", ctx.Err())
		}
		return "", errors.New("webbuilder: server render timed out")
	}
	return out, err
}

// errSSRInterrupted marks a call stopped by Interrupt (timeout or caller gone); invokeCtx tells which.
var errSSRInterrupted = errors.New("webbuilder: server render interrupted")

func (r *ServerRenderer) call(vm *goja.Runtime, name string, args []string) (out string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("webbuilder: server render panicked: %v", p)
		}
	}()
	fn, ok := goja.AssertFunction(vm.Get(name))
	if !ok {
		return "", fmt.Errorf("webbuilder: the server bundle has no %s (run make builder)", name)
	}
	vals := make([]goja.Value, len(args))
	for i, a := range args {
		vals[i] = vm.ToValue(a)
	}
	v, err := fn(goja.Undefined(), vals...)
	if err != nil {
		var ie *goja.InterruptedError
		if errors.As(err, &ie) {
			return "", errSSRInterrupted
		}
		var ex *goja.Exception
		if errors.As(err, &ex) {
			return "", fmt.Errorf("webbuilder: %s: %w", ex.Value().String(), err)
		}
		return "", fmt.Errorf("webbuilder: server render: %w", err)
	}
	return v.String(), nil
}

// Starter is a template's first doc (bundle __wbStarter, builder dynamic/starters.ts starterDoc): the
// editor's starter design for the template type, starter "" being the type's default.
// Its visitor-facing text is in locale (a WordPress locale; "" = English).
func (r *ServerRenderer) Starter(ctx context.Context, typ TemplateType, starter StarterID, locale string) (json.RawMessage, error) {
	out, err := r.invokeCtx(ctx, "__wbStarter", string(typ), string(starter), locale)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}
