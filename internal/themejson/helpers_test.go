package themejson

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplitSelectorList(t *testing.T) {
	for in, want := range map[string][]string{
		".wp-block":                        {".wp-block"},
		".one, .two":                       {".one", ".two"},
		":is(.a, .b), .c":                  {":is(.a, .b)", ".c"},
		`[data-label="Save, continue"],.f`: {`[data-label="Save, continue"]`, ".f"},
		`.foo\,bar,.baz`:                   {`.foo\,bar`, ".baz"},
		".a /* a, b */,.b":                 {".a /* a, b */", ".b"},
	} {
		if got := splitSelectorList(in); !reflect.DeepEqual(got, want) {
			t.Errorf("splitSelectorList(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSelectorHelpers(t *testing.T) {
	if got := appendToSelector("h1, h2", ":hover"); got != "h1:hover, h2:hover" {
		t.Errorf("appendToSelector: %q", got)
	}
	if got := prependToSelector("h1, h2", ".x "); got != ".x h1, .x h2" {
		t.Errorf("prependToSelector: %q", got)
	}
	if got := scopeSelector(".a, .b .c", "> .x, .y"); got != ".a > .x, .a .y, .b .c > .x, .b .c .y" {
		t.Errorf("scopeSelector: %q", got)
	}
	if got := blockStyleVariationSelector("outline", ".wp-block-button .wp-block-button__link"); got != ".wp-block-button.is-style-outline .wp-block-button__link" {
		t.Errorf("blockStyleVariationSelector: %q", got)
	}
}

func TestKebabCase(t *testing.T) {
	for in, want := range map[string]string{
		"accent-1": "accent-1", "x-large": "x-large", "fontWeight": "font-weight", "accent1": "accent-1",
		"4-3": "4-3", "fira-code": "fira-code", "lineHeight/tight": "line-height-tight", "HTMLParser": "html-parser",
	} {
		if got := kebabCase(in); got != want {
			t.Errorf("kebabCase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSafeCSS(t *testing.T) {
	for _, tc := range []struct {
		prop, value string
		ok          bool
	}{
		{"max-width", "645px", true},
		{"margin-left", "auto !important", true},
		{"gap", "var(--wp--preset--spacing--40)", true},
		{"width", "calc(100% - var(--x))", true},
		{"--wp--custom--x", "1px", true},
		{"background-image", "url('https://example.test/a.jpg')", true},
		{"background-image", "url('javascript:alert(1)')", false},
		{"max-width", "expression(alert(1))", false},
		{"color", "red}body{color:blue", false},
		{"behavior", "url(x.htc)", false},
		{"max-width", "1px/**/", false},
	} {
		if got := isSafeCSSDeclaration(tc.prop, tc.value); got != tc.ok {
			t.Errorf("isSafeCSSDeclaration(%q, %q) = %v, want %v", tc.prop, tc.value, got, tc.ok)
		}
	}
}

func TestFluidFontSize(t *testing.T) {
	global := NewObj()
	SetPath(global, []string{"typography", "fluid"}, true)
	SetPath(global, []string{"layout", "wideSize"}, "1340px")
	// WordPress' own output for these inputs (Twenty Twenty-Five's global styles).
	if got := typographyFontSizeValue("1rem", global, global); got != "clamp(0.875rem, 0.875rem + ((1vw - 0.2rem) * 0.196), 1rem)" {
		t.Errorf("fluid 1rem: %v", got)
	}
	if got := typographyFontSizeValue("12px", global, global); got != "12px" {
		t.Errorf("below the minimum size: %v", got)
	}
	if got := typographyFontSizeValue("clamp(1rem, 2vw, 3rem)", global, global); got != "clamp(1rem, 2vw, 3rem)" {
		t.Errorf("clamp passes through: %v", got)
	}
	off := NewObj()
	if got := typographyFontSizeValue("2rem", off, off); got != "2rem" {
		t.Errorf("fluid off: %v", got)
	}
}

func TestNewSanitizesUserData(t *testing.T) {
	core, err := CoreBlocks()
	if err != nil {
		t.Fatal(err)
	}
	in, err := DecodeObj([]byte(`{
		"version": 3,
		"evil": {"x": 1},
		"settings": {"color": {"palette": [{"slug": "a", "color": "#000"}], "bogus": true}, "lightbox": {"enabled": "yes"}},
		"styles": {
			"color": {"text": "var:preset|color|a", "nope": "x"},
			"position": "fixed",
			"blocks": {"core/group": {"color": {"background": "#fff"}}, "not/a-block": {"color": {"text": "red"}}},
			"elements": {"link": {":hover": {"color": {"text": "red"}}}, "marquee": {}}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	tr := New(in, "custom", core)
	raw := tr.Raw()
	if raw.Has("evil") {
		t.Error("unknown top-level key kept")
	}
	if HasPath(raw, []string{"settings", "color", "bogus"}) || HasPath(raw, []string{"styles", "color", "nope"}) || HasPath(raw, []string{"styles", "position"}) {
		t.Error("keys outside the schema kept")
	}
	if HasPath(raw, []string{"settings", "lightbox", "enabled"}) {
		t.Error("a non-boolean value kept for a boolean setting")
	}
	if HasPath(raw, []string{"styles", "blocks", "not/a-block"}) || HasPath(raw, []string{"styles", "elements", "marquee"}) {
		t.Error("unknown block or element kept")
	}
	if got := GetPath(raw, []string{"styles", "color", "text"}, nil); got != "var(--wp--preset--color--a)" {
		t.Errorf("var:preset not resolved: %v", got)
	}
	if _, ok := GetPath(raw, []string{"settings", "color", "palette", "custom"}, nil).([]any); !ok {
		t.Error("presets not keyed by origin")
	}
	if GetPath(raw, []string{"styles", "elements", "link", ":hover", "color", "text"}, nil) != "red" {
		t.Error("element pseudo state dropped")
	}
}

func TestArrayReplaceRecursive(t *testing.T) {
	base, _ := DecodeObj([]byte(`{"a": {"b": 1, "c": [1, 2, 3]}, "d": "x"}`))
	repl, _ := DecodeObj([]byte(`{"a": {"c": [9]}, "e": true}`))
	got, _ := asObj(arrayReplaceRecursive(base, repl)).MarshalJSON()
	if want := `{"a":{"b":1,"c":[9,2,3]},"d":"x","e":true}`; string(got) != want {
		t.Errorf("arrayReplaceRecursive = %s, want %s", got, want)
	}
}

func TestStylesheetOrderFollowsTree(t *testing.T) {
	// Key order decides rule order: two presets in reverse order come out reversed.
	core, _ := CoreBlocks()
	in, _ := DecodeObj([]byte(`{"version":3,"settings":{"color":{"palette":[{"slug":"z","color":"#111"},{"slug":"a","color":"#222"}]}}}`))
	css := New(in, "theme", core).Stylesheet([]string{"variables"}, nil, StylesheetOptions{})
	if strings.Index(css, "--z:") > strings.Index(css, "--a:") {
		t.Errorf("preset order not kept: %s", css)
	}
}
