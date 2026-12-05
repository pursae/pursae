package themejson

import (
	"fmt"
	"regexp"
	"strings"
)

// Layout definitions (wp_get_layout_definitions, wp-includes/block-supports/layout.php) and the layout
// styles of global styles (get_layout_styles, get_root_layout_rules).

type layoutRule struct {
	selector string
	rules    []layoutDecl
}

// layoutDecl: value nil means "the block gap value".
type layoutDecl struct {
	property string
	value    *string
}

func lv(s string) *string { return &s }

type layoutDefinition struct {
	key, name, slug, className, displayMode string
	baseStyles, spacingStyles               []layoutRule
}

var layoutDefinitions = []layoutDefinition{
	{key: "default", name: "default", slug: "flow", className: "is-layout-flow",
		baseStyles: []layoutRule{
			{" > .alignleft", []layoutDecl{{"float", lv("left")}, {"margin-inline-start", lv("0")}, {"margin-inline-end", lv("2em")}}},
			{" > .alignright", []layoutDecl{{"float", lv("right")}, {"margin-inline-start", lv("2em")}, {"margin-inline-end", lv("0")}}},
			{" > .aligncenter", []layoutDecl{{"margin-left", lv("auto !important")}, {"margin-right", lv("auto !important")}}},
		},
		spacingStyles: []layoutRule{
			{" > :first-child", []layoutDecl{{"margin-block-start", lv("0")}}},
			{" > :last-child", []layoutDecl{{"margin-block-end", lv("0")}}},
			{" > *", []layoutDecl{{"margin-block-start", nil}, {"margin-block-end", lv("0")}}},
		}},
	{key: "constrained", name: "constrained", slug: "constrained", className: "is-layout-constrained",
		baseStyles: []layoutRule{
			{" > .alignleft", []layoutDecl{{"float", lv("left")}, {"margin-inline-start", lv("0")}, {"margin-inline-end", lv("2em")}}},
			{" > .alignright", []layoutDecl{{"float", lv("right")}, {"margin-inline-start", lv("2em")}, {"margin-inline-end", lv("0")}}},
			{" > .aligncenter", []layoutDecl{{"margin-left", lv("auto !important")}, {"margin-right", lv("auto !important")}}},
			{" > :where(:not(.alignleft):not(.alignright):not(.alignfull))", []layoutDecl{{"max-width", lv("var(--wp--style--global--content-size)")}, {"margin-left", lv("auto !important")}, {"margin-right", lv("auto !important")}}},
			{" > .alignwide", []layoutDecl{{"max-width", lv("var(--wp--style--global--wide-size)")}}},
		},
		spacingStyles: []layoutRule{
			{" > :first-child", []layoutDecl{{"margin-block-start", lv("0")}}},
			{" > :last-child", []layoutDecl{{"margin-block-end", lv("0")}}},
			{" > *", []layoutDecl{{"margin-block-start", nil}, {"margin-block-end", lv("0")}}},
		}},
	{key: "flex", name: "flex", slug: "flex", className: "is-layout-flex", displayMode: "flex",
		baseStyles: []layoutRule{
			{"", []layoutDecl{{"flex-wrap", lv("wrap")}, {"align-items", lv("center")}}},
			{" > :is(*, div)", []layoutDecl{{"margin", lv("0")}}},
		},
		spacingStyles: []layoutRule{{"", []layoutDecl{{"gap", nil}}}}},
	{key: "grid", name: "grid", slug: "grid", className: "is-layout-grid", displayMode: "grid",
		baseStyles:    []layoutRule{{" > :is(*, div)", []layoutDecl{{"margin", lv("0")}}}},
		spacingStyles: []layoutRule{{"", []layoutDecl{{"gap", nil}}}}},
}

var layoutSelectorPattern = regexp.MustCompile(`^[a-zA-Z0-9\-\.\,\ *+>:\(\)]*$`)

