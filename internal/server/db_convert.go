package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/db"
	"wpgo/internal/db/dbopen"
)

// `pursae db convert` (plan #285, Aşama 3.8): copy a site's database to another database, PostgreSQL
// or SQLite, through the Backup Manager's row format (db.RowJSONSQL / db.InsertJSONRows). Only the
// database moves; media, plugins and themes stay where they are. The source is only read, inside
// one read-only snapshot; the target is migrated, filled in one transaction and checked table by
// table.

// convertSkip are the tables a conversion leaves to the target: the migration bookkeeping it ran
// itself and the cache.
var convertSkip = map[string]bool{"schema_migrations": true, "schema_meta": true, "transients": true}

// convertRuntimeTables create the tables a feature makes for itself (not a migration), so a target
// that never ran the site has them before rows are copied.
var convertRuntimeTables = map[string]func(context.Context, db.Querier) error{
	"maintenance_subscribers": maintEnsureTableOn,
}

// convertCount is one table's row count in the source snapshot and in the target afterwards.
type convertCount struct {
	Table          string
	Source, Target int64
}

// convertOpts steer dbConvert.
type convertOpts struct {
	Force bool                 // replace a target that already holds a site
	Log   func(string, ...any) // progress lines
}

// convertTarget is an opened target database.
type convertTarget struct {
	db    db.DB
	close func()
}

// sqliteURLPath is the file of a sqlite: URL (dbopen.SQLitePath); lite is false for any other URL.
func sqliteURLPath(raw string) (path string, lite bool, err error) {
	if !dbopen.IsSQLite(raw) {
		return "", false, nil
	}
	p, err := dbopen.SQLitePath(raw)
	return p, true, err
}

var libpqPassword = regexp.MustCompile(`(?i)(password\s*=\s*)('(?:[^'\\]|\\.)*'|\S+)`)

// redactDBURL hides the password of a database URL (or libpq key=value string) for messages.
func redactDBURL(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.User != nil {
		return u.Redacted()
	}
	return libpqPassword.ReplaceAllString(raw, "${1}xxxxx")
}

// sameDatabase reports whether two DATABASE_URLs name the same database.
func sameDatabase(a, b string) bool {
	pa, liteA, _ := sqliteURLPath(a)
	pb, liteB, _ := sqliteURLPath(b)
	if liteA || liteB {
		if !(liteA && liteB) {
			return false
		}
		ra, errA := filepath.Abs(pa)
		rb, errB := filepath.Abs(pb)
		if errA != nil || errB != nil {
			return pa == pb
		}
		if ea, err := filepath.EvalSymlinks(ra); err == nil {
			ra = ea
		}
		if eb, err := filepath.EvalSymlinks(rb); err == nil {
			rb = eb
		}
		return ra == rb
	}
	ca, errA := pgx.ParseConfig(a)
	cb, errB := pgx.ParseConfig(b)
	if errA != nil || errB != nil {
		return a == b
	}
	return strings.EqualFold(ca.Host, cb.Host) && ca.Port == cb.Port && ca.Database == cb.Database
}

// within reports whether path p lies inside dir.
func within(p, dir string) bool {
	if dir == "" {
		return false
	}
	ad, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	if r, err := filepath.EvalSymlinks(ad); err == nil {
		ad = r
	}
	rel, err := filepath.Rel(ad, p)
	return err == nil && filepath.IsLocal(rel)
}

