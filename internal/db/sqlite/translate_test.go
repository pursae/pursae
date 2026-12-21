package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTranslate(t *testing.T) {
	for pg, want := range map[string]string{
		`SELECT id FROM posts WHERE id = $1 AND type = $2`:                                        `SELECT id FROM posts WHERE id = ?1 AND type = ?2`,
		`SELECT '$1', "a::b" FROM t -- $2 ::int`:                                                  `SELECT '$1', "a::b" FROM t -- $2 ::int`,
		`SELECT sum(total)::float8, (meta->>'n')::int, x::text FROM t`:                            `SELECT CAST(pursae_dec_sum(total) AS REAL), CAST((pursae_jtext(meta, 'n')) AS INTEGER), CAST(x AS TEXT) FROM t`,
		`SELECT p.price::numeric(19,4) FROM p`:                                                    `SELECT CAST(p.price AS REAL) FROM p`,
		`SELECT * FROM t WHERE id = ANY($1::bigint[])`:                                            `SELECT * FROM t WHERE id IN (SELECT value FROM json_each(pursae_pgarray(?1, 'bigint')) UNION ALL SELECT NULL WHERE (pursae_pgarray(?1, 'bigint')) IS NULL)`,
		`SELECT * FROM t WHERE id <> ALL($1)`:                                                     `SELECT * FROM t WHERE id NOT IN (SELECT value FROM json_each(?1) UNION ALL SELECT NULL WHERE (?1) IS NULL)`,
		`SELECT * FROM t WHERE s = ANY(ARRAY['a', 'b'])`:                                          `SELECT * FROM t WHERE s IN ('a', 'b')`,
		`SELECT id FROM jobs WHERE run_at <= now() ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`:    `SELECT id FROM jobs WHERE run_at <= now() ORDER BY id LIMIT 1 `,
		`SELECT 1 FROM t FOR UPDATE OF t`:                                                         `SELECT 1 FROM t `,
		`SELECT a IS DISTINCT FROM b, c IS NOT DISTINCT FROM d`:                                   `SELECT a IS NOT b, c IS d`,
		`UPDATE t SET at = CURRENT_TIMESTAMP`:                                                     `UPDATE t SET at = now()`,
		`SELECT * FROM u WHERE email ILIKE $1`:                                                    `SELECT * FROM u WHERE pursae_fold(email) LIKE pursae_fold(?1) ESCAPE '\'`,
		`SELECT * FROM u WHERE name NOT ILIKE '%' || $1 || '%'`:                                   `SELECT * FROM u WHERE pursae_fold(name) NOT LIKE pursae_fold('%' || ?1 || '%') ESCAPE '\'`,
		`SELECT meta->'a'->>'b', meta #>> '{x,y}' FROM t`:                                         `SELECT pursae_jtext(meta->'a', 'b'), pursae_jtext_path(meta, '{x,y}') FROM t`,
		`SELECT * FROM o WHERE meta ? '_k' AND tags ?| $2 AND d @> $3::jsonb`:                     `SELECT * FROM o WHERE pursae_jhas(meta, '_k') AND pursae_jhas_any(tags, ?2) AND pursae_jcontains(d, json(?3))`,
		`UPDATE p SET meta = meta || $2::jsonb WHERE id = $1`:                                     `UPDATE p SET meta = pursae_jconcat(meta, json(?2)) WHERE id = ?1`,
		`UPDATE p SET meta = coalesce(meta, '{}'::jsonb) || jsonb_build_object('a', $1)`:          `UPDATE p SET meta = pursae_jconcat(coalesce(meta, json('{}')), json_object('a', ?1))`,
		`SELECT 'a' || name || 'b' FROM t`:                                                        `SELECT 'a' || name || 'b' FROM t`,
		`DELETE FROM s WHERE created_at < now() - interval '30 days'`:                             `DELETE FROM s WHERE created_at < pursae_ts_add(now(), pursae_interval('30 days'), -1)`,
		`SELECT 1 WHERE t > now() - make_interval(secs => $1)`:                                    `SELECT 1 WHERE t > pursae_ts_add(now(), pursae_make_interval('secs', ?1), -1)`,
		`SELECT now() + $2::interval`:                                                             `SELECT pursae_ts_add(now(), pursae_interval(?2), 1)`,
		`SELECT greatest(a, b), least(1, 2), string_agg(x, ','), array_agg(y) FROM t`:             `SELECT pursae_greatest(a, b), pursae_least(1, 2), group_concat(x, ','), json_group_array(y) FROM t`,
		`SELECT extract(epoch FROM now() - t), date_part('year', t) FROM x`:                       `SELECT pursae_extract('epoch', pursae_ts_diff(now(), t)), pursae_extract('year', t) FROM x`,
		`SELECT to_char(created_at AT TIME ZONE $2, 'YYYY-MM') FROM p`:                            `SELECT pursae_to_char(pursae_at_tz(created_at, ?2), 'YYYY-MM') FROM p`,
		`SELECT * FROM t WHERE name ~ '^a' AND name !~* 'b'`:                                      `SELECT * FROM t WHERE regexp('^a', name) AND NOT pursae_regexp_i(name, 'b')`,
		`INSERT INTO t (a) VALUES ($1) ON CONFLICT (a) DO UPDATE SET a = EXCLUDED.a RETURNING id`: `INSERT INTO t (a) VALUES (?1) ON CONFLICT (a) DO UPDATE SET a = EXCLUDED.a RETURNING id`,
		`SELECT count(*) FILTER (WHERE x) FROM t`:                                                 `SELECT count(*) FILTER (WHERE x) FROM t`,
	} {
		if got := Translate(pg); got != want {
			t.Errorf("Translate(%q)\n got  %q\n want %q", pg, got, want)
		}
	}
}

