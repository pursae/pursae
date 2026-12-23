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
	// Except: elements that no rule may match, nor anything in them: the page's own content inside the
	// wrappers a design's header opens and its footer closes. Without Within every other element of
	// the page stays as it is, the document too: a design's page between a header and a footer of
	// another look.
	Except []string
	// Design: the stylesheet is an imported design's and Within its header or footer on a page of
	// another look. What the part would have inherited from the design's own html and body (font,
	// colors, custom properties) and their background color go to the part; their layout does not.
	// A root font size (html{font-size:62.5%}) becomes RemVar, which every rem is a multiple of.
	Design bool
	// Import changes the address of an @import, to a scoped copy (nil: leave it).
	Import func(url string) string
}

// Attributes of the element around a scoped header or footer (webbuilder_designscope.go): the designs
// it holds, and whether it holds the page's content too, inside the design's own wrappers.
const (
	AttrDesign      = "data-wb-design"
	AttrDesignShell = "data-wb-design-shell"
)

// DesignScope is the scope of the header or footer of design key.
func DesignScope(key string) CSSScope {
	return CSSScope{Design: true, Within: []string{"[" + AttrDesign + `~="` + key + `"]`}, Except: []string{"#content.site-main"}}
}

// PageScope is the scope of a design's page whose header or footer (or a popup on it) is not of the
// design: they keep their own look.
func PageScope() CSSScope {
	return CSSScope{Except: []string{".wb-part", ".wb-popup", "[" + AttrDesign + "]"}}
}

// RemVar holds the root font size of a scoped design (CSSScope.Design).
const RemVar = "--wb-code-rem"

const designRem = "var(" + RemVar + ",1rem)"

func (sc CSSScope) guard() string {
	all := make([]string, 0, 2*len(sc.Within))
	for _, s := range sc.Within {
		all = append(all, s, s+" *")
	}
	no := make([]string, 0, 2*len(sc.Except))
	for _, s := range sc.Except {
		no = append(no, s, s+" *")
	}
	switch {
	case len(sc.Except) == 0:
		return ":where(" + strings.Join(all, ",") + ")"
	case len(sc.Within) == 0:
		return ":where(:not(" + strings.Join(no, ",") + "))"
	}
	return ":where(:is(" + strings.Join(all, ",") + "):not(" + strings.Join(no, ",") + "))"
}

// root is the selector of the scope's own elements.
func (sc CSSScope) root() string { return ":where(" + strings.Join(sc.Within, ",") + ")" }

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
				if name, _ := atRuleName(text); name == "import" && sc.Import != nil {
					text = cssImportURL(text, sc.Import)
				} else if depth > 0 && text[0] != '@' {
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
			var part, rest []string // selectors of the document, which become the part's own; the others
			html := false
			for _, sel := range splitSelectors(text) {
				sel = strings.TrimSpace(sel)
				kind := documentSelector(sel)
				if len(sc.Within) == 0 && kind != selElement { // the document stays the design's
					rest = append(rest, sel)
					continue
				}
				switch kind {
				case selElement:
					rest = append(rest, scopeSelector(sel, sc, guard))
					if sc.Design && onlyProperties(it.body) { // .dark{--bg:#000} may be set on <html>
						rest = append(rest, sel+" "+sc.root())
					}
				case selDocument:
					html = html || !strings.HasSuffix(strings.ToLower(sel), "body")
					if !slices.Contains(part, sc.root()) {
						part = append(part, sc.root())
					}
				case selDocumentState: // body.dark
					if sc.Design {
						part = append(part, sel+" "+sc.root())
					}
				}
			}
			if len(part) > 0 {
				body, paint := dropFont(it.body), ""
				if sc.Design {
					body, paint = designRoot(it.body, html, sc)
				}
				if body != "" {
					b.WriteString(strings.Join(part, ",") + "{" + body + "}")
				}
				if paint != "" { // the design's page color, behind its header or footer or on its wrapper
					sels := make([]string, 0, 2*len(part))
					for _, sel := range part {
						sels = append(sels, sel+">:where(header,footer,nav)", sel+":where(["+AttrDesignShell+"])>*")
					}
					b.WriteString(":where(" + strings.Join(sels, ",") + "){" + paint + "}")
				}
			}
			if len(rest) > 0 {
				b.WriteString(strings.Join(rest, ",") + "{")
				scopeRules(b, it.body, sc, guard, depth+1)
				b.WriteByte('}')
			}
		}
	}
}

// cssImportURL is an @import rule with its address changed by fn.
func cssImportURL(rule string, fn func(string) string) string {
	i := len("@import")
	for i < len(rule) && (rule[i] == ' ' || rule[i] == '\n' || rule[i] == '\t' || rule[i] == '\r') {
		i++
	}
	if i+4 <= len(rule) && strings.EqualFold(rule[i:i+4], "url(") {
		i += 4
	}
	for i < len(rule) && rule[i] == ' ' {
		i++
	}
	if i >= len(rule) {
		return rule
	}
	end := 0
	if q := rule[i]; q == '"' || q == '\'' {
		i++
		end = strings.IndexByte(rule[i:], q)
	} else {
		end = strings.IndexAny(rule[i:], ") \n\t")
	}
	if end < 0 {
		return rule
	}
	return rule[:i] + fn(rule[i:i+end]) + rule[i+end:]
}

