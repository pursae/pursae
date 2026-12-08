// Package blocks parses and renders serialized block content, the format the
// block editor saves: HTML with <!-- wp:name {"attrs"} --> comment delimiters.
//
// The parser is a port of @wordpress/block-serialization-default-parser (and its
// PHP twin WP_Block_Parser) so a Go parse produces the same tree the editor does.
// Offsets are byte offsets; the tree is identical because delimiters are ASCII.
package blocks

import (
	"encoding/json"
	"strings"
)

// Block is one node of the parsed tree. BlockName is nil for freeform HTML
// between blocks. InnerContent interleaves HTML chunks with nil placeholders,
// one per inner block, in document order.
type Block struct {
	BlockName    *string        `json:"blockName"`
	Attrs        map[string]any `json:"attrs"`
	InnerBlocks  []*Block       `json:"innerBlocks"`
	InnerHTML    string         `json:"innerHTML"`
	InnerContent []*string      `json:"innerContent"`
	// RawAttrs is the attributes' JSON as written in the block comment ("" when there are none):
	// Attrs is a Go map and loses the key order, which code hashing attributes the way WordPress does
	// (wp_unique_id_from_values) needs.
	RawAttrs string `json:"-"`
}

// Name returns the block name or "" for freeform content.
func (b *Block) Name() string {
	if b.BlockName == nil {
		return ""
	}
	return *b.BlockName
}

func newBlock(name string, attrs map[string]any, raw string) *Block {
	if attrs == nil {
		attrs = map[string]any{}
	}
	n := name
	return &Block{BlockName: &n, Attrs: attrs, InnerBlocks: []*Block{}, InnerContent: []*string{}, RawAttrs: raw}
}

func freeform(html string) *Block {
	h := html
	return &Block{Attrs: map[string]any{}, InnerBlocks: []*Block{}, InnerHTML: html, InnerContent: []*string{&h}}
}

// appendHTML adds an HTML chunk to InnerContent; InnerHTML (their concatenation) is joined once
// when the block is finished (finishHTML), not grown chunk by chunk.
func (b *Block) appendHTML(html string) {
	h := html
	b.InnerContent = append(b.InnerContent, &h)
}

// finishHTML sets InnerHTML from the HTML chunks of InnerContent.
func (b *Block) finishHTML() {
	n := 0
	for _, c := range b.InnerContent {
		if c != nil {
			n += len(*c)
		}
	}
	var sb strings.Builder
	sb.Grow(n)
	for _, c := range b.InnerContent {
		if c != nil {
			sb.WriteString(*c)
		}
	}
	b.InnerHTML = sb.String()
}

// HasBlocks reports whether content contains at least one block delimiter (has_blocks()).
func HasBlocks(content string) bool {
	return strings.Contains(content, "<!-- wp:")
}

type frame struct {
	block            *Block
	tokenStart       int
	tokenLength      int
	prevOffset       int
	leadingHTMLStart int // -1 when there is none
}

type tokenType int

const (
	noMoreTokens tokenType = iota
	voidBlock
	blockOpener
	blockCloser
)

// MaxDepth is the deepest block nesting Parse builds (a top-level block is at depth 1). Delimiters
// nested deeper stay in the HTML of the deepest block as plain text, so stored content cannot make
// the recursive tree walks (rendering, serializing, excerpts) exhaust the goroutine stack, a fatal
// error that takes the whole process down. Real editor content nests a few levels.
const MaxDepth = 256

type parser struct {
	doc     string
	offset  int
	output  []*Block
	stack   []*frame
	scan    int // where the tokenizer resumes
	skipped int // openers past MaxDepth whose closers are still to come
	attrs   attrScan
}

// attrScan finds, for an attrs group opening at i, the first "-->" whose preceding text is
// "}" + whitespace + optional "/" with that "}" at or after i. Whether a given "-->" qualifies depends
// on i only through "its } is at or after i", so a "-->" that failed for one i fails for every later
// i. The tokenizer asks with increasing i, so the scan resumes where the last one stopped instead of
// rescanning to the end of the document for every unclosed "<!-- wp:x {" (quadratic on hostile input).
type attrScan struct {
	from     int // the i of the last query (-1 before the first)
	end      int // its answer: offset of the "-->" (-1 when none was found)
	brace    int // offset of that answer's "}"
	resume   int // where the next scan for "-->" starts: every "-->" before it is known to fail
	none     bool
	prepared bool
}