// The translated statements run on SQLite and give PostgreSQL's answers.
func TestTranslatedSemantics(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE t (id integer PRIMARY KEY, name text, meta jsonb, at timestamptz, tags jsonb)`); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)
	if _, err := d.Exec(ctx, `INSERT INTO t VALUES ($1, $2, $3, $4, $5)`, 1, "IŞIK Lamba", []byte(`{"n":"5","b":true,"f":1.50,"o":{"x":[1,2]}}`), at, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE t SET meta = meta || $1::jsonb WHERE id = $2`, []byte(`{"n":"6","z":null}`), 1); err != nil {
		t.Fatal(err)
	}
	var (
		n, b, f, ox, name string
		next              time.Time
		has, contains     bool
		anyHit            int
		day               string
	)
	err := d.QueryRow(ctx, `SELECT meta->>'n', meta->>'b', meta->>'f', meta->'o'->>'x', name,
			at + interval '1 month', meta ? 'z', tags @> '["b"]'::jsonb,
			(SELECT count(*) FROM t WHERE id = ANY($1::bigint[])), to_char(at AT TIME ZONE 'Europe/Istanbul', 'YYYY-MM-DD HH24:MI')
		FROM t WHERE name ILIKE $2`, []int64{1, 2}, "%ışık%").
		Scan(&n, &b, &f, &ox, &name, &next, &has, &contains, &anyHit, &day)
	if err != nil {
		t.Fatal(err)
	}
	if n != "6" || b != "true" || f != "1.50" || ox != "[1,2]" || name != "IŞIK Lamba" || !has || !contains || anyHit != 1 || day != "2026-01-31 15:00" {
		t.Errorf("got n=%q b=%q f=%q o.x=%q name=%q has=%v contains=%v any=%d day=%q", n, b, f, ox, name, has, contains, anyHit, day)
	}
	if want := time.Date(2026, 2, 28, 12, 0, 0, 0, time.UTC); !next.Equal(want) {
		t.Errorf("at + 1 month = %v, want %v (month arithmetic clamps like PostgreSQL? Go normalises to Mar 3)", next.UTC(), want)
	}
	// An interval parameter from Go (time.Duration).
	var older bool
	if err := d.QueryRow(ctx, `SELECT at < now() - $1::interval FROM t`, 24*time.Hour).Scan(&older); err != nil || !older {
		t.Errorf("interval parameter: %v %v", older, err)
	}
}

