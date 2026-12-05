package themejson

import (
	"regexp"
	"strconv"
	"strings"
)

// node is the metadata of a setting or style node (get_setting_nodes / get_style_nodes / get_block_nodes).
type node struct {
	name        string // block name ("" for root, elements, block elements)
	path        []string
	selector    string
	hasSelector bool // false: 'selector' => null
	selectors   *Obj // feature selectors
	elements    *Obj
	duotone     string
	variations  []variationNode
	css         string
	mediaQuery  string
	isBlockNode bool // a get_block_nodes() node (filtered out by wp_filter_out_block_nodes)
}

type variationNode struct {
	name     string
	path     []string
	selector string
}

// settingNodes is get_setting_nodes.
func settingNodes(tree *Obj, blocks *Blocks) []node {
	settings, ok := tree.Value("settings").(*Obj)
	if !ok {
		return nil
	}
	nodes := []node{{path: []string{"settings"}, selector: rootCSSPropertiesSelector, hasSelector: true}}
	bl, ok := settings.Value("blocks").(*Obj)
	if !ok {
		return nodes
	}
	for _, name := range bl.Keys() {
		n := node{path: []string{"settings", "blocks", name}}
		if m := blocks.Get(name); m != nil {
			n.selector, n.hasSelector = m.Selector, true
			n.selectors = m.Selectors
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// viewportMediaQueries is get_viewport_media_queries (without @desktop), in order.
func viewportMediaQueries(viewport any) []struct{ state, query string } {
	bp := sanitizeViewportSettings(viewport)
	var out []struct{ state, query string }
	mobile, hasMobile := "", false
	for _, b := range bp {
		if b.name == "mobile" {
			mobile, hasMobile = b.value, true
			out = append(out, struct{ state, query string }{"@mobile", "@media (width <= " + b.value + ")"})
		}
	}
	for _, b := range bp {
		if b.name == "tablet" {
			q := "@media (width <= " + b.value + ")"
			if hasMobile {
				q = "@media (" + mobile + " < width <= " + b.value + ")"
			}
			out = append(out, struct{ state, query string }{"@tablet", q})
		}
	}
	return out
}

var viewportSizeRe = regexp.MustCompile(`^(?:\d+|\d*\.\d+)(?:px|em|rem)$`)

func viewportPx(v any) (float64, string, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, "", false
	}
	s = strings.TrimSpace(s)
	if s == "" || !viewportSizeRe.MatchString(s) {
		return 0, "", false
	}
	var num float64
	switch {
	case strings.HasSuffix(s, "rem"):
		num, _ = strconv.ParseFloat(s[:len(s)-3], 64)
		return num * 16, s, true
	case strings.HasSuffix(s, "px"):
		num, _ = strconv.ParseFloat(s[:len(s)-2], 64)
		return num, s, true
	default:
		num, _ = strconv.ParseFloat(s[:len(s)-2], 64)
		return num * 16, s, true
	}
}

// sanitizeViewportSettings is sanitize_viewport_settings.
func sanitizeViewportSettings(v any) []struct{ name, value string } {
	o, ok := v.(*Obj)
	if !ok {
		return defaultViewportBreakpoints
	}
	type bp struct {
		name, value string
		px          float64
	}
	var found []bp
	for _, d := range defaultViewportBreakpoints {
		if px, val, ok := viewportPx(o.Value(d.name)); ok {
			found = append(found, bp{d.name, val, px})
		}
	}
	switch len(found) {
	case 0:
		return defaultViewportBreakpoints
	case 1:
		return []struct{ name, value string }{{found[0].name, found[0].value}}
	}
	out := []struct{ name, value string }{{"mobile", found[0].value}}
	if found[0].px < found[1].px {
		out = append(out, struct{ name, value string }{"tablet", found[1].value})
	}
	return out
}

// styleNodes is get_style_nodes (with wp_filter_out_block_nodes applied when skipBlocks).
func styleNodes(tree *Obj, blocks *Blocks, includeVariations, skipBlocks bool) []node {
	styles, ok := tree.Value("styles").(*Obj)
	if !ok {
		return nil
	}
	nodes := []node{{path: []string{"styles"}, selector: rootBlockSelector, hasSelector: true}}
	if els, ok := styles.Value("elements").(*Obj); ok {
		for _, e := range elements {
			el, ok := els.Get(e.name)
			if !ok || el == nil {
				continue
			}
			nodes = append(nodes, node{path: []string{"styles", "elements", e.name}, selector: e.selector, hasSelector: true})
			for _, pseudo := range validElementPseudoSelectors[e.name] {
				if eo, ok := el.(*Obj); ok && eo.Value(pseudo) != nil {
					nodes = append(nodes, node{path: []string{"styles", "elements", e.name}, selector: appendToSelector(e.selector, pseudo), hasSelector: true})
				}
			}
		}
	}
	if _, ok := styles.Value("blocks").(*Obj); !ok {
		return nodes
	}
	if skipBlocks {
		return nodes
	}
	return append(nodes, blockNodes(tree, blocks, includeVariations)...)
}

// blockNodes is get_block_nodes (selectors from the registry, not paths only).
func blockNodes(tree *Obj, blocks *Blocks, includeVariations bool) []node {
	bl, ok := GetPath(tree, []string{"styles", "blocks"}, nil).(*Obj)
	if !ok {
		return nil
	}
	mq := viewportMediaQueries(GetPath(tree, []string{"settings", "viewport"}, nil))
	var nodes []node
	for _, name := range bl.Keys() {
		bnode, _ := bl.Value(name).(*Obj)
		meta := blocks.Get(name)
		var selector string
		hasSelector := false
		var featureSelectors, elementSelectors *Obj
		var duotone string
		if meta != nil {
			selector, hasSelector = meta.Selector, true
			featureSelectors = meta.Selectors
			elementSelectors = meta.Elements
			duotone = meta.Duotone
		}
		var variations []variationNode
		if includeVariations {
			if vs, ok := bnode.Value("variations").(*Obj); ok {
				for _, v := range vs.Keys() {
					sel := ""
					if meta != nil {
						sel, _ = meta.StyleVariations.Value(v).(string)
					}
					variations = append(variations, variationNode{name: v, path: []string{"styles", "blocks", name, "variations", v}, selector: sel})
				}
			}
		}
		base := node{name: name, selector: selector, hasSelector: hasSelector, selectors: featureSelectors,
			elements: elementSelectors, duotone: duotone, variations: variations, css: selector, isBlockNode: true}
		n := base
		n.path = []string{"styles", "blocks", name}
		nodes = append(nodes, n)
		for _, m := range mq {
			if bnode.Value(m.state) != nil {
				r := base
				r.path = []string{"styles", "blocks", name, m.state}
				r.mediaQuery = m.query
				r.duotone = ""
				nodes = append(nodes, r)
			}
		}
		for _, pseudo := range validBlockPseudoSelectors[name] {
			hasPseudo := bnode.Value(pseudo) != nil
			hasResponsive := false
			for _, m := range mq {
				if GetPath(bnode, []string{m.state, pseudo}, nil) != nil {
					hasResponsive = true
					break
				}
			}
			if !hasPseudo && !hasResponsive {
				continue
			}
			pfs := NewObj()
			for _, f := range featureSelectors.Keys() {
				switch fs := featureSelectors.Value(f).(type) {
				case *Obj:
					sub := NewObj()
					for _, sf := range fs.Keys() {
						sub.Set(sf, appendToSelector(toString(fs.Value(sf)), pseudo))
					}
					pfs.Set(f, sub)
				default:
					pfs.Set(f, appendToSelector(toString(fs), pseudo))
				}
			}
			psel := appendToSelector(selector, pseudo)
			if hasPseudo {
				p := base
				p.path = []string{"styles", "blocks", name, pseudo}
				p.selector, p.css, p.selectors = psel, psel, pfs
				nodes = append(nodes, p)
			}
			for _, m := range mq {
				if GetPath(bnode, []string{m.state, pseudo}, nil) != nil {
					p := base
					p.path = []string{"styles", "blocks", name, m.state, pseudo}
					p.selector, p.css, p.selectors, p.mediaQuery, p.duotone = psel, psel, pfs, m.query, ""
					nodes = append(nodes, p)
				}
			}
		}
		for _, state := range validBlockCustomStates[name] {
			if bnode.Value(state) == nil || meta == nil || !meta.States.Has(state) {
				continue
			}
			csel := toString(meta.States.Value(state))
			c := base
			c.path = []string{"styles", "blocks", name, state}
			c.selector, c.css = csel, csel
			nodes = append(nodes, c)
			for _, pseudo := range validBlockPseudoSelectors[name] {
				if GetPath(bnode, []string{state, pseudo}, nil) != nil {
					cp := base
					cp.path = []string{"styles", "blocks", name, state, pseudo}
					s := appendToSelector(csel, pseudo)
					cp.selector, cp.css = s, s
					nodes = append(nodes, cp)
				}
			}
		}

		// Element nodes of the block.
		var names []string
		seen := map[string]bool{}
		addNames := func(o *Obj) {
			for _, k := range o.Keys() {
				if !seen[k] {
					seen[k] = true
					names = append(names, k)
				}
			}
		}
		addNames(bnode.Obj("elements"))
		for _, m := range mq {
			addNames(asObj(GetPath(bnode, []string{m.state, "elements"}, nil)))
		}
		for _, el := range names {
			esel, ok := elementSelectors.Value(el).(string)
			if !ok {
				continue
			}
			elPath := []string{"styles", "blocks", name, "elements", el}
			if GetPath(bnode, []string{"elements", el}, nil) != nil {
				nodes = append(nodes, node{path: elPath, selector: esel, hasSelector: true, isBlockNode: true})
			}
			for _, m := range mq {
				if GetPath(bnode, []string{m.state, "elements", el}, nil) != nil {
					nodes = append(nodes, node{path: []string{"styles", "blocks", name, m.state, "elements", el}, selector: esel, hasSelector: true, mediaQuery: m.query, isBlockNode: true})
				}
			}
			for _, pseudo := range validElementPseudoSelectors[el] {
				if GetPath(bnode, []string{"elements", el, pseudo}, nil) != nil {
					nodes = append(nodes, node{path: elPath, selector: appendToSelector(esel, pseudo), hasSelector: true, isBlockNode: true})
				}
				for _, m := range mq {
					if GetPath(bnode, []string{m.state, "elements", el, pseudo}, nil) != nil {
						nodes = append(nodes, node{path: []string{"styles", "blocks", name, m.state, "elements", el}, selector: appendToSelector(esel, pseudo), hasSelector: true, mediaQuery: m.query, isBlockNode: true})
					}
				}
			}
		}
	}
	return nodes
}

var firstCompound = regexp.MustCompile(`[^\s:]+`)

// blockStyleVariationSelector is get_block_style_variation_selector: the variation class appended to
// the first compound selector of each selector in the list.
func blockStyleVariationSelector(variation, blockSelector string) string {
	class := ".is-style-" + variation
	if blockSelector == "" {
		return class
	}
	parts := splitSelectorList(blockSelector)
	for i, p := range parts {
		if loc := firstCompound.FindStringIndex(p); loc != nil {
			parts[i] = p[:loc[1]] + class + p[loc[1]:]
		}
	}
	return strings.Join(parts, ", ")
}

// blockStyleVariationFeatureSelector is get_block_style_variation_feature_selector.
func blockStyleVariationFeatureSelector(v variationNode, featureSelector string) string {
	name := v.name
	if name == "" && len(v.path) > 0 {
		name = v.path[len(v.path)-1]
	}
	if name == "" {
		if v.selector != "" {
			return v.selector
		}
		return featureSelector
	}
	prefix := ".is-style-" + name + " "
	parts := splitSelectorList(featureSelector)
	for i, p := range parts {
		parts[i] = strings.TrimPrefix(p, prefix)
	}
	return blockStyleVariationSelector(name, strings.Join(parts, ", "))
}

// MediaQuery is one responsive style state and its media query.
type MediaQuery struct{ State, Query string }

// ViewportMediaQueries is WP_Theme_JSON::get_viewport_media_queries( $viewport ) ("@mobile", "@tablet").
func ViewportMediaQueries(viewport any) []MediaQuery {
	var out []MediaQuery
	for _, m := range viewportMediaQueries(viewport) {
		out = append(out, MediaQuery{m.state, m.query})
	}
	return out
}
