package server

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"log"
	"regexp"
	"strings"
	"sync"

	"wpgo/internal/blocks"
	"wpgo/internal/blocksupports"
	"wpgo/internal/store"
	"wpgo/internal/themejson"
)

// Block supports on every render (WordPress' render_block_data / render_block filters): layout
// (wp-container-* classes and their rules), elements (wp-elements-*) and block style variations
// (is-style-<name>--N), ported in internal/blocksupports. The per-instance CSS they write is printed in
// the page's head where blockSupportsMarker stands (core-block-supports, block-style-variation-styles).

const blockSupportsMarker = "<!--wpgo:block-supports-->\n"

// themeJSONData is the theme.json tree block supports read for a theme.
type themeJSONData struct {
	tree       *themejson.Tree
	blocks     *themejson.Blocks
	blockTheme bool // a block theme with a generated theme.json base tree
}

var (
	themeJSONCache sync.Map // theme slug → *themeJSONData, merged with the user's global styles
	themeBaseCache sync.Map // theme slug → *themeJSONData, the theme's own
	coreThemeTree  struct {
		once sync.Once
		raw  *themejson.Obj
	}
)

// themeBaseTree returns a theme's theme.json without the user's styles: a block theme with a generated
// base tree (web/themes/<slug>/theme-json/base.json, from WordPress) uses it; other themes get
// WordPress' default origin (defaults/core-theme.json), as a classic theme without theme.json does.
func (s *Server) themeBaseTree(t *Theme) *themeJSONData {
	slug := ""
	if t != nil {
		slug = t.Slug
	}
	if v, ok := themeBaseCache.Load(slug); ok && s.cfg.WebDir == "" {
		return v.(*themeJSONData)
	}
	core, err := themejson.CoreBlocks()
	if err != nil {
		log.Printf("theme.json: %v", err)
		return nil
	}
	d := &themeJSONData{blocks: core}
	if raw, err := fs.ReadFile(s.web, "themes/"+slug+"/theme-json/base.json"); err == nil && slug != "" {
		base, err := themejson.DecodeObj(raw)
		if err == nil {
			var styles map[string][]string
			if b, err := fs.ReadFile(s.web, "themes/"+slug+"/theme-json/block-styles.json"); err == nil {
				_ = json.Unmarshal(b, &styles)
			}
			d.blocks = core.WithStyleVariations(styles)
			d.tree = themejson.FromRaw(base, d.blocks)
			d.blockTheme = true
		}
	}
	if d.tree == nil {
		coreThemeTree.once.Do(func() {
			if o, err := themejson.DecodeObj(coreThemeJSON); err == nil {
				coreThemeTree.raw = themejson.New(o, "default", core).Raw()
			}
		})
		raw := themejson.NewObj()
		if coreThemeTree.raw != nil {
			raw = coreThemeTree.raw.Clone()
		}
		d.tree = themejson.FromRaw(raw, core)
	}
	themeBaseCache.Store(slug, d)
	return d
}

// themeTreeData returns a theme's merged theme.json: the theme's, with the user's global styles of a
// block theme (the Site Editor's Styles) merged on top (WP_Theme_JSON_Resolver::get_merged_data()).
func (s *Server) themeTreeData(t *Theme) *themeJSONData {
	slug := ""
	if t != nil {
		slug = t.Slug
	}
	key := slug
	if slug == "twentytwentyfive" { // the Customizer's Color scheme stands in for user styles not saved yet
		key += "|" + tt5Scheme(s.themeMods(slug))
	}
	if v, ok := themeJSONCache.Load(key); ok && s.cfg.WebDir == "" {
		return v.(*themeJSONData)
	}
	base := s.themeBaseTree(t)
	if base == nil {
		return nil
	}
	d := &themeJSONData{blocks: base.blocks, blockTheme: base.blockTheme, tree: themejson.FromRaw(base.tree.Raw().Clone(), base.blocks)}
	if base.blockTheme {
		user := s.userStylesFor(t, slug)
		if user != nil {
			d.tree.Merge(themejson.New(user, "custom", base.blocks))
		}
	}
	themeJSONCache.Store(key, d)
	return d
}

// userStylesNone marks, in Server.userStyles, a theme with no wp_global_styles post. Server.userStyles
// holds each theme's user global styles (a *themejson.Obj, or userStylesNone) so that development mode,
// which rebuilds the merged theme.json on every call to pick up theme.json edits, does not read the
// post each time; globalStylesChanged drops it with the merged copy. It lives on the Server, not in a
// process-wide map, so a closed server (a test, a theme-preview sandbox) is not kept alive by it.
type userStylesNone struct{}