func TestArraySliceAndPercentile(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE c (code text, used_by jsonb, usage_count integer)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO c VALUES ('A', $1, 3)`, []string{"x@a", "y@a", "x@a"}); err != nil {
		t.Fatal(err)
	}
	// goo_coupon.go: drop the first use by an address; an unknown address leaves the list
	const dec = `UPDATE c SET usage_count = greatest(usage_count - 1, 0),
		used_by = coalesce(used_by[1:array_position(used_by, $2)-1] || used_by[array_position(used_by, $2)+1:], used_by)
		WHERE lower(code) = lower($1)`
	for _, step := range []struct {
		who, want string
	}{{"x@a", `["y@a", "x@a"]`}, {"nobody", `["y@a", "x@a"]`}, {"x@a", `["y@a"]`}} {
		if _, err := d.Exec(ctx, dec, "a", step.who); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := d.QueryRow(ctx, `SELECT used_by FROM c`).Scan(&got); err != nil || got != step.want {
			t.Errorf("after removing %s: %s, %v; want %s", step.who, got, err, step.want)
		}
	}
	// oauth.go: keep the 20 newest
	var kept string
	if err := d.QueryRow(ctx, `SELECT array_to_string((string_to_array('a,b,c', ','))[1:2], ',')`).Scan(&kept); err != nil || kept != "a,b" {
		t.Errorf("slice of string_to_array = %q, %v", kept, err)
	}
	// percentile_cont, as PostgreSQL: linear interpolation
	if _, err := d.Exec(ctx, `CREATE TABLE v (x real)`); err != nil {
		t.Fatal(err)
	}
	for _, x := range []float64{1, 2, 3, 4} {
		_, _ = d.Exec(ctx, `INSERT INTO v VALUES ($1)`, x)
	}
	var p75, p50 float64
	if err := d.QueryRow(ctx, `SELECT percentile_cont(0.75) WITHIN GROUP (ORDER BY x), percentile_cont(0.5) WITHIN GROUP (ORDER BY x) FROM v`).Scan(&p75, &p50); err != nil || p75 != 3.25 || p50 != 2.5 {
		t.Errorf("percentile_cont = %v, %v, %v; want 3.25, 2.5", p75, p50, err)
	}
}

func TestArraySubscript(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var first, none any
	if err := d.QueryRow(ctx, `SELECT (array_agg(x ORDER BY x DESC))[1], (array_agg(x))[9] FROM (SELECT 1 AS x UNION ALL SELECT 3) t`).Scan(&first, &none); err != nil || first != int64(3) || none != nil {
		t.Errorf("array subscripts = %v, %v, %v", first, none, err)
	}
}

// jsonb_array_elements gives jsonb values, which compare with to_jsonb(…) (privacy_sources.go removes
// a moderator id from a forum's list this way).
func TestJSONBElementsCompareAsJSON(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE f (id integer PRIMARY KEY, meta jsonb)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO f VALUES (1, $1)`, []byte(`{"mods":[5,7,"x"]}`)); err != nil {
		t.Fatal(err)
	}
	const q = `UPDATE f SET meta = jsonb_set(meta, '{mods}', (SELECT coalesce(jsonb_agg(e), '[]'::jsonb)
		FROM jsonb_array_elements(meta->'mods') e WHERE e <> to_jsonb($1::bigint)))
		WHERE jsonb_typeof(meta->'mods') = 'array' AND meta->'mods' @> jsonb_build_array($1::bigint)`
	if _, err := d.Exec(ctx, q, 5); err != nil {
		t.Fatalf("%v\n%s", err, Translate(q))
	}
	var got string
	if err := d.QueryRow(ctx, `SELECT meta->'mods' FROM f`).Scan(&got); err != nil || got != `[7,"x"]` {
		t.Errorf("mods after removing 5 = %s, %v; want [7,\"x\"]", got, err)
	}
}

