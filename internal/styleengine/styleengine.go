// Package styleengine is a port of WordPress' style engine (wp-includes/style-engine, WordPress 7.1):
// block style objects (the "style" attribute of a block, or a theme.json node) turned into CSS
// declarations and preset class names, and the rule stores block supports write into
// ("block-supports" → the core-block-supports inline style).
package styleengine

import (
	"regexp"
	"strings"

	tj "wpgo/internal/themejson"
)

// Decls is an ordered set of CSS declarations (WP_Style_Engine_CSS_Declarations): a property set again
// keeps its position and takes the new value.
type Decls struct {
	keys      []string
	m         map[string]string
	important map[string]bool
}

// NewDecls returns an empty declaration set.
func NewDecls() *Decls { return &Decls{m: map[string]string{}} }

var keyUnsafe = regexp.MustCompile(`[^a-z0-9_\-]`)

// Add is add_declaration: the property is sanitize_key'd, the value trimmed; empty values are ignored.
func (d *Decls) Add(property, value string) *Decls {
	property = keyUnsafe.ReplaceAllString(strings.ToLower(property), "")
	if property == "" {
		return d
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return d
	}
	if _, ok := d.m[property]; !ok {
		d.keys = append(d.keys, property)
	}
	d.m[property] = value
	return d
}

// AddAll adds every declaration of other, in its order.
func (d *Decls) AddAll(other *Decls) *Decls {
	if other == nil {
		return d
	}
	for _, k := range other.keys {
		d.Add(k, other.m[k])
	}
	return d
}

// Len returns the number of declarations.
func (d *Decls) Len() int {
	if d == nil {
		return 0
	}
	return len(d.keys)
}

// Get returns a declaration's value.
func (d *Decls) Get(property string) (string, bool) {
	if d == nil {
		return "", false
	}
	v, ok := d.m[property]
	return v, ok
}

// Keys returns the properties in order.
func (d *Decls) Keys() []string {
	if d == nil {
		return nil
	}
	return d.keys
}

var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)
var scriptStyleRe = regexp.MustCompile(`(?is)<(script|style)[^>]*?>.*?</(script|style)>`)

// stripAllTags is wp_strip_all_tags( $text, true ).
func stripAllTags(s string) string {
	s = scriptStyleRe.ReplaceAllString(s, "")
	s = tagRe.ReplaceAllString(s, "")
	s = regexp.MustCompile(`[\r\n\t ]+`).ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// String is get_declarations_string (not prettified): "prop:value;prop:value;" filtered through
// safecss_filter_attr.
func (d *Decls) String() string {
	var b strings.Builder
	for _, k := range d.Keys() {
		v := stripAllTags(d.m[k])
		if v == "" {
			continue
		}
		f := tj.SafecssFilterAttr(k + ":" + v)
		if d.important[k] && f != "" && !strings.Contains(f, ";") {
			f += " !important"
		}
		if f != "" {
			b.WriteString(f + ";")
		}
	}
	return strings.TrimRight(b.String(), " \t\n\r\x00\x0B")
}

// Rule is a WP_Style_Engine_CSS_Rule.
type Rule struct {
	Selector   string
	RulesGroup string
	Decls      *Decls
}

// CSS is get_css (not prettified).
func (r *Rule) CSS() string {
	d := r.Decls.String()
	if d == "" {
		return ""
	}
	if r.RulesGroup != "" {
		return r.RulesGroup + "{" + r.Selector + "{" + d + "}}"
	}
	return r.Selector + "{" + d + "}"
}

// Store is a WP_Style_Engine_CSS_Rules_Store: rules by selector (and rules group), in insertion order.
type Store struct {
	keys  []string
	rules map[string]*Rule
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{rules: map[string]*Rule{}} }

// AddRule is add_rule: the rule for a selector (in a rules group), created when missing.
func (s *Store) AddRule(selector, rulesGroup string) *Rule {
	selector = strings.TrimSpace(selector)
	rulesGroup = strings.TrimSpace(rulesGroup)
	if selector == "" {
		return nil
	}
	key := selector
	if rulesGroup != "" {
		key = rulesGroup + " " + selector
	}
	r, ok := s.rules[key]
	if !ok {
		r = &Rule{Selector: selector, RulesGroup: rulesGroup, Decls: NewDecls()}
		s.rules[key] = r
		s.keys = append(s.keys, key)
	}
	return r
}

// StoreRule is WP_Style_Engine::store_css_rule.
func (s *Store) StoreRule(selector string, decls *Decls, rulesGroup string) {
	if s == nil || selector == "" || decls.Len() == 0 {
		return
	}
	if r := s.AddRule(selector, rulesGroup); r != nil {
		r.Decls.AddAll(decls)
	}
}

// CSS is wp_style_engine_get_stylesheet_from_context for the store (no optimize, not prettified).
func (s *Store) CSS() string {
	if s == nil {
		return ""
	}
	rules := make([]*Rule, 0, len(s.keys))
	for _, k := range s.keys {
		rules = append(rules, s.rules[k])
	}
	return compile(rules)
}

// compile is compile_stylesheet_from_css_rules: rules with the same selector (and group) are merged.
func compile(rules []*Rule) string {
	var keys []string
	merged := map[string]*Rule{}
	for _, r := range rules {
		key := r.Selector
		if r.RulesGroup != "" {
			key = r.RulesGroup + " " + r.Selector
		}
		if m, ok := merged[key]; ok {
			m.Decls.AddAll(r.Decls)
			continue
		}
		cp := &Rule{Selector: r.Selector, RulesGroup: r.RulesGroup, Decls: NewDecls().AddAll(r.Decls)}
		merged[key] = cp
		keys = append(keys, key)
	}
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(merged[k].CSS())
	}
	return b.String()
}

// CSSRule is one input rule of StylesheetFromCSSRules.
type CSSRule struct {
	Selector   string
	Decls      *Decls
	RulesGroup string
}

// StylesheetFromCSSRules is wp_style_engine_get_stylesheet_from_css_rules: the rules are stored in
// store (when not nil) and returned compiled.
func StylesheetFromCSSRules(rules []CSSRule, store *Store) string {
	var objs []*Rule
	for _, r := range rules {
		if r.Selector == "" || r.Decls.Len() == 0 {
			continue
		}
		store.StoreRule(r.Selector, r.Decls, r.RulesGroup)
		objs = append(objs, &Rule{Selector: r.Selector, RulesGroup: r.RulesGroup, Decls: r.Decls})
	}
	if len(objs) == 0 {
		return ""
	}
	return compile(objs)
}
