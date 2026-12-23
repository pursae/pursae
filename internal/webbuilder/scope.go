package webbuilder

import (
	"slices"
	"strings"
)

// Scoped stylesheets. Three stylesheets can meet on one page of the site: the theme's, the
// builder's (wb.css with its global reset) and an imported design's own. Each is written as if it
// had the page to itself, so on a page that mixes them the front end prints copies whose rules
// reach only their own part (webbuilder_partscss.go in internal/server).
//
// ScopeCSS adds a :where() guard to the subject of every selector. A :where() counts nothing, so
// the rules keep their specificity, their order and their cascade layer: inside its part a scoped
// stylesheet behaves exactly as the original does.

// CSSScope says which elements the rules of a stylesheet may still match.
type CSSScope struct {
	// Within: only these elements and what is in them. Rules for the document itself (html, body,
	// :root, :host) go to these elements, without a font: they keep the page's.
	Within []string
	// Except: every element but these and what is in them. Rules for the document stay.
	Except []string
	// Rem is written instead of the unit rem ("1.5rem" → "calc(1.5*<Rem>)"), and a font-size of the
	// document element becomes the custom property RemVar: a design that sets the root font size
	// (html{font-size:62.5%}) would scale every rem of the page. "" leaves both alone.
	Rem string
}

// RemVar holds the root font size of a scoped design (CSSScope.Rem).
const RemVar = "--wb-code-rem"

func (sc CSSScope) guard() string {
	list := func(sel []string) string {
		all := make([]string, 0, 2*len(sel))
		for _, s := range sel {
			all = append(all, s, s+" *")
		}
		return strings.Join(all, ",")
	}
	if len(sc.Within) > 0 {
		return ":where(" + list(sc.Within) + ")"
	}
	return ":where(:not(" + list(sc.Except) + "))"
}

// ScopeCSS is css with every rule limited to the scope.
func ScopeCSS(css string, sc CSSScope) string {
	css, _ = stripCSSComments(css)
	var b strings.Builder
	b.Grow(len(css) + len(css)/2)
	scopeRules(&b, css, sc, sc.guard(), 0)
	return b.String()
}

// scopeNestMax bounds how deep blocks are followed; deeper ones are dropped (no stylesheet nests so far).
const scopeNestMax = 32

func scopeRules(b *strings.Builder, src string, sc CSSScope, guard string, depth int) {
	if depth > scopeNestMax {
		return
	}
	for _, it := range splitCSSItems(src) {
		text := strings.TrimSpace(it.text)
		switch {
		case it.stray:
		case !it.block:
			if text != "" {
				if depth > 0 && text[0] != '@' {
					text = scopeRem(text, sc)
				}
				b.WriteString(text)
				b.WriteByte(';')
			}
		case strings.HasPrefix(text, "--"): // a custom property whose value is a {block}
			b.WriteString(text + "{" + it.body + "}")
		case strings.HasPrefix(text, "@"):
			b.WriteString(text)
			b.WriteByte('{')
			switch name, _ := atRuleName(text); name {
			case "media", "supports", "layer", "container", "document", "-moz-document", "scope", "starting-style":
				scopeRules(b, it.body, sc, guard, depth+1)
			case "keyframes", "-webkit-keyframes", "-moz-keyframes", "-o-keyframes":
				b.WriteString(scopeRem(it.body, sc))
			default: // @font-face, @property, @counter-style …: nothing in them selects elements
				b.WriteString(it.body)
			}
			b.WriteByte('}')
		default:
			sels := splitSelectors(text)
			if sc.Rem != "" && strings.Contains(strings.ToLower(it.body), "font-size") {
				sels = scopeRootSize(b, sels, it.body, sc)
			}
			if len(sels) == 0 {
				continue
			}
			out, body := make([]string, 0, len(sels)), it.body
			for _, sel := range sels {
				scoped := scopeSelector(sel, sc, guard)
				if !slices.Contains(out, scoped) { // html and :host become the same elements
					out = append(out, scoped)
				}
				if len(sc.Within) > 0 && (documentElement(sel) || strings.EqualFold(strings.TrimSpace(sel), "body")) {
					body = dropFont(body)
				}
			}
			b.WriteString(strings.Join(out, ",") + "{")
			scopeRules(b, body, sc, guard, depth+1)
			b.WriteByte('}')
		}
	}
}

