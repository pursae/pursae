package sqlite

import (
	"strconv"
	"strings"
	"sync"
)

// Translate rewrites the PostgreSQL the code writes into SQLite SQL (plan §3 Aşama 3.2). It works
// on tokens, never inside string literals, quoted names or comments, and is cached per statement.
//
//   - $n → ?n (numbered, so a parameter used twice binds once);
//   - x::type → CAST(x AS INTEGER|REAL|TEXT), pursae_ts(x), date(x), pursae_interval(x), or x itself
//     (jsonb, json, boolean, arrays: their SQLite form is already what the cast asks for);
//   - FOR UPDATE / FOR SHARE [OF …] [NOWAIT | SKIP LOCKED] → removed (one writer at a time);
//   - IS [NOT] DISTINCT FROM → IS NOT / IS; CURRENT_TIMESTAMP → now(); CURRENT_DATE → date(now());
//   - a [NOT] ILIKE b → pursae_fold(a) [NOT] LIKE pursae_fold(b) (LIKE is case sensitive, as in PostgreSQL);
//   - x = ANY(e) → x IN (SELECT value FROM json_each(e)); x <> ALL(e) → x NOT IN (…); arrays are JSON;
//     ARRAY[a, b] → json_array(a, b);
//   - jsonb: a ->> k → pursae_jtext(a, k) (text, as PostgreSQL); a #>> p → pursae_jtext_path(a, p);
//     a ? k, a ?| k, a ?& k → pursae_jhas*(a, k); a @> b → pursae_jcontains(a, b);
//     a || b where one side is jsonb → pursae_jconcat(a, b); jsonb_* functions → their pursae_ / json_ forms;
//   - interval 'n unit', make_interval(u => n, …), x::interval → pursae_interval(…); t ± interval →
//     pursae_ts_add(t, interval, ±1);
//   - x AT TIME ZONE z → pursae_at_tz(x, z); a ~ b, ~*, !~ → regexp(b, a) / pursae_regexp_i(a, b) [NOT];
//   - sum / avg / total over a numeric column → pursae_dec_* (exact decimal aggregates, decimal.go);
//   - translate(lower(x), 'ıİ̇', 'ii') → pursae_fold(x); lower/upper → Unicode pursae_lower/pursae_upper
//     (SQLite's are ASCII only); full-text search: [a.]search @@ q → a.id IN (FTS5 match), ts_rank → bm25
//     (search.go);
//   - greatest/least → pursae_greatest/pursae_least (NULLs ignored, as in PostgreSQL);
//     string_agg → group_concat; array_agg → json_group_array; jsonb_object_agg → json_group_object.
//
// What it cannot express comes out unchanged and fails in SQLite; the SQL corpus test lists those.
func Translate(pg string) string {
	if v, ok := translated.Load(pg); ok {
		return v.(string)
	}
	out := join(translate(lex(pg)))
	translated.Store(pg, out)
	return out
}

var translated sync.Map

func translate(toks []token) []token {
	toks = statements(toks)
	toks = arrayConstructors(toks)
	toks = tableFunctions(toks)
	toks = trimFrom(toks)
	toks = arraySlices(toks)
	toks = withinGroup(toks)
	toks = jsonbConcat(toks)
	toks = casts(toks)
	toks = intervals(toks)
	toks = lockingClauses(toks)
	toks = keywords(toks)
	toks = binaryRewrites(toks)
	toks = jsonbMinus(toks)
	toks = anyAll(toks)
	toks = offsetWithoutLimit(toks)
	toks = arraySubqueries(toks)
	toks = insertSelectConflict(toks)
	toks = ddl(toks)
	toks = decimalAggregates(toks)
	toks = folds(toks)
	toks = functions(toks)
	toks = intervalArithmetic(toks)
	toks = fullText(toks)
	for i, t := range toks {
		if t.kind == tParam {
			toks[i] = token{tParam, "?" + t.text[1:]}
		}
	}
	return toks
}

// replace returns toks with [from, to] (inclusive) replaced by repl.
func replace(toks []token, from, to int, repl ...token) []token {
	out := make([]token, 0, len(toks)-(to-from+1)+len(repl))
	out = append(out, toks[:from]...)
	out = append(out, repl...)
	return append(out, toks[to+1:]...)
}

func ident(s string) token { return token{tIdent, s} }
func punct(s string) token { return token{tPunct, s} }
func space() token         { return token{tSpace, " "} }
func str(s string) token   { return token{tString, "'" + strings.ReplaceAll(s, "'", "''") + "'"} }

// call builds name(arg1, arg2, …) from token runs.
func call(name string, args ...[]token) []token {
	out := []token{ident(name), punct("(")}
	for i, a := range args {
		if i > 0 {
			out = append(out, punct(","), space())
		}
		out = append(out, a...)
	}
	return append(out, punct(")"))
}

func clone(toks []token) []token { return append([]token(nil), toks...) }

// arrayConstructors: ARRAY[a, b] → json_array(a, b).
func arrayConstructors(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].kw("ARRAY") {
			continue
		}
		n := next(toks, i+1)
		if n >= len(toks) || !toks[n].is(tPunct, "[") {
			continue
		}
		c := matchClose(toks, n)
		if c < 0 {
			continue
		}
		inner := clone(toks[n+1 : c])
		toks = replace(toks, i, c, call("json_array", inner)...)
	}
	return toks
}

// castType reads the type after :: at i (the first token of the type) and returns its lower-case
// name ("double precision", "numeric", "text[]") and the index of its last token.
func castType(toks []token, i int) (string, int) {
	i = next(toks, i)
	if i >= len(toks) || toks[i].kind != tIdent {
		return "", -1
	}
	name := strings.ToLower(toks[i].text)
	end := i
	for _, two := range [][2]string{{"double", "precision"}, {"character", "varying"}, {"timestamp", "with"}} {
		if name == two[0] {
			if n := next(toks, end+1); n < len(toks) && toks[n].kw(two[1]) {
				name += " " + two[1]
				end = n
				if two[1] == "with" { // timestamp with time zone
					for _, w := range []string{"time", "zone"} {
						if n := next(toks, end+1); n < len(toks) && toks[n].kw(w) {
							name += " " + w
							end = n
						}
					}
				}
			}
		}
	}
	if n := next(toks, end+1); n < len(toks) && toks[n].is(tPunct, "(") { // numeric(19,4), varchar(20)
		if c := matchClose(toks, n); c > 0 {
			end = c
		}
	}
	for {
		n := next(toks, end+1)
		if n+1 < len(toks) && toks[n].is(tPunct, "[") && toks[next(toks, n+1)].is(tPunct, "]") {
			name += "[]"
			end = next(toks, n+1)
			continue
		}
		break
	}
	return name, end
}

