package blocksupports

import (
	"regexp"
	"strings"

	"wpgo/internal/styleengine"
	tj "wpgo/internal/themejson"
)

// Elements support (wp-includes/block-supports/elements.php) and block style variations
// (block-style-variations.php).

var elementColorPaths = []struct {
	element string
	paths   [][]string
}{
	{"button", [][]string{{"button", "color", "text"}, {"button", "color", "background"}, {"button", "color", "gradient"}}},
	{"link", [][]string{{"link", "color", "text"}, {"link", ":hover", "color", "text"}}},
	{"heading", func() [][]string {
		var out [][]string
		for _, e := range []string{"heading", "h1", "h2", "h3", "h4", "h5", "h6"} {
			out = append(out, []string{e, "color", "text"}, []string{e, "color", "background"}, []string{e, "color", "gradient"})
		}
		return out
	}()},
}

// elementsSupportStyles is wp_render_elements_support_styles.
func (c *Context) elementsSupportStyles(b *Block) {
	m := c.meta(b.Name)
	if m == nil {
		return
	}
	els := tj.AsObj(tj.GetPath(b.Attrs, []string{"style", "elements"}, nil))
	if tj.IsEmpty(els) {
		return
	}
	skip := map[string]bool{
		"link":    skipSerialization(m, "color", "link"),
		"heading": skipSerialization(m, "color", "heading"),
		"button":  skipSerialization(m, "color", "button"),
	}
	if skip["link"] && skip["heading"] && skip["button"] {
		return
	}
	add := false
	for _, e := range elementColorPaths {
		if skip[e.element] {
			continue
		}
		for _, p := range e.paths {
			if tj.GetPath(els, p, nil) != nil {
				add = true
				break
			}
		}
		if add {
			break
		}
	}
	if !add {
		return
	}
	cls := c.uniquePrefixedID("wp-elements-")
	if cn, ok := b.Attrs.Value("className").(string); ok {
		b.Attrs.Set("className", cn+" "+cls)
	} else if b.Attrs.Has("className") && b.Attrs.Value("className") != nil {
		b.Attrs.Set("className", tj.ToString(b.Attrs.Value("className"))+" "+cls)
	} else {
		b.Attrs.Set("className", cls)
	}
	types := []struct {
		element, selector, hover string
		children                 []string
	}{
		{"button", "." + cls + " .wp-element-button, ." + cls + " .wp-block-button__link", "", nil},
		{"link", "." + cls + " a:where(:not(.wp-element-button))", "." + cls + " a:where(:not(.wp-element-button)):hover", nil},
		{"heading", "." + cls + " h1, ." + cls + " h2, ." + cls + " h3, ." + cls + " h4, ." + cls + " h5, ." + cls + " h6", "", []string{"h1", "h2", "h3", "h4", "h5", "h6"}},
	}
	for _, t := range types {
		if skip[t.element] {
			continue
		}
		obj := els.Value(t.element)
		if !tj.IsEmpty(obj) {
			styleengine.GetStyles(obj, t.selector, c.Store)
			if hv := tj.GetPath(obj, []string{":hover"}, nil); hv != nil && t.hover != "" {
				styleengine.GetStyles(hv, t.hover, c.Store)
			}
		}
		for _, h := range t.children {
			if ho := els.Value(h); !tj.IsEmpty(ho) {
				styleengine.GetStyles(ho, "."+cls+" "+h, c.Store)
			}
		}
	}
}

// elementsClassName is wp_render_elements_class_name.
func (c *Context) elementsClassName(b *Block, content string) string {
	cn, ok := b.Attrs.Value("className").(string)
	if !ok || !strings.Contains(cn, "wp-elements-") {
		return content
	}
	matched := ""
	for _, tok := range strings.FieldsFunc(cn, func(r rune) bool { return r == ' ' || r == '\t' || r == '\f' || r == '\r' || r == '\n' }) {
		if strings.HasPrefix(tok, "wp-elements-") {
			matched = tok
			break
		}
	}
	if matched == "" {
		return content
	}
	p := newTagProcessor(content)
	if p.nextTag(false) {
		p.addClass(matched)
	}
	return p.String()
}

