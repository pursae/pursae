package styleengine

import (
	"fmt"
	"strings"

	tj "wpgo/internal/themejson"
)

// definition is one entry of BLOCK_STYLE_DEFINITIONS_METADATA.
type definition struct {
	path       []string
	defaultKey string // property_keys.default
	individual string // property_keys.individual ("" when none)
	cssVars    []kv   // property key → CSS var pattern
	classnames []kv   // class name → true ("") or preset property key
	valueFunc  string // "url", "individual" or ""
}

type kv struct{ k, v string }

type group struct {
	key  string
	defs []definition
}

var definitions = []group{
	{"background", []definition{
		{path: []string{"background", "backgroundImage"}, defaultKey: "background-image", valueFunc: "url"},
		{path: []string{"background", "backgroundPosition"}, defaultKey: "background-position"},
		{path: []string{"background", "backgroundRepeat"}, defaultKey: "background-repeat"},
		{path: []string{"background", "backgroundSize"}, defaultKey: "background-size"},
		{path: []string{"background", "backgroundAttachment"}, defaultKey: "background-attachment"},
		{path: []string{"background", "gradient"}, defaultKey: "background-image", cssVars: []kv{{"gradient", "--wp--preset--gradient--$slug"}}, classnames: []kv{{"has-background", ""}}},
	}},
	{"color", []definition{
		{path: []string{"color", "text"}, defaultKey: "color", cssVars: []kv{{"color", "--wp--preset--color--$slug"}}, classnames: []kv{{"has-text-color", ""}, {"has-$slug-color", "color"}}},
		{path: []string{"color", "background"}, defaultKey: "background-color", cssVars: []kv{{"color", "--wp--preset--color--$slug"}}, classnames: []kv{{"has-background", ""}, {"has-$slug-background-color", "color"}}},
		{path: []string{"color", "gradient"}, defaultKey: "background", cssVars: []kv{{"gradient", "--wp--preset--gradient--$slug"}}, classnames: []kv{{"has-background", ""}, {"has-$slug-gradient-background", "gradient"}}},
	}},
	{"border", []definition{
		{path: []string{"border", "color"}, defaultKey: "border-color", individual: "border-%s-color", classnames: []kv{{"has-border-color", ""}, {"has-$slug-border-color", "color"}}},
		{path: []string{"border", "radius"}, defaultKey: "border-radius", individual: "border-%s-radius", cssVars: []kv{{"border-radius", "--wp--preset--border-radius--$slug"}}},
		{path: []string{"border", "style"}, defaultKey: "border-style", individual: "border-%s-style"},
		{path: []string{"border", "width"}, defaultKey: "border-width", individual: "border-%s-width"},
		{path: []string{"border", "top"}, valueFunc: "individual", cssVars: []kv{{"color", "--wp--preset--color--$slug"}}},
		{path: []string{"border", "right"}, valueFunc: "individual", cssVars: []kv{{"color", "--wp--preset--color--$slug"}}},
		{path: []string{"border", "bottom"}, valueFunc: "individual", cssVars: []kv{{"color", "--wp--preset--color--$slug"}}},
		{path: []string{"border", "left"}, valueFunc: "individual", cssVars: []kv{{"color", "--wp--preset--color--$slug"}}},
	}},
	{"shadow", []definition{
		{path: []string{"shadow"}, defaultKey: "box-shadow", cssVars: []kv{{"shadow", "--wp--preset--shadow--$slug"}}},
	}},
	{"dimensions", []definition{
		{path: []string{"dimensions", "aspectRatio"}, defaultKey: "aspect-ratio", classnames: []kv{{"has-aspect-ratio", ""}}},
		{path: []string{"dimensions", "height"}, defaultKey: "height", cssVars: []kv{{"dimension", "--wp--preset--dimension--$slug"}}},
		{path: []string{"dimensions", "minHeight"}, defaultKey: "min-height", cssVars: []kv{{"dimension", "--wp--preset--dimension--$slug"}}},
		{path: []string{"dimensions", "minWidth"}, defaultKey: "min-width", cssVars: []kv{{"dimension", "--wp--preset--dimension--$slug"}}},
		{path: []string{"dimensions", "objectFit"}, defaultKey: "object-fit"},
		{path: []string{"dimensions", "width"}, defaultKey: "width", cssVars: []kv{{"dimension", "--wp--preset--dimension--$slug"}}},
	}},
	{"spacing", []definition{
		{path: []string{"spacing", "padding"}, defaultKey: "padding", individual: "padding-%s", cssVars: []kv{{"spacing", "--wp--preset--spacing--$slug"}}},
		{path: []string{"spacing", "margin"}, defaultKey: "margin", individual: "margin-%s", cssVars: []kv{{"spacing", "--wp--preset--spacing--$slug"}}},
	}},
	{"typography", []definition{
		{path: []string{"typography", "fontSize"}, defaultKey: "font-size", cssVars: []kv{{"font-size", "--wp--preset--font-size--$slug"}}, classnames: []kv{{"has-$slug-font-size", "font-size"}}},
		{path: []string{"typography", "fontFamily"}, defaultKey: "font-family", cssVars: []kv{{"font-family", "--wp--preset--font-family--$slug"}}, classnames: []kv{{"has-$slug-font-family", "font-family"}}},
		{path: []string{"typography", "fontStyle"}, defaultKey: "font-style"},
		{path: []string{"typography", "fontWeight"}, defaultKey: "font-weight"},
		{path: []string{"typography", "lineHeight"}, defaultKey: "line-height"},
		{path: []string{"typography", "textColumns"}, defaultKey: "column-count"},
		{path: []string{"typography", "textDecoration"}, defaultKey: "text-decoration"},
		{path: []string{"typography", "textIndent"}, defaultKey: "text-indent"},
		{path: []string{"typography", "textTransform"}, defaultKey: "text-transform"},
		{path: []string{"typography", "letterSpacing"}, defaultKey: "letter-spacing"},
		{path: []string{"typography", "writingMode"}, defaultKey: "writing-mode"},
	}},
}

