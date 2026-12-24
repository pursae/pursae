package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"wpgo/internal/db"
	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// wbRecorderServer serves h and keeps the answer of the handler itself, so a test whose client is
// gone can still read what the handler answered (and how long it worked).
type wbRecorderServer struct {
	h    http.Handler
	mu   sync.Mutex
	rec  *httptest.ResponseRecorder
	took time.Duration
	came chan struct{}
	done chan struct{}
}

func newWBRecorderServer(t *testing.T, h http.Handler) (*httptest.Server, *wbRecorderServer) {
	t.Helper()
	s := &wbRecorderServer{h: h, came: make(chan struct{}, 1), done: make(chan struct{}, 1)}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.came <- struct{}{}
		start := time.Now()
		rec := httptest.NewRecorder()
		s.h.ServeHTTP(rec, r)
		s.mu.Lock()
		s.rec, s.took = rec, time.Since(start)
		s.mu.Unlock()
		s.done <- struct{}{}
	}))
	t.Cleanup(ts.Close)
	return ts, s
}

// arrived returns once the request reached the handler: a client that goes away earlier, on a busy
// machine, never sends it.
func (s *wbRecorderServer) arrived(t *testing.T) {
	t.Helper()
	select {
	case <-s.came:
	case <-time.After(20 * time.Second):
		t.Fatal("the publish request did not reach the handler")
	}
}

// wait returns the handler's answer once it finished.
func (s *wbRecorderServer) wait(t *testing.T) (*httptest.ResponseRecorder, time.Duration) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the publish handler did not finish")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rec, s.took
}

// wbPublishRequest starts a publish of id against base with ctx and returns at once; the answer is
// the handler's own (newWBRecorderServer).
func wbPublishRequest(t *testing.T, c *http.Client, ctx context.Context, base string, id int64, nonce string, body map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/wp-json"+wbrDocPath(id, "/publish"), bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-WP-Nonce", nonce)
	req.Header.Set(webbuilder.APIHeader, strconv.Itoa(webbuilder.APIVersion))
	go func() {
		if resp, err := c.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
}

// wbHoldPublishLock holds the page's publish advisory lock on its own connection: a publish of the
// page stops right before its transaction until the returned function releases it.
func wbHoldPublishLock(t *testing.T, srv *Server, id int64) func() {
	t.Helper()
	ctx := context.Background()
	if db.IsSQLite(srv.store.Pool) {
		// SQLite serialises the publish by its write transaction (db.XactLock is a no-op there):
		// holding the writer stops the publish at the same place, before its transaction starts.
		tx, err := srv.store.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return func() { _ = tx.Rollback(context.Background()) }
	}
	conn, err := srv.store.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		conn.Release()
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1, $2)`, wbPublishLockClass, int32(id)); err != nil {
		_ = tx.Rollback(ctx)
		conn.Release()
		t.Fatal(err)
	}
	return func() {
		_ = tx.Rollback(context.Background())
		conn.Release()
	}
}

// wbWaitAdvisoryWaiter waits until one transaction of this test's database is blocked on the page's
// publish advisory lock.
func wbWaitAdvisoryWaiter(t *testing.T, srv *Server, id int64) {
	t.Helper()
	if db.IsSQLite(srv.store.Pool) {
		time.Sleep(300 * time.Millisecond) // no lock view: give the publish time to reach the writer
		return
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		var n int
		if err := srv.store.Pool.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_locks
			 WHERE locktype = 'advisory' AND NOT granted
			   AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
			   AND classid = $1::oid AND objid = $2::oid`,
			wbPublishLockClass, int32(id)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the publish did not reach the publish lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// wbCaptureLog collects what the server logs until the returned function puts the standard
// logger's writer back.
func wbCaptureLog(t *testing.T) (*bytes.Buffer, func()) {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	return &buf, func() { log.SetOutput(prev) }
}

