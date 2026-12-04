package db

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The dialect lint (plan §8.2 rule 3): PostgreSQL-only SQL lives in internal/db. Everywhere else
// code uses db.Lock/XactLock, db.Notify/Listen, db.NextID/NextvalSQL, the catalog helpers and the
// search fragments, so the SQLite adapter has one place to answer each of them.
//
// The test reads every non-test Go file of the module outside internal/db and checks its string
// literals. Constructs not moved yet are grandfathered per file in dialectAllowed with their count
// today: the count may only go down (lower it in the same change), never up, and no new file may
// use them.

var dialectRules = []struct {
	name string
	re   *regexp.Regexp
	use  string
}{
	{"advisory lock", regexp.MustCompile(`(?i)\bpg_(try_)?advisory`), "db.Lock, db.TryLock, db.XactLock"},
	// SQL keywords count in upper case only: "listen on 127.0.0.1" and "Notify me" are prose.
	{"notify", regexp.MustCompile(`(?i:\bpg_notify\b)|\b(UN)?LISTEN\s+\w|\bNOTIFY\s+\w`), "db.Notify, db.Listen"},
	{"sequence", regexp.MustCompile(`(?i)\b(nextval|setval|currval)\s*\(|\bpg_get_serial_sequence\b`), "db.NextID, db.NextvalSQL, db.ResetSerial, db.RaiseSerial"},
	{"catalog", regexp.MustCompile(`(?i)\binformation_schema\b|\bto_regclass\b|\bSHOW\s+server_version\b|\bversion\(\)|\bpg_(class|namespace|attribute|attrdef|constraint|index|indexes|tables|database_size|total_relation_size|relation_size|table_size|size_pretty|get_constraintdef|stat\w*|settings|extension|type|proc|sleep)\b`), "the catalog helpers (db.Tables, db.Columns, db.Server, …)"},
	{"full-text search", regexp.MustCompile(`(?i)tsvector|tsquery|\bts_rank|@@`), "db.MatchSQL, db.PlainQuerySQL, db.RankSQL, … (or store.FoldedTitleSQL)"},
	{"DISTINCT ON", regexp.MustCompile(`(?i)\bDISTINCT\s+ON\b`), "a window function or GROUP BY"},
	{"SKIP LOCKED", regexp.MustCompile(`(?i)\bSKIP\s+LOCKED\b`), "a dialect helper (to be written)"},
	{"array cast", regexp.MustCompile(`::\s*[a-z][a-z0-9_ ]*\[\]`), "a dialect helper (to be written)"},
}

// dialectAllowed: file (slash path from the module root) → rule → hits allowed today.
var dialectAllowed = map[string]map[string]int{
	// A development tool that drives old releases against PostgreSQL.
	"tools/upgradetest/main.go": {"catalog": 1},
	// Grandfathered until their SQLite forms exist (Aşama 3.3).
	// <dialect-allowed>
	"internal/server/acfgo_value.go":                 {"array cast": 2},
	"internal/server/backup_db.go":                   {"array cast": 1},
	"internal/server/cli_content.go":                 {"array cast": 1},
	"internal/server/cli_user_access.go":             {"array cast": 1},
	"internal/server/forum_gamify.go":                {"array cast": 2},
	"internal/server/forum_meta.go":                  {"DISTINCT ON": 1, "array cast": 2},
	"internal/server/forum_store.go":                 {"array cast": 1},
	"internal/server/gocdn_offload.go":               {"SKIP LOCKED": 1},
	"internal/server/golylang.go":                    {"array cast": 1},
	"internal/server/golylang_capture.go":            {"array cast": 5},
	"internal/server/goo_admin.go":                   {"array cast": 1},
	"internal/server/goo_admin_analytics.go":         {"array cast": 4},
	"internal/server/goo_admin_analytics_extra.go":   {"array cast": 4},
	"internal/server/goo_admin_customers.go":         {"DISTINCT ON": 1},
	"internal/server/goo_catalog.go":                 {"array cast": 1},
	"internal/server/goo_coupon.go":                  {"array cast": 1},
	"internal/server/goo_order.go":                   {"array cast": 2},
	"internal/server/headlessgo_schedule.go":         {"SKIP LOCKED": 1},
	"internal/server/headlessgo_webhooks.go":         {"SKIP LOCKED": 1},
	"internal/server/media_file_cleanup.go":          {"SKIP LOCKED": 1, "array cast": 1},
	"internal/server/media_private.go":               {"array cast": 1},
	"internal/server/privacy_sources.go":             {"array cast": 2},
	"internal/server/scheduler.go":                   {"SKIP LOCKED": 1},
	"internal/server/webbuilder_hooks.go":            {"array cast": 1},
	"internal/server/webbuilder_sitebind.go":         {"array cast": 1},
	"internal/server/webbuilder_siteimport_admin.go": {"DISTINCT ON": 1, "array cast": 1},
	"internal/server/wp2p_import.go":                 {"array cast": 2},
	"internal/store/forum_anonymize.go":              {"DISTINCT ON": 1},
	"internal/store/media.go":                        {"array cast": 1},
	"internal/store/terms.go":                        {"DISTINCT ON": 2, "array cast": 1},
	"internal/store/users_admin.go":                  {"array cast": 1},
	// </dialect-allowed>
}

func TestDialectLint(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root not found at %s", root)
	}
	got := map[string]map[string]int{}
	where := map[string][]string{}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case rel != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "testdata"),
				rel == "internal/db", rel == "maps", rel == "dist", rel == "bench":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for _, r := range dialectRules {
				if k := len(r.re.FindAllStringIndex(s, -1)); k > 0 {
					if got[rel] == nil {
						got[rel] = map[string]int{}
					}
					got[rel][r.name] += k
					key := rel + "\x00" + r.name
					where[key] = append(where[key], fmt.Sprintf("%s:%d", rel, fset.Position(lit.Pos()).Line))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	use := map[string]string{}
	for _, r := range dialectRules {
		use[r.name] = r.use
	}
	var files []string
	for f := range got {
		files = append(files, f)
	}
	for f := range dialectAllowed {
		if got[f] == nil {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	for _, f := range files {
		for _, r := range dialectRules {
			n, allow := got[f][r.name], dialectAllowed[f][r.name]
			switch {
			case n > allow:
				t.Errorf("%s: %d PostgreSQL-only %s construct(s), %d allowed; use %s (internal/db), at %s",
					f, n, r.name, allow, use[r.name], strings.Join(where[f+"\x00"+r.name], ", "))
			case n < allow:
				t.Errorf("%s: %s allowance is %d but only %d remain: lower it in dialectAllowed", f, r.name, allow, n)
			}
		}
	}
}
