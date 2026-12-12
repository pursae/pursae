package server

import (
	"bytes"
	"html/template"
	"regexp"
	"strings"
	"text/template/parse"
)

// Scripts written in a theme package's templates.
//
// A theme package (theme.json + templates/) is installed only by an administrator (install_themes),
// like the scripts its theme.json lists, which always carry the nonce (themePackage.scriptTag). A
// <script> the theme author typed into a template file — an AdSense or Tag Manager loader in the
// head, a small inline snippet — is the same theme code, so it gets the nonce too.
//
// It is added where the template is parsed, to the literal text of the template file, never to
// rendered output: in the parse tree, the file's own markup is in text nodes, and everything a
// template prints at run time ({{.Content}}, comments, widgets, wp_head output, request data) comes
// from action nodes. So a script in post content or a comment is untouched here; it keeps the rules
// that apply to it (KSES, unfiltered_html and csp_trusted.go). Rewriting the finished page could not
// tell the two apart.
//
// A theme can also write the nonce itself: <script nonce="{{.CSPNonce}}"> or <script {{cspNonce}}>.
// A start tag that already names a nonce (as text or through one of those) is left as written.

// CSPNonce is the nonce of this response, for a theme template's <script nonce="{{.CSPNonce}}">: the
// per-process placeholder, which the outermost handler swaps for the response's random nonce in the
// header and the body alike (csp_nonce.go).
func (v *siteView) CSPNonce() string { return cspPH }

// cspNonceAttrName finds a nonce attribute in the text of a start tag.
var cspNonceAttrName = regexp.MustCompile(`(?i)(^|[\s"'/])nonce\s*=`)

// cspNonceTemplateScripts gives every <script> start tag in the literal text of the templates in
// set the nonce placeholder, unless the tag already has a nonce. It must run before the set is
// first executed (html/template escapes the trees then).
func cspNonceTemplateScripts(set *template.Template) {
	if set == nil {
		return
	}
	seen := map[*parse.Tree]bool{}
	for _, t := range set.Templates() {
		if t.Tree == nil || t.Tree.Root == nil || seen[t.Tree] {
			continue
		}
		seen[t.Tree] = true
		sc := &cspTemplateScan{}
		sc.walk(t.Tree.Root)
		sc.finish()
	}
}

// cspTemplateScan walks one template's text nodes in source order with a small HTML state machine.
// Branches ({{if}}/{{else}}, {{range}}) are walked one after the other, as they appear in the file.
type cspTemplateScan struct {
	state    int
	quote    byte            // inside a quoted attribute value of the script start tag
	tagNode  *parse.TextNode // where the open <script start tag began (insertion point)
	tagAt    int             // offset in tagNode just after "<script"
	tagText  strings.Builder // the start tag's literal text seen so far
	tagNonce bool            // an action in the tag writes a nonce ({{cspNonce}}, {{.CSPNonce}})
}

const (
	cspScanData = iota
	cspScanComment
	cspScanTag    // inside <script …, before its ">"
	cspScanScript // script content, until </script
)

func (sc *cspTemplateScan) walk(n parse.Node) {
	switch n := n.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, c := range n.Nodes {
			sc.walk(c)
		}
	case *parse.TextNode:
		sc.text(n)
	case *parse.ActionNode:
		if sc.state == cspScanTag {
			if s := n.String(); strings.Contains(s, "cspNonce") || strings.Contains(s, "CSPNonce") {
				sc.tagNonce = true
			}
		}
	case *parse.IfNode:
		sc.walk(n.List)
		sc.walk(n.ElseList)
	case *parse.RangeNode:
		sc.walk(n.List)
		sc.walk(n.ElseList)
	case *parse.WithNode:
		sc.walk(n.List)
		sc.walk(n.ElseList)
	}
}

// text scans one text node, inserting nonce attributes where start tags end.
func (sc *cspTemplateScan) text(n *parse.TextNode) {
	i := 0
	for i < len(n.Text) {
		b := n.Text
		switch sc.state {
		case cspScanData:
			lt := bytes.IndexByte(b[i:], '<')
			if lt < 0 {
				return
			}
			i += lt
			rest := b[i:]
			switch {
			case bytes.HasPrefix(rest, []byte("<!--")):
				sc.state = cspScanComment
				i += 4
			case len(rest) >= 7 && bytes.EqualFold(rest[:7], []byte("<script")) && (len(rest) == 7 || isScriptNameEnd(rest[7])):
				sc.state, sc.quote, sc.tagNode, sc.tagAt, sc.tagNonce = cspScanTag, 0, n, i+7, false
				sc.tagText.Reset()
				i += 7
			default:
				i++
			}
		case cspScanComment:
			end := bytes.Index(b[i:], []byte("-->"))
			if end < 0 {
				return
			}
			i += end + 3
			sc.state = cspScanData
		case cspScanTag:
			c := b[i]
			switch {
			case sc.quote != 0:
				if c == sc.quote {
					sc.quote = 0
				}
			case c == '"' || c == '\'':
				sc.quote = c
			case c == '>':
				if sc.insert(n) {
					i += len(cspNonceAttr())
				}
				sc.state = cspScanScript
				i++
				continue
			}
			sc.tagText.WriteByte(c)
			i++
		case cspScanScript:
			end := indexFold(b[i:], "</script")
			if end < 0 {
				return
			}
			i += end + len("</script")
			sc.state = cspScanData
		}
	}
}

// insert adds the nonce attribute right after "<script" of the tag that just ended, unless the tag
// has a nonce. It reports whether it changed cur (the node being scanned), so the caller can skip
// the inserted bytes.
func (sc *cspTemplateScan) insert(cur *parse.TextNode) bool {
	node, at := sc.tagNode, sc.tagAt
	sc.tagNode = nil
	if node == nil || sc.tagNonce || cspNonceAttrName.MatchString(sc.tagText.String()) {
		return false
	}
	attr := cspNonceAttr()
	out := make([]byte, 0, len(node.Text)+len(attr))
	out = append(out, node.Text[:at]...)
	out = append(out, attr...)
	out = append(out, node.Text[at:]...)
	node.Text = out
	return node == cur
}

// finish drops a start tag that never ended in the file (broken markup): it gets no nonce.
func (sc *cspTemplateScan) finish() { sc.tagNode = nil }

func isScriptNameEnd(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '/' || c == '>'
}

// indexFold is a case-insensitive bytes.Index for an ASCII needle.
func indexFold(b []byte, needle string) int {
	n := len(needle)
	for i := 0; i+n <= len(b); i++ {
		if bytes.EqualFold(b[i:i+n], []byte(needle)) {
			return i
		}
	}
	return -1
}
