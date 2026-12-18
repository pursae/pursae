package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/config"
	"wpgo/internal/db"
)

// Operations plumbing around every request: liveness and readiness probes, request IDs, the
// access log and the per-read body deadline (see newHTTPServer in cmd/wpgo for the timeouts).

// HeaderRequestID carries the request ID: taken from the proxy when it looks sane, else generated;
// echoed on the response and written to the access log.
const HeaderRequestID = "X-Request-ID"

var requestIDRe = regexp.MustCompile(`^[A-Za-z0-9._:@/+=-]{1,128}$`)

// bodyIdleTimeout is how long a request body may make no progress: a client that stops sending
// mid-upload fails after it instead of holding the connection and its handler forever. There is
// no limit on the total time (a 16 GB backup import over a slow link is fine).
var bodyIdleTimeout = time.Minute

// opsHandler wraps the site handler: /healthz and /readyz first (before maintenance mode, the
// security plugin and the page cache), then a request ID and the body deadline.
func (s *Server) opsHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			s.healthz(w, r)
			return
		case "/readyz":
			s.readyz(w, r)
			return
		case "/metrics":
			if s.serveMetrics(w, r) {
				return
			}
		}
		id := r.Header.Get(HeaderRequestID)
		if !requestIDRe.MatchString(id) {
			id = newRequestID()
			r.Header.Set(HeaderRequestID, id)
		}
		w.Header().Set(HeaderRequestID, id)
		if r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0 {
			if limit := requestBodyLimit(r); limit > 0 {
				if r.ContentLength > limit {
					w.Header().Set("Connection", "close")
					http.Error(w, "Request Entity Too Large", http.StatusRequestEntityTooLarge)
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			r.Body = &idleBody{ReadCloser: r.Body, rc: http.NewResponseController(w), idle: bodyIdleTimeout}
		}
		next.ServeHTTP(w, r)
	})
}

// maxRequestBody bounds every request body (PHP's post_max_size): without it any visitor could stream
// an endless multipart body to a form handler, which net/http spools to temporary files with no size
// limit, or an endless JSON body into memory. It clears the largest upload a handler accepts (a 256 MB
// WXR import, 4 x 64 MB Headless uploads) with room for the multipart framing. A variable for tests.
var maxRequestBody int64 = 512 << 20

// requestBodyLimit is the body limit of a request, 0 for none: the Backup Manager import streams
// archives of up to 16 GB to disk and enforces that limit itself (bmgrUpload).
func requestBodyLimit(r *http.Request) int64 {
	switch r.URL.Path {
	case "/wp-admin/admin", "/wp-admin/admin.php":
		q := r.URL.Query()
		if q.Get("page") == bmgrSlug && q.Get("action") == "upload" {
			return 0
		}
	case "/wp-admin/import-wordpress":
		if r.URL.Query().Get("action") == "upload" {
			return 0 // a WP to Pursae package: wp2pUpload streams it to disk with its own limit
		}
	}
	return maxRequestBody
}

// anonMaxBody bounds the body of a request with neither a signed-in user nor an Authorization
// header: a visitor's forms (comments, checkout, forum, contact forms without JavaScript) fit well
// within it, and any handler that parses a form first could otherwise spool maxRequestBody to disk.
// A variable for tests.
var anonMaxBody int64 = 32 << 20

// anonBodyExempt lists the anonymous routes that bound the body themselves by their own settings
// (contact form file fields) or carry credentials in it (XML-RPC), and the REST API when the request
// carries a Bearer/Basic credential: that body stays bounded as a visitor's until the credential
// authenticates (anonBodyExemption, liftBodyLimit). Elsewhere an
// Authorization header is no credential, so it exempts nothing. The product add-on upload is not
// exempt: anonRequestLimit gives it the store's own upload bound (gooUploadBodyLimit).
func anonBodyExempt(r *http.Request) bool {
	exempt, _ := anonBodyExemption(r)
	return exempt
}

