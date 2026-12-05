package db

// Full-text search and Turkish-safe folding, as SQL fragments. Code outside internal/db builds its
// search conditions from these, never with tsvector/tsquery SQL of its own (the dialect lint, plan
// §8.2 rule 3); the SQLite adapter will answer them with FTS5 and a registered fold function (Aşama 3.5).
// Each helper returns exactly the SQL the call sites wrote before, so PostgreSQL plans do not change.

// FoldSQL is the text expression expr lower-cased by the database and then i-folded: ı and İ become i
// and a combining dot above (U+0307, left after the i of İ by some lower-casings) is dropped. The fold
// runs after lower() so it holds whatever the database collation lower-cases I to (ı under a Turkish
// one). On a posts title it is the expression of the posts_title_trgm index (migration 0105).
func FoldSQL(expr string) string { return "translate(lower(" + expr + "), 'ıİ̇', 'ii')" }

// FoldArgSQL is a text query parameter (a placeholder such as $2) folded like FoldSQL.
func FoldArgSQL(ph string) string { return "translate(lower(" + ph + "::text), 'ıİ̇', 'ii')" }

// PlainQuerySQL is the search query of the plain words arg (a folded parameter) against a 'simple'
// vector. A scalar subquery, so PostgreSQL builds it once per statement (an InitPlan), not per row.
func PlainQuerySQL(arg string) string { return "(SELECT plainto_tsquery('simple', " + arg + "))" }

// StemQuerySQL is PlainQuerySQL through the site language's stemmer, for posts.search_stem
// (migration 0101; wpgo_search_stem_config() reads search_stem_state, once per statement).
func StemQuerySQL(arg string) string {
	return "(SELECT plainto_tsquery(wpgo_search_stem_config(), " + arg + "))"
}

// WebQuerySQL is the search query of arg in web-search syntax ("quoted phrases", -excluded, or).
func WebQuerySQL(arg string) string { return "websearch_to_tsquery('simple', " + arg + ")" }

// OrQuerySQL is the search query of arg, words already joined with " | " (any of them matches).
func OrQuerySQL(arg string) string { return "to_tsquery('simple', " + arg + ")" }

// MatchSQL is the condition "the search vector column vec matches query".
func MatchSQL(vec, query string) string { return vec + " @@ " + query }

// RankSQL is the relevance of the search vector column vec for query (higher is better).
func RankSQL(vec, query string) string { return "ts_rank(" + vec + ", " + query + ")" }
