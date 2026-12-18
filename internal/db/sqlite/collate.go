package sqlite

import (
	"sync"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	sqlite "modernc.org/sqlite"
)

// TextCollation is the collation the translator gives ORDER BY items that sort by a name (textOrderItem).
// SQLite compares text byte by byte: "Zeytin" came before "armut", and Ç, Ş, Ü, Ö and İ after z. PostgreSQL
// sorts by the database's locale (en_US.utf8 on the official image). The Unicode root collation is the
// same order: case and accents count only between otherwise equal words, letters with marks sit next to
// their base letter.
const TextCollation = "pursae_text"

// textCollators: a collate.Collator keeps state between calls, so each comparison takes its own.
var textCollators = sync.Pool{New: func() any { return collate.New(language.Und) }}

// CompareText orders two strings as TextCollation does.
func CompareText(a, b string) int {
	if a == b {
		return 0
	}
	c := textCollators.Get().(*collate.Collator)
	r := c.CompareString(a, b)
	textCollators.Put(c)
	if r == 0 { // equal for the collation (canonically equivalent): the bytes decide, so the order is total
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		}
	}
	return r
}

func init() {
	sqlite.MustRegisterCollationUtf8(TextCollation, CompareText)
}