// anonBodyExemption is anonBodyExempt, and whether the exemption rests only on the credential in the
// Authorization header: such a body stays bounded by anonMaxBody until the credential checks out
// (liftBodyLimit), so a made-up "Bearer x" cannot send more than a visitor even if something reads
// the body before the REST API rejects it.
func anonBodyExemption(r *http.Request) (exempt, needsAuth bool) {
	p := strings.TrimSuffix(r.URL.Path, ".php")
	if p == "/xmlrpc" {
		return true, false
	}
	q := r.URL.Query()
	var route string
	switch {
	case strings.HasPrefix(p, "/wp-json/"):
		route = strings.TrimPrefix(p, "/wp-json")
	case p == "/" || p == "/index":
		route = q.Get("rest_route")
	}
	if route == "" {
		return false, false
	}
	if strings.HasPrefix(route, "/contact-form-7/v1/contact-forms/") && strings.HasSuffix(route, "/feedback") {
		return true, false
	}
	if restAuthScheme(r.Header.Get("Authorization")) {
		return true, true
	}
	return false, false
}

// pendingAuthBody bounds a credential-carrying body by limit until lift: then it reads on unbounded
// (maxRequestBody still applies around it). Over the limit it fails as http.MaxBytesReader does.
type pendingAuthBody struct {
	io.ReadCloser
	limit  int64
	read   atomic.Int64
	lifted atomic.Bool
}

func (b *pendingAuthBody) Read(p []byte) (int, error) {
	if !b.lifted.Load() {
		left := b.limit - b.read.Load()
		if left <= 0 {
			return 0, &http.MaxBytesError{Limit: b.limit}
		}
		if int64(len(p)) > left {
			p = p[:left]
		}
	}
	n, err := b.ReadCloser.Read(p)
	b.read.Add(int64(n))
	return n, err
}

const ctxPendingAuthBody = "wpgo.pendingAuthBody"

// liftBodyLimit lifts the visitor bound of a credential-carrying request (anonBoundBody) once its
// credential authenticated a user or token.
func liftBodyLimit(c *gin.Context) {
	if v, ok := c.Get(ctxPendingAuthBody); ok {
		v.(*pendingAuthBody).lifted.Store(true)
	}
}

// restAuthScheme reports whether an Authorization header uses a scheme the REST API authenticates
// (restAuthUser: Bearer and Basic, any case). Another scheme ("Foo x") is no credential and must not
// lift the visitor body limit.
func restAuthScheme(h string) bool {
	scheme, val, ok := strings.Cut(strings.TrimSpace(h), " ")
	return ok && strings.TrimSpace(val) != "" && (strings.EqualFold(scheme, "Bearer") || strings.EqualFold(scheme, "Basic"))
}

// gooAddonUploadRequest reports the request shape the add-on upload route answers (paoFrontRoute): a
// POST to the site root carrying the upload action. Other methods and paths keep the visitor limit.
func gooAddonUploadRequest(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch strings.TrimSuffix(r.URL.Path, ".php") {
	case "/", "/index":
		return r.URL.Query().Get("goo-ajax") == "addon_upload"
	}
	return false
}

// anonRequestLimit is the body limit of an anonymous request: the store's own upload bound on an
// add-on upload POST, and anonMaxBody everywhere else. While the product add-on extension is off
// its route answers nothing, so a stored upload size must not raise the visitor limit.
func (s *Server) anonRequestLimit(r *http.Request) int64 {
	if !gooAddonUploadRequest(r) {
		return anonMaxBody
	}
	if s.gooExtOn(paoKey) { // the store bounds the upload by its own file size setting
		return gooUploadBodyLimit(s)
	}
	limit := gooUploadBodyLimit(s)
	if _, stored := s.gooOptMap("ext_" + paoKey + "_settings")["max_upload_mb"]; stored {
		limit = min(limit, anonMaxBody) // a size stored for a switched-off module is capped
	}
	return limit
}

