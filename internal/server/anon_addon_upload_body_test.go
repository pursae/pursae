package server

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// anonHTTPClient is a client with no session cookie and no redirects followed.
func anonHTTPClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// countingBody counts the body bytes read through it.
type countingBody struct {
	r io.Reader
	n *atomic.Int64
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.n.Add(int64(n))
	return n, err
}

// Close closes the wrapped body when it has a Close, as the server's request body does.
func (b *countingBody) Close() error {
	if c, ok := b.r.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

// repeatByte is size copies of one byte, generated as the body is sent instead of held in memory.
type repeatByte struct {
	b byte
	n int64
}

func (r *repeatByte) Read(p []byte) (int, error) {
	if r.n <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > r.n {
		p = p[:r.n]
	}
	for i := range p {
		p[i] = r.b
	}
	r.n -= int64(len(p))
	return len(p), nil
}

// multipartStream is the multipart body t2nMultipart builds (one "file" part of size bytes), generated
// while it is sent so a test can send a body far larger than it wants to allocate.
func multipartStream(t *testing.T, size int) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("field", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.CreateFormFile("file", "big.bin"); err != nil {
		t.Fatal(err)
	}
	head := buf.Len() // fields and the file part's header; the file content follows
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return io.MultiReader(
		bytes.NewReader(buf.Bytes()[:head]),
		&repeatByte{b: 'x', n: int64(size)},
		bytes.NewReader(buf.Bytes()[head:]),
	), w.FormDataContentType()
}

// anonUpload sends an anonymous multipart POST (one "file" part of size bytes) and reports the status
// and how many body bytes the client handed to the connection. With declared set the length is
// announced, otherwise the body is sent chunked.
func anonUpload(t *testing.T, client *http.Client, method, baseURL, target string, size int, declared bool) (int, int64) {
	t.Helper()
	var body io.Reader
	var ct string
	if declared {
		buf, ctype := t2nMultipart(t, size, map[string]string{"field": "x"})
		body, ct = buf, ctype
	} else {
		body, ct = multipartStream(t, size)
	}
	req, err := http.NewRequest(method, baseURL+target, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", ct)
	var sent atomic.Int64
	req.Body = &countingBody{r: req.Body, n: &sent}
	req.GetBody = nil
	if !declared {
		req.ContentLength = -1 // unknown: the body goes out chunked
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	resp.Body.Close()
	return resp.StatusCode, sent.Load()
}

// appReads serves a *Server behind a handler that counts the body bytes the application itself reads
// from each request. The kernel can hold several MiB of an upload in socket buffers, so a count on the
// client side measures the connection rather than what the server took.
type appReads struct {
	*httptest.Server
	counts chan int64
}

// newAppReads starts the counting server around srv.Handler() and returns it; the same *Server keeps
// serving the test server it was built with.
func newAppReads(t *testing.T, srv *Server) *appReads {
	t.Helper()
	inner := srv.Handler()
	a := &appReads{counts: make(chan int64, 16)}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n atomic.Int64
		if r.Body != nil {
			r.Body = &countingBody{r: r.Body, n: &n}
		}
		inner.ServeHTTP(w, r)
		a.counts <- n.Load()
	}))
	t.Cleanup(a.Close)
	return a
}

// upload sends an anonymous multipart POST (one "file" part of size bytes) through the counting server
// and reports the status, the body bytes the application read and the body bytes the client handed to
// the connection.
func (a *appReads) upload(t *testing.T, client *http.Client, method, target string, size int, declared bool) (int, int64, int64) {
	t.Helper()
	code, sent := anonUpload(t, client, method, a.URL, target, size, declared)
	select {
	case read := <-a.counts:
		return code, read, sent
	case <-time.After(30 * time.Second):
		t.Fatalf("%s %s: the request never reached the server", method, target)
		return 0, 0, 0
	}
}

// anonFormPost sends an anonymous multipart POST (one "file" part of size bytes) and returns the status.
func (a *appReads) formPost(t *testing.T, client *http.Client, method, target string, size int) int {
	t.Helper()
	code, _, _ := a.upload(t, client, method, target, size, true)
	return code
}