// convertOpenTarget opens (creating a SQLite file) the target database; dbConvert migrates it once
// its checks pass. A new SQLite
// file is created 0600 in a 0700 directory; a file inside a directory the site serves (servedDirs)
// is refused.
func convertOpenTarget(ctx context.Context, raw string, servedDirs []string) (*convertTarget, error) {
	path, lite, err := sqliteURLPath(raw)
	if err != nil {
		return nil, err
	}
	if lite {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		dir := filepath.Dir(abs)
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			abs = filepath.Join(r, filepath.Base(abs))
		}
		for _, d := range servedDirs {
			if within(abs, d) {
				return nil, fmt.Errorf("%s is inside %s, which the site serves: put the database outside the web root", abs, d)
			}
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
			return nil, err
		}
		if f, err := os.OpenFile(abs, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
			f.Close()
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		d, err := dbopen.Open(ctx, "sqlite://"+filepath.ToSlash(abs))
		if err != nil {
			return nil, err
		}
		return &convertTarget{db: d, close: func() { dbopen.Close(d) }}, nil
	}
	d, err := dbopen.Open(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("target database: %w", err)
	}
	return &convertTarget{db: d, close: func() { dbopen.Close(d) }}, nil
}

// schemaVersion is the latest migration a database applied.
func schemaVersion(ctx context.Context, q db.Reader) (string, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT COALESCE(MAX(version), '') FROM schema_migrations`).Scan(&v)
	return v, err
}

// convertSiteRows counts the rows that make a database a site (accounts, content, options).
func convertSiteRows(ctx context.Context, q db.Reader) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM users) + (SELECT count(*) FROM posts) + (SELECT count(*) FROM settings)`).Scan(&n)
	return n, err
}

