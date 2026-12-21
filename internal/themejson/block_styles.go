package themejson

import (
	"slices"
	"strings"
)

// styleNodeCopy copies what featureDeclarationsForNode removes from a style node: its top level and the
// objects of the features that have their own selectors. The rest is only read, so it stays shared with
// the tree (a deep copy of the root node would copy the styles of every block).
func styleNodeCopy(v any, selectors *Obj) *Obj {
	src := asObj(v)
	if src == nil {
		return nil
	}
	c := shallowCopy(src)
	for _, feature := range selectors.Keys() {
		if fo, ok := c.Value(feature).(*Obj); ok && fo != nil {
			c.Set(feature, shallowCopy(fo))
		}
	}
	return c
}

// StylesForBlock is get_styles_for_block for one style node.
func (t *Tree) StylesForBlock(meta node) string {
	nodeV := styleNodeCopy(GetPath(t.data, meta.path, NewObj()), meta.selectors)
	if nodeV == nil {
		nodeV = NewObj()
	}
	settings := t.Settings()
	useRootPadding := settings.Value("useRootPaddingAwareAlignments") == true
	selector := meta.selector
	fd := t.featureDeclarationsForNode(meta, nodeV)
	isRoot := selector == rootBlockSelector
	mediaQuery := meta.mediaQuery
	mq := viewportMediaQueries(settings.Value("viewport"))
	blockName := meta.name
	fd = updateParagraphTextIndentSelector(fd, settings, blockName)
	blockElements := meta.elements
	fd = updateButtonWidthDeclarations(fd, settings)

	variationDecls := &featureDecls{}
	variationCustomCSS := map[string]string{}
	variationResponsiveCSS := map[string]string{}
	var variationResponsivePseudo []struct{ sel, css string }
	type layoutMeta struct {
		meta  node
		nodeV *Obj
	}
	variationLayout := map[string]layoutMeta{}

	if mediaQuery == "" && len(meta.variations) > 0 {
		for _, v := range meta.variations {
			vnode := styleNodeCopy(GetPath(t.data, v.path, NewObj()), meta.selectors)
			if vnode == nil {
				vnode = NewObj()
			}
			vd := t.featureDeclarationsForNode(meta, vnode)
			vd = updateParagraphTextIndentSelector(vd, settings, blockName)
			vd = updateButtonWidthDeclarations(vd, settings)
			for _, sel := range vd.keys {
				variationDecls.set(blockStyleVariationFeatureSelector(v, sel), vd.m[sel])
			}
			variationDecls.set(v.selector, computeStyleProperties(vnode, settings, settings, nil, t.data, "", false))

			bn := blockName
			if bn == "" && slices.Contains(meta.path, "blocks") && len(meta.path) >= 3 {
				bn = meta.path[2]
			}
			vv := v
			pd := t.processPseudoSelectors(vnode, v.selector, bn, &meta, &vv)
			for _, sel := range pd.keys {
				variationDecls.set(sel, pd.m[sel])
			}
			if css, ok := vnode.Value("css").(string); ok {
				variationCustomCSS[v.selector] = processBlocksCustomCSS(css, v.selector)
			}
			if GetPath(vnode, []string{"spacing", "blockGap"}, nil) != nil {
				lm := node{name: bn, path: v.path, selector: v.selector + meta.css, hasSelector: true}
				variationLayout[v.selector] = layoutMeta{lm, vnode}
			}

			var respCSS, respPseudo strings.Builder
			for _, m := range mq {
				bpNode := asObj(vnode.Value(m.state))
				if bpNode == nil {
					continue
				}
				bfd := t.featureDeclarationsForNode(meta, bpNode.Clone())
				bfd = updateParagraphTextIndentSelector(bfd, settings, bn)
				bfd = updateButtonWidthDeclarations(bfd, settings)
				for _, fsel := range bfd.keys {
					combined := blockStyleVariationFeatureSelector(v, fsel)
					respCSS.WriteString(m.query + "{" + toRuleset(":root :where("+combined+")", bfd.m[fsel]) + "}")
				}
				if d := computeStyleProperties(bpNode, settings, settings, nil, t.data, "", false); len(d) > 0 {
					respCSS.WriteString(m.query + "{" + toRuleset(":root :where("+v.selector+")", d) + "}")
				}
				bpd := t.processPseudoSelectors(bpNode, v.selector, bn, &meta, &vv)
				for _, ps := range bpd.keys {
					if len(bpd.m[ps]) == 0 {
						continue
					}
					respPseudo.WriteString(m.query + "{" + toRuleset(":root :where("+ps+")", bpd.m[ps]) + "}")
				}
				if css, ok := bpNode.Value("css").(string); ok {
					respCSS.WriteString(m.query + "{" + processBlocksCustomCSS(css, v.selector) + "}")
				}
				if GetPath(bpNode, []string{"spacing", "blockGap"}, nil) != nil {
					lm := node{name: bn, path: v.path, selector: v.selector + meta.css, hasSelector: true}
					respCSS.WriteString(t.layoutStyles(lm, layoutOptions{node: bpNode, hasNode: true, mediaQuery: m.query}))
				}
				if els := asObj(bpNode.Value("elements")); els != nil && blockElements.Len() > 0 {
					for _, en := range els.Keys() {
						esel, ok := blockElements.Value(en).(string)
						if !ok {
							continue
						}
						ves := blockStyleVariationFeatureSelector(v, esel)
						enode := els.Value(en)
						if d := computeStyleProperties(enode, settings, settings, nil, t.data, "", false); len(d) > 0 {
							respCSS.WriteString(m.query + "{" + toRuleset(":root :where("+ves+")", d) + "}")
						}
						if css, ok := GetPath(enode, []string{"css"}, nil).(string); ok {
							respCSS.WriteString(m.query + "{" + processBlocksCustomCSS(css, ves) + "}")
						}
						for _, pseudo := range validElementPseudoSelectors[en] {
							pn := GetPath(enode, []string{pseudo}, nil)
							if pn == nil {
								continue
							}
							d := computeStyleProperties(pn, settings, settings, nil, t.data, "", false)
							if len(d) == 0 {
								continue
							}
							respPseudo.WriteString(m.query + "{" + toRuleset(":root :where("+appendToSelector(ves, pseudo)+")", d) + "}")
						}
					}
				}
			}
			if respCSS.Len() > 0 {
				variationResponsiveCSS[v.selector] = respCSS.String()
			}
			if respPseudo.Len() > 0 {
				variationResponsivePseudo = append(variationResponsivePseudo, struct{ sel, css string }{v.selector, respPseudo.String()})
			}
		}
	}

	isElement := slices.Contains(meta.path, "elements")
	currentElement := ""
	if isElement {
		currentElement = meta.path[len(meta.path)-1]
	}
	pseudoSelector := ""
	for _, p := range validElementPseudoSelectors[currentElement] {
		if pseudoMatch(p, selector) {
			pseudoSelector = p
			break
		}
	}
	var decls []decl
	if pseudoSelector != "" && nodeV.Value(pseudoSelector) != nil && slices.Contains(validElementPseudoSelectors[currentElement], pseudoSelector) {
		decls = computeStyleProperties(nodeV.Value(pseudoSelector), settings, settings, nil, t.data, selector, useRootPadding)
	} else {
		decls = computeStyleProperties(nodeV, settings, settings, nil, t.data, selector, useRootPadding)
	}

	var b strings.Builder
	var duotoneDecls, kept []decl
	setRootMinHeight := false
	for _, d := range decls {
		if d.name == "filter" {
			if d.value != "unset" {
				duotoneDecls = append(duotoneDecls, d)
			}
		} else {
			kept = append(kept, d)
		}
		if isRoot && (d.name == "background-image" || d.name == "background") {
			setRootMinHeight = true
		}
	}
	decls = kept
	if setRootMinHeight {
		b.WriteString(toRuleset("html", []decl{{"min-height", "calc(100% - var(--wp-admin--admin-bar--height, 0px))"}}))
	}
	if selector == ".wp-block-separator" {
		decls = updateSeparatorDeclarations(decls)
	}
	elementOnly := isRoot
	if !elementOnly && currentElement != "" {
		if es, ok := elementSelector(currentElement); ok && currentElement != "button" && currentElement != "caption" && es == selector {
			elementOnly = true
		}
	}
	general := ":root :where(" + selector + ")"
	if elementOnly {
		general = selector
	}
	b.WriteString(toRuleset(general, decls))
	if meta.duotone != "" && len(duotoneDecls) > 0 {
		b.WriteString(toRuleset(meta.duotone, duotoneDecls))
	}
	if !isRoot && meta.name != "" {
		b.WriteString(t.layoutStyles(meta, layoutOptions{}))
	}
	for _, sel := range fd.keys {
		b.WriteString(toRuleset(":root :where("+sel+")", fd.m[sel]))
	}
	for _, sel := range variationDecls.keys {
		b.WriteString(toRuleset(":root :where("+sel+")", variationDecls.m[sel]))
		if lm, ok := variationLayout[sel]; ok {
			b.WriteString(t.layoutStyles(lm.meta, layoutOptions{node: lm.nodeV, hasNode: true}))
		}
		b.WriteString(variationCustomCSS[sel])
		b.WriteString(variationResponsiveCSS[sel])
	}
	for _, p := range variationResponsivePseudo {
		b.WriteString(p.css)
	}
	if css, ok := nodeV.Value("css").(string); ok && !isRoot {
		cssSel := selector
		switch fs := meta.selectors.Value("css").(type) {
		case string:
			cssSel = fs
		case *Obj:
			if r, ok := fs.Value("root").(string); ok {
				cssSel = r
			}
		}
		b.WriteString(processBlocksCustomCSS(css, cssSel))
	}
	out := b.String()
	if mediaQuery != "" && out != "" {
		out = mediaQuery + "{" + out + "}"
	}
	return out
}

