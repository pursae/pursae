package sqlite

import (
	"bytes"
	"crypto/md5" //nolint:gosec // SQL md5(), as PostgreSQL's
	"crypto/sha256"
	"database/sql/driver"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	sqlite "modernc.org/sqlite"
)

// The PostgreSQL functions and operators the translator maps onto Go (Translate).

func init() {
	det := func(name string, n int32, f func([]driver.Value) (driver.Value, error)) {
		sqlite.MustRegisterDeterministicScalarFunction(name, n, func(_ *sqlite.FunctionContext, a []driver.Value) (driver.Value, error) { return f(a) })
	}
	vol := func(name string, n int32, f func([]driver.Value) (driver.Value, error)) {
		sqlite.MustRegisterScalarFunction(name, n, func(_ *sqlite.FunctionContext, a []driver.Value) (driver.Value, error) { return f(a) })
	}
	// time
	det("pursae_ts", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		t, err := toTime(a[0])
		if err != nil {
			return nil, err
		}
		return FormatTime(t), nil
	})
	det("pursae_interval", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		iv, err := parseInterval(s)
		if err != nil {
			return nil, err
		}
		return iv.String(), nil
	})
	det("pursae_make_interval", -1, func(a []driver.Value) (driver.Value, error) {
		var iv interval
		for i := 0; i+1 < len(a); i += 2 {
			unit, _ := toString(a[i])
			if a[i+1] == nil {
				return nil, nil
			}
			f, err := toFloat(a[i+1])
			if err != nil {
				return nil, err
			}
			if err := iv.add(f, unit); err != nil {
				return nil, err
			}
		}
		return iv.String(), nil
	})
	det("pursae_interval_mul", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		iv, err := parseInterval(s)
		if err != nil {
			return nil, err
		}
		f, err := toFloat(a[1])
		if err != nil {
			return nil, err
		}
		return interval{months: int64(float64(iv.months) * f), days: int64(float64(iv.days) * f), micros: int64(float64(iv.micros) * f)}.String(), nil
	})
	det("pursae_ts_add", 3, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		t, err := toTime(a[0])
		if err != nil {
			return nil, err
		}
		s, _ := toString(a[1])
		iv, err := parseInterval(s)
		if err != nil {
			return nil, err
		}
		sign, _ := toInt(a[2])
		t = addMonths(t.UTC(), int(sign*iv.months)).AddDate(0, 0, int(sign*iv.days)).Add(time.Duration(sign*iv.micros) * time.Microsecond)
		return FormatTime(t), nil
	})
	det("pursae_date_add", 3, func(a []driver.Value) (driver.Value, error) { // date ± integer days → date
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		d, err := toTime(a[0])
		if err != nil {
			return nil, err
		}
		n, err := toInt(a[1])
		if err != nil {
			return nil, err
		}
		sign, _ := toInt(a[2])
		y, m, dd := d.Date()
		return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(sign*n)).Format("2006-01-02"), nil
	})
	det("pursae_date_diff", 2, func(a []driver.Value) (driver.Value, error) { // date - date → days
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		x, err := toTime(a[0])
		if err != nil {
			return nil, err
		}
		y, err := toTime(a[1])
		if err != nil {
			return nil, err
		}
		dx := time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.UTC)
		dy := time.Date(y.Year(), y.Month(), y.Day(), 0, 0, 0, 0, time.UTC)
		return int64(dx.Sub(dy).Hours() / 24), nil
	})
	det("pursae_ts_diff", 2, func(a []driver.Value) (driver.Value, error) { // timestamp - timestamp → interval
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		x, err := toTime(a[0])
		if err != nil {
			return nil, err
		}
		y, err := toTime(a[1])
		if err != nil {
			return nil, err
		}
		return interval{micros: x.Sub(y).Microseconds()}.String(), nil
	})
	det("pursae_at_tz", 2, func(a []driver.Value) (driver.Value, error) {
		// timestamptz AT TIME ZONE zone: the wall-clock time in zone, as a timestamp without zone.
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		t, err := toTime(a[0])
		if err != nil {
			return nil, err
		}
		zone, _ := toString(a[1])
		loc, err := loadZone(zone)
		if err != nil {
			return nil, err
		}
		return t.In(loc).Format(TimeFormat), nil
	})
	det("pursae_date_trunc", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		unit, _ := toString(a[0])
		t, err := toTime(a[1])
		if err != nil {
			return nil, err
		}
		t = t.UTC()
		y, mo, d := t.Date()
		switch strings.ToLower(unit) {
		case "year":
			t = time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
		case "quarter":
			t = time.Date(y, (mo-1)/3*3+1, 1, 0, 0, 0, 0, time.UTC)
		case "month":
			t = time.Date(y, mo, 1, 0, 0, 0, 0, time.UTC)
		case "week": // ISO week, Monday
			wd := (int(t.Weekday()) + 6) % 7
			t = time.Date(y, mo, d-wd, 0, 0, 0, 0, time.UTC)
		case "day":
			t = time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
		case "hour":
			t = t.Truncate(time.Hour)
		case "minute":
			t = t.Truncate(time.Minute)
		case "second":
			t = t.Truncate(time.Second)
		default:
			return nil, fmt.Errorf("date_trunc: unit %q not supported", unit)
		}
		return FormatTime(t), nil
	})
	det("pursae_extract", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		field, _ := toString(a[0])
		field = strings.Trim(strings.ToLower(field), "'\"")
		var t time.Time
		if s, ok := a[1].(string); ok && !strings.Contains(s, "-") { // an interval
			iv, err := parseInterval(s)
			if err != nil {
				return nil, err
			}
			if field == "epoch" {
				return float64(iv.months)*30*86400 + float64(iv.days)*86400 + float64(iv.micros)/1e6, nil
			}
			return nil, fmt.Errorf("extract %s from an interval is not supported", field)
		}
		t, err := toTime(a[1])
		if err != nil {
			return nil, err
		}
		t = t.UTC()
		switch field {
		case "epoch":
			return float64(t.UnixMicro()) / 1e6, nil
		case "year":
			return int64(t.Year()), nil
		case "month":
			return int64(t.Month()), nil
		case "day":
			return int64(t.Day()), nil
		case "hour":
			return int64(t.Hour()), nil
		case "minute":
			return int64(t.Minute()), nil
		case "second":
			return float64(t.Second()) + float64(t.Nanosecond())/1e9, nil
		case "dow":
			return int64(t.Weekday()), nil
		case "isodow":
			return int64((int(t.Weekday())+6)%7 + 1), nil
		case "doy":
			return int64(t.YearDay()), nil
		case "week":
			_, w := t.ISOWeek()
			return int64(w), nil
		case "quarter":
			return int64((t.Month()-1)/3 + 1), nil
		}
		return nil, fmt.Errorf("extract: field %q not supported", field)
	})
	det("pursae_to_char", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		t, err := toTime(a[0])
		if err != nil {
			return nil, err
		}
		f, _ := toString(a[1])
		return toChar(t.UTC(), f), nil
	})
	// JSON
	det("pursae_jtext", 2, func(a []driver.Value) (driver.Value, error) {
		v, ok, err := jsonStep(a[0], a[1])
		if err != nil || !ok {
			return nil, err
		}
		return jsonText(v), nil
	})
	det("pursae_jtext_path", 2, func(a []driver.Value) (driver.Value, error) {
		cur := a[0]
		for _, k := range pgPath(a[1]) {
			v, ok, err := jsonStep(cur, k)
			if err != nil || !ok {
				return nil, err
			}
			cur = string(v)
		}
		if cur == nil {
			return nil, nil
		}
		return jsonText(json.RawMessage(mustText(cur))), nil
	})
	det("pursae_jhas", 2, func(a []driver.Value) (driver.Value, error) {
		k, _ := toString(a[1])
		return boolInt(jsonHas(a[0], k)), nil
	})
	det("pursae_jhas_any", 2, func(a []driver.Value) (driver.Value, error) {
		for _, k := range stringList(a[1]) {
			if jsonHas(a[0], k) {
				return int64(1), nil
			}
		}
		return int64(0), nil
	})
	det("pursae_jhas_all", 2, func(a []driver.Value) (driver.Value, error) {
		for _, k := range stringList(a[1]) {
			if !jsonHas(a[0], k) {
				return int64(0), nil
			}
		}
		return int64(1), nil
	})
	det("pursae_jcontains", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		x, err1 := decodeJSON(a[0])
		y, err2 := decodeJSON(a[1])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("@>: invalid JSON")
		}
		return boolInt(jsonContains(x, y, true)), nil
	})
	det("pursae_jconcat", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		x, err1 := decodeJSON(a[0])
		y, err2 := decodeJSON(a[1])
		// array || element: PostgreSQL appends a text element to a text[]; here the element is plain text
		if err1 == nil && err2 != nil {
			if _, isArr := x.([]any); isArr {
				y, err2 = mustText(a[1]), nil
			}
		}
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("||: invalid JSON")
		}
		return encodeJSON(jsonConcat(x, y)), nil
	})
	det("pursae_jsonb_typeof", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		switch v.(type) {
		case map[string]any:
			return "object", nil
		case []any:
			return "array", nil
		case string:
			return "string", nil
		case json.Number:
			return "number", nil
		case bool:
			return "boolean", nil
		}
		return "null", nil
	})
	det("pursae_jsonb_set", -1, func(a []driver.Value) (driver.Value, error) {
		if len(a) < 3 || a[0] == nil || a[1] == nil || a[2] == nil {
			return nil, nil
		}
		target, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		val, err := decodeJSON(a[2])
		if err != nil {
			return nil, err
		}
		create := true
		if len(a) > 3 {
			create, _ = toBool(a[3])
		}
		return encodeJSON(jsonSet(target, pgPath(a[1]), val, create)), nil
	})
	det("pursae_jsonb_strip_nulls", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		return encodeJSON(stripNulls(v)), nil
	})
	det("pursae_to_jsonb", 1, func(a []driver.Value) (driver.Value, error) {
		switch v := a[0].(type) {
		case nil:
			return "null", nil
		case int64, float64:
			return encodeJSON(v), nil
		case []byte:
			return encodeJSON(string(v)), nil
		default:
			return encodeJSON(v), nil
		}
	})
	det("pursae_jremove", 2, func(a []driver.Value) (driver.Value, error) { // jsonb - key / - text[]
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		keys := []string{}
		if s, _ := toString(a[1]); strings.HasPrefix(strings.TrimSpace(s), "[") || strings.HasPrefix(strings.TrimSpace(s), "{") {
			keys = stringList(a[1])
		} else {
			keys = append(keys, s)
		}
		switch x := v.(type) {
		case map[string]any:
			for _, k := range keys {
				delete(x, k)
			}
			return encodeJSON(x), nil
		case []any:
			out := []any{}
			for _, e := range x {
				if s, ok := e.(string); ok && slicesContains(keys, s) {
					continue
				}
				out = append(out, e)
			}
			return encodeJSON(out), nil
		}
		return encodeJSON(v), nil
	})
	det("pursae_jdelete_path", 2, func(a []driver.Value) (driver.Value, error) { // jsonb #- path
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		return encodeJSON(jsonDeletePath(v, pgPath(a[1]))), nil
	})
	// arrays (kept as JSON arrays)
	det("pursae_string_to_array", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		sep, _ := toString(a[1])
		if s == "" {
			return "[]", nil
		}
		return encodeJSON(strings.Split(s, sep)), nil
	})
	det("pursae_array_to_string", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		sep, _ := toString(a[1])
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		var parts []string
		for _, e := range asArray(v) {
			if e == nil {
				continue
			}
			if s, ok := e.(string); ok {
				parts = append(parts, s)
			} else {
				parts = append(parts, encodeJSON(e))
			}
		}
		return strings.Join(parts, sep), nil
	})
	det("pursae_array_position", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		for i, e := range asArray(v) {
			if s, ok := e.(string); ok {
				if t, _ := toString(a[1]); s == t {
					return int64(i + 1), nil
				}
			} else if n, ok := e.(json.Number); ok {
				if f, err := toFloat(a[1]); err == nil {
					if g, _ := n.Float64(); g == f {
						return int64(i + 1), nil
					}
				}
			}
		}
		return nil, nil
	})
	det("pursae_array_get", 2, func(a []driver.Value) (driver.Value, error) { // x[n], 1-based; NULL out of range
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		arr := asArray(v)
		n, err := toInt(a[1])
		if err != nil || n < 1 || n > int64(len(arr)) {
			return nil, err
		}
		switch e := arr[n-1].(type) {
		case nil:
			return nil, nil
		case string:
			return e, nil
		case json.Number:
			if i, err := e.Int64(); err == nil {
				return i, nil
			}
			f, _ := e.Float64()
			return f, nil
		case bool:
			return boolInt(e), nil
		default:
			return encodeJSON(e), nil
		}
	})
	det("pursae_array_slice", -1, func(a []driver.Value) (driver.Value, error) { // x[lo:hi], 1-based inclusive
		if len(a) < 2 || a[0] == nil || a[1] == nil || (len(a) > 2 && a[2] == nil) {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		arr := asArray(v)
		lo, err := toInt(a[1])
		if err != nil {
			return nil, err
		}
		hi := int64(len(arr))
		if len(a) > 2 {
			if hi, err = toInt(a[2]); err != nil {
				return nil, err
			}
		}
		lo = max(lo, 1)
		hi = min(hi, int64(len(arr)))
		if lo > hi {
			return "[]", nil
		}
		return encodeJSON(arr[lo-1 : hi]), nil
	})
	det("pursae_array_append", 2, func(a []driver.Value) (driver.Value, error) {
		var arr []any
		if a[0] != nil {
			v, err := decodeJSON(a[0])
			if err != nil {
				return nil, err
			}
			arr = asArray(v)
		}
		var e any
		switch x := a[1].(type) {
		case nil:
		case int64:
			e = json.Number(strconv.FormatInt(x, 10))
		case float64:
			e = json.Number(strconv.FormatFloat(x, 'f', -1, 64))
		default:
			e, _ = toString(x)
		}
		return encodeJSON(append(arr, e)), nil
	})
	det("pursae_array_length", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		v, err := decodeJSON(a[0])
		if err != nil {
			return nil, err
		}
		n := len(asArray(v))
		if n == 0 {
			return nil, nil // PostgreSQL: NULL for an empty array
		}
		return int64(n), nil
	})
	// bytes
	det("pursae_convert_to", 2, func(a []driver.Value) (driver.Value, error) { // UTF-8 text → bytes
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		return []byte(s), nil
	})
	det("pursae_sha256", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		var b []byte
		switch v := a[0].(type) {
		case []byte:
			b = v
		default:
			s, _ := toString(v)
			b = []byte(s)
		}
		sum := sha256.Sum256(b)
		return sum[:], nil
	})
	det("pursae_encode", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		var b []byte
		switch v := a[0].(type) {
		case []byte:
			b = v
		default:
			s, _ := toString(v)
			b = []byte(s)
		}
		f, _ := toString(a[1])
		switch strings.ToLower(f) {
		case "hex":
			return hex.EncodeToString(b), nil
		case "base64":
			return base64.StdEncoding.EncodeToString(b), nil
		}
		return nil, fmt.Errorf("encode: format %q not supported", f)
	})
	det("pursae_unqualify", 1, func(a []driver.Value) (driver.Value, error) { // 'public.t' / '"public"."t"' → 't'
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		if i := strings.LastIndexByte(s, '.'); i >= 0 {
			s = s[i+1:]
		}
		return strings.Trim(s, `"`), nil
	})
	det("pursae_jsonb_out", 1, func(a []driver.Value) (driver.Value, error) {
		var s string
		switch x := a[0].(type) {
		case nil:
			return nil, nil
		case string:
			s = x
		case []byte:
			s = string(x)
		default:
			return a[0], nil // a number or boolean read from a JSON path: its text is the same
		}
		return jsonbOut(s)
	})
	det("pursae_jbool", 1, func(a []driver.Value) (driver.Value, error) {
		// a boolean as JSON (to_jsonb(x::boolean), jsonb_build_object('k', x::boolean))
		if a[0] == nil {
			return nil, nil
		}
		b, err := toBool(a[0])
		if err != nil {
			return nil, fmt.Errorf("invalid input syntax for type boolean: %v", a[0])
		}
		if b {
			return "true", nil
		}
		return "false", nil
	})
	det("pursae_pgarray", 2, func(a []driver.Value) (driver.Value, error) {
		// $n::type[] bound to PostgreSQL's array text ('{a,b}') instead of a slice (bound as a JSON
		// array, which passes through): arrays are JSON arrays here.
		s, ok := a[0].(string)
		if !ok || !strings.HasPrefix(strings.TrimSpace(s), "{") {
			return a[0], nil
		}
		base, _ := a[1].(string)
		if j, ok := pgArrayLiteral("'"+strings.ReplaceAll(s, "'", "''")+"'", base); ok {
			return j, nil
		}
		return nil, fmt.Errorf("malformed array literal: %q", s)
	})
	det("pursae_bool", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		b, err := toBool(a[0])
		if err != nil {
			return nil, fmt.Errorf("invalid input syntax for type boolean: %v", a[0])
		}
		return boolInt(b), nil
	})
	vol("pursae_set_config", 3, func(a []driver.Value) (driver.Value, error) {
		// set_config(name, value, is_local): PostgreSQL session settings (statement_timeout for a CLI
		// query) have no SQLite counterpart; the value is returned as PostgreSQL does.
		return a[1], nil
	})
	det("pursae_input_is_valid", 2, func(a []driver.Value) (driver.Value, error) { // pg_input_is_valid(text, type)
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		typ, _ := toString(a[1])
		switch strings.ToLower(typ) {
		case "json", "jsonb":
			return boolInt(json.Valid([]byte(s))), nil
		case "bigint", "integer", "int", "int8", "int4", "smallint":
			_, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			return boolInt(err == nil), nil
		case "numeric", "float8", "real":
			_, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			return boolInt(err == nil), nil
		case "timestamptz", "timestamp", "date":
			_, err := ParseTime(s)
			return boolInt(err == nil), nil
		case "boolean", "bool":
			_, err := toBool(s)
			return boolInt(err == nil), nil
		}
		return nil, fmt.Errorf("pg_input_is_valid: type %q not supported", typ)
	})
	det("pursae_initcap", 1, func(a []driver.Value) (driver.Value, error) { // first letter of each word upper, the rest lower
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		var b strings.Builder
		start := true
		for _, r := range strings.ToLower(s) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				if start {
					r = unicode.ToUpper(r)
				}
				start = false
			} else {
				start = true
			}
			b.WriteRune(r)
		}
		return b.String(), nil
	})
	// comparison, text, misc
	det("pursae_greatest", -1, func(a []driver.Value) (driver.Value, error) { return pick(a, 1), nil })
	det("pursae_least", -1, func(a []driver.Value) (driver.Value, error) { return pick(a, -1), nil })
	vol("pursae_random", 0, func([]driver.Value) (driver.Value, error) { return rand.Float64(), nil }) //nolint:gosec // SQL random(), not for secrets
	det("pursae_md5", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		sum := md5.Sum([]byte(s)) //nolint:gosec // SQL md5(), as PostgreSQL's
		return hex.EncodeToString(sum[:]), nil
	})
	det("pursae_left", 2, func(a []driver.Value) (driver.Value, error) { return leftRight(a, true) })
	det("pursae_right", 2, func(a []driver.Value) (driver.Value, error) { return leftRight(a, false) })
	det("pursae_split_part", 3, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil || a[2] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		sep, _ := toString(a[1])
		n, _ := toInt(a[2])
		parts := strings.Split(s, sep)
		if n < 0 {
			n = int64(len(parts)) + n + 1
		}
		if n < 1 || int(n) > len(parts) {
			return "", nil
		}
		return parts[n-1], nil
	})
	det("pursae_starts_with", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil || a[1] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		p, _ := toString(a[1])
		return boolInt(strings.HasPrefix(s, p)), nil
	})
	det("regexp", 2, func(a []driver.Value) (driver.Value, error) { // x REGEXP pattern
		return regexMatch(a[0], a[1], false)
	})
	det("pursae_regexp_i", 2, func(a []driver.Value) (driver.Value, error) {
		return regexMatch(a[1], a[0], true)
	})
	det("pursae_regexp_replace", -1, func(a []driver.Value) (driver.Value, error) {
		if len(a) < 3 || a[0] == nil || a[1] == nil || a[2] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		p, _ := toString(a[1])
		r, _ := toString(a[2])
		flags := ""
		if len(a) > 3 {
			flags, _ = toString(a[3])
		}
		if strings.Contains(flags, "i") {
			p = "(?i)" + p
		}
		re, err := compileRegexp(p)
		if err != nil {
			return nil, err
		}
		repl := pgBackrefs.ReplaceAllString(r, "$${$1}")
		if strings.Contains(flags, "g") {
			return re.ReplaceAllString(s, repl), nil
		}
		done := false
		return re.ReplaceAllStringFunc(s, func(m string) string {
			if done {
				return m
			}
			done = true
			return re.ReplaceAllString(m, repl)
		}), nil
	})
}

