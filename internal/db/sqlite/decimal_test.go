package sqlite

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// Amounts go in as Go float64 (or text) and come back exactly, in their shortest form, from a
// numeric(19,4) column with NUMERIC affinity, and sort as numbers.
func TestNumericRoundTrip(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE m (id integer PRIMARY KEY, price numeric(19,4))`); err != nil {
		t.Fatal(err)
	}
	vals := []float64{0, 0.0001, 0.1, 19.99, 100, 1234567.8901, 99999999999.9999, -0.5, -12345.6789, 0.3, 1e-4 * 7}
	for i, v := range vals {
		if _, err := d.Exec(ctx, `INSERT INTO m VALUES ($1, $2)`, i, v); err != nil {
			t.Fatal(err)
		}
	}
	// text in, as PostgreSQL clients may send it
	if _, err := d.Exec(ctx, `INSERT INTO m VALUES (100, $1)`, "19.9900"); err != nil {
		t.Fatal(err)
	}
	for i, v := range vals {
		var got float64
		var text string
		if err := d.QueryRow(ctx, `SELECT price, price FROM m WHERE id = $1`, i).Scan(&got, &text); err != nil {
			t.Fatal(err)
		}
		if got != v || text != strconv.FormatFloat(v, 'f', -1, 64) && text != strconv.FormatFloat(v, 'g', -1, 64) {
			t.Errorf("%v came back as %v / %q", v, got, text)
		}
	}
	var f float64
	if err := d.QueryRow(ctx, `SELECT price FROM m WHERE id = 100`).Scan(&f); err != nil || f != 19.99 {
		t.Errorf("'19.9900' came back as %v, %v", f, err)
	}
	// numbers, not text: 100 sorts after 19.99, and compares with a parameter numerically
	var top float64
	if err := d.QueryRow(ctx, `SELECT price FROM m WHERE price < $1 ORDER BY price DESC LIMIT 1`, 1000).Scan(&top); err != nil || top != 100 {
		t.Errorf("largest price under 1000 = %v, %v", top, err)
	}
}

// sum and avg over a numeric column are exact decimals, as PostgreSQL's: many 4-decimal amounts
// whose float64 sum drifts.
func TestDecimalAggregates(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `CREATE TABLE o (id integer PRIMARY KEY, total numeric(19,4), qty integer)`); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1, 2))
	want := int64(0) // in ten-thousandths
	var floatSum float64
	for i := 0; i < 5000; i++ {
		units := r.Int64N(10_000_000) // up to 999.9999
		v, _ := strconv.ParseFloat(fmt.Sprintf("%d.%04d", units/10000, units%10000), 64)
		want += units
		floatSum += v
		if _, err := d.Exec(ctx, `INSERT INTO o VALUES ($1, $2, $3)`, i, v, 2); err != nil {
			t.Fatal(err)
		}
	}
	exact, _ := strconv.ParseFloat(fmt.Sprintf("%d.%04d", want/10000, want%10000), 64)
	var sum, avg, sumQty float64
	var n int
	if err := d.QueryRow(ctx, `SELECT sum(total)::float8, avg(o.total), sum(qty), count(*) FROM o`).Scan(&sum, &avg, &sumQty, &n); err != nil {
		t.Fatal(err)
	}
	if sum != exact {
		t.Errorf("sum(total) = %v, exact %v (float64 running sum %v)", sum, exact, floatSum)
	}
	if math.Abs(avg-exact/float64(n)) > 1e-9 {
		t.Errorf("avg(total) = %v, want %v", avg, exact/float64(n))
	}
	if sumQty != 10000 {
		t.Errorf("sum(qty) = %v", sumQty)
	}
	// The case binary floating point gets wrong even with SQLite's compensated sum: the doubles nearest
	// 0.1, 0.2 and -0.3 add up to 2.8e-17, the amounts to 0. PostgreSQL's numeric says 0.
	if _, err := d.Exec(ctx, `CREATE TABLE z (amount numeric(19,4))`); err != nil {
		t.Fatal(err)
	}
	for _, v := range []float64{0.1, 0.2, -0.3} {
		if _, err := d.Exec(ctx, `INSERT INTO z VALUES ($1)`, v); err != nil {
			t.Fatal(err)
		}
	}
	var zero float64
	if err := d.QueryRow(ctx, `SELECT sum(amount) FROM z`).Scan(&zero); err != nil || zero != 0 {
		t.Errorf("sum(0.1, 0.2, -0.3) = %v, %v; want exactly 0", zero, err)
	}
	// no rows: NULL, as in PostgreSQL; a sum stays sortable
	var none *float64
	if err := d.QueryRow(ctx, `SELECT sum(total) FROM o WHERE id < 0`).Scan(&none); err != nil || none != nil {
		t.Errorf("sum over no rows = %v, %v", none, err)
	}
	rows, err := d.Query(ctx, `SELECT id % 3, sum(total) FROM o GROUP BY 1 ORDER BY sum(total) DESC`)
	if err != nil {
		t.Fatal(err)
	}
	prev := math.Inf(1)
	for rows.Next() {
		var g int
		var s float64
		if err := rows.Scan(&g, &s); err != nil {
			t.Fatal(err)
		}
		if s > prev {
			t.Errorf("ORDER BY sum(total) DESC out of order: %v after %v", s, prev)
		}
		prev = s
	}
	if !strings.Contains(Translate(`SELECT sum(-r.total) FROM r`), "pursae_dec_sum") || strings.Contains(Translate(`SELECT sum(views) FROM p`), "pursae_dec") {
		t.Error("routing: sum over a numeric expression must be decimal, over another column not")
	}
}

// numericColumns names exactly the numeric columns of the SQLite schema.
func TestNumericColumnsMatchSchema(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	rows, err := d.pool.QueryContext(ctx, `SELECT DISTINCT p.name FROM sqlite_schema m, pragma_table_info(m.name) p
		WHERE m.type = 'table' AND lower(p.type) LIKE 'numeric%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got[n] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for n := range got {
		if !numericColumns[n] {
			t.Errorf("numeric column %s is missing from numericColumns", n)
		}
	}
	for n := range numericColumns {
		if !got[n] {
			t.Errorf("numericColumns lists %s, which is no numeric column", n)
		}
	}
}