// castInto is the SQLite form of operand::typ.
func castInto(operand []token, typ string) []token {
	base := typ
	if i := strings.IndexByte(base, '('); i >= 0 {
		base = base[:i]
	}
	// A literal cast to its own kind is the literal ('x'::text, (0)::integer): PostgreSQL writes them
	// into index and constraint definitions, and SQLite must see the same expression in an ON CONFLICT
	// target as in the index.
	if lit := trimSpace(operand); len(lit) == 1 || (len(lit) == 3 && lit[0].is(tPunct, "(") && lit[2].is(tPunct, ")")) {
		v := lit[len(lit)/2]
		switch {
		case v.kind == tString && (base == "text" || base == "varchar" || base == "character varying" || base == "char" || base == "name"):
			return []token{v}
		case v.kind == tNumber && !strings.ContainsAny(v.text, ".eE") && (base == "int" || base == "integer" || base == "bigint" || base == "int4" || base == "int8" || base == "smallint" || base == "int2"):
			return []token{v}
		case v.kind == tNumber && (base == "numeric" || base == "float8" || base == "real" || base == "double precision" || base == "decimal"):
			return []token{v}
		}
	}
	switch {
	case strings.HasSuffix(typ, "[]"), base == "jsonb", base == "json", base == "boolean", base == "bool":
		return operand
	case base == "int", base == "integer", base == "bigint", base == "int8", base == "int4", base == "int2", base == "smallint":
		return castAs(operand, "INTEGER")
	case base == "float8", base == "float4", base == "float", base == "real", base == "double precision",
		base == "numeric", base == "decimal":
		return castAs(operand, "REAL")
	case base == "text", base == "varchar", base == "character varying", base == "char", base == "character",
		base == "name", base == "uuid", base == "regclass", base == "regconfig", base == "citext":
		return castAs(operand, "TEXT")
	case base == "timestamptz", base == "timestamp", base == "timestamp with time zone":
		return call("pursae_ts", operand)
	case base == "date":
		return call("date", operand)
	case base == "interval":
		return call("pursae_interval", operand)
	}
	return nil
}

func castAs(operand []token, typ string) []token {
	out := []token{ident("CAST"), punct("(")}
	out = append(out, operand...)
	return append(out, space(), ident("AS"), space(), ident(typ), punct(")"))
}

// casts rewrites every x::type.
func casts(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].is(tOp, "::") {
			continue
		}
		typ, end := castType(toks, i+1)
		start := operandBefore(toks, prev(toks, i))
		if typ == "" || start < 0 {
			continue
		}
		repl := castInto(clone(toks[start:prev(toks, i)+1]), typ)
		if repl == nil {
			continue
		}
		toks = replace(toks, start, end, repl...)
		i = start
	}
	return toks
}

// intervals: interval 'n unit' and make_interval(unit => n, …) → pursae_interval(…).
func intervals(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		switch {
		case toks[i].kw("interval"):
			n := next(toks, i+1)
			if n < len(toks) && toks[n].kind == tString {
				toks = replace(toks, i, n, call("pursae_interval", []token{toks[n]})...)
			}
		case toks[i].kw("make_interval"):
			n := next(toks, i+1)
			if n >= len(toks) || !toks[n].is(tPunct, "(") {
				continue
			}
			c := matchClose(toks, n)
			if c < 0 {
				continue
			}
			// make_interval(secs => $1, days => 2) → pursae_make_interval('secs', $1, 'days', 2)
			var args []token
			for _, part := range splitArgs(toks[n+1 : c]) {
				j := 0
				for j < len(part) && !part[j].is(tOp, "=>") {
					j++
				}
				if j == len(part) {
					args = nil
					break
				}
				name := strings.TrimSpace(join(part[:j]))
				if len(args) > 0 {
					args = append(args, punct(","), space())
				}
				args = append(args, str(strings.ToLower(name)), punct(","), space())
				args = append(args, trimSpace(part[j+1:])...)
			}
			if args != nil {
				toks = replace(toks, i, c, call("pursae_make_interval", args)...)
			}
		}
	}
	return toks
}

// splitArgs splits the tokens of an argument list at its top-level commas.
func splitArgs(toks []token) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, t := range toks {
		if t.kind == tPunct {
			switch t.text {
			case "(", "[":
				depth++
			case ")", "]":
				depth--
			case ",":
				if depth == 0 {
					out = append(out, toks[start:i])
					start = i + 1
				}
			}
		}
	}
	return append(out, toks[start:])
}

func trimSpace(toks []token) []token {
	for len(toks) > 0 && toks[0].kind == tSpace {
		toks = toks[1:]
	}
	for len(toks) > 0 && toks[len(toks)-1].kind == tSpace {
		toks = toks[:len(toks)-1]
	}
	return toks
}

// lockingClauses drops FOR UPDATE / FOR NO KEY UPDATE / FOR SHARE / FOR KEY SHARE [OF t, …]
// [NOWAIT | SKIP LOCKED].
func lockingClauses(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].kw("FOR") {
			continue
		}
		j := next(toks, i+1)
		words := 0
		for j < len(toks) && (toks[j].kw("UPDATE") || toks[j].kw("SHARE") || toks[j].kw("NO") || toks[j].kw("KEY")) {
			words++
			last := toks[j]
			j = next(toks, j+1)
			if last.kw("UPDATE") || last.kw("SHARE") {
				break
			}
		}
		if words == 0 {
			continue
		}
		end := prev(toks, j) // last token of FOR … UPDATE
		if j < len(toks) && toks[j].kw("OF") {
			k := next(toks, j+1)
			for k < len(toks) && (toks[k].kind == tIdent || toks[k].kind == tQuoted) && !toks[k].kw("NOWAIT") && !toks[k].kw("SKIP") {
				end = k
				k2 := next(toks, k+1)
				if k2 < len(toks) && (toks[k2].is(tPunct, ",") || toks[k2].is(tPunct, ".")) {
					k = next(toks, k2+1)
					continue
				}
				break
			}
			j = next(toks, end+1)
		}
		if j < len(toks) && toks[j].kw("NOWAIT") {
			end = j
		} else if j < len(toks) && toks[j].kw("SKIP") {
			if k := next(toks, j+1); k < len(toks) && toks[k].kw("LOCKED") {
				end = k
			}
		}
		toks = replace(toks, i, end)
		i--
	}
	return toks
}