// jsonb - text[] removes keys (bulgu 7, data loss before the fix: the object became 0).
func TestJSONBMinusKeys(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE m (id integer PRIMARY KEY, meta jsonb_text)`); err != nil {
		t.Fatal(err)
	}
	reset := func() {
		if _, err := d.Exec(ctx, `INSERT INTO m VALUES (1, $1) ON CONFLICT (id) DO UPDATE SET meta = EXCLUDED.meta`, []byte(`{"a":1,"b":2,"c":3,"x":"y"}`)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		sql  string
		args []any
		want string
	}{
		{`UPDATE m SET meta = meta - $1::text[] WHERE id = 1`, []any{[]string{"a", "b"}}, `{"c":3,"x":"y"}`},
		{`UPDATE m SET meta = meta - ARRAY['c'] WHERE id = 1`, nil, `{"a":1,"b":2,"x":"y"}`},
		{`UPDATE m SET meta = meta - $1::text WHERE id = 1`, []any{"x"}, `{"a":1,"b":2,"c":3}`},
		{`UPDATE m SET meta = meta - 'a' WHERE id = 1`, nil, `{"b":2,"c":3,"x":"y"}`},
		{`UPDATE m SET meta = (meta - $2::text[]) || $1::jsonb WHERE id = 1`, []any{[]byte(`{"z":1}`), []string{"a", "x"}}, `{"b":2,"c":3,"z":1}`},
		{`UPDATE m SET meta = coalesce(meta, '{}'::jsonb) - $1::text[] WHERE id = 1`, []any{[]string{"c"}}, `{"a":1,"b":2,"x":"y"}`},
	} {
		reset()
		if _, err := d.Exec(ctx, c.sql, c.args...); err != nil {
			t.Fatalf("%s: %v\n%s", c.sql, err, Translate(c.sql))
		}
		var got string
		if err := d.QueryRow(ctx, `SELECT meta FROM m WHERE id = 1`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		var g, w any
		_ = json.Unmarshal([]byte(got), &g)
		_ = json.Unmarshal([]byte(c.want), &w)
		if fmt.Sprint(g) != fmt.Sprint(w) {
			t.Errorf("%s\n got  %s\n want %s\n sql  %s", c.sql, got, c.want, Translate(c.sql))
		}
	}
	// arithmetic stays arithmetic
	var n int
	if err := d.QueryRow(ctx, `SELECT 5 - $1::int`, 2).Scan(&n); err != nil || n != 3 {
		t.Errorf("5 - 2 = %d, %v", n, err)
	}
}

// nextval for the translation groups: one new value per row, past every value in use.
func TestNextvalTranslationGroups(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO pll_languages (slug, name, locale) VALUES ('tr', 'Türkçe', 'tr_TR')`); err != nil {
		t.Logf("pll_languages: %v", err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO posts (type, status, slug, title) VALUES ('post','publish','a','A'), ('post','publish','b','B'), ('post','publish','c','C')`); err != nil {
		t.Fatal(err)
	}
	// existing groups up to 500 (another process, or before a restart)
	if _, err := d.Exec(ctx, `INSERT INTO pll_term_langs (term_id, lang, grp) VALUES (1, 'tr', 500)`); err != nil {
		t.Logf("seed row: %v", err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO pll_post_langs (post_id, lang, grp) SELECT id, 'tr', nextval('pll_translation_groups') FROM posts`); err != nil {
		t.Fatalf("%v\n%s", err, Translate(`SELECT nextval('pll_translation_groups')`))
	}
	rows, err := d.Query(ctx, `SELECT grp FROM pll_post_langs ORDER BY grp`)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for rows.Next() {
		var g int64
		_ = rows.Scan(&g)
		got = append(got, g)
	}
	if len(got) != 3 || got[0] <= 500 || got[0] == got[1] || got[1] == got[2] {
		t.Errorf("groups %v: want three distinct values past 500", got)
	}
	var one int64
	if err := d.QueryRow(ctx, `SELECT nextval('pll_translation_groups')`).Scan(&one); err != nil || one <= got[2] {
		t.Errorf("SELECT nextval = %d, %v; want past %d", one, err, got[2])
	}
}

func TestCastOnTheLeft(t *testing.T) {
	for pg, want := range map[string]string{
		`SELECT ($1::jsonb - $2::text[]) FROM t`: `SELECT (pursae_jremove(json(?1), ?2)) FROM t`,
		`SELECT '{}'::jsonb || meta FROM t`:      `SELECT pursae_jconcat(json('{}'), meta) FROM t`,
		`SELECT x::numeric(19,4) - 1 FROM t`:     `SELECT CAST(x AS REAL) - 1 FROM t`,
	} {
		if got := Translate(pg); got != want {
			t.Errorf("Translate(%q)\n got  %q\n want %q", pg, got, want)
		}
	}
}

func TestSeriesInitcapBytea(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var n, sum int
	if err := d.QueryRow(ctx, `SELECT count(*), sum(g) FROM generate_series(1, 40) g`).Scan(&n, &sum); err != nil || n != 40 || sum != 820 {
		t.Errorf("generate_series = %d, %d, %v", n, sum, err)
	}
	var s string
	if err := d.QueryRow(ctx, `SELECT 'bulk-' || g FROM generate_series(1, 9, 4) AS g ORDER BY g DESC LIMIT 1`).Scan(&s); err != nil || s != "bulk-9" {
		t.Errorf("generate_series with a step = %q, %v", s, err)
	}
	if err := d.QueryRow(ctx, `SELECT initcap('hELLO wORLD-çağrı')`).Scan(&s); err != nil || s != "Hello World-Çağrı" {
		t.Errorf("initcap = %q, %v", s, err)
	}
	var b []byte
	var typ string
	if err := d.QueryRow(ctx, `SELECT ''::bytea, typeof(''::bytea)`).Scan(&b, &typ); err != nil || len(b) != 0 || typ != "blob" {
		t.Errorf("''::bytea = %q (%s), %v", b, typ, err)
	}
}