// layoutOptions are get_layout_styles' options.
type layoutOptions struct {
	node             any // overrides the node at metadata.path
	hasNode          bool
	mediaQuery       string
	baseLayoutStyles bool
}

// layoutStyles is get_layout_styles.
func (t *Tree) layoutStyles(meta node, opts layoutOptions) string {
	var b strings.Builder
	var bt *BlockMeta
	if meta.name != "" {
		bt = t.blocks.Get(meta.name)
		if !bt.hasSupport("layout") && !bt.hasSupport("__experimentalLayout") {
			return ""
		}
	}
	selector := meta.selector
	settings := t.data.Obj("settings")
	hasBlockGapSupport := GetPath(settings, []string{"spacing", "blockGap"}, nil) != nil
	var nodeV any
	if opts.hasNode {
		nodeV = opts.node
	} else {
		nodeV = GetPath(t.data, meta.path, NewObj())
	}

	var blockGap any
	if !hasBlockGapSupport {
		if selector == rootBlockSelector {
			blockGap = "0.5em"
		}
		if bt != nil {
			blockGap = GetPath(bt.Supports, []string{"spacing", "blockGap", "__experimentalDefault"}, nil)
		}
	} else {
		blockGap = getPropertyValue(nodeV, []string{"spacing", "blockGap"}, t.data)
	}
	if o, ok := blockGap.(*Obj); ok {
		if o.Has("top") && o.Value("top") != nil && o.Has("left") && o.Value("left") != nil {
			row := toString(getPropertyValue(nodeV, []string{"spacing", "blockGap", "top"}, t.data))
			col := toString(getPropertyValue(nodeV, []string{"spacing", "blockGap", "left"}, t.data))
			if row == col {
				blockGap = row
			} else {
				blockGap = row + " " + col
			}
		} else {
			blockGap = nil
		}
	}
	if blockGap != nil && blockGap != false && blockGap != "" {
		gap := toString(blockGap)
		for _, def := range layoutDefinitions {
			if !hasBlockGapSupport && def.key != "flex" && def.key != "grid" {
				continue
			}
			if def.className == "" || len(def.spacingStyles) == 0 {
				continue
			}
			for _, rule := range def.spacingStyles {
				if !layoutSelectorPattern.MatchString(rule.selector) || len(rule.rules) == 0 {
					continue
				}
				var decls []decl
				for _, r := range rule.rules {
					v := gap
					if r.value != nil {
						v = *r.value
					}
					if isSafeCSSDeclaration(r.property, v) {
						decls = append(decls, decl{r.property, v})
					}
				}
				var sel string
				if !hasBlockGapSupport {
					if selector == rootBlockSelector {
						sel = fmt.Sprintf(":where(.%s%s)", def.className, rule.selector)
					} else {
						sel = fmt.Sprintf(":where(%s.%s%s)", selector, def.className, rule.selector)
					}
				} else if selector == rootBlockSelector {
					sel = fmt.Sprintf(":root :where(.%s)%s", def.className, rule.selector)
				} else {
					sel = fmt.Sprintf(":root :where(%s-%s)%s", selector, def.className, rule.selector)
				}
				b.WriteString(toRuleset(sel, decls))
			}
		}
	}

	if selector == rootBlockSelector {
		hasSizes := GetPath(settings, []string{"layout", "contentSize"}, nil) != nil || GetPath(settings, []string{"layout", "wideSize"}, nil) != nil
		for _, def := range layoutDefinitions {
			if def.className == "" {
				continue
			}
			if def.displayMode == "block" || def.displayMode == "flex" || def.displayMode == "grid" {
				b.WriteString(toRuleset(fmt.Sprintf("%s .%s", selector, def.className), []decl{{"display", def.displayMode}}))
			}
			for _, rule := range def.baseStyles {
				if opts.baseLayoutStyles && (def.name == "default" || def.name == "constrained") {
					continue
				}
				if !layoutSelectorPattern.MatchString(rule.selector) || len(rule.rules) == 0 {
					continue
				}
				var decls []decl
				for _, r := range rule.rules {
					v := *r.value
					if (strings.Contains(v, "--global--content-size") || strings.Contains(v, "--global--wide-size")) && !hasSizes {
						continue
					}
					if isSafeCSSDeclaration(r.property, v) {
						decls = append(decls, decl{r.property, v})
					}
				}
				b.WriteString(toRuleset("."+def.className+rule.selector, decls))
			}
		}
	}
	out := b.String()
	if opts.mediaQuery != "" && out != "" {
		out = opts.mediaQuery + "{" + out + "}"
	}
	return out
}

