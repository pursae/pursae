package fseref

import (
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"sort"
	"strings"
	"testing"

	nethtml "golang.org/x/net/html"
)

// NormalizeHTML returns markup in a canonical form, one token per line, so that two renderings that
// differ only in insignificant ways compare equal:
//
//   - attributes sorted by name, values re-escaped the same way; class tokens sorted and deduplicated;
//     style declarations trimmed ("a: b ;" → "a:b"), their order kept;
//   - void elements printed without a closing slash;
//   - comments dropped;
//   - text outside <pre>, <textarea>, <script> and <style>: whitespace runs collapsed and trimmed,
//     whitespace-only text dropped (indentation between tags does not count, nor does the presence of
//     a space between two inline elements — the one difference this normalizer hides).
//
// Everything else — tag names and nesting, attribute values, text, class names (including the
// wp-container-* / wp-elements-* hashes) — must match exactly.
func NormalizeHTML(s string) (string, error) {
	z := nethtml.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	raw := 0 // depth inside pre/textarea/script/style
	for {
		tt := z.Next()
		switch tt {
		case nethtml.ErrorToken:
			if errors.Is(z.Err(), io.EOF) {
				return b.String(), nil
			}
			return "", z.Err()
		case nethtml.CommentToken:
			continue
		case nethtml.DoctypeToken:
			b.WriteString("<!DOCTYPE " + strings.ToLower(string(z.Token().Data)) + ">\n")
		case nethtml.TextToken:
			text := string(z.Text())
			if raw == 0 {
				text = strings.Join(strings.Fields(text), " ")
				if text == "" {
					continue
				}
				text = html.EscapeString(html.UnescapeString(text))
			}
			b.WriteString(text + "\n")
		case nethtml.StartTagToken, nethtml.SelfClosingTagToken:
			t := z.Token()
			b.WriteString(startTag(t) + "\n")
			if tt == nethtml.StartTagToken && rawText[t.Data] {
				raw++
			}
		case nethtml.EndTagToken:
			t := z.Token()
			if voidElements[t.Data] {
				continue // </br> and the like: not a real end tag
			}
			if rawText[t.Data] && raw > 0 {
				raw--
			}
			b.WriteString("</" + t.Data + ">\n")
		}
	}
}

var rawText = map[string]bool{"pre": true, "textarea": true, "script": true, "style": true}

var voidElements = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
	"img": true, "input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}

func startTag(t nethtml.Token) string {
	attrs := make([]string, 0, len(t.Attr))
	for _, a := range t.Attr {
		key := a.Key
		if a.Namespace != "" {
			key = a.Namespace + ":" + key
		}
		val := a.Val
		switch key {
		case "class":
			val = strings.Join(sortedUnique(strings.Fields(val)), " ")
		case "style":
			val = normalizeDecls(val)
		}
		attrs = append(attrs, key+`="`+html.EscapeString(val)+`"`)
	}
	sort.Strings(attrs)
	if len(attrs) == 0 {
		return "<" + t.Data + ">"
	}
	return "<" + t.Data + " " + strings.Join(attrs, " ") + ">"
}

func sortedUnique(list []string) []string {
	sort.Strings(list)
	out := list[:0]
	for i, s := range list {
		if i == 0 || s != list[i-1] {
			out = append(out, s)
		}
	}
	return out
}

var (
	cssComment    = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssImportant  = regexp.MustCompile(`\s*!\s*important$`)
	selCombinator = regexp.MustCompile(`\s*([>+~,])\s*`)
)

// normalizeDecls normalizes a declaration list ("color: red ; margin:0 !important;").
func normalizeDecls(body string) string {
	var out []string
	for _, d := range splitTop(body, ';') {
		d = strings.TrimSpace(d)
		i := strings.IndexByte(d, ':')
		if d == "" || i < 0 {
			continue
		}
		prop := strings.TrimSpace(d[:i])
		if !strings.HasPrefix(prop, "--") { // custom property names are case-sensitive
			prop = strings.ToLower(prop)
		}
		val := strings.Join(strings.Fields(d[i+1:]), " ")
		val = cssImportant.ReplaceAllString(val, " !important")
		out = append(out, prop+":"+val)
	}
	return strings.Join(out, ";")
}