func TestOrderByNullsAsPostgres(t *testing.T) {
	for pg, want := range map[string]string{
		`SELECT a FROM t ORDER BY array_position(ARRAY['x','y'], a), name`: `SELECT a FROM t ORDER BY pursae_array_position(json_array('x','y'), a) NULLS LAST, name COLLATE pursae_text NULLS LAST`,
		`SELECT a FROM t ORDER BY b DESC, c ASC NULLS FIRST LIMIT 3`:       `SELECT a FROM t ORDER BY b DESC NULLS FIRST, c ASC NULLS FIRST LIMIT 3`,
		`SELECT row_number() OVER (PARTITION BY a ORDER BY b DESC) FROM t`: `SELECT row_number() OVER (PARTITION BY a ORDER BY b DESC NULLS FIRST) FROM t`,
		// id is never NULL (TestIDColumnsNotNull): no clause, so an index on (…, id DESC) still serves
		`SELECT a FROM t ORDER BY b DESC, id DESC, t.id`: `SELECT a FROM t ORDER BY b DESC NULLS FIRST, id DESC, t.id`,
	} {
		if got := Translate(pg); got != want {
			t.Errorf("Translate(%q)\n got  %q\n want %q", pg, got, want)
		}
	}
}

// A list sorted by a name follows PostgreSQL's locale order, not SQLite's bytes: lower case does not go
// behind every capital, and Ç, Ş, Ü stand next to C, S, U instead of after z. Other items keep SQLite's
// comparison (an index on a date still serves the order).
func TestOrderByNameCollation(t *testing.T) {
	for pg, want := range map[string]string{
		`SELECT a FROM t ORDER BY title`:                          `SELECT a FROM t ORDER BY title COLLATE pursae_text NULLS LAST`,
		`SELECT a FROM t ORDER BY lower(p.title) DESC, id`:        `SELECT a FROM t ORDER BY pursae_lower(p.title) COLLATE pursae_text DESC NULLS FIRST, id`,
		`SELECT a FROM t ORDER BY u.display_name ASC NULLS FIRST`: `SELECT a FROM t ORDER BY u.display_name COLLATE pursae_text ASC NULLS FIRST`,
		`SELECT a FROM t ORDER BY name COLLATE "C"`:               `SELECT a FROM t ORDER BY name COLLATE BINARY NULLS LAST`,
		`SELECT a FROM t ORDER BY created_at DESC, lower(a) || b`: `SELECT a FROM t ORDER BY created_at DESC NULLS FIRST, pursae_lower(a) || b NULLS LAST`,
	} {
		if got := Translate(pg); got != want {
			t.Errorf("Translate(%q)\n got  %q\n want %q", pg, got, want)
		}
	}
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE fruit (name text)`); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Zeytin", "şeftali", "Elma", "Üzüm", "armut", "Çilek", "incir"} {
		if _, err := d.Exec(ctx, `INSERT INTO fruit (name) VALUES ($1)`, n); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{`SELECT name FROM fruit ORDER BY name`, `SELECT name FROM fruit ORDER BY lower(name)`} {
		rows, err := d.Query(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var n string
			_ = rows.Scan(&n)
			got = append(got, n)
		}
		rows.Close()
		if want := "armut Çilek Elma incir şeftali Üzüm Zeytin"; strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %s", q, got, want)
		}
	}
}

// isIDColumn leaves the NULL placement of an id column alone; that holds only while no table has an
// id column that can be NULL.
func TestIDColumnsNotNull(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	rows, err := d.pool.QueryContext(ctx, `SELECT m.name FROM sqlite_schema m, pragma_table_info(m.name) p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.name NOT LIKE 'posts_fts%' AND p.name = 'id'
		AND p."notnull" = 0 AND NOT (p.pk = 1 AND upper(p.type) = 'INTEGER')`) // NOTNULL is an SQLite keyword
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s.id may be NULL; the translator's isIDColumn assumes no id column can", table)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// meta || '{"k":true}' is a jsonb merge, as PostgreSQL types it by the column (goocommerce.go anonymizes
// orders this way); text concatenation would corrupt the object.
func TestJSONBMergeUntyped(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO goo_orders (type, status, meta) VALUES ('shop_order', 'completed', '{"a":1}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE goo_orders SET meta = meta || '{"_anonymized":true}' WHERE type = 'shop_order' AND NOT (meta ? '_anonymized')`); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := d.QueryRow(ctx, `SELECT meta FROM goo_orders`).Scan(&got); err != nil || got != `{"a": 1, "_anonymized": true}` {
		t.Errorf("meta = %s, %v", got, err)
	}
	if s := Translate(`SELECT '[' || name || ']', name || '{x' FROM t`); s != `SELECT '[' || name || ']', name || '{x' FROM t` {
		t.Errorf("text concatenation changed: %s", s)
	}
}

