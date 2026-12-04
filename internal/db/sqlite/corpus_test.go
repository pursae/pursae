package sqlite

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/db/sqlcorpus"
)

// TestSQLCorpusCompilesOnSQLite is the SQLite side of the SQL corpus test (plan §8.2 rule 2): every
// static statement of the source, translated, must compile (EXPLAIN) on a database migrated with the
// SQLite migrations. Statements that need a hand-written SQLite form are listed in
// sqliteCorpusExpected with their reason; the list is exact (an entry that matches nothing fails) and
// only shrinks. SQLCORPUS_SQLITE_REPORT=<file> writes every failure with its translation.
func TestSQLCorpusCompilesOnSQLite(t *testing.T) {
	qs, err := sqlcorpus.Collect("../../..", sqlcorpus.Options{Skip: func(rel string) bool {
		// internal/db is PostgreSQL's own (catalog, migrations) and this package's SQL is SQLite's;
		// tools/upgradetest drives old PostgreSQL releases.
		return rel == "maps" || rel == "dist" || rel == "bench" || rel == "internal/db" || rel == "tools/upgradetest"
	}})
	if err != nil {
		t.Fatal(err)
	}
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	// Tables features create themselves (CREATE TABLE / ADD COLUMN IF NOT EXISTS), through the adapter.
	for _, q := range qs {
		up := strings.ToUpper(strings.TrimSpace(q.SQL))
		if !q.Dynamic && strings.HasPrefix(up, "CREATE TABLE IF NOT EXISTS") {
			if _, err := d.Exec(ctx, q.SQL); err != nil {
				t.Errorf("%s: %v", q.Pos, err)
			}
		}
	}
	for _, q := range qs {
		if _, _, ok := addColumnsIfNotExists(q.SQL); ok && !q.Dynamic {
			if _, err := d.Exec(ctx, q.SQL); err != nil {
				t.Errorf("%s: %v", q.Pos, err)
			}
		}
	}
	var report []string
	static, expected := 0, 0
	for _, q := range qs {
		if q.Dynamic {
			continue
		}
		if _, _, ok := addColumnsIfNotExists(q.SQL); ok {
			continue // run by the adapter itself, above
		}
		static++
		sql := Translate(q.SQL)
		maxParam := 0
		for _, m := range paramRe.FindAllStringSubmatch(sql, -1) {
			n := 0
			for _, c := range m[1] {
				n = n*10 + int(c-'0')
			}
			maxParam = max(maxParam, n)
		}
		_, err := d.pool.ExecContext(ctx, "EXPLAIN "+sql, make([]any, maxParam)...)
		if err == nil {
			continue
		}
		if sqliteExpectedFailure(q) != "" {
			expected++
			continue
		}
		flat := strings.Join(strings.Fields(q.SQL), " ")
		report = append(report, q.Pos+"\t"+err.Error()+"\n\t"+flat+"\n\t=> "+strings.Join(strings.Fields(sql), " "))
		t.Errorf("%s: %v\n\t%s\n\t=> %s", q.Pos, err, flat, strings.Join(strings.Fields(sql), " "))
	}
	for _, e := range sqliteCorpusExpected {
		if !e.seen {
			t.Errorf("sqliteCorpusExpected entry %s %q matched no failing statement: remove it", e.file, e.contains)
		}
	}
	t.Logf("%d static statements, %d expected failures", static, expected)
	if out := os.Getenv("SQLCORPUS_SQLITE_REPORT"); out != "" {
		_ = os.WriteFile(out, []byte(strings.Join(report, "\n")+"\n"), 0o644)
	}
}

var paramRe = regexp.MustCompile(`\?(\d+)`)

// sqliteCorpusExpected: statements that do not compile on SQLite yet, each with why and where it is
// handled (plan §3 Aşama 3.3 unless noted).
var sqliteCorpusExpected = []*struct {
	file, contains, why string
	seen                bool
}{
	{file: "internal/server/webbuilder_upgrade.go", contains: "AND custom)", why: "themes.custom exists only on sites that had the old builder (fails on PostgreSQL too, on purpose)"},
	{file: "internal/store/search_stem.go", contains: "wpgo_search_stem_config()::text", why: "PostgreSQL's search_stem rebuild; on SQLite store.SyncSearchStem hands over to sqlite.DB.SyncSearchStem (db.SearchStemSyncer)"},
	{file: "internal/store/search_stem.go", contains: "search_stem IS NULL", why: "PostgreSQL's search_stem rebuild (see above)"},
	{file: "internal/store/search_stem.go", contains: "wpgo_search_stem_vector", why: "PostgreSQL's search_stem rebuild (see above)"},
	{file: "internal/server/cli_ops.go", contains: "set_config", why: "a PostgreSQL session setting for a read-only CLI query; needs a SQLite path"},
}

func sqliteExpectedFailure(q sqlcorpus.Query) string {
	file := q.Pos[:strings.LastIndexByte(q.Pos, ':')]
	for _, e := range sqliteCorpusExpected {
		if e.file == file && strings.Contains(q.SQL, e.contains) {
			e.seen = true
			return e.why
		}
	}
	return ""
}