// onlyProperties reports whether a declaration list sets custom properties and nothing else.
func onlyProperties(body string) bool {
	n := 0
	for _, it := range splitCSSItems(body) {
		text := strings.TrimSpace(it.text)
		if text == "" && !it.block {
			continue
		}
		if !strings.HasPrefix(text, "--") {
			return false
		}
		n++
	}
	return n > 0
}

// designRootProps are the declarations of html and body that reach the elements in them. visibility is
// left out: designs hide <body> until their script has run, and show it with a class on <body>.
var designRootProps = map[string]bool{"color": true, "line-height": true, "letter-spacing": true, "word-spacing": true, "white-space": true,
	"word-break": true, "overflow-wrap": true, "word-wrap": true, "hyphens": true, "direction": true, "cursor": true, "quotes": true, "tab-size": true,
	"color-scheme": true, "accent-color": true, "caret-color": true,
	"-webkit-font-smoothing": true, "-moz-osx-font-smoothing": true, "-webkit-tap-highlight-color": true, "-webkit-text-size-adjust": true}

// designRoot is what a design's rule for html (or body) leaves for its header or footer: what the
// part inherits, and the page color behind it. The part's root has no box of its own (display:
// contents, so a sticky header still sticks to the page), so the color goes to the elements in it.
func designRoot(body string, html bool, sc CSSScope) (inherit, paint string) {
	var b, bg strings.Builder
	for _, it := range splitCSSItems(body) {
		name, value, ok := strings.Cut(it.text, ":")
		name, value = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)
		if it.block || it.stray || !ok || strings.EqualFold(value, "inherit") { // body{line-height:inherit}: what html left
			continue
		}
		lower := strings.ToLower(value)
		switch {
		case name == "font-size":
			switch size := rootFontSize(value); {
			case size == "":
			case html: // the size every rem of the design is measured in; its own rem is the page's
				b.WriteString(RemVar + ":" + size + ";font-size:" + size + ";")
			default: // body{font-size:160%} is relative to the design's root size
				b.WriteString("font-size:" + scopeRem(size, sc) + ";")
			}
		case strings.HasPrefix(name, "--"), strings.HasPrefix(name, "font"), strings.HasPrefix(name, "text-"), strings.HasPrefix(name, "list-style"), designRootProps[name]:
			b.WriteString(name + ":" + scopeRem(value, sc) + ";")
		case name == "background-color", name == "background" && !strings.Contains(lower, "url(") && !strings.Contains(lower, "gradient("):
			bg.WriteString(name + ":" + value + ";")
		}
	}
	return b.String(), bg.String()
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

// Kinds of selectors (documentSelector).
const (
	selElement       = iota // elements of the page
	selDocument             // html, body, :root or :host itself
	selDocumentState        // one of them in a state: body.dark, :root[data-theme=dark]
	selDocumentOther        // a pseudo-element of theirs: body::before
)

// documentSelector says whether a selector is about the document's own elements.
func documentSelector(sel string) int {
	end, plain := documentPrefix(sel)
	switch {
	case end == 0 || strings.TrimSpace(sel[end:]) != "":
		return selElement
	case pseudoElementAt(sel) < len(sel):
		return selDocumentOther
	case plain:
		return selDocument
	}
	return selDocumentState
}

// documentPrefix is where a selector's leading compounds for html, body, :root and :host end (0
// without one), and whether they are those names alone.
func documentPrefix(sel string) (end int, plain bool) {
	plain = true
	for i := 0; i < len(sel); {
		for i < len(sel) && (sel[i] == ' ' || sel[i] == '\n' || sel[i] == '\t' || sel[i] == '\r' || sel[i] == '\f' || sel[i] == '>') {
			i++
		}
		n := cssCompoundEnd(sel, i)
		text := strings.ToLower(sel[i:n])
		name := ""
		for _, d := range []string{"html", "body", ":root", ":host"} {
			if strings.HasPrefix(text, d) && (len(text) == len(d) || !cssNameChar(text[len(d)]) && text[len(d)] != '(') {
				name = d
			}
		}
		if name == "" {
			break
		}
		end, plain = n, plain && text == name
		i = n
	}
	return end, plain
}

// cssCompoundEnd is the end of the compound selector that starts at i.
func cssCompoundEnd(sel string, i int) int {
	depth := 0
	for ; i < len(sel); i++ {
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
		case ' ', '\n', '\t', '\r', '\f', '>', '+', '~':
			if depth <= 0 {
				return i
			}
		}
	}
	return len(sel)
}

// scopeRem replaces the rem lengths of declarations, outside strings and url().
func scopeRem(s string, sc CSSScope) string {
	if !sc.Design || !strings.Contains(strings.ToLower(s), "rem") {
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
				b.WriteString("calc(" + s[i:n] + "*" + designRem + ")")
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
// pseudo-element (".a::before" → ".a:where(…)::before"). "body > header" of a design means the
// part's own top elements.
func scopeSelector(sel string, sc CSSScope, guard string) string {
	if end, _ := documentPrefix(sel); sc.Design && end > 0 && strings.HasPrefix(strings.TrimSpace(sel[end:]), ">") {
		sel = sel[:end] + " " + sc.root() + sel[end:]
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