// dropFont is a declaration list without its font declarations.
func dropFont(body string) string {
	var b strings.Builder
	for _, it := range splitCSSItems(body) {
		if it.block || it.stray {
			continue
		}
		if name, _, _ := strings.Cut(it.text, ":"); !strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), "font") {
			b.WriteString(it.text + ";")
		}
	}
	return b.String()
}

// scopeRootSize writes the rules of a body that sets the font size of the document element or of
// <body>, and gives back the selectors it left. The document element's size becomes RemVar, which
// <body> takes on as it would have inherited it; a relative size of <body> is one of RemVar.
func scopeRootSize(b *strings.Builder, sels []string, body string, sc CSSScope) (rest []string) {
	decls := func(size func(v string) string) string {
		var d strings.Builder
		for _, it := range splitCSSItems(body) {
			text := strings.TrimSpace(it.text)
			if it.block || it.stray || text == "" {
				continue
			}
			if name, value, ok := strings.Cut(text, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "font-size") {
				text = size(value)
			} else {
				text = scopeRem(text, sc)
			}
			if text != "" {
				d.WriteString(text + ";")
			}
		}
		return d.String()
	}
	for _, sel := range sels {
		switch {
		case documentElement(sel):
			b.WriteString(strings.TrimSpace(sel) + "{" + decls(func(v string) string {
				if size := rootFontSize(v); size != "" {
					return RemVar + ":" + size
				}
				return ""
			}) + "}:where(body){font-size:" + sc.Rem + "}")
		case strings.EqualFold(strings.TrimSpace(sel), "body"):
			b.WriteString("body{" + decls(func(v string) string {
				if n, ok := strings.CutSuffix(strings.TrimSpace(v), "%"); ok && isCSSNumber(n) {
					return "font-size:calc(" + n + "*.01*" + sc.Rem + ")"
				}
				if n, ok := strings.CutSuffix(strings.TrimSpace(v), "em"); ok && isCSSNumber(n) {
					return "font-size:calc(" + n + "*" + sc.Rem + ")"
				}
				return "font-size:" + scopeRem(strings.TrimSpace(v), sc)
			}) + "}")
		default:
			rest = append(rest, sel)
		}
	}
	return rest
}

// rootFontSize is a root font-size as a length: "62.5%" → "calc(62.5*.01rem)". "" for a keyword.
func rootFontSize(v string) string {
	v, _, _ = strings.Cut(v, "!") // !important
	v = strings.ToLower(strings.TrimSpace(v))
	for _, unit := range []string{"%", "rem", "em"} {
		if n, ok := strings.CutSuffix(v, unit); ok && isCSSNumber(n) {
			if unit == "%" {
				return "calc(" + n + "*.01rem)"
			}
			return n + "rem"
		}
	}
	if v == "" || (v[0] != '.' && (v[0] < '0' || v[0] > '9') && !strings.Contains(v, "(")) {
		return ""
	}
	return v
}

func isCSSNumber(s string) bool {
	dot, digit := false, false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] >= '0' && s[i] <= '9':
			digit = true
		case s[i] == '.' && !dot:
			dot = true
		default:
			return false
		}
	}
	return digit
}

// SetsRootFontSize reports whether a rule of css gives the document element a font size.
func SetsRootFontSize(css string) bool {
	css, _ = stripCSSComments(css)
	var walk func(src string, depth int) bool
	walk = func(src string, depth int) bool {
		if depth > scopeNestMax {
			return false
		}
		for _, it := range splitCSSItems(src) {
			if !it.block {
				continue
			}
			text := strings.TrimSpace(it.text)
			if strings.HasPrefix(text, "@") {
				if walk(it.body, depth+1) {
					return true
				}
				continue
			}
			for _, sel := range splitSelectors(text) {
				if !documentElement(sel) {
					continue
				}
				for _, d := range splitCSSItems(it.body) {
					if name, v, ok := strings.Cut(d.text, ":"); ok && !d.block && strings.EqualFold(strings.TrimSpace(name), "font-size") && rootFontSize(v) != "" {
						return true
					}
				}
			}
		}
		return false
	}
	return strings.Contains(strings.ToLower(css), "font-size") && walk(css, 0)
}