// userStylesFor is the user's global styles of a block theme: its wp_global_styles post, else the
// Customizer's color scheme standing in for styles not saved yet.
func (s *Server) userStylesFor(t *Theme, slug string) *themejson.Obj {
	key := slug
	if v, ok := s.userStyles.Load(key); ok {
		if o, ok := v.(*themejson.Obj); ok {
			return o
		}
		return s.themeModUserStyles(t)
	}
	if p, err := s.userGlobalStylesPost(context.Background(), slug, false); err == nil && p != nil {
		user := userGlobalStylesData(p)
		if user != nil {
			s.userStyles.Store(key, user)
		}
		return user
	} else if errors.Is(err, store.ErrNotFound) {
		s.userStyles.Store(key, userStylesNone{})
	}
	return s.themeModUserStyles(t)
}

// globalStylesChanged drops the cached merged theme.json of a theme (its user styles were saved).
func (s *Server) globalStylesChanged(slug string) {
	s.userStyles.Delete(slug)
	themeJSONCache.Range(func(k, _ any) bool {
		if ks, _ := k.(string); ks == slug || strings.HasPrefix(ks, slug+"|") {
			themeJSONCache.Delete(k)
		}
		return true
	})
	s.purgeTags("home", "widgets", "feed")
}

// rcSupports adapts block supports to internal/blocks' render hook for one render.
type rcSupports struct {
	ctx      *blocksupports.Context
	rendered map[string]bool // block names rendered (their global styles are printed)
	stack    []*blocksupports.Block
	byPtr    map[*blocks.Block]*blocksupports.Block
}

// blockSupports returns the render's block supports (created on first use).
func (rc *renderCtx) blockSupports() *rcSupports {
	if rc.supports != nil {
		return rc.supports
	}
	t := rc.theme
	if t == nil && rc.s != nil {
		t = rc.s.activeTheme()
	}
	d := rc.s.themeTreeData(t)
	if d == nil {
		return nil
	}
	c := blocksupports.NewContext(d.tree, d.blocks)
	c.UniqueID = rc.uniqueIDGlobal
	rc.supports = &rcSupports{ctx: c, byPtr: map[*blocks.Block]*blocksupports.Block{}, rendered: map[string]bool{}}
	return rc.supports
}

// orderedAttrs returns the block's attributes in their written order.
func orderedAttrs(b *blocks.Block) *themejson.Obj {
	if b.RawAttrs != "" {
		return blocksupports.ParseAttrs(b.RawAttrs)
	}
	if len(b.Attrs) == 0 {
		return themejson.NewObj()
	}
	raw, err := json.Marshal(b.Attrs) // a block built in Go: keys sorted, there is no written order
	if err != nil {
		return themejson.NewObj()
	}
	return blocksupports.ParseAttrs(string(raw))
}

func (r *rcSupports) Prepare(_ context.Context, b *blocks.Block) *blocks.Block {
	bb := &blocksupports.Block{Name: b.Name(), Attrs: orderedAttrs(b), InnerContent: b.InnerContent}
	if n := len(r.stack); n > 0 {
		bb.ParentLayout = themejson.AsObj(r.stack[n-1].Attrs.Value("layout"))
	}
	before, _ := bb.Attrs.Value("className").(string)
	r.ctx.PrepareBlock(bb)
	r.stack = append(r.stack, bb)
	if after, _ := bb.Attrs.Value("className").(string); after != before {
		cp := *b
		cp.Attrs = make(map[string]any, len(b.Attrs)+1)
		for k, v := range b.Attrs {
			cp.Attrs[k] = v
		}
		cp.Attrs["className"] = after
		r.byPtr[&cp] = bb
		return &cp
	}
	r.byPtr[b] = bb
	return b
}

func (r *rcSupports) Finish(_ context.Context, b *blocks.Block, out string) string {
	bb := r.byPtr[b]
	delete(r.byPtr, b)
	if n := len(r.stack); n > 0 {
		r.stack = r.stack[:n-1]
	}
	if bb != nil {
		out = r.ctx.Render(bb, out)
	}
	if f := blockNameFilters[b.Name()]; f != nil { // render_block_{name}, after render_block
		out = f(out)
	}
	if out != "" && blockHasStyleHandle(b) { // WP_Block::render() enqueues a block's styles only when it prints something
		r.rendered[b.Name()] = true
	}
	return out
}

// blockHasStyleHandle reports whether rendering the block enqueues its wp-block-{name} style handle (what
// wp_add_global_styles_for_blocks checks). core/query has one only when it is interactive
// (render_block_core_query adds wp-block-query to the block type's style handles for enhanced pagination).
func blockHasStyleHandle(b *blocks.Block) bool {
	if b.Name() == "core/query" {
		_, hasID := b.Attrs["queryId"]
		return b.Attrs["enhancedPagination"] == true && hasID
	}
	return true
}

