package sqlite

import (
	"database/sql/driver"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	sqlite "modernc.org/sqlite"
)

// Money (plan §3 Aşama 3.1, decided 2026-12-04): numeric columns keep NUMERIC affinity, so each
// value is stored as SQLite's REAL (or INTEGER) and compares and sorts as a number; a numeric(19,4)
// amount of the sizes Pursae handles comes back exactly in its shortest form, as Go carries it
// (float64). Aggregates over them are where binary floating point would drift, so sum, avg and total
// over a numeric column go to these decimal aggregates instead (the translator routes them,
// numericColumns): each value counts with its shortest decimal form, exactly, as PostgreSQL's
// numeric sum does, and the result comes back as PostgreSQL's sum(x)::float8 would.

// numericColumns are the names of the numeric columns of the schema (any table). A sum, avg or
// total whose argument mentions one is decimal. TestNumericColumnsMatchSchema keeps the list true.
var numericColumns = map[string]bool{
	"amount": true, "average_rating": true, "balance": true, "cart_tax": true, "cost": true, "discount_tax": true,
	"discount_total": true, "initial": true, "max_price": true, "maximum_amount": true, "min_price": true,
	"minimum_amount": true, "price": true, "price_at_add": true, "quantity": true, "rate": true, "recurring_tax": true,
	"recurring_total": true, "regular_price": true, "sale_price": true, "shipping_tax": true, "shipping_total": true,
	"subtotal": true, "subtotal_tax": true, "total": true, "total_tax": true,
}

func init() {
	for name, disc := range map[string]bool{"pursae_percentile_cont": false, "pursae_percentile_disc": true} {
		disc := disc
		sqlite.MustRegisterFunction(name, &sqlite.FunctionImpl{
			NArgs:         2,
			Deterministic: true,
			MakeAggregate: func(sqlite.FunctionContext) (sqlite.AggregateFunction, error) {
				return &percentile{disc: disc}, nil
			},
		})
	}
	for name, kind := range map[string]string{"pursae_dec_sum": "sum", "pursae_dec_avg": "avg", "pursae_dec_total": "total"} {
		kind := kind
		sqlite.MustRegisterFunction(name, &sqlite.FunctionImpl{
			NArgs:         1,
			Deterministic: true,
			MakeAggregate: func(sqlite.FunctionContext) (sqlite.AggregateFunction, error) {
				return &decAgg{kind: kind, sum: new(big.Rat), allInt: true}, nil
			},
		})
	}
}

type decAgg struct {
	kind   string
	sum    *big.Rat
	n      int64
	allInt bool
}

// decimalOf is v as an exact decimal: an integer as is, a REAL by its shortest decimal form (the
// digits Go wrote), text as written.
func decimalOf(v driver.Value) (*big.Rat, bool, error) {
	var s string
	isInt := false
	switch x := v.(type) {
	case nil:
		return nil, false, nil
	case int64:
		return new(big.Rat).SetInt64(x), true, nil
	case float64:
		s = strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		s = strings.TrimSpace(x)
	case []byte:
		s = strings.TrimSpace(string(x))
	case bool:
		if x {
			return big.NewRat(1, 1), true, nil
		}
		return new(big.Rat), true, nil
	default:
		return nil, false, fmt.Errorf("decimal: cannot add %T", v)
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, false, fmt.Errorf("decimal: %q is not a number", s)
	}
	return r, isInt, nil
}

func (a *decAgg) Step(_ *sqlite.FunctionContext, args []driver.Value) error {
	r, isInt, err := decimalOf(args[0])
	if err != nil || r == nil {
		return err
	}
	a.sum.Add(a.sum, r)
	a.n++
	a.allInt = a.allInt && isInt
	return nil
}

func (a *decAgg) WindowInverse(_ *sqlite.FunctionContext, args []driver.Value) error {
	r, _, err := decimalOf(args[0])
	if err != nil || r == nil {
		return err
	}
	a.sum.Sub(a.sum, r)
	a.n--
	return nil
}

func (a *decAgg) WindowValue(*sqlite.FunctionContext) (driver.Value, error) {
	switch a.kind {
	case "sum":
		if a.n == 0 {
			return nil, nil // PostgreSQL: the sum of no rows is NULL
		}
		if a.allInt && a.sum.IsInt() && a.sum.Num().IsInt64() {
			return a.sum.Num().Int64(), nil
		}
		f, _ := a.sum.Float64()
		return f, nil
	case "avg":
		if a.n == 0 {
			return nil, nil
		}
		f, _ := new(big.Rat).Quo(a.sum, new(big.Rat).SetInt64(a.n)).Float64()
		return f, nil
	default: // total: SQLite's, never NULL
		f, _ := a.sum.Float64()
		return f, nil
	}
}

func (a *decAgg) Final(*sqlite.FunctionContext) {}

// mentionsNumeric reports whether the tokens name a numeric column (bare or qualified).
func mentionsNumeric(toks []token) bool {
	for i, t := range toks {
		if t.kind != tIdent || !numericColumns[strings.ToLower(t.text)] {
			continue
		}
		if n := next(toks, i+1); n < len(toks) && toks[n].is(tPunct, "(") {
			continue // a function of that name
		}
		return true
	}
	return false
}

// decimalAggregates routes sum/avg/total over a numeric column to the decimal aggregates.
func decimalAggregates(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind != tIdent {
			continue
		}
		var to string
		switch strings.ToLower(t.text) {
		case "sum":
			to = "pursae_dec_sum"
		case "avg":
			to = "pursae_dec_avg"
		case "total":
			to = "pursae_dec_total"
		default:
			continue
		}
		o := next(toks, i+1)
		if o >= len(toks) || !toks[o].is(tPunct, "(") {
			continue
		}
		if p := prev(toks, i); p >= 0 && toks[p].is(tPunct, ".") {
			continue // a column named total, not the function
		}
		c := matchClose(toks, o)
		if c < 0 || !mentionsNumeric(toks[o+1:c]) {
			continue
		}
		toks[i] = ident(to)
	}
	return toks
}

// percentile is PostgreSQL's percentile_cont / percentile_disc (fraction from the first row's
// second argument; NULL values are left out).
type percentile struct {
	disc bool
	frac float64
	vals []float64
}

func (p *percentile) Step(_ *sqlite.FunctionContext, args []driver.Value) error {
	if args[0] == nil {
		return nil
	}
	v, err := toFloat(args[0])
	if err != nil {
		return err
	}
	if f, err := toFloat(args[1]); err == nil {
		p.frac = f
	}
	p.vals = append(p.vals, v)
	return nil
}

func (p *percentile) WindowInverse(*sqlite.FunctionContext, []driver.Value) error {
	return fmt.Errorf("percentile_cont: not a window function")
}

func (p *percentile) WindowValue(*sqlite.FunctionContext) (driver.Value, error) {
	n := len(p.vals)
	if n == 0 {
		return nil, nil
	}
	v := append([]float64(nil), p.vals...)
	sort.Float64s(v)
	if p.disc { // the first value whose position reaches the fraction
		i := int(math.Ceil(p.frac*float64(n))) - 1
		return v[max(0, min(i, n-1))], nil
	}
	pos := p.frac * float64(n-1)
	lo := int(math.Floor(pos))
	hi := min(lo+1, n-1)
	return v[lo] + (v[hi]-v[lo])*(pos-float64(lo)), nil
}

func (p *percentile) Final(*sqlite.FunctionContext) {}