func (a *attrScan) find(doc string, i int) (end, w int, ok bool) {
	if !a.prepared || i < a.from {
		*a = attrScan{prepared: true, end: -1}
	}
	a.from = i
	if a.end >= 0 && a.brace >= i {
		return a.end, a.brace + 1, true
	}
	if a.end >= 0 {
		a.resume = a.end + 3 // the cached answer itself fails for this i
		a.end = -1
	}
	if a.none {
		return 0, 0, false
	}
	search := max(a.resume, i)
	for {
		k := strings.Index(doc[search:], "-->")
		if k < 0 {
			a.none = true
			return 0, 0, false
		}
		end := search + k
		e := end
		if e > i && doc[e-1] == '/' {
			e--
		}
		w := e
		for w > i && isSpace(doc[w-1]) {
			w--
		}
		if w < e && w-1 >= i && doc[w-1] == '}' {
			a.end, a.brace = end, w-1
			return end, w, true
		}
		search = end + 3
		a.resume = search
	}
}

// Parse returns the top-level blocks of a document.
func Parse(doc string) []*Block {
	p := &parser{doc: doc}
	for p.proceed() {
	}
	if p.output == nil {
		return []*Block{}
	}
	return p.output
}

func (p *parser) proceed() bool {
	depth := len(p.stack)
	typ, name, attrs, raw, start, length := p.nextToken()
	// Past MaxDepth, delimiters are kept as HTML of the deepest open block: openers and void blocks
	// are not added, and each closer first closes one skipped opener.
	if depth >= MaxDepth {
		switch {
		case typ == blockOpener:
			p.skipped++
			return true
		case typ == voidBlock:
			return true
		case typ == blockCloser && p.skipped > 0:
			p.skipped--
			return true
		}
	}
	leading := -1
	if start > p.offset {
		leading = p.offset
	}

	switch typ {
	case noMoreTokens:
		if depth == 0 {
			p.addFreeform(0)
			return false
		}
		if depth == 1 {
			p.addBlockFromStack(-1)
			return false
		}
		for len(p.stack) > 0 {
			p.addBlockFromStack(-1)
		}
		return false

	case voidBlock:
		if depth == 0 {
			if leading != -1 {
				p.output = append(p.output, freeform(p.doc[leading:start]))
			}
			p.output = append(p.output, newBlock(name, attrs, raw))
			p.offset = start + length
			return true
		}
		p.addInnerBlock(newBlock(name, attrs, raw), start, length, -1)
		p.offset = start + length
		return true

	case blockOpener:
		p.stack = append(p.stack, &frame{
			block:            newBlock(name, attrs, raw),
			tokenStart:       start,
			tokenLength:      length,
			prevOffset:       start + length,
			leadingHTMLStart: leading,
		})
		p.offset = start + length
		return true

	case blockCloser:
		if depth == 0 {
			// Closer without opener: treat the rest as freeform, like the reference parser.
			p.addFreeform(0)
			return false
		}
		if depth == 1 {
			p.addBlockFromStack(start)
			p.offset = start + length
			return true
		}
		top := p.stack[len(p.stack)-1]
		p.stack = p.stack[:len(p.stack)-1]
		top.block.appendHTML(p.doc[top.prevOffset:start])
		top.prevOffset = start + length
		top.block.finishHTML()
		p.addInnerBlock(top.block, top.tokenStart, top.tokenLength, start+length)
		p.offset = start + length
		return true
	}
	p.addFreeform(0)
	return false
}

func (p *parser) addFreeform(length int) {
	if length == 0 {
		length = len(p.doc) - p.offset
	}
	if length <= 0 {
		return
	}
	p.output = append(p.output, freeform(p.doc[p.offset:p.offset+length]))
}

func (p *parser) addInnerBlock(b *Block, tokenStart, tokenLength, lastOffset int) {
	parent := p.stack[len(p.stack)-1]
	parent.block.InnerBlocks = append(parent.block.InnerBlocks, b)
	if html := p.doc[parent.prevOffset:tokenStart]; html != "" {
		parent.block.appendHTML(html)
	}
	parent.block.InnerContent = append(parent.block.InnerContent, nil)
	if lastOffset >= 0 {
		parent.prevOffset = lastOffset
	} else {
		parent.prevOffset = tokenStart + tokenLength
	}
}