// keywords: IS [NOT] DISTINCT FROM, CURRENT_TIMESTAMP, CURRENT_DATE.
func keywords(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		switch {
		case toks[i].kw("to_regclass"):
			// to_regclass('[public.]name') → the name when SQLite has such a table, index or view
			o := next(toks, i+1)
			if o >= len(toks) || !toks[o].is(tPunct, "(") {
				continue
			}
			c := matchClose(toks, o)
			arg := clone(trimSpace(toks[o+1 : c]))
			repl := []token{punct("("), ident("SELECT"), space(), ident("name"), space(), ident("FROM"), space(), ident("sqlite_schema"),
				space(), ident("WHERE"), space(), ident("name"), space(), token{tOp, "="}, space()}
			repl = append(repl, call("pursae_unqualify", arg)...)
			repl = append(repl, punct(")"))
			toks = replace(toks, i, c, repl...)
		case toks[i].kw("ctid"):
			toks[i] = ident("rowid")
		case toks[i].kw("COLLATE"):
			if n := next(toks, i+1); n < len(toks) && (toks[n].text == `"C"` || toks[n].text == `"POSIX"` || toks[n].kw("C")) {
				toks[n] = ident("BINARY")
			}
		case toks[i].kw("position"):
			o := next(toks, i+1)
			if o >= len(toks) || !toks[o].is(tPunct, "(") {
				continue
			}
			c := matchClose(toks, o)
			inner := toks[o+1 : c]
			depth := 0
			for j, t := range inner {
				if t.is(tPunct, "(") {
					depth++
				} else if t.is(tPunct, ")") {
					depth--
				} else if depth == 0 && t.kw("IN") {
					toks = replace(toks, i, c, call("instr", clone(trimSpace(inner[j+1:])), clone(trimSpace(inner[:j])))...)
					break
				}
			}
		case toks[i].kw("CURRENT_TIMESTAMP"):
			toks = replace(toks, i, i, ident("now"), punct("("), punct(")"))
		case toks[i].kw("CURRENT_DATE"):
			toks = replace(toks, i, i, call("date", []token{ident("now"), punct("("), punct(")")})...)
		case toks[i].kw("AT"):
			j := next(toks, i+1)
			k := next(toks, j+1)
			if j < len(toks) && toks[j].kw("TIME") && k < len(toks) && toks[k].kw("ZONE") {
				l := prev(toks, i)
				ls := operandBefore(toks, l)
				r := next(toks, k+1)
				re := operandAfter(toks, r)
				if ls >= 0 && re >= 0 {
					repl := call("pursae_at_tz", clone(toks[ls:l+1]), clone(toks[r:re+1]))
					toks = replace(toks, ls, re, repl...)
					i = ls
				}
			}
		case toks[i].kw("IS"):
			j := next(toks, i+1)
			not := j < len(toks) && toks[j].kw("NOT")
			if not {
				j = next(toks, j+1)
			}
			if j < len(toks) && toks[j].kw("DISTINCT") {
				k := next(toks, j+1)
				if k < len(toks) && toks[k].kw("FROM") {
					if not { // IS NOT DISTINCT FROM → IS
						toks = replace(toks, i, k, ident("IS"))
					} else { // IS DISTINCT FROM → IS NOT
						toks = replace(toks, i, k, ident("IS"), space(), ident("NOT"))
					}
				}
			}
		}
	}
	return toks
}

// exprAfter returns the end of the operand starting at start, extended over || concatenations
// (they bind tighter than LIKE and the comparison operators).
func exprAfter(toks []token, start int) int {
	end := operandAfter(toks, start)
	for end >= 0 {
		n := next(toks, end+1)
		if n < len(toks) && toks[n].is(tOp, "||") {
			e := operandAfter(toks, next(toks, n+1))
			if e < 0 {
				return end
			}
			end = e
			continue
		}
		break
	}
	return end
}

// exprBefore is exprAfter to the left: the operand ending at end, extended over || on its left.
func exprBefore(toks []token, end int) int {
	start := operandBefore(toks, end)
	for start >= 0 {
		p := prev(toks, start)
		if p >= 0 && toks[p].is(tOp, "||") {
			s := operandBefore(toks, prev(toks, p))
			if s < 0 {
				return start
			}
			start = s
			continue
		}
		break
	}
	return start
}

// binaryRewrites: ILIKE and the jsonb operators.
func binaryRewrites(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch {
		case t.kw("ILIKE"):
			l := prev(toks, i)
			not := l >= 0 && toks[l].kw("NOT")
			if not {
				l = prev(toks, l)
			}
			ls := exprBefore(toks, l)
			r := next(toks, i+1)
			re := exprAfter(toks, r)
			if ls < 0 || re < 0 {
				continue
			}
			repl := call("pursae_fold", clone(toks[ls:l+1]))
			if not {
				repl = append(repl, space(), ident("NOT"))
			}
			repl = append(repl, space(), ident("LIKE"), space())
			repl = append(repl, call("pursae_fold", clone(toks[r:re+1]))...)
			toks = replace(toks, ls, re, repl...)
			i = ls
		case t.kind == tOp && (t.text == "~" || t.text == "~*" || t.text == "!~" || t.text == "!~*"):
			l := prev(toks, i)
			ls := exprBefore(toks, l)
			r := next(toks, i+1)
			re := exprAfter(toks, r)
			if ls < 0 || re < 0 {
				continue
			}
			left, right := clone(toks[ls:l+1]), clone(toks[r:re+1])
			repl := call("regexp", right, left)
			if strings.HasSuffix(t.text, "*") {
				repl = call("pursae_regexp_i", left, right)
			}
			if strings.HasPrefix(t.text, "!") {
				repl = append([]token{ident("NOT"), space()}, repl...)
			}
			toks = replace(toks, ls, re, repl...)
			i = ls
		case t.kind == tOp && (t.text == "->>" || t.text == "#>>" || t.text == "#-" || t.text == "?" || t.text == "?|" || t.text == "?&" || t.text == "@>" || t.text == "<@"):
			l := prev(toks, i)
			ls := jsonChainBefore(toks, operandBefore(toks, l))
			r := next(toks, i+1)
			re := operandAfter(toks, r)
			if ls < 0 || re < 0 {
				continue
			}
			left, right := clone(toks[ls:l+1]), clone(toks[r:re+1])
			var repl []token
			switch t.text {
			case "->>":
				repl = call("pursae_jtext", left, right)
			case "#>>":
				repl = call("pursae_jtext_path", left, right)
			case "#-":
				repl = call("pursae_jdelete_path", left, right)
			case "?":
				repl = call("pursae_jhas", left, right)
			case "?|":
				repl = call("pursae_jhas_any", left, right)
			case "?&":
				repl = call("pursae_jhas_all", left, right)
			case "@>":
				repl = call("pursae_jcontains", left, right)
			case "<@":
				repl = call("pursae_jcontains", right, left)
			}
			toks = replace(toks, ls, re, repl...)
			i = ls
		}
	}
	return toks
}

// jsonChainBefore extends the operand starting at start over the -> / #> steps on its left:
// in a->'b'->>'c' the left operand of ->> is a->'b'.
func jsonChainBefore(toks []token, start int) int {
	for start >= 0 {
		p := prev(toks, start)
		if p < 0 || !(toks[p].is(tOp, "->") || toks[p].is(tOp, "#>")) {
			return start
		}
		s := operandBefore(toks, prev(toks, p))
		if s < 0 {
			return start
		}
		start = s
	}
	return start
}

