package db

import (
	"io/fs"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// The fragments must stay byte for byte what the indexes on the folded title and the search column are
// made of (migration 0122): a change here is a change of every search query.
func TestSearchSQLFragments(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{FoldSQL("title"), "translate(lower(title), '" + FoldFirst + FoldLetters + FoldMarks + "', '" + FoldFirst + FoldPlain + "')"},
		{FoldArgSQL("$2"), "translate(lower($2::text), '" + FoldFirst + FoldLetters + FoldMarks + "', '" + FoldFirst + FoldPlain + "')"},
		{FoldCaseSQL("title"), "translate(lower(title), 'ıİ̇', 'ii')"},
		{FoldCaseArgSQL("$2"), "translate(lower($2::text), 'ıİ̇', 'ii')"},
		{PrefixQuerySQL("$1"), "(SELECT to_tsquery('simple', $1))"},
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

// Every folded letter has its plain letter, and the migration made the index of the same letters.
func TestSearchFoldLetters(t *testing.T) {
	letters, plain := []rune(FoldLetters), []rune(FoldPlain)
	if len(letters) != len(plain) {
		t.Fatalf("%d letters, %d plain letters", len(letters), len(plain))
	}
	stroke := map[rune]rune{'ı': 'i', 'đ': 'd', 'ħ': 'h', 'ł': 'l', 'ø': 'o', 'ŧ': 't'} // no decomposition
	for i, r := range letters {
		want := []rune(strings.ToLower(norm.NFD.String(string(r))))[0]
		if s, ok := stroke[r]; ok {
			want = s
		}
		if plain[i] != want {
			t.Errorf("%c folds to %c, want %c", r, plain[i], want)
		}
	}
	for i, r := range FoldFirst {
		if (r != ' ' && (r < 'a' || r > 'z')) || strings.IndexRune(FoldFirst, r) != i {
			t.Errorf("%q in FoldFirst is no plain letter, or is there twice", r)
		}
	}
	for _, r := range FoldMarks {
		if !unicode.IsMark(r) {
			t.Errorf("%U is no combining mark", r)
		}
	}
	b, err := fs.ReadFile(migrationFS, "migrations/0122_search_accents.sql")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "'"+FoldFirst+FoldLetters+FoldMarks+"', '"+FoldFirst+FoldPlain+"'"); n != 4 {
		t.Errorf("migration 0122 holds the letters %d times, want 4: an index on other letters is never used", n)
	}
}

func TestPrefixQueryText(t *testing.T) {
	for in, want := range map[string]string{
		"arkadaş": "'arkadaş':*", " yaz  tat ": "'yaz' & 'tat':*", "foo-bar'); x99": "'foo' & 'bar' & 'x99':*",
		"at": "", "yaz a": "", `"yaz tatili"`: "", "yaz -tatil": "", "yaz or kış": "", "": "", "!!": "",
	} {
		if got := PrefixQueryText(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
