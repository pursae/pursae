package themejson

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Tree is a WP_Theme_JSON: a theme.json tree in WordPress' internal form (presets keyed by origin),
// with the block registry its selectors come from.
type Tree struct {
	data   *Obj
	blocks *Blocks
}

// FromRaw wraps a tree already in internal form (WP_Theme_JSON::get_raw_data(), e.g. a theme's
// generated base.json). The tree is used as is; Merge modifies it.
func FromRaw(data *Obj, blocks *Blocks) *Tree { return &Tree{data: data, blocks: blocks} }

// Raw returns the internal tree (get_raw_data).
func (t *Tree) Raw() *Obj { return t.data }

// Settings returns the settings subtree (get_settings).
func (t *Tree) Settings() *Obj { return t.data.Obj("settings") }

// New is the WP_Theme_JSON constructor for data of one origin ("default", "blocks", "theme" or
// "custom"): the input is sanitized against the schema, appearanceTools are opted in, and presets are
// keyed by origin. The input must be schema version 3 (what the Site Editor saves); older versions are
// not migrated.
func New(themeJSON *Obj, origin string, blocks *Blocks) *Tree {
	if !slices.Contains(validOrigins, origin) {
		origin = "theme"
	}
	data := themeJSON.Clone()
	if data == nil {
		data = NewObj()
	}
	data.Set("version", latestSchema)
	valid := validBlockStyleVariations(blocks)
	data = unwrapSharedBlockStyleVariations(data, valid, blocks)
	data = sanitize(data, blocks, valid)
	data = maybeOptInIntoSettings(data)

	for _, n := range settingNodes(data, blocks) {
		for _, meta := range presetsMetadata {
			path := append(append([]string(nil), n.path...), meta.path...)
			preset := GetPath(data, path, nil)
			if preset == nil {
				continue
			}
			if l, ok := preset.([]any); ok || isEmpty(preset) {
				_ = l
				wrapped := NewObj()
				wrapped.Set(origin, preset)
				SetPath(data, path, wrapped)
			}
		}
	}
	scalePath := []string{"settings", "spacing", "spacingScale"}
	if scale, ok := GetPath(data, scalePath, nil).(*Obj); ok {
		keyed := false
		for _, k := range scale.Keys() {
			if slices.Contains(validOrigins, k) {
				keyed = true
				break
			}
		}
		if !keyed {
			w := NewObj()
			w.Set(origin, scale)
			SetPath(data, scalePath, w)
		}
	}
	return &Tree{data: data, blocks: blocks}
}

// unwrapSharedBlockStyleVariations is unwrap_shared_block_style_variations.
func unwrapSharedBlockStyleVariations(data *Obj, valid map[string][]string, blocks *Blocks) *Obj {
	vars, ok := GetPath(data, []string{"styles", "variations"}, nil).(*Obj)
	if !ok || vars.Len() == 0 || len(valid) == 0 {
		return data
	}
	out := data.Clone()
	for _, block := range blocks.Names() {
		for _, v := range valid[block] {
			blockLevel := GetPath(out, []string{"styles", "blocks", block, "variations", v}, nil)
			top := vars.Value(v)
			merged := arrayReplaceRecursive(cloneValue(top), blockLevel)
			if !isEmpty(merged) {
				SetPath(out, []string{"styles", "blocks", block, "variations", v}, merged)
			}
		}
	}
	out.Obj("styles").Delete("variations")
	return out
}

// maybeOptInIntoSettings is maybe_opt_in_into_settings.
func maybeOptInIntoSettings(data *Obj) *Obj {
	settings := data.Obj("settings")
	if settings.Value("appearanceTools") == true {
		doOptInIntoSettings(settings)
	}
	if bl := settings.Obj("blocks"); bl != nil {
		for _, name := range bl.Keys() {
			if b := bl.Obj(name); b != nil && b.Value("appearanceTools") == true {
				doOptInIntoSettings(b)
			}
		}
	}
	return data
}

func doOptInIntoSettings(ctx *Obj) {
	for _, path := range appearanceToolsOptIns {
		if !HasPath(ctx, path) {
			SetPath(ctx, path, true)
		}
	}
	ctx.Delete("appearanceTools")
}

