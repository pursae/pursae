package themejson

import (
	"slices"
	"strconv"
	"strings"
)

// The theme.json schema (VALID_SETTINGS, VALID_STYLES, FONT_FAMILY_SCHEMA) and WP_Theme_JSON::sanitize.
// Schema values: nil (any value), bool (the value must be a boolean), *Obj (a nested object) or a list
// whose first item is the schema of every item.

func schemaObj(keys ...any) *Obj {
	o := NewObj()
	for i := 0; i+1 < len(keys); i += 2 {
		o.Set(keys[i].(string), keys[i+1])
	}
	return o
}

func nullKeys(names string) *Obj {
	o := NewObj()
	for _, n := range strings.Fields(names) {
		o.Set(n, nil)
	}
	return o
}

func validSettings() *Obj {
	return schemaObj(
		"appearanceTools", nil,
		"useRootPaddingAwareAlignments", nil,
		"background", nullKeys("backgroundImage backgroundSize gradient"),
		"border", nullKeys("color radius radiusSizes style width"),
		"color", nullKeys("background custom customDuotone customGradient defaultDuotone defaultGradients defaultPalette duotone gradients link heading button caption palette text"),
		"custom", nil,
		"dimensions", nullKeys("aspectRatio aspectRatios defaultAspectRatios dimensionSizes height minHeight minWidth width"),
		"layout", nullKeys("contentSize wideSize allowEditing allowCustomContentAndWideSize"),
		"lightbox", schemaObj("enabled", true, "allowEditing", true),
		"position", nullKeys("fixed sticky"),
		"blockVisibility", schemaObj("allowEditing", true),
		"spacing", nullKeys("customSpacingSize defaultSpacingSizes spacingSizes spacingScale blockGap margin padding units"),
		"shadow", nullKeys("presets defaultPresets"),
		"typography", nullKeys("fluid customFontSize defaultFontSizes dropCap fontFamilies fontSizes fontStyle fontWeight letterSpacing lineHeight textAlign textColumns textDecoration textIndent textTransform writingMode"),
		"viewport", nullKeys("mobile tablet"),
	)
}

func validStyles() *Obj {
	return schemaObj(
		"background", nullKeys("backgroundImage backgroundPosition backgroundRepeat backgroundSize backgroundAttachment gradient"),
		"border", nullKeys("color radius style width top right bottom left"),
		"color", nullKeys("background gradient text"),
		"dimensions", nullKeys("aspectRatio height minHeight minWidth width"),
		"filter", nullKeys("duotone"),
		"outline", nullKeys("color offset style width"),
		"shadow", nil,
		"spacing", nullKeys("margin padding blockGap"),
		"typography", nullKeys("fontFamily fontSize fontStyle fontWeight letterSpacing lineHeight textAlign textColumns textDecoration textIndent textShadow textTransform writingMode"),
		"css", nil,
	)
}

func fontFamilySchema() []any {
	return []any{schemaObj(
		"fontFamily", nil, "name", nil, "slug", nil,
		"fontFace", []any{nullKeys("ascentOverride descentOverride fontDisplay fontFamily fontFeatureSettings fontStyle fontStretch fontVariationSettings fontWeight lineGapOverride sizeAdjust src unicodeRange")},
	)}
}

// shallowCopy copies an object's top level (nested schemas are shared, never modified).
func shallowCopy(o *Obj) *Obj {
	if o == nil {
		return NewObj()
	}
	c := &Obj{keys: append([]string(nil), o.keys...), m: make(map[string]any, len(o.m))}
	for k, v := range o.m {
		c.m[k] = v
	}
	return c
}

// sanitize is WP_Theme_JSON::sanitize. WordPress builds the schema of every registered block; only the
// blocks the input names are ever looked up in it, so only those are built (the same result, and a
// block style variation sanitized on every request no longer builds a hundred schemas).
func sanitize(input *Obj, blocks *Blocks, validVariations map[string][]string) *Obj {
	return sanitizeWith(input, validVariations, usedBlockNames(input, blocks))
}

