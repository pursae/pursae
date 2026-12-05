package blocksupports

import (
	"html"
	"strings"
)

// tagProcessor is the part of WP_HTML_Tag_Processor block supports use: walk the start tags of a
// fragment, read the class attribute, add class names.
type tagProcessor struct {
	html       string
	start, end int  // current tag [start, end)
	closer     bool // the current tag is an end tag
	name       string
	at         int // scan position
}

func newTagProcessor(s string) *tagProcessor { return &tagProcessor{html: s, start: -1} }

// nextTag moves to the next start tag (or, with closers, any tag); false at the end.
func (p *tagProcessor) nextTag(visitClosers bool) bool {
	s := p.html
	for p.at < len(s) {
		i := strings.IndexByte(s[p.at:], '<')
		if i < 0 {
			p.at = len(s)
			return false
		}
		i += p.at
		rest := s[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			e := strings.Index(rest[4:], "-->")
			if e < 0 {
				p.at = len(s)
				return false
			}
			p.at = i + 4 + e + 3
			continue
		case strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?"):
			e := strings.IndexByte(rest, '>')
			if e < 0 {
				p.at = len(s)
				return false
			}
			p.at = i + e + 1
			continue
		}
		closer := false
		j := i + 1
		if j < len(s) && s[j] == '/' {
			closer = true
			j++
		}
		if j >= len(s) || !isLetter(s[j]) {
			p.at = i + 1
			continue
		}
		k := j
		for k < len(s) && !isSpaceOrEnd(s[k]) {
			k++
		}
		name := strings.ToUpper(s[j:k])
		end := tagEnd(s, k)
		if end < 0 {
			p.at = len(s)
			return false
		}
		p.at = end
		if closer && !visitClosers {
			continue
		}
		p.start, p.end, p.closer, p.name = i, end, closer, name
		return true
	}
	return false
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isSpaceOrEnd(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '/' || c == '>'
}

// tagEnd returns the index after the '>' closing the tag whose attributes start at i.
func tagEnd(s string, i int) int {
	var quote byte
	for ; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i + 1
		}
	}
	return -1
}

// classAttr returns the current tag's class attribute (decoded) and its value bounds in the tag.
func (p *tagProcessor) classAttr() (value string, vs, ve int, ok bool) {
	if p.start < 0 || p.closer {
		return "", 0, 0, false
	}
	tag := p.html[p.start:p.end]
	i := 1 + len(p.name)
	for i < len(tag) {
		for i < len(tag) && (tag[i] == ' ' || tag[i] == '\t' || tag[i] == '\n' || tag[i] == '\r' || tag[i] == '\f' || tag[i] == '/') {
			i++
		}
		if i >= len(tag) || tag[i] == '>' {
			break
		}
		ns := i
		for i < len(tag) && tag[i] != '=' && tag[i] != '>' && tag[i] != ' ' && tag[i] != '\t' && tag[i] != '\n' && tag[i] != '/' {
			i++
		}
		name := strings.ToLower(tag[ns:i])
		for i < len(tag) && (tag[i] == ' ' || tag[i] == '\t' || tag[i] == '\n') {
			i++
		}
		if i >= len(tag) || tag[i] != '=' {
			if name == "class" {
				return "", p.start + i, p.start + i, true
			}
			continue
		}
		i++
		for i < len(tag) && (tag[i] == ' ' || tag[i] == '\t' || tag[i] == '\n') {
			i++
		}
		var v0, v1 int
		if i < len(tag) && (tag[i] == '"' || tag[i] == '\'') {
			q := tag[i]
			v0 = i + 1
			e := strings.IndexByte(tag[v0:], q)
			if e < 0 {
				return "", 0, 0, false
			}
			v1 = v0 + e
			i = v1 + 1
		} else {
			v0 = i
			for i < len(tag) && tag[i] != ' ' && tag[i] != '>' && tag[i] != '\t' && tag[i] != '\n' {
				i++
			}
			v1 = i
		}
		if name == "class" {
			return html.UnescapeString(tag[v0:v1]), p.start + v0, p.start + v1, true
		}
	}
	return "", 0, 0, false
}

// getClass returns the class attribute of the current tag (ok false when there is none).
func (p *tagProcessor) getClass() (string, bool) {
	v, _, _, ok := p.classAttr()
	return v, ok
}

// addClass adds class names missing from the current tag's class attribute, in order.
func (p *tagProcessor) addClass(classes ...string) {
	if p.start < 0 || p.closer {
		return
	}
	value, vs, ve, ok := p.classAttr()
	have := map[string]bool{}
	for _, c := range strings.Fields(value) {
		have[c] = true
	}
	var add []string
	for _, c := range classes {
		if c != "" && !have[c] {
			have[c] = true
			add = append(add, c)
		}
	}
	if len(add) == 0 {
		return
	}
	var newTag string
	tag := p.html[p.start:p.end]
	if ok {
		nv := strings.TrimRight(value, " \t\n\r\f")
		if nv != "" {
			nv += " "
		}
		nv += strings.Join(add, " ")
		esc := strings.ReplaceAll(html.EscapeString(nv), "&#39;", "'")
		newTag = tag[:vs-p.start] + esc + tag[ve-p.start:]
		if vs == ve && (ve-p.start >= len(tag) || tag[ve-p.start] != '"') {
			// A bare "class" attribute: give it a quoted value.
			newTag = tag[:vs-p.start] + `="` + esc + `"` + tag[ve-p.start:]
		}
	} else {
		at := 1 + len(p.name)
		newTag = tag[:at] + ` class="` + html.EscapeString(strings.Join(add, " ")) + `"` + tag[at:]
	}
	p.html = p.html[:p.start] + newTag + p.html[p.end:]
	delta := len(newTag) - len(tag)
	p.end += delta
	p.at += delta
}

// String returns the (updated) HTML.
func (p *tagProcessor) String() string { return p.html }

var voidTags = map[string]bool{"AREA": true, "BASE": true, "BR": true, "COL": true, "EMBED": true, "HR": true,
	"IMG": true, "INPUT": true, "LINK": true, "META": true, "SOURCE": true, "TRACK": true, "WBR": true}
