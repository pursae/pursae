package sqlite

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// TimeFormat is how a time is stored: UTC, fixed width, the separator SQLite's own datetime()
// writes. Equal-width text sorts in time order, so ORDER BY and comparisons work on the column.
const TimeFormat = "2006-01-02 15:04:05.000000"

// FormatTime is t in TimeFormat.
func FormatTime(t time.Time) string { return t.UTC().Format(TimeFormat) }

// parseTimeFormats are the layouts a stored time is read back from: Pursae's own, SQLite's
// datetime() output, and ISO 8601 / RFC 3339 variants another writer may have used.
var parseTimeFormats = []string{
	TimeFormat,
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04",
	"2006-01-02",
}

// ParseTime reads a stored time (UTC unless the text names a zone).
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, f := range parseTimeFormats {
		if t, err := time.ParseInLocation(f, s, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("sqlite: cannot read %q as a time", s)
}

// bindArgs turns pgx-style arguments into values the SQLite driver stores the way Pursae reads them:
//   - time.Time → TimeFormat text (UTC);
//   - bool → 1 / 0;
//   - []byte that is valid UTF-8 JSON → text (a jsonb parameter; SQLite's JSON functions would read a
//     BLOB as its binary JSONB format), any other []byte → BLOB (token hashes, images);
//   - slices, arrays and maps (PostgreSQL arrays, jsonb) and structs → JSON text;
//   - pointers → their value or NULL; driver.Valuer → its Value.
func bindArgs(args []any) ([]any, error) {
	out := make([]any, len(args))
	for i, a := range args {
		v, err := bindArg(a)
		if err != nil {
			return nil, fmt.Errorf("sqlite: argument $%d: %w", i+1, err)
		}
		out[i] = v
	}
	return out, nil
}

func bindArg(a any) (any, error) {
	switch v := a.(type) {
	case nil:
		return nil, nil
	case string, int64, float64:
		return v, nil
	case int:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case bool:
		if v {
			return int64(1), nil
		}
		return int64(0), nil
	case time.Time:
		return FormatTime(v), nil
	case time.Duration: // an interval parameter
		return interval{micros: v.Microseconds()}.String(), nil
	case *time.Time:
		if v == nil {
			return nil, nil
		}
		return FormatTime(*v), nil
	case []byte:
		return bindBytes(v), nil
	case json.RawMessage:
		return bindBytes(v), nil
	case driver.Valuer:
		rv := reflect.ValueOf(a)
		if rv.Kind() == reflect.Pointer && rv.IsNil() {
			return nil, nil
		}
		dv, err := v.Value()
		if err != nil {
			return nil, err
		}
		return bindArg(dv)
	}
	rv := reflect.ValueOf(a)
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return nil, nil
		}
		return bindArg(rv.Elem().Interface())
	case reflect.String:
		return rv.String(), nil
	case reflect.Bool:
		return bindArg(rv.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := rv.Uint()
		if u > math.MaxInt64 {
			return nil, fmt.Errorf("%d does not fit a SQLite integer", u)
		}
		return int64(u), nil
	case reflect.Float32, reflect.Float64:
		return rv.Float(), nil
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return bindBytes(rv.Bytes()), nil
		}
		if rv.IsNil() {
			return nil, nil
		}
		if rv.Type().Elem() == timeType || rv.Type().Elem() == reflect.PointerTo(timeType) {
			// times in the stored form, so json_each values compare with the columns (unnest of timestamptz[])
			out := make([]any, rv.Len())
			for i := range out {
				v, err := bindArg(rv.Index(i).Interface())
				if err != nil {
					return nil, err
				}
				out[i] = v
			}
			b, err := json.Marshal(out)
			if err != nil {
				return nil, err
			}
			return string(b), nil
		}
		fallthrough
	case reflect.Array, reflect.Map, reflect.Struct:
		if rv.Kind() == reflect.Map && rv.IsNil() {
			return nil, nil
		}
		b, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		return string(b), nil
	}
	return nil, fmt.Errorf("cannot bind %T", a)
}

