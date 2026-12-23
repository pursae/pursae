package cache

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"wpgo/internal/cspnonce"
)

// Response headers the application uses to talk to the cache. All but HeaderStatus are
// always stripped before the response reaches the client.
const (
	// HeaderTags lists the tags of a page: "home,post:12,term:3,author:1,feed".
	HeaderTags = "X-WPGo-Cache-Tags"
	// HeaderTTL overrides the TTL in seconds; "0" disables caching.
	HeaderTTL = "X-WPGo-Cache-TTL"
	// HeaderControl set to "no-cache" (or "private", "no-store") disables caching.
	HeaderControl = "X-WPGo-Cache-Control"
	// HeaderPrivateDefault marks a private Cache-Control as the application's default for signed-in
	// visitors, not a choice of the page: it does not keep the page out of the visitor's own bucket
	// (Config.CacheLoggedIn). A response that is not stored keeps its Cache-Control.
	HeaderPrivateDefault = "X-WPGo-Cache-Private-Default"
	// HeaderStatus is set by the cache on page responses: hit, miss or bypass.
	HeaderStatus = "X-WPGo-Cache"
	// HeaderOptimize set to "as-written" keeps a page's markup out of the image optimizer
	// (OptimizeConfig.LazyImages): an imported design prints its images as written and decides
	// itself what loads when (a hero with fetchpriority="high", a lazy loader of its own).
	HeaderOptimize = "X-WPGo-Cache-Optimize"
)

// Options carries dependencies supplied by the core.
type Options struct {
	// LoginCookie is the name of the core's login cookie. Default "wpgo_logged_in".
	LoginCookie string
	// Logger receives warnings (disk errors). Default slog.Default().
	Logger *slog.Logger
	// Now is the clock. Default time.Now.
	Now func() time.Time
	// Store, when set, is used instead of building one from Config.
	Store *Store
	// IsLiteSpeed overrides detection of a LiteSpeed front server for HintAuto.
	IsLiteSpeed func(*http.Request) bool
	// OnPurge, when set, is called for PurgeAll, PurgeTags, PurgeURL and retirement, so the core
	// can pass the purge on to other processes serving the same site.
	OnPurge func(Purge)
	// TrustForwarded reports whether r's immediate peer may set X-Forwarded-Proto.
	// Nil means the header is ignored: a client that is not a trusted proxy cannot
	// choose the scheme stored in the cache key. The server passes the same peer
	// check requestIP uses.
	TrustForwarded func(*http.Request) bool
	// CSPMode, when set, is the server's current CSP state: the CSP mode (csp_mode), optionally
	// followed by ":" and more of what decides which scripts carry the nonce. Entries remember it,
	// and an entry stored under another state (another policy header, another delayed-script
	// loader, other nonced scripts) is not served. The delayed-script loader is strict when the
	// mode is "enforce".
	CSPMode func() string
	// OnNotFound, when set, is called for every 404 answered from the cache: the application that
	// counts missing addresses does not see those requests. It must not block.
	OnNotFound func(*http.Request)
}

// Purge describes one purge: everything, a set of tags, or every cached variant of a URL.
type Purge struct {
	All  bool     `json:"a,omitempty"`
	Tags []string `json:"t,omitempty"`
	URL  string   `json:"u,omitempty"`
}

// Cache is the wpgo-cache engine: a middleware plus the purge API.
type Cache struct {
	cfg            Config
	store          *Store
	log            *slog.Logger
	now            func() time.Time
	loginCookie    string
	bypassCookies  []string
	allowedQuery   map[string]bool
	detectLS       func(*http.Request) bool
	lsEnv          bool
	trustForwarded func(*http.Request) bool
	cspModeFn      func() string
	onNotFound     func(*http.Request)

	onPurge func(Purge)

	publishMu sync.RWMutex // orders stores and purges against retirement
	retired   bool         // guarded by publishMu

	failed     failedPages // pages whose last render failed (MarkFailed)
	flight     flightGroup
	flightWait time.Duration // how long a request waits for a concurrent render of its page
}

