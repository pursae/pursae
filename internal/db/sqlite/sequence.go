package sqlite

import (
	"database/sql/driver"
	"fmt"
	"sync"

	sqlite "modernc.org/sqlite"
)

// Sequences. PostgreSQL draws from sequence objects (db.NextvalSQL / db.NextID); SQLite has none
// outside AUTOINCREMENT keys. The translator turns nextval('s') into pursae_nextval('s', seed), seed
// an uncorrelated subquery that reads the largest value the sequence has given out so far (the
// columns it feeds, sequenceSeeds), evaluated once per statement. pursae_nextval keeps a counter per
// sequence in this process and returns max(counter, seed) + 1, one more per row. Writers run one at a
// time (BEGIN IMMEDIATE), so the seed has seen every committed value, another process's (the CLI's)
// included, and two processes never hand out the same value.
//
// Unlike a PostgreSQL sequence, a value whose rows were all deleted may be given out again. The
// sequences here number groups (translation groups), where that is harmless.

// sequenceSeeds: the SQL that reads the largest value each sequence has given out.
var sequenceSeeds = map[string]string{
	"pll_translation_groups": `SELECT max(m) FROM (SELECT max(grp) AS m FROM pll_post_langs UNION ALL SELECT max(grp) FROM pll_term_langs UNION ALL SELECT max(grp) FROM pll_media_langs)`,
}

var (
	seqMu       sync.Mutex
	seqCounters = map[string]int64{}
)

func init() {
	sqlite.MustRegisterScalarFunction("pursae_nextval", 2, func(_ *sqlite.FunctionContext, a []driver.Value) (driver.Value, error) {
		name, _ := toString(a[0])
		seed := int64(0)
		if a[1] != nil {
			n, err := toInt(a[1])
			if err != nil {
				return nil, err
			}
			seed = n
		}
		seqMu.Lock()
		defer seqMu.Unlock()
		v := max(seqCounters[name], seed) + 1
		seqCounters[name] = v
		return v, nil
	})
}

// nextvalCall is the SQLite form of nextval('name').
func nextvalCall(name string) ([]token, error) {
	seed, ok := sequenceSeeds[name]
	if !ok {
		return nil, fmt.Errorf("sqlite: no seed for sequence %q (internal/db/sqlite sequenceSeeds)", name)
	}
	sub := append([]token{punct("(")}, lex(seed)...)
	sub = append(sub, punct(")"))
	return call("pursae_nextval", []token{str(name)}, sub), nil
}