func bindBytes(b []byte) any {
	if b == nil {
		return nil
	}
	if utf8.Valid(b) && json.Valid(b) {
		return string(b)
	}
	return b
}

// declared kinds of a result column, from its declared type (the SQLite schema keeps PostgreSQL's
// type names: jsonb, timestamptz, boolean, numeric, …). Expressions have no declared type.
type colKind uint8

const (
	kindAny colKind = iota
	kindBool
	kindTime
	kindJSON
	kindNumeric
)

func kindOf(declType string) colKind {
	t := strings.ToLower(declType)
	switch {
	case t == "boolean" || t == "bool":
		return kindBool
	case strings.HasPrefix(t, "timestamp") || t == "date":
		return kindTime
	case strings.HasPrefix(t, "json"): // jsonb_text, json_text (the schema's JSON columns), json, jsonb
		return kindJSON
	case strings.HasPrefix(t, "numeric") || strings.HasPrefix(t, "decimal"):
		return kindNumeric
	}
	return kindAny
}

// decode is the Go value of src for *any destinations and Values(): what pgx would give for the
// column's PostgreSQL type.
func decode(src any, k colKind) any {
	switch k {
	case kindBool:
		if b, err := toBool(src); err == nil {
			return b
		}
	case kindTime:
		if s, ok := asText(src); ok {
			if t, err := ParseTime(s); err == nil {
				return t.Local() // as pgx returns timestamptz
			}
		}
	case kindJSON:
		if s, ok := asText(src); ok {
			var v any
			if json.Unmarshal([]byte(s), &v) == nil {
				return v
			}
		}
	case kindNumeric:
		if s, ok := asText(src); ok {
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				return f
			}
		}
	}
	if b, ok := src.([]byte); ok {
		return append([]byte(nil), b...)
	}
	return src
}

func asText(src any) (string, bool) {
	switch v := src.(type) {
	case string:
		return v, true
	case []byte:
		return string(v), true
	}
	return "", false
}

var (
	scannerType = reflect.TypeOf((*sql.Scanner)(nil)).Elem()
	timeType    = reflect.TypeOf(time.Time{})
)

// scanInto stores src (a value from the driver: nil, int64, float64, string, []byte, time.Time)
// into dest, as pgx would for the column kind k.
func scanInto(src any, k colKind, dest any) error {
	if dest == nil {
		return nil // pgx: a nil destination skips the column
	}
	if s, ok := dest.(sql.Scanner); ok {
		return s.Scan(driverValue(src, k))
	}
	if p, ok := dest.(*any); ok {
		*p = decode(src, k)
		return nil
	}
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("cannot scan into %T: not a non-nil pointer", dest)
	}
	return setValue(rv.Elem(), src, k)
}

// driverValue is src as database/sql would hand it to a sql.Scanner.
func driverValue(src any, k colKind) any {
	switch d := decode(src, k).(type) {
	case bool, time.Time, int64, float64, string, []byte, nil:
		return d
	}
	return src // JSON: the text
}

