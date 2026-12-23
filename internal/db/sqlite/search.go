package sqlite

import (
	"database/sql/driver"
	"strings"
	"unicode"

	sqlite "modernc.org/sqlite"
)

// Full-text search on SQLite (plan §3 Aşama 3.5). PostgreSQL keeps posts.search, a tsvector of the
// folded title (weight A), excerpt (B) and tag-stripped content (C). SQLite keeps posts_fts, a
// contentless FTS5 table with the same three folded texts (and the stemmed text, 3.5b), filled by
// triggers (the schema). The translator turns the db.MatchSQL / db.RankSQL fragments the code writes
// into FTS5 queries:
//
//	[a.]search @@ (SELECT plainto_tsquery('simple', x))   → a.id IN (SELECT rowid FROM posts_fts WHERE posts_fts MATCH pursae_fts_query(x, 'plain'))
//	[a.]search @@ websearch_to_tsquery('simple', x)        → … pursae_fts_query(x, 'web')
//	[a.]search @@ to_tsquery('simple', x)                  → … pursae_fts_query(x, 'or') (words joined with " | ")
//	ts_rank([a.]search, q)                                 → bm25 of the row, weights 1.0 / 0.4 / 0.2 (PostgreSQL's A/B/C)
//
// [a.]search_stem @@ … matches the stem column through the configured stemmer (stem.go).

func init() {
	det := func(name string, n int32, f func([]driver.Value) (driver.Value, error)) {
		sqlite.MustRegisterDeterministicScalarFunction(name, n, func(_ *sqlite.FunctionContext, a []driver.Value) (driver.Value, error) { return f(a) })
	}
	det("pursae_lower", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		return strings.ToLower(s), nil
	})
	det("pursae_upper", 1, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		return strings.ToUpper(s), nil
	})
	det("pursae_translate", 3, func(a []driver.Value) (driver.Value, error) { // PostgreSQL's translate()
		if a[0] == nil || a[1] == nil || a[2] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		from, _ := toString(a[1])
		to, _ := toString(a[2])
		fr, tr := []rune(from), []rune(to)
		m := map[rune]int{}
		for i, r := range fr {
			if _, ok := m[r]; !ok {
				m[r] = i
			}
		}
		var b strings.Builder
		for _, r := range s {
			i, ok := m[r]
			switch {
			case !ok:
				b.WriteRune(r)
			case i < len(tr):
				b.WriteRune(tr[i])
			}
		}
		return b.String(), nil
	})
	det("pursae_fts_query", 2, func(a []driver.Value) (driver.Value, error) {
		if a[0] == nil {
			return nil, nil
		}
		s, _ := toString(a[0])
		mode, _ := toString(a[1])
		return "{title excerpt content} : (" + ftsQuery(FoldAccents(s), mode) + ")", nil
	})
}

