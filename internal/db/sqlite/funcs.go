package sqlite

import (
	"crypto/rand"
	"database/sql/driver"
	"fmt"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"

	"wpgo/internal/db"
)

// SQL functions PostgreSQL has and SQLite does not, written in Go and registered for every
// connection of the driver. The translator (Aşama 3.2) maps PostgreSQL calls onto these names.
func init() {
	sqlite.MustRegisterScalarFunction("now", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		return FormatTime(time.Now()), nil
	})
	for name, fold := range map[string]func(string) string{"pursae_fold": Fold, "pursae_fold_accents": FoldAccents} {
		sqlite.MustRegisterDeterministicScalarFunction(name, 1, func(_ *sqlite.FunctionContext, a []driver.Value) (driver.Value, error) {
			switch v := a[0].(type) {
			case nil:
				return nil, nil
			case string:
				return fold(v), nil
			case []byte:
				return fold(string(v)), nil
			default:
				return fold(fmt.Sprint(v)), nil
			}
		})
	}
	sqlite.MustRegisterScalarFunction("gen_random_uuid", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		return newUUID(), nil
	})
}

// foldReplacer drops what lower-casing leaves of the dotted capital I and folds the dotless i,
// like PostgreSQL's translate(lower(x), 'ıİ̇', 'ii') (db.FoldCaseSQL).
var foldReplacer = strings.NewReplacer("ı", "i", "İ", "i", "̇", "")

// Fold is db.FoldCaseSQL in Go: lower case (Unicode, not SQLite's ASCII-only lower()), then ı and İ
// become i and a combining dot above is dropped.
func Fold(s string) string { return foldReplacer.Replace(strings.ToLower(s)) }

// accentReplacer and FoldAccents are db.FoldSQL in Go: Fold without the accents.
var accentReplacer = func() *strings.Replacer {
	var pairs []string
	plain := []rune(db.FoldPlain)
	for i, r := range []rune(db.FoldLetters) {
		pairs = append(pairs, string(r), string(plain[i]))
	}
	for _, r := range db.FoldMarks {
		pairs = append(pairs, string(r), "")
	}
	return strings.NewReplacer(pairs...)
}()

func FoldAccents(s string) string { return accentReplacer.Replace(strings.ToLower(s)) }

// newUUID is a random (version 4) UUID in its text form, as gen_random_uuid() returns.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