func setValue(v reflect.Value, src any, k colKind) error {
	if src == nil {
		switch v.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
			v.Set(reflect.Zero(v.Type()))
			return nil
		}
		return fmt.Errorf("cannot scan NULL into %s", v.Type())
	}
	if v.Kind() == reflect.Pointer {
		if v.Type().Implements(scannerType) {
			nv := reflect.New(v.Type().Elem())
			if err := nv.Interface().(sql.Scanner).Scan(driverValue(src, k)); err != nil {
				return err
			}
			v.Set(nv)
			return nil
		}
		nv := reflect.New(v.Type().Elem())
		if err := setValue(nv.Elem(), src, k); err != nil {
			return err
		}
		v.Set(nv)
		return nil
	}
	if v.CanAddr() && v.Addr().Type().Implements(scannerType) {
		return v.Addr().Interface().(sql.Scanner).Scan(driverValue(src, k))
	}
	if v.Type() == timeType {
		t, err := toTime(src)
		if err != nil {
			return err
		}
		v.Set(reflect.ValueOf(t))
		return nil
	}
	switch v.Kind() {
	case reflect.String:
		s, err := toString(src)
		if err != nil {
			return err
		}
		v.SetString(s)
	case reflect.Bool:
		b, err := toBool(src)
		if err != nil {
			return err
		}
		v.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := toInt(src)
		if err != nil {
			return err
		}
		if v.OverflowInt(n) {
			return fmt.Errorf("%d overflows %s", n, v.Type())
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := toInt(src)
		if err != nil {
			return err
		}
		if n < 0 || v.OverflowUint(uint64(n)) {
			return fmt.Errorf("%d overflows %s", n, v.Type())
		}
		v.SetUint(uint64(n))
	case reflect.Float32, reflect.Float64:
		f, err := toFloat(src)
		if err != nil {
			return err
		}
		v.SetFloat(f)
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 && k != kindJSON {
			switch s := src.(type) {
			case []byte:
				v.SetBytes(append([]byte(nil), s...))
				return nil
			case string:
				v.SetBytes([]byte(s))
				return nil
			}
		}
		if v.Type().Elem().Kind() == reflect.Uint8 { // json into []byte / json.RawMessage: the text
			s, _ := asText(src)
			v.SetBytes([]byte(s))
			return nil
		}
		return setJSON(v, src)
	case reflect.Map, reflect.Struct, reflect.Array, reflect.Interface:
		if v.Kind() == reflect.Interface && v.NumMethod() == 0 {
			v.Set(reflect.ValueOf(decode(src, k)))
			return nil
		}
		return setJSON(v, src)
	default:
		return fmt.Errorf("cannot scan %T into %s", src, v.Type())
	}
	return nil
}

func setJSON(v reflect.Value, src any) error {
	s, ok := asText(src)
	if !ok {
		return fmt.Errorf("cannot scan %T into %s", src, v.Type())
	}
	p := reflect.New(v.Type())
	if err := json.Unmarshal([]byte(s), p.Interface()); err != nil {
		return fmt.Errorf("cannot scan %q into %s: %w", s, v.Type(), err)
	}
	v.Set(p.Elem())
	return nil
}

func toString(src any) (string, error) {
	switch s := src.(type) {
	case string:
		return s, nil
	case []byte:
		return string(s), nil
	case int64:
		return strconv.FormatInt(s, 10), nil
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64), nil
	case time.Time:
		return FormatTime(s), nil
	}
	return "", fmt.Errorf("cannot scan %T into string", src)
}

func toBool(src any) (bool, error) {
	switch s := src.(type) {
	case int64:
		return s != 0, nil
	case float64:
		return s != 0, nil
	case string, []byte:
		t, _ := asText(s)
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "t", "true", "y", "yes", "on":
			return true, nil
		case "0", "f", "false", "n", "no", "off":
			return false, nil
		}
	}
	return false, fmt.Errorf("cannot scan %v (%T) into bool", src, src)
}

func toInt(src any) (int64, error) {
	switch s := src.(type) {
	case int64:
		return s, nil
	case float64:
		if s != math.Trunc(s) || s > math.MaxInt64 || s < math.MinInt64 {
			return 0, fmt.Errorf("cannot scan %v into an integer", s)
		}
		return int64(s), nil
	case string, []byte:
		t, _ := asText(s)
		t = strings.TrimSpace(t)
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			return n, nil
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return toInt(f)
		}
	}
	return 0, fmt.Errorf("cannot scan %v (%T) into an integer", src, src)
}

func toFloat(src any) (float64, error) {
	switch s := src.(type) {
	case int64:
		return float64(s), nil
	case float64:
		return s, nil
	case string, []byte:
		t, _ := asText(s)
		if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return f, nil
		}
	}
	return 0, fmt.Errorf("cannot scan %v (%T) into a float", src, src)
}

// toTime reads a time in time.Local, the location pgx gives timestamptz values.
func toTime(src any) (time.Time, error) {
	switch s := src.(type) {
	case time.Time:
		return s.Local(), nil
	case string, []byte:
		t, _ := asText(s)
		tm, err := ParseTime(t)
		return tm.Local(), err
	case int64:
		return time.Unix(s, 0), nil
	}
	return time.Time{}, fmt.Errorf("cannot scan %v (%T) into a time", src, src)
}