// usedBlockNames returns the registered blocks that are a key of some "blocks" object of the input, at
// any depth, in registration order. removeKeysNotInSchema looks a block's schema up only under such a key.
func usedBlockNames(input *Obj, blocks *Blocks) []string {
	used := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case *Obj:
			for _, k := range t.Keys() {
				x := t.Value(k)
				if k == "blocks" {
					if bo, ok := x.(*Obj); ok {
						for _, name := range bo.Keys() {
							used[name] = true
						}
					}
				}
				walk(x)
			}
		case []any:
			for _, x := range t {
				walk(x)
			}
		}
	}
	walk(input)
	var out []string
	if len(used) == 0 {
		return out
	}
	for _, name := range blocks.Names() {
		if used[name] {
			out = append(out, name)
		}
	}
	return out
}

// sanitizeWith is sanitize with the schemas of the blocks in names.
func sanitizeWith(input *Obj, validVariations map[string][]string, names []string) *Obj {
	output := NewObj()
	for _, k := range input.Keys() {
		if slices.Contains(validTopLevelKeys, k) {
			output.Set(k, input.Value(k))
		}
	}
	stylesNonTop := validStyles()
	mq := viewportMediaQueries(GetPath(input, []string{"settings", "viewport"}, nil))

	elementsSchema := NewObj()
	for _, e := range elements {
		es := shallowCopy(stylesNonTop)
		for _, pseudo := range validElementPseudoSelectors[e.name] {
			es.Set(pseudo, stylesNonTop)
		}
		for _, m := range mq {
			es.Set(m.state, stylesNonTop)
		}
		elementsSchema.Set(e.name, es)
	}

	blocksStyles := NewObj()
	blocksSettings := NewObj()
	for _, name := range names {
		bs := validSettings()
		bs.Delete("viewport")
		bs.Delete("blockVisibility")
		blocksSettings.Set(name, bs)
		st := shallowCopy(stylesNonTop)
		st.Set("elements", elementsSchema)
		for _, m := range mq {
			r := shallowCopy(stylesNonTop)
			r.Set("elements", elementsSchema)
			for _, pseudo := range validBlockPseudoSelectors[name] {
				r.Set(pseudo, stylesNonTop)
			}
			st.Set(m.state, r)
		}
		for _, pseudo := range validBlockPseudoSelectors[name] {
			st.Set(pseudo, stylesNonTop)
		}
		for _, state := range validBlockCustomStates[name] {
			cs := shallowCopy(stylesNonTop)
			for _, pseudo := range validBlockPseudoSelectors[name] {
				cs.Set(pseudo, stylesNonTop)
			}
			st.Set(state, cs)
		}
		blocksStyles.Set(name, st)
	}

	variationStyles := validStyles()
	variationStyles.Set("blocks", blocksStyles)
	variationStyles.Set("elements", elementsSchema)
	// The variations schema of each block: 'blocks' above is the schema before variations are added.
	withVariations := NewObj()
	for _, name := range names {
		st := shallowCopy(blocksStyles.Obj(name))
		vs := NewObj()
		if inputVars, ok := GetPath(input, []string{"styles", "blocks", name, "variations"}, nil).(*Obj); ok && inputVars.Len() > 0 {
			for _, v := range inputVars.Keys() {
				if !slices.Contains(validVariations[name], v) {
					continue
				}
				schema := shallowCopy(variationStyles)
				for _, m := range mq {
					r := shallowCopy(stylesNonTop)
					r.Set("elements", elementsSchema)
					r.Set("blocks", blocksStyles)
					for _, pseudo := range validBlockPseudoSelectors[name] {
						r.Set(pseudo, stylesNonTop)
					}
					schema.Set(m.state, r)
				}
				for _, pseudo := range validBlockPseudoSelectors[name] {
					schema.Set(pseudo, stylesNonTop)
				}
				vs.Set(v, schema)
			}
		}
		st.Set("variations", vs)
		withVariations.Set(name, st)
	}

	stylesSchema := validStyles()
	stylesSchema.Set("blocks", withVariations)
	stylesSchema.Set("elements", elementsSchema)
	settingsSchema := validSettings()
	settingsSchema.Set("blocks", blocksSettings)
	typo := shallowCopy(settingsSchema.Obj("typography"))
	ff := NewObj()
	ff.Set("0", fontFamilySchema()[0])
	for _, origin := range validOrigins {
		ff.Set(origin, fontFamilySchema())
	}
	typo.Set("fontFamilies", ff)
	settingsSchema.Set("typography", typo)

	for _, sub := range []string{"styles", "settings"} {
		v, ok := input.Get(sub)
		if !ok || v == nil {
			continue
		}
		o, ok := v.(*Obj)
		if !ok {
			if l, isList := v.([]any); isList && len(l) == 0 {
				output.Delete(sub)
				continue
			}
			output.Delete(sub)
			continue
		}
		schema := stylesSchema
		if sub == "settings" {
			schema = settingsSchema
		}
		result := asObj(removeKeysNotInSchema(o.Clone(), schema))
		if sub == "settings" && o.Has("viewport") {
			vp := NewObj()
			for _, b := range sanitizeViewportSettings(o.Value("viewport")) {
				vp.Set(b.name, b.value)
			}
			if result == nil {
				result = NewObj()
			}
			result.Set("viewport", vp)
		}
		if result.Len() == 0 {
			output.Delete(sub)
		} else {
			output.Set(sub, resolveCustomCSSFormat(result))
		}
	}
	return output
}