// isJSONB reports whether the operand is plainly jsonb: a ::jsonb cast, a jsonb-building call, or
// a coalesce whose arguments are.
func isJSONB(op []token) bool {
	op = trimSpace(op)
	if len(op) == 0 {
		return false
	}
	if p := prev(op, len(op)); p >= 0 {
		if s := prev(op, p); s >= 0 && op[s].is(tOp, "::") && (op[p].kw("jsonb") || op[p].kw("json")) {
			return true
		}
	}
	if op[0].kind == tIdent {
		name := strings.ToLower(op[0].text)
		switch {
		case strings.HasPrefix(name, "jsonb_build") || name == "to_jsonb" || name == "jsonb_set" || name == "jsonb_strip_nulls" || name == "pursae_array_slice":
			return true
		case name == "coalesce":
			n := next(op, 1)
			if n < len(op) && op[n].is(tPunct, "(") {
				for _, a := range splitArgs(op[n+1 : len(op)-1]) {
					if isJSONB(a) {
						return true
					}
				}
			}
		}
	}
	return false
}

// jsonbConcat: a || b where either side is plainly jsonb → pursae_jconcat(a, b) (PostgreSQL's
// shallow merge, not SQLite's text concatenation). Runs before casts, which hide ::jsonb.
func jsonbConcat(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].is(tOp, "||") {
			continue
		}
		l := prev(toks, i)
		ls := operandBefore(toks, l)
		r := next(toks, i+1)
		re := operandAfter(toks, r)
		// a trailing ::jsonb belongs to the right operand
		if re >= 0 {
			if n := next(toks, re+1); n < len(toks) && toks[n].is(tOp, "::") {
				if _, e := castType(toks, n+1); e > 0 {
					re = e
				}
			}
		}
		if ls < 0 || re < 0 {
			continue
		}
		left, right := clone(toks[ls:l+1]), clone(toks[r:re+1])
		if !isJSONB(left) && !isJSONB(right) {
			continue
		}
		toks = replace(toks, ls, re, call("pursae_jconcat", left, right)...)
		i = ls
	}
	return toks
}

// anyAll: x op ANY(e) → x IN / NOT IN (SELECT value FROM json_each(e)) for = and <>; a json_array(…)
// list becomes a plain IN list.
func anyAll(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !(toks[i].kw("ANY") || toks[i].kw("ALL") || toks[i].kw("SOME")) {
			continue
		}
		o := prev(toks, i)
		if o < 0 || toks[o].kind != tOp {
			continue
		}
		n := next(toks, i+1)
		if n >= len(toks) || !toks[n].is(tPunct, "(") {
			continue
		}
		c := matchClose(toks, n)
		if c < 0 {
			continue
		}
		op, all := toks[o].text, toks[i].kw("ALL")
		var in string
		switch {
		case op == "=" && !all:
			in = "IN"
		case (op == "<>" || op == "!=") && all:
			in = "NOT IN"
		default:
			continue
		}
		inner := trimSpace(clone(toks[n+1 : c]))
		var list []token
		if len(inner) > 0 && inner[0].kw("json_array") {
			list = inner[2 : len(inner)-1] // the elements
		} else if len(inner) > 0 && inner[0].kw("SELECT") {
			list = inner // ANY (subquery)
		} else {
			list = append([]token{ident("SELECT"), space(), ident("value"), space(), ident("FROM"), space()}, call("json_each", inner)...)
		}
		repl := []token{ident(in), space(), punct("(")}
		repl = append(repl, list...)
		repl = append(repl, punct(")"))
		toks = replace(toks, o, c, repl...)
		i = o
	}
	return toks
}

// functionNames maps PostgreSQL functions onto SQLite or registered ones (same arguments).
var functionNames = map[string]string{
	"greatest":              "pursae_greatest",
	"least":                 "pursae_least",
	"string_agg":            "group_concat",
	"array_agg":             "json_group_array",
	"jsonb_agg":             "json_group_array",
	"json_agg":              "json_group_array",
	"jsonb_object_agg":      "json_group_object",
	"jsonb_build_object":    "json_object",
	"jsonb_build_array":     "json_array",
	"json_build_object":     "json_object",
	"jsonb_typeof":          "pursae_jsonb_typeof",
	"jsonb_set":             "pursae_jsonb_set",
	"jsonb_strip_nulls":     "pursae_jsonb_strip_nulls",
	"to_jsonb":              "pursae_to_jsonb",
	"jsonb_array_length":    "json_array_length",
	"date_trunc":            "pursae_date_trunc",
	"to_char":               "pursae_to_char",
	"char_length":           "length",
	"character_length":      "length",
	"strpos":                "instr",
	"random":                "pursae_random",
	"md5":                   "pursae_md5",
	"left":                  "pursae_left",
	"right":                 "pursae_right",
	"split_part":            "pursae_split_part",
	"starts_with":           "pursae_starts_with",
	"btrim":                 "trim",
	"regexp_replace":        "pursae_regexp_replace",
	"chr":                   "char",
	"sha256":                "pursae_sha256",
	"convert_to":            "pursae_convert_to",
	"encode":                "pursae_encode",
	"string_to_array":       "pursae_string_to_array",
	"array_to_string":       "pursae_array_to_string",
	"array_position":        "pursae_array_position",
	"cardinality":           "json_array_length",
	"array_length":          "pursae_array_length",
	"array_append":          "pursae_array_append",
	"bool_or":               "max",
	"bool_and":              "min",
	"every":                 "min",
	"clock_timestamp":       "now",
	"statement_timestamp":   "now",
	"transaction_timestamp": "now",
}

// functions renames calls and rewrites extract(field FROM x) → pursae_extract('field', x).
func functions(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind != tIdent {
			continue
		}
		n := next(toks, i+1)
		if n >= len(toks) || !toks[n].is(tPunct, "(") {
			continue
		}
		if p := prev(toks, i); p >= 0 && toks[p].is(tPunct, ".") {
			continue // a qualified name, not a builtin
		}
		name := strings.ToLower(t.text)
		if to, ok := functionNames[name]; ok {
			toks[i] = ident(to)
			continue
		}
		if name == "extract" || name == "date_part" {
			c := matchClose(toks, n)
			if c < 0 {
				continue
			}
			inner := toks[n+1 : c]
			var field, val []token
			if name == "extract" {
				for j := range inner {
					if inner[j].kw("FROM") {
						field, val = trimSpace(inner[:j]), trimSpace(inner[j+1:])
						break
					}
				}
				if field == nil {
					continue
				}
				field = []token{str(strings.ToLower(join(field)))}
			} else {
				parts := splitArgs(inner)
				if len(parts) != 2 {
					continue
				}
				field, val = trimSpace(parts[0]), trimSpace(parts[1])
			}
			toks = replace(toks, i, c, call("pursae_extract", field, clone(val))...)
		}
	}
	return toks
}

// isInterval reports an operand that is an interval: a pursae_interval / pursae_make_interval call.
func isInterval(op []token) bool {
	op = trimSpace(op)
	return len(op) > 0 && (op[0].kw("pursae_interval") || op[0].kw("pursae_make_interval"))
}

