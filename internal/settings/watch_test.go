package settings

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"wpgo/internal/db"
	"wpgo/internal/db/dbtest"
)

// testPool is a fresh, migrated test database (internal/db/dbtest: PostgreSQL or SQLite, by
// PURSAE_TEST_DIALECT); skipped without the PostgreSQL test databases.
func testPool(t *testing.T) db.DB {
	t.Helper()
	d, _ := dbtest.Fresh(t)
	return d
}

// TestWatchSeesOtherProcess: a value the CLI saves, through its own connection to the database (a
// second pool, as a separate process has; on SQLite a second handle on the file), reaches the
// serving process's Store without a restart.
func TestWatchSeesOtherProcess(t *testing.T) {
	server, url := dbtest.Fresh(t)
	cliDB := dbtest.Open(t, url)
	ctx, cancel := context.WithCancel(context.Background())
	srv, cli := New(server), New(cliDB)
	for _, s := range []*Store{srv, cli} {
		if err := s.Load(ctx); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() { defer close(done); srv.Watch(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	time.Sleep(200 * time.Millisecond) // Watch subscribes and reloads first
	if err := cli.Set(ctx, map[string]any{"blogname": "From the CLI"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for srv.String("blogname") != "From the CLI" {
		if time.Now().After(deadline) {
			t.Fatalf("the server still has %q", srv.String("blogname"))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestWatchSeesOtherInstance: a value saved through one Store reaches another Store on the same
// database through LISTEN/NOTIFY (on SQLite: the change watcher, sqlite.WatchInterval), without a restart.
func TestWatchSeesOtherInstance(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithCancel(context.Background())
	a, b := New(pool), New(pool)
	for _, s := range []*Store{a, b} {
		if err := s.Load(ctx); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() { defer close(done); b.Watch(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for b.String("blogname") != want {
			if time.Now().After(deadline) {
				t.Fatalf("instance b still has %q, want %q", b.String("blogname"), want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	// Watch reloads after LISTEN; give it a moment to subscribe before the first change.
	time.Sleep(200 * time.Millisecond)
	if err := a.Set(ctx, map[string]any{"blogname": "From A"}); err != nil {
		t.Fatal(err)
	}
	wait("From A")
	if _, err := pool.Exec(ctx, `UPDATE settings SET value = '"Raw SQL"' WHERE key = 'blogname'`); err != nil {
		t.Fatal(err)
	}
	wait("Raw SQL")
}

// TestConcurrentSetsDoNotDeadlock: two saves of the same keys in parallel both succeed, and the
// cache agrees with the database afterwards.
func TestConcurrentSetsDoNotDeadlock(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	s := New(pool)
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	vals := func(tag string) map[string]any {
		m := map[string]any{}
		for i := range 30 {
			m["k"+string(rune('a'+i%26))+string(rune('a'+i/26))] = tag
		}
		return m
	}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Set(ctx, vals(string(rune('A'+i%2)))); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT value #>> '{}' FROM settings WHERE key = 'kaa'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if got := s.String("kaa"); got != stored {
		t.Errorf("cache %q, database %q", got, stored)
	}
}

type changingJSONValue int

func (v *changingJSONValue) MarshalJSON() ([]byte, error) {
	*v = *v + 1
	return []byte(strconv.Itoa(int(*v))), nil
}

func TestSetCachesTheCommittedJSON(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	s := New(pool)
	value := changingJSONValue(0)
	if err := s.Set(ctx, map[string]any{"custom": &value}); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT value #>> '{}' FROM settings WHERE key = 'custom'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if got := s.String("custom"); stored != "1" || got != stored {
		t.Fatalf("cache = %q, database = %q, want 1 for both", got, stored)
	}
}

// TestRevisionFollowsEveryChange: Set and Load (the path Watch takes on NOTIFY) each move Revision,
// so values memoized under it are rebuilt.
func TestRevisionFollowsEveryChange(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	s := New(pool)
	r0 := s.Revision()
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	r1 := s.Revision()
	if r1 == r0 {
		t.Fatal("Load kept the revision")
	}
	if err := s.Set(ctx, map[string]any{"blogname": "Revision"}); err != nil {
		t.Fatal(err)
	}
	if s.Revision() == r1 {
		t.Fatal("Set kept the revision")
	}
}

func TestSetRespectsAutoload(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	s := New(pool)
	if err := s.Set(ctx, map[string]any{"cache_probe": "cached"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE settings SET autoload = false WHERE key = 'cache_probe'`); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, map[string]any{"cache_probe": "saved"}); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("cache_probe"); got != nil {
		t.Fatalf("non-autoloaded value remains cached: %v", got)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT value #>> '{}' FROM settings WHERE key = 'cache_probe'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "saved" {
		t.Fatalf("database = %q, want saved", stored)
	}
}

type settingsReloadGate struct {
	loaded  chan struct{}
	release chan struct{}
}

func (g settingsReloadGate) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if data.SQL == `SELECT key, value FROM settings WHERE autoload` {
		return context.WithValue(ctx, g, true)
	}
	return ctx
}
func (g settingsReloadGate) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if ctx.Value(g) == nil {
		return
	}
	select {
	case g.loaded <- struct{}{}:
		select {
		case <-g.release:
		case <-ctx.Done():
		}
	default:
	}
}
func TestLoadPreservesConcurrentCommit(t *testing.T) {
	dbtest.RequirePostgres(t) // the gate is a pgx tracer
	base := testPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	gate := settingsReloadGate{make(chan struct{}, 1), make(chan struct{})}
	poolCfg := db.PgxPool(base).Config()
	poolCfg.ConnConfig.Tracer = gate
	poolCfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := New(db.NewPostgres(pool))
	if err := s.Set(ctx, map[string]any{"audit_reload": "old"}); err != nil {
		t.Fatal(err)
	}
	if got := s.String("audit_reload"); got != "old" {
		t.Fatalf("control = %q", got)
	}
	done := make(chan error, 1)
	go func() { done <- s.Load(ctx) }()
	select {
	case <-gate.loaded:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := s.Set(ctx, map[string]any{"audit_reload": "new"}); err != nil {
		t.Fatal(err)
	}
	if got := s.String("audit_reload"); got != "new" {
		t.Fatalf("before reload resumes: %q", got)
	}
	close(gate.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := s.String("audit_reload"); got != "new" {
		t.Fatalf("cache = %q after concurrent reload, want new", got)
	}
}