// blockSupportsStyles returns the <style> tags of the CSS block supports wrote during a render.
func blockSupportsStyles(rc *renderCtx) string {
	if rc == nil || rc.supports == nil {
		return ""
	}
	out := ""
	if rc.blockTemplates {
		// A block template page: global styles from theme.json (theme + the user's Styles), with the
		// styles of the blocks the page rendered (wp_enqueue_global_styles, wp_add_global_styles_for_blocks).
		gs := rc.supports.ctx.Tree.PageGlobalStyles("", func(name string) bool { return rc.supports.rendered[name] })
		out += "<style id='global-styles-inline-css'>\n" + escapeStyle(gs) + "\n</style>\n"
	}
	if css := rc.supports.ctx.SupportsCSS(); css != "" {
		out += "<style id='core-block-supports-inline-css'>\n" + escapeStyle(css) + "\n</style>\n"
	}
	if css := rc.supports.ctx.VariationCSS(); css != "" {
		out += "<style id='block-style-variation-styles-inline-css'>\n" + escapeStyle(css) + "\n</style>\n"
	}
	return out
}

var styleCloseRe = regexp.MustCompile(`(?i)</style`)

// escapeStyle keeps a style element's text from closing the element.
func escapeStyle(css string) string {
	return styleCloseRe.ReplaceAllString(css, `\3C /style`)
}

// lazySupports creates the render's block supports on the first block, once the render knows its
// theme (buildSiteView sets it after the render context is made).
type lazySupports struct{ rc *renderCtx }

func (l lazySupports) Prepare(ctx context.Context, b *blocks.Block) *blocks.Block {
	if sup := l.rc.blockSupports(); sup != nil {
		return sup.Prepare(ctx, b)
	}
	return b
}

func (l lazySupports) Finish(ctx context.Context, b *blocks.Block, out string) string {
	if sup := l.rc.supports; sup != nil {
		return sup.Finish(ctx, b, out)
	}
	return out
}

// wrapperAttributes is get_block_wrapper_attributes( $extra ) for the block rendering.
func (rc *renderCtx) wrapperAttributes(b *blocks.Block, extra ...blocksupports.Attr) string {
	sup := rc.blockSupports()
	if sup == nil {
		return ""
	}
	bb := sup.byPtr[b]
	if bb == nil {
		bb = &blocksupports.Block{Name: b.Name(), Attrs: orderedAttrs(b), InnerContent: b.InnerContent}
	}
	return sup.ctx.WrapperAttributes(bb, extra)
}

// wrapperAttrs is get_block_wrapper_attributes( array( 'class' => $extra ) ) for a block rendering
// (the block supports' classes and styles); outside a render, the block's own classes.
// wrapperAttrsStyle is wrapperAttrs with an inline style the block adds (get_block_wrapper_attributes(
// array( 'style' => ... ) )): it joins the block supports' own style.
func wrapperAttrsStyle(ctx context.Context, b *blocks.Block, extra, style string) string {
	if style == "" {
		return wrapperAttrs(ctx, b, extra)
	}
	if rc := renderFrom(ctx); ctx != nil && rc != nil && rc.s != nil {
		attrs := []blocksupports.Attr{{Name: "style", Value: style}}
		if extra != "" {
			attrs = append([]blocksupports.Attr{{Name: "class", Value: extra}}, attrs...)
		}
		if out := rc.wrapperAttributes(b, attrs...); out != "" {
			return out
		}
	}
	return wrapperClass(b, extra) + ` style="` + html.EscapeString(style) + `"`
}

func wrapperAttrs(ctx context.Context, b *blocks.Block, extra string) string {
	if ctx == nil {
		return wrapperClass(b, extra)
	}
	if rc := renderFrom(ctx); rc != nil && rc.s != nil {
		var attrs []blocksupports.Attr
		if extra != "" {
			attrs = append(attrs, blocksupports.Attr{Name: "class", Value: extra})
		}
		if out := rc.wrapperAttributes(b, attrs...); out != "" {
			return out
		}
	}
	return wrapperClass(b, extra)
}

// defaultBlockSupports are the block supports of renders outside a page render (REST, previews, …):
// the active theme's, their CSS not printed.
func (s *Server) defaultBlockSupports() blocks.Supports {
	rc := &renderCtx{s: s, lb: s.links(context.Background())}
	if sup := rc.blockSupports(); sup != nil {
		return sup
	}
	return nil
}
