package sqlite

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/db"
)

// The schema guard and the readiness count run on SQLite as on PostgreSQL: before Migrate every
// migration is pending and nothing is known; after it none is, and schema_meta names this binary.
func TestSchemaGuardOnSQLite(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	want, err := db.Versions()
	if err != nil {
		t.Fatal(err)
	}
	if n, err := db.Pending(ctx, d); err != nil || n != len(want) {
		t.Errorf("Pending before Migrate = %d, %v; want %d", n, err, len(want))
	}
	if st, err := db.CheckSchema(ctx, d, "9.9.9"); err != nil || st.Newer() || st.TooOld() {
		t.Errorf("CheckSchema before Migrate = %+v, %v", st, err)
	}
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Pending(ctx, d); err != nil || n != 0 {
		t.Errorf("Pending after Migrate = %d, %v", n, err)
	}
	st, err := db.GuardSchema(ctx, d, db.BinaryVersion)
	if err != nil || st.Newer() || st.MinBinary != db.MinCompatibleBinary { // MigratedBy: db.BinaryVersion is set by the server package
		t.Errorf("GuardSchema after Migrate = %+v, %v", st, err)
	}
	// a migration this binary does not know (a newer release migrated the database)
	if _, err := d.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ('9999_from_the_future')`); err != nil {
		t.Fatal(err)
	}
	if st, err := db.CheckSchema(ctx, d, db.BinaryVersion); err != nil || !st.Newer() {
		t.Errorf("CheckSchema with an unknown migration = %+v, %v", st, err)
	}
	// Migrate twice is a no-op
	if err := Migrate(ctx, d); err != nil {
		t.Error(err)
	}
}

// Migrate refuses a database whose recorded floor is above this binary (H-19.2), as PostgreSQL's does.
func TestMigrateGuardsMinBinary(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE schema_meta SET value = '999.0.0' WHERE key = 'min_binary_version'`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ('9999_from_the_future')`); err != nil {
		t.Fatal(err)
	}
	old := db.BinaryVersion
	db.BinaryVersion = "1.0.0"
	t.Cleanup(func() { db.BinaryVersion = old })
	t.Setenv(db.AllowOlderBinaryEnv, "")
	if err := Migrate(ctx, d); err == nil {
		t.Fatal("Migrate ran under a newer min_binary_version")
	}
}

// A version another process applied after migrateFS read the list is skipped under the lock (O-31).
func TestExecScriptRechecksUnderLock(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	ran, err := d.execScript(ctx, `CREATE TABLE should_not_exist (x int)`, "0001_init")
	if err != nil || ran {
		t.Fatalf("execScript of an applied version = %v, %v", ran, err)
	}
	var n int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'should_not_exist'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("script ran: %d %v", n, err)
	}
}

// The 404 old-slug lookup uses the partial index posts_old_slug, not a table scan (O-29).
func TestOldSlugLookupUsesIndex(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	q := Translate(`EXPLAIN QUERY PLAN SELECT id FROM posts WHERE type IN ('post','page') AND status = 'publish'
		AND meta ? '_wp_old_slug' AND meta @> $1::jsonb ORDER BY id LIMIT 1`)
	rows, err := d.pool.QueryContext(ctx, q, `{"_wp_old_slug":["x"]}`)
	if err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, nu int
		var detail string
		if err := rows.Scan(&id, &parent, &nu, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan, "\n"), "posts_old_slug") {
		t.Errorf("plan does not use posts_old_slug:\n%s\n%s", strings.Join(plan, "\n"), q)
	}
}

// releasedFunctions are the SQL functions of this package that Pursae 0.8.7 has. A trigger, index or view that
// calls one it lacks breaks every write to its table after a site went back to that release ("no such
// function"), although no table changed: the expand/contract rule covers them too. A newer function may join
// the list once no release a site can go back to lacks it.
var releasedFunctions = map[string]bool{"pursae_fold": true, "pursae_jhas": true, "pursae_jtext": true, "pursae_lower": true,
	"pursae_regexp_replace": true, "pursae_stem": true, "pursae_translate": true, "pursae_ts": true, "pursae_upper": true}

func TestSchemaRunsOnOlderReleases(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	rows, err := d.pool.QueryContext(ctx, `SELECT name, sql FROM sqlite_schema WHERE sql LIKE '%pursae\_%' ESCAPE '\'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var name, sql string
		if err := rows.Scan(&name, &sql); err != nil {
			t.Fatal(err)
		}
		seen++
		for _, m := range regexp.MustCompile(`\bpursae_\w+`).FindAllString(sql, -1) {
			if !releasedFunctions[m] {
				t.Errorf("%s uses %s, which Pursae 0.8.7 does not have: write it with functions of that release", name, m)
			}
		}
	}
	if err := rows.Err(); err != nil || seen == 0 {
		t.Fatalf("%d schema objects read, %v", seen, err)
	}

	// The triggers fold as the search does: the letters are db.FoldSQL's, and every letter comes out the same.
	from, to := db.FoldFirst+db.FoldLetters+db.FoldMarks, db.FoldFirst+db.FoldPlain
	for _, trigger := range []string{"posts_fts_insert", "posts_fts_update"} {
		var sql string
		if err := d.pool.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema WHERE name = ?1`, trigger).Scan(&sql); err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(sql, ", '"+from+"', '"+to+"')"); n != 3 {
			t.Errorf("%s folds %d columns with the letters of db.FoldSQL, want 3", trigger, n)
		}
	}
	for _, s := range []string{db.FoldLetters, strings.ToUpper(db.FoldLetters), "IŞIK İstanbul Çiçek", "e\u0301 i\u0307 İ", "Ⱥ ß 漢字 Ελλάδα"} {
		var got string
		if err := d.pool.QueryRowContext(ctx, `SELECT pursae_translate(pursae_lower(?1), ?2, ?3)`, s, from, to).Scan(&got); err != nil || got != FoldAccents(s) {
			t.Errorf("the triggers fold %q to %q, the search to %q (%v)", s, got, FoldAccents(s), err)
		}
	}
}