// addMonths adds n months the way PostgreSQL does: a day past the end of the target month becomes
// its last day (Jan 31 + 1 month = Feb 28), where Go's AddDate would run into March.
func addMonths(t time.Time, n int) time.Time {
	if n == 0 {
		return t
	}
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d, last)-1)
}

var pgBackrefs = regexp.MustCompile(`\\(\d)`)

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func mustText(v any) string {
	s, _ := toString(v)
	return s
}

// interval is PostgreSQL's interval: months, days and microseconds kept apart, so adding a month
// moves to the same day of the next month.
type interval struct{ months, days, micros int64 }

// String is the interval in a form parseInterval reads back ("1 mons 2 days 3600000000 us").
func (iv interval) String() string {
	return fmt.Sprintf("%d mons %d days %d us", iv.months, iv.days, iv.micros)
}

func (iv *interval) add(n float64, unit string) error {
	u := strings.ToLower(strings.TrimSpace(unit))
	switch u {
	case "ms", "msec", "msecs", "millisecond", "milliseconds":
		iv.micros += int64(n * 1e3)
		return nil
	case "us", "usec", "usecs", "microsecond", "microseconds":
		iv.micros += int64(n)
		return nil
	case "mons", "months":
		u = "month"
	case "s", "secs":
		u = "sec"
	}
	u = strings.TrimSuffix(u, "s")
	switch u {
	case "year", "yr", "y":
		iv.months += int64(n * 12)
	case "mon", "month":
		iv.months += int64(n)
	case "week", "w":
		iv.days += int64(n * 7)
	case "day", "d":
		whole := math.Trunc(n)
		iv.days += int64(whole)
		iv.micros += int64((n - whole) * 86400e6)
	case "hour", "h", "hr":
		iv.micros += int64(n * 3600e6)
	case "minute", "min":
		iv.micros += int64(n * 60e6)
	case "second", "sec":
		iv.micros += int64(n * 1e6)
	default:
		return fmt.Errorf("interval: unit %q not supported", unit)
	}
	return nil
}

