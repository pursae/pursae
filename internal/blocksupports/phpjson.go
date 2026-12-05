package blocksupports

import (
	"crypto/md5" //nolint:gosec // WordPress' wp_unique_id_from_values uses md5 for a short class hash, not for security
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	tj "wpgo/internal/themejson"
)

// phpJSON is PHP's json_encode( $value ) with no flags (wp_json_encode): "/" escaped, non-ASCII as
// \uXXXX, empty arrays as [], floats with serialize_precision -1 (1.0 stays "1.0").
func phpJSON(v any) string {
	var b strings.Builder
	writePHPJSON(&b, v)
	return b.String()
}

func writePHPJSON(b *strings.Builder, v any) {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		writePHPString(b, t)
	case json.Number:
		s := t.String()
		if strings.ContainsAny(s, ".eE") {
			f, err := t.Float64()
			if err != nil {
				b.WriteString(s)
				return
			}
			b.WriteString(phpJSONFloat(f))
			return
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			b.WriteString(strconv.FormatInt(i, 10))
		} else {
			f, _ := t.Float64()
			b.WriteString(phpJSONFloat(f))
		}
	case int:
		b.WriteString(strconv.Itoa(t))
	case float64:
		b.WriteString(phpJSONFloat(t))
	case []any:
		b.WriteByte('[')
		for i, x := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			writePHPJSON(b, x)
		}
		b.WriteByte(']')
	case *tj.Obj:
		if t.Len() == 0 {
			b.WriteString("[]")
			return
		}
		// A PHP array with keys 0..n-1 in order is a list.
		list := true
		for i, k := range t.Keys() {
			if k != strconv.Itoa(i) {
				list = false
				break
			}
		}
		if list {
			b.WriteByte('[')
			for i, k := range t.Keys() {
				if i > 0 {
					b.WriteByte(',')
				}
				writePHPJSON(b, t.Value(k))
			}
			b.WriteByte(']')
			return
		}
		b.WriteByte('{')
		for i, k := range t.Keys() {
			if i > 0 {
				b.WriteByte(',')
			}
			writePHPString(b, k)
			b.WriteByte(':')
			writePHPJSON(b, t.Value(k))
		}
		b.WriteByte('}')
	default:
		b.WriteString("null")
	}
}

func phpJSONFloat(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "0"
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatFloat(f, 'f', -1, 64) + ".0"
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if strings.Contains(s, "e") {
		// PHP writes 1.0e+25.
		mant, exp, _ := strings.Cut(s, "e")
		if !strings.Contains(mant, ".") {
			mant += ".0"
		}
		if exp[0] != '-' && exp[0] != '+' {
			exp = "+" + exp
		}
		return mant + "e" + exp
	}
	return s
}

func writePHPString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '/':
			b.WriteString(`\/`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			b.WriteString(`\u00` + hex.EncodeToString([]byte{byte(r)}))
		case r < 0x80:
			b.WriteRune(r)
		default:
			if r >= 0x10000 {
				r1, r2 := utf16.EncodeRune(r)
				b.WriteString(`\u` + hex4(r1) + `\u` + hex4(r2))
			} else {
				b.WriteString(`\u` + hex4(r))
			}
		}
	}
	b.WriteByte('"')
}

func hex4(r rune) string {
	s := strconv.FormatInt(int64(r), 16)
	return strings.Repeat("0", 4-len(s)) + s
}

// uniqueIDFromValues is wp_unique_id_from_values: prefix + the first 8 hex digits of md5( json ).
func uniqueIDFromValues(data any, prefix string) string {
	sum := md5.Sum([]byte(phpJSON(data))) //nolint:gosec // see import
	return prefix + hex.EncodeToString(sum[:])[:8]
}
