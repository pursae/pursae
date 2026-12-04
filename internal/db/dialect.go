package db

import "context"

// Dialecter is implemented by a DB that is not PostgreSQL; Dialect names it ("sqlite").
type Dialecter interface {
	Dialect() string
}

// DialectOf is "postgres" or the name a Dialecter gives.
func DialectOf(d any) string {
	if x, ok := d.(Dialecter); ok {
		return x.Dialect()
	}
	return "postgres"
}

// SearchStemSyncer is implemented by a DB that keeps the stemmed search itself (SQLite: the stem
// column of its full-text index); store.SyncSearchStem hands it the configuration.
type SearchStemSyncer interface {
	SyncSearchStem(ctx context.Context, cfg string) (bool, error)
}
