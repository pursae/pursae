package themejson

import (
	"strings"
)

// decl is one CSS declaration ('name' / 'value' in WordPress).
type decl struct {
	name  string
	value any
}

// toRuleset is to_ruleset: "selector{name: value;…}", skipping values that are not strings or numbers.
func toRuleset(selector string, decls []decl) string {
	if len(decls) == 0 {
		return ""
	}
	var b strings.Builder
	for _, d := range decls {
		var v string
		switch t := d.value.(type) {
		case string:
			v = t
		default:
			if !isNumber(t) {
				continue
			}
			v = toString(t)
		}
		b.WriteString(d.name + ": " + v + ";")
	}
	return selector + "{" + b.String() + "}"
}

// getPropertyValue is get_property_value: the value at path, with { "ref": "styles.x.y" } resolved
// against the whole tree.
func getPropertyValue(styles any, path []string, themeJSON *Obj) any {
	value := GetPath(styles, path, "")
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok && s == "" {
		return ""
	}
	if o, ok := value.(*Obj); ok {
		if ref, ok := o.Value("ref").(string); ok {
			refValue := GetPath(themeJSON, strings.Split(ref, "."), nil)
			var refURL any
			if ro, ok := refValue.(*Obj); ok {
				refURL = ro.Value("url")
			}
			_, refIsString := refValue.(string)
			_, urlIsString := refURL.(string)
			if !isEmpty(refValue) && (refIsString || urlIsString) {
				value = refValue
			}
		}
	}
	return value
}

// computeStyleProperties is compute_style_properties.
// settings is the node's settings, global the merged tree's (wp_get_global_settings()).
func computeStyleProperties(styles any, settings, global *Obj, properties []propertyMeta, themeJSON *Obj, selector string, useRootPadding bool) []decl {
	if isEmpty(styles) {
		return nil
	}
	if properties == nil {
		properties = propertiesMetadata
	}
	var decls []decl
	var rootDuplicates []string
	const rootPrefix = "--wp--style--root--"
	for _, p := range properties {
		isRoot := strings.HasPrefix(p.name, rootPrefix)
		if isRoot && (selector != rootBlockSelector || !useRootPadding) {
			continue
		}
		value := getPropertyValue(styles, p.path, themeJSON)
		if _, ok := value.(string); ok && p.name == "--wp--style--root--padding" {
			continue
		}
		if isRoot && useRootPadding {
			rootDuplicates = append(rootDuplicates, p.name[len(rootPrefix):])
		}
		if p.name == "background-image" {
			input := NewObj()
			if !isEmpty(value) {
				input.Set("backgroundImage", value)
			}
			if g := GetPath(styles, []string{"background", "gradient"}, nil); !isEmpty(g) {
				input.Set("gradient", g)
			}
			if input.Len() > 0 {
				value = backgroundImageValue(input)
			}
		}
		if isEmpty(value) && selector != rootBlockSelector && !isEmpty(GetPath(styles, []string{"background", "backgroundImage", "id"}, nil)) {
			if p.name == "background-size" {
				value = "cover"
			}
			if p.name == "background-position" {
				if GetPath(styles, []string{"background", "backgroundSize"}, nil) == "contain" {
					value = "50% 50%"
				} else {
					value = nil
				}
			}
		}
		if (isEmpty(value) && !isNumeric(value)) || isArray(value) {
			continue
		}
		if p.name == "font-size" {
			value = typographyFontSizeValue(value, settings, global)
		}
		if p.name == "aspect-ratio" {
			decls = append(decls, decl{"min-height", "unset"})
		}
		decls = append(decls, decl{p.name, value})
	}
	for _, dup := range rootDuplicates {
		for i, d := range decls {
			if d.name == dup {
				decls = append(decls[:i:i], decls[i+1:]...)
				break
			}
		}
	}
	return decls
}

// isNumeric is PHP's is_numeric (numbers and numeric strings).
func isNumeric(v any) bool {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return false
		}
		dot, digits := false, false
		for i, c := range s {
			switch {
			case c >= '0' && c <= '9':
				digits = true
			case c == '.' && !dot:
				dot = true
			case (c == '-' || c == '+') && i == 0:
			default:
				return false
			}
		}
		return digits
	}
	return isNumber(v)
}

// computeThemeVars is compute_theme_vars: settings.custom flattened into --wp--custom--* properties.
func computeThemeVars(settings *Obj) []decl {
	var out []decl
	custom, _ := settings.Value("custom").(*Obj)
	for _, kv := range flattenTree(custom, "", "--") {
		out = append(out, decl{"--wp--custom--" + kv.name, kv.value})
	}
	return out
}

