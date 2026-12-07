package webbuilder

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The server render bundle must draw every renderStatic fixture exactly as the editor's renderStatic
// did under Node (testdata/render, exported by make builder from the same sources).
func TestServerRenderMatchesFixtures(t *testing.T) {
	bundle, err := os.ReadFile(filepath.Join("..", "..", "web", EmbedDir, RenderFile))
	if err != nil {
		t.Skip("no server render bundle (run make builder)")
	}
	r, err := NewServerRenderer(bundle, 1)
	if err != nil {
		t.Fatal(err)
	}
	opts := ServerRenderOptions{PostID: 42, SiteURL: "https://example.com", FormActionPrefix: "https://example.com/wp-json/web-builder/v2/forms/42/"}
	for _, fx := range loadRenderFixtures(t) {
		if strings.Contains(fx.name, ".sample") {
			continue
		}
		got, err := r.Render(fx.doc, opts)
		if err != nil {
			t.Fatalf("%s: %v", fx.name, err)
		}
		if got.HTML != fx.rr.HTML {
			t.Errorf("%s: html differs (got %d bytes, want %d)", fx.name, len(got.HTML), len(fx.rr.HTML))
		}
		if got.CSS != fx.rr.CSS || got.Renderer != fx.rr.Renderer || strings.Join(got.Classes, " ") != strings.Join(fx.rr.Classes, " ") {
			t.Errorf("%s: css/classes/renderer differ", fx.name)
		}
	}
}

