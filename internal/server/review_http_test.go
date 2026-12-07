package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// H-12: only Bearer and Basic (any case) lift the visitor body limit on REST routes.
func TestAnonBodyExemptAuthScheme(t *testing.T) {
	cases := map[string]bool{"Bearer abc": true, "bearer abc": true, "BASIC dXNlcjpwdw==": true,
		"Foo x": false, "Bearer": false, "Bearer   ": false, "x": false, "": false}
	for h, want := range cases {
		r := httptest.NewRequest(http.MethodPost, "/wp-json/wp/v2/posts", nil)
		if h != "" {
			r.Header.Set("Authorization", h)
		}
		if got := anonBodyExempt(r); got != want {
			t.Errorf("Authorization %q: exempt=%v, want %v", h, got, want)
		}
	}
}

// H-10: a panic before gin answers 500 instead of dropping the connection.
func TestOuterGuardRecoversPanic(t *testing.T) {
	s := &Server{}
	h := s.outerGuard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", rec.Code)
	}
}

// H-10: gin's accessLog marks the request, so outerGuard does not write a second line.
func TestOuterGuardAccessLogMark(t *testing.T) {
	r := gin.New()
	r.Use(accessLog())
	r.GET("/x", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	var mark *accessLogMark
	h := (&Server{}).outerGuard(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mark, _ = req.Context().Value(accessLogKey{}).(*accessLogMark)
		r.ServeHTTP(w, req)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	if mark == nil || !mark.logged.Load() {
		t.Fatal("gin's accessLog did not mark the request")
	}
}

// H-11: writes run on a detached context, reads keep the client's; clientContext still sees it go.
func TestWritesRunToEnd(t *testing.T) {
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		r := gin.New()
		r.ContextWithFallback = true
		r.Use(writesRunToEnd())
		var reqErr, clientErr error
		r.Handle(m, "/x", func(c *gin.Context) { reqErr, clientErr = c.Err(), clientContext(c).Err() })
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(m, "/x", nil).WithContext(ctx))
		if clientErr == nil {
			t.Errorf("%s: clientContext not cancelled", m)
		}
		if (m == http.MethodGet) != (reqErr != nil) {
			t.Errorf("%s: request context err %v", m, reqErr)
		}
	}
}

// H-07: the gate's path is normalized; O-18: a header is no credential on the HeadlessGo auth routes.
func TestMaintGatePaths(t *testing.T) {
	for in, want := range map[string]string{"//secret": "/secret", "/./secret/": "/secret/", "/x/../secret": "/secret", "/": "/", "": "/"} {
		if got := maintCleanPath(in); got != want {
			t.Errorf("maintCleanPath(%q) = %q, want %q", in, got, want)
		}
	}
	st := maintSettings{URLRules: "blacklist", URLList: "/secret/"}
	s := &Server{}
	for _, p := range []string{"/secret", "//secret", "/x/../secret/", "/./secret"} {
		if !s.maintURLGated(st, p) {
			t.Errorf("%s: not gated", p)
		}
	}
	reg := httptest.NewRequest(http.MethodPost, "/wp-json/headlessgo/v1/auth/local/register", nil)
	reg.Header.Set("Authorization", "Bearer x")
	if maintRESTCredentials(reg) {
		t.Error("a Bearer header must not open the HeadlessGo registration")
	}
	reg2 := httptest.NewRequest(http.MethodPost, "/wp-json/headlessgo/v1//auth/local/register", nil)
	reg2.Header.Set("Authorization", "Bearer x")
	if maintRESTCredentials(reg2) {
		t.Error("a doubled slash must not open the HeadlessGo registration")
	}
	if !maintHeadlessLogin(httptest.NewRequest(http.MethodPost, "/wp-json/headlessgo/v1/auth/local", nil), "/wp-json/headlessgo/v1/auth/local") {
		t.Error("the HeadlessGo sign-in stays open")
	}
	other := httptest.NewRequest(http.MethodGet, "/wp-json/wp/v2/posts", nil)
	other.Header.Set("Authorization", "Bearer x")
	if !maintRESTCredentials(other) {
		t.Error("Bearer on a REST route that validates it still passes")
	}
}

// O-14b: the WAF log throttle resets by the minute without the rate limiter's hits.
func TestFwFirstLogResetsWithoutHits(t *testing.T) {
	l := &fwLimiter{}
	now := time.Unix(6000, 0)
	for i := range 1000 {
		l.firstLogAt(string(rune('a'+i%26))+itoa64(int64(i)), now)
	}
	if l.firstLogAt("new", now) {
		t.Fatal("cap not applied")
	}
	if !l.firstLogAt("new", now.Add(time.Minute)) {
		t.Fatal("the next minute must log again")
	}
}

// O-10: "." and ".." never fill a route segment.
func TestMCPSafeSegment(t *testing.T) {
	for v, want := range map[string]bool{"categories": true, "a.b": true, ".": false, "..": false, "": false, "a/b": false} {
		if got := mcpSafeSegment(v); got != want {
			t.Errorf("mcpSafeSegment(%q) = %v, want %v", v, got, want)
		}
	}
}

// D-12b: plain http is allowed to this machine only, by exact host.
func TestGocdnEndpointSecure(t *testing.T) {
	for ep, want := range map[string]bool{"https://s3.example.com": true, "http://localhost:9000": true, "http://127.0.0.1:9000": true,
		"http://[::1]:9000": true, "http://localhost.evil.example": false, "http://evil.example//localhost": false,
		"http://evil.example/?x=//127.0.0.1": false, "": false} {
		if got := gocdnEndpointSecure(ep); got != want {
			t.Errorf("%q: %v, want %v", ep, got, want)
		}
	}
}

// O-06: the request limit counts per caller and stops past it (the WebSocket counts each operation).
func TestHgRateTake(t *testing.T) {
	s := &Server{}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	a := &hgAuth{Kind: hgUserKind, UserID: 7}
	st := hgSettings{RateLimit: 2}
	for i := range 2 {
		if _, ok := s.hgRateTake(c, a, st); !ok {
			t.Fatalf("request %d refused", i)
		}
	}
	if wait, ok := s.hgRateTake(c, a, st); ok || wait < 1 {
		t.Fatalf("third request: ok=%v wait=%d", ok, wait)
	}
}

// H-13: Close waits for safeGo work, bounded by its context.
func TestWaitSafeGo(t *testing.T) {
	release := make(chan struct{})
	safeGo("test", func() { <-release })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if waitSafeGo(ctx) {
		t.Fatal("reported done while work runs")
	}
	n := safeGoRunning.Load()
	close(release)
	for deadline := time.Now().Add(2 * time.Second); safeGoRunning.Load() >= n; {
		if time.Now().After(deadline) {
			t.Fatal("the finished goroutine is still counted")
		}
		time.Sleep(time.Millisecond)
	}
}