// ftsQuery builds the FTS5 query of a search text: plain (every word), web (PostgreSQL's
// websearch_to_tsquery: "phrases", -excluded, OR) or or (words joined with " | ", any of them; or a
// db.PrefixQueryText).
// Words are what the unicode61 tokenizer would make of the text, each quoted. A text without words
// gives a query that matches nothing.
func ftsQuery(s, mode string) string {
	quote := func(w string) string { return `"` + strings.ReplaceAll(w, `"`, `""`) + `"` }
	words := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	}
	var parts []string
	switch mode {
	case "or":
		for _, w := range words(s) {
			parts = append(parts, quote(w))
		}
		if len(parts) == 0 {
			return `""`
		}
		if strings.HasSuffix(s, ":*") { // db.PrefixQueryText: every word, the last one a beginning
			return strings.Join(parts, " AND ") + " *"
		}
		return strings.Join(parts, " OR ")
	case "web":
		var must, not []string
		or := false
		for len(s) > 0 {
			s = strings.TrimLeftFunc(s, unicode.IsSpace)
			if s == "" {
				break
			}
			neg := false
			if s[0] == '-' {
				neg, s = true, s[1:]
			}
			var term string
			if s != "" && s[0] == '"' {
				end := strings.IndexByte(s[1:], '"')
				var phrase string
				if end < 0 {
					phrase, s = s[1:], ""
				} else {
					phrase, s = s[1:1+end], s[2+end:]
				}
				ws := words(phrase)
				if len(ws) == 0 {
					continue
				}
				for i := range ws {
					ws[i] = quote(ws[i])
				}
				term = strings.Join(ws, " + ") // a phrase
			} else {
				end := strings.IndexFunc(s, unicode.IsSpace)
				var tok string
				if end < 0 {
					tok, s = s, ""
				} else {
					tok, s = s[:end], s[end:]
				}
				if !neg && strings.EqualFold(tok, "or") {
					or = true
					continue
				}
				ws := words(tok)
				if len(ws) == 0 {
					continue
				}
				for i := range ws {
					ws[i] = quote(ws[i])
				}
				term = strings.Join(ws, " AND ")
			}
			switch {
			case neg:
				not = append(not, "("+term+")")
			case or && len(must) > 0:
				must[len(must)-1] = "(" + must[len(must)-1] + " OR (" + term + "))"
				or = false
			default:
				must = append(must, "("+term+")")
			}
		}
		if len(must) == 0 {
			return `""`
		}
		q := strings.Join(must, " AND ")
		for _, n := range not {
			q += " NOT " + n
		}
		return q
	default: // plain
		for _, w := range words(s) {
			parts = append(parts, quote(w))
		}
		if len(parts) == 0 {
			return `""`
		}
		return strings.Join(parts, " AND ")
	}
}

// folds: translate(lower(x), 'ıİàá…', 'iiaa…') (db.FoldSQL / FoldArgSQL) → pursae_fold_accents(x),
// translate(lower(x), 'ıİ̇', 'ii') (db.FoldCaseSQL) → pursae_fold(x); other
// translate() → pursae_translate; lower/upper → the Unicode pursae_lower/pursae_upper.
func folds(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind != tIdent {
			continue
		}
		o := next(toks, i+1)
		if o >= len(toks) || !toks[o].is(tPunct, "(") {
			continue
		}
		if p := prev(toks, i); p >= 0 && toks[p].is(tPunct, ".") {
			continue
		}
		switch strings.ToLower(t.text) {
		case "translate":
			c := matchClose(toks, o)
			args := splitArgs(toks[o+1 : c])
			if len(args) == 3 {
				a0 := trimSpace(args[0])
				from := join(trimSpace(args[1]))
				if len(a0) > 2 && a0[0].kw("lower") && strings.Contains(from, "ı") && strings.Contains(from, "İ") {
					fold := "pursae_fold"
					if strings.Contains(from, "ç") {
						fold = "pursae_fold_accents"
					}
					lo := next(a0, 1)
					lc := matchClose(a0, lo)
					if lc == len(a0)-1 {
						toks = replace(toks, i, c, call(fold, clone(trimSpace(a0[lo+1:lc])))...)
						continue
					}
				}
			}
			toks[i] = ident("pursae_translate")
		case "lower":
			toks[i] = ident("pursae_lower")
		case "upper":
			toks[i] = ident("pursae_upper")
		}
	}
	return toks
}

// ftsMode reads a tsquery operand: (SELECT plainto_tsquery('simple', x)), websearch_to_tsquery('simple',
// x) or to_tsquery('simple', x), any configuration; it returns x and the ftsQuery mode, or ok false.
func ftsMode(q []token) ([]token, string, bool) {
	q = trimSpace(q)
	if len(q) > 2 && q[0].is(tPunct, "(") && matchClose(q, 0) == len(q)-1 {
		inner := trimSpace(q[1 : len(q)-1])
		if len(inner) > 0 && inner[0].kw("SELECT") {
			q = trimSpace(inner[1:])
		}
	}
	if len(q) < 3 || q[0].kind != tIdent {
		return nil, "", false
	}
	mode := ""
	switch strings.ToLower(q[0].text) {
	case "plainto_tsquery":
		mode = "plain"
	case "websearch_to_tsquery":
		mode = "web"
	case "to_tsquery":
		mode = "or"
	default:
		return nil, "", false
	}
	o := next(q, 1)
	if o >= len(q) || !q[o].is(tPunct, "(") || matchClose(q, o) != len(q)-1 {
		return nil, "", false
	}
	args := splitArgs(q[o+1 : len(q)-1])
	return trimSpace(args[len(args)-1]), mode, true
}

