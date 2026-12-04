package db

import (
	"context"
	"fmt"
	"regexp"
)

// Sequences. Code outside internal/db draws from a sequence through these helpers, never with
// nextval SQL of its own (the dialect lint, plan §8.2 rule 3); the SQLite schema will keep the
// counters in a table (Aşama 3.4).

var seqName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// NextvalSQL is the SQL expression that draws the next value of sequence seq, for statements that
// draw one per row (INSERT … SELECT …, UPDATE … SET grp = …). seq is a constant of the schema, never
// input: anything but a lower-case identifier panics.
func NextvalSQL(seq string) string {
	if !seqName.MatchString(seq) {
		panic(fmt.Sprintf("db: bad sequence name %q", seq))
	}
	return "nextval('" + seq + "')"
}

// NextID draws the next value of sequence seq.
func NextID(ctx context.Context, q Querier, seq string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT `+NextvalSQL(seq)).Scan(&id)
	return id, err
}