// The add-on upload URL carries the store's own body bound for an anonymous request, whatever the
// store's state: a declared length over the bound is answered 413 before any handler reads the body.
func TestAnonAddonUploadBodyLimitGontactForm(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	if err := srv.settings.Set(context.Background(), map[string]any{gontactSetting: true}); err != nil {
		t.Fatal(err)
	}
	app := newAppReads(t, srv)
	anon := anonHTTPClient()

	// The contact form fallback parses the posted form, so without the limit this request would read
	// the whole 40 MiB body.
	code, read, sent := app.upload(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 40<<20, true)
	t.Logf("a 40 MiB anonymous upload: the client handed %d body bytes to the connection", sent)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 40 MiB anonymous upload: %d, want 413", code)
	}
	if read != 0 {
		t.Errorf("the application read %d body bytes of a 40 MiB upload, want 0 (refused from the declared length)", read)
	}
	// A body below the bound is still served by the site, not refused by the limit.
	if code := app.formPost(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 2<<20); code == http.StatusRequestEntityTooLarge {
		t.Error("a 2 MiB anonymous upload was refused by the body limit")
	}
	// The upload bound belongs to the upload POST: another path keeps the visitor limit.
	code, read, sent = app.upload(t, anon, http.MethodPost, "/wp-login", 40<<20, true)
	t.Logf("a 40 MiB anonymous POST to /wp-login: the client handed %d body bytes to the connection", sent)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 40 MiB anonymous POST to /wp-login: %d, want 413", code)
	}
	if read != 0 {
		t.Errorf("the application read %d body bytes of a 40 MiB POST to /wp-login, want 0", read)
	}
	// A GET is not the upload form post, so the visitor limit stays.
	code, read, sent = app.upload(t, anon, http.MethodGet, "/?goo-ajax=addon_upload", 40<<20, true)
	t.Logf("a 40 MiB GET with the upload query: the client handed %d body bytes to the connection", sent)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 40 MiB GET with the upload query: %d, want 413", code)
	}
	if read != 0 {
		t.Errorf("the application read %d body bytes of a 40 MiB GET, want 0", read)
	}
}

// With the store on, the upload URL keeps the store's own bound: over it the request is answered
// 413 before the nonce is read, below it the route answers as it did before.
func TestAnonAddonUploadBodyLimitStore(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetExtension(ctx, paoKey, true); err != nil {
		t.Fatal(err)
	}
	app := newAppReads(t, srv)
	anon := anonHTTPClient()

	// The default setting (5 MB plus framing, 8 MB at least): a 2 MiB upload is answered by the route
	// and read under the store's bound.
	code, read, _ := app.upload(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 2<<20, true)
	if code != http.StatusBadRequest {
		t.Errorf("a 2 MiB anonymous upload of a type the store does not accept: %d, want 400", code)
	}
	if limit := gooUploadBodyLimit(srv); read <= 0 || read > limit {
		t.Errorf("the application read %d body bytes of a 2 MiB upload, want between 1 and %d (the store's bound)", read, limit)
	}
	// max_upload_mb = 1 keeps the 8 MB floor, so a 10 MiB upload is over the bound and is answered
	// before the route parses it into a form.
	if err := srv.gooSetOpts(ctx, map[string]any{"ext_" + paoKey + "_settings": map[string]any{"max_upload_mb": float64(1)}}); err != nil {
		t.Fatal(err)
	}
	code, read, sent := app.upload(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 10<<20, true)
	t.Logf("a 10 MiB upload with max_upload_mb=1: the client handed %d body bytes to the connection", sent)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 10 MiB anonymous upload with max_upload_mb=1: %d, want 413", code)
	}
	if read != 0 {
		t.Errorf("the application read %d body bytes of a 10 MiB upload with max_upload_mb=1, want 0", read)
	}
	if code := app.formPost(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 2<<20); code != http.StatusBadRequest {
		t.Errorf("a 2 MiB anonymous upload with max_upload_mb=1: %d, want 400", code)
	}
	// A store that accepts files larger than the visitor limit keeps doing so: with max_upload_mb = 50
	// a 40 MiB upload reaches the route (400: the store does not accept .bin files), as it did while the URL was exempt.
	if err := srv.gooSetOpts(ctx, map[string]any{"ext_" + paoKey + "_settings": map[string]any{"max_upload_mb": float64(50)}}); err != nil {
		t.Fatal(err)
	}
	code, read, _ = app.upload(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 40<<20, true)
	if code != http.StatusBadRequest {
		t.Errorf("a 40 MiB anonymous upload with max_upload_mb=50: %d, want 400 (answered by the route)", code)
	}
	if limit := gooUploadBodyLimit(srv); read <= 0 || read > limit {
		t.Errorf("the application read %d body bytes of a 40 MiB upload, want between 1 and %d (the store's bound)", read, limit)
	}
}

