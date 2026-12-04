package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func openTest(t *testing.T) *DB {
	t.Helper()
	d, err := Open(context.Background(), filepath.Join(t.TempDir(), "site.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestOpenSetsPragmas(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	for pragma, want := range map[string]string{"journal_mode": "wal", "foreign_keys": "1", "synchronous": "1", "busy_timeout": "5000"} {
		var got string
		if err := d.QueryRow(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
			t.Errorf("PRAGMA %s = %q, %v; want %q", pragma, got, err, want)
		}
	}
}

func TestRoundTripPostgresTypes(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE t (
		id integer PRIMARY KEY, title text NOT NULL, active boolean NOT NULL, at timestamptz, meta jsonb,
		ids jsonb, price numeric(19,4), hash bytea, note text)`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 4, 10, 30, 45, 123456000, time.FixedZone("TRT", 3*3600))
	meta, _ := json.Marshal(map[string]any{"a": 1, "b": "x"})
	hash := []byte{0x00, 0xff, 0x10, 0x80}
	tag, err := d.Exec(ctx, `INSERT INTO t (id, title, active, at, meta, ids, price, hash, note) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		1, "Işık", true, at, meta, []int64{3, 1, 2}, "19.9900", hash, nil)
	if err != nil || tag.RowsAffected() != 1 || !tag.Insert() {
		t.Fatalf("insert: %v %v", tag, err)
	}

	var (
		title  string
		active bool
		gotAt  time.Time
		m      map[string]any
		ids    []int64
		price  float64
		h      []byte
		note   *string
		rawM   []byte
	)
	err = d.QueryRow(ctx, `SELECT title, active, at, meta, ids, price, hash, note, meta FROM t WHERE id = $1`, 1).
		Scan(&title, &active, &gotAt, &m, &ids, &price, &h, &note, &rawM)
	if err != nil {
		t.Fatal(err)
	}
	if title != "Işık" || !active || !gotAt.Equal(at) || gotAt.Location() != time.Local || m["b"] != "x" || m["a"] != float64(1) ||
		len(ids) != 3 || ids[0] != 3 || price != 19.99 || string(h) != string(hash) || note != nil || !json.Valid(rawM) {
		t.Errorf("read back title=%q active=%v at=%v (%v) meta=%v ids=%v price=%v hash=%x note=%v raw=%s",
			title, active, gotAt, gotAt.Location(), m, ids, price, h, note, rawM)
	}
	// The stored forms: time as fixed-width UTC text, JSON as text (SQLite JSON functions read it), bytes as a blob.
	var atText, metaType, hashType, b string
	if err := d.QueryRow(ctx, `SELECT at, typeof(meta), typeof(hash), meta->>'b' FROM t`).Scan(&atText, &metaType, &hashType, &b); err != nil {
		t.Fatal(err)
	}
	if atText != "2026-12-04 07:30:45.123456" || metaType != "text" || hashType != "blob" || b != "x" {
		t.Errorf("stored at=%q meta=%s hash=%s meta->>'b'=%q", atText, metaType, hashType, b)
	}
	// *any gets what pgx would give for the declared type.
	var anyAt, anyActive, anyMeta any
	if err := d.QueryRow(ctx, `SELECT at, active, meta FROM t`).Scan(&anyAt, &anyActive, &anyMeta); err != nil {
		t.Fatal(err)
	}
	if _, ok := anyAt.(time.Time); !ok {
		t.Errorf("*any timestamptz = %T", anyAt)
	}
	if anyActive != true {
		t.Errorf("*any boolean = %#v", anyActive)
	}
	if mm, ok := anyMeta.(map[string]any); !ok || mm["b"] != "x" {
		t.Errorf("*any jsonb = %#v", anyMeta)
	}
	// NULL into a non-pointer destination is an error, as in pgx.
	var s string
	if err := d.QueryRow(ctx, `SELECT note FROM t`).Scan(&s); err == nil {
		t.Error("NULL scanned into a string without an error")
	}
}