// intervalArithmetic: t + i, t - i (i an interval) → pursae_ts_add(t, i, ±1); i * n → pursae_interval_mul(i, n).
func intervalArithmetic(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind != tOp || (t.text != "+" && t.text != "-" && t.text != "*") {
			continue
		}
		l := prev(toks, i)
		ls := operandBefore(toks, l)
		r := next(toks, i+1)
		re := operandAfter(toks, r)
		if ls < 0 || re < 0 {
			continue
		}
		left, right := clone(toks[ls:l+1]), clone(toks[r:re+1])
		switch {
		case t.text == "*" && isInterval(left):
			toks = replace(toks, ls, re, call("pursae_interval_mul", left, right)...)
		case t.text == "*" && isInterval(right):
			toks = replace(toks, ls, re, call("pursae_interval_mul", right, left)...)
		case t.text != "*" && isInterval(right):
			sign := "1"
			if t.text == "-" {
				sign = "-1"
			}
			toks = replace(toks, ls, re, call("pursae_ts_add", left, right, []token{{tNumber, sign}})...)
		case t.text == "+" && isInterval(left):
			toks = replace(toks, ls, re, call("pursae_ts_add", right, left, []token{{tNumber, "1"}})...)
		default:
			continue
		}
		i = ls
	}
	return toks
}

// statements: TRUNCATE t → DELETE FROM t; SET CONSTRAINTS … → a no-op (foreign keys are checked
// per statement); UPDATE t a / DELETE FROM t a → … AS a; DELETE … USING x WHERE c → DELETE … WHERE
// EXISTS (SELECT 1 FROM x WHERE c).
func statements(toks []token) []token {
	first := next(toks, 0)
	if first >= len(toks) {
		return toks
	}
	switch {
	case toks[first].kw("TRUNCATE"):
		j := next(toks, first+1)
		if j < len(toks) && toks[j].kw("TABLE") {
			j = next(toks, j+1)
		}
		if j < len(toks) {
			end := j
			if n := next(toks, j+1); n < len(toks) && toks[n].is(tPunct, ".") {
				end = next(toks, n+1)
			}
			return append([]token{ident("DELETE"), space(), ident("FROM"), space()}, toks[j:end+1]...)
		}
	case toks[first].kw("SET"):
		if j := next(toks, first+1); j < len(toks) && toks[j].kw("CONSTRAINTS") {
			return []token{ident("SELECT"), space(), {tNumber, "1"}}
		}
	}
	for i := 0; i < len(toks); i++ {
		var name int
		switch {
		case toks[i].kw("UPDATE"):
			if p := prev(toks, i); p >= 0 && (toks[p].kw("DO") || toks[p].kw("FOR") || toks[p].kw("KEY") || toks[p].kw("NO")) {
				continue // ON CONFLICT … DO UPDATE, FOR [NO KEY] UPDATE
			}
			name = next(toks, i+1)
			if name < len(toks) && toks[name].kw("ONLY") {
				name = next(toks, name+1)
			}
		case toks[i].kw("DELETE"):
			f := next(toks, i+1)
			if f >= len(toks) || !toks[f].kw("FROM") {
				continue
			}
			name = next(toks, f+1)
		default:
			continue
		}
		if name >= len(toks) || (toks[name].kind != tIdent && toks[name].kind != tQuoted) {
			continue
		}
		end := name
		if n := next(toks, end+1); n < len(toks) && toks[n].is(tPunct, ".") {
			end = next(toks, n+1)
		}
		a := next(toks, end+1)
		alias := ""
		if a < len(toks) && toks[a].kind == tIdent && !isClauseWord(toks[a].text) {
			alias = toks[a].text
			toks = replace(toks, a, a, ident("AS"), space(), toks[a])
		} else if a < len(toks) && toks[a].kw("AS") {
			if n := next(toks, a+1); n < len(toks) && toks[n].kind == tIdent {
				alias = toks[n].text
			}
		}
		if alias != "" {
			toks = unqualifyReturning(toks, i, alias)
		}
		if toks[i].kw("DELETE") {
			toks = deleteUsing(toks, i)
		}
	}
	return toks
}

func isClauseWord(w string) bool {
	switch strings.ToUpper(w) {
	case "SET", "WHERE", "USING", "RETURNING", "AS", "FROM", "ON", "ORDER", "LIMIT":
		return true
	}
	return false
}

func deleteUsing(toks []token, del int) []token {
	depth := 0
	using, where, ret := -1, -1, len(toks)
	for j := del; j < len(toks); j++ {
		t := toks[j]
		if t.is(tPunct, "(") {
			depth++
		} else if t.is(tPunct, ")") {
			depth--
			if depth < 0 {
				ret = min(ret, j)
				break
			}
		}
		if depth != 0 {
			continue
		}
		switch {
		case t.kw("USING") && using < 0:
			using = j
		case t.kw("WHERE") && using >= 0 && where < 0:
			where = j
		case t.kw("RETURNING") || t.is(tPunct, ";"):
			ret = min(ret, j)
		}
	}
	if using < 0 || where < 0 {
		return toks
	}
	from := clone(trimSpace(toks[using+1 : where]))
	cond := clone(trimSpace(toks[where+1 : ret]))
	repl := []token{ident("WHERE"), space(), ident("EXISTS"), space(), punct("("), ident("SELECT"), space(), {tNumber, "1"}, space(), ident("FROM"), space()}
	repl = append(repl, from...)
	repl = append(repl, space(), ident("WHERE"), space())
	repl = append(repl, cond...)
	repl = append(repl, punct(")"), space())
	return replace(toks, using, ret-1, repl...)
}