// arrayReplaceRecursive is PHP's array_replace_recursive( $base, $replacements ).
func arrayReplaceRecursive(base, repl any) any {
	if repl == nil {
		if base == nil {
			return nil
		}
	}
	if !isArray(repl) {
		if repl == nil && !isArray(base) {
			return base
		}
		if repl == nil {
			return base
		}
		return repl
	}
	if !isArray(base) {
		return cloneValue(repl)
	}
	// Both arrays.
	if bl, ok := base.([]any); ok {
		if rl, ok := repl.([]any); ok {
			out := append([]any(nil), bl...)
			for i, v := range rl {
				if i < len(out) {
					out[i] = arrayReplaceRecursive(out[i], v)
				} else {
					out = append(out, cloneValue(v))
				}
			}
			return out
		}
		base = listToObj(bl)
	}
	bo := base.(*Obj)
	ro, ok := repl.(*Obj)
	if !ok {
		ro = listToObj(repl.([]any))
	}
	for _, k := range ro.Keys() {
		rv := ro.Value(k)
		if bv, ok := bo.Get(k); ok && isArray(bv) && isArray(rv) {
			bo.Set(k, arrayReplaceRecursive(bv, rv))
		} else {
			bo.Set(k, cloneValue(rv))
		}
	}
	return bo
}

// Merge is WP_Theme_JSON::merge: incoming (a later origin) is merged into t.
func (t *Tree) Merge(incoming *Tree) {
	in := incoming.data.Clone()
	t.data = asObj(arrayReplaceRecursive(t.data, in))
	if t.data == nil {
		t.data = NewObj()
	}
	slugsGlobal := defaultSlugs(t.data, []string{"settings"})
	for _, n := range settingNodes(in, t.blocks) {
		unitsPath := append(append([]string(nil), n.path...), "spacing", "units")
		if c := GetPath(in, unitsPath, nil); c != nil {
			SetPath(t.data, unitsPath, c)
		}
		for _, meta := range presetsMetadata {
			prevent := false
			if meta.preventOverride != nil {
				globalValue := GetPath(t.data, append([]string{"settings"}, meta.preventOverride...), nil)
				v := GetPath(t.data, append(append([]string(nil), n.path...), meta.preventOverride...), globalValue)
				prevent = !isEmpty(v)
			}
			for _, origin := range validOrigins {
				basePath := append(append([]string(nil), n.path...), meta.path...)
				path := append(append([]string(nil), basePath...), origin)
				content := GetPath(in, path, nil)
				if content == nil {
					continue
				}
				list, _ := content.([]any)
				if origin == "theme" && meta.useDefaultNames {
					for _, item := range list {
						if io, ok := item.(*Obj); ok && !io.Has("name") {
							if name, ok := t.nameFromDefaults(toString(io.Value("slug")), basePath); ok {
								io.Set("name", name)
							}
						}
					}
				}
				if origin == "theme" && prevent {
					slugsNode := defaultSlugs(t.data, n.path)
					slugs := append(toStrings(GetPath(slugsGlobal, meta.path, nil)), toStrings(GetPath(slugsNode, meta.path, nil))...)
					if len(slugs) > 0 {
						var filtered []any
						for _, item := range list {
							io, _ := item.(*Obj)
							if io != nil && io.Has("slug") && !slices.Contains(slugs, toString(io.Value("slug"))) {
								filtered = append(filtered, item)
							}
						}
						if filtered == nil {
							filtered = []any{}
						}
						content = filtered
					}
				}
				SetPath(t.data, path, content)
			}
		}
	}
	// Background images are replaced, not merged.
	var paths [][]string
	if bl, ok := GetPath(t.data, []string{"styles", "blocks"}, nil).(*Obj); ok {
		for _, name := range bl.Keys() {
			paths = append(paths, []string{"styles", "blocks", name})
			if els := asObj(GetPath(bl, []string{name, "elements"}, nil)); els != nil {
				for _, el := range els.Keys() {
					paths = append(paths, []string{"styles", "blocks", name, "elements", el})
				}
			}
		}
	}
	paths = append(paths, []string{"styles"})
	for _, p := range paths {
		bp := append(append([]string(nil), p...), "background", "backgroundImage")
		if c := GetPath(in, bp, nil); c != nil {
			SetPath(t.data, bp, c)
		}
	}
}

func toStrings(v any) []string {
	l, _ := v.([]any)
	out := make([]string, 0, len(l))
	for _, x := range l {
		out = append(out, toString(x))
	}
	return out
}

// defaultSlugs is get_default_slugs.
func defaultSlugs(data *Obj, nodePath []string) *Obj {
	slugs := NewObj()
	for _, meta := range presetsMetadata {
		path := append(append(append([]string(nil), nodePath...), meta.path...), "default")
		preset, ok := GetPath(data, path, nil).([]any)
		if !ok {
			continue
		}
		list := []any{}
		for _, item := range preset {
			if io, ok := item.(*Obj); ok && io.Has("slug") {
				list = append(list, io.Value("slug"))
			}
		}
		SetPath(slugs, meta.path, list)
	}
	return slugs
}