// anonBoundBody applies the body limit of an anonymous request (anonRequestLimit); false when it
// answered 413.
func (s *Server) anonBoundBody(c *gin.Context) bool {
	r := c.Request
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return true
	}
	if exempt, needsAuth := anonBodyExemption(r); exempt {
		if needsAuth {
			b := &pendingAuthBody{ReadCloser: r.Body, limit: anonMaxBody}
			r.Body = b
			c.Set(ctxPendingAuthBody, b)
		}
		return true
	}
	limit := s.anonRequestLimit(r)
	if r.ContentLength > limit {
		c.Header("Connection", "close")
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return false
	}
	r.Body = http.MaxBytesReader(c.Writer, r.Body, limit)
	return true
}

func newRequestID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// idleBody sets the connection's read deadline before each read of the body and clears it once
// the body is done: a stalled client fails after bodyIdleTimeout, while a handler that keeps
// working after reading the body is not cut off (an expired deadline would cancel its context).
type idleBody struct {
	io.ReadCloser
	rc   *http.ResponseController
	idle time.Duration

	mu   sync.Mutex
	done bool
}

func (b *idleBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	if !b.done {
		_ = b.rc.SetReadDeadline(time.Now().Add(b.idle))
	}
	b.mu.Unlock()
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.finish()
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.finish()
	return b.ReadCloser.Close()
}

// finish clears the read deadline once. Read and Close run on different goroutines: the handler
// reads the body while net/http closes it when the request is canceled.
func (b *idleBody) finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done {
		return
	}
	b.done = true
	_ = b.rc.SetReadDeadline(time.Time{})
}

// healthz is the liveness probe: the process serves HTTP. It does not touch the database, so a
// database outage does not get the container restarted in a loop.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	probeAnswer(w, r, http.StatusOK, "ok")
}

// readyz is the readiness probe: the database answers, every migration of this binary is applied
// and the schema guard lets this binary run on the database. It is cheap (a ping, plus one small
// query every schemaGuardTTL) and unauthenticated; the core update confirms a new binary with it.
func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.Pool.Ping(ctx); err != nil {
		probeAnswer(w, r, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	if !migrationsApplied.Load() {
		n, err := db.Pending(ctx, s.store.Pool)
		if err != nil || n > 0 {
			probeAnswer(w, r, http.StatusServiceUnavailable, "migrations pending")
			return
		}
		migrationsApplied.Store(true) // migrations are embedded: once applied, they stay applied
	}
	// The schema guard (schema_guard.go): a binary below the floor a newer release recorded is not
	// ready (it runs only with PURSAE_ALLOW_OLDER_BINARY=1); a newer but compatible schema is.
	st, err := s.schemaStatus(ctx)
	switch {
	case err != nil:
		probeAnswer(w, r, http.StatusServiceUnavailable, "schema check failed")
	case st.TooOld():
		// The probe is anonymous: versions stay in the server log, not in the answer.
		log.Printf("readyz: schema too new: the database needs Pursae %s or newer, this is %s", st.MinBinary, st.Binary)
		probeAnswer(w, r, http.StatusServiceUnavailable, "not ready")
	case st.Newer():
		probeAnswer(w, r, http.StatusOK, "ok")
	default:
		probeAnswer(w, r, http.StatusOK, "ok")
	}
}

var migrationsApplied atomic.Bool

func probeAnswer(w http.ResponseWriter, r *http.Request, code int, msg string) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD")
		code, msg = http.StatusMethodNotAllowed, "method not allowed"
	}
	w.WriteHeader(code)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, msg+"\n")
	}
}

// accessLog writes one line per request: status, method, URI, duration and request ID. With
// PURSAE_LOG_FORMAT=json the line is a JSON object (log/slog) for log shippers. Static assets are
// not logged; probes never reach it (opsHandler answers them). Requests answered before gin
// (firewall, AdminSecGo, maintenance, GoCDN, page cache hits) are logged by outerGuard instead;
// accessLog marks the request so outerGuard does not log it twice.
func accessLog() gin.HandlerFunc {
	jl := accessJSONLogger()
	return func(c *gin.Context) {
		start := time.Now()
		if m, ok := c.Request.Context().Value(accessLogKey{}).(*accessLogMark); ok {
			m.logged.Store(true)
		}
		c.Next()
		writeAccessLog(jl, c.Request, c.Writer.Status(), time.Since(start), clientIP(c))
	}
}