func TestServerCatalogAndCreate(t *testing.T) {
	bundle, err := os.ReadFile(filepath.Join("..", "..", "web", EmbedDir, RenderFile))
	if err != nil {
		t.Skip("no server render bundle (run make builder)")
	}
	r, err := NewServerRenderer(bundle, 1)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := r.Catalog()
	if err != nil || !strings.Contains(string(cat), `"kind":"hero"`) {
		t.Fatalf("catalog: %v %.200s", err, cat)
	}
	sec, err := r.CreateSection([]byte(`{"kind":"features","content":{"title":"Why us"},"items":[{"title":"Fast","text":"Go","icon":"zap"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	doc := []byte(`{"site":{"brand":"#0a7","fontPair":"modern","corners":"soft"},"sections":[` + string(sec) + `]}`)
	res, err := ParseDoc(doc, DocOptions{})
	if err != nil || !res.Valid() {
		t.Fatalf("created section does not validate: %v %+v", err, res)
	}
	if _, err := r.CreateSection([]byte(`{"kind":"hero","design":"nope"}`)); err == nil || !strings.Contains(err.Error(), "unknown design") {
		t.Fatalf("bad design: %v", err)
	}
	rr, err := r.Render(res.JSON, ServerRenderOptions{PostID: 1, SiteURL: "https://x.test", FormActionPrefix: "https://x.test/f/"})
	if err != nil || !strings.Contains(rr.HTML, "Why us") {
		t.Fatalf("render: %v", err)
	}
}

// A pooled runtime is taken and held within the caller's lifetime: a canceled caller stops waiting
// and interrupts its render, and the queue is bounded.
func TestServerRendererHonoursCancellation(t *testing.T) {
	r, err := NewServerRenderer([]byte(`function __wbRender(d, o) { while (true) {} }`), 1)
	if err != nil {
		t.Fatal(err)
	}
	r.timeout = time.Minute
	// A running render stops when its caller goes away, and the runtime is free again.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := r.RenderContext(ctx, []byte(`{}`), ServerRenderOptions{}); done <- err }()
	time.Sleep(100 * time.Millisecond)
	// Meanwhile another caller whose request ends gives up waiting.
	wctx, wcancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer wcancel()
	start := time.Now()
	if _, err := r.RenderContext(wctx, []byte(`{}`), ServerRenderOptions{}); err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("a waiting caller was not released: %v after %v", err, time.Since(start))
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a canceled render succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a canceled render kept running")
	}
	// The queue is bounded.
	hold, release := context.WithCancel(context.Background())
	defer release()
	go func() { _, _ = r.RenderContext(hold, []byte(`{}`), ServerRenderOptions{}) }()
	time.Sleep(100 * time.Millisecond)
	for i := 0; i < ssrMaxWaiting; i++ {
		go func() { _, _ = r.RenderContext(hold, []byte(`{}`), ServerRenderOptions{}) }()
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := r.RenderContext(context.Background(), []byte(`{}`), ServerRenderOptions{}); !errors.Is(err, ErrServerRenderBusy) {
		t.Fatalf("queue past its bound: %v", err)
	}
}

// testCatalogBundle answers __wbCatalog and renders until interrupted, so a test can hold every
// pooled runtime and queue callers behind them.
const testCatalogBundle = `function __wbRender(d, o) { while (true) {} }
function __wbCatalog() { return "{\"kinds\":[{\"kind\":\"hero\"}]}"; }`

// takeAllRuntimes waits until every pooled runtime is held by a running call.
func takeAllRuntimes(t *testing.T, r *ServerRenderer) {
	t.Helper()
	waitForCondition(t, func() bool { return len(r.pool) == 0 })
}

func waitForCondition(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("the expected state was not reached in time")
		}
		time.Sleep(time.Millisecond)
	}
}

// A catalog call whose caller has gone waits for no runtime: it returns the context's error at once
// instead of queueing behind the running renders.
func TestServerCatalogHonoursCancellation(t *testing.T) {
	r, err := NewServerRenderer([]byte(testCatalogBundle), 2)
	if err != nil {
		t.Fatal(err)
	}
	r.timeout = time.Minute
	hold, release := context.WithCancel(context.Background())
	defer release()
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = r.RenderContext(hold, []byte(`{}`), ServerRenderOptions{})
		}()
	}
	takeAllRuntimes(t, r)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := r.CatalogContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled catalog call answered %v, want the context's error", err)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("a canceled catalog call waited %v for a runtime", d)
	}
	release()
	wg.Wait()
}

// A catalog call that ends with the caller's context leaves the cache empty, so the next live call
// fills it.
func TestServerCatalogRetriesAfterCancelledCall(t *testing.T) {
	r, err := NewServerRenderer([]byte(testCatalogBundle), 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.CatalogContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled catalog call answered %v, want the context's error", err)
	}
	cat, err := r.CatalogContext(context.Background())
	if err != nil {
		t.Fatalf("catalog after a canceled call: %v", err)
	}
	if !strings.Contains(string(cat), `"kind":"hero"`) {
		t.Fatalf("catalog after a canceled call: %.200s", cat)
	}
}

// A catalog call refused because the queue is full is not remembered: once the queue drains, the
// same renderer answers the catalog again.
func TestServerCatalogRetriesAfterBusy(t *testing.T) {
	r, err := NewServerRenderer([]byte(testCatalogBundle), 1)
	if err != nil {
		t.Fatal(err)
	}
	r.timeout = time.Minute
	hold, release := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = r.RenderContext(hold, []byte(`{}`), ServerRenderOptions{})
	}()
	takeAllRuntimes(t, r)
	for i := 0; i < ssrMaxWaiting; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = r.RenderContext(hold, []byte(`{}`), ServerRenderOptions{})
		}()
	}
	waitForCondition(t, func() bool { return r.waiting.Load() == ssrMaxWaiting })
	if _, err := r.CatalogContext(context.Background()); !errors.Is(err, ErrServerRenderBusy) {
		t.Fatalf("a catalog call past the queue bound answered %v, want ErrServerRenderBusy", err)
	}
	release()
	wg.Wait()
	waitForCondition(t, func() bool { return len(r.pool) == cap(r.pool) && r.waiting.Load() == 0 })
	cat, err := r.CatalogContext(context.Background())
	if err != nil {
		t.Fatalf("catalog after a busy answer: %v", err)
	}
	if !strings.Contains(string(cat), `"kind":"hero"`) {
		t.Fatalf("catalog after a busy answer: %.200s", cat)
	}
}

// Callers that ask for the catalog at the same time get one rendering of it: the first renders,
// the others wait for its answer.
func TestServerCatalogRenderedOnce(t *testing.T) {
	r, err := NewServerRenderer([]byte(`var n = 0;
function __wbRender(d, o) { return ""; }
function __wbCatalog() { n++; return "{\"renders\":" + n + "}"; }`), 1) // one runtime: renders are counted in its n
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make(chan string, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cat, err := r.CatalogContext(context.Background())
			if err != nil {
				t.Error(err)
				return
			}
			got <- string(cat)
		}()
	}
	wg.Wait()
	close(got)
	for cat := range got {
		if cat != `{"renders":1}` {
			t.Fatalf("a caller got %s: the catalog was rendered more than once", cat)
		}
	}
}

// A throw leaves module state half-updated: the runtime is dropped and the next call gets a clean one.
func TestServerRendererDropsRuntimeAfterThrow(t *testing.T) {
	r, err := NewServerRenderer([]byte(`var n = 0;
function __wbRender(d, o) { n++; if (d === "boom") throw new Error("boom"); return JSON.stringify({html: String(n)}); }`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.invokeCtx(context.Background(), "__wbRender", "boom", "{}"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("throw: %v", err)
	}
	out, err := r.invokeCtx(context.Background(), "__wbRender", "{}", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if out != `{"html":"1"}` {
		t.Fatalf("runtime reused after a throw: %s", out)
	}
}

// Deep recursion ends with an error instead of exhausting the Go stack.
func TestServerRendererBoundsRecursion(t *testing.T) {
	r, err := NewServerRenderer([]byte(`function f(n) { return f(n + 1) + 1; }
function __wbRender(d, o) { return String(f(0)); }`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.invokeCtx(context.Background(), "__wbRender", "{}", "{}"); err == nil {
		t.Fatal("unbounded recursion succeeded")
	}
}

// A caller that goes away is told so, not that the render timed out.
func TestServerRendererCancelIsNotTimeout(t *testing.T) {
	r, err := NewServerRenderer([]byte(`function __wbRender(d, o) { while (true) {} }`), 1)
	if err != nil {
		t.Fatal(err)
	}
	r.timeout = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := r.RenderContext(ctx, []byte(`{}`), ServerRenderOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled render: %v", err)
	}
	r.timeout = 50 * time.Millisecond
	if _, err := r.RenderContext(context.Background(), []byte(`{}`), ServerRenderOptions{}); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timed-out render: %v", err)
	}
}
