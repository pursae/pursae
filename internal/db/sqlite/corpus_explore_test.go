package sqlite

import (
	"context"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"wpgo/internal/db/sqlcorpus"
)

// TestCorpusExplore translates every statement of the source and asks SQLite to compile it
// (EXPLAIN) on an empty database, then reports the errors by kind. Exploration for Aşama 3.2:
// set SQLCORPUS_SQLITE_REPORT=<file>. The real corpus test needs the SQLite schema (Aşama 3.4).
func TestCorpusExplore(t *testing.T) {
	out := os.Getenv("SQLCORPUS_SQLITE_REPORT")
	if out == "" {
		t.Skip("SQLCORPUS_SQLITE_REPORT not set")
	}
	qs, err := sqlcorpus.Collect("../../..", sqlcorpus.Options{Skip: func(rel string) bool {
		return rel == "maps" || rel == "dist" || rel == "bench" || rel == "internal/db"
	}})
	if err != nil {
		t.Fatal(err)
	}
	d := openTest(t)
	ctx := context.Background()
	kinds := map[string]int{}
	var lines []string
	norm := regexp.MustCompile(`"[^"]*"|'[^']*'|\b\w+\.\w+\b|: \w+$`)
	static := 0
	for _, q := range qs {
		if q.Dynamic {
			continue
		}
		static++
		sql := Translate(q.SQL)
		if _, err := d.pool.ExecContext(ctx, "EXPLAIN "+sql); err != nil {
			msg := err.Error()
			k := "other"
			switch {
			case strings.Contains(msg, "no such table"):
				k = "no such table"
			case strings.Contains(msg, "no such column"):
				k = "no such column"
			case strings.Contains(msg, "syntax error"):
				k = "syntax"
			case strings.Contains(msg, "no such function"):
				k = "function: " + norm.ReplaceAllString(msg[strings.Index(msg, "no such function"):], "")
			}
			kinds[k]++
			if k != "no such table" {
				lines = append(lines, q.Pos+"\t"+k+"\t"+msg+"\n\t"+strings.Join(strings.Fields(q.SQL), " ")+"\n\t=> "+strings.Join(strings.Fields(sql), " "))
			}
		}
	}
	var ks []string
	for k, n := range kinds {
		ks = append(ks, k)
		_ = n
	}
	sort.Slice(ks, func(i, j int) bool { return kinds[ks[i]] > kinds[ks[j]] })
	var sum strings.Builder
	for _, k := range ks {
		sum.WriteString(k + ": " + itoa(kinds[k]) + "\n")
	}
	t.Logf("%d static statements\n%s", static, sum.String())
	_ = os.WriteFile(out, []byte(sum.String()+"\n"+strings.Join(lines, "\n")+"\n"), 0o644)
}

func itoa(n int) string { return formatInt(n) }

func formatInt(n int) string {
	s := ""
	if n == 0 {
		return "0"
	}
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