func (p *parser) addBlockFromStack(endOffset int) {
	f := p.stack[len(p.stack)-1]
	p.stack = p.stack[:len(p.stack)-1]
	var html string
	if endOffset >= 0 {
		html = p.doc[f.prevOffset:endOffset]
	} else {
		html = p.doc[f.prevOffset:]
	}
	if html != "" {
		f.block.appendHTML(html)
	}
	f.block.finishHTML()
	if f.leadingHTMLStart != -1 {
		p.output = append(p.output, freeform(p.doc[f.leadingHTMLStart:f.tokenStart]))
	}
	p.output = append(p.output, f.block)
}

// nextToken finds the next block delimiter at or after p.scan. It implements the
// reference tokenizer regex without lookaheads:
//
//	<!--\s+(\/)?wp:([a-z][a-z0-9_-]*\/)?([a-z][a-z0-9_-]*)\s+({…}\s+)?(\/)?-->
func (p *parser) nextToken() (tokenType, string, map[string]any, string, int, int) {
	doc := p.doc
	for {
		i := strings.Index(doc[p.scan:], "<!--")
		if i < 0 {
			p.scan = len(doc)
			return noMoreTokens, "", nil, "", 0, 0
		}
		start := p.scan + i
		typ, name, attrs, raw, end, ok := matchDelimiter(doc, start, &p.attrs)
		if !ok {
			p.scan = start + 4
			continue
		}
		p.scan = end
		return typ, name, attrs, raw, start, end - start
	}
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

func isNameStart(c byte) bool { return c >= 'a' && c <= 'z' }
func isNameChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

func readName(doc string, i int) (string, int) {
	if i >= len(doc) || !isNameStart(doc[i]) {
		return "", i
	}
	j := i + 1
	for j < len(doc) && isNameChar(doc[j]) {
		j++
	}
	return doc[i:j], j
}

func matchDelimiter(doc string, start int, as *attrScan) (tokenType, string, map[string]any, string, int, bool) {
	i := start + 4
	ws := i
	for i < len(doc) && isSpace(doc[i]) {
		i++
	}
	if i == ws {
		return 0, "", nil, "", 0, false
	}
	closer := false
	if i < len(doc) && doc[i] == '/' {
		closer = true
		i++
	}
	if !strings.HasPrefix(doc[i:], "wp:") {
		return 0, "", nil, "", 0, false
	}
	i += 3

	first, j := readName(doc, i)
	if first == "" {
		return 0, "", nil, "", 0, false
	}
	namespace, name := "core/", first
	if j < len(doc) && doc[j] == '/' {
		second, k := readName(doc, j+1)
		if second == "" {
			return 0, "", nil, "", 0, false
		}
		namespace, name, j = first+"/", second, k
	}
	i = j

	ws = i
	for i < len(doc) && isSpace(doc[i]) {
		i++
	}
	if i == ws {
		return 0, "", nil, "", 0, false
	}

	var attrs map[string]any
	if i < len(doc) && doc[i] == '{' {
		// Lazy match up to the first "}" + whitespace + optional "/" + "-->".
		if end, w, ok := as.find(doc, i); ok {
			isVoid := doc[end-1] == '/'
			var raw string
			if !closer || isVoid { // a closer's attrs are dropped (finishToken): not worth parsing
				var parsed map[string]any
				if json.Unmarshal([]byte(doc[i:w]), &parsed) == nil {
					attrs = parsed
					raw = doc[i:w]
				}
			}
			return finishToken(closer, isVoid, namespace, name, attrs, raw, end+3)
		}
		// No closing "}" sequence: the attrs group is optional, fall through and try "-->" directly.
	}

	isVoid := false
	if i < len(doc) && doc[i] == '/' {
		isVoid = true
		i++
	}
	if !strings.HasPrefix(doc[i:], "-->") {
		return 0, "", nil, "", 0, false
	}
	return finishToken(closer, isVoid, namespace, name, nil, "", i+3)
}

// finishToken builds the token. A closer comes back without its name and attrs, which proceed never
// reads (it needs only the closer's offsets), so neither the name is concatenated nor an attrs map
// made for it. The void "/" wins over the closing one: "<!-- /wp:x /-->" is a void block.
func finishToken(closer, isVoid bool, namespace, name string, attrs map[string]any, raw string, end int) (tokenType, string, map[string]any, string, int, bool) {
	if closer && !isVoid {
		return blockCloser, "", nil, "", end, true
	}
	if attrs == nil {
		attrs = map[string]any{}
	}
	if isVoid {
		return voidBlock, namespace + name, attrs, raw, end, true
	}
	return blockOpener, namespace + name, attrs, raw, end, true
}
