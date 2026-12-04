// Package dbopen opens the site database DATABASE_URL names, on either dialect: PostgreSQL
// (postgres://, postgresql://, or a libpq key=value string) or SQLite (sqlite:///absolute/site.db,
// sqlite://./relative/site.db). It is the one place that knows both drivers: internal/db cannot
// import the SQLite adapter (the adapter imports it), so the owners of the database (cmd/wpgo, the
// CLI, the test helpers) open, migrate and close through here and hand db.DB to everything else.
package dbopen

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"wpgo/internal/db"
	"wpgo/internal/db/sqlite"
)

// Dialect is the database kind a URL names.
type Dialect int

const (
	Postgres Dialect = iota
	SQLite
)

func (d Dialect) String() string {
	if d == SQLite {
		return "sqlite"
	}
	return "postgres"
}

// IsSQLite reports whether rawURL names a SQLite database (the sqlite: scheme, any case).
func IsSQLite(rawURL string) bool {
	return len(rawURL) >= 7 && strings.EqualFold(rawURL[:7], "sqlite:")
}

// DialectOf is the dialect rawURL names. Everything that is not sqlite: is PostgreSQL, as before.
func DialectOf(rawURL string) Dialect {
	if IsSQLite(rawURL) {
		return SQLite
	}
	return Postgres
}

// SQLitePath is the database file of a sqlite: URL:
//
//	sqlite:///var/lib/pursae/site.db   → /var/lib/pursae/site.db (absolute)
//	sqlite://./data/site.db            → data/site.db (relative to the working directory)
//	sqlite://data/site.db              → data/site.db
//	sqlite:data/site.db                → data/site.db
//	sqlite:///C:/pursae/site.db        → C:/pursae/site.db (Windows drive letter)
//
// Percent escapes are decoded (%20 → space). A query string or fragment is refused: the pragmas are
// Pursae's own (sqlite.DSN), not the operator's.
func SQLitePath(rawURL string) (string, error) {
	if !IsSQLite(rawURL) {
		return "", fmt.Errorf("dbopen: %q is not a sqlite: URL", redact(rawURL))
	}
	rest := rawURL[len("sqlite:"):]
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		return "", errors.New("dbopen: a sqlite: DATABASE_URL takes no query string or fragment (sqlite:///path/to/site.db)")
	}
	rest = strings.TrimPrefix(rest, "//") // sqlite://<path>: the authority form; sqlite:<path> also works
	p, err := url.PathUnescape(rest)
	if err != nil {
		return "", fmt.Errorf("dbopen: sqlite path: %w", err)
	}
	// sqlite:///C:/x → "/C:/x": drop the slash in front of a drive letter.
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' && isLetter(p[1]) {
		p = p[1:]
	}
	if p == "" || p == "." || p == "/" || strings.HasSuffix(p, "/") {
		return "", errors.New("dbopen: a sqlite: DATABASE_URL needs a database file (sqlite:///path/to/site.db or sqlite://./site.db)")
	}
	if p == ":memory:" || strings.HasPrefix(p, "file:") {
		return "", errors.New("dbopen: a sqlite: DATABASE_URL names a database file on disk (sqlite:///path/to/site.db)")
	}
	return filepath.Clean(p), nil
}

func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// redact drops the password of a PostgreSQL URL for error messages.
func redact(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.User == nil {
		return rawURL
	}
	if _, ok := u.User.Password(); ok {
		u.User = url.UserPassword(u.User.Username(), "xxxxx")
	}
	return u.String()
}

// Open connects to the database rawURL names and waits until it answers. PostgreSQL goes through
// db.Connect (pool defaults, the 30-second wait for a starting server); SQLite opens (creating) the
// file with sqlite.Open. Nothing is migrated. The caller closes it with Close.
func Open(ctx context.Context, rawURL string) (db.DB, error) {
	if !IsSQLite(rawURL) {
		pool, err := db.Connect(ctx, rawURL)
		if err != nil {
			return nil, err
		}
		return db.NewPostgres(pool), nil
	}
	path, err := SQLitePath(rawURL)
	if err != nil {
		return nil, err
	}
	d, err := sqlite.Open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("sqlite %s: %w", path, err)
	}
	return d, nil
}

// Migrate applies the migrations of d's dialect: db.Migrate on PostgreSQL (advisory lock, schema
// guard, schema_meta), sqlite.Migrate on SQLite. It returns the versions it applied, in order.
func Migrate(ctx context.Context, d db.DB) ([]string, error) {
	switch v := d.(type) {
	case *sqlite.DB:
		before, err := v.AppliedMigrations(ctx)
		if err != nil {
			return nil, err
		}
		err = sqlite.Migrate(ctx, v)
		after, aerr := v.AppliedMigrations(ctx)
		if aerr != nil && err == nil {
			err = aerr
		}
		var applied []string
		for _, ver := range after {
			if !slices.Contains(before, ver) {
				applied = append(applied, ver)
			}
		}
		return applied, err
	default:
		if pool := db.PgxPool(d); pool != nil {
			return db.Migrate(ctx, pool)
		}
		return nil, fmt.Errorf("dbopen: cannot migrate a %T", d)
	}
}

// Close closes what Open opened: the pgx pool (waiting for acquired connections, as pgxpool.Close
// does) or the SQLite file. A nil d is a no-op.
func Close(d db.DB) {
	switch v := d.(type) {
	case nil:
	case *sqlite.DB:
		_ = v.Close()
	default:
		if pool := db.PgxPool(d); pool != nil {
			pool.Close()
		}
	}
}

// Of reports the dialect of an open database.
func Of(d db.DB) Dialect {
	if _, ok := d.(*sqlite.DB); ok {
		return SQLite
	}
	return Postgres
}