// wbRevisionCount is how many builder revisions a publish stored for the page.
func wbRevisionCount(t *testing.T, srv *Server, id int64) int {
	t.Helper()
	var n int
	if err := srv.store.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM web_builder_revisions WHERE post_id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A publish whose request ends while it waits for the page's publish lock stores nothing: no
// revision, no snapshot, no status change.
func TestWBPublishEndedRequestStoresNothing(t *testing.T) {
	srv, _, admin := wbrStart(t)
	ctx := context.Background()
	page := wbrPost(t, srv, "page", "Stop Page", "draft", 1)
	doc, render := wbrFixture(t, "initial")
	body := wbrPublishBody(doc, render, 0, "publish", nil)

	ts, served := newWBRecorderServer(t, srv.Handler())
	release := wbHoldPublishLock(t, srv, page.ID)
	reqCtx, cancel := context.WithCancel(context.Background())
	wbPublishRequest(t, admin.c, reqCtx, ts.URL, page.ID, admin.nonce, body)
	wbWaitAdvisoryWaiter(t, srv, page.ID)
	cancel()  // the client goes away while the publish waits
	release() // the publish may finish now

	rec, took := served.wait(t)
	if rec.Code != 499 || !bytes.Contains(rec.Body.Bytes(), []byte("wb_publish_cancelled")) {
		t.Errorf("a publish whose request ended answered %d after %v: %.300s", rec.Code, took, rec.Body.String())
	}
	if answer := rec.Body.String(); bytes.Contains([]byte(answer), []byte(`"rev"`)) {
		t.Errorf("the answer carries a revision: %s", answer)
	}
	if n := wbRevisionCount(t, srv, page.ID); n != 0 {
		t.Errorf("revisions stored: %d", n)
	}
	if row, err := srv.store.WebBuilder().Doc(ctx, page.ID); err == nil {
		t.Errorf("a document was stored: rev %d", row.Rev)
	} else if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("document: %v", err)
	}
	if p, err := srv.store.GetPost(ctx, page.ID); err != nil {
		t.Fatal(err)
	} else if p.Status != "draft" {
		t.Errorf("post status after the ended request: %q", p.Status)
	}
}

// The same publish with a live request stores the revision and answers it (the control of the test
// above).
func TestWBPublishLiveRequestStoresRevision(t *testing.T) {
	srv, _, admin := wbrStart(t)
	ctx := context.Background()
	page := wbrPost(t, srv, "page", "Live Page", "draft", 1)
	doc, render := wbrFixture(t, "initial")
	code, v, _ := admin.do(http.MethodPost, wbrDocPath(page.ID, "/publish"), wbrPublishBody(doc, render, 0, "publish", nil), nil)
	if code != http.StatusOK || wbrObj(v)["rev"] != float64(1) {
		t.Fatalf("publish: %d %v", code, v)
	}
	row, err := srv.store.WebBuilder().Doc(ctx, page.ID)
	if err != nil || row.Rev != 1 {
		t.Fatalf("document: %v %v", row, err)
	}
	if n := wbRevisionCount(t, srv, page.ID); n != 1 {
		t.Errorf("revisions stored: %d", n)
	}
	if p, err := srv.store.GetPost(ctx, page.ID); err != nil || p.Status != "publish" {
		t.Errorf("post after the publish: %v %v", p, err)
	}
}

// wbSlowDocJSON is a valid document with sections repeats of the fixture's sections (a render of 200
// sections takes about 1.5 s here).
func wbSlowDocJSON(t *testing.T, repeats int) []byte {
	t.Helper()
	doc, _ := wbrFixture(t, "initial")
	base, _ := doc["sections"].([]any)
	var secs []any
	for i := 0; i < repeats; i++ {
		for _, s := range base {
			raw, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			m["id"] = m["id"].(string) + "-" + itoa64(int64(i))
			secs = append(secs, m)
		}
	}
	raw, err := json.Marshal(map[string]any{"site": doc["site"], "sections": secs})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// wbRenderProbeWait is how long the readiness probe of wbWaitRuntimesTaken waits for a runtime
// before it gives up: long enough to be past the renderer's own bookkeeping, short enough to poll
// often.
const wbRenderProbeWait = 20 * time.Millisecond

// wbHoldRenderers keeps both pooled runtimes busy with a slow render and, with queued > 0, that many
// more callers waiting for one (queued must be past the renderer's own queue bound, whose further
// callers are refused as busy). It returns once the renderer itself shows that state, so a caller
// started afterwards is sure to wait for a runtime (or to be refused). The returned function releases
// everything.
func wbHoldRenderers(t *testing.T, srv *Server, queued int) func() {
	t.Helper()
	r, err := webbuilder.SharedServerRenderer(srv.web)
	if err != nil {
		t.Fatal(err)
	}
	slow := wbSlowDocJSON(t, 200)
	holdCtx, stopHolds := context.WithCancel(context.Background())
	waitCtx, stopWaiters := context.WithCancel(context.Background())
	opts := webbuilder.ServerRenderOptions{PostID: 1, SiteURL: "https://x.test", FormActionPrefix: "https://x.test/f/"}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = r.RenderContext(holdCtx, slow, opts) }()
	}
	wbWaitRuntimesTaken(t, r, opts) // both runtimes taken
	// A waiter refused as busy found the queue full of other waiters, and it stays full while the
	// holders run. Probing for that refusal here would take a queue slot itself, so the waiters report
	// it: with queued past the bound, the callers beyond it are the ones refused.
	refused := make(chan struct{}, queued)
	for i := 0; i < queued; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.RenderContext(waitCtx, []byte(`{}`), opts); errors.Is(err, webbuilder.ErrServerRenderBusy) {
				select {
				case refused <- struct{}{}:
				default:
				}
			}
		}()
	}
	if queued > 0 {
		select {
		case <-refused:
		case <-time.After(20 * time.Second):
			t.Fatal("the renderers' queue did not fill")
		}
	}
	return func() {
		stopWaiters()
		stopHolds()
		wg.Wait()
	}
}