func (t *Tree) nameFromDefaults(slug string, basePath []string) (any, bool) {
	list, ok := GetPath(t.data, append(append([]string(nil), basePath...), "default"), nil).([]any)
	if !ok {
		return nil, false
	}
	for _, item := range list {
		if io, ok := item.(*Obj); ok && toString(io.Value("slug")) == slug {
			return io.Value("name"), true
		}
	}
	return nil, false
}

// StylesheetOptions are get_stylesheet's options.
type StylesheetOptions struct {
	// SkipBlockNodes leaves out the block nodes (wp_filter_out_block_nodes): blocks get their styles
	// from StylesForBlocks, only for the blocks a page renders.
	SkipBlockNodes bool
	// IncludeBlockStyleVariations adds the block style variation nodes.
	IncludeBlockStyleVariations bool
	// BaseLayoutStyles is for classic themes without theme.json (not used by block themes).
	BaseLayoutStyles bool
	// SkipRootLayoutStyles skips get_root_layout_rules.
	SkipRootLayoutStyles bool
	// Scope prefixes every node selector (scope_selector / scope_style_node_selectors).
	Scope string
}

// Stylesheet is get_stylesheet( $types, $origins, $options ). types: "variables", "styles", "presets",
// "custom-css".
func (t *Tree) Stylesheet(types []string, origins []string, opts StylesheetOptions) string {
	if origins == nil {
		origins = validOrigins
	}
	styleNs := styleNodes(t.data, t.blocks, opts.IncludeBlockStyleVariations, opts.SkipBlockNodes)
	settingNs := settingNodes(t.data, t.blocks)
	rootStyle := -1
	if len(styleNs) > 0 && styleNs[0].selector == rootBlockSelector {
		rootStyle = 0
	}
	if opts.Scope != "" {
		for i := range settingNs {
			settingNs[i].selector = scopeSelector(opts.Scope, settingNs[i].selector)
		}
		for i := range styleNs {
			styleNs[i] = scopeStyleNodeSelectors(opts.Scope, styleNs[i])
		}
	}
	var b strings.Builder
	if slices.Contains(types, "variables") {
		b.WriteString(t.cssVariables(settingNs, origins))
	}
	if slices.Contains(types, "styles") {
		if rootStyle >= 0 && !opts.SkipRootLayoutStyles {
			b.WriteString(t.rootLayoutRules(styleNs[0].selector, styleNs[0], layoutOptions{baseLayoutStyles: opts.BaseLayoutStyles}))
		}
		for _, n := range styleNs {
			if !n.hasSelector {
				continue
			}
			b.WriteString(t.StylesForBlock(n))
		}
	}
	if slices.Contains(types, "presets") {
		for _, n := range settingNs {
			if !n.hasSelector {
				continue
			}
			b.WriteString(computePresetClasses(asObj(GetPath(t.data, n.path, NewObj())), n.selector, origins))
		}
	}
	if slices.Contains(types, "custom-css") {
		if css, ok := GetPath(t.data, []string{"styles", "css"}, nil).(string); ok {
			b.WriteString(css)
		}
	}
	return b.String()
}

// GlobalStylesheet is wp_get_global_stylesheet() for a block theme with separate block assets (what
// wp_enqueue_global_styles prints before the per-block styles): the variables, then styles and presets,
// without the block nodes.
func (t *Tree) GlobalStylesheet() string {
	origins := []string{"default", "theme", "custom"}
	opts := StylesheetOptions{SkipBlockNodes: true}
	return t.Stylesheet([]string{"variables"}, origins, opts) + t.Stylesheet([]string{"styles", "presets"}, origins, opts)
}

// cssVariables is get_css_variables.
func (t *Tree) cssVariables(nodes []node, origins []string) string {
	var b strings.Builder
	global := t.Settings()
	for _, n := range nodes {
		if !n.hasSelector {
			continue
		}
		settings := asObj(GetPath(t.data, n.path, NewObj()))
		type group struct {
			selector string
			decls    []decl
		}
		groups := []*group{{selector: n.selector}}
		find := func(sel string) *group {
			for _, g := range groups {
				if g.selector == sel {
					return g
				}
			}
			g := &group{selector: sel}
			groups = append(groups, g)
			return g
		}
		for _, meta := range presetsMetadata {
			if meta.cssVars == "" {
				continue
			}
			values := settingsValuesBySlug(settings, meta, origins, global)
			if len(values) == 0 {
				continue
			}
			g := find(featureSelector(n.selectors, meta.path[0], n.selector))
			for _, v := range values {
				g.decls = append(g.decls, decl{replaceSlug(meta.cssVars, v.name), v.value})
			}
		}
		groups[0].decls = append(groups[0].decls, computeThemeVars(settings)...)
		for _, g := range groups {
			b.WriteString(toRuleset(g.selector, g.decls))
		}
	}
	return b.String()
}