// tableFunctions: unnest(a, b) [WITH ORDINALITY] [AS] t(c1, c2[, n]) and the jsonb set-returning
// functions in FROM / JOIN → a json_each subquery with the same alias and columns.
func tableFunctions(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		name := strings.ToLower(toks[i].text)
		if toks[i].kind != tIdent {
			continue
		}
		var cols []string // default column names
		switch name {
		case "unnest":
			cols = []string{"unnest"}
		case "jsonb_array_elements_text", "jsonb_array_elements", "json_array_elements_text", "json_array_elements":
			cols = []string{"value"}
		case "jsonb_object_keys", "json_object_keys":
			cols = []string{name}
		case "jsonb_each_text", "jsonb_each", "json_each_text":
			cols = []string{"key", "value"}
		default:
			continue
		}
		p := prev(toks, i)
		if p >= 0 && toks[p].kw("LATERAL") {
			p = prev(toks, p)
		}
		inSelectList := p >= 0 && toks[p].kw("SELECT")
		if p < 0 || !(toks[p].kw("FROM") || toks[p].kw("JOIN") || inSelectList || (toks[p].is(tPunct, ",") && inFromList(toks, p))) {
			continue
		}
		o := next(toks, i+1)
		if o >= len(toks) || !toks[o].is(tPunct, "(") {
			continue
		}
		c := matchClose(toks, o)
		if c < 0 {
			continue
		}
		args := splitArgs(toks[o+1 : c])
		if !inSelectList && name != "unnest" && len(args) == 1 && correlated(args[0]) {
			toks = directJSONEach(toks, i, c, name, args[0])
			continue
		}
		if inSelectList { // SELECT jsonb_array_elements_text(x) → SELECT value FROM json_each(x)
			if len(args) != 1 {
				continue
			}
			col := "value"
			if strings.HasSuffix(name, "keys") {
				col = "key"
			}
			repl := append([]token{ident(col), space(), ident("FROM"), space()}, call("json_each", clone(trimSpace(args[0])))...)
			toks = replace(toks, i, c, repl...)
			continue
		}
		end := c
		ordinality := false
		if j := next(toks, end+1); j < len(toks) && toks[j].kw("WITH") {
			if k := next(toks, j+1); k < len(toks) && toks[k].kw("ORDINALITY") {
				ordinality, end = true, k
			}
		}
		alias := ""
		var aliasCols []string
		j := next(toks, end+1)
		if j < len(toks) && toks[j].kw("AS") {
			j = next(toks, j+1)
		}
		if j < len(toks) && (toks[j].kind == tIdent || toks[j].kind == tQuoted) && !isClauseWord(toks[j].text) &&
			!toks[j].kw("JOIN") && !toks[j].kw("LEFT") && !toks[j].kw("INNER") && !toks[j].kw("CROSS") && !toks[j].kw("GROUP") {
			alias, end = toks[j].text, j
			if k := next(toks, j+1); k < len(toks) && toks[k].is(tPunct, "(") {
				kc := matchClose(toks, k)
				for _, a := range splitArgs(toks[k+1 : kc]) {
					aliasCols = append(aliasCols, join(trimSpace(a)))
				}
				end = kc
			} else if len(cols) == 1 && (name != "unnest" || len(args) == 1) {
				aliasCols = []string{alias} // a one-column function AS t: the column is named t
			}
		}
		if alias == "" {
			alias = name
		}
		// columns: the alias list, else the defaults
		var sel []token
		colName := func(k int, def string) string {
			if k < len(aliasCols) {
				return aliasCols[k]
			}
			return def
		}
		var from []token
		switch {
		case name == "unnest":
			for k, a := range args {
				j := "j" + strconv.Itoa(k)
				if k > 0 {
					sel = append(sel, punct(","), space())
					from = append(from, space(), ident("JOIN"), space())
				}
				def := "unnest"
				if len(args) > 1 {
					def = "unnest" + strconv.Itoa(k+1)
				}
				sel = append(sel, ident(j+".value"), space(), ident("AS"), space(), ident(colName(k, def)))
				from = append(from, call("json_each", clone(trimSpace(a)))...)
				from = append(from, space(), ident(j))
				if k > 0 {
					from = append(from, space(), ident("ON"), space(), ident(j+".key"), space(), token{tOp, "="}, space(), ident("j0.key"))
				}
			}
			if ordinality {
				sel = append(sel, punct(","), space(), ident("j0.key"), space(), token{tOp, "+"}, space(), token{tNumber, "1"}, space(), ident("AS"), space(), ident(colName(len(args), "ordinality")))
			}
		default:
			if len(args) != 1 {
				continue
			}
			from = append(call("json_each", clone(trimSpace(args[0]))), space(), ident("j0"))
			for k, def := range cols {
				src := "j0.value"
				if !strings.HasSuffix(name, "_text") && !strings.HasSuffix(name, "keys") {
					src = "json_quote(j0.value)" // jsonb, not text
				}
				if def == "key" || strings.HasSuffix(name, "keys") {
					src = "j0.key"
				}
				if k > 0 {
					sel = append(sel, punct(","), space())
				}
				sel = append(sel, ident(src), space(), ident("AS"), space(), ident(colName(k, def)))
			}
			if ordinality {
				sel = append(sel, punct(","), space(), ident("j0.key"), space(), token{tOp, "+"}, space(), token{tNumber, "1"}, space(), ident("AS"), space(), ident(colName(len(cols), "ordinality")))
			}
		}
		repl := []token{punct("("), ident("SELECT"), space()}
		repl = append(repl, sel...)
		repl = append(repl, space(), ident("FROM"), space())
		repl = append(repl, from...)
		repl = append(repl, punct(")"), space(), ident("AS"), space(), ident(alias))
		toks = replace(toks, i, end, repl...)
	}
	return toks
}

// trimFrom: trim([both|leading|trailing] [chars] FROM s) → trim/ltrim/rtrim(s[, chars]).
func trimFrom(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].kw("trim") {
			continue
		}
		o := next(toks, i+1)
		if o >= len(toks) || !toks[o].is(tPunct, "(") {
			continue
		}
		c := matchClose(toks, o)
		inner := toks[o+1 : c]
		f := -1
		for j, t := range inner {
			if t.kw("FROM") {
				f = j
				break
			}
		}
		if f < 0 {
			continue
		}
		head := trimSpace(inner[:f])
		fn := "trim"
		if len(head) > 0 {
			switch {
			case head[0].kw("BOTH"):
				head = trimSpace(head[1:])
			case head[0].kw("LEADING"):
				fn, head = "ltrim", trimSpace(head[1:])
			case head[0].kw("TRAILING"):
				fn, head = "rtrim", trimSpace(head[1:])
			}
		}
		args := [][]token{clone(trimSpace(inner[f+1:]))}
		if len(head) > 0 {
			args = append(args, clone(head))
		}
		toks = replace(toks, i, c, call(fn, args...)...)
	}
	return toks
}

// jsonbMinus: x - 'key', x - $n (text), x - json_array(…)/ARRAY(…) → pursae_jremove(x, keys). A text
// on the right of a minus can only be a jsonb key removal; arithmetic never subtracts text.
func jsonbMinus(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].is(tOp, "-") {
			continue
		}
		r := next(toks, i+1)
		if r >= len(toks) {
			continue
		}
		re := operandAfter(toks, r)
		right := toks[r : re+1]
		isKey := toks[r].kind == tString || toks[r].kw("json_array") || toks[r].kw("ARRAY") ||
			(toks[r].kw("CAST") && len(right) > 3 && right[len(right)-2].kw("TEXT"))
		if !isKey || re < 0 {
			continue
		}
		l := prev(toks, i)
		ls := operandBefore(toks, l)
		if ls < 0 {
			continue
		}
		toks = replace(toks, ls, re, call("pursae_jremove", clone(toks[ls:l+1]), clone(right))...)
		i = ls
	}
	return toks
}

// offsetWithoutLimit: SQLite needs a LIMIT before OFFSET; LIMIT -1 is "all".
func offsetWithoutLimit(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].kw("OFFSET") {
			continue
		}
		depth, hasLimit := 0, false
		for j := i - 1; j >= 0; j-- {
			t := toks[j]
			if t.is(tPunct, ")") {
				depth++
			} else if t.is(tPunct, "(") {
				if depth == 0 {
					break
				}
				depth--
			}
			if depth == 0 && (t.kw("LIMIT") || t.kw("SELECT")) {
				hasLimit = t.kw("LIMIT")
				break
			}
		}
		if !hasLimit {
			toks = replace(toks, i, i, ident("LIMIT"), space(), token{tNumber, "-1"}, space(), ident("OFFSET"))
			i += 4
		}
	}
	return toks
}