// wbWaitRuntimesTaken polls the renderer with a probe that gives up after wbRenderProbeWait until both
// pooled runtimes are taken: the probe then waits for one until its own context ends
// (context.DeadlineExceeded) instead of rendering.
func wbWaitRuntimesTaken(t *testing.T, r *webbuilder.ServerRenderer, opts webbuilder.ServerRenderOptions) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		ctx, stop := context.WithTimeout(context.Background(), wbRenderProbeWait)
		_, err := r.RenderContext(ctx, []byte(`{}`), opts)
		stop()
		if errors.Is(err, context.DeadlineExceeded) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("both render runtimes were not taken: %v", err)
		}
	}
}

// wbKeptPage is a page an administrator published with a code section, and the author's copy of it:
// publishing that copy (the author has no unfiltered_html) keeps the stored section (res.Kept) and
// needs a server render. before is the stored document, the revision count its baseline.
func wbKeptPage(t *testing.T) (srv *Server, post *store.Post, author *wbrClient, loaded, render map[string]any, before *store.WebBuilderDoc, beforeRevs int) {
	t.Helper()
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	author = wbrUser(t, srv, base, "keptbusy", "author")
	au, _ := srv.store.UserByLoginOrEmail(ctx, "keptbusy")
	post = wbrPost(t, srv, "post", "Kept Busy", "draft", au.ID)
	doc, render := wbrFixture(t, "initial")
	style := map[string]any{"palette": "light", "align": "left", "padding": 0, "titleSize": 40, "hideOn": []any{}}
	codeSec := map[string]any{"id": "s_code1", "kind": "code", "name": "Kit", "hidden": false, "items": []any{}, "style": style,
		"content": map[string]any{"html": `<section id="kit"><h2 data-wbc="1">Kit</h2></section>`, "head": `<style>#kit{color:teal}</style>`}}
	secs := doc["sections"].([]any)
	doc["sections"] = append([]any{secs[0], codeSec}, secs[1:]...)
	pub := wbrPublishBody(doc, render, 0, "publish", nil)
	pub["serverRender"] = true
	if code, v, _ := admin.do(http.MethodPost, wbrDocPath(post.ID, "/publish"), pub, nil); code != http.StatusOK {
		t.Fatalf("admin publish: %d %v", code, v)
	}
	var err error
	if before, err = srv.store.WebBuilder().Doc(ctx, post.ID); err != nil || !before.SnapshotUnfiltered {
		t.Fatalf("stored document: %v %v", before, err)
	}
	beforeRevs = wbRevisionCount(t, srv, post.ID)

	// The author loads the page and takes its edit lock.
	_, v, _ := author.do(http.MethodGet, wbrDocPath(post.ID, ""), nil, nil)
	loaded = wbrObj(wbrObj(v)["doc"])
	if loaded == nil {
		t.Fatalf("document: %v", v)
	}
	if code, v, _ := author.do(http.MethodPost, wbrDocPath(post.ID, "/lock"), map[string]any{"take": true}, nil); code != http.StatusOK {
		t.Fatalf("author lock: %d %v", code, v)
	}
	return srv, post, author, loaded, render, before, beforeRevs
}