// featureDecls is an ordered selector → declarations map.
type featureDecls struct {
	keys []string
	m    map[string][]decl
}

func (f *featureDecls) add(sel string, d []decl) {
	if f.m == nil {
		f.m = map[string][]decl{}
	}
	if _, ok := f.m[sel]; !ok {
		f.keys = append(f.keys, sel)
	}
	f.m[sel] = append(f.m[sel], d...)
}

func (f *featureDecls) set(sel string, d []decl) {
	if f.m == nil {
		f.m = map[string][]decl{}
	}
	if _, ok := f.m[sel]; !ok {
		f.keys = append(f.keys, sel)
	}
	f.m[sel] = d
}

func (f *featureDecls) rename(old, new string) {
	d, ok := f.m[old]
	if !ok {
		return
	}
	delete(f.m, old)
	for i, k := range f.keys {
		if k == old {
			f.keys = append(f.keys[:i:i], f.keys[i+1:]...)
			break
		}
	}
	f.set(new, d)
}

// featureDeclarationsForNode is get_feature_declarations_for_node; it removes the processed features
// from node (which is a copy).
func (t *Tree) featureDeclarationsForNode(meta node, nodeV *Obj) *featureDecls {
	out := &featureDecls{}
	if meta.selectors == nil || nodeV == nil {
		return out
	}
	settings := t.Settings()
	for _, feature := range meta.selectors.Keys() {
		fs := meta.selectors.Value(feature)
		if feature == "root" || feature == "css" || isEmpty(nodeV.Value(feature)) {
			continue
		}
		if fo, ok := fs.(*Obj); ok {
			for _, sub := range fo.Keys() {
				subSel := fo.Value(sub)
				fnode := asObj(nodeV.Value(feature))
				if sub == "root" || fnode == nil || isEmpty(fnode.Value(sub)) {
					continue
				}
				subNode := NewObj()
				inner := NewObj()
				inner.Set(sub, fnode.Value(sub))
				subNode.Set(feature, inner)
				out.add(toString(subSel), computeStyleProperties(subNode, settings, settings, nil, t.data, "", false))
				fnode.Delete(sub)
			}
		}
		var sel string
		switch v := fs.(type) {
		case string:
			sel = v
		case *Obj:
			if r, ok := v.Value("root").(string); ok && r != "" {
				sel = r
			}
		}
		if sel != "" {
			fnode := NewObj()
			fnode.Set(feature, nodeV.Value(feature))
			out.add(sel, computeStyleProperties(fnode, settings, settings, nil, t.data, "", false))
			nodeV.Delete(feature)
		}
	}
	return out
}

// processPseudoSelectors is process_pseudo_selectors.
func (t *Tree) processPseudoSelectors(nodeV *Obj, baseSelector, blockName string, meta *node, variation *variationNode) *featureDecls {
	out := &featureDecls{}
	pseudos, ok := validBlockPseudoSelectors[blockName]
	if !ok {
		return out
	}
	settings := t.Settings()
	for _, pseudo := range pseudos {
		pn := asObj(nodeV.Value(pseudo))
		if !nodeV.Has(pseudo) || nodeV.Value(pseudo) == nil {
			continue
		}
		if meta != nil {
			fd := t.featureDeclarationsForNode(*meta, pn.Clone())
			fd = updateParagraphTextIndentSelector(fd, settings, blockName)
			fd = updateButtonWidthDeclarations(fd, settings)
			for _, fsel := range fd.keys {
				target := fsel
				if variation != nil {
					target = blockStyleVariationFeatureSelector(*variation, fsel)
				}
				if d := fd.m[fsel]; len(d) > 0 {
					out.add(appendToSelector(target, pseudo), d)
				}
			}
		}
		if d := computeStyleProperties(pn, settings, settings, nil, nil, "", false); len(d) > 0 {
			out.add(appendToSelector(baseSelector, pseudo), d)
		}
	}
	return out
}

var pseudoElementRe = regexp.MustCompile(`([>+~\s]*::[a-zA-Z-]+)`)

