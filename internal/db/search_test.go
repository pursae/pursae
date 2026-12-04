package db

import "testing"

// The fragments must stay byte for byte what the call sites wrote before (plans, indexes on the
// folded title): a change here is a change of every search query.
func TestSearchSQLFragments(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{FoldSQL("title"), "translate(lower(title), 'ıİ̇', 'ii')"},
		{FoldArgSQL("$2"), "translate(lower($2::text), 'ıİ̇', 'ii')"},
		{PlainQuerySQL("$1"), "(SELECT plainto_tsquery('simple', $1))"},
		{StemQuerySQL("$1"), "(SELECT plainto_tsquery(wpgo_search_stem_config(), $1))"},
		{WebQuerySQL("$1"), "websearch_to_tsquery('simple', $1)"},
		{OrQuerySQL("$1"), "to_tsquery('simple', $1)"},
		{MatchSQL("p.search", "q"), "p.search @@ q"},
		{RankSQL("search", "q"), "ts_rank(search, q)"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