// jsonColumns names exactly the columns that are JSON in every table.
func TestJSONColumnsMatchSchema(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	rows, err := d.pool.QueryContext(ctx, `SELECT p.name, min(lower(p.type) LIKE 'json%') FROM sqlite_schema m, pragma_table_info(m.name) p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.name NOT LIKE 'posts_fts%' GROUP BY p.name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var allJSON bool
		if err := rows.Scan(&name, &allJSON); err != nil {
			t.Fatal(err)
		}
		if allJSON != jsonColumns[name] {
			t.Errorf("column %s: JSON in every table %v, jsonColumns %v", name, allJSON, jsonColumns[name])
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestEpochOfTimestampDifference(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var secs float64
	if err := d.QueryRow(ctx, `SELECT extract(epoch FROM $1::timestamptz - $2::timestamptz)`, time.Date(2026, 1, 2, 0, 0, 30, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).Scan(&secs); err != nil || secs != 86430 {
		t.Errorf("epoch of a difference = %v, %v; want 86430", secs, err)
	}
	if err := d.QueryRow(ctx, `SELECT extract(epoch FROM now() + interval '1 day' - now())`).Scan(&secs); err != nil || secs < 86399 || secs > 86401 {
		t.Errorf("epoch of now() + 1 day - now() = %v, %v", secs, err)
	}
}

func TestSetReturningInParenthesisedSelect(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var n int
	q := `SELECT count(*) FROM (SELECT 1 AS id UNION ALL SELECT 2 UNION ALL SELECT 3) p WHERE p.id IN (SELECT (jsonb_array_elements_text(CASE WHEN jsonb_typeof($1::jsonb) = 'array' THEN $1::jsonb ELSE '[]'::jsonb END))::bigint)`
	if err := d.QueryRow(ctx, q, []byte(`["1","3"]`)).Scan(&n); err != nil || n != 2 {
		t.Errorf("count = %d, %v\n%s", n, err, Translate(q))
	}
}

func TestLikeEscapesWithBackslash(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var n int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM (SELECT '50% off' AS t UNION ALL SELECT '50 off' UNION ALL SELECT 'a_b' UNION ALL SELECT 'ab') x WHERE t LIKE $1`, `%\%%`).Scan(&n); err != nil || n != 1 {
		t.Errorf("LIKE '%%\\%%%%' matched %d, %v; want 1", n, err)
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM (SELECT 'a_b' AS t UNION ALL SELECT 'axb') x WHERE t ILIKE 'A\_B'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("ILIKE 'A\\_B' matched %d, %v; want 1", n, err)
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM (SELECT 'Hello' AS t) x WHERE t LIKE 'hello'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("LIKE is case sensitive in PostgreSQL: matched %d, %v", n, err)
	}
}

