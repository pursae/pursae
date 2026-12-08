package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"wpgo/internal/config"
	"wpgo/internal/db"
	"wpgo/internal/metrics"
	"wpgo/internal/server"
)

// setupMetrics prepares the optional metrics endpoint and slow query log (docs/developer/operations/metrics.md).
// Call it before db.Connect: the slow query tracer must be on the pool's connections. It returns nil
// when metrics are off, which is the default; PURSAE_METRICS=1 without PURSAE_METRICS_ADDR or
// PURSAE_METRICS_TOKEN stays off too, so the counters are never readable by anyone on the public site.
func setupMetrics(cfg config.Config) *metrics.Metrics {
	var mx *metrics.Metrics
	if cfg.MetricsOn {
		if cfg.MetricsAddr == "" && cfg.MetricsToken == "" {
			log.Printf("warning: PURSAE_METRICS=1 is ignored: set PURSAE_METRICS_ADDR (own listener, e.g. 127.0.0.1:9100) or PURSAE_METRICS_TOKEN (bearer token for /metrics on the site)")
		} else {
			mx = metrics.New(server.Version)
		}
	}
	if cfg.SlowQuery > 0 {
		t := &metrics.SlowQueryTracer{Threshold: cfg.SlowQuery}
		if mx != nil {
			t.OnSlow = mx.SlowQuery
		}
		db.QueryTracer = t
	}
	return mx
}

// serveMetrics starts the separate metrics listener when PURSAE_METRICS_ADDR is set; the bearer
// token, when also set, is required there too. It stops with ctx.
func serveMetrics(ctx context.Context, wg *sync.WaitGroup, cfg config.Config, mx *metrics.Metrics, d db.DB) {
	warnSQLiteObservability(cfg, mx, d)
	if mx == nil {
		return
	}
	if pool := db.PgxPool(d); pool != nil { // pool gauges are pgx's; a SQLite site has none
		mx.SetPool(pool.Stat)
	}
	if cfg.MetricsAddr == "" {
		return
	}
	// Without a token the counters (routes, query timings, pool state) must not be reachable from
	// the network: the listener is only started on a loopback address.
	if cfg.MetricsToken == "" && !metricsAddrLoopback(cfg.MetricsAddr) {
		log.Printf("error: the metrics listener was not started: PURSAE_METRICS_ADDR=%s is not a loopback address and PURSAE_METRICS_TOKEN is empty; listen on 127.0.0.1 or set a token", cfg.MetricsAddr)
		return
	}
	h := mx.Handler()
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if cfg.MetricsToken != "" && !server.MetricsTokenOK(r, cfg.MetricsToken) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: cfg.MetricsAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	goWatched(wg, "metrics shutdown", func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	})
	goWatched(wg, "metrics listener", func() {
		log.Printf("metrics on %s/metrics", cfg.MetricsAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("metrics listener: %v", err)
		}
	})
}

// metricsAddrLoopback reports whether a listen address binds only loopback ("127.0.0.1:9100",
// "[::1]:9100", "localhost:9100"). ":9100" and other host names listen beyond this machine.
func metricsAddrLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// warnSQLiteObservability says at startup what a SQLite site does not have: the slow query log
// (the tracer is pgx's) and the pursae_db_pool_* gauges (pgx's pool). Without the warning
// PURSAE_SLOW_QUERY and the gauges stay silent and look like a quiet database.
func warnSQLiteObservability(cfg config.Config, mx *metrics.Metrics, d db.DB) {
	if db.PgxPool(d) != nil {
		return
	}
	if cfg.SlowQuery > 0 {
		log.Printf("warning: PURSAE_SLOW_QUERY has no effect on a SQLite database: slow queries are neither logged nor counted")
	}
	if mx != nil {
		log.Printf("warning: the pursae_db_pool_* metrics are not reported on a SQLite database")
	}
}
