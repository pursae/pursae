package db

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"
)

// PrettySize must print what pg_size_pretty prints (the admin pages showed its output before).
// Skipped without PURSAE_TEST_ADMIN_DB.
func TestPrettySizeMatchesPostgres(t *testing.T) {
	url := tempDatabase(t, "wpgo_cattest")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var sizes []int64
	for _, base := range []int64{0, 1, 512, 1023, 1024, 10239, 10240, 10241, 20479, 20480, 20481, 1 << 20, 10 << 20, 20<<20 - 1, 20 << 20, 1 << 30, 1 << 40, 1 << 50, 20 << 50, math.MaxInt64} {
		for _, d := range []int64{-513, -512, -1, 0, 1, 511, 512, 513} {
			if v := base + d; v >= 0 && !(d > 0 && base > math.MaxInt64-d) {
				sizes = append(sizes, v, -v)
			}
		}
	}
	sizes = append(sizes, math.MinInt64+1)
	for _, n := range sizes {
		var want string
		if err := pool.QueryRow(ctx, `SELECT pg_size_pretty($1::bigint)`, n).Scan(&want); err != nil {
			t.Fatal(err)
		}
		if got := PrettySize(n); got != want {
			t.Errorf("PrettySize(%d) = %q, pg_size_pretty says %q", n, got, want)
		}
	}
}

// The catalog helpers on a migrated database. Skipped without PURSAE_TEST_ADMIN_DB.
func TestCatalogOnMigratedSchema(t *testing.T) {
	url := tempDatabase(t, "wpgo_cattest")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	d := NewPostgres(pool)

	tables, err := Tables(ctx, d)
	if err != nil || !slices.Contains(tables, "posts") || !slices.Contains(tables, "goo_orders") || !slices.IsSorted(tables) {
		t.Fatalf("Tables = %v, %v", tables, err)
	}
	cols, err := Columns(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	find := func(table, name string) *Column {
		for i := range cols {
			if cols[i].Table == table && cols[i].Name == name {
				return &cols[i]
			}
		}
		return nil
	}
	if c := find("posts", "id"); c == nil || !c.Serial || c.Generated {
		t.Errorf("posts.id = %+v, want a serial, not generated", c)
	}
	if c := find("posts", "search"); c == nil || !c.Generated {
		t.Errorf("posts.search = %+v, want generated", c)
	}
	if c := find("posts", "title"); c == nil || c.Serial || c.Generated {
		t.Errorf("posts.title = %+v, want a plain column", c)
	}
	fks, err := ForeignKeys(ctx, d)
	if err != nil || len(fks) == 0 {
		t.Fatalf("ForeignKeys = %v, %v", fks, err)
	}
	for _, fk := range fks {
		if fk.Name == "" || fk.Child == "" || fk.Parent == "" || !slices.Contains([]byte("arcnd"), fk.OnDelete) {
			t.Errorf("bad foreign key %+v", fk)
			continue
		}
		def, err := ConstraintDef(ctx, d, fk.Child, fk.Name)
		if err != nil || def == "" {
			t.Errorf("ConstraintDef(%s, %s) = %q, %v", fk.Child, fk.Name, def, err)
		}
	}
	text, err := TextColumns(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	var sawTitle bool
	for _, c := range text {
		if c.Table == "posts" && (c.Name == "id" || c.Name == "search") {
			t.Errorf("TextColumns lists %s.%s", c.Table, c.Name)
		}
		sawTitle = sawTitle || (c.Table == "posts" && c.Name == "title")
	}
	if !sawTitle {
		t.Error("TextColumns misses posts.title")
	}
	if ok, err := RelationExists(ctx, d, "public.posts"); err != nil || !ok {
		t.Errorf("RelationExists(public.posts) = %v, %v", ok, err)
	}
	if ok, err := RelationExists(ctx, d, "public.no_such_table"); err != nil || ok {
		t.Errorf("RelationExists(no_such_table) = %v, %v", ok, err)
	}

	// Sequences: ResetSerial puts the next id past the rows, RaiseSerial only ever moves forward.
	if _, err := pool.Exec(ctx, `INSERT INTO goo_orders (id) VALUES (500)`); err != nil {
		t.Skipf("cannot insert a bare goo_orders row on this schema: %v", err)
	}
	if err := ResetSerial(ctx, d, "goo_orders", "id"); err != nil {
		t.Fatal(err)
	}
	next := func() int64 {
		var n int64
		if err := pool.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('goo_orders', 'id'))`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := next(); n != 501 {
		t.Errorf("after ResetSerial the next id is %d, want 501", n)
	}
	if err := RaiseSerial(ctx, d, "goo_orders", "id", 9000); err != nil {
		t.Fatal(err)
	}
	if n := next(); n != 9001 {
		t.Errorf("after RaiseSerial(9000) the next id is %d, want 9001", n)
	}
	if err := RaiseSerial(ctx, d, "goo_orders", "id", 10); err != nil {
		t.Fatal(err)
	}
	if n := next(); n != 9002 {
		t.Errorf("RaiseSerial(10) moved the sequence back: next id %d", n)
	}

	info, err := Server(ctx, d)
	if err != nil || info.Product != "PostgreSQL" || info.Version == "" || info.VersionFull == "" || info.Database == "" || info.Bytes <= 0 {
		t.Errorf("Server = %+v, %v", info, err)
	}
	if v, err := ServerVersion(ctx, d); err != nil || v != info.Version {
		t.Errorf("ServerVersion = %q, %v; Server says %q", v, err, info.Version)
	}
	stats, err := TableStats(ctx, d, "public", "goo_")
	if err != nil || len(stats) == 0 {
		t.Fatalf("TableStats = %v, %v", stats, err)
	}
	for _, s := range stats {
		if s.Name[:4] != "goo_" || s.Bytes <= 0 || s.Rows < 0 {
			t.Errorf("bad TableStat %+v", s)
		}
	}
	if cur, err := TableStats(ctx, d, "", "goo_"); err != nil || len(cur) != len(stats) {
		t.Errorf("TableStats in the current schema = %d tables, %v; public has %d", len(cur), err, len(stats))
	}
	if n, err := TablesSize(ctx, d, []string{"posts", "goo_orders"}); err != nil || n <= 0 {
		t.Errorf("TablesSize = %d, %v", n, err)
	}
	if ok, err := SchemaExists(ctx, d, "public"); err != nil || !ok {
		t.Errorf("SchemaExists(public) = %v, %v", ok, err)
	}
	if names, err := SchemasWithPrefix(ctx, d, "publ"); err != nil || !slices.Contains(names, "public") {
		t.Errorf("SchemasWithPrefix(publ) = %v, %v", names, err)
	}
}