// schemaItem returns $schema[$key][0]: the item schema of a list schema.
func schemaItem(s any) (any, bool) {
	switch t := s.(type) {
	case []any:
		if len(t) > 0 {
			return t[0], true
		}
	case *Obj:
		if v, ok := t.Get("0"); ok {
			return v, true
		}
	}
	return nil, false
}

// removeKeysNotInSchema is remove_keys_not_in_schema.
func removeKeysNotInSchema(tree any, schema any) any {
	o, ok := tree.(*Obj)
	if !ok {
		return tree
	}
	so, _ := schema.(*Obj)
	for _, key := range append([]string(nil), o.Keys()...) {
		value := o.Value(key)
		sv, ok := so.Get(key)
		if !ok {
			o.Delete(key)
			continue
		}
		if _, isBool := sv.(bool); isBool {
			if _, vb := value.(bool); !vb {
				o.Delete(key)
			}
			continue
		}
		if !isArray(sv) {
			continue
		}
		switch tv := value.(type) {
		case []any:
			item, hasItem := schemaItem(sv)
			if hasItem && isArray(item) {
				for i := range tv {
					tv[i] = removeKeysNotInSchema(tv[i], item)
				}
			}
		case *Obj:
			r := removeKeysNotInSchema(tv, sv)
			if isEmpty(r) {
				o.Delete(key)
			} else {
				o.Set(key, r)
			}
		default:
			o.Delete(key)
		}
	}
	return o
}

// resolveCustomCSSFormat is resolve_custom_css_format: "var:preset|color|base" → "var(--wp--preset--color--base)".
func resolveCustomCSSFormat(tree *Obj) *Obj {
	for _, k := range tree.Keys() {
		switch v := tree.Value(k).(type) {
		case string:
			if strings.HasPrefix(v, "var:") {
				tree.Set(k, "var(--wp--"+strings.ReplaceAll(v[4:], "|", "--")+")")
			}
		case *Obj:
			tree.Set(k, resolveCustomCSSFormat(v))
		case []any:
			for i, x := range v {
				if s, ok := x.(string); ok && strings.HasPrefix(s, "var:") {
					v[i] = "var(--wp--" + strings.ReplaceAll(s[4:], "|", "--") + ")"
				} else if xo, ok := x.(*Obj); ok {
					v[i] = resolveCustomCSSFormat(xo)
				}
			}
		}
	}
	return tree
}

// validBlockStyleVariations is get_valid_block_style_variations.
func validBlockStyleVariations(blocks *Blocks) map[string][]string {
	out := map[string][]string{}
	for _, name := range blocks.Names() {
		m := blocks.Get(name)
		if m.StyleVariations == nil {
			continue
		}
		out[name] = append([]string(nil), m.StyleVariations.Keys()...)
	}
	return out
}

// listToObj converts a PHP list to an associative array with index keys (for array_replace_recursive
// between a list and an object).
func listToObj(l []any) *Obj {
	o := NewObj()
	for i, v := range l {
		o.Set(strconv.Itoa(i), v)
	}
	return o
}