// searchColumn splits [alias.]search / search_stem into the alias ("" for none) and the column.
func searchColumn(op []token) (string, string, bool) {
	op = trimSpace(op)
	switch {
	case len(op) == 1 && op[0].kind == tIdent:
		c := strings.ToLower(op[0].text)
		return "", c, c == "search" || c == "search_stem"
	case len(op) == 3 && op[0].kind == tIdent && op[1].is(tPunct, ".") && op[2].kind == tIdent:
		c := strings.ToLower(op[2].text)
		return op[0].text, c, c == "search" || c == "search_stem"
	}
	return "", "", false
}

// ftsQueryCall is the MATCH string: the text columns for search, the stem column for search_stem.
func ftsQueryCall(col string, arg []token, mode string) []token {
	if col == "search_stem" {
		return call("pursae_fts_stem_query", arg, []token{ident("("), ident("SELECT"), space(), ident("cfg"), space(), ident("FROM"), space(), ident("search_stem_state"), punct(")")})
	}
	return call("pursae_fts_query", arg, []token{str(mode)})
}

func ftsMatch(col string, arg []token, mode string) []token {
	out := []token{ident("SELECT"), space(), ident("rowid"), space(), ident("FROM"), space(), ident("posts_fts"), space(),
		ident("WHERE"), space(), ident("posts_fts"), space(), ident("MATCH"), space()}
	return append(out, ftsQueryCall(col, arg, mode)...)
}

// fullText rewrites search @@ q and ts_rank(search, q).
func fullText(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		switch {
		case toks[i].is(tOp, "@@"):
			l := prev(toks, i)
			ls := operandBefore(toks, l)
			r := next(toks, i+1)
			re := operandAfter(toks, r)
			if ls < 0 || re < 0 {
				continue
			}
			alias, col, ok := searchColumn(toks[ls : l+1])
			arg, mode, ok2 := ftsMode(toks[r : re+1])
			if !ok || !ok2 {
				continue
			}
			id := "id"
			if alias != "" {
				id = alias + ".id"
			}
			repl := []token{ident(id), space(), ident("IN"), space(), punct("(")}
			repl = append(repl, ftsMatch(col, clone(arg), mode)...)
			repl = append(repl, punct(")"))
			toks = replace(toks, ls, re, repl...)
			i = ls
		case toks[i].kw("ts_rank") || toks[i].kw("ts_rank_cd"):
			o := next(toks, i+1)
			if o >= len(toks) || !toks[o].is(tPunct, "(") {
				continue
			}
			c := matchClose(toks, o)
			args := splitArgs(toks[o+1 : c])
			if len(args) != 2 {
				continue
			}
			alias, col, ok := searchColumn(args[0])
			arg, mode, ok2 := ftsMode(args[1])
			if !ok || !ok2 {
				continue
			}
			id := "id"
			if alias != "" {
				id = alias + ".id"
			}
			// bm25 is lower for better matches, ts_rank higher. Column weights: title, excerpt, content as
			// PostgreSQL's A/B/C; the stem column alone for search_stem.
			weights := []string{"1.0", "0.4", "0.2", "0"}
			if col == "search_stem" {
				weights = []string{"0", "0", "0", "1.0"}
			}
			sub := []token{ident("SELECT"), space(), token{tOp, "-"}, ident("bm25"), punct("("), ident("posts_fts")}
			for _, w := range weights {
				sub = append(sub, punct(","), space(), token{tNumber, w})
			}
			sub = append(sub, punct(")"), space(), ident("FROM"), space(), ident("posts_fts"), space(), ident("WHERE"), space(),
				ident("posts_fts"), space(), ident("MATCH"), space())
			sub = append(sub, ftsQueryCall(col, clone(arg), mode)...)
			sub = append(sub, space(), ident("AND"), space(), ident("rowid"), space(), token{tOp, "="}, space(), ident(id))
			repl := call("coalesce", append(append([]token{punct("(")}, sub...), punct(")")), []token{{tNumber, "0"}})
			toks = replace(toks, i, c, repl...)
		}
	}
	return toks
}
