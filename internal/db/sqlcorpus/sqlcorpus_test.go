package sqlcorpus

import (
	"os"
	"path/filepath"
	"testing"
)

func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module example.test/m\n\ngo 1.22\n"
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestCollectEvaluates(t *testing.T) {
	root := writeModule(t, map[string]string{
		"sqlh/sqlh.go": `package sqlh

const Cols = "id, title"

var Seq = Next("groups")

func Next(seq string) string { return "nextval('" + seq + "')" }

func Fold(col string) string { return "lower(" + col + ")" }
`,
		"app/app.go": `package app

import (
	"fmt"
	h "example.test/m/sqlh"
)

type db struct{}

func (db) Exec(sql string, args ...any) {}

const table = "posts"

func run(d db, col string, n int) {
	d.Exec("SELECT " + h.Cols + " FROM " + table + " WHERE " + h.Fold("title") + " = $1")
	q := "UPDATE pll SET grp = " + h.Seq
	d.Exec(q)
	d.Exec(fmt.Sprintf("DELETE FROM %s WHERE id = %d", table, 7))
	d.Exec("SELECT " + col + " FROM posts")
	w := "a"
	w += "b"
	d.Exec("SELECT 1 FROM posts WHERE " + w)
	d.Exec(fmt.Sprintf("SELECT %s FROM posts", "id"))
	d.Exec("(SELECT 1)")
	d.Exec("Select is prose here")
	d.Exec(` + "`" + `INSERT INTO t (a) VALUES ($1)` + "`" + `)
}
`,
		"app/app_test.go": `package app

func init() { var d db; d.Exec("SELECT from_a_test") }
`,
	})
	qs, err := Collect(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []Query{
		{"app/app.go:15", "SELECT id, title FROM posts WHERE lower(title) = $1", false},
		{"app/app.go:17", "UPDATE pll SET grp = nextval('groups')", false},
		{"app/app.go:18", "DELETE FROM posts WHERE id = 7", false},
		{"app/app.go:19", "SELECT " + Dyn + " FROM posts", true},
		{"app/app.go:22", "SELECT 1 FROM posts WHERE " + Dyn, true},
		{"app/app.go:23", "SELECT id FROM posts", false},
		{"app/app.go:26", "INSERT INTO t (a) VALUES ($1)", false},
	}
	if len(qs) != len(want) {
		t.Fatalf("got %d statements, want %d:\n%+v", len(qs), len(want), qs)
	}
	for i := range want {
		if qs[i] != want[i] {
			t.Errorf("statement %d = %+v, want %+v", i, qs[i], want[i])
		}
	}
}

func TestIsSQL(t *testing.T) {
	for s, want := range map[string]bool{
		"SELECT 1":            true,
		"  \n\tWITH x AS (…)": true,
		"RESET lock_timeout":  true,
		"(SELECT 1)":          false, // a fragment of another statement
		"Select me":           false,
		"SELECTED":            false,
		"DELETE":              false, // an HTTP method, not a statement
	} {
		if IsSQL(s) != want {
			t.Errorf("IsSQL(%q) = %v", s, !want)
		}
	}
}