// wbUnchanged checks that a refused publish stored nothing.
func wbUnchanged(t *testing.T, srv *Server, post *store.Post, before *store.WebBuilderDoc, beforeRevs int) {
	t.Helper()
	ctx := context.Background()
	if n := wbRevisionCount(t, srv, post.ID); n != beforeRevs {
		t.Errorf("revisions stored: %d, want the %d of the earlier publish", n, beforeRevs)
	}
	after, err := srv.store.WebBuilder().Doc(ctx, post.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Rev != before.Rev || after.HTML != before.HTML {
		t.Errorf("the refused publish changed the snapshot: rev %d -> %d, html %d -> %d bytes",
			before.Rev, after.Rev, len(before.HTML), len(after.HTML))
	}
}

// A publish that keeps stored privileged sections needs its own server render: while no runtime is
// free the publish is refused instead of storing a snapshot without it.
func TestWBKeptSectionsNeedTheServerRender(t *testing.T) {
	srv, post, author, loaded, render, before, beforeRevs := wbKeptPage(t)
	release := wbHoldRenderers(t, srv, 12)
	defer release()
	code, v, _ := author.do(http.MethodPost, wbrDocPath(post.ID, "/publish"), wbrPublishBody(loaded, render, 1, "publish", nil), nil)
	if code == http.StatusOK {
		t.Fatalf("a publish without a free runtime answered %d: %.300v", code, v)
	}
	if code != http.StatusUnprocessableEntity || wbrCode(v) != "wb_server_render_failed" {
		t.Errorf("publish without a free runtime: %d %v", code, v)
	}
	wbUnchanged(t, srv, post, before, beforeRevs)
}

// The same publish whose request ends while it waits for a runtime stores nothing either.
func TestWBKeptSectionsEndedRequestStoresNothing(t *testing.T) {
	srv, post, author, loaded, render, before, beforeRevs := wbKeptPage(t)
	release := wbHoldRenderers(t, srv, 0)
	defer release()
	ts, served := newWBRecorderServer(t, srv.Handler())
	logs, restoreLog := wbCaptureLog(t)
	defer restoreLog()
	reqCtx, cancel := context.WithCancel(context.Background())
	wbPublishRequest(t, author.c, reqCtx, ts.URL, post.ID, author.nonce, wbrPublishBody(loaded, render, 1, "publish", nil))
	served.arrived(t)
	time.Sleep(100 * time.Millisecond) // the publish waits for a runtime
	cancel()
	rec, took := served.wait(t)
	restoreLog()
	// The request ended inside the kept branch's render, so that branch answered instead of logging
	// the render error and carrying on.
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "web builder: publish") && strings.Contains(line, "server render:") {
			t.Errorf("the request ended in the server render, but the publish logged it and continued: %s", line)
		}
	}
	if rec.Code < 300 {
		t.Errorf("a publish whose request ended answered %d after %v: %.300s", rec.Code, took, rec.Body.String())
	}
	if rec.Code != 499 || !bytes.Contains(rec.Body.Bytes(), []byte("wb_publish_cancelled")) {
		t.Errorf("publish whose request ended: %d %.300s", rec.Code, rec.Body.String())
	}
	wbUnchanged(t, srv, post, before, beforeRevs)
}

// A publish that asks for its own server render (serverRender) and whose request ends while that
// render waits for a runtime stores nothing: wbServerRenderInto answers 499 wb_publish_cancelled.
func TestWBServerRenderEndedRequestStoresNothing(t *testing.T) {
	srv, _, admin := wbrStart(t)
	ctx := context.Background()
	page := wbrPost(t, srv, "page", "Render Page", "draft", 1)
	doc, render := wbrFixture(t, "initial")
	first := wbrPublishBody(doc, render, 0, "publish", nil)
	first["serverRender"] = true
	if code, v, _ := admin.do(http.MethodPost, wbrDocPath(page.ID, "/publish"), first, nil); code != http.StatusOK {
		t.Fatalf("first publish: %d %v", code, v)
	}
	before, err := srv.store.WebBuilder().Doc(ctx, page.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforeRevs := wbRevisionCount(t, srv, page.ID)
	stored, err := srv.store.GetPost(ctx, page.ID)
	if err != nil {
		t.Fatal(err)
	}
	release := wbHoldRenderers(t, srv, 0) // both runtimes taken: the publish's render has to wait
	defer release()
	ts, served := newWBRecorderServer(t, srv.Handler())
	reqCtx, cancel := context.WithCancel(context.Background())
	second := wbrPublishBody(doc, render, before.Rev, "draft", map[string]any{"title": "Render Page v2", "slug": "render-page"})
	second["serverRender"] = true
	wbPublishRequest(t, admin.c, reqCtx, ts.URL, page.ID, admin.nonce, second)
	served.arrived(t)
	time.Sleep(200 * time.Millisecond) // the publish reached its server render and waits for a runtime
	cancel()
	rec, took := served.wait(t)
	if rec.Code != 499 || !bytes.Contains(rec.Body.Bytes(), []byte("wb_publish_cancelled")) {
		t.Errorf("a publish whose server render waited answered %d after %v: %.300s", rec.Code, took, rec.Body.String())
	}
	wbUnchanged(t, srv, page, before, beforeRevs)
	if after, err := srv.store.GetPost(ctx, page.ID); err != nil {
		t.Fatal(err)
	} else if after.Status != stored.Status {
		t.Errorf("post status after the ended request: %q, want %q", after.Status, stored.Status)
	}
}