func TestArrayLiteralsAndSessionFunctions(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var n int
	// goo_admin.go: o.status = ANY($1 || '{refunded}'::text[])
	q := `SELECT count(*) FROM (SELECT 'completed' AS s UNION ALL SELECT 'refunded' UNION ALL SELECT 'pending') o WHERE o.s = ANY($1 || '{refunded}'::text[])`
	if err := d.QueryRow(ctx, q, []string{"completed", "processing"}).Scan(&n); err != nil || n != 2 {
		t.Errorf("ANY($1 || '{refunded}'::text[]) matched %d, %v\n%s", n, err, Translate(q))
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM (SELECT 'email' AS k UNION ALL SELECT 'x') kv WHERE lower(kv.k) = ANY('{email,"e mail",your-email}'::text[])`).Scan(&n); err != nil || n != 1 {
		t.Errorf("ANY('{…}'::text[]) matched %d, %v", n, err)
	}
	var v string
	if err := d.QueryRow(ctx, `SELECT set_config('statement_timeout', $1, true)`, "5000").Scan(&v); err != nil || v != "5000" {
		t.Errorf("set_config = %q, %v", v, err)
	}
	var ok1, ok2 bool
	if err := d.QueryRow(ctx, `SELECT pg_input_is_valid('{"a":1}', 'jsonb'), pg_input_is_valid('{a', 'jsonb')`).Scan(&ok1, &ok2); err != nil || !ok1 || ok2 {
		t.Errorf("pg_input_is_valid = %v, %v, %v", ok1, ok2, err)
	}
}

// gooSaveOrderTx: (meta minus a key) || CASE … jsonb … END is a jsonb merge (it corrupted order item
// meta as text concatenation).
func TestJSONBMergeOfGroupsAndCase(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE it (id integer PRIMARY KEY, meta jsonb_text)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO it VALUES (1, '{"_reduced_stock":2,"x":1}')`); err != nil {
		t.Fatal(err)
	}
	q := `UPDATE it SET meta = CASE WHEN $2 THEN ($1::jsonb - '_reduced_stock') || CASE WHEN it.meta->'_reduced_stock' IS NOT NULL
		THEN jsonb_build_object('_reduced_stock', it.meta->'_reduced_stock') ELSE '{}'::jsonb END ELSE $1::jsonb END WHERE id = 1 RETURNING meta->'_reduced_stock'`
	var rs string
	if err := d.QueryRow(ctx, q, []byte(`{"y":2,"_reduced_stock":9}`), true).Scan(&rs); err != nil || rs != "2" {
		t.Fatalf("RETURNING = %q, %v\n%s", rs, err, Translate(q))
	}
	var got string
	_ = d.QueryRow(ctx, `SELECT meta FROM it`).Scan(&got)
	if got != `{"y": 2, "_reduced_stock": 2}` {
		t.Errorf("meta = %s", got)
	}
}

