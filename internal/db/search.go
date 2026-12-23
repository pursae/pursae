package db

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Full-text search and Turkish-safe folding, as SQL fragments. Code outside internal/db builds its
// search conditions from these, never with tsvector/tsquery SQL of its own (the dialect lint, plan
// §8.2 rule 3); the SQLite adapter will answer them with FTS5 and a registered fold function (Aşama 3.5).
// Each helper returns exactly the SQL the call sites wrote before, so PostgreSQL plans do not change.

// The letters search folds. FoldLetters are the lower-case letters with an accent of the Latin languages
// (and ı, İ), FoldPlain the plain letter of each, in the same order; FoldMarks are the combining marks a
// decomposed text writes after the letter (file names and text copied on a Mac), which are dropped.
//
// FoldFirst stays as it is. translate() looks every character up from the start of its list, so a letter
// that is not in it costs the whole list: with the plain letters first, the most frequent ones in front,
// folding a text takes a third of the time.
const (
	FoldFirst   = " eairntslodmupkcyhgbfvzwjxq"
	FoldLetters = "ıİàáâãäåāăąçćĉċčďđèéêëēĕėęěĝğġģĥħìíîïĩīĭįĵķĺļľłñńņňòóôõöøōŏőŕŗřśŝşšșţťŧțùúûüũūŭůűųŵýÿŷźżž"
	FoldPlain   = "iiaaaaaaaaacccccddeeeeeeeeegggghhiiiiiiiijkllllnnnnooooooooorrrsssssttttuuuuuuuuuuwyyyzzz"
	FoldMarks   = "\u0307\u0300\u0301\u0302\u0303\u0304\u0306\u0308\u030a\u030b\u030c\u0326\u0327\u0328"
)

// FoldSQL is the text expression expr for searching: lower-cased by the database, then without accents, so
// "cicek" finds "çiçek", "Cafe" finds "café" and "IŞIK" finds "ışık". The fold runs after lower(), so it
// holds whatever the database collation lower-cases I to (ı under a Turkish one). posts.search and the
// posts_title_trgm index are made of the same expression (migration 0122).
func FoldSQL(expr string) string {
	return "translate(lower(" + expr + "), '" + FoldFirst + FoldLetters + FoldMarks + "', '" + FoldFirst + FoldPlain + "')"
}

// FoldArgSQL is a text query parameter (a placeholder such as $2) folded like FoldSQL.
func FoldArgSQL(ph string) string { return FoldSQL(ph + "::text") }

// FoldCaseSQL is FoldSQL that keeps the accents: only the case and the dotted and dotless i are folded.
// It puts titles spelled like the search term first, and it is how posts.search_stem is folded (migration
// 0105): the stemmers know the accents of their language.
func FoldCaseSQL(expr string) string { return "translate(lower(" + expr + "), 'ıİ̇', 'ii')" }

// FoldCaseArgSQL is a text query parameter folded like FoldCaseSQL.
func FoldCaseArgSQL(ph string) string { return FoldCaseSQL(ph + "::text") }

// PlainQuerySQL is the search query of the plain words arg (a folded parameter) against a 'simple'
// vector. A scalar subquery, so PostgreSQL builds it once per statement (an InitPlan), not per row.
func PlainQuerySQL(arg string) string { return "(SELECT plainto_tsquery('simple', " + arg + "))" }

// StemQuerySQL is PlainQuerySQL through the site language's stemmer, for posts.search_stem; arg is folded
// with FoldCaseArgSQL (migration 0101; wpgo_search_stem_config() reads search_stem_state, once per statement).
func StemQuerySQL(arg string) string {
	return "(SELECT plainto_tsquery(wpgo_search_stem_config(), " + arg + "))"
}

// WebQuerySQL is the search query of arg in web-search syntax ("quoted phrases", -excluded, or).
func WebQuerySQL(arg string) string { return "websearch_to_tsquery('simple', " + arg + ")" }

// OrQuerySQL is the search query of arg, words already joined with " | " (any of them matches).
func OrQuerySQL(arg string) string { return "to_tsquery('simple', " + arg + ")" }

// PrefixQuerySQL is the search query of arg, a PrefixQueryText: every word, the last one as the beginning
// of a word.
func PrefixQuerySQL(arg string) string { return "(SELECT to_tsquery('simple', " + arg + "))" }

// PrefixQueryText is the text PrefixQuerySQL reads for what someone typed: "yaz tat" finds "yaz tatili".
// It is "" (search without it) for quotes, exclusions and "or", which mean something of their own, and for
// a last word of less than three letters, which would match half the site.
func PrefixQueryText(s string) string {
	fields := strings.Fields(s)
	for _, f := range fields {
		if f[0] == '-' || strings.Contains(f, `"`) || strings.EqualFold(f, "or") {
			return ""
		}
	}
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) })
	if len(words) == 0 || utf8.RuneCountInString(words[len(words)-1]) < 3 {
		return ""
	}
	return "'" + strings.Join(words, "' & '") + "':*"
}

// MatchSQL is the condition "the search vector column vec matches query".
func MatchSQL(vec, query string) string { return vec + " @@ " + query }

// RankSQL is the relevance of the search vector column vec for query (higher is better).
func RankSQL(vec, query string) string { return "ts_rank(" + vec + ", " + query + ")" }