// The same amounts give the same sum and avg on SQLite as on PostgreSQL's numeric (to the float8 both
// return). Skipped without PURSAE_TEST_ADMIN_DB.
func TestDecimalAggregatesMatchPostgres(t *testing.T) {
	pool := pgMigrated(t)
	d := openTest(t)
	ctx := context.Background()
	const ddl = `CREATE TABLE money_check (id bigint PRIMARY KEY, total numeric(19,4) NOT NULL, grp int NOT NULL)`
	if _, err := pool.Exec(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(7, 11))
	vals := []float64{0.1, 0.2, -0.3, 99999999999.9999, -99999999999.9998, 0.0001}
	for range 3000 {
		units := r.Int64N(2_000_000_000) - 1_000_000_000 // ±99999.9999
		v, _ := strconv.ParseFloat(fmt.Sprintf("%.4f", float64(units)/10000), 64)
		vals = append(vals, v)
	}
	for i, v := range vals {
		if _, err := pool.Exec(ctx, `INSERT INTO money_check VALUES ($1, $2, $3)`, i, v, i%7); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(ctx, `INSERT INTO money_check VALUES ($1, $2, $3)`, i, v, i%7); err != nil {
			t.Fatal(err)
		}
	}
	const q = `SELECT grp, coalesce(sum(total), 0)::float8, avg(total)::float8 FROM money_check GROUP BY grp
		UNION ALL SELECT -1, sum(total)::float8, avg(total)::float8 FROM money_check ORDER BY 1`
	type row struct {
		g        int
		sum, avg float64
	}
	read := func(rows interface {
		Next() bool
		Scan(...any) error
		Err() error
	}) []row {
		var out []row
		for rows.Next() {
			var x row
			if err := rows.Scan(&x.g, &x.sum, &x.avg); err != nil {
				t.Fatal(err)
			}
			out = append(out, x)
		}
		return out
	}
	pr, err := pool.Query(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	pg := read(pr)
	pr.Close()
	lr, err := d.Query(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	lite := read(lr)
	lr.Close()
	if len(pg) != len(lite) || len(pg) != 8 {
		t.Fatalf("PostgreSQL %d rows, SQLite %d", len(pg), len(lite))
	}
	for i := range pg {
		if pg[i] != lite[i] {
			t.Errorf("group %d: PostgreSQL sum %v avg %v, SQLite sum %v avg %v", pg[i].g, pg[i].sum, pg[i].avg, lite[i].sum, lite[i].avg)
		}
	}
}

// A numeric(19,4) column keeps 4 decimals whatever SQL arithmetic writes into it, as PostgreSQL does
// (the *_numeric_scale triggers of the schema).
func TestNumericScaleOnWrite(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO goo_gift_cards (code, balance, initial) VALUES ('GC-1', 0.1, 0.1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE goo_gift_cards SET balance = greatest(balance + $1::numeric, 0) WHERE code = 'GC-1'`, 0.2); err != nil {
		t.Fatal(err)
	}
	var b float64
	if err := d.QueryRow(ctx, `SELECT balance FROM goo_gift_cards WHERE code = 'GC-1'`).Scan(&b); err != nil || b != 0.3 {
		t.Errorf("0.1 + 0.2 stored as %v, %v; want 0.3", b, err)
	}
	if _, err := d.Exec(ctx, `UPDATE goo_gift_cards SET balance = 12.345678 WHERE code = 'GC-1'`); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(ctx, `SELECT balance FROM goo_gift_cards WHERE code = 'GC-1'`).Scan(&b); err != nil || b != 12.3457 {
		t.Errorf("12.345678 stored as %v, %v; want 12.3457", b, err)
	}
}