var variationNameRe = regexp.MustCompile(`\bis-style-(\S+)`)

// variationNamesFromClass is wp_get_block_style_variation_name_from_class (names other than "default").
func variationNamesFromClass(cls string) []string {
	var out []string
	for _, m := range variationNameRe.FindAllStringSubmatch(cls, -1) {
		name := m[1]
		// \b at the end: the PCRE match stops before a trailing non-word character.
		name = strings.TrimRightFunc(name, func(r rune) bool { return !isWordRune(r) })
		if name == "" || strings.HasPrefix(m[1], "default") {
			continue
		}
		out = append(out, name)
	}
	return out
}

func isWordRune(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// resolveRefValues is wp_resolve_block_style_variation_ref_values.
func resolveRefValues(data *tj.Obj, themeJSON *tj.Obj) {
	for _, k := range append([]string(nil), data.Keys()...) {
		v := data.Value(k)
		o := tj.AsObj(v)
		if o == nil {
			continue
		}
		if o.Has("ref") {
			ref, isStr := o.Value("ref").(string)
			if tj.IsEmpty(o.Value("ref")) || !isStr {
				data.Delete(k)
			}
			refValue := tj.GetPath(themeJSON, strings.Split(ref, "."), nil)
			if refValue == nil {
				data.Delete(k)
			} else {
				data.Set(k, refValue)
			}
			continue
		}
		resolveRefValues(o, themeJSON)
	}
}

// variationSupportStyles is wp_render_block_style_variation_support_styles.
func (c *Context) variationSupportStyles(b *Block) {
	cls, _ := b.Attrs.Value("className").(string)
	variations := variationNamesFromClass(cls)
	if len(variations) == 0 {
		return
	}
	theme := c.Tree.Raw()
	var data *tj.Obj
	var variation string
	for _, v := range variations {
		variation = v
		data = tj.AsObj(tj.CloneValue(tj.GetPath(theme, []string{"styles", "blocks", b.Name, "variations", v}, nil)))
		if !tj.IsEmpty(data) {
			break
		}
	}
	if tj.IsEmpty(data) {
		return
	}
	resolveRefValues(data, theme)
	instance := c.uniqueID(variation + "--")
	className := "is-style-" + instance
	updated := cls + " " + className

	elementsData := data.Value("elements")
	if elementsData == nil {
		elementsData = tj.NewObj()
	}
	blocksData := tj.AsObj(data.Value("blocks"))
	if blocksData == nil {
		blocksData = tj.NewObj()
	}
	data.Delete("elements")
	data.Delete("blocks")
	tj.SetPath(blocksData, []string{b.Name, "variations", instance}, data)

	config := tj.NewObj()
	config.Set("version", 3)
	settings := tj.NewObj()
	tj.SetPath(settings, []string{"spacing", "blockGap"}, true)
	if vp := tj.GetPath(theme, []string{"settings", "viewport"}, nil); vp != nil {
		settings.Set("viewport", vp)
	}
	config.Set("settings", settings)
	st := tj.NewObj()
	st.Set("elements", elementsData)
	st.Set("blocks", blocksData)
	config.Set("styles", st)

	blocks := c.Blocks.WithStyleVariations(map[string][]string{b.Name: {instance}})
	vt := tj.New(config, "blocks", blocks)
	css := vt.Stylesheet([]string{"styles"}, []string{"custom"}, tj.StylesheetOptions{
		IncludeBlockStyleVariations: true,
		SkipRootLayoutStyles:        true,
		Scope:                       "." + className,
	})
	if css == "" {
		return
	}
	c.variationCSS = append(c.variationCSS, css)
	b.Attrs.Set("className", updated)
}

var variationInstanceRe = regexp.MustCompile(`\bis-style-(\S+?--\d+)\b`)

// variationClassName is wp_render_block_style_variation_class_name.
func (c *Context) variationClassName(b *Block, content string) string {
	cn, ok := b.Attrs.Value("className").(string)
	if content == "" || !ok || cn == "" {
		return content
	}
	m := variationInstanceRe.FindString(cn)
	if m == "" {
		return content
	}
	p := newTagProcessor(content)
	if p.nextTag(false) {
		p.addClass(m)
	}
	return p.String()
}