// flattenTree is flatten_tree.
func flattenTree(tree *Obj, prefix, token string) []decl {
	var out []decl
	seen := map[string]int{}
	add := func(k string, v any) {
		if i, ok := seen[k]; ok {
			out[i].value = v
			return
		}
		seen[k] = len(out)
		out = append(out, decl{k, v})
	}
	for _, prop := range tree.Keys() {
		value := tree.Value(prop)
		newKey := prefix + strings.ReplaceAll(strings.ToLower(kebabCase(prop)), "/", "-")
		if o, ok := value.(*Obj); ok {
			for _, kv := range flattenTree(o, newKey+token, token) {
				add(kv.name, kv.value)
			}
			continue
		}
		if l, ok := value.([]any); ok {
			for i, x := range l {
				add(newKey+token+toString(i), x)
			}
			continue
		}
		add(newKey, value)
	}
	return out
}

// presetsByOrigin returns the preset lists of a setting node's preset path, keyed by origin.
func presetsByOrigin(settings *Obj, meta presetMeta) *Obj {
	o, _ := GetPath(settings, meta.path, nil).(*Obj)
	return o
}

// settingsValuesBySlug is get_settings_values_by_slug.
func settingsValuesBySlug(settings *Obj, meta presetMeta, origins []string, global *Obj) []decl {
	perOrigin := presetsByOrigin(settings, meta)
	var out []decl
	idx := map[string]int{}
	for _, origin := range origins {
		list, ok := perOrigin.Value(origin).([]any)
		if !ok {
			continue
		}
		for _, item := range list {
			preset, ok := item.(*Obj)
			if !ok {
				continue
			}
			slug := kebabCase(toString(preset.Value("slug")))
			var value any
			if meta.valueKey != "" && preset.Has(meta.valueKey) && preset.Value(meta.valueKey) != nil {
				value = preset.Value(meta.valueKey)
			} else if meta.valueFunc != nil {
				v, ok := meta.valueFunc(preset, settings, global)
				if !ok {
					continue
				}
				value = v
			} else {
				continue
			}
			if i, ok := idx[slug]; ok {
				out[i].value = value
				continue
			}
			idx[slug] = len(out)
			out = append(out, decl{slug, value})
		}
	}
	return out
}

// settingsSlugs is get_settings_slugs.
func settingsSlugs(settings *Obj, meta presetMeta, origins []string) []string {
	perOrigin := presetsByOrigin(settings, meta)
	var out []string
	seen := map[string]bool{}
	for _, origin := range origins {
		list, ok := perOrigin.Value(origin).([]any)
		if !ok {
			continue
		}
		for _, item := range list {
			preset, ok := item.(*Obj)
			if !ok {
				continue
			}
			slug := kebabCase(toString(preset.Value("slug")))
			if !seen[slug] {
				seen[slug] = true
				out = append(out, slug)
			}
		}
	}
	return out
}

func replaceSlug(input, slug string) string { return strings.ReplaceAll(input, "$slug", slug) }

// computePresetClasses is compute_preset_classes.
func computePresetClasses(settings *Obj, selector string, origins []string) string {
	if selector == rootBlockSelector || selector == rootCSSPropertiesSelector {
		selector = ""
	}
	var b strings.Builder
	for _, meta := range presetsMetadata {
		if len(meta.classes) == 0 {
			continue
		}
		slugs := settingsSlugs(settings, meta, origins)
		for _, cl := range meta.classes {
			for _, slug := range slugs {
				cssVar := replaceSlug(meta.cssVars, slug)
				className := replaceSlug(cl.class, slug)
				sel := className
				if selector != "" {
					sel = ":where(" + selector + ")" + className
				}
				b.WriteString(toRuleset(sel, []decl{{cl.property, "var(" + cssVar + ") !important"}}))
			}
		}
	}
	return b.String()
}

// featureSelector is get_feature_selector.
func featureSelector(featureSelectors *Obj, key, def string) string {
	v, ok := featureSelectors.Get(key)
	if !ok {
		return def
	}
	if s, ok := v.(string); ok {
		return s
	}
	if o, ok := v.(*Obj); ok {
		if s, ok := o.Value("root").(string); ok {
			return s
		}
	}
	return def
}

// backgroundImageValue is wp_style_engine_get_styles( array( 'background' => $input ) )'s
// background-image declaration: the image (url( '…' ) or a CSS value), with a gradient put in front of it
// ("gradient, image") as the style engine combines them.
func backgroundImageValue(input *Obj) any {
	var out string
	switch img := input.Value("backgroundImage").(type) {
	case *Obj:
		if u := img.Value("url"); !isEmpty(u) {
			out = "url('" + toString(u) + "')"
		}
	case string:
		out = img
	}
	if g, ok := input.Value("gradient").(string); ok && g != "" {
		g = presetVarValue(g, "gradient")
		if out != "" {
			out = g + ", " + out
		} else {
			out = g
		}
	}
	if out == "" {
		return nil
	}
	return out
}

// presetVarValue turns "var:preset|<kind>|<slug>" into "var(--wp--preset--<kind>--<slug>)" (the style
// engine's get_css_var_value for one preset kind); other values are returned unchanged.
func presetVarValue(v, kind string) string {
	prefix := "var:preset|" + kind + "|"
	if strings.HasPrefix(v, prefix) {
		return "var(--wp--preset--" + kind + "--" + kebabCase(v[len(prefix):]) + ")"
	}
	return v
}