// rootLayoutRules is get_root_layout_rules.
func (t *Tree) rootLayoutRules(selector string, meta node, opts layoutOptions) string {
	var b strings.Builder
	settings := t.data.Obj("settings")
	useRootPadding := settings.Value("useRootPaddingAwareAlignments") == true
	content := GetPath(settings, []string{"layout", "contentSize"}, nil)
	wide := GetPath(settings, []string{"layout", "wideSize"}, nil)
	if content != nil || wide != nil {
		cs := content
		if cs == nil {
			cs = wide
		}
		ws := wide
		if ws == nil {
			ws = content
		}
		c, w := toString(cs), toString(ws)
		if !isSafeCSSDeclaration("max-width", c) {
			c = "initial"
		}
		if !isSafeCSSDeclaration("max-width", w) {
			w = "initial"
		}
		b.WriteString(rootCSSPropertiesSelector + " { --wp--style--global--content-size: " + c + ";")
		b.WriteString("--wp--style--global--wide-size: " + w + "; }")
	}
	b.WriteString(":where(body) { margin: 0; }")
	if useRootPadding {
		b.WriteString(".wp-site-blocks { padding-top: var(--wp--style--root--padding-top); padding-bottom: var(--wp--style--root--padding-bottom); }")
		b.WriteString(".has-global-padding { padding-right: var(--wp--style--root--padding-right); padding-left: var(--wp--style--root--padding-left); }")
		b.WriteString(".has-global-padding > .alignfull { margin-right: calc(var(--wp--style--root--padding-right) * -1); margin-left: calc(var(--wp--style--root--padding-left) * -1); }")
		b.WriteString(".has-global-padding :where(:not(.alignfull.is-layout-flow) > .has-global-padding:not(.wp-block-block, .alignfull)) { padding-right: 0; padding-left: 0; }")
		b.WriteString(".has-global-padding :where(:not(.alignfull.is-layout-flow) > .has-global-padding:not(.wp-block-block, .alignfull)) > .alignfull { margin-left: 0; margin-right: 0; }")
	}
	if !opts.baseLayoutStyles {
		b.WriteString(".wp-site-blocks > .alignleft { float: left; margin-right: 2em; }")
		b.WriteString(".wp-site-blocks > .alignright { float: right; margin-left: 2em; }")
		b.WriteString(".wp-site-blocks > .aligncenter { justify-content: center; margin-left: auto; margin-right: auto; }")
	}
	if GetPath(settings, []string{"spacing", "blockGap"}, nil) != nil {
		gap := toString(getPropertyValue(t.data, []string{"styles", "spacing", "blockGap"}, nil))
		b.WriteString(":where(.wp-site-blocks) > * { margin-block-start: " + gap + "; margin-block-end: 0; }")
		b.WriteString(":where(.wp-site-blocks) > :first-child { margin-block-start: 0; }")
		b.WriteString(":where(.wp-site-blocks) > :last-child { margin-block-end: 0; }")
		b.WriteString(rootCSSPropertiesSelector + " { --wp--style--block-gap: " + gap + "; }")
	}
	b.WriteString(t.layoutStyles(meta, opts))
	return b.String()
}
