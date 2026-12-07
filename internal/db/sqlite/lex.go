package sqlite

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A small lexer for the PostgreSQL the code writes, enough to rewrite it for SQLite without touching
// string literals, quoted names or comments.

type tokKind uint8

const (
	tSpace  tokKind = iota // white space and comments
	tIdent                 // name or keyword, unquoted
	tQuoted                // "quoted name"
	tString                // 'string' (also E'…')
	tNumber                // 123, 1.5
	tParam                 // $1
	tOp                    // operator: = <> || ->> :: @> ? …
	tPunct                 // ( ) , ; [ ] .
)

type token struct {
	kind tokKind
	text string
}

func (t token) is(kind tokKind, text string) bool {
	return t.kind == kind && strings.EqualFold(t.text, text)
}

// kw reports whether t is the keyword (or name) word, any case.
func (t token) kw(word string) bool { return t.kind == tIdent && strings.EqualFold(t.text, word) }

const opChars = "+-*/<>=~!@#%^&|`?"

// knownOps are the multi-character operators PostgreSQL code here uses; a longer run of operator
// characters is split into them (and single characters) from the left.
var knownOps = []string{"->>", "#>>", "#-", "@@", "::", "->", "#>", "||", "<>", "!=", ">=", "<=", "@>", "<@", "?|", "?&", "!~*", "!~", "~*", "=>", "&&"}

func lex(s string) []token {
	var out []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			j := i
			for j < len(s) && strings.IndexByte(" \t\n\r\f", s[j]) >= 0 {
				j++
			}
			out = append(out, token{tSpace, s[i:j]})
			i = j
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				j = len(s) - i
			}
			out = append(out, token{tSpace, s[i : i+j]})
			i += j
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				j = len(s) - i - 2
			} else {
				j += 2
			}
			out = append(out, token{tSpace, s[i : i+2+j]})
			i += 2 + j
		case c == '\'' || ((c == 'E' || c == 'e') && i+1 < len(s) && s[i+1] == '\''):
			j := i
			if c != '\'' {
				j++
			}
			j++
			for j < len(s) {
				if s[j] == '\\' && c != '\'' {
					j += 2
					continue
				}
				if s[j] == '\'' {
					if j+1 < len(s) && s[j+1] == '\'' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			lit := s[i:min(j, len(s))]
			if c != '\'' && len(lit) >= 3 && lit[len(lit)-1] == '\'' {
				// E'…' (backslash escapes): SQLite has no such literal and would read the E as a
				// column name; the decoded text goes out as a plain literal.
				out = append(out, str(decodeEString(lit[2:len(lit)-1])))
			} else {
				out = append(out, token{tString, lit})
			}
			i = j
		case c == '"':
			j := i + 1
			for j < len(s) {
				if s[j] == '"' {
					if j+1 < len(s) && s[j+1] == '"' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			out = append(out, token{tQuoted, s[i:min(j, len(s))]})
			i = j
		case c == '$' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9':
			j := i + 1
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			out = append(out, token{tParam, s[i:j]})
			i = j
		case c >= '0' && c <= '9' || (c == '.' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9'):
			j := i
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.' || s[j] == 'e' || s[j] == 'E' ||
				((s[j] == '+' || s[j] == '-') && (s[j-1] == 'e' || s[j-1] == 'E'))) {
				if s[j] == '.' && j+1 < len(s) && s[j+1] == '.' {
					break
				}
				j++
			}
			out = append(out, token{tNumber, s[i:j]})
			i = j
		case strings.IndexByte("(),;[].", c) >= 0:
			out = append(out, token{tPunct, s[i : i+1]})
			i++
		case c == ':' && i+1 < len(s) && s[i+1] == ':':
			out = append(out, token{tOp, "::"})
			i += 2
		case strings.IndexByte(opChars, c) >= 0:
			j := i
			for j < len(s) && strings.IndexByte(opChars, s[j]) >= 0 {
				j++
			}
			out = append(out, splitOps(s[i:j])...)
			i = j
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == '_' || unicode.IsLetter(r) {
				j := i + size
				for j < len(s) {
					r, size := utf8.DecodeRuneInString(s[j:])
					if r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
						break
					}
					j += size
				}
				out = append(out, token{tIdent, s[i:j]})
				i = j
			} else {
				out = append(out, token{tOp, s[i : i+size]})
				i += size
			}
		}
	}
	return out
}