// splitTop splits s on sep outside parentheses, brackets and quotes.
func splitTop(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case c == sep && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// NormalizeCSS returns a stylesheet in a canonical form, one rule per line, rule order kept (it decides
// the cascade): comments dropped, whitespace in selectors and at-rule preludes collapsed (no spaces around
// combinators and commas), declarations normalized as in a style attribute, empty rules dropped.
func NormalizeCSS(css string) string {
	var b strings.Builder
	writeRules(&b, cssComment.ReplaceAllString(css, ""), "")
	return b.String()
}

func writeRules(b *strings.Builder, css, indent string) {
	for i := 0; i < len(css); {
		// Prelude: up to '{' or a statement-ending ';' (@import, @charset).
		j := i
		depth := 0
		var quote byte
		for ; j < len(css); j++ {
			c := css[j]
			if quote != 0 {
				if c == '\\' {
					j++
				} else if c == quote {
					quote = 0
				}
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
			} else if c == '(' {
				depth++
			} else if c == ')' {
				depth--
			} else if depth == 0 && (c == '{' || c == ';') {
				break
			}
		}
		prelude := strings.Join(strings.Fields(css[i:min(j, len(css))]), " ")
		if j >= len(css) {
			if prelude != "" {
				b.WriteString(indent + prelude + "\n")
			}
			return
		}
		if css[j] == ';' {
			if prelude != "" {
				b.WriteString(indent + prelude + ";\n")
			}
			i = j + 1
			continue
		}
		// Body: up to the matching '}'.
		k, level := j+1, 1
		quote = 0
		for ; k < len(css) && level > 0; k++ {
			c := css[k]
			if quote != 0 {
				if c == '\\' {
					k++
				} else if c == quote {
					quote = 0
				}
				continue
			}
			switch c {
			case '"', '\'':
				quote = c
			case '{':
				level++
			case '}':
				level--
			}
		}
		body := css[j+1 : k-1]
		if level > 0 {
			body = css[j+1:]
		}
		if strings.HasPrefix(prelude, "@") {
			prelude = strings.Join(strings.Fields(prelude), " ")
		} else {
			prelude = selCombinator.ReplaceAllString(prelude, "$1")
		}
		if len(splitTop(body, '{')) > 1 {
			var inner strings.Builder
			writeRules(&inner, body, indent+"  ")
			if inner.Len() > 0 {
				b.WriteString(indent + prelude + "{\n" + inner.String() + indent + "}\n")
			}
		} else if decls := normalizeDecls(body); decls != "" {
			b.WriteString(indent + prelude + "{" + decls + "}\n")
		}
		i = k
	}
}

// Diff compares two normalized texts line by line and returns a readable diff ("" when equal): "-" lines
// are WordPress' (want), "+" lines Pursae's (got), with two lines of context, at most maxLines lines.
func Diff(want, got string, maxLines int) string {
	if want == got {
		return ""
	}
	a := strings.Split(strings.TrimSuffix(want, "\n"), "\n")
	bl := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	// Longest common subsequence table (the inputs are a few thousand lines at most).
	n, m := len(a), len(bl)
	lcs := make([][]int32, n+1)
	for i := range lcs {
		lcs[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == bl[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	type op struct {
		kind byte
		line string
	}
	var ops []op
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && a[i] == bl[j]:
			ops = append(ops, op{' ', a[i]})
			i++
			j++
		case i < n && (j == m || lcs[i+1][j] >= lcs[i][j+1]):
			ops = append(ops, op{'-', a[i]})
			i++
		default:
			ops = append(ops, op{'+', bl[j]})
			j++
		}
	}
	// Print the changed lines and two lines of context around each; "…" marks skipped lines.
	const context = 2
	show := make([]bool, len(ops))
	for k, o := range ops {
		if o.kind != ' ' {
			for x := max(0, k-context); x <= min(len(ops)-1, k+context); x++ {
				show[x] = true
			}
		}
	}
	var out []string
	prev := -1
	for k, o := range ops {
		if !show[k] {
			continue
		}
		if prev >= 0 && k > prev+1 {
			out = append(out, "…")
		}
		prev = k
		out = append(out, string(o.kind)+" "+o.line)
		if maxLines > 0 && len(out) >= maxLines {
			out = append(out, fmt.Sprintf("… (diff cut at %d lines)", maxLines))
			break
		}
	}
	return strings.Join(out, "\n")
}

// CompareHTML reports (t.Error) when got does not render the same markup as want.
func CompareHTML(t testing.TB, label, want, got string) bool {
	t.Helper()
	w, err := NormalizeHTML(want)
	if err != nil {
		t.Fatalf("%s: reference HTML: %v", label, err)
	}
	g, err := NormalizeHTML(got)
	if err != nil {
		t.Errorf("%s: HTML: %v", label, err)
		return false
	}
	if d := Diff(w, g, 80); d != "" {
		t.Errorf("%s: HTML differs from WordPress (- WordPress, + Pursae):\n%s", label, d)
		return false
	}
	return true
}

// CompareCSS reports (t.Error) when got is not the same stylesheet as want.
func CompareCSS(t testing.TB, label, want, got string) bool {
	t.Helper()
	if d := Diff(NormalizeCSS(want), NormalizeCSS(got), 80); d != "" {
		t.Errorf("%s: CSS differs from WordPress (- WordPress, + Pursae):\n%s", label, d)
		return false
	}
	return true
}
