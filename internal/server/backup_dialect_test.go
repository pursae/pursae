package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/config"
	"wpgo/internal/db"
	"wpgo/internal/db/sqlite"
)

// The Backup Manager's archive format is the same on PostgreSQL and SQLite: an archive made on one
// restores on the other, and a round trip through the other database gives back the same rows.

// bmgrTestPG creates a migrated PostgreSQL database next to PURSAE_TEST_ADMIN_DB.
func bmgrTestPG(t *testing.T) db.DB {
	t.Helper()
	d, _ := bmgrTestPGURL(t)
	return d
}

// bmgrTestPGURL is bmgrTestPG with the database's URL.
func bmgrTestPGURL(t *testing.T) (db.DB, string) {
	t.Helper()
	adminURL := config.Env("TEST_ADMIN_DB")
	if adminURL == "" {
		t.Skip("PURSAE_TEST_ADMIN_DB not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("wpgo_bmgrdialect_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+pgx.Identifier{name}.Sanitize()); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `DROP DATABASE IF EXISTS `+pgx.Identifier{name}.Sanitize()+` WITH (FORCE)`)
		admin.Close(context.Background())
	})
	u, _ := url.Parse(adminURL)
	u.Path = "/" + name
	pool, err := db.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return db.NewPostgres(pool), u.String()
}

// bmgrTestSQLite creates a migrated SQLite database.
func bmgrTestSQLite(t *testing.T) *sqlite.DB {
	t.Helper()
	ctx := context.Background()
	d, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "site.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if err := sqlite.Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	return d
}

// bmgrTestArchive is the database half of an archive: each table's JSON lines and columns.
type bmgrTestArchive struct {
	lines map[string][]string
	cols  map[string][]string
}

