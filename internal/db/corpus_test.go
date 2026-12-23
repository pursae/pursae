package db

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"wpgo/internal/db/sqlcorpus"
)

// TestSQLCorpusPreparesOnPostgres collects every SQL statement of the module's source
// (internal/db/sqlcorpus) and asks PostgreSQL to parse and analyse each one on the migrated schema
// (an unnamed prepared statement: Parse + Describe, nothing runs). A typo, a dropped column or a
// wrong cast fails here instead of at run time on the one request that reaches it. Plan §8.2 rule 2;
// the SQLite side comes with Aşama 3. Skipped without PURSAE_TEST_ADMIN_DB.
func TestSQLCorpusPreparesOnPostgres(t *testing.T) {
	url := tempDatabase(t, "wpgo_sqlcorpus")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	qs, err := sqlcorpus.Collect("../..", sqlcorpus.Options{
		// Local-only folders of a checkout (the project map, release output, the benchmark stacks).
		// internal/db/sqlite is SQLite SQL (BEGIN IMMEDIATE, savepoints): it is checked by its own tests.
		// internal/db/dbtest is the test helper (DROP/CREATE DATABASE of the test database), linked only
		// into tests.
		Skip: func(rel string) bool {
			return rel == "maps" || rel == "dist" || rel == "bench" || rel == "internal/db/sqlite" || rel == "internal/db/dbtest"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	pg := conn.Conn().PgConn()
	// Tables a feature creates itself on first use (CREATE TABLE IF NOT EXISTS in Go, not a migration):
	// run those statements first, they are idempotent by contract.
	for _, setup := range []*regexp.Regexp{createIfNotExists, addColumnIfNotExists} { // tables first, then their later columns
		for _, q := range qs {
			if !q.Dynamic && setup.MatchString(q.SQL) && !dropsOrRenames.MatchString(q.SQL) {
				if _, err := pool.Exec(ctx, q.SQL); err != nil {
					t.Errorf("%s: %v", q.Pos, err)
				}
			}
		}
	}
	var static, dynamic, failed, expected int
	var report []string
	for _, q := range qs {
		if q.Dynamic {
			dynamic++
			continue
		}
		static++
		_, err := pg.Prepare(ctx, "", q.SQL, nil)
		if err == nil {
			continue
		}
		if why := corpusExpectedFailure(q); why != "" {
			expected++
			continue
		}
		var pe *pgconn.PgError
		code := ""
		if errors.As(err, &pe) {
			code = pe.Code
		}
		failed++
		report = append(report, q.Pos+"\t"+code+"\t"+err.Error()+"\t"+strings.Join(strings.Fields(q.SQL), " "))
		t.Errorf("%s: %v\n\t%s", q.Pos, err, strings.Join(strings.Fields(q.SQL), " "))
	}
	// Dynamic statements (a table or column chosen at run time, a WHERE built in a loop) are not
	// checked here. Their number may only go down: a new one is a conscious step (raise the limit in the
	// same change, saying why), most new SQL should be static.
	if dynamic > corpusMaxDynamic {
		t.Errorf("%d dynamic statements, %d allowed: write the new SQL as one evaluable string (constants, db/store helpers) or raise corpusMaxDynamic with a reason", dynamic, corpusMaxDynamic)
	} else if dynamic < corpusMaxDynamic {
		t.Errorf("only %d dynamic statements remain: lower corpusMaxDynamic from %d", dynamic, corpusMaxDynamic)
	}
	for _, e := range corpusExpected {
		if !e.seen {
			t.Errorf("corpusExpected entry %s %q matched no failing statement: remove it", e.file, e.contains)
		}
	}
	t.Logf("%d statements: %d static (%d failed, %d expected failures), %d dynamic", len(qs), static, failed, expected, dynamic)
	if out := os.Getenv("SQLCORPUS_REPORT"); out != "" {
		_ = os.WriteFile(out, []byte(strings.Join(report, "\n")+"\n"), 0o644)
	}
}

var (
	createIfNotExists = regexp.MustCompile(`^\s*CREATE\s+(UNIQUE\s+)?(TABLE|INDEX)\s+IF\s+NOT\s+EXISTS\s`)
	// ALTER TABLE t ADD COLUMN IF NOT EXISTS …[, ADD COLUMN IF NOT EXISTS …]: nothing but additions.
	dropsOrRenames       = regexp.MustCompile(`(?i)\b(DROP|RENAME|ALTER\s+COLUMN)\b`)
	addColumnIfNotExists = regexp.MustCompile(`^\s*ALTER\s+TABLE\s+\w+\s+ADD\s+COLUMN\s+IF\s+NOT\s+EXISTS\s[^;]*$`)
)

// corpusMaxDynamic is the number of statements the collector cannot evaluate (sqlcorpus.Dyn inside).
// One of them: db convert counts the rows of every table on the target (the name comes from the catalog).
// Another: pllFormerPartners lists the partners a wp/v2 translations write would move (the table is the
// translation kind's, like every golylang group statement).
// Another: a partial users restore deletes the restored accounts' rows from each user table before it
// inserts them (backup_db.go; the tables and key columns come from the schema's
// foreign keys, bmgrSchema.userFilters).
// Three more: restoring a kind of content clears its rows from each table that holds them
// (backup_content.go; the tables are the kind's, checked against the schema by bmgrTableRef).
// Another: search-replace reads the serialized values of each text column (cli_search_replace.go; tables and
// columns come from the catalog, like its other statements).
// Another: Store.OwnLanguage narrows the posts found for an old address to the request's language
// (QueryFilter, like the other statements it is part of).
const corpusMaxDynamic = 180

// corpusExpected lists statements that fail to prepare on a fresh schema on purpose, each with its
// reason. An entry that no longer matches a failure fails the test, so the list stays exact.
var corpusExpected = []*struct {
	file, contains, why string
	seen                bool
}{
	{file: "internal/server/webbuilder_upgrade.go", contains: "FROM themes WHERE slug = $1 AND custom",
		why: "themes.custom exists only on sites that had the old builder; the error means no saved themes"},
}

func corpusExpectedFailure(q sqlcorpus.Query) string {
	file := q.Pos[:strings.LastIndexByte(q.Pos, ':')]
	for _, e := range corpusExpected {
		if e.file == file && strings.Contains(q.SQL, e.contains) {
			e.seen = true
			return e.why
		}
	}
	return ""
}
