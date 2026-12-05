package themejson

import (
	"regexp"
	"strings"
)

const cssSpace = " \t\n"

var commaSpaces = regexp.MustCompile(`[ \t\n]*,[ \t\n]*`)

// fastSelector reports whether a selector has none of the characters after which a comma may not
// separate selectors (strcspn( $selector, '/\'"(<\\' ) === strlen).
func fastSelector(s string) bool { return !strings.ContainsAny(s, "/'\"(<\\") }

// appendToSelector is append_to_selector: "h1, h2" + ".x" → "h1.x, h2.x".
func appendToSelector(selector, toAppend string) string {
	if !strings.Contains(selector, ",") {
		return strings.Trim(selector, cssSpace) + toAppend
	}
	if fastSelector(selector) {
		return commaSpaces.ReplaceAllLiteralString(strings.Trim(selector, cssSpace), toAppend+", ") + toAppend
	}
	parts := splitSelectorList(selector)
	for i := range parts {
		parts[i] += toAppend
	}
	return strings.Join(parts, ", ")
}

// prependToSelector is prepend_to_selector: "h1, h2" with ".x " → ".x h1, .x h2".
func prependToSelector(selector, toPrepend string) string {
	if !strings.Contains(selector, ",") {
		return toPrepend + strings.Trim(selector, cssSpace)
	}
	if fastSelector(selector) {
		return toPrepend + commaSpaces.ReplaceAllLiteralString(strings.Trim(selector, cssSpace), ", "+toPrepend)
	}
	parts := splitSelectorList(selector)
	for i := range parts {
		parts[i] = toPrepend + parts[i]
	}
	return strings.Join(parts, ", ")
}

// splitSelectorList is split_selector_list: top-level selectors of a list, trimmed; commas inside
// parentheses, strings, comments and escapes do not split.
func splitSelectorList(selector string) []string {
	if !strings.Contains(selector, ",") {
		return []string{strings.Trim(selector, cssSpace)}
	}
	var out []string
	n := len(selector)
	depth, at, wasAt := 0, 0, 0
	for at < n {
		rel := strings.IndexAny(selector[at:], "/,'\"()<-\\")
		if rel < 0 {
			break
		}
		next := at + rel
		c := selector[next]
		switch {
		case c == '\\':
			at = min(next+2, n)
			continue
		case c == '(' || c == ')':
			if c == '(' {
				depth++
			} else {
				depth--
			}
			at = next + 1
			continue
		case c == '\'' || c == '"':
			end := next + 1
			for end < n {
				r := strings.IndexAny(selector[end:], string(c)+"\\")
				if r < 0 {
					end = n
					break
				}
				end += r
				if selector[end] == '\\' {
					end += 2
					continue
				}
				end++
				break
			}
			at = end
			continue
		case c == '/' && next+1 < n && selector[next+1] == '*':
			if e := strings.Index(selector[next+1:], "*/"); e >= 0 {
				at = next + 1 + e + 2
			} else {
				at = n
			}
			continue
		case c == '<' && strings.HasPrefix(selector[next:], "<!--"):
			at = next + 4
			continue
		case c == '-' && strings.HasPrefix(selector[next:], "-->"):
			at = next + 3
			continue
		case c == ',' && depth == 0:
			out = append(out, strings.Trim(selector[wasAt:next], cssSpace))
			at = next + 1
			wasAt = at
			continue
		}
		at = next + 1
	}
	if wasAt < n {
		out = append(out, strings.Trim(selector[wasAt:], cssSpace))
	}
	return out
}

// scopeSelector is scope_selector: ".a, .b" scoping "> .x, .y" → ".a > .x, .a .y, .b > .x, .b .y".
func scopeSelector(scope, selector string) string {
	if scope == "" || selector == "" {
		return selector
	}
	var out []string
	for _, outer := range splitSelectorList(scope) {
		for _, inner := range splitSelectorList(selector) {
			switch {
			case outer != "" && inner != "":
				out = append(out, outer+" "+inner)
			case outer == "":
				out = append(out, inner)
			default:
				out = append(out, outer)
			}
		}
	}
	return strings.Join(out, ", ")
}

// kebabCase is _wp_to_kebab_case (lodash kebabCase): words split on case changes, digits and
// non-alphanumerics, lower-cased, joined by "-".
func kebabCase(s string) string {
	// WordPress' regexp: split into words of [A-Z]?[a-z]+, [A-Z]+(?![a-z]), [0-9]+ … The common cases
	// in theme.json slugs: "accent-1", "x-large", "fontFamilies", "sansSerif", "4-3", "fira-code".
	var words []string
	var cur []rune
	runes := []rune(s)
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	isUpper := func(r rune) bool { return r >= 'A' && r <= 'Z' }
	isLower := func(r rune) bool { return r >= 'a' && r <= 'z' }
	isDigit := func(r rune) bool { return r >= '0' && r <= '9' }
	for i, r := range runes {
		switch {
		case isDigit(r):
			if len(cur) > 0 && !isDigit(cur[len(cur)-1]) {
				flush()
			}
			cur = append(cur, r)
		case isLower(r):
			if len(cur) > 0 && isDigit(cur[len(cur)-1]) {
				flush()
			}
			cur = append(cur, r)
		case isUpper(r):
			if len(cur) > 0 {
				last := cur[len(cur)-1]
				// "fooBar" → foo|Bar; "HTMLParser" → HTML|Parser (upper followed by lower starts a word).
				if isLower(last) || isDigit(last) || (isUpper(last) && i+1 < len(runes) && isLower(runes[i+1])) {
					flush()
				}
			}
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return strings.Join(words, "-")
}