// documentElement reports whether a selector is the document element alone (html, :root).
func documentElement(sel string) bool {
	sel = strings.ToLower(strings.TrimSpace(sel))
	return sel == "html" || sel == ":root"
}

// scopeRem replaces the rem lengths of declarations, outside strings and url().
func scopeRem(s string, sc CSSScope) string {
	if sc.Rem == "" || !strings.Contains(strings.ToLower(s), "rem") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		ch := s[i]
		switch {
		case ch == '\\' && i+1 < len(s):
			b.WriteString(s[i : i+2])
			i += 2
		case ch == '"' || ch == '\'':
			_, end, _ := readCSSString(s, i)
			b.WriteString(s[i:end])
			i = end
		case cssNameChar(ch) && (ch < '0' || ch > '9') && ch != '-': // an identifier, with its digits
			end := cssIdentEnd(s, i)
			if strings.EqualFold(s[i:end], "url") && end < len(s) && s[end] == '(' {
				if j := strings.IndexByte(s[end:], ')'); j >= 0 {
					end += j + 1
				}
			}
			b.WriteString(s[i:end])
			i = end
		case ch >= '0' && ch <= '9' || ch == '.' || ch == '-' || ch == '+':
			j := i
			if ch == '-' || ch == '+' {
				j++
			}
			n := j
			for n < len(s) && (s[n] >= '0' && s[n] <= '9' || s[n] == '.') {
				n++
			}
			switch {
			case n == j && ch == '-': // "--name" or "-webkit-…"
				end := max(cssIdentEnd(s, i), i+1)
				b.WriteString(s[i:end])
				i = end
			case n > j && n+3 <= len(s) && strings.EqualFold(s[n:n+3], "rem") && (n+3 == len(s) || !cssNameChar(s[n+3])):
				b.WriteString("calc(" + s[i:n] + "*" + sc.Rem + ")")
				i = n + 3
			default:
				end := max(n, i+1)
				if n > j && n < len(s) && cssNameChar(s[n]) { // another unit
					end = cssIdentEnd(s, n)
				}
				b.WriteString(s[i:end])
				i = end
			}
		default:
			b.WriteByte(ch)
			i++
		}
	}
	return b.String()
}

// scopeSelector puts the guard on the subject of one selector: after its last compound, before a
// pseudo-element (".a::before" → ".a:where(…)::before").
func scopeSelector(sel string, sc CSSScope, guard string) string {
	sel = strings.TrimSpace(sel)
	switch strings.ToLower(sel) {
	case "":
		return sel
	case "html", "body", ":root", ":host":
		if len(sc.Within) > 0 {
			return ":where(" + strings.Join(sc.Within, ",") + ")"
		}
		return sel
	}
	at := pseudoElementAt(sel)
	return sel[:at] + guard + sel[at:]
}

// pseudoElementAt is where the selector's pseudo-element starts, or its length without one.
func pseudoElementAt(sel string) int {
	depth := 0
	for i := 0; i < len(sel); i++ {
		switch sel[i] {
		case '\\':
			i++
		case '"', '\'':
			_, end, _ := readCSSString(sel, i)
			i = end - 1
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ':':
			if depth > 0 {
				continue
			}
			if i+1 < len(sel) && sel[i+1] == ':' {
				return i
			}
			switch end := cssIdentEnd(sel, i+1); strings.ToLower(sel[i+1 : end]) {
			case "before", "after", "first-line", "first-letter": // written with one colon
				return i
			}
		}
	}
	return len(sel)
}

// splitSelectors splits a selector list at its commas, outside brackets and strings.
func splitSelectors(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"', '\'':
			_, end, _ := readCSSString(s, i)
			i = end - 1
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}