func TestDateArithmetic(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	var in, out string
	var days int
	if err := d.QueryRow(ctx, `SELECT $1::date + 7, $1::date - 1, '2026-12-31'::date - '2026-12-01'::date`, "2026-12-28").Scan(&in, &out, &days); err != nil ||
		in != "2027-01-04" || out != "2026-12-27" || days != 30 {
		t.Errorf("date arithmetic = %q, %q, %d, %v", in, out, days, err)
	}
	var n int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM (SELECT '2026-12-10' AS expires) g WHERE expires >= $1::date AND expires <= $1::date + 7`, "2026-12-04").Scan(&n); err != nil || n != 1 {
		t.Errorf("expires within a week: %d, %v", n, err)
	}
}

func TestEpochOfParenthesisedDifference(t *testing.T) {
	d := openTest(t)
	var h float64
	if err := d.QueryRow(context.Background(), `SELECT extract(epoch FROM (now() + interval '2 hours' - now())) / 3600`).Scan(&h); err != nil || h < 1.99 || h > 2.01 {
		t.Errorf("hours = %v, %v", h, err)
	}
}

func TestEpochOfNegativeInterval(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 1, 0, 5, 0, 0, time.UTC)

	var secs float64
	if err := d.QueryRow(ctx, `SELECT extract(epoch FROM $1::timestamptz - $2::timestamptz)`, t1, t2).Scan(&secs); err != nil || secs != -300 {
		t.Errorf("epoch of negative diff = %v, %v; want -300", secs, err)
	}
	if err := d.QueryRow(ctx, `SELECT greatest(extract(epoch FROM $1::timestamptz - $2::timestamptz), 0)`, t1, t2).Scan(&secs); err != nil || secs != 0 {
		t.Errorf("greatest(epoch of negative diff, 0) = %v, %v; want 0", secs, err)
	}
	if err := d.QueryRow(ctx, `SELECT extract(epoch FROM interval '-5 minutes')`).Scan(&secs); err != nil || secs != -300 {
		t.Errorf("epoch of interval '-5 minutes' = %v, %v; want -300", secs, err)
	}
	if err := d.QueryRow(ctx, `SELECT extract(epoch FROM interval '-00:05:30')`).Scan(&secs); err != nil || secs != -330 {
		t.Errorf("epoch of interval '-00:05:30' = %v, %v; want -330", secs, err)
	}
	var year int64
	if err := d.QueryRow(ctx, `SELECT extract(year FROM '2026-01-01'::timestamptz)`).Scan(&year); err != nil || year != 2026 {
		t.Errorf("year of timestamp = %v, %v; want 2026", year, err)
	}
	if err := d.QueryRow(ctx, `SELECT extract(epoch FROM '2026-01-01T02:00:00+02:00'::timestamptz)`).Scan(&secs); err != nil || secs != float64(t1.Unix()) {
		t.Errorf("epoch of timestamp with offset = %v, %v; want %v", secs, err, float64(t1.Unix()))
	}
}

// Do not use t.Parallel(): mutates the process-global time.Local.
func TestDateArithmeticNonUTCLocalZone(t *testing.T) {
	orig := time.Local
	time.Local = time.FixedZone("EDT", -4*3600)
	t.Cleanup(func() { time.Local = orig })

	d := openTest(t)
	ctx := context.Background()

	var plus7, minus2 string
	var diffDays, diffSameUTCDay int
	if err := d.QueryRow(ctx, `SELECT $1::date + 7, $1::date - 2, $2::date - $3::date`, "2026-12-28", "2026-12-31", "2026-12-01").Scan(&plus7, &minus2, &diffDays); err != nil ||
		plus7 != "2027-01-04" || minus2 != "2026-12-26" || diffDays != 30 {
		t.Errorf("date arithmetic in EDT = %q, %q, %d, %v; want 2027-01-04, 2026-12-26, 30", plus7, minus2, diffDays, err)
	}
	if err := d.QueryRow(ctx, `SELECT $1::date - $2::date`, "2026-12-31 05:00:00", "2026-12-31 01:00:00").Scan(&diffSameUTCDay); err != nil || diffSameUTCDay != 0 {
		t.Errorf("same-UTC-day date diff in EDT = %d, %v; want 0", diffSameUTCDay, err)
	}
}

// O-31: NULL arrays in ANY/ALL, bigint array literals, quoted "NULL" elements and E'…' literals keep
// PostgreSQL's meaning.
func TestTranslateNullsAndLiterals(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE t (id integer PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO t VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	var n int
	// NOT (id = ANY(NULL)) is NULL in PostgreSQL: the row is not counted.
	if err := d.QueryRow(ctx, `SELECT count(*) FROM t WHERE NOT (id = ANY($1::bigint[]))`, nil).Scan(&n); err != nil || n != 0 {
		t.Errorf("NOT (id = ANY(NULL)) counted %d, %v\n%s", n, err, Translate(`SELECT count(*) FROM t WHERE NOT (id = ANY($1::bigint[]))`))
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM t WHERE id <> ALL($1::bigint[])`, nil).Scan(&n); err != nil || n != 0 {
		t.Errorf("id <> ALL(NULL) counted %d, %v", n, err)
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM t WHERE NOT (id = ANY($1::bigint[]))`, []int64{2}).Scan(&n); err != nil || n != 1 {
		t.Errorf("NOT (id = ANY({2})) counted %d, %v", n, err)
	}
	// bigint elements keep every digit; a quoted "NULL" is a string
	if got, ok := pgArrayLiteral(`'{9007199254740993,1}'`, "bigint"); !ok || got != `[9007199254740993,1]` {
		t.Errorf("bigint array literal = %s", got)
	}
	if got, ok := pgArrayLiteral(`'{"NULL",NULL}'`, "text"); !ok || got != `["NULL",null]` {
		t.Errorf("text array literal = %s", got)
	}
	var s string
	if err := d.QueryRow(ctx, `SELECT E'a\nb\'c\\d\x41\101ç'`).Scan(&s); err != nil || s != "a\nb'c\\dAAç" {
		t.Errorf("E'…' = %q, %v\n%s", s, err, Translate(`SELECT E'a\nb\'c\\d\x41\101ç'`))
	}
}

// The translation cache stays bounded however many distinct statements go through it (H-19.1).
func TestTranslateCacheBounded(t *testing.T) {
	for i := 0; i < translatedMax+100; i++ {
		Translate(fmt.Sprintf("SELECT %d", i))
	}
	n := 0
	translated.Range(func(_, _ any) bool { n++; return true })
	if n > translatedMax {
		t.Errorf("cache holds %d statements, cap %d", n, translatedMax)
	}
}