func splitOps(run string) []token {
	var out []token
	for run != "" {
		n := 1
		for _, op := range knownOps {
			if strings.HasPrefix(run, op) && len(op) > n {
				n = len(op)
			}
		}
		out = append(out, token{tOp, run[:n]})
		run = run[n:]
	}
	return out
}

func join(toks []token) string {
	var b strings.Builder
	for _, t := range toks {
		b.WriteString(t.text)
	}
	return b.String()
}

// next returns the index of the first non-space token at or after i (len(toks) when none).
func next(toks []token, i int) int {
	for i < len(toks) && toks[i].kind == tSpace {
		i++
	}
	return i
}

// prev returns the index of the last non-space token before i (-1 when none).
func prev(toks []token, i int) int {
	i--
	for i >= 0 && toks[i].kind == tSpace {
		i--
	}
	return i
}

// matchClose returns the index of the bracket closing the one at i ('(' or '[').
func matchClose(toks []token, i int) int {
	open, close := toks[i].text, ")"
	if open == "[" {
		close = "]"
	}
	depth := 0
	for j := i; j < len(toks); j++ {
		if toks[j].kind != tPunct {
			continue
		}
		switch toks[j].text {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// matchOpen returns the index of the bracket opening the one closing at i.
func matchOpen(toks []token, i int) int {
	close, open := toks[i].text, "("
	if close == "]" {
		open = "["
	}
	depth := 0
	for j := i; j >= 0; j-- {
		if toks[j].kind != tPunct {
			continue
		}
		switch toks[j].text {
		case close:
			depth++
		case open:
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// operandBefore returns the start index of the primary expression that ends at the non-space
// token end (inclusive): a parenthesised group or a call f(…)/CAST(…), a bracket subscript, a
// qualified name a.b.c, a literal or a parameter.
func operandBefore(toks []token, end int) int {
	i := end
	if i < 0 {
		return -1
	}
	for {
		t := toks[i]
		switch {
		case t.kw("END"):
			o := matchCase(toks, i)
			if o < 0 {
				return -1
			}
			return o
		case t.kind == tPunct && (t.text == ")" || t.text == "]"):
			o := matchOpen(toks, i)
			if o < 0 {
				return -1
			}
			i = o
			p := prev(toks, i)
			if p >= 0 && (toks[p].kind == tIdent || toks[p].kind == tQuoted) && !isOperatorKeyword(toks[p].text) {
				i = p // a call: f(…), or a qualified call schema.f(…) below
			} else if p >= 0 && toks[p].kind == tPunct && toks[p].text == "]" {
				i = p // a[1][2]
				continue
			}
		case t.kind == tIdent || t.kind == tQuoted || t.kind == tString || t.kind == tNumber || t.kind == tParam:
		default:
			return -1
		}
		// a qualified name: x.y
		p := prev(toks, i)
		if p >= 1 && toks[p].kind == tPunct && toks[p].text == "." {
			q := prev(toks, p)
			if q >= 0 && (toks[q].kind == tIdent || toks[q].kind == tQuoted) {
				i = q
				continue
			}
		}
		// a type after :: — the operand is the whole cast, x::jsonb, $1::numeric(19,4), x::text[]
		if p >= 1 && toks[p].is(tOp, "::") {
			if s := operandBefore(toks, prev(toks, p)); s >= 0 {
				return s
			}
		}
		return i
	}
}

// isOperatorKeyword reports words that may stand before a parenthesis without being a function
// name: (x) after IN, ANY, AND, … is a group or a list, not a call.
func isOperatorKeyword(w string) bool {
	switch strings.ToUpper(w) {
	case "AND", "OR", "NOT", "IN", "ANY", "ALL", "SOME", "EXISTS", "SELECT", "WHERE", "FROM", "ON", "AS",
		"WHEN", "THEN", "ELSE", "CASE", "BY", "HAVING", "VALUES", "SET", "RETURNING", "USING", "IS", "LIKE",
		"ILIKE", "BETWEEN", "JOIN", "INTO", "OVER", "FILTER", "WITH", "UNION", "INTERSECT", "EXCEPT", "LIMIT", "OFFSET":
		return true
	}
	return false
}

// operandAfter returns the end index (inclusive) of the primary expression starting at the
// non-space token start: a call f(…), a group, a qualified name, a literal or a parameter, with
// following subscripts and :: casts.
func operandAfter(toks []token, start int) int {
	i := start
	if i >= len(toks) {
		return -1
	}
	t := toks[i]
	switch {
	case t.kw("CASE"):
		i = matchEnd(toks, i)
	case t.kind == tPunct && (t.text == "(" || t.text == "["):
		i = matchClose(toks, i)
	case t.kind == tIdent || t.kind == tQuoted:
		for {
			n := next(toks, i+1)
			if n < len(toks) && toks[n].kind == tPunct && toks[n].text == "." {
				m := next(toks, n+1)
				if m < len(toks) && (toks[m].kind == tIdent || toks[m].kind == tQuoted || toks[m].is(tOp, "*")) {
					i = m
					continue
				}
			}
			if n < len(toks) && toks[n].kind == tPunct && toks[n].text == "(" && !isOperatorKeyword(t.text) {
				i = matchClose(toks, n)
			}
			break
		}
	case t.kind == tString || t.kind == tNumber || t.kind == tParam:
	case t.kind == tOp && (t.text == "-" || t.text == "+"):
		n := next(toks, i+1)
		return operandAfter(toks, n)
	default:
		return -1
	}
	if i < 0 {
		return -1
	}
	for {
		n := next(toks, i+1)
		if n < len(toks) && toks[n].kind == tPunct && toks[n].text == "[" {
			i = matchClose(toks, n)
			if i < 0 {
				return -1
			}
			continue
		}
		return i
	}
}

// matchCase returns the index of the CASE that the END at i closes.
func matchCase(toks []token, i int) int {
	depth := 0
	for j := i; j >= 0; j-- {
		switch {
		case toks[j].kw("END"):
			depth++
		case toks[j].kw("CASE"):
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// matchEnd returns the index of the END closing the CASE at i.
func matchEnd(toks []token, i int) int {
	depth := 0
	for j := i; j < len(toks); j++ {
		switch {
		case toks[j].kw("CASE"):
			depth++
		case toks[j].kw("END"):
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// decodeEString decodes the body of a PostgreSQL E'…' literal: ” and \' are quotes, \b \f \n \r
// \t the control characters, \ooo octal, \xhh hex and \uXXXX / \UXXXXXXXX Unicode escapes; any
// other escaped character stands for itself.
func decodeEString(body string) string {
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == '\'' && i+1 < len(body) && body[i+1] == '\'' {
			b.WriteByte('\'')
			i++
			continue
		}
		if c != '\\' || i+1 >= len(body) {
			b.WriteByte(c)
			continue
		}
		i++
		switch e := body[i]; e {
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'x':
			j := i + 1
			for j < len(body) && j < i+3 && isHex(body[j]) {
				j++
			}
			if j == i+1 {
				b.WriteByte('x')
				continue
			}
			n, _ := strconv.ParseUint(body[i+1:j], 16, 8)
			b.WriteByte(byte(n))
			i = j - 1
		case 'u', 'U':
			w := 4
			if e == 'U' {
				w = 8
			}
			if i+1+w > len(body) {
				b.WriteByte(e)
				continue
			}
			n, err := strconv.ParseUint(body[i+1:i+1+w], 16, 32)
			if err != nil {
				b.WriteByte(e)
				continue
			}
			b.WriteRune(rune(n))
			i += w
		default:
			if e >= '0' && e <= '7' {
				j := i
				for j < len(body) && j < i+3 && body[j] >= '0' && body[j] <= '7' {
					j++
				}
				n, _ := strconv.ParseUint(body[i:j], 8, 16)
				b.WriteByte(byte(n))
				i = j - 1
				continue
			}
			b.WriteByte(e)
		}
	}
	return b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
