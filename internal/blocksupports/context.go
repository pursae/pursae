// Package blocksupports is a port of WordPress' block supports that change a block's markup when it is
// rendered and write per-instance CSS (wp-includes/block-supports, WordPress 7.1): layout
// (is-layout-*, wp-container-* classes and their rules), elements (wp-elements-* link/heading/button
// colors) and block style variations (is-style-<name>--<n> section styles). The CSS goes to the
// page's style engine store (core-block-supports) and to the block style variation styles.
//
// A page render owns one Context; for each block, PrepareBlock runs before its inner blocks
// (render_block_data) and Render after its content is rendered (render_block).
package blocksupports

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"wpgo/internal/styleengine"
	tj "wpgo/internal/themejson"
)

// Context is the per-page state of block supports.
type Context struct {
	// Tree is the merged theme.json (theme + user global styles).
	Tree *tj.Tree
	// Blocks is the block registry (with the theme's block style variations).
	Blocks *tj.Blocks
	// Store collects the block-supports CSS (the core-block-supports inline style).
	Store *styleengine.Store
	// variationCSS collects the block-style-variation-styles chunks.
	variationCSS []string

	// UniqueID, when set, replaces the context's own wp_unique_id counter (a page shares one counter
	// with everything else that calls wp_unique_id while rendering).
	UniqueID func(prefix string) string

	idCounter int
	prefixed  map[string]int
}

// NewContext returns the block supports state of one page.
func NewContext(tree *tj.Tree, blocks *tj.Blocks) *Context {
	return &Context{Tree: tree, Blocks: blocks, Store: styleengine.NewStore(), prefixed: map[string]int{}}
}

func (c *Context) uniqueID(prefix string) string {
	if c.UniqueID != nil {
		return c.UniqueID(prefix)
	}
	c.idCounter++
	return prefix + strconv.Itoa(c.idCounter)
}

// uniquePrefixedID is wp_unique_prefixed_id: a counter per prefix.
func (c *Context) uniquePrefixedID(prefix string) string {
	if c.prefixed == nil {
		c.prefixed = map[string]int{}
	}
	c.prefixed[prefix]++
	return prefix + strconv.Itoa(c.prefixed[prefix])
}

// SupportsCSS is the core-block-supports inline style.
func (c *Context) SupportsCSS() string { return c.Store.CSS() }

// VariationCSS is the block-style-variation-styles inline style (its chunks joined like
// wp_add_inline_style output).
func (c *Context) VariationCSS() string { return strings.Join(c.variationCSS, "\n") }

// Block is the parsed block block supports work on.
type Block struct {
	Name string
	// Attrs are the block attributes in their written order (block comment JSON); supports update
	// "className".
	Attrs *tj.Obj
	// InnerContent is the block's inner content: HTML chunks with nil for inner blocks.
	InnerContent []*string
	// ParentLayout is the parent block's "layout" attribute (wp_add_parent_layout_to_parsed_block).
	ParentLayout *tj.Obj
}

// ParseAttrs decodes a block comment's attribute JSON keeping the key order ("" → empty attributes).
func ParseAttrs(raw string) *tj.Obj {
	if strings.TrimSpace(raw) == "" {
		return tj.NewObj()
	}
	o, err := tj.DecodeObj([]byte(raw))
	if err != nil {
		return tj.NewObj()
	}
	return o
}

func (c *Context) meta(name string) *tj.BlockMeta { return c.Blocks.Get(name) }

func (c *Context) settings() *tj.Obj { return c.Tree.Settings() }

func (c *Context) styles() *tj.Obj { return c.Tree.Raw().Obj("styles") }

// PrepareBlock runs the render_block_data filters: elements styles, then block style variation styles
// (WordPress' filter order).
func (c *Context) PrepareBlock(b *Block) {
	c.elementsSupportStyles(b)
	c.variationSupportStyles(b)
}

// Render runs the render_block filters on a rendered block: fluid font size, elements class name,
// layout, block style variation class name.
func (c *Context) Render(b *Block, content string) string {
	content = c.typographyRender(b, content)
	content = c.elementsClassName(b, content)
	content = c.layoutSupport(b, content)
	content = c.variationClassName(b, content)
	return content
}

func className(b *Block) string {
	s, _ := b.Attrs.Value("className").(string)
	return s
}

// skipSerialization is wp_should_skip_block_supports_serialization.
func skipSerialization(m *tj.BlockMeta, featureSet, feature string) bool {
	if m == nil {
		return false
	}
	v := tj.GetPath(m.Supports, []string{featureSet, "__experimentalSkipSerialization"}, false)
	if l, ok := v.([]any); ok {
		for _, x := range l {
			if x == feature {
				return true
			}
		}
		return false
	}
	return v == true
}

var (
	titleUnsafe = regexp.MustCompile(`[^a-z0-9_\-]+`)
	titleDashes = regexp.MustCompile(`-+`)

	titleSeparators = strings.NewReplacer("/", "-", ".", "-", " ", "-")
)

// sanitizeTitle is sanitize_title (sanitize_title_with_dashes) for the ASCII values block supports use.
func sanitizeTitle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = titleSeparators.Replace(s)
	s = titleUnsafe.ReplaceAllString(s, "")
	s = titleDashes.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func numberString(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case json.Number:
		return t.String(), true
	}
	return "", false
}
