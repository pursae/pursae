package themejson

import (
	"html"
	"regexp"
	"strings"
)

// RemoveInsecureProperties is WP_Theme_JSON::remove_insecure_properties: the parts of a theme.json
// (what a user without unfiltered_html saves in the Site Editor's Styles) that are safe — every style
// value passes safecss_filter_attr, presets keep only safe names, slugs and values, other settings keep
// only their boolean switches and the indirect properties. Custom CSS (styles.css) is kept only when
// canEditCSS (current_user_can( 'edit_css' )).
func RemoveInsecureProperties(themeJSON *Obj, origin string, blocks *Blocks, canEditCSS bool) *Obj {
	valid := validBlockStyleVariations(blocks)
	data := themeJSON.Clone()
	if data == nil {
		data = NewObj()
	}
	data = sanitize(data, blocks, valid)
	sanitized := NewObj()
	mq := viewportMediaQueries(GetPath(data, []string{"settings", "viewport"}, nil))

	for _, n := range styleNodes(data, blocks, true, false) {
		input := asObj(GetPath(data, n.path, nil))
		if input.Len() == 0 {
			continue
		}
		blockName := ""
		if containsString(n.path, "blocks") && len(n.path) >= 3 {
			blockName = n.path[2]
		}
		var output *Obj
		if input.Has("css") && input.Value("css") != nil && canEditCSS {
			output = input.Clone()
		} else {
			output = removeInsecureStyles(input)
		}
		current := n.path[len(n.path)-1]
		for _, pseudo := range validElementPseudoSelectors[current] {
			if p := asObj(input.Value(pseudo)); p != nil {
				output.Set(pseudo, removeInsecureStyles(p))
			}
		}
		for _, m := range mq {
			bp := asObj(input.Value(m.state))
			if bp == nil {
				continue
			}
			out := removeInsecureStyles(bp)
			if els := asObj(bp.Value("elements")); els != nil {
				out.Set("elements", removeInsecureElementStyles(els, mq))
			}
			if bl := asObj(bp.Value("blocks")); bl != nil {
				out.Set("blocks", removeInsecureInnerBlockStyles(bl, mq))
			}
			for _, pseudo := range validBlockPseudoSelectors[blockName] {
				if p := asObj(bp.Value(pseudo)); p != nil {
					out.Set(pseudo, removeInsecureStyles(p))
				}
			}
			if bp.Has("css") && bp.Value("css") != nil && canEditCSS {
				out.Set("css", bp.Value("css"))
			}
			output.Set(m.state, out)
		}
		if output.Len() > 0 {
			SetPath(sanitized, n.path, output)
		}
		for _, v := range n.variations {
			vin := asObj(GetPath(data, v.path, nil))
			if vin.Len() == 0 {
				continue
			}
			vout := removeInsecureStyles(vin)
			if bl := asObj(vin.Value("blocks")); bl != nil {
				vout.Set("blocks", removeInsecureInnerBlockStyles(bl, mq))
			}
			if els := asObj(vin.Value("elements")); els != nil {
				vout.Set("elements", removeInsecureElementStyles(els, mq))
			}
			for _, m := range mq {
				bp := asObj(vin.Value(m.state))
				if bp == nil {
					continue
				}
				out := removeInsecureStyles(bp)
				if els := asObj(bp.Value("elements")); els != nil {
					out.Set("elements", removeInsecureElementStyles(els, mq))
				}
				if bl := asObj(bp.Value("blocks")); bl != nil {
					out.Set("blocks", removeInsecureInnerBlockStyles(bl, mq))
				}
				for _, pseudo := range validBlockPseudoSelectors[blockName] {
					if p := asObj(bp.Value(pseudo)); p != nil {
						out.Set(pseudo, removeInsecureStyles(p))
					}
				}
				if bp.Has("css") && bp.Value("css") != nil && canEditCSS {
					out.Set("css", bp.Value("css"))
				}
				vout.Set(m.state, out)
			}
			if vout.Len() > 0 {
				SetPath(sanitized, v.path, vout)
			}
		}
	}
	for _, n := range settingNodes(data, blocks) {
		input := asObj(GetPath(data, n.path, nil))
		if input.Len() == 0 {
			continue
		}
		out := removeInsecureSettings(input, len(n.path) == 1)
		if out.Len() > 0 {
			SetPath(sanitized, n.path, out)
		}
	}
	hardenStyles(sanitized.Obj("styles"))
	hardenSettings(sanitized.Obj("settings"))
	if st := sanitized.Obj("styles"); st.Len() == 0 {
		data.Delete("styles")
	} else {
		data.Set("styles", st)
	}
	if se := sanitized.Obj("settings"); se.Len() == 0 {
		data.Delete("settings")
	} else {
		data.Set("settings", se)
	}
	return data
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func removeInsecureElementStyles(els *Obj, mq []struct{ state, query string }) *Obj {
	out := NewObj()
	for _, e := range elements {
		in := asObj(els.Value(e.name))
		if isEmpty(in) {
			continue
		}
		o := removeInsecureStyles(in)
		for _, pseudo := range validElementPseudoSelectors[e.name] {
			if p := asObj(in.Value(pseudo)); p != nil {
				o.Set(pseudo, removeInsecureStyles(p))
			}
		}
		for _, m := range mq {
			bp := asObj(in.Value(m.state))
			if bp == nil {
				continue
			}
			bo := removeInsecureStyles(bp)
			for _, pseudo := range validElementPseudoSelectors[e.name] {
				if p := asObj(bp.Value(pseudo)); p != nil {
					bo.Set(pseudo, removeInsecureStyles(p))
				}
			}
			o.Set(m.state, bo)
		}
		out.Set(e.name, o)
	}
	return out
}

func removeInsecureInnerBlockStyles(bl *Obj, mq []struct{ state, query string }) *Obj {
	out := NewObj()
	for _, name := range bl.Keys() {
		in := asObj(bl.Value(name))
		o := removeInsecureStyles(in)
		if els := asObj(in.Value("elements")); els != nil {
			o.Set("elements", removeInsecureElementStyles(els, mq))
		}
		for _, m := range mq {
			bp := asObj(in.Value(m.state))
			if bp == nil {
				continue
			}
			bo := removeInsecureStyles(bp)
			for _, pseudo := range validBlockPseudoSelectors[name] {
				if p := asObj(bp.Value(pseudo)); p != nil {
					bo.Set(pseudo, removeInsecureStyles(p))
				}
			}
			o.Set(m.state, bo)
		}
		out.Set(name, o)
	}
	return out
}

// removeInsecureStyles is remove_insecure_styles.
func removeInsecureStyles(input *Obj) *Obj {
	output := NewObj()
	empty := NewObj()
	for _, d := range computeStyleProperties(input, empty, empty, nil, nil, "", false) {
		if !isSafeCSSDeclaration(d.name, toString(d.value)) {
			continue
		}
		var path []string
		for _, p := range propertiesMetadata {
			if p.name == d.name {
				path = p.path
				break
			}
		}
		if path == nil {
			continue
		}
		v := GetPath(input, path, NewObj())
		if !isArray(v) {
			SetPath(output, path, v)
		}
	}
	removeIndirectProperties(input, output)
	return output
}

var indirectProperties = []struct {
	property string
	paths    [][]string
}{
	{"gap", [][]string{{"spacing", "blockGap"}}},
	{"column-gap", [][]string{{"spacing", "blockGap", "left"}}},
	{"row-gap", [][]string{{"spacing", "blockGap", "top"}}},
	{"max-width", [][]string{{"layout", "contentSize"}, {"layout", "wideSize"}}},
	{"background-image", [][]string{{"background", "backgroundImage", "url"}, {"background", "gradient"}}},
}

// removeIndirectProperties is remove_indirect_properties.
func removeIndirectProperties(input, output *Obj) {
	for _, ip := range indirectProperties {
		for _, path := range ip.paths {
			if v, ok := GetPath(input, path, nil).(string); ok && isSafeCSSDeclaration(ip.property, v) {
				SetPath(output, path, v)
			}
		}
	}
}

var htmlClassUnsafe = regexp.MustCompile(`%[a-fA-F0-9][a-fA-F0-9]|[^A-Za-z0-9_-]`)

// sanitizeHTMLClass is sanitize_html_class.
func sanitizeHTMLClass(s string) string { return htmlClassUnsafe.ReplaceAllString(s, "") }

// escAttrHTML is esc_attr( esc_html( $s ) ): special characters become entities (existing entities kept).
func escAttrHTML(s string) string {
	return html.EscapeString(html.UnescapeString(s))
}

// removeInsecureSettings is remove_insecure_settings.
func removeInsecureSettings(input *Obj, isRoot bool) *Obj {
	output := NewObj()
	empty := NewObj()
	for _, meta := range presetsMetadata {
		for _, origin := range validOrigins {
			path := append(append([]string(nil), meta.path...), origin)
			list, ok := GetPath(input, path, nil).([]any)
			if !ok {
				continue
			}
			var kept []any
			for _, item := range list {
				p := asObj(item)
				if p == nil {
					continue
				}
				name, slug := toString(p.Value("name")), toString(p.Value("slug"))
				if escAttrHTML(name) != name || strings.ContainsAny(name, `<>"'`) || sanitizeHTMLClass(slug) != slug {
					continue
				}
				var value any
				if meta.valueKey != "" && p.Has(meta.valueKey) && p.Value(meta.valueKey) != nil {
					value = p.Value(meta.valueKey)
				} else if meta.valueFunc != nil {
					value, _ = meta.valueFunc(p, empty, empty)
				}
				ok := true
				for _, prop := range meta.properties {
					if !isSafeCSSDeclaration(prop, toString(value)) {
						ok = false
						break
					}
				}
				if ok {
					kept = append(kept, item)
				}
			}
			if len(kept) > 0 {
				SetPath(output, path, kept)
			}
		}
	}
	removeIndirectProperties(input, output)
	preserveValidTypedSettings(input, output, validSettings(), nil)
	if isRoot && input.Has("viewport") {
		vp := NewObj()
		for _, b := range sanitizeViewportSettings(input.Value("viewport")) {
			vp.Set(b.name, b.value)
		}
		output.Set("viewport", vp)
	}
	return output
}

// preserveValidTypedSettings is preserve_valid_typed_settings: boolean markers of the schema.
func preserveValidTypedSettings(input, output *Obj, schema *Obj, path []string) {
	for _, k := range schema.Keys() {
		p := append(append([]string(nil), path...), k)
		switch sv := schema.Value(k).(type) {
		case bool:
			if v, ok := GetPath(input, p, nil).(bool); ok {
				SetPath(output, p, v)
			}
		case *Obj:
			preserveValidTypedSettings(input, output, sv, p)
		}
	}
}

// styleBreakout matches what may end a declaration or rule, or the <style> element, in a style value.
var styleBreakout = regexp.MustCompile(`[{}<>]`)

// hardenStyles drops style values that could break out of their declaration (Pursae, beyond WordPress:
// safecss_filter_attr checks only the first declaration of "red;}body{…", and "</style>" is left to the
// output escaping). Legitimate CSS values contain none of { } < >. The custom CSS ("css") is left alone:
// only edit_css users keep it.
func hardenStyles(o *Obj) {
	for _, k := range append([]string(nil), o.Keys()...) {
		switch v := o.Value(k).(type) {
		case string:
			if k != "css" && styleBreakout.MatchString(v) {
				o.Delete(k)
			}
		case *Obj:
			before := v.Len()
			hardenStyles(v)
			if before > 0 && v.Len() == 0 { // emptied here (an empty node from WordPress' pass stays)
				o.Delete(k)
			}
		}
	}
}

// HardenUserStyles drops the style values of a user origin that could break out of their declaration
// (see hardenStyles); for users trusted with unfiltered HTML, whose styles WordPress saves unfiltered.
func HardenUserStyles(themeJSON *Obj) *Obj {
	out := themeJSON.Clone()
	if out == nil {
		return NewObj()
	}
	hardenStyles(out.Obj("styles"))
	hardenSettings(out.Obj("settings"))
	return out
}

// hardenSettings applies hardenStyles to the settings (Pursae, beyond WordPress): preset values
// (color.palette, gradients, typography.fontSizes/fontFamilies, spacing.spacingSizes, shadow.presets …)
// and settings.custom become CSS custom properties, so "red}body{…" there injects a rule as well.
// A preset with such a value is dropped whole; a list left empty is removed. ";" is not matched here:
// isSafeCSSDeclaration already refuses a top-level ";" in preset values, and quoted font-face sources
// or data URIs may legitimately hold one.
func hardenSettings(o *Obj) {
	for _, k := range append([]string(nil), o.Keys()...) {
		switch v := o.Value(k).(type) {
		case string:
			if styleBreakout.MatchString(v) {
				o.Delete(k)
			}
		case *Obj:
			before := v.Len()
			hardenSettings(v)
			if before > 0 && v.Len() == 0 {
				o.Delete(k)
			}
		case []any:
			kept := v[:0:0]
			for _, item := range v {
				if !hasStyleBreakout(item) {
					kept = append(kept, item)
				}
			}
			switch {
			case len(kept) == len(v):
			case len(kept) == 0:
				o.Delete(k)
			default:
				o.Set(k, kept)
			}
		}
	}
}

// hasStyleBreakout reports whether any string in v (recursively) matches styleBreakout.
func hasStyleBreakout(v any) bool {
	switch t := v.(type) {
	case string:
		return styleBreakout.MatchString(t)
	case *Obj:
		for _, k := range t.Keys() {
			if hasStyleBreakout(t.Value(k)) {
				return true
			}
		}
	case []any:
		for _, x := range t {
			if hasStyleBreakout(x) {
				return true
			}
		}
	}
	return false
}