func accessJSONLogger() *slog.Logger {
	if strings.EqualFold(config.Env("LOG_FORMAT"), "json") {
		return slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	return nil
}

// writeAccessLog writes the access log line of r (see accessLog).
func writeAccessLog(jl *slog.Logger, r *http.Request, status int, d time.Duration, ip string) {
	p := r.URL.Path
	if strings.HasPrefix(p, "/wp-admin/assets/") || strings.HasPrefix(p, "/wp-includes/") || strings.HasPrefix(p, "/wp-content/") {
		return
	}
	d = d.Round(time.Microsecond)
	id := r.Header.Get(HeaderRequestID)
	uri := redactRequestURI(r.URL)
	if jl != nil {
		jl.LogAttrs(r.Context(), slog.LevelInfo, "request",
			slog.Int("status", status), slog.String("method", r.Method),
			slog.String("uri", uri), slog.Duration("duration", d),
			slog.String("ip", ip), slog.String("request_id", id))
		return
	}
	// The URI comes from the request line and the id from a header: net/http rejects CR and LF in
	// both, so neither can start a forged log line.
	log.Printf("%d %s %s %s id=%s", status, r.Method, uri, d, id) //nolint:gosec // G706: see above
}

type accessLogKey struct{}

// accessLogMark records that gin's accessLog saw the request.
type accessLogMark struct{ logged atomic.Bool }

// outerGuard wraps everything Handler serves before gin (firewall, AdminSecGo, maintenance, GoCDN,
// HeadlessGo, the page cache): a panic there answers 500 and is logged with its stack instead of
// dropping the connection, and the request gets an access log line unless gin's accessLog wrote one.
func (s *Server) outerGuard(next http.Handler) http.Handler {
	jl := accessJSONLogger()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		mark := &accessLogMark{}
		r = r.WithContext(context.WithValue(r.Context(), accessLogKey{}, mark))
		sw := &guardWriter{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler { //nolint:errorlint // sentinel compared as net/http does
					panic(v)
				}
				slog.Error("panic serving request", "uri", redactRequestURI(r.URL), "panic", v, "stack", string(debug.Stack()),
					"request_id", r.Header.Get(HeaderRequestID))
				if !sw.wrote && !sw.hijacked {
					http.Error(sw, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
				}
			}
			if !mark.logged.Load() && !sw.hijacked {
				writeAccessLog(jl, r, sw.status(), time.Since(start), s.requestIP(r))
			}
		}()
		next.ServeHTTP(sw, r)
	})
}

// guardWriter records the status of the response for outerGuard.
type guardWriter struct {
	http.ResponseWriter
	code     int
	wrote    bool
	hijacked bool
}