// arraySubqueries: ARRAY(SELECT e FROM …) → (SELECT json_group_array(pursae_a) FROM (SELECT e AS pursae_a FROM …)).
func arraySubqueries(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].kw("ARRAY") && !toks[i].kw("array") {
			continue
		}
		o := next(toks, i+1)
		if o >= len(toks) || !toks[o].is(tPunct, "(") {
			continue
		}
		c := matchClose(toks, o)
		inner := trimSpace(clone(toks[o+1 : c]))
		if len(inner) == 0 || !inner[0].kw("SELECT") {
			continue
		}
		// alias the first select expression: before its top-level comma or FROM
		depth, at := 0, -1
		for j := 1; j < len(inner); j++ {
			t := inner[j]
			if t.is(tPunct, "(") {
				depth++
			} else if t.is(tPunct, ")") {
				depth--
			}
			if depth == 0 && (t.kw("FROM") || t.is(tPunct, ",")) {
				at = j
				break
			}
		}
		if at < 0 {
			at = len(inner)
		}
		sub := append(clone(inner[:at]), space(), ident("AS"), space(), ident("pursae_a"), space())
		sub = append(sub, inner[at:]...)
		repl := []token{punct("("), ident("SELECT"), space()}
		repl = append(repl, call("json_group_array", []token{ident("pursae_a")})...)
		repl = append(repl, space(), ident("FROM"), space(), punct("("))
		repl = append(repl, sub...)
		repl = append(repl, punct(")"), punct(")"))
		toks = replace(toks, i, c, repl...)
	}
	return toks
}

// insertSelectConflict: SQLite reads INSERT … SELECT … ON CONFLICT only when the SELECT has a WHERE
// (the ON would otherwise start a join); add WHERE true where it has none.
func insertSelectConflict(toks []token) []token {
	first := next(toks, 0)
	if first >= len(toks) || !toks[first].kw("INSERT") {
		return toks
	}
	depth, sel, where := 0, -1, false
	for i := first; i < len(toks); i++ {
		t := toks[i]
		if t.is(tPunct, "(") {
			depth++
		} else if t.is(tPunct, ")") {
			depth--
		}
		if depth != 0 {
			continue
		}
		switch {
		case t.kw("SELECT") && sel < 0:
			sel = i
		case t.kw("WHERE") && sel >= 0:
			where = true
		case t.kw("ON") && sel >= 0 && !where:
			if n := next(toks, i+1); n < len(toks) && toks[n].kw("CONFLICT") {
				return replace(toks, i, i, ident("WHERE"), space(), ident("true"), space(), ident("ON"))
			}
		}
	}
	return toks
}

// ddl: in CREATE TABLE / ALTER TABLE, serial types become integer (an INTEGER PRIMARY KEY is
// SQLite's rowid) and a DEFAULT that calls a function is parenthesised, as SQLite requires.
func ddl(toks []token) []token {
	first := next(toks, 0)
	if first >= len(toks) || !(toks[first].kw("CREATE") || toks[first].kw("ALTER")) {
		return toks
	}
	for i := 0; i < len(toks); i++ {
		switch {
		case toks[i].kw("bigserial") || toks[i].kw("serial") || toks[i].kw("smallserial"):
			toks[i] = ident("integer")
		case toks[i].kw("DEFAULT"):
			n := next(toks, i+1)
			if n < len(toks) && toks[n].kind == tIdent {
				if o := next(toks, n+1); o < len(toks) && toks[o].is(tPunct, "(") {
					c := matchClose(toks, o)
					expr := clone(toks[n : c+1])
					toks = replace(toks, n, c, append(append([]token{punct("(")}, expr...), punct(")"))...)
				}
			}
		}
	}
	return toks
}

// inFromList reports whether the comma at i separates items of a FROM list: scanning back at the
// same depth, FROM comes before any SELECT, WHERE or other clause word.
func inFromList(toks []token, i int) bool {
	depth := 0
	for j := i - 1; j >= 0; j-- {
		t := toks[j]
		if t.is(tPunct, ")") {
			depth++
			continue
		}
		if t.is(tPunct, "(") {
			if depth == 0 {
				return false
			}
			depth--
			continue
		}
		if depth != 0 || t.kind != tIdent {
			continue
		}
		switch strings.ToUpper(t.text) {
		case "FROM":
			return true
		case "SELECT", "WHERE", "SET", "VALUES", "GROUP", "ORDER", "HAVING", "RETURNING", "ON":
			return false
		}
	}
	return false
}

// unqualifyReturning drops "alias." in the top-level RETURNING clause of the statement starting at
// i: SQLite's RETURNING names the target table's columns without its alias.
func unqualifyReturning(toks []token, i int, alias string) []token {
	depth := 0
	for j := i; j < len(toks); j++ {
		t := toks[j]
		if t.is(tPunct, "(") {
			depth++
		} else if t.is(tPunct, ")") {
			if depth == 0 {
				return toks
			}
			depth--
		}
		if depth == 0 && t.kw("RETURNING") {
			for k := j + 1; k+1 < len(toks); k++ {
				if toks[k].is(tPunct, ")") && depth == 0 {
					break
				}
				if toks[k].kind == tIdent && strings.EqualFold(toks[k].text, alias) && toks[k+1].is(tPunct, ".") &&
					(k == 0 || !toks[k-1].is(tPunct, ".")) {
					toks = replace(toks, k, k+1)
				}
			}
			return toks
		}
	}
	return toks
}

// correlated reports whether an argument refers to a column (a name that is not a function call or
// keyword): a FROM subquery cannot see the outer row in SQLite, a table-valued function can.
func correlated(arg []token) bool {
	for i, t := range arg {
		if t.kind != tIdent && t.kind != tQuoted {
			continue
		}
		if n := next(arg, i+1); n < len(arg) && arg[n].is(tPunct, "(") {
			continue // a call
		}
		switch strings.ToUpper(t.text) {
		case "NULL", "TRUE", "FALSE", "AS", "AND", "OR", "NOT", "CASE", "WHEN", "THEN", "ELSE", "END", "IS", "IN":
			continue
		}
		return true
	}
	return false
}