// processBlocksCustomCSS is process_blocks_custom_css.
func processBlocksCustomCSS(css, selector string) string {
	if isEmpty(css) {
		return ""
	}
	var b strings.Builder
	for _, part := range strings.Split(css, "&") {
		if isEmpty(part) {
			continue
		}
		if !strings.Contains(part, "{") {
			b.WriteString(":root :where(" + strings.TrimSpace(selector) + "){" + strings.TrimSpace(part) + "}")
			continue
		}
		pieces := strings.Split(strings.ReplaceAll(part, "}", ""), "{")
		if len(pieces) != 2 {
			continue
		}
		nested, value := pieces[0], pieces[1]
		pseudo := ""
		if m := pseudoElementRe.FindStringSubmatch(nested); m != nil {
			pseudo = m[1]
			nested = strings.ReplaceAll(nested, pseudo, "")
		}
		var partSel string
		if strings.HasPrefix(nested, " ") {
			partSel = scopeSelector(selector, nested)
		} else {
			partSel = appendToSelector(selector, nested)
		}
		b.WriteString(":root :where(" + partSel + ")" + pseudo + "{" + strings.TrimSpace(value) + "}")
	}
	return b.String()
}

// updateParagraphTextIndentSelector is update_paragraph_text_indent_selector.
func updateParagraphTextIndentSelector(fd *featureDecls, settings *Obj, blockName string) *featureDecls {
	if blockName != "core/paragraph" {
		return fd
	}
	setting := GetPath(settings, []string{"blocks", "core/paragraph", "typography", "textIndent"}, nil)
	if setting == nil {
		setting = GetPath(settings, []string{"typography", "textIndent"}, nil)
	}
	if setting == nil {
		setting = "subsequent"
	}
	if setting != "all" {
		return fd
	}
	fd.rename(".wp-block-paragraph + .wp-block-paragraph", ".wp-block-paragraph")
	return fd
}

// updateButtonWidthDeclarations is update_button_width_declarations.
func updateButtonWidthDeclarations(fd *featureDecls, settings *Obj) *featureDecls {
	decls, ok := fd.m[".wp-block-button"]
	if !ok {
		return fd
	}
	for i, d := range decls {
		if d.name != "width" || d.value == nil {
			continue
		}
		s, _ := d.value.(string)
		var pct string
		if strings.HasSuffix(s, "%") {
			pct = phpFloat(parseFloatPrefix(s))
		}
		if pct == "" && strings.HasPrefix(s, "var(--wp--preset--dimension--") {
			slug := strings.TrimSuffix(s[len("var(--wp--preset--dimension--"):], ")")
			var sizes []any
			for _, src := range []any{
				GetPath(settings, []string{"blocks", "core/button", "dimensions", "dimensionSizes"}, nil),
				GetPath(settings, []string{"dimensions", "dimensionSizes"}, nil),
			} {
				if o := asObj(src); o != nil {
					for _, k := range o.Keys() {
						sizes = append(sizes, o.Value(k))
					}
				}
			}
		search:
			for _, originSizes := range sizes {
				l, ok := originSizes.([]any)
				if !ok {
					continue
				}
				for _, item := range l {
					p := asObj(item)
					if p != nil && toString(p.Value("slug")) == slug && p.Value("size") != nil {
						if sz, ok := p.Value("size").(string); ok && strings.HasSuffix(sz, "%") {
							pct = phpFloat(parseFloatPrefix(sz))
						}
						break search
					}
				}
			}
		}
		if pct == "" {
			continue
		}
		decls[i].value = "calc(" + pct + " * 1% - (var(--wp--style--block-gap, 0.5em) * (1 - " + pct + " / 100)))"
	}
	return fd
}

// parseFloatPrefix is PHP's (float) cast of a string: the leading number.
func parseFloatPrefix(s string) float64 {
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || s[end] == '.' || (end == 0 && (s[end] == '-' || s[end] == '+'))) {
		end++
	}
	v, _ := strconv.ParseFloat(s[:end], 64)
	return v
}

// scopeStyleNodeSelectors is scope_style_node_selectors.
func scopeStyleNodeSelectors(scope string, n node) node {
	n.selector = scopeSelector(scope, n.selector)
	if n.selectors.Len() == 0 {
		return n
	}
	scoped := NewObj()
	for _, f := range n.selectors.Keys() {
		switch v := n.selectors.Value(f).(type) {
		case string:
			scoped.Set(f, scopeSelector(scope, v))
		case *Obj:
			sub := NewObj()
			for _, k := range v.Keys() {
				sub.Set(k, scopeSelector(scope, toString(v.Value(k))))
			}
			scoped.Set(f, sub)
		default:
			scoped.Set(f, v)
		}
	}
	n.selectors = scoped
	return n
}