// New builds a cache. If the disk directory cannot be used, persistence is disabled
// and a warning is logged; the in-memory cache still works.
func New(cfg Config, opts Options) *Cache {
	cfg = cfg.normalized()
	c := &Cache{
		cfg:            cfg,
		log:            opts.Logger,
		now:            opts.Now,
		loginCookie:    opts.LoginCookie,
		detectLS:       opts.IsLiteSpeed,
		onPurge:        opts.OnPurge,
		trustForwarded: opts.TrustForwarded,
		cspModeFn:      opts.CSPMode,
		onNotFound:     opts.OnNotFound,
	}
	if c.log == nil {
		c.log = slog.Default()
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.loginCookie == "" {
		c.loginCookie = DefaultLoginCookie
	}
	c.bypassCookies = append([]string(nil), cfg.BypassCookies...)
	c.allowedQuery = make(map[string]bool, len(cfg.CacheQueryStrings))
	for _, q := range cfg.CacheQueryStrings {
		c.allowedQuery[q] = true
	}
	c.lsEnv = os.Getenv("X_LSCACHE") != "" || os.Getenv("LSCACHE") != ""
	c.flightWait = defaultFlightWait

	c.store = opts.Store
	if c.store == nil {
		so := StoreOptions{MaxEntries: cfg.MaxEntries, MaxBytes: cfg.MaxBytes, DiskDir: cfg.DiskDir, Now: c.now, Logger: c.log}
		s, err := NewStore(so)
		if err != nil {
			c.log.Warn("wpgo-cache: disk persistence disabled", "dir", cfg.DiskDir, "err", err)
			so.DiskDir = ""
			s, _ = NewStore(so)
		}
		c.store = s
	}
	return c
}

// Config returns an independent snapshot of the effective configuration.
func (c *Cache) Config() Config { return c.cfg.clone() }

// Store returns the underlying store.
func (c *Cache) Store() *Store { return c.store }

// Retire empties the cache and prevents its middleware and purge methods from
// modifying the store after its disk directory is handed to another cache.
func (c *Cache) Retire() {
	c.publishMu.Lock()
	if c.retired {
		c.publishMu.Unlock()
		return
	}
	c.retired = true
	c.store.PurgeAll()
	c.publishMu.Unlock()

	if c.onPurge != nil {
		c.onPurge(Purge{All: true})
	}
}

// storeRendered returns false if the cache has been retired during the request.
func (c *Cache) storeRendered(e *Entry, generation uint64) bool {
	c.publishMu.RLock()
	defer c.publishMu.RUnlock()
	if c.retired {
		return false
	}
	_ = c.store.SetSince(e, generation)
	return true
}

// PurgeAll empties the cache.
func (c *Cache) PurgeAll() int { return c.purge(Purge{All: true}) }

// PurgeTags removes every page carrying any of tags.
func (c *Cache) PurgeTags(tags ...string) int {
	if len(tags) == 0 {
		return 0
	}
	return c.purge(Purge{Tags: tags})
}

// PurgeURL removes every cached variant of a URL's path.
func (c *Cache) PurgeURL(u string) int { return c.purge(Purge{URL: u}) }

func (c *Cache) purge(p Purge) int {
	n := c.Apply(p)
	if c.onPurge != nil {
		c.onPurge(p)
	}
	return n
}

// Apply runs a purge on this cache only, without calling [Options.OnPurge]: the core uses it for
// purges another process announced.
func (c *Cache) Apply(p Purge) int {
	c.publishMu.RLock()
	defer c.publishMu.RUnlock()
	if c.retired {
		return 0
	}
	switch {
	case p.All:
		return c.store.PurgeAll()
	case p.URL != "":
		return c.store.PurgeURL(p.URL)
	case len(p.Tags) > 0:
		return c.store.PurgeTags(p.Tags...)
	}
	return 0
}

// PurgeExpired removes expired entries.
func (c *Cache) PurgeExpired() int { return c.store.PurgeExpired() }

// Stats returns store statistics.
func (c *Cache) Stats() Stats { return c.store.Stats() }

// RunJanitor calls PurgeExpired every interval until ctx is done.
func (c *Cache) RunJanitor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.PurgeExpired()
		}
	}
}

// Middleware wraps the public-site handler. Cacheable GET/HEAD requests are served
// from the cache when possible; misses are rendered by next, captured, stored and
// served. Everything else streams through untouched apart from the removal of the
// internal X-WPGo-Cache-* headers.
func (c *Cache) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = WithDegradedFlag(r)
		d := c.Classify(r)
		if d.Key == "" {
			pw := &passWriter{ResponseWriter: w, c: c, r: r}
			next.ServeHTTP(pw, r)
			pw.finish()
			return
		}
		if e, ok := c.store.getShared(d.Key); ok && cacheableVary(e.Header) && e.usable(c.cspMode()) {
			c.serve(w, r, e, "hit", d.Private)
			return
		}
		var release func()
		if r.Method == http.MethodGet && !d.Private {
			// Concurrent misses of one page render it once: the others wait for that render
			// and are then served from the cache with their own conditional and encoding
			// negotiation. When it was not stored (not cacheable, purged meanwhile) or takes
			// too long, they render the page themselves.
			var wait <-chan struct{}
			if release, wait = c.flight.join(d.Key); wait != nil {
				t := time.NewTimer(c.flightWait)
				select {
				case <-wait:
				case <-t.C:
				case <-r.Context().Done():
					t.Stop()
					return
				}
				t.Stop()
				if e, ok := c.store.getShared(d.Key); ok && cacheableVary(e.Header) && e.usable(c.cspMode()) {
					c.serve(w, r, e, "hit", d.Private)
					return
				}
			} else {
				defer release()
			}
		}
		cw := newCaptureWriter(w, c, r, d)
		cw.release = release
		next.ServeHTTP(cw, r)
		cw.finish()
	})
}