// bmgrTestExport exports every table of d as a backup does (one read-only snapshot).
func bmgrTestExport(t *testing.T, d db.DB) bmgrTestArchive {
	t.Helper()
	ctx := context.Background()
	sc, err := bmgrLoadSchema(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := d.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	a := bmgrTestArchive{lines: map[string][]string{}, cols: map[string][]string{}}
	for _, tbl := range sc.Tables {
		var buf bytes.Buffer
		n, err := bmgrExportTable(ctx, tx, tbl, "", nil, bmgrExcludedSettings(true), &buf)
		if err != nil {
			t.Fatalf("exporting %s: %v", tbl, err)
		}
		lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
		if n == 0 {
			lines = nil
		}
		if int64(len(lines)) != n {
			t.Fatalf("%s: %d lines for %d rows", tbl, len(lines), n)
		}
		a.lines[tbl] = lines
		for _, c := range sc.Columns[tbl] {
			a.cols[tbl] = append(a.cols[tbl], c.Name)
		}
	}
	return a
}

// bmgrTestRestore restores the tables of a (all of them when only is empty) into d in one
// transaction, as a restore does.
func bmgrTestRestore(t *testing.T, d db.DB, a bmgrTestArchive, only ...string) {
	t.Helper()
	ctx := context.Background()
	sc, err := bmgrLoadSchema(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for tbl := range a.lines {
		if len(only) == 0 || contains(only, tbl) {
			set[tbl] = true
		}
	}
	tables := map[string]bool{}
	for tbl := range sc.closure(set) {
		if _, ok := a.lines[tbl]; ok {
			tables[tbl] = true
		}
	}
	conn, err := d.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	err = bmgrRestoreDB(ctx, tx, sc, bmgrRestoreOpts{Tables: tables, Columns: a.cols,
		Open: func(tbl string) (io.Reader, error) {
			lines, ok := a.lines[tbl]
			if !ok {
				return nil, nil
			}
			return strings.NewReader(strings.Join(lines, "\n")), nil
		}})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

// bmgrTestCompare reports the tables whose rows differ between two archives (order aside; the
// options a restore keeps are this site's own and left out).
func bmgrTestCompare(t *testing.T, what string, want, got bmgrTestArchive) {
	t.Helper()
	keep := map[string]bool{}
	for _, k := range bmgrKeepSettings {
		keep[`"key":"`+k+`"`] = true
		keep[`"key": "`+k+`"`] = true
	}
	norm := func(tbl string, lines []string) []string {
		var out []string
		for _, l := range lines {
			skip := false
			if tbl == "settings" {
				for k := range keep {
					if strings.Contains(l, k) {
						skip = true
					}
				}
			}
			if !skip {
				out = append(out, l)
			}
		}
		sort.Strings(out)
		return out
	}
	var tables []string
	for tbl := range want.lines {
		tables = append(tables, tbl)
	}
	sort.Strings(tables)
	for _, tbl := range tables {
		w, g := norm(tbl, want.lines[tbl]), norm(tbl, got.lines[tbl])
		if strings.Join(w, "\n") == strings.Join(g, "\n") {
			continue
		}
		t.Errorf("%s: table %s differs (%d rows, %d after)", what, tbl, len(w), len(g))
		for i := 0; i < len(w) || i < len(g); i++ {
			var a, b string
			if i < len(w) {
				a = w[i]
			}
			if i < len(g) {
				b = g[i]
			}
			if a != b {
				t.Logf("  want %s\n   got %s", a, b)
				break
			}
		}
	}
	for tbl := range got.lines {
		if _, ok := want.lines[tbl]; !ok {
			t.Errorf("%s: table %s only after the round trip", what, tbl)
		}
	}
}

// bmgrTestFixture fills a PostgreSQL site with rows of every kind the format must carry: text with
// quotes and non-ASCII, jsonb objects and scalars, arrays, timestamps with offsets and fractions,
// booleans, money (numeric(19,4)) at its edges, bytea, NULLs, and links between tables.
const bmgrTestFixture = `
INSERT INTO users (id, login, email, password_hash, nicename, display_name, registered_at)
	VALUES (5, 'ayşe', 'a@x.test', '$argon2id$v=19$x', 'ayse', 'Ayşe İğdır "Q" \ back', '2026-03-01 10:20:30.123456+03'),
	       (9, 'Bob', 'b@x.test', 'h', 'bob', 'Bob', '2026-03-02 00:00:00+00');
INSERT INTO media (id, file_path, mime_type, uploader_id) VALUES (120, '2026/12/a b.jpg', 'image/jpeg', 5);
INSERT INTO posts (id, type, author_id, title, content, status, meta, featured_media_id, created_at, modified_at)
	VALUES (30, 'post', 5, 'Merhaba dünya', E'satır 1\nsatır 2\t"tırnak"', 'publish',
	        '{"a": [1, 2.50, "x"], "b": null, "ç": true, "n": {"d": 1e3}}', 120, '2026-03-01 10:20:30.5+03', '2026-03-01 07:20:30.000001+00'),
	       (31, 'page', 9, 'Alt', '', 'draft', '"just a string"', NULL, '2026-01-01 00:00:00+00', '2026-01-01 00:00:00+00');
UPDATE posts SET parent_id = 30 WHERE id = 31;
INSERT INTO goo_coupons (id, code, amount, minimum_amount, maximum_amount, free_shipping, individual_use, product_ids, email_restrictions, date_expires, meta)
	VALUES (3, 'İNDİRİM', 19.9900, 0.0001, 99999999999.9999, true, false, '{30,31}', '{"a@x.test","b@x.test"}', '2027-01-01 00:00:00+00', '{}'),
	       (4, 'ZERO', 0, NULL, 0.1, false, true, '{}', '{}', NULL, '{"k": [true, false, null]}');
INSERT INTO adminsec_passkeys (id, user_id, credential_id, public_key, name)
	VALUES (4, 5, '\x00ff10', '\x7b7d', 'Anahtar');
`

// TestBmgrArchiveRoundTripAcrossDialects: PostgreSQL → archive → SQLite → archive → PostgreSQL gives
// back the rows PostgreSQL started with, and SQLite → PostgreSQL → SQLite those SQLite started with.
func TestBmgrArchiveRoundTripAcrossDialects(t *testing.T) {
	ctx := context.Background()
	pg1 := bmgrTestPG(t)
	if _, err := pg1.Exec(ctx, bmgrTestFixture); err != nil {
		t.Fatal(err)
	}
	a := bmgrTestExport(t, pg1)
	if len(a.lines["goo_coupons"]) != 2 || len(a.lines["posts"]) != 2 {
		t.Fatalf("fixture not exported: %d coupons, %d posts", len(a.lines["goo_coupons"]), len(a.lines["posts"]))
	}

	lite1 := bmgrTestSQLite(t)
	bmgrTestRestore(t, lite1, a)
	b := bmgrTestExport(t, lite1)

	pg2 := bmgrTestPG(t)
	bmgrTestRestore(t, pg2, b)
	c := bmgrTestExport(t, pg2)
	bmgrTestCompare(t, "PostgreSQL → SQLite → PostgreSQL", a, c)

	lite2 := bmgrTestSQLite(t)
	bmgrTestRestore(t, lite2, c)
	e := bmgrTestExport(t, lite2)
	bmgrTestCompare(t, "SQLite → PostgreSQL → SQLite", b, e)

	// A backup of chosen users filters by id on SQLite too (users and what cascades from them).
	sc, err := bmgrLoadSchema(ctx, lite1)
	if err != nil {
		t.Fatal(err)
	}
	filters := sc.userFilters(sc.closure(map[string]bool{"users": true}))
	ltx, err := lite1.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	for tbl, want := range map[string]int64{"users": 1, "adminsec_passkeys": 1} {
		var buf bytes.Buffer
		n, err := bmgrExportTable(ctx, ltx, tbl, filters[tbl], []int64{5}, nil, &buf)
		if err != nil || n != want || !strings.Contains(buf.String(), `"user`) && tbl != "users" {
			t.Errorf("filtered export of %s: %d rows, %v: %s", tbl, n, err, buf.String())
		}
	}
	ltx.Rollback(ctx)

	// The values themselves, read through the SQLite adapter.
	var amount, minimum, maximum float64
	var free bool
	var expires time.Time
	var ids string
	if err := lite1.QueryRow(ctx, `SELECT amount, minimum_amount, maximum_amount, free_shipping, date_expires, product_ids::text FROM goo_coupons WHERE id = 3`).
		Scan(&amount, &minimum, &maximum, &free, &expires, &ids); err != nil {
		t.Fatal(err)
	}
	if amount != 19.99 || minimum != 0.0001 || maximum != 99999999999.9999 || !free || !expires.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) || strings.ReplaceAll(ids, " ", "") != "[30,31]" {
		t.Errorf("coupon in SQLite: %v %v %v %v %v %s", amount, minimum, maximum, free, expires, ids)
	}
	var created time.Time
	if err := lite1.QueryRow(ctx, `SELECT created_at FROM posts WHERE id = 30`).Scan(&created); err != nil ||
		!created.Equal(time.Date(2026, 3, 1, 7, 20, 30, 500000000, time.UTC)) {
		t.Errorf("post created_at in SQLite: %v, %v", created, err)
	}
	// The search index follows the restored posts (its triggers fire on the inserts).
	var hit int64
	if err := lite1.QueryRow(ctx, `SELECT id FROM posts WHERE title ILIKE '%dünya%' AND id IN (SELECT rowid FROM posts_fts WHERE posts_fts MATCH 'merhaba')`).Scan(&hit); err != nil || hit != 30 {
		t.Errorf("search index after a restore on SQLite: %d, %v", hit, err)
	}
	var cred []byte
	if err := lite1.QueryRow(ctx, `SELECT credential_id FROM adminsec_passkeys WHERE id = 4`).Scan(&cred); err != nil || !bytes.Equal(cred, []byte{0, 0xff, 0x10}) {
		t.Errorf("passkey credential in SQLite: %x, %v", cred, err)
	}
	var sum float64
	if err := pg2.QueryRow(ctx, `SELECT sum(amount)::float8 FROM goo_coupons`).Scan(&sum); err != nil || sum != 19.99 {
		t.Errorf("coupon amounts back in PostgreSQL: %v, %v", sum, err)
	}

	// The next ids clear the restored rows; posts and media share one id space.
	for _, d := range []db.DB{lite1, lite2} {
		var id int64
		if err := d.QueryRow(ctx, `INSERT INTO media (file_path, mime_type) VALUES ('n.png', 'image/png') RETURNING id`).Scan(&id); err != nil || id != 121 {
			t.Errorf("next media id = %d, %v; want 121", id, err)
		}
		if err := d.QueryRow(ctx, `INSERT INTO posts (type, title) VALUES ('post', 'n') RETURNING id`).Scan(&id); err != nil || id != 122 {
			t.Errorf("next post id = %d, %v; want 122", id, err)
		}
		if err := d.QueryRow(ctx, `INSERT INTO users (login, email, password_hash, nicename, display_name) VALUES ('n', 'n@x.test', 'h', 'n', 'n') RETURNING id`).Scan(&id); err != nil || id != 10 {
			t.Errorf("next user id = %d, %v; want 10", id, err)
		}
	}
	// PostgreSQL too: media.id draws from posts_id_seq, which must clear the restored media as well.
	var id int64
	if err := pg2.QueryRow(ctx, `INSERT INTO media (file_path, mime_type) VALUES ('n.png', 'image/png') RETURNING id`).Scan(&id); err != nil || id != 121 {
		t.Errorf("next media id in PostgreSQL = %d, %v; want 121", id, err)
	}
}

// TestBmgrPartialRestoreKeepsLinksOnSQLite: restoring only Users on SQLite leaves the posts' links
// to the users that come back, nulls those to a user the archive lacks (the key's ON DELETE SET
// NULL), and does not stamp the posts as modified, as on PostgreSQL where the key is lifted.
func TestBmgrPartialRestoreKeepsLinksOnSQLite(t *testing.T) {
	ctx := context.Background()
	pg := bmgrTestPG(t)
	if _, err := pg.Exec(ctx, bmgrTestFixture); err != nil {
		t.Fatal(err)
	}
	a := bmgrTestExport(t, pg)
	for _, d := range []db.DB{bmgrTestSQLite(t), pg} {
		name := db.Dialect(d)
		if d != pg {
			bmgrTestRestore(t, d, a)
		}
		before := map[int64]string{}
		rows, err := d.Query(ctx, `SELECT id, updated_at::text FROM posts`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id int64
			var u string
			if err := rows.Scan(&id, &u); err != nil {
				t.Fatal(err)
			}
			before[id] = u
		}
		rows.Close()
		// The archive without user 9.
		users := bmgrTestArchive{lines: map[string][]string{}, cols: a.cols}
		for _, l := range a.lines["users"] {
			if !strings.Contains(l, `"login": "Bob"`) && !strings.Contains(l, `"login":"Bob"`) {
				users.lines["users"] = append(users.lines["users"], l)
			}
		}
		if len(users.lines["users"]) != 1 {
			t.Fatalf("%s: %d users left in the archive", name, len(users.lines["users"]))
		}
		bmgrTestRestore(t, d, users, "users")
		var a30, a31 *int64
		if err := d.QueryRow(ctx, `SELECT (SELECT author_id FROM posts WHERE id = 30), (SELECT author_id FROM posts WHERE id = 31)`).Scan(&a30, &a31); err != nil {
			t.Fatal(err)
		}
		if a30 == nil || *a30 != 5 || a31 != nil {
			t.Errorf("%s: authors after restoring users = %v, %v; want 5, NULL", name, a30, a31)
		}
		var u30 string
		if err := d.QueryRow(ctx, `SELECT updated_at::text FROM posts WHERE id = 30`).Scan(&u30); err != nil || u30 != before[30] {
			t.Errorf("%s: post 30 updated_at %q → %q, %v (a restore of users must not touch it)", name, before[30], u30, err)
		}
		var uploader *int64
		if err := d.QueryRow(ctx, `SELECT uploader_id FROM media WHERE id = 120`).Scan(&uploader); err != nil || uploader == nil || *uploader != 5 {
			t.Errorf("%s: media uploader = %v, %v", name, uploader, err)
		}
		// The lifted triggers are back.
		time.Sleep(2 * time.Millisecond)
		if _, err := d.Exec(ctx, `UPDATE posts SET title = 'x' WHERE id = 30`); err != nil {
			t.Fatal(err)
		}
		if err := d.QueryRow(ctx, `SELECT updated_at::text FROM posts WHERE id = 30`).Scan(&u30); err != nil || u30 == before[30] {
			t.Errorf("%s: updated_at trigger not back: %q, %v", name, u30, err)
		}
	}
}

// TestBmgrRestoreKeepsJSONNull: a setting with the value null (a dismissed notice stores one) is restored as
// that. It used to stop the whole restore, the database's NOT NULL refusing it.
func TestBmgrRestoreKeepsJSONNull(t *testing.T) {
	for name, open := range map[string]func(*testing.T) db.DB{
		"sqlite":   func(t *testing.T) db.DB { return bmgrTestSQLite(t) },
		"postgres": bmgrTestPG,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			src := open(t)
			for _, q := range []string{
				`INSERT INTO settings (key, value) VALUES ('null_setting', 'null'), ('plain_setting', '"x"'), ('nested_null', '{"a": null}')`,
				`INSERT INTO users (id, login, email, password_hash, nicename, display_name, meta) VALUES (5, 'u', 'u@x.test', 'h', 'u', 'U', 'null')`,
			} {
				if _, err := src.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			a := bmgrTestExport(t, src)
			dst := open(t)
			bmgrTestRestore(t, dst, a)
			bmgrTestCompare(t, name, a, bmgrTestExport(t, dst))
			var value, meta string
			if err := dst.QueryRow(ctx, `SELECT value::text FROM settings WHERE key = 'null_setting'`).Scan(&value); err != nil || value != "null" {
				t.Errorf("the setting is %q, %v; want null", value, err)
			}
			if err := dst.QueryRow(ctx, `SELECT meta::text FROM users WHERE id = 5`).Scan(&meta); err != nil || meta != "null" {
				t.Errorf("the user's meta is %q, %v; want null", meta, err)
			}
			// The same rows merged into a site that has them, and a column that may be empty stays empty.
			row := `[{"key": "plain_setting", "value": null}]`
			if n, err := db.UpsertJSONRows(ctx, dst, "settings", "key", []string{"key", "value"}, row); err != nil || n != 1 {
				t.Errorf("UpsertJSONRows: %d, %v", n, err)
			}
			if err := dst.QueryRow(ctx, `SELECT value::text FROM settings WHERE key = 'plain_setting'`).Scan(&value); err != nil || value != "null" {
				t.Errorf("the merged setting is %q, %v; want null", value, err)
			}
		})
	}
}