// directJSONEach rewrites a correlated set-returning jsonb function at [i, c] (with its alias) to
// json_each(arg) AS alias and the alias' columns elsewhere in the statement to json_each's:
// value / key, ordinality → (key + 1).
func directJSONEach(toks []token, i, c int, name string, arg []token) []token {
	end := c
	ordinality := false
	if j := next(toks, end+1); j < len(toks) && toks[j].kw("WITH") {
		if k := next(toks, j+1); k < len(toks) && toks[k].kw("ORDINALITY") {
			ordinality, end = true, k
		}
	}
	j := next(toks, end+1)
	if j < len(toks) && toks[j].kw("AS") {
		j = next(toks, j+1)
	}
	alias := "je"
	var cols []string
	if j < len(toks) && (toks[j].kind == tIdent || toks[j].kind == tQuoted) && !isClauseWord(toks[j].text) && !toks[j].kw("JOIN") {
		alias, end = toks[j].text, j
		if k := next(toks, j+1); k < len(toks) && toks[k].is(tPunct, "(") {
			kc := matchClose(toks, k)
			for _, a := range splitArgs(toks[k+1 : kc]) {
				cols = append(cols, join(trimSpace(a)))
			}
			end = kc
		}
	}
	src := []string{"value"}
	switch {
	case strings.HasSuffix(name, "keys"):
		src = []string{"key"}
	case strings.Contains(name, "each"):
		src = []string{"key", "value"}
	}
	if ordinality {
		src = append(src, "ordinality")
	}
	jsonValue := !strings.HasSuffix(name, "_text") // jsonb_array_elements / jsonb_each give jsonb, not text
	target := map[string]string{}                  // column name → its json_each expression
	for k, sname := range src {
		expr := alias + "." + sname
		if sname == "value" && jsonValue {
			expr = "json_quote(" + expr + ")"
		}
		if sname == "ordinality" {
			expr = "(" + alias + ".key + 1)"
		}
		if k < len(cols) {
			target[strings.ToLower(cols[k])] = expr
		} else if len(src) == 1 && len(cols) == 0 {
			target[strings.ToLower(alias)] = expr // a one-column function: its alias is its column
		} else {
			target[sname] = expr
		}
	}
	repl := append(call("json_each", clone(trimSpace(arg))), space(), ident("AS"), space(), ident(alias))
	toks = replace(toks, i, end, repl...)
	declEnd := i + len(repl) - 1
	// the alias is visible in the (sub)query that holds the function: rewrite only there
	from, to := 0, len(toks)-1
	depth := 0
	for k := i - 1; k >= 0; k-- {
		if toks[k].is(tPunct, ")") {
			depth++
		} else if toks[k].is(tPunct, "(") {
			if depth == 0 {
				from, to = k, matchClose(toks, k)
				break
			}
			depth--
		}
	}
	for k := from; k <= to && k < len(toks); k++ {
		if k >= i && k <= declEnd {
			continue
		}
		t := toks[k]
		if t.kind != tIdent {
			continue
		}
		// alias.col
		if strings.EqualFold(t.text, alias) && k+2 < len(toks) && toks[k+1].is(tPunct, ".") {
			if e, ok := target[strings.ToLower(toks[k+2].text)]; ok {
				toks = replace(toks, k, k+2, ident(e))
			}
			continue
		}
		// a bare column name (not qualified, not a call)
		if k > 0 && toks[k-1].is(tPunct, ".") {
			continue
		}
		if n := next(toks, k+1); n < len(toks) && (toks[n].is(tPunct, "(") || toks[n].is(tPunct, ".")) {
			continue
		}
		if e, ok := target[strings.ToLower(t.text)]; ok {
			toks[k] = ident(e)
		}
	}
	return toks
}

// arraySlices: x[a:b], x[a:], x[:b] → pursae_array_slice(x, a[, b]) (1-based, inclusive, as PostgreSQL;
// arrays are JSON). A NULL bound gives NULL, as in PostgreSQL.
func arraySlices(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].is(tPunct, "[") {
			continue
		}
		c := matchClose(toks, i)
		if c < 0 {
			continue
		}
		colon, depth := -1, 0
		for j := i + 1; j < c; j++ {
			switch {
			case toks[j].is(tPunct, "(") || toks[j].is(tPunct, "["):
				depth++
			case toks[j].is(tPunct, ")") || toks[j].is(tPunct, "]"):
				depth--
			case depth == 0 && toks[j].is(tOp, ":"):
				colon = j
			}
		}
		e := prev(toks, i)
		if e < 0 || toks[e].kind == tOp || (toks[e].kind == tIdent && isOperatorKeyword(toks[e].text)) {
			continue // not a subscript
		}
		start := operandBefore(toks, e)
		if start < 0 {
			continue
		}
		if p := prev(toks, start); p >= 0 && toks[p].is(tOp, "::") {
			continue // the [] of an array type: x::bigint[]
		}
		if colon < 0 { // x[n]: one element, 1-based
			idx := trimSpace(clone(toks[i+1 : c]))
			toks = replace(toks, start, c, call("pursae_array_get", clone(toks[start:e+1]), idx)...)
			i = start
			continue
		}
		lo := trimSpace(clone(toks[i+1 : colon]))
		hi := trimSpace(clone(toks[colon+1 : c]))
		if len(lo) == 0 {
			lo = []token{{tNumber, "1"}}
		}
		args := [][]token{clone(toks[start : e+1]), lo}
		if len(hi) > 0 {
			args = append(args, hi)
		}
		toks = replace(toks, start, c, call("pursae_array_slice", args...)...)
		i = start
	}
	return toks
}

// withinGroup: percentile_cont(p) WITHIN GROUP (ORDER BY e [ASC|DESC]) → pursae_percentile_cont(e, p)
// (DESC reads the fraction from the other end).
func withinGroup(toks []token) []token {
	for i := 0; i < len(toks); i++ {
		if !toks[i].kw("percentile_cont") && !toks[i].kw("percentile_disc") {
			continue
		}
		o := next(toks, i+1)
		if o >= len(toks) || !toks[o].is(tPunct, "(") {
			continue
		}
		c := matchClose(toks, o)
		w := next(toks, c+1)
		g := next(toks, w+1)
		o2 := next(toks, g+1)
		if w >= len(toks) || !toks[w].kw("WITHIN") || g >= len(toks) || !toks[g].kw("GROUP") || o2 >= len(toks) || !toks[o2].is(tPunct, "(") {
			continue
		}
		c2 := matchClose(toks, o2)
		inner := trimSpace(toks[o2+1 : c2])
		if len(inner) < 3 || !inner[0].kw("ORDER") || !inner[next(inner, 1)].kw("BY") {
			continue
		}
		expr := trimSpace(inner[next(inner, 1)+1:])
		frac := clone(trimSpace(toks[o+1 : c]))
		if n := len(expr); n > 0 && expr[n-1].kw("DESC") {
			expr = trimSpace(expr[:n-1])
			frac = append([]token{{tNumber, "1"}, space(), {tOp, "-"}, space(), punct("(")}, append(frac, punct(")"))...)
		} else if n > 0 && expr[n-1].kw("ASC") {
			expr = trimSpace(expr[:n-1])
		}
		name := "pursae_" + strings.ToLower(toks[i].text)
		toks = replace(toks, i, c2, call(name, clone(expr), frac)...)
	}
	return toks
}