func findDefinition(groupKey, prop string) *definition {
	for _, g := range definitions {
		if g.key != groupKey {
			continue
		}
		for i := range g.defs {
			if len(g.defs[i].path) == 2 && g.defs[i].path[1] == prop {
				return &g.defs[i]
			}
		}
	}
	return nil
}

// slugFromPreset is get_slug_from_preset_value.
func slugFromPreset(value any, propertyKey string) string {
	s, ok := value.(string)
	if !ok || !strings.Contains(s, "var:preset|"+propertyKey+"|") {
		return ""
	}
	return tj.KebabCase(s[strings.LastIndex(s, "|")+1:])
}

// isValid is is_valid_style_value: "0" or not empty.
func isValid(v any) bool { return v == "0" || !tj.IsEmpty(v) }

// cssVarValue is get_css_var_value.
func cssVarValue(value any, vars []kv) string {
	for _, cv := range vars {
		if slug := slugFromPreset(value, cv.k); isValid(slug) {
			return "var(" + strings.ReplaceAll(cv.v, "$slug", slug) + ")"
		}
	}
	return ""
}

// Parsed is the result of parse_block_styles.
type Parsed struct {
	Classnames []string
	Decls      *Decls
}

// ParseBlockStyles is WP_Style_Engine::parse_block_styles.
func ParseBlockStyles(styles any, convertVarsToClassnames bool) Parsed {
	out := Parsed{Decls: NewDecls()}
	o := tj.AsObj(styles)
	if o == nil || o.Len() == 0 {
		return out
	}
	for _, g := range definitions {
		if tj.IsEmpty(o.Value(g.key)) {
			continue
		}
		for _, def := range g.defs {
			value := tj.GetPath(o, def.path, nil)
			if !isValid(value) {
				continue
			}
			out.Classnames = append(out.Classnames, classnames(value, def)...)
			d := cssDeclarations(value, def, convertVarsToClassnames)
			if d.Len() == 0 {
				continue
			}
			if bi, ok := d.Get("background-image"); ok {
				if prev, ok := out.Decls.Get("background-image"); ok {
					d.m["background-image"] = bi + ", " + prev
				}
			}
			out.Decls.AddAll(d)
		}
	}
	return out
}

