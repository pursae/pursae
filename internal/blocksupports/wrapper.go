package blocksupports

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"

	"wpgo/internal/styleengine"
	tj "wpgo/internal/themejson"
)

// get_block_wrapper_attributes() and the block supports' "apply" callbacks (align, custom class name,
// generated class name, colors, typography, border, spacing, dimensions, shadow, aria-label, anchor),
// in WordPress' registration order.

// Attr is one extra wrapper attribute (name, value) in the order the block passes them.
type Attr struct{ Name, Value string }

// PrepareAttributes is WP_Block_Type::prepare_attributes_for_render: attributes that fail their schema
// are dropped, missing ones with a default get it.
func PrepareAttributes(meta *tj.BlockMeta, attrs *tj.Obj) *tj.Obj {
	out := attrs.Clone()
	if out == nil {
		out = tj.NewObj()
	}
	if meta == nil || meta.Attributes == nil {
		return out
	}
	for _, k := range append([]string(nil), out.Keys()...) {
		schema := meta.Attributes.Obj(k)
		if schema == nil {
			continue
		}
		if !validFromSchema(out.Value(k), schema) {
			out.Delete(k)
		}
	}
	for _, k := range meta.Attributes.Keys() {
		if out.Has(k) {
			continue
		}
		if schema := meta.Attributes.Obj(k); schema != nil && schema.Value("default") != nil {
			out.Set(k, tj.CloneValue(schema.Value("default")))
		}
	}
	return out
}