// The request shape matters: only a POST to the site root carries the store's upload bound. A GET, or
// a POST to another path, keeps the 32 MiB visitor limit, so a 10 MiB body (over the 8 MiB store
// bound, under the visitor limit) is not refused there.
func TestAnonAddonUploadRequestBodyShape(t *testing.T) {
	_, _, srv := gooSite(t)
	if err := srv.gooSetExtension(context.Background(), paoKey, true); err != nil {
		t.Fatal(err)
	}
	app := newAppReads(t, srv)
	anon := anonHTTPClient()
	const size = 10 << 20

	if code := app.formPost(t, anon, http.MethodGet, "/?goo-ajax=addon_upload", size); code == http.StatusRequestEntityTooLarge {
		t.Errorf("a 10 MiB GET with the upload query: %d, want no 413 (visitor limit)", code)
	}
	if code := app.formPost(t, anon, http.MethodPost, "/sample-page/?goo-ajax=addon_upload", size); code == http.StatusRequestEntityTooLarge {
		t.Errorf("a 10 MiB POST to another path: %d, want no 413 (visitor limit)", code)
	}
	code, read, _ := app.upload(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", size, true)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 10 MiB upload POST: %d, want 413", code)
	}
	if read != 0 {
		t.Errorf("the application read %d body bytes of a 10 MiB upload POST, want 0", read)
	}
}

// With the product add-on extension off there is no upload route, so a stored max_upload_mb above the
// visitor limit must not raise an anonymous request's limit: a 40 MiB upload keeps the 32 MiB limit.
func TestAnonAddonUploadBodyLimitExtensionOff(t *testing.T) {
	_, _, srv := gooSite(t)
	if err := srv.gooSetOpts(context.Background(), map[string]any{"ext_" + paoKey + "_settings": map[string]any{"max_upload_mb": float64(50)}}); err != nil {
		t.Fatal(err)
	}
	if srv.gooExtOn(paoKey) {
		t.Fatal("the product add-on extension is on")
	}
	app := newAppReads(t, srv)
	anon := anonHTTPClient()
	code, read, sent := app.upload(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 40<<20, true)
	t.Logf("a 40 MiB upload with the extension off: the client handed %d body bytes to the connection", sent)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 40 MiB anonymous upload with the extension off: %d, want 413", code)
	}
	if read != 0 {
		t.Errorf("the application read %d body bytes of a 40 MiB upload with the extension off, want 0", read)
	}
	// The visitor cap bounds that stored size: with the cap lowered, a 10 MiB upload is refused too,
	// instead of the stored 50 MB applying.
	old := anonMaxBody
	anonMaxBody = 4 << 20
	t.Cleanup(func() { anonMaxBody = old })
	code, read, _ = app.upload(t, anon, http.MethodPost, "/?goo-ajax=addon_upload", 10<<20, true)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("a 10 MiB anonymous upload with the extension off and a 4 MiB visitor cap: %d, want 413", code)
	}
	if read != 0 {
		t.Errorf("the application read %d body bytes of a 10 MiB upload with a 4 MiB visitor cap, want 0", read)
	}
}

// A request that declares no length is cut at the limit while it is read: the application never takes
// more than the MaxBytesReader bound in force (gooUploadBodyLimit here), not the whole body.
func TestAnonAddonUploadBodyLimitChunked(t *testing.T) {
	const body = 96 << 20

	t.Run("contact form", func(t *testing.T) {
		ts, c, srv := testServerBuilderOff(t)
		installAndLogin(t, ts, c)
		if err := srv.settings.Set(context.Background(), map[string]any{gontactSetting: true}); err != nil {
			t.Fatal(err)
		}
		app := newAppReads(t, srv)
		limit := gooUploadBodyLimit(srv) // the extension is off and no size is stored
		code, read, sent := app.upload(t, anonHTTPClient(), http.MethodPost, "/?goo-ajax=addon_upload", body, false)
		t.Logf("chunked 96 MiB upload with the extension off: %d, the application read %d, the client handed %d", code, read, sent)
		if read > limit+1 {
			t.Errorf("the application read %d body bytes, want at most %d (the bound in force)", read, limit+1)
		}
		if read >= int64(body)/4 {
			t.Errorf("the application read %d of %d body bytes, want far less than the body", read, int64(body))
		}
	})

	t.Run("store", func(t *testing.T) {
		_, _, srv := gooSite(t)
		if err := srv.gooSetExtension(context.Background(), paoKey, true); err != nil {
			t.Fatal(err)
		}
		app := newAppReads(t, srv)
		limit := gooUploadBodyLimit(srv) // the default max_upload_mb (5) bounds the upload POST at 8 MiB
		code, read, sent := app.upload(t, anonHTTPClient(), http.MethodPost, "/?goo-ajax=addon_upload", body, false)
		t.Logf("chunked 96 MiB upload with the store bound: %d, the application read %d, the client handed %d", code, read, sent)
		if read > limit+1 {
			t.Errorf("the application read %d body bytes, want at most %d (the bound in force)", read, limit+1)
		}
		if read >= int64(body)/4 {
			t.Errorf("the application read %d of %d body bytes, want far less than the body", read, int64(body))
		}
	})
}