func classnames(value any, def definition) []string {
	if tj.IsEmpty(value) {
		return nil
	}
	var out []string
	for _, c := range def.classnames {
		if c.v == "" {
			out = append(out, c.k)
			continue
		}
		if slug := slugFromPreset(value, c.v); slug != "" {
			out = append(out, strings.ReplaceAll(c.k, "$slug", slug))
		}
	}
	return out
}

func cssDeclarations(value any, def definition, skipVars bool) *Decls {
	d := NewDecls()
	switch def.valueFunc {
	case "url":
		if tj.IsEmpty(value) {
			return d
		}
		if o := tj.AsObj(value); o != nil && !tj.IsEmpty(o.Value("url")) {
			d.Add(def.defaultKey, "url('"+tj.ToString(o.Value("url"))+"')")
		} else if s, ok := value.(string); ok {
			d.Add(def.defaultKey, s)
		}
		return d
	case "individual":
		o := tj.AsObj(value)
		if o == nil || o.Len() == 0 {
			return d
		}
		groupKey, side := def.path[0], def.path[1]
		for _, prop := range o.Keys() {
			v := o.Value(prop)
			if tj.IsEmpty(v) {
				continue
			}
			sd := findDefinition(groupKey, prop)
			if sd == nil || sd.individual == "" {
				continue
			}
			if s, ok := v.(string); ok && strings.Contains(s, "var:") && !skipVars && len(def.cssVars) > 0 {
				v = cssVarValue(s, def.cssVars)
			}
			addValue(d, fmt.Sprintf(sd.individual, side), v)
		}
		return d
	}
	if s, ok := value.(string); ok && strings.Contains(s, "var:") {
		if !skipVars && len(def.cssVars) > 0 {
			if v := cssVarValue(s, def.cssVars); isValid(v) {
				d.Add(def.defaultKey, v)
			}
		}
		return d
	}
	if o := tj.AsObj(value); o != nil {
		if def.individual == "" {
			return d
		}
		for _, k := range o.Keys() {
			v := o.Value(k)
			if s, ok := v.(string); ok && strings.Contains(s, "var:") && !skipVars && len(def.cssVars) > 0 {
				v = cssVarValue(s, def.cssVars)
			}
			prop := fmt.Sprintf(def.individual, tj.KebabCase(k))
			if isValid(v) {
				addValue(d, prop, v)
			}
		}
		return d
	}
	if _, ok := value.([]any); ok {
		return d
	}
	addValue(d, def.defaultKey, value)
	return d
}

// addValue adds a declaration whose value is a string: add_declaration ignores other values (a
// number in a style object prints nothing).
func addValue(d *Decls, prop string, v any) {
	if s, ok := v.(string); ok {
		d.Add(prop, s)
	}
}

// Styles is the result of wp_style_engine_get_styles.
type Styles struct {
	CSS        string
	Decls      *Decls
	Classnames string
}

// GetStyles is wp_style_engine_get_styles( $styles, array( 'selector' => …, 'context' => … ) ):
// with a store, the declarations are stored as a rule for selector.
func GetStyles(styles any, selector string, store *Store) Styles {
	p := ParseBlockStyles(styles, false)
	var out Styles
	if p.Decls.Len() > 0 {
		if selector != "" {
			out.CSS = (&Rule{Selector: selector, Decls: p.Decls}).CSS()
		} else {
			out.CSS = p.Decls.String()
		}
		out.Decls = p.Decls
		if store != nil {
			store.StoreRule(selector, p.Decls, "")
		}
	}
	if len(p.Classnames) > 0 {
		seen := map[string]bool{}
		var uniq []string
		for _, c := range p.Classnames {
			if !seen[c] {
				seen[c] = true
				uniq = append(uniq, c)
			}
		}
		out.Classnames = strings.Join(uniq, " ")
	}
	return out
}