// dbConvert copies every table of src into the database dstURL names and returns the row counts of
// both, table by table. It never writes to src. The target must hold no site unless o.Force.
func dbConvert(ctx context.Context, src db.DB, srcURL, dstURL string, servedDirs []string, o convertOpts) ([]convertCount, error) {
	logf := o.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if sameDatabase(srcURL, dstURL) {
		return nil, errors.New("the target is this site's own database")
	}
	t, err := convertOpenTarget(ctx, dstURL, servedDirs)
	if err != nil {
		return nil, err
	}
	defer t.close()
	dst := t.db

	sv, err := schemaVersion(ctx, src)
	if err != nil {
		return nil, fmt.Errorf("reading the source schema: %w", err)
	}
	// The target is checked before it is migrated: a database a newer binary migrated, or one that
	// holds a site and no --force, must be refused untouched, not first moved to this binary's schema.
	if dv0, err := schemaVersion(ctx, dst); err != nil && !db.IsUndefinedTable(err) {
		return nil, fmt.Errorf("reading the target schema: %w", err)
	} else if err == nil && dv0 != "" {
		if dv0 > sv {
			return nil, fmt.Errorf("the source database is at migration %s, the target at %s: run 'pursae migrate' on the source first", sv, dv0)
		}
		if n, err := convertSiteRows(ctx, dst); err == nil && n > 0 && !o.Force {
			return nil, errors.New("the target already holds a site (users, posts or settings): pass --force to replace its contents")
		}
	}
	if _, err := dbopen.Migrate(ctx, dst); err != nil {
		return nil, fmt.Errorf("migrating the target: %w", err)
	}
	logf("target: %s (%s), migrated", redactDBURL(dstURL), db.Dialect(dst))
	dv, err := schemaVersion(ctx, dst)
	if err != nil {
		return nil, fmt.Errorf("reading the target schema: %w", err)
	}
	if sv != dv {
		if sv < dv {
			return nil, fmt.Errorf("the source database is at migration %s, the target at %s: run 'pursae migrate' on the source first", sv, dv)
		}
		return nil, fmt.Errorf("the source database is at migration %s, newer than this binary's %s: convert with the binary that runs the site", sv, dv)
	}
	if n, err := convertSiteRows(ctx, dst); err != nil {
		return nil, err
	} else if n > 0 && !o.Force {
		return nil, errors.New("the target already holds a site (users, posts or settings): pass --force to replace its contents")
	}

	srcSc, err := bmgrLoadSchemaExcept(ctx, src, convertSkip)
	if err != nil {
		return nil, err
	}
	dstSc, err := bmgrLoadSchemaExcept(ctx, dst, convertSkip)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, tbl := range srcSc.Tables {
		if dstSc.has(tbl) {
			continue
		}
		mk := convertRuntimeTables[tbl]
		if mk == nil {
			missing = append(missing, tbl)
			continue
		}
		if err := mk(ctx, dst); err != nil {
			return nil, fmt.Errorf("creating %s on the target: %w", tbl, err)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("the target has no table %s: nothing was copied", strings.Join(missing, ", "))
	}
	if dstSc, err = bmgrLoadSchemaExcept(ctx, dst, convertSkip); err != nil {
		return nil, err
	}

	// One snapshot of the source, read-only.
	stx, err := src.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer stx.Rollback(ctx) //nolint:errcheck // read-only source: nothing to keep

	tables := map[string]bool{}
	cols := map[string][]string{}
	for _, tbl := range srcSc.Tables {
		tables[tbl] = true
		for _, c := range srcSc.Columns[tbl] {
			cols[tbl] = append(cols[tbl], c.Name)
		}
	}
	counts := map[string]int64{}
	// Each table streams from the source into the restore through a pipe, one table at a time
	// (the restore reads a table to its end before it opens the next): nothing is written to disk.
	var pending *io.PipeReader
	var exportErr chan error
	finish := func() error {
		if pending == nil {
			return nil
		}
		pending.Close()
		err := <-exportErr
		pending = nil
		return err
	}
	conn, err := dst.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	dtx, err := conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer dtx.Rollback(ctx) //nolint:errcheck // after Commit a no-op; otherwise the error that ended the copy is returned
	var openErr error
	err = bmgrRestoreDB(ctx, dtx, dstSc, bmgrRestoreOpts{
		Tables: tables, Columns: cols, AllSettings: true,
		Open: func(tbl string) (io.Reader, error) {
			if err := finish(); err != nil {
				openErr = err
				return nil, err
			}
			pr, pw := io.Pipe()
			pending, exportErr = pr, make(chan error, 1)
			go func(tbl string, errc chan error) {
				n, err := bmgrExportTable(ctx, stx, tbl, "", nil, []string{}, pw)
				counts[tbl] = n
				pw.CloseWithError(err)
				errc <- err
			}(tbl, exportErr)
			return pr, nil
		},
		Progress:  func(i, n int, tbl string) { logf("copying %s (%d/%d)", tbl, i+1, n) },
		LogWriter: func(msg string) { logf("%s", msg) },
	})
	if ferr := finish(); err == nil {
		err = ferr
	}
	if err == nil && openErr != nil {
		err = openErr
	}
	if err != nil {
		return nil, fmt.Errorf("nothing was written to the target: %w", err)
	}
	if err := dtx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("nothing was written to the target: %w", err)
	}
	_ = stx.Rollback(ctx)
	if err := bmgrRebuildSearchStem(ctx, dst); err != nil {
		return nil, fmt.Errorf("rebuilding the search index on the target: %w", err)
	}

	// PostgreSQL: posts and media draw ids from one sequence, which the restore reset from posts.
	var topMedia int64
	if err := dst.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) FROM media`).Scan(&topMedia); err == nil && topMedia > 0 {
		if err := db.RaiseSerial(ctx, dst, "posts", "id", topMedia); err != nil {
			return nil, fmt.Errorf("moving the post id sequence: %w", err)
		}
	}

	var out []convertCount
	names := make([]string, 0, len(tables))
	for tbl := range tables {
		names = append(names, tbl)
	}
	sort.Strings(names)
	for _, tbl := range names {
		c := convertCount{Table: tbl, Source: counts[tbl]}
		if err := dst.QueryRow(ctx, `SELECT count(*) FROM `+bmgrTableRef(dst, tbl)).Scan(&c.Target); err != nil {
			return nil, fmt.Errorf("counting %s on the target: %w", tbl, err)
		}
		out = append(out, c)
	}
	return out, nil
}