// parseInterval reads PostgreSQL interval text: "5 minutes", "1 day 2 hours", "-3 days",
// "00:05:00", "1 day 02:00:00", and Pursae's own "1 mons 2 days 3 us".
func parseInterval(s string) (interval, error) {
	var iv interval
	f := strings.Fields(strings.TrimSpace(s))
	if len(f) == 0 {
		return iv, fmt.Errorf("interval: empty")
	}
	for i := 0; i < len(f); i++ {
		w := f[i]
		if strings.Contains(w, ":") { // [-]hh:mm[:ss[.frac]]
			neg := strings.HasPrefix(w, "-")
			parts := strings.Split(strings.TrimLeft(w, "+-"), ":")
			var secs float64
			for j, p := range parts {
				v, err := strconv.ParseFloat(p, 64)
				if err != nil {
					return iv, fmt.Errorf("interval: cannot read %q", s)
				}
				secs += v * math.Pow(60, float64(2-j))
			}
			if neg {
				secs = -secs
			}
			iv.micros += int64(math.Round(secs * 1e6))
			continue
		}
		n, err := strconv.ParseFloat(w, 64)
		if err != nil {
			// "5minutes", "2h"
			k := strings.IndexFunc(w, func(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' })
			if k <= 0 {
				return iv, fmt.Errorf("interval: cannot read %q", s)
			}
			if n, err = strconv.ParseFloat(w[:k], 64); err != nil {
				return iv, fmt.Errorf("interval: cannot read %q", s)
			}
			if err := iv.add(n, w[k:]); err != nil {
				return iv, err
			}
			continue
		}
		if i+1 >= len(f) {
			iv.micros += int64(n * 1e6) // a bare number is seconds
			continue
		}
		i++
		if err := iv.add(n, f[i]); err != nil {
			return iv, err
		}
	}
	return iv, nil
}

var zones sync.Map

func loadZone(name string) (*time.Location, error) {
	if l, ok := zones.Load(name); ok {
		return l.(*time.Location), nil
	}
	var loc *time.Location
	switch up := strings.ToUpper(name); {
	case up == "UTC" || up == "GMT" || up == "Z":
		loc = time.UTC
	case strings.HasPrefix(name, "+") || strings.HasPrefix(name, "-") || (len(name) > 0 && name[0] >= '0' && name[0] <= '9'):
		// PostgreSQL reads a bare offset in POSIX style: '+03' means 3 hours *west*. Pursae writes
		// zone names or the ISO offsets of settings, which it means east; treat them as ISO.
		d, err := parseOffset(name)
		if err != nil {
			return nil, err
		}
		loc = time.FixedZone(name, d)
	default:
		l, err := time.LoadLocation(name)
		if err != nil {
			return nil, err
		}
		loc = l
	}
	zones.Store(name, loc)
	return loc, nil
}

func parseOffset(s string) (int, error) {
	sign := 1
	if strings.HasPrefix(s, "-") {
		sign = -1
	}
	s = strings.TrimLeft(s, "+-")
	h, m := s, "0"
	if i := strings.IndexByte(s, ':'); i >= 0 {
		h, m = s[:i], s[i+1:]
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil {
		return 0, fmt.Errorf("time zone %q not understood", s)
	}
	return sign * (hh*3600 + mm*60), nil
}

// toChar formats t with the subset of PostgreSQL's to_char patterns the code uses.
func toChar(t time.Time, f string) string {
	var b strings.Builder
	for i := 0; i < len(f); {
		if f[i] == '"' { // "literal"
			j := strings.IndexByte(f[i+1:], '"')
			if j < 0 {
				b.WriteString(f[i+1:])
				break
			}
			b.WriteString(f[i+1 : i+1+j])
			i += j + 2
			continue
		}
		matched := false
		for _, p := range []struct {
			pat string
			fn  func() string
		}{
			{"YYYY", func() string { return fmt.Sprintf("%04d", t.Year()) }},
			{"HH24", func() string { return fmt.Sprintf("%02d", t.Hour()) }},
			{"HH12", func() string { return fmt.Sprintf("%02d", (t.Hour()+11)%12+1) }},
			{"MI", func() string { return fmt.Sprintf("%02d", t.Minute()) }},
			{"SS", func() string { return fmt.Sprintf("%02d", t.Second()) }},
			{"MM", func() string { return fmt.Sprintf("%02d", int(t.Month())) }},
			{"DD", func() string { return fmt.Sprintf("%02d", t.Day()) }},
			{"YY", func() string { return fmt.Sprintf("%02d", t.Year()%100) }},
			{"IW", func() string { _, w := t.ISOWeek(); return fmt.Sprintf("%02d", w) }},
			{"Q", func() string { return strconv.Itoa((int(t.Month())-1)/3 + 1) }},
		} {
			if strings.HasPrefix(f[i:], p.pat) {
				b.WriteString(p.fn())
				i += len(p.pat)
				matched = true
				break
			}
		}
		if !matched {
			b.WriteByte(f[i])
			i++
		}
	}
	return b.String()
}

// pick returns the largest (dir 1) or smallest (dir -1) non-NULL argument, NULL when all are.
func pick(a []driver.Value, dir int) driver.Value {
	var best driver.Value
	for _, v := range a {
		if v == nil {
			continue
		}
		if best == nil || compareValues(v, best)*dir > 0 {
			best = v
		}
	}
	return best
}

func compareValues(x, y driver.Value) int {
	fx, errx := toFloat(x)
	fy, erry := toFloat(y)
	if errx == nil && erry == nil {
		switch {
		case fx < fy:
			return -1
		case fx > fy:
			return 1
		}
		return 0
	}
	sx, _ := toString(x)
	sy, _ := toString(y)
	return strings.Compare(sx, sy)
}

func leftRight(a []driver.Value, left bool) (driver.Value, error) {
	if a[0] == nil || a[1] == nil {
		return nil, nil
	}
	s, _ := toString(a[0])
	n, _ := toInt(a[1])
	r := []rune(s)
	if n < 0 {
		n = max(int64(len(r))+n, 0)
	}
	n = min(n, int64(len(r)))
	if left {
		return string(r[:n]), nil
	}
	return string(r[int64(len(r))-n:]), nil
}

var regexps sync.Map

func compileRegexp(p string) (*regexp.Regexp, error) {
	if re, ok := regexps.Load(p); ok {
		return re.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return nil, err
	}
	regexps.Store(p, re)
	return re, nil
}

// regexMatch is value ~ pattern (~* when fold).
func regexMatch(pattern, value driver.Value, fold bool) (driver.Value, error) {
	if pattern == nil || value == nil {
		return nil, nil
	}
	p, _ := toString(pattern)
	v, _ := toString(value)
	if fold {
		p = "(?i)" + p
	}
	re, err := compileRegexp(p)
	if err != nil {
		return nil, err
	}
	return boolInt(re.MatchString(v)), nil
}

// JSON helpers. Values are decoded with UseNumber so numbers keep their text ("1.50").

func decodeJSON(v driver.Value) (any, error) {
	s, ok := asText(v)
	if !ok {
		switch n := v.(type) {
		case int64:
			return json.Number(strconv.FormatInt(n, 10)), nil
		case float64:
			return json.Number(strconv.FormatFloat(n, 'f', -1, 64)), nil
		}
		return nil, fmt.Errorf("not JSON: %T", v)
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var out any
	if err := d.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func encodeJSON(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// jsonStep returns doc -> key (an object member, or an array element when key is an integer).
func jsonStep(doc, key driver.Value) (json.RawMessage, bool, error) {
	if doc == nil || key == nil {
		return nil, false, nil
	}
	s, ok := asText(doc)
	if !ok {
		return nil, false, nil
	}
	b := []byte(strings.TrimSpace(s))
	if len(b) == 0 {
		return nil, false, nil
	}
	switch b[0] {
	case '{':
		k, _ := toString(key)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, false, err
		}
		v, ok := m[k]
		return v, ok, nil
	case '[':
		idx, err := toInt(key)
		if err != nil {
			return nil, false, nil //nolint:nilerr // a non-numeric key of an array is no element, as in PostgreSQL
		}
		var arr []json.RawMessage
		if err := json.Unmarshal(b, &arr); err != nil {
			return nil, false, err
		}
		if idx < 0 {
			idx += int64(len(arr))
		}
		if idx < 0 || idx >= int64(len(arr)) {
			return nil, false, nil
		}
		return arr[idx], true, nil
	}
	return nil, false, nil
}

// jsonText is PostgreSQL's ->> result: a string unquoted, null as NULL, anything else its JSON text.
func jsonText(v json.RawMessage) driver.Value {
	t := bytes.TrimSpace(v)
	if len(t) == 0 || string(t) == "null" {
		return nil
	}
	if t[0] == '"' {
		var s string
		if json.Unmarshal(t, &s) == nil {
			return s
		}
	}
	if t[0] == '{' || t[0] == '[' { // re-encode compactly, as jsonb prints
		if v, err := decodeJSON(string(t)); err == nil {
			return encodeJSON(v)
		}
	}
	return string(t)
}

// pgPath reads a PostgreSQL text-array path ('{a,b,0}', or a JSON array) into its keys.
func pgPath(v driver.Value) []driver.Value {
	s, _ := toString(v)
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[") {
		var arr []string
		if json.Unmarshal([]byte(s), &arr) == nil {
			out := make([]driver.Value, len(arr))
			for i, a := range arr {
				out[i] = a
			}
			return out
		}
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	if s == "" {
		return nil
	}
	var out []driver.Value
	for _, p := range strings.Split(s, ",") {
		out = append(out, strings.Trim(strings.TrimSpace(p), `"`))
	}
	return out
}

// stringList reads a text[] parameter (a JSON array, or PostgreSQL's {a,b}).
func stringList(v driver.Value) []string {
	var out []string
	for _, k := range pgPath(v) {
		s, _ := toString(k)
		out = append(out, s)
	}
	return out
}

// jsonHas is jsonb ? key: an object member, or a string element of an array.
func jsonHas(doc driver.Value, key string) bool {
	v, err := decodeJSON(doc)
	if err != nil {
		return false
	}
	switch x := v.(type) {
	case map[string]any:
		_, ok := x[key]
		return ok
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok && s == key {
				return true
			}
		}
	case string:
		return x == key
	}
	return false
}

// jsonContains is jsonb @>: every member of b is in a (recursively); a top-level array contains a
// scalar it holds as an element.
func jsonContains(a, b any, top bool) bool {
	switch y := b.(type) {
	case map[string]any:
		x, ok := a.(map[string]any)
		if !ok {
			return false
		}
		for k, bv := range y {
			av, ok := x[k]
			if !ok || !jsonContains(av, bv, false) {
				return false
			}
		}
		return true
	case []any:
		x, ok := a.([]any)
		if !ok {
			return false
		}
		for _, bv := range y {
			found := false
			for _, av := range x {
				if jsonContains(av, bv, false) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	default:
		if x, ok := a.([]any); ok && top {
			for _, av := range x {
				if jsonEqualScalar(av, b) {
					return true
				}
			}
			return false
		}
		return jsonEqualScalar(a, b)
	}
}

func jsonEqualScalar(a, b any) bool {
	if na, ok := a.(json.Number); ok {
		nb, ok := b.(json.Number)
		if !ok {
			return false
		}
		fa, _ := na.Float64()
		fb, _ := nb.Float64()
		return fa == fb
	}
	return a == b
}

// jsonConcat is jsonb ||: objects merge shallowly (b wins), arrays concatenate, anything else is
// wrapped in an array first.
func jsonConcat(a, b any) any {
	if x, ok := a.(map[string]any); ok {
		if y, ok := b.(map[string]any); ok {
			out := make(map[string]any, len(x)+len(y))
			for k, v := range x {
				out[k] = v
			}
			for k, v := range y {
				out[k] = v
			}
			return out
		}
	}
	return append(asArray(a), asArray(b)...)
}

func asArray(v any) []any {
	if a, ok := v.([]any); ok {
		return append([]any(nil), a...)
	}
	return []any{v}
}

// jsonSet is jsonb_set(target, path, value, create).
func jsonSet(target any, path []driver.Value, val any, create bool) any {
	if len(path) == 0 {
		return val
	}
	key, _ := toString(path[0])
	switch x := target.(type) {
	case map[string]any:
		cur, ok := x[key]
		if !ok && (!create || len(path) > 1) {
			return target
		}
		out := make(map[string]any, len(x)+1)
		for k, v := range x {
			out[k] = v
		}
		out[key] = jsonSet(cur, path[1:], val, create)
		return out
	case []any:
		i, err := strconv.Atoi(key)
		if err != nil {
			return target
		}
		if i < 0 {
			i += len(x)
		}
		out := append([]any(nil), x...)
		switch {
		case i >= 0 && i < len(x):
			out[i] = jsonSet(x[i], path[1:], val, create)
		case create && len(path) == 1 && i >= len(x):
			out = append(out, val)
		case create && len(path) == 1 && i < 0:
			out = append([]any{val}, out...)
		}
		return out
	}
	return target
}

func stripNulls(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if x[k] != nil {
				out[k] = stripNulls(x[k])
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = stripNulls(e)
		}
		return out
	}
	return v
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// jsonDeletePath is jsonb #- path.
func jsonDeletePath(v any, path []driver.Value) any {
	if len(path) == 0 {
		return v
	}
	key, _ := toString(path[0])
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = e
		}
		if len(path) == 1 {
			delete(out, key)
		} else if e, ok := out[key]; ok {
			out[key] = jsonDeletePath(e, path[1:])
		}
		return out
	case []any:
		i, err := strconv.Atoi(key)
		if err != nil {
			return v
		}
		if i < 0 {
			i += len(x)
		}
		if i < 0 || i >= len(x) {
			return v
		}
		out := append([]any(nil), x...)
		if len(path) == 1 {
			return append(out[:i], out[i+1:]...)
		}
		out[i] = jsonDeletePath(out[i], path[1:])
		return out
	}
	return v
}
