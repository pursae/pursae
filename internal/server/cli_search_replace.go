package server

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"wpgo/internal/cli"
)

// search-replace and PHP's serialize() format: s:<bytes>:"…"; names the length of each string, so a plain
// replace leaves a value PHP cannot read any more.

// srHold stands for the old text in a row srSerialized has done, when the new text contains the old one
// ("shop.test" to "my-shop.test"): the plain UPDATE that follows would replace it a second time.
const srHold = "\uE0F1\uE0F2\uE0F1"

// srSerialized replaces old in the rows of the column whose text holds a serialized value, then runs plain,
// the statement for all other rows. needle is old as the column's text has it (JSON-escaped in a JSON column).
func srSerialized(ctx context.Context, tx pgx.Tx, c srColumn, extra, needle, old, repl string, plain func() error) error {
	t, col := pgx.Identifier{c.Table}.Sanitize(), pgx.Identifier{c.Column}.Sanitize()
	expr := col
	quote := `:"`
	if c.srJSON() {
		expr, quote = col+"::text", `:\"`
	}
	where := "strpos(" + expr + ", $1) > 0 AND strpos(" + expr + ", $2) > 0"
	if extra != "" {
		where += " AND " + extra
	}
	rows, err := tx.Query(ctx, "SELECT DISTINCT "+expr+" FROM "+t+" WHERE "+where, needle, quote)
	if err != nil {
		return err
	}
	vals, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	set := "$2"
	if c.srJSON() {
		set = "$2::" + c.Type
	}
	held := false
	for _, v := range vals {
		n, ok := srReplaceValue(v, old, repl, c.srJSON())
		if !ok || n == v {
			continue
		}
		if strings.Contains(n, needle) {
			n, held = strings.ReplaceAll(n, needle, srHold), true
		}
		q := "UPDATE " + t + " SET " + col + " = " + set + " WHERE " + expr + " = $1"
		if extra != "" {
			q += " AND " + extra
		}
		if _, err := tx.Exec(ctx, q, v, n); err != nil {
			return err
		}
	}
	if err := plain(); err != nil || !held {
		return err
	}
	_, back := srSQL(c, "")
	_, err = tx.Exec(ctx, back, srHold, needle)
	return err
}

// srReplaceValue is a column value with old replaced by repl. ok is false when no serialized value is in it:
// the plain replace does the row.
func srReplaceValue(v, old, repl string, isJSON bool) (string, bool) {
	if !isJSON {
		return phpReplace(v, old, repl, 0)
	}
	var b strings.Builder
	found := false
	for i := 0; i < len(v); {
		if v[i] != '"' {
			b.WriteByte(v[i])
			i++
			continue
		}
		end := i + 1
		for end < len(v) && v[end] != '"' {
			if v[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(v) {
			return v, false
		}
		lit := v[i : end+1]
		i = end + 1
		var s string
		if json.Unmarshal([]byte(lit), &s) != nil {
			return v, false
		}
		if n, ok := phpReplace(s, old, repl, 0); ok {
			found = true
			b.WriteString(`"` + pgJSONEscape(n) + `"`)
		} else {
			b.WriteString(strings.ReplaceAll(lit, pgJSONEscape(old), pgJSONEscape(repl)))
		}
	}
	return b.String(), found
}

// phpReplace replaces old by repl in the strings of a serialized value and writes their new lengths; ok is
// false when v is not one. Everything else of the value (objects, references) stays as it is.
func phpReplace(v, old, repl string, depth int) (string, bool) {
	if depth > 8 || len(v) < 4 || !strings.Contains(v, `:"`) {
		return v, false
	}
	var b strings.Builder
	w := phpRewriter{s: v, out: &b, str: func(s string) string {
		if n, ok := phpReplace(s, old, repl, depth+1); ok { // a serialized value inside a string
			return n
		}
		return strings.ReplaceAll(s, old, repl)
	}}
	if !w.value(0) || w.i != len(v) {
		return v, false
	}
	return b.String(), true
}

// phpRewriter copies a serialized value and hands every string of it (keys and property names too) to str.
type phpRewriter struct {
	s   string
	i   int
	out *strings.Builder
	str func(string) string
}

// upto copies the text up to and including c.
func (w *phpRewriter) upto(c byte) (string, bool) {
	j := strings.IndexByte(w.s[w.i:], c)
	if j < 0 {
		return "", false
	}
	v := w.s[w.i : w.i+j]
	w.out.WriteString(w.s[w.i : w.i+j+1])
	w.i += j + 1
	return v, true
}

// text reads <bytes>:"…" and returns the string; it writes nothing.
func (w *phpRewriter) text() (string, bool) {
	j := strings.IndexByte(w.s[w.i:], ':')
	if j < 0 {
		return "", false
	}
	n, err := strconv.Atoi(w.s[w.i : w.i+j])
	at := w.i + j + 2
	if err != nil || n < 0 || at > len(w.s) || w.s[at-1] != '"' || n >= len(w.s)-at || w.s[at+n] != '"' {
		return "", false
	}
	w.i = at + n + 1
	return w.s[at : at+n], true
}

func (w *phpRewriter) put(s string) {
	w.out.WriteString(strconv.Itoa(len(s)) + `:"` + s + `"`)
}

func (w *phpRewriter) value(depth int) bool {
	if depth > 32 || w.i+1 >= len(w.s) {
		return false
	}
	t := w.s[w.i]
	if t == 'N' {
		v, ok := w.upto(';')
		return ok && v == "N"
	}
	if w.s[w.i+1] != ':' {
		return false
	}
	w.out.WriteString(w.s[w.i : w.i+2])
	w.i += 2
	switch t {
	case 'b', 'i', 'd', 'r', 'R':
		_, ok := w.upto(';')
		return ok
	case 's':
		s, ok := w.text()
		if !ok || w.i >= len(w.s) || w.s[w.i] != ';' {
			return false
		}
		w.i++
		w.put(w.str(s))
		w.out.WriteByte(';')
		return true
	case 'O':
		class, ok := w.text()
		if !ok || w.i >= len(w.s) || w.s[w.i] != ':' {
			return false
		}
		w.i++
		w.put(class)
		w.out.WriteByte(':')
	case 'a':
	default:
		return false
	}
	raw, ok := w.upto(':')
	n, err := strconv.Atoi(raw)
	if !ok || err != nil || n < 0 || w.i >= len(w.s) || w.s[w.i] != '{' {
		return false
	}
	w.i++
	w.out.WriteByte('{')
	for range 2 * n {
		if !w.value(depth + 1) {
			return false
		}
	}
	if w.i >= len(w.s) || w.s[w.i] != '}' {
		return false
	}
	w.i++
	w.out.WriteByte('}')
	return true
}

// srAddressHint says how to move the site's address when the replaced text is part of it: siteurl is left out
// of the replacement, and the site would keep its old address in e-mails.
func srAddressHint(c *cli.Ctx, e *cliEnv, old, repl string) {
	if c.Bool("all-options") {
		return
	}
	set, err := e.Settings(c.Context)
	if err != nil {
		return
	}
	if u := set.String("siteurl"); strings.Contains(u, old) {
		c.Warning("the site's address (siteurl) is still %s; to move it, run: option update siteurl '%s'", u, strings.ReplaceAll(u, old, repl))
	}
}