// pseudoMatch: the pseudo selector occurs in the selector, not followed by "-" (":focus" is not
// ":focus-visible").
func pseudoMatch(pseudo, selector string) bool {
	for i := 0; ; {
		j := strings.Index(selector[i:], pseudo)
		if j < 0 {
			return false
		}
		end := i + j + len(pseudo)
		if end >= len(selector) || selector[end] != '-' {
			return true
		}
		i = i + j + 1
	}
}

// updateSeparatorDeclarations is update_separator_declarations.
func updateSeparatorDeclarations(decls []decl) []decl {
	var bg any
	border, text := false, false
	for _, d := range decls {
		switch {
		case d.name == "background-color" && isEmpty(bg) && d.value != nil:
			bg = d.value
		case d.name == "border-color":
			border = true
		case d.name == "color":
			text = true
		}
		if !isEmpty(bg) && border && text {
			break
		}
	}
	if !isEmpty(bg) && !border && !text {
		decls = append(decls, decl{"color", bg})
	}
	return decls
}

// BlockStyleNodes returns the block nodes (get_styles_block_nodes) for per-block global styles.
func (t *Tree) BlockStyleNodes() []node { return blockNodes(t.data, t.blocks, false) }

// StylesForBlocks returns the global styles of the blocks a page renders (wp_add_global_styles_for_blocks
// with on-demand block assets): for each block node, in tree order, its CSS when the block (or, for a
// block's element node, the block the path names) is in rendered.
func (t *Tree) StylesForBlocks(rendered func(blockName string) bool) string {
	var b strings.Builder
	for _, n := range t.BlockStyleNodes() {
		name := n.name
		if name == "" && len(n.path) >= 3 && n.path[1] == "blocks" {
			name = n.path[2]
		}
		if name == "" || (strings.HasPrefix(name, "core/") && !rendered(name)) {
			continue
		}
		b.WriteString(t.StylesForBlock(n))
	}
	return b.String()
}

// PageGlobalStyles is the "global-styles" inline style of a block theme page, as
// wp_enqueue_global_styles and wp_add_global_styles_for_blocks build it: the global stylesheet, the
// Customizer's Additional CSS (wp_get_custom_css), the custom CSS of global styles (styles.css), then
// the styles of the blocks the page renders.
func (t *Tree) PageGlobalStyles(additionalCSS string, rendered func(blockName string) bool) string {
	s := t.GlobalStylesheet()
	if c := strings.TrimSpace(additionalCSS); c != "" {
		s += "\n" + c
	}
	s += t.Stylesheet([]string{"custom-css"}, []string{"default", "theme", "custom"}, StylesheetOptions{SkipBlockNodes: true})
	return s + t.StylesForBlocks(rendered)
}
