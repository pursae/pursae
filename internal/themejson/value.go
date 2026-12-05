// Package themejson is a port of WordPress' WP_Theme_JSON (wp-includes/class-wp-theme-json.php, WordPress
// 7.1): the theme.json tree of a block theme, merged from its origins (default, blocks, theme, custom),
// and the global stylesheet it produces (CSS custom properties, root layout rules, element and block
// styles, preset classes). The Site Editor's Styles save the custom origin; the output must match
// WordPress byte for byte after normalization (internal/fseref cases).
//
// PHP arrays are ordered maps, and the order of their keys decides the order of the CSS rules, so the
// tree is kept in Obj (an ordered map) rather than Go maps. Function names follow the PHP methods
// (getStylesheet ↔ get_stylesheet) so the two can be read side by side.
package themejson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// A tree value is one of: *Obj (a PHP associative array / JSON object), []any (a PHP list / JSON array),
// string, json.Number, bool or nil.

// Obj is an ordered map, a PHP associative array.
type Obj struct {
	keys []string
	m    map[string]any
}

// NewObj returns an empty object.
func NewObj() *Obj { return &Obj{m: map[string]any{}} }

// Len returns the number of keys.
func (o *Obj) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Keys returns the keys in order (the slice must not be modified).
func (o *Obj) Keys() []string {
	if o == nil {
		return nil
	}
	return o.keys
}

// Get returns the value of a key.
func (o *Obj) Get(k string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.m[k]
	return v, ok
}

// Value returns the value of a key, nil if absent.
func (o *Obj) Value(k string) any {
	v, _ := o.Get(k)
	return v
}

// Has reports whether the key exists (array_key_exists).
func (o *Obj) Has(k string) bool {
	_, ok := o.Get(k)
	return ok
}

// Set sets a key; a new key goes last, an existing one keeps its position (PHP semantics).
func (o *Obj) Set(k string, v any) {
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.m[k] = v
}

// Delete removes a key (unset).
func (o *Obj) Delete(k string) {
	if o == nil {
		return
	}
	if _, ok := o.m[k]; !ok {
		return
	}
	delete(o.m, k)
	for i, kk := range o.keys {
		if kk == k {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
}

// Obj returns the value of a key as an object (nil when absent or not an object).
func (o *Obj) Obj(k string) *Obj {
	v, _ := o.Value(k).(*Obj)
	return v
}

// Clone returns a deep copy.
func (o *Obj) Clone() *Obj {
	if o == nil {
		return nil
	}
	c := &Obj{keys: append([]string(nil), o.keys...), m: make(map[string]any, len(o.m))}
	for k, v := range o.m {
		c.m[k] = cloneValue(v)
	}
	return c
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case *Obj:
		return t.Clone()
	case []any:
		c := make([]any, len(t))
		for i, x := range t {
			c[i] = cloneValue(x)
		}
		return c
	}
	return v
}

// Path helpers (_wp_array_get / _wp_array_set). A path step into a list uses the decimal index.

// GetPath returns the value at path, or def when a step is missing.
func GetPath(v any, path []string, def any) any {
	for _, p := range path {
		switch t := v.(type) {
		case *Obj:
			x, ok := t.Get(p)
			if !ok {
				return def
			}
			v = x
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(t) {
				return def
			}
			v = t[i]
		default:
			return def
		}
	}
	return v
}

// HasPath reports whether a value (even null) exists at path.
func HasPath(v any, path []string) bool {
	marker := &struct{}{}
	return GetPath(v, path, marker) != marker
}

// SetPath sets the value at path, creating objects on the way (like _wp_array_set, which replaces a
// non-array step with an array).
func SetPath(o *Obj, path []string, val any) {
	if len(path) == 0 {
		return
	}
	cur := o
	for _, p := range path[:len(path)-1] {
		next, ok := cur.Value(p).(*Obj)
		if !ok {
			next = NewObj()
			cur.Set(p, next)
		}
		cur = next
	}
	cur.Set(path[len(path)-1], val)
}

// Decode parses JSON keeping the order of object keys.
func Decode(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("themejson: trailing data")
	}
	return v, nil
}

// DecodeObj parses a JSON object.
func DecodeObj(data []byte) (*Obj, error) {
	v, err := Decode(data)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*Obj)
	if !ok {
		return nil, fmt.Errorf("themejson: not a JSON object")
	}
	return o, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := NewObj()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(k, v)
			}
			_, err := dec.Token()
			return o, err
		case '[':
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err := dec.Token()
			return list, err
		}
	}
	return tok, nil
}

// MarshalJSON writes the object with its key order.
func (o *Obj) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.Keys() {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		vb, err := json.Marshal(o.m[k])
		if err != nil {
			return nil, err
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Scalar conversions with PHP semantics.

// isEmpty is PHP's empty(): null, false, 0, "0", "", empty arrays.
func isEmpty(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case bool:
		return !t
	case string:
		return t == "" || t == "0"
	case json.Number:
		f, err := t.Float64()
		return err == nil && f == 0
	case float64:
		return t == 0
	case int:
		return t == 0
	case *Obj:
		return t.Len() == 0
	case []any:
		return len(t) == 0
	}
	return false
}

// isArray is PHP's is_array().
func isArray(v any) bool {
	switch v.(type) {
	case *Obj, []any:
		return true
	}
	return false
}

// isScalarString reports whether v is a string or a number (PHP is_string || is_numeric for values).
func isNumber(v any) bool {
	switch v.(type) {
	case json.Number, float64, int:
		return true
	}
	return false
}

// toString is PHP's (string) cast of a scalar: numbers keep their decimal form (floats with up to 14
// significant digits, like PHP's precision setting), true is "1", false and null are "".
func toString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return strconv.FormatInt(i, 10)
		}
		f, err := t.Float64()
		if err != nil {
			return t.String()
		}
		return phpFloat(f)
	case float64:
		return phpFloat(t)
	case int:
		return strconv.Itoa(t)
	case bool:
		if t {
			return "1"
		}
		return ""
	}
	return ""
}

func phpFloat(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'g', 14, 64)
}

// asObj returns v as an object, nil when it is not one.
func asObj(v any) *Obj {
	o, _ := v.(*Obj)
	return o
}

// KebabCase is WordPress' _wp_to_kebab_case (lodash kebabCase) for the slugs and keys of theme.json.
func KebabCase(s string) string { return kebabCase(s) }

// SafecssFilterAttr is WordPress' safecss_filter_attr: the declarations of css that are safe to print.
func SafecssFilterAttr(css string) string { return safecssFilterAttr(css) }

// IsEmpty is PHP's empty() for a tree value.
func IsEmpty(v any) bool { return isEmpty(v) }

// ToString is PHP's (string) cast of a scalar tree value.
func ToString(v any) string { return toString(v) }

// AsObj returns v as an object, nil when it is not one.
func AsObj(v any) *Obj { return asObj(v) }

// CloneValue deep-copies a tree value.
func CloneValue(v any) any { return cloneValue(v) }
