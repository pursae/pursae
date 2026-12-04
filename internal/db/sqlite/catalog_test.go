package sqlite

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"wpgo/internal/db"
)

func migratedTest(t *testing.T) *DB {
	t.Helper()
	d := openTest(t)
	if err := Migrate(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	return d
}

// TestCatalogSmallSchema checks each catalog helper on a schema small enough to state the answers.
func TestCatalogSmallSchema(t *testing.T) {
	ctx := context.Background()
	d := openTest(t)
	for _, s := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, login text NOT NULL, active boolean NOT NULL DEFAULT 1, meta jsonb NOT NULL DEFAULT '{}')`,
		`CREATE TABLE posts (id INTEGER PRIMARY KEY AUTOINCREMENT, author_id bigint, title text NOT NULL DEFAULT '',
			body varchar(20), len integer GENERATED ALWAYS AS (length(title)) STORED,
			CONSTRAINT posts_author_id_fkey FOREIGN KEY (author_id) REFERENCES users(id) ON DELETE SET NULL)`,
		`CREATE TABLE media (id INTEGER PRIMARY KEY AUTOINCREMENT, post_id bigint NOT NULL REFERENCES posts ON DELETE CASCADE)`,
		`CREATE TABLE pairs (a bigint NOT NULL, b bigint NOT NULL, PRIMARY KEY (a, b))`,
		`CREATE TABLE pair_refs (x bigint, y bigint, CONSTRAINT pair_refs_x_fkey FOREIGN KEY (x, y) REFERENCES pairs(a, b))`,
		`CREATE VIEW v_posts AS SELECT id, title FROM posts`,
		`CREATE UNIQUE INDEX users_lower_login_key ON users (lower(login))`,
		`INSERT INTO sqlite_sequence (name, seq) VALUES ('posts', 0), ('media', 0)`,
		`CREATE TRIGGER posts_id_shared AFTER INSERT ON posts FOR EACH ROW BEGIN
			UPDATE sqlite_sequence SET seq = max(seq, NEW.id) WHERE name IN ('posts', 'media'); END`,
		`CREATE TRIGGER media_id_shared AFTER INSERT ON media FOR EACH ROW BEGIN
			UPDATE sqlite_sequence SET seq = max(seq, NEW.id) WHERE name IN ('posts', 'media'); END`,
		`CREATE VIRTUAL TABLE posts_fts USING fts5(title)`,
	} {
		if _, err := d.pool.ExecContext(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if got := db.Dialect(d); got != "sqlite" {
		t.Fatalf("Dialect = %q", got)
	}

	tables, err := db.Tables(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tables, ","); got != "media,pair_refs,pairs,posts,users" {
		t.Errorf("Tables = %s (no view, no FTS table or its shadow tables)", got)
	}

	cols, err := db.Columns(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	var desc []string
	for _, c := range cols {
		if c.Table == "posts" || c.Table == "v_posts" || c.Table == "pairs" {
			desc = append(desc, fmt.Sprintf("%s.%s:%v:%v", c.Table, c.Name, c.Generated, c.Serial))
		}
	}
	want := "pairs.a:false:false pairs.b:false:false posts.id:false:true posts.author_id:false:false posts.title:false:false " +
		"posts.body:false:false posts.len:true:false v_posts.id:false:false v_posts.title:false:false"
	if got := strings.Join(desc, " "); got != want {
		t.Errorf("Columns:\n got %s\nwant %s", got, want)
	}

	text, err := db.TextColumns(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	desc = nil
	for _, c := range text {
		desc = append(desc, c.Table+"."+c.Name+":"+c.Type)
	}
	if got := strings.Join(desc, " "); got != "posts.title:text posts.body:character varying users.login:text users.meta:jsonb" {
		t.Errorf("TextColumns = %s", got)
	}

	fks, err := db.ForeignKeys(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	desc = nil
	for _, f := range fks {
		desc = append(desc, fmt.Sprintf("%s %s.%s->%s.%s %c null=%v comp=%v", f.Name, f.Child, f.Col, f.Parent, f.ParentCol, f.OnDelete, f.Nullable, f.Composite))
	}
	want = "media_post_id_fkey media.post_id->posts.id c null=false comp=false|" +
		"pair_refs_x_fkey pair_refs.x->pairs.a a null=true comp=true|" +
		"posts_author_id_fkey posts.author_id->users.id n null=true comp=false"
	if got := strings.Join(desc, "|"); got != want {
		t.Errorf("ForeignKeys:\n got %s\nwant %s", got, want)
	}
	def, err := db.ConstraintDef(ctx, d, "posts", "posts_author_id_fkey")
	if err != nil || def != "FOREIGN KEY (author_id) REFERENCES users(id) ON DELETE SET NULL" {
		t.Errorf("ConstraintDef = %q, %v", def, err)
	}

	for name, want := range map[string]bool{"users": true, "public.users_lower_login_key": true, `"public"."v_posts"`: true, "nope": false} {
		if ok, err := db.RelationExists(ctx, d, name); err != nil || ok != want {
			t.Errorf("RelationExists(%s) = %v, %v", name, ok, err)
		}
	}
	if ok, err := db.SchemaExists(ctx, d, "public"); err != nil || ok {
		t.Errorf("SchemaExists = %v, %v", ok, err)
	}

	// Counters: a reset follows the rows, posts and media move together.
	for _, s := range []string{
		`INSERT INTO users (id, login) VALUES (7, 'a')`,
		`INSERT INTO posts (id, title) VALUES (40, 'x')`,
		`INSERT INTO media (id, post_id) VALUES (90, 40)`,
		`DELETE FROM media`,
	} {
		if _, err := d.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	seq := func(name string) int64 {
		var n int64
		if err := d.pool.QueryRowContext(ctx, `SELECT seq FROM sqlite_sequence WHERE name = ?1`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, err := d.pool.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = 1000`); err != nil {
		t.Fatal(err)
	}
	tx, err := d.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{{"users", "id"}, {"posts", "id"}, {"users", "login"}} {
		if err := db.ResetSerial(ctx, tx, tc[0], tc[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if u, p, m := seq("users"), seq("posts"), seq("media"); u != 7 || p != 40 || m != 40 {
		t.Errorf("after ResetSerial users=%d posts=%d media=%d, want 7 40 40", u, p, m)
	}
	var id int64
	if err := d.QueryRow(ctx, `INSERT INTO media (post_id) VALUES (40) RETURNING id`).Scan(&id); err != nil || id != 41 {
		t.Errorf("next media id = %d, %v; want 41", id, err)
	}
	if err := db.RaiseSerial(ctx, d, "posts", "id", 500); err != nil {
		t.Fatal(err)
	}
	if err := db.RaiseSerial(ctx, d, "posts", "id", 100); err != nil { // never lowers
		t.Fatal(err)
	}
	if p, m := seq("posts"), seq("media"); p != 500 || m != 500 {
		t.Errorf("after RaiseSerial posts=%d media=%d, want 500", p, m)
	}
	if err := db.ResetSerial(ctx, d, "pairs", "a"); err != nil { // no counter: nothing to do
		t.Error(err)
	}

	info, err := db.Server(ctx, d)
	if err != nil || info.Product != "SQLite" || info.Version == "" || info.Database != "site.db" || info.Bytes <= 0 {
		t.Errorf("Server = %+v, %v", info, err)
	}
	if v, err := db.ServerVersion(ctx, d); err != nil || v != info.Version {
		t.Errorf("ServerVersion = %q, %v", v, err)
	}
	stats, err := db.TableStats(ctx, d, "public", "p")
	if err != nil {
		t.Fatal(err)
	}
	desc = nil
	for _, s := range stats {
		if s.Bytes <= 0 {
			t.Errorf("%s: %d bytes", s.Name, s.Bytes)
		}
		desc = append(desc, fmt.Sprintf("%s:%d", s.Name, s.Rows))
	}
	if got := strings.Join(desc, " "); got != "pair_refs:0 pairs:0 posts:1" {
		t.Errorf("TableStats = %s", got)
	}
	size, err := db.TablesSize(ctx, d, []string{"users", "posts"})
	if err != nil || size <= 0 {
		t.Errorf("TablesSize = %d, %v", size, err)
	}
}

// TestCatalogMatchesPostgres compares the catalog of the migrated SQLite schema with the catalog of
// the migrated PostgreSQL schema: same tables, foreign keys (name, columns, rule, nullability) and
// the same sequence-fed columns, so a backup reads both alike.
func TestCatalogMatchesPostgres(t *testing.T) {
	pool := pgMigrated(t)
	pg := db.NewPostgres(pool)
	d := migratedTest(t)
	ctx := context.Background()

	pgTables, err := db.Tables(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	liteTables, err := db.Tables(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := strings.Join(pgTables, ","), strings.Join(liteTables, ","); a != b {
		t.Errorf("tables differ:\n pg     %s\n sqlite %s", a, b)
	}

	fkKey := func(f db.ForeignKey) string {
		return fmt.Sprintf("%s %s.%s->%s.%s %c null=%v comp=%v", f.Name, f.Child, f.Col, f.Parent, f.ParentCol, f.OnDelete, f.Nullable, f.Composite)
	}
	set := func(fks []db.ForeignKey) map[string]bool {
		m := map[string]bool{}
		for _, f := range fks {
			m[fkKey(f)] = true
		}
		return m
	}
	pgFK, err := db.ForeignKeys(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	liteFK, err := db.ForeignKeys(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	diff(t, "foreign key", set(pgFK), set(liteFK))

	serials := func(cols []db.Column, tables []string) map[string]bool {
		base := map[string]bool{}
		for _, t := range tables {
			base[t] = true
		}
		m := map[string]bool{}
		for _, c := range cols {
			if c.Serial && base[c.Table] {
				m[c.Table+"."+c.Name] = true
			}
		}
		return m
	}
	pgCols, err := db.Columns(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	liteCols, err := db.Columns(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	diff(t, "sequence-fed column", serials(pgCols, pgTables), serials(liteCols, liteTables))

	textSet := func(cols []db.TextColumn) map[string]bool {
		m := map[string]bool{}
		for _, c := range cols {
			m[c.Table+"."+c.Name+":"+c.Type] = true
		}
		return m
	}
	pgText, err := db.TextColumns(ctx, pg)
	if err != nil {
		t.Fatal(err)
	}
	liteText, err := db.TextColumns(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	// PostgreSQL arrays are jsonb in SQLite and uuid / regconfig are text: those columns are text-like
	// only in SQLite (a search-and-replace also reaches them there; ids and uuids hold no URL). The
	// rest must agree.
	pgAll := map[string]bool{}
	for _, c := range pgCols {
		pgAll[c.Table+"."+c.Name] = true
	}
	for k := range liteText2(textSet(liteText), textSet(pgText)) {
		col := k[:strings.LastIndexByte(k, ':')]
		if pgAll[col] && (strings.HasSuffix(k, ":jsonb") || k == "app_passwords.uuid:text" || k == "search_stem_state.cfg:text") {
			continue
		}
		t.Errorf("text column %s only in SQLite", k)
	}
	for k := range liteText2(textSet(pgText), textSet(liteText)) {
		t.Errorf("text column %s only in PostgreSQL", k)
	}

	for _, name := range []string{"users_lower_login_key", "public.users_lower_email_key", "settings"} {
		if ok, err := db.RelationExists(ctx, d, name); err != nil || !ok {
			t.Errorf("RelationExists(%s) = %v, %v", name, ok, err)
		}
	}
	stats, err := db.TableStats(ctx, d, "", "goo_")
	if err != nil || len(stats) == 0 {
		t.Errorf("TableStats goo_ = %d tables, %v", len(stats), err)
	}
}

func liteText2(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		if !b[k] {
			out[k] = true
		}
	}
	return out
}

func diff(t *testing.T, what string, pg, lite map[string]bool) {
	t.Helper()
	var only []string
	for k := range pg {
		if !lite[k] {
			only = append(only, "pg only:     "+k)
		}
	}
	for k := range lite {
		if !pg[k] {
			only = append(only, "sqlite only: "+k)
		}
	}
	sort.Strings(only)
	for _, o := range only {
		t.Errorf("%s %s", what, o)
	}
}
