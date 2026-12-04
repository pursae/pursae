package store

import (
	"context"
	"strings"
	"testing"

	"wpgo/internal/db"
)

// queryPlan is the database's plan for sql: EXPLAIN on PostgreSQL (in tx, after SET LOCAL
// enable_seqscan = off so an index choice is visible), EXPLAIN QUERY PLAN on SQLite (its detail
// column: "SEARCH posts USING INDEX posts_list_date (…)", "USE TEMP B-TREE FOR ORDER BY", …).
func queryPlan(t *testing.T, q db.Querier, sql string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	var plan strings.Builder
	if db.IsSQLite(q) {
		rows, err := q.Query(ctx, `EXPLAIN QUERY PLAN `+sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id, parent, unused int64
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(detail + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return plan.String()
	}
	tx, err := q.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, `EXPLAIN `+sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

// indexExists reports whether the index name exists, on either dialect (db.RelationExists).
func indexExists(t *testing.T, q db.Reader, name string) bool {
	t.Helper()
	ok, err := db.RelationExists(context.Background(), q, name)
	if err != nil {
		t.Fatalf("index %s: %v", name, err)
	}
	return ok
}