// defaultFlightWait bounds how long a request waits for another request's render of the same page.
const defaultFlightWait = 10 * time.Second

// flightGroup tracks the page renders in progress by cache key.
type flightGroup struct {
	mu sync.Mutex
	m  map[string]chan struct{}
}

// join makes the caller the render of key (release != nil, to be called once the page is stored
// or abandoned) or returns the channel closed when the render in progress ends (wait != nil).
func (f *flightGroup) join(key string) (release func(), wait <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ch, ok := f.m[key]; ok {
		return nil, ch
	}
	if f.m == nil {
		f.m = make(map[string]chan struct{})
	}
	ch := make(chan struct{})
	f.m[key] = ch
	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			delete(f.m, key)
			f.mu.Unlock()
			close(ch)
		})
	}, nil
}

// serve writes a cached (or just captured) entry, negotiating gzip and ETag.
func (c *Cache) serve(w http.ResponseWriter, r *http.Request, e *Entry, status string, private bool) {
	if c.onNotFound != nil && status == "hit" && e.Status == http.StatusNotFound {
		c.onNotFound(r)
	}
	h := w.Header()
	for _, k := range unstoredHeaders {
		h.Del(k)
	}
	for k, vs := range e.Header {
		if k == requestIDHeader { // entries stored before it was filtered: keep the live request's ID
			continue
		}
		h[k] = append([]string(nil), vs...)
	}
	now := c.now()
	age := now.Sub(e.Created)
	if age < 0 {
		age = 0
	}
	h.Set(HeaderStatus, status)
	h.Set("Age", strconv.Itoa(int(age/time.Second)))
	if private || e.Failed {
		h.Set("Cache-Control", "private, no-cache")
		c.writeNoCacheHints(h, r)
	} else {
		c.writePublicHints(h, r, e.Expires.Sub(now), e.Expires.Sub(e.Created), e.Tags)
	}

	body, etag := e.Body, e.ETag
	if e.Gzip != nil || e.NonceGz != nil {
		addVary(h, "Accept-Encoding")
		if acceptsGzip(strings.Join(r.Header.Values("Accept-Encoding"), ",")) {
			gz := e.Gzip
			if gz == nil {
				// A nonced body: assembled with this response's nonce, so the server's swap (which
				// skips encoded bodies) and its gzip middleware have nothing left to do.
				if nonce, ok := cspnonce.FromWriter(w); ok {
					gz, _ = e.nonceGzip(nonce)
				}
			}
			if gz != nil {
				body = gz
				etag = strings.TrimSuffix(e.ETag, `"`) + `-gz"`
				h.Set("Content-Encoding", "gzip")
			}
		}
	}
	if e.Status == http.StatusOK {
		h.Set("ETag", etag)
		if inm := r.Header.Get("If-None-Match"); inm != "" && etagMatch(inm, etag) {
			h.Del("Content-Type")
			h.Del("Content-Encoding")
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(e.Status)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

// etagMatch implements weak comparison for If-None-Match against the selected representation.
func etagMatch(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "*" {
		return true
	}
	base := strings.Trim(etag, `"`)
	for header != "" {
		header = strings.TrimPrefix(strings.TrimLeft(header, " \t,"), "W/")
		if !strings.HasPrefix(header, `"`) {
			return false
		}
		tag, rest, ok := strings.Cut(header[1:], `"`)
		rest = strings.TrimLeft(rest, " \t")
		if !ok || (rest != "" && rest[0] != ',') {
			return false
		}
		if tag == base {
			return true
		}
		header = rest
	}
	return false
}

// acceptsGzip parses Accept-Encoding, honoring q=0.
func acceptsGzip(v string) bool {
	star := false
	for _, part := range strings.Split(v, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		name = strings.ToLower(strings.TrimSpace(name))
		zero := false
		for _, p := range strings.Split(params, ";") {
			k, val, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.EqualFold(k, "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && q == 0 {
					zero = true
				}
			}
		}
		switch name {
		case "gzip", "x-gzip":
			return !zero
		case "*":
			star = !zero
		}
	}
	return star
}

func addVary(h http.Header, field string) {
	for _, v := range h.Values("Vary") {
		if hasToken(v, field) || strings.TrimSpace(v) == "*" {
			return
		}
	}
	h.Add("Vary", field)
}

// stripInternal removes the application-to-cache headers.
func stripInternal(h http.Header) {
	h.Del(HeaderTags)
	h.Del(HeaderTTL)
	h.Del(HeaderControl)
	h.Del(HeaderPrivateDefault)
	h.Del(HeaderOptimize)
}

func (c *Cache) cspMode() string {
	if c.cspModeFn == nil {
		return ""
	}
	return c.cspModeFn()
}
