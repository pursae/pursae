package sqlite

import (
	"context"
	"testing"
	"time"
)

func TestTranslate(t *testing.T) {
	for pg, want := range map[string]string{
		`SELECT id FROM posts WHERE id = $1 AND type = $2`:                                        `SELECT id FROM posts WHERE id = ?1 AND type = ?2`,
		`SELECT '$1', "a::b" FROM t -- $2 ::int`:                                                  `SELECT '$1', "a::b" FROM t -- $2 ::int`,
		`SELECT sum(total)::float8, (meta->>'n')::int, x::text FROM t`:                            `SELECT CAST(pursae_dec_sum(total) AS REAL), CAST((pursae_jtext(meta, 'n')) AS INTEGER), CAST(x AS TEXT) FROM t`,
		`SELECT p.price::numeric(19,4) FROM p`:                                                    `SELECT CAST(p.price AS REAL) FROM p`,
		`SELECT * FROM t WHERE id = ANY($1::bigint[])`:                                            `SELECT * FROM t WHERE id IN (SELECT value FROM json_each(?1))`,
		`SELECT * FROM t WHERE id <> ALL($1)`:                                                     `SELECT * FROM t WHERE id NOT IN (SELECT value FROM json_each(?1))`,
		`SELECT * FROM t WHERE s = ANY(ARRAY['a', 'b'])`:                                          `SELECT * FROM t WHERE s IN ('a', 'b')`,
		`SELECT id FROM jobs WHERE run_at <= now() ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`:    `SELECT id FROM jobs WHERE run_at <= now() ORDER BY id LIMIT 1 `,
		`SELECT 1 FROM t FOR UPDATE OF t`:                                                         `SELECT 1 FROM t `,
		`SELECT a IS DISTINCT FROM b, c IS NOT DISTINCT FROM d`:                                   `SELECT a IS NOT b, c IS d`,
		`UPDATE t SET at = CURRENT_TIMESTAMP`:                                                     `UPDATE t SET at = now()`,
		`SELECT * FROM u WHERE email ILIKE $1`:                                                    `SELECT * FROM u WHERE pursae_fold(email) LIKE pursae_fold(?1)`,
		`SELECT * FROM u WHERE name NOT ILIKE '%' || $1 || '%'`:                                   `SELECT * FROM u WHERE pursae_fold(name) NOT LIKE pursae_fold('%' || ?1 || '%')`,
		`SELECT meta->'a'->>'b', meta #>> '{x,y}' FROM t`:                                         `SELECT pursae_jtext(meta->'a', 'b'), pursae_jtext_path(meta, '{x,y}') FROM t`,
		`SELECT * FROM o WHERE meta ? '_k' AND tags ?| $2 AND d @> $3::jsonb`:                     `SELECT * FROM o WHERE pursae_jhas(meta, '_k') AND pursae_jhas_any(tags, ?2) AND pursae_jcontains(d, ?3)`,
		`UPDATE p SET meta = meta || $2::jsonb WHERE id = $1`:                                     `UPDATE p SET meta = pursae_jconcat(meta, ?2) WHERE id = ?1`,
		`UPDATE p SET meta = coalesce(meta, '{}'::jsonb) || jsonb_build_object('a', $1)`:          `UPDATE p SET meta = pursae_jconcat(coalesce(meta, '{}'), json_object('a', ?1))`,
		`SELECT 'a' || name || 'b' FROM t`:                                                        `SELECT 'a' || name || 'b' FROM t`,
		`DELETE FROM s WHERE created_at < now() - interval '30 days'`:                             `DELETE FROM s WHERE created_at < pursae_ts_add(now(), pursae_interval('30 days'), -1)`,
		`SELECT 1 WHERE t > now() - make_interval(secs => $1)`:                                    `SELECT 1 WHERE t > pursae_ts_add(now(), pursae_make_interval('secs', ?1), -1)`,
		`SELECT now() + $2::interval`:                                                             `SELECT pursae_ts_add(now(), pursae_interval(?2), 1)`,
		`SELECT greatest(a, b), least(1, 2), string_agg(x, ','), array_agg(y) FROM t`:             `SELECT pursae_greatest(a, b), pursae_least(1, 2), group_concat(x, ','), json_group_array(y) FROM t`,
		`SELECT extract(epoch FROM now() - t), date_part('year', t) FROM x`:                       `SELECT pursae_extract('epoch', now() - t), pursae_extract('year', t) FROM x`,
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
	}{{"x@a", `["y@a","x@a"]`}, {"nobody", `["y@a","x@a"]`}, {"x@a", `["y@a"]`}} {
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