// validFromSchema is the part of rest_validate_value_from_schema block attributes need: type
// (string, number, integer, boolean, object, array, null, or a list of them) and enum.
func validFromSchema(v any, schema *tj.Obj) bool {
	if t := schema.Value("type"); t != nil {
		types := []string{}
		switch tt := t.(type) {
		case string:
			types = append(types, tt)
		case []any:
			for _, x := range tt {
				types = append(types, tj.ToString(x))
			}
		}
		ok := len(types) == 0
		for _, ty := range types {
			if matchesType(v, ty) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if enum, ok := schema.Value("enum").([]any); ok {
		for _, e := range enum {
			if equalScalar(e, v) {
				return true
			}
		}
		return false
	}
	return true
}

func matchesType(v any, t string) bool {
	switch t {
	case "string":
		_, ok := v.(string)
		return ok
	case "number":
		_, ok := v.(json.Number)
		return ok
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		_, err := n.Int64()
		return err == nil
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "object":
		_, ok := v.(*tj.Obj)
		if !ok {
			if l, isList := v.([]any); isList && len(l) == 0 {
				return true // an empty PHP array is both
			}
		}
		return ok
	case "array":
		_, ok := v.([]any)
		if !ok {
			if o, isObj := v.(*tj.Obj); isObj && o.Len() == 0 {
				return true
			}
		}
		return ok
	case "null":
		return v == nil
	}
	return true
}

func equalScalar(a, b any) bool {
	if isScalar(a) && isScalar(b) {
		return tj.ToString(a) == tj.ToString(b) && (a == nil) == (b == nil)
	}
	return false
}

// newAttributes is WP_Block_Supports::apply_block_supports for one block.
func (c *Context) newAttributes(b *Block) (class, style, id, ariaLabel string) {
	m := c.meta(b.Name)
	if m == nil {
		return
	}
	attrs := PrepareAttributes(m, b.Attrs)
	out := map[string]string{}
	var order []string
	add := func(name, value string) {
		if value == "" {
			if _, ok := out[name]; !ok {
				order = append(order, name)
				out[name] = ""
			}
			return
		}
		if prev, ok := out[name]; !ok || prev == "" {
			if !ok {
				order = append(order, name)
			}
			out[name] = value
		} else {
			out[name] = prev + " " + value
		}
	}
	apply := func(cl, st string) {
		if cl != "" {
			add("class", cl)
		}
		if st != "" {
			add("style", st)
		}
	}
	// align
	if hasSupport(m, "align") && attrs.Has("align") {
		add("class", "align"+tj.ToString(attrs.Value("align")))
	}
	// custom-classname (default true)
	if supportDefault(m, "customClassName", true) && attrs.Has("className") {
		if s, ok := attrs.Value("className").(string); ok {
			add("class", s)
		} else if isScalar(attrs.Value("className")) {
			add("class", tj.ToString(attrs.Value("className")))
		}
	}
	// generated-classname (default true)
	if supportDefault(m, "className", true) {
		add("class", DefaultClassName(b.Name))
	}
	apply(c.colorsSupport(m, attrs))
	apply(c.typographySupport(m, attrs))
	apply(c.borderSupport(m, attrs))
	apply(c.spacingSupport(m, attrs))
	apply(c.dimensionsSupport(m, attrs))
	apply(c.shadowSupport(m, attrs))
	// aria-label
	if attrs.Len() > 0 && hasSupport(m, "ariaLabel") && !skipSerialization(m, "ariaLabel", "") && attrs.Has("ariaLabel") {
		if v := attrs.Value("ariaLabel"); isScalar(v) {
			if _, isBool := v.(bool); !isBool {
				add("aria-label", tj.ToString(v))
			}
		}
	}
	// anchor
	if attrs.Len() > 0 && hasSupport(m, "anchor") {
		if s, ok := attrs.Value("anchor").(string); ok && s != "" {
			add("id", s)
		}
	}
	return out["class"], out["style"], out["id"], out["aria-label"]
}

// DefaultClassName is wp_get_block_default_classname: "wp-block-" + the name with "/" → "-" and the
// "core-" prefix dropped.
func DefaultClassName(name string) string {
	return "wp-block-" + strings.TrimPrefix(strings.ReplaceAll(name, "/", "-"), "core-")
}

// supportDefault is block_has_support( $block_type, $feature, $default ).
func supportDefault(m *tj.BlockMeta, feature string, def bool) bool {
	v := tj.GetPath(m.Supports, strings.Split(feature, "."), def)
	_, isObj := v.(*tj.Obj)
	_, isList := v.([]any)
	return v == true || isObj || isList
}

var spaceSplit = regexp.MustCompile(`\s+`)

// WrapperAttributes is get_block_wrapper_attributes( $extra ) for a block rendering: the supports'
// classes and styles merged with the block's own, as name="value" pairs.
func (c *Context) WrapperAttributes(b *Block, extra []Attr) string {
	class, style, id, aria := c.newAttributes(b)
	newAttrs := map[string]string{"class": class, "style": style, "id": id, "aria-label": aria}
	extraMap := map[string]string{}
	for _, a := range extra {
		extraMap[a.Name] = a.Value
	}
	type kv struct{ k, v string }
	var out []kv
	for _, name := range []string{"style", "class", "id", "aria-label"} {
		nv, ev := newAttrs[name], extraMap[name]
		if nv == "" && ev == "" {
			continue
		}
		var v string
		switch name {
		case "style":
			var parts []string
			for _, p := range []string{strings.TrimRight(strings.TrimSpace(nv), ";"), strings.TrimRight(strings.TrimSpace(ev), ";")} {
				if p != "" {
					parts = append(parts, p)
				}
			}
			v = tj.SafecssFilterAttr(strings.Join(parts, ";"))
		case "class":
			seen := map[string]bool{}
			var classes []string
			for _, cl := range append(spaceSplit.Split(strings.TrimSpace(ev), -1), spaceSplit.Split(strings.TrimSpace(nv), -1)...) {
				if cl != "" && !seen[cl] {
					seen[cl] = true
					classes = append(classes, cl)
				}
			}
			v = strings.Join(classes, " ")
		default:
			v = nv
			if ev != "" {
				v = ev
			}
		}
		out = append(out, kv{name, v})
	}
	for _, a := range extra {
		switch a.Name {
		case "style", "class", "id", "aria-label":
			continue
		}
		out = append(out, kv{a.Name, a.Value})
	}
	var parts []string
	for _, p := range out {
		parts = append(parts, p.k+`="`+escAttr(p.v)+`"`)
	}
	return strings.Join(parts, " ")
}

// escAttr is esc_attr: & < > " ' as entities (existing entities kept).
func escAttr(s string) string {
	s = html.EscapeString(html.UnescapeString(s))
	return strings.ReplaceAll(s, "&#34;", "&quot;")
}

func styleOf(styles any, convertVars bool) (classnames, css string) {
	p := styleengine.ParseBlockStyles(styles, convertVars)
	if len(p.Classnames) > 0 {
		seen := map[string]bool{}
		var uniq []string
		for _, cl := range p.Classnames {
			if !seen[cl] {
				seen[cl] = true
				uniq = append(uniq, cl)
			}
		}
		classnames = strings.Join(uniq, " ")
	}
	if p.Decls.Len() > 0 {
		css = p.Decls.String()
	}
	return
}

func styleAttr(attrs *tj.Obj, path ...string) any {
	return tj.GetPath(attrs, append([]string{"style"}, path...), nil)
}

// colorsSupport is wp_apply_colors_support.
func (c *Context) colorsSupport(m *tj.BlockMeta, attrs *tj.Obj) (string, string) {
	cs := m.Supports.Value("color")
	_, csIsObj := cs.(*tj.Obj)
	if csIsObj && skipSerialization(m, "color", "") {
		return "", ""
	}
	cso := tj.AsObj(cs)
	feature := func(name string) bool {
		if cs == true {
			return true
		}
		if cso == nil {
			return false
		}
		if v, ok := cso.Get(name); ok && v != nil {
			return truthy(v)
		}
		return true
	}
	styles := tj.NewObj()
	if feature("text") && !skipSerialization(m, "color", "text") {
		if attrs.Has("textColor") {
			styles.Set("text", "var:preset|color|"+tj.ToString(attrs.Value("textColor")))
		} else {
			styles.Set("text", styleAttr(attrs, "color", "text"))
		}
	}
	if feature("background") && !skipSerialization(m, "color", "background") {
		if attrs.Has("backgroundColor") {
			styles.Set("background", "var:preset|color|"+tj.ToString(attrs.Value("backgroundColor")))
		} else {
			styles.Set("background", styleAttr(attrs, "color", "background"))
		}
	}
	gradients := truthy(cso.Value("gradients"))
	bgGradientSupport := hasSupport(m, "background.gradient")
	bgGradientValue := truthy(styleAttr(attrs, "background", "gradient"))
	if gradients && !skipSerialization(m, "color", "gradients") && !(bgGradientSupport && bgGradientValue) {
		if attrs.Has("gradient") {
			styles.Set("gradient", "var:preset|gradient|"+tj.ToString(attrs.Value("gradient")))
		} else {
			styles.Set("gradient", styleAttr(attrs, "color", "gradient"))
		}
	}
	return styleOf(wrap("color", styles), true)
}

// typographySupport is wp_apply_typography_support.
func (c *Context) typographySupport(m *tj.BlockMeta, attrs *tj.Obj) (string, string) {
	ts := tj.AsObj(m.Supports.Value("typography"))
	if ts == nil || skipSerialization(m, "typography", "") {
		return "", ""
	}
	has := func(k string) bool { return truthy(ts.Value(k)) }
	skip := func(k string) bool { return skipSerialization(m, "typography", k) }
	styles := tj.NewObj()
	settings := c.settings()
	if has("fontSize") && !skip("fontSize") {
		if attrs.Has("fontSize") {
			styles.Set("fontSize", "var:preset|font-size|"+tj.ToString(attrs.Value("fontSize")))
		} else {
			styles.Set("fontSize", tj.TypographyFontSizeValue(styleAttr(attrs, "typography", "fontSize"), settings))
		}
	}
	if has("__experimentalFontFamily") && !skip("fontFamily") {
		if attrs.Has("fontFamily") {
			styles.Set("fontFamily", "var:preset|font-family|"+tj.ToString(attrs.Value("fontFamily")))
		} else if v := styleAttr(attrs, "typography", "fontFamily"); v != nil {
			styles.Set("fontFamily", presetInlineValue(v, "font-family"))
		} else {
			styles.Set("fontFamily", nil)
		}
	}
	setIf := func(support, skipKey, key, prop string) {
		if has(support) && !skip(skipKey) {
			if v := styleAttr(attrs, "typography", key); v != nil {
				if prop != "" {
					styles.Set(key, presetInlineValue(v, prop))
				} else {
					styles.Set(key, v)
				}
			}
		}
	}
	setIf("__experimentalFontStyle", "fontStyle", "fontStyle", "font-style")
	setIf("__experimentalFontWeight", "fontWeight", "fontWeight", "font-weight")
	if has("lineHeight") && !skip("lineHeight") {
		styles.Set("lineHeight", styleAttr(attrs, "typography", "lineHeight"))
	}
	if has("textAlign") && !skip("textAlign") {
		styles.Set("textAlign", styleAttr(attrs, "typography", "textAlign"))
	}
	setIf("textColumns", "textColumns", "textColumns", "")
	setIf("__experimentalTextDecoration", "textDecoration", "textDecoration", "text-decoration")
	setIf("__experimentalTextTransform", "textTransform", "textTransform", "text-transform")
	setIf("__experimentalLetterSpacing", "letterSpacing", "letterSpacing", "letter-spacing")
	setIf("__experimentalWritingMode", "writingMode", "writingMode", "")
	setIf("textIndent", "textIndent", "textIndent", "")
	cls, css := styleOf(wrap("typography", styles), true)
	var classes []string
	if cls != "" {
		classes = append(classes, cls)
	}
	if has("textAlign") && !skip("textAlign") {
		if v := styleAttr(attrs, "typography", "textAlign"); v != nil {
			classes = append(classes, "has-text-align-"+tj.ToString(v))
		}
	}
	return strings.Join(classes, " "), css
}

// presetInlineValue is wp_typography_get_preset_inline_style_value.
func presetInlineValue(v any, prop string) any {
	s, ok := v.(string)
	if !ok || tj.IsEmpty(v) || !strings.Contains(s, "var:preset|"+prop+"|") {
		return v
	}
	return "var(--wp--preset--" + prop + "--" + tj.KebabCase(s[strings.LastIndex(s, "|")+1:]) + ");"
}

func borderFeature(m *tj.BlockMeta, feature string) bool {
	if m.Supports.Value("__experimentalBorder") == true {
		return true
	}
	return hasSupport(m, "__experimentalBorder."+feature)
}

// borderSupport is wp_apply_border_support.
func (c *Context) borderSupport(m *tj.BlockMeta, attrs *tj.Obj) (string, string) {
	if skipSerialization(m, "border", "") {
		return "", ""
	}
	styles := tj.NewObj()
	hasColor, hasWidth := borderFeature(m, "color"), borderFeature(m, "width")
	px := func(v any) any {
		if isNumericValue(v) {
			return tj.ToString(v) + "px"
		}
		return v
	}
	if borderFeature(m, "radius") && styleAttr(attrs, "border", "radius") != nil && !skipSerialization(m, "__experimentalBorder", "radius") {
		styles.Set("radius", px(styleAttr(attrs, "border", "radius")))
	}
	if borderFeature(m, "style") && styleAttr(attrs, "border", "style") != nil && !skipSerialization(m, "__experimentalBorder", "style") {
		styles.Set("style", styleAttr(attrs, "border", "style"))
	}
	if hasWidth && styleAttr(attrs, "border", "width") != nil && !skipSerialization(m, "__experimentalBorder", "width") {
		styles.Set("width", px(styleAttr(attrs, "border", "width")))
	}
	if hasColor && !skipSerialization(m, "__experimentalBorder", "color") {
		if attrs.Has("borderColor") {
			styles.Set("color", "var:preset|color|"+tj.ToString(attrs.Value("borderColor")))
		} else {
			styles.Set("color", styleAttr(attrs, "border", "color"))
		}
	}
	if hasColor || hasWidth {
		for _, side := range []string{"top", "right", "bottom", "left"} {
			border := tj.AsObj(styleAttr(attrs, "border", side))
			sv := tj.NewObj()
			for _, k := range []string{"width", "color", "style"} {
				v := border.Value(k)
				if v != nil && !skipSerialization(m, "__experimentalBorder", k) {
					sv.Set(k, v)
				} else {
					sv.Set(k, nil)
				}
			}
			styles.Set(side, sv)
		}
	}
	return styleOf(wrap("border", styles), false)
}

func isNumericValue(v any) bool {
	switch t := v.(type) {
	case json.Number:
		return true
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return false
		}
		_, err := json.Number(s).Float64()
		return err == nil
	}
	return false
}

// spacingSupport is wp_apply_spacing_support.
func (c *Context) spacingSupport(m *tj.BlockMeta, attrs *tj.Obj) (string, string) {
	if skipSerialization(m, "spacing", "") {
		return "", ""
	}
	if tj.IsEmpty(attrs.Value("style")) {
		return "", ""
	}
	styles := tj.NewObj()
	styles.Set("padding", nil)
	styles.Set("margin", nil)
	if hasSupport(m, "spacing.padding") && !skipSerialization(m, "spacing", "padding") {
		styles.Set("padding", styleAttr(attrs, "spacing", "padding"))
	}
	if hasSupport(m, "spacing.margin") && !skipSerialization(m, "spacing", "margin") {
		styles.Set("margin", styleAttr(attrs, "spacing", "margin"))
	}
	_, css := styleOf(wrap("spacing", styles), false)
	return "", css
}

// dimensionsSupport is wp_apply_dimensions_support.
func (c *Context) dimensionsSupport(m *tj.BlockMeta, attrs *tj.Obj) (string, string) {
	if skipSerialization(m, "dimensions", "") || tj.IsEmpty(attrs.Value("style")) {
		return "", ""
	}
	styles := tj.NewObj()
	for _, f := range []string{"minHeight", "minWidth", "height", "width"} {
		styles.Set(f, nil)
		if hasSupport(m, "dimensions."+f) && !skipSerialization(m, "dimensions", f) {
			styles.Set(f, styleAttr(attrs, "dimensions", f))
		}
	}
	_, css := styleOf(wrap("dimensions", styles), false)
	return "", css
}

// shadowSupport is wp_apply_shadow_support.
func (c *Context) shadowSupport(m *tj.BlockMeta, attrs *tj.Obj) (string, string) {
	if !hasSupport(m, "shadow") || skipSerialization(m, "shadow", "") {
		return "", ""
	}
	styles := tj.NewObj()
	styles.Set("shadow", styleAttr(attrs, "shadow"))
	_, css := styleOf(styles, false)
	return "", css
}

// typographyRender is wp_render_typography_support (fit text is not supported): a saved custom font
// size becomes its fluid value.
func (c *Context) typographyRender(b *Block, content string) string {
	v := tj.GetPath(b.Attrs, []string{"style", "typography", "fontSize"}, nil)
	if v == nil {
		return content
	}
	custom := tj.ToString(v)
	fluid := tj.ToString(tj.TypographyFontSizeValue(v, c.settings()))
	if fluid == "" || fluid == custom {
		return content
	}
	re := regexp.MustCompile(`font-size\s*:\s*` + regexp.QuoteMeta(custom) + `\s*;?`)
	done := false
	return re.ReplaceAllStringFunc(content, func(m string) string {
		if done {
			return m
		}
		done = true
		return "font-size:" + escAttr(fluid) + ";"
	})
}