func (g *guardWriter) WriteHeader(code int) {
	if !g.wrote {
		g.code, g.wrote = code, code >= 200 || code == http.StatusSwitchingProtocols
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *guardWriter) Write(b []byte) (int, error) {
	if !g.wrote {
		g.code, g.wrote = http.StatusOK, true
	}
	return g.ResponseWriter.Write(b)
}

func (g *guardWriter) status() int {
	if g.code == 0 {
		return http.StatusOK
	}
	return g.code
}

func (g *guardWriter) Flush() { _ = http.NewResponseController(g.ResponseWriter).Flush() }

func (g *guardWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(g.ResponseWriter).Hijack()
	if err == nil {
		g.hijacked = true
	}
	return conn, rw, err
}

// Unwrap lets http.ResponseController reach the connection (deadlines, full duplex).
func (g *guardWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

// sensitiveQuery names query parameters that carry credentials in URLs Pursae accepts or makes.
// WooCommerce accepts consumer_secret on the query string; order, download and password-reset
// links use key; the installer, mail webhooks and gift card links use token; OAuth callbacks
// (Search Console, Google sign-in, SMTP) carry code and state; headless previews use
// previewToken; privacy requests use confirm_key; the admin e-mail change uses adminhash; the Web
// Builder live frame uses wb-live-frame; WordPress nonces ride as _wpnonce, _ajax_nonce,
// _wcsnonce, nonce and preview_nonce; the hosted-payment bridge and the forum's confirmation link
// carry the order or confirmation key as k; the cart's gift card "Remove" link carries the card's code
// (its balance) as giftcard. The access log must not keep them.
func sensitiveQuery(k string) bool {
	switch strings.ToLower(k) {
	case "consumer_secret", "password", "passwd", "pass", "secret", "token",
		"access_token", "refresh_token", "key", "k",
		"code", "state", "previewtoken", "preview_token", "confirm_key", "adminhash",
		"wb-live-frame", "_wpnonce", "_ajax_nonce", "_wcsnonce", "nonce", "preview_nonce", "giftcard":
		return true
	}
	return false
}

// redactRequestURI is RequestURI with credential query values replaced by "redacted". The raw
// query is scanned pair by pair (split on & and ;) rather than parsed, so a malformed query that
// url.ParseQuery rejects is still redacted, and the other parameters keep their order and
// encoding. A URI with none of those parameters is returned unchanged.
//
// A query key without a value (the maintenance direct-access link, home/?<secret>) is a capability
// itself and is replaced whole, and the token segment of a path that carries one (the Pixel product
// feed, /pixelgo-feed/<token>) is redacted too.
func redactRequestURI(u *url.URL) string {
	if u == nil {
		return ""
	}
	if p, ok := redactPathToken(u); ok {
		clone := *u
		clone.Path, clone.RawPath = p, ""
		u = &clone
	}
	if u.RawQuery == "" {
		return u.RequestURI()
	}
	raw := u.RawQuery
	var b strings.Builder
	changed := false
	for raw != "" {
		pair, sep := raw, ""
		if i := strings.IndexAny(raw, "&;"); i >= 0 {
			pair, sep, raw = raw[:i], raw[i:i+1], raw[i+1:]
		} else {
			raw = ""
		}
		if k, v, ok := strings.Cut(pair, "="); ok && v != "redacted" && sensitiveQuery(lenientUnescape(k)) {
			pair = k + "=redacted"
			changed = true
		} else if !ok && pair != "" && pair != "redacted" {
			pair = "redacted"
			changed = true
		}
		b.WriteString(pair)
		b.WriteString(sep)
	}
	if !changed {
		return u.RequestURI()
	}
	clone := *u
	clone.RawQuery = b.String()
	return clone.RequestURI()
}

// sensitivePathPrefixes are paths whose next segment is a bearer token.
var sensitivePathPrefixes = []string{"/pixelgo-feed/"}

// redactPathToken returns u's path with the token segment after a sensitivePathPrefixes entry
// replaced by "redacted", and whether it changed anything.
func redactPathToken(u *url.URL) (string, bool) {
	for _, pre := range sensitivePathPrefixes {
		if rest, ok := strings.CutPrefix(u.Path, pre); ok && rest != "" && rest != "redacted" {
			tail := ""
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				tail = rest[i:]
			}
			return pre + "redacted" + tail, true
		}
	}
	return "", false
}

// lenientUnescape decodes a query key like url.QueryUnescape but never fails: '+' is a space, a
// valid %XX is its byte, and a broken escape is kept as written.
func lenientUnescape(s string) string {
	if k, err := url.QueryUnescape(s); err == nil {
		return k
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '+':
			b.WriteByte(' ')
		case c == '%' && i+2 < len(s) && isHexDigit(s[i+1]) && isHexDigit(s[i+2]):
			n, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b.WriteByte(byte(n))
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isHexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}