func TestNoRowsAndErrors(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE u (id integer PRIMARY KEY, email text NOT NULL UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := d.QueryRow(ctx, `SELECT id FROM u WHERE email = $1`, "x").Scan(&id); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("no row: %v", err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO u (email) VALUES ('a')`); err != nil {
		t.Fatal(err)
	}
	_, err := d.Exec(ctx, `INSERT INTO u (email) VALUES ('a')`)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "23505" {
		t.Errorf("duplicate: %v, want a 23505 PgError", err)
	}
	_, err = d.Exec(ctx, `INSERT INTO u (email) VALUES (NULL)`)
	if !errors.As(err, &pe) || pe.Code != "23502" {
		t.Errorf("not null: %v, want a 23502 PgError", err)
	}
	tag, err := d.Exec(ctx, `UPDATE u SET email = email || '!'`)
	if err != nil || tag.RowsAffected() != 1 || !tag.Update() {
		t.Errorf("update tag %v %v", tag, err)
	}
	if err := d.QueryRow(ctx, `INSERT INTO u (email) VALUES ('b') RETURNING id`).Scan(&id); err != nil || id != 2 {
		t.Errorf("RETURNING id = %d, %v", id, err)
	}
	ids, err := pgx.CollectRows(must(d.Query(ctx, `SELECT id FROM u ORDER BY id`)), pgx.RowTo[int64])
	if err != nil || len(ids) != 2 {
		t.Errorf("CollectRows = %v, %v", ids, err)
	}
}

func must(r pgx.Rows, err error) pgx.Rows {
	if err != nil {
		panic(err)
	}
	return r
}

func TestTransactions(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE n (v integer)`); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		if err := d.QueryRow(ctx, `SELECT count(*) FROM n`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	// Rollback discards, commit keeps.
	tx, err := d.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = tx.Exec(ctx, `INSERT INTO n VALUES (1)`)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); !errors.Is(err, pgx.ErrTxClosed) {
		t.Errorf("second Rollback: %v", err)
	}
	if count() != 0 {
		t.Error("rolled back insert is there")
	}
	// pgx.BeginFunc with a nested (savepoint) transaction that fails: only the inner part goes.
	err = pgx.BeginFunc(ctx, d, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO n VALUES (1)`); err != nil {
			return err
		}
		inner := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, `INSERT INTO n VALUES (2)`)
			return errors.New("inner fails")
		})
		if inner == nil {
			t.Error("inner error lost")
		}
		return nil
	})
	if err != nil || count() != 1 {
		t.Errorf("BeginFunc: %v, %d rows", err, count())
	}
	// A read-only transaction takes no write lock: a write on the pool goes through meanwhile.
	ro, err := d.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	_ = ro.QueryRow(ctx, `SELECT count(*) FROM n`).Scan(&n)
	wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := d.Exec(wctx, `INSERT INTO n VALUES (3)`); err != nil {
		t.Errorf("write beside a read-only transaction: %v", err)
	}
	_ = ro.Rollback(ctx)
	// AfterCommit callbacks run on the outer commit only.
	ran := 0
	outer, _ := d.Begin(ctx)
	outer.(interface{ AfterCommit(func()) }).AfterCommit(func() { ran++ })
	sub, _ := outer.Begin(ctx)
	sub.(interface{ AfterCommit(func()) }).AfterCommit(func() { ran++ })
	_ = sub.Commit(ctx)
	if ran != 0 {
		t.Error("AfterCommit ran before the outer commit")
	}
	_ = outer.Commit(ctx)
	if ran != 2 {
		t.Errorf("AfterCommit ran %d times, want 2", ran)
	}
}

func TestCommandTagOfStatements(t *testing.T) {
	for q, want := range map[string]string{
		"INSERT INTO t VALUES (1)":                "INSERT 0 3",
		"  update t set a = 1":                    "UPDATE 3",
		"-- note\nDELETE FROM t":                  "DELETE 3",
		"WITH x AS (SELECT 1) UPDATE t SET a = 1": "UPDATE 3",
		"WITH x AS (SELECT 1) SELECT * FROM x":    "SELECT 3",
		"CREATE TABLE t (a int)":                  "CREATE",
		"/* c */ SELECT 1":                        "SELECT 3",
	} {
		if got := commandTag(q, 3).String(); got != want {
			t.Errorf("commandTag(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestRegisteredFunctions(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var now, folded, folded2, uuid string
	if err := d.QueryRow(ctx, `SELECT now(), pursae_fold('IŞIK İstanbul'), pursae_fold('ÇAĞRI Ünal'), gen_random_uuid()`).Scan(&now, &folded, &folded2, &uuid); err != nil {
		t.Fatal(err)
	}
	if tm, err := ParseTime(now); err != nil || time.Since(tm) > time.Minute || len(now) != len(TimeFormat) {
		t.Errorf("now() = %q, %v", now, err)
	}
	if folded != "işik istanbul" || folded2 != "çağri ünal" {
		t.Errorf("pursae_fold = %q, %q", folded, folded2)
	}
	if len(uuid) != 36 || uuid[14] != '4' {
		t.Errorf("gen_random_uuid() = %q", uuid)
	}
}

// Writers from many goroutines queue on the write lock (busy_timeout) instead of failing.
func TestConcurrentWriters(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE c (n integer NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO c VALUES (0)`); err != nil {
		t.Fatal(err)
	}
	const workers = 24
	errs := make(chan error, workers)
	for range workers {
		go func() {
			errs <- pgx.BeginFunc(ctx, d, func(tx pgx.Tx) error {
				var n int
				if err := tx.QueryRow(ctx, `SELECT n FROM c`).Scan(&n); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE c SET n = $1`, n+1)
				return err
			})
		}()
	}
	for range workers {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	var n int
	if err := d.QueryRow(ctx, `SELECT n FROM c`).Scan(&n); err != nil || n != workers {
		t.Errorf("counter = %d, %v; want %d (lost updates)", n, err, workers)
	}
}

// JSON columns keep the JSON text exactly, scalars included: settings stores '14' and reads it back
// as JSON (a NUMERIC-affinity column would turn it into the integer 14, "1.50" into 1.5).
func TestJSONColumnKeepsScalarText(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{`14`, `1.50`, `true`, `"x"`, `null`, `[1,2]`, `{"a":1}`, `12345678901234567890`} {
		if _, err := d.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, "k", []byte(v)); err != nil {
			t.Fatal(err)
		}
		var raw []byte
		var typ string
		if err := d.QueryRow(ctx, `SELECT value, typeof(value) FROM settings WHERE key = 'k'`).Scan(&raw, &typ); err != nil {
			t.Fatal(err)
		}
		if string(raw) != v || typ != "text" {
			t.Errorf("settings value %s came back as %q (%s)", v, raw, typ)
		}
	}
}

// A unique violation names its constraint as PostgreSQL would (store.userUniqueErr reads it).
func TestUniqueViolationNamesConstraint(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	ins := `INSERT INTO users (login, email, password_hash, nicename, display_name) VALUES ($1, $2, '', $2, $1)`
	if _, err := d.Exec(ctx, ins, "Ayşe", "ayse@example.test"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ login, email, want string }{
		{"ayşe", "other@example.test", "users_lower_login_key"}, // an expression index: by its name
		{"Ayşe", "x@example.test", "users_login_key"},           // the column constraint (checked first) or the index
		{"zeynep", "AYSE@example.test", "users_lower_email_key"},
	} {
		_, err := d.Exec(ctx, ins, c.login, c.email)
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23505" {
			t.Fatalf("%s/%s: %v", c.login, c.email, err)
		}
		if pe.ConstraintName != c.want && !(c.want == "users_login_key" && pe.ConstraintName == "users_lower_login_key") {
			t.Errorf("%s/%s: constraint %q, want %q (%s)", c.login, c.email, pe.ConstraintName, c.want, pe.Message)
		}
	}
	var pe *pgconn.PgError
	_, err := d.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('blogname', '"x"'), ('blogname', '"y"')`)
	if !errors.As(err, &pe) || pe.ConstraintName != "settings_pkey" {
		t.Errorf("primary key violation: %v (%q)", err, pe.ConstraintName)
	}
}
