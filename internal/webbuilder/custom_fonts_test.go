package webbuilder

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func customFontDoc(fonts string) string {
	return `{"sections":[],"site":{"brand":"#2563eb","fontPair":"modern","corners":"soft","headingFont":"Brand Sans","customFonts":` + fonts + `}}`
}

func TestCustomFontsRoundTrip(t *testing.T) {
	r := mustParse(t, customFontDoc(`[{"family":"Brand Sans","url":"/wp-content/uploads/2026/12/brand.woff2","weight":"700"},{"family":"Note-Serif 2","url":"/blog/wp-content/uploads/note.woff"}]`), DocOptions{})
	if !r.Valid() {
		t.Fatalf("errors: %+v", r.Errors)
	}
	want := []CustomFont{{Family: "Brand Sans", URL: "/wp-content/uploads/2026/12/brand.woff2", Weight: "700"}, {Family: "Note-Serif 2", URL: "/blog/wp-content/uploads/note.woff"}}
	if !reflect.DeepEqual(r.Doc.Site.CustomFonts, want) {
		t.Fatalf("typed: %+v", r.Doc.Site.CustomFonts)
	}
	var back struct {
		Site SiteSettings `json:"site"`
	}
	if err := json.Unmarshal(r.JSON, &back); err != nil || !reflect.DeepEqual(back.Site.CustomFonts, want) {
		t.Fatalf("normalized JSON lost the fonts: %v %s", err, r.JSON)
	}
	needs := DocFonts(&r.Doc)
	var custom []FontNeed
	for _, n := range needs {
		if n.URL != "" {
			custom = append(custom, n)
		}
	}
	if len(custom) != 2 || custom[0].Family != "Brand Sans" || !reflect.DeepEqual(custom[0].Weights, []int{700}) || len(custom[1].Weights) != 0 {
		t.Fatalf("needs: %+v", needs)
	}
	for _, n := range needs {
		if n.Family == "Brand Sans" && n.URL == "" {
			t.Fatal("a custom family was also linked as a library font")
		}
	}
	css := CustomFontFaceCSS(needs)
	for _, w := range []string{
		`@font-face{font-family:"Brand Sans";src:url("/wp-content/uploads/2026/12/brand.woff2") format("woff2");font-weight:700;font-style:normal;font-display:swap}`,
		`@font-face{font-family:"Note-Serif 2";src:url("/blog/wp-content/uploads/note.woff") format("woff");font-weight:100 900;`,
	} {
		if !strings.Contains(css, w) {
			t.Errorf("css lacks %s\n%s", w, css)
		}
	}
	if strings.Count(css, "@font-face") != 2 {
		t.Errorf("library fonts must not get @font-face: %s", css)
	}
}

func TestCustomFontsRejected(t *testing.T) {
	cases := map[string]string{
		"javascript url":   `[{"family":"Brand","url":"javascript:alert(1)//wp-content/uploads/a.woff2"}]`,
		"other host":       `[{"family":"Brand","url":"https://evil.example/wp-content/uploads/a.woff2"}]`,
		"protocol-rel":     `[{"family":"Brand","url":"//evil.example/wp-content/uploads/a.woff2"}]`,
		"not uploads":      `[{"family":"Brand","url":"/wp-admin/a.woff2"}]`,
		"dot segments":     `[{"family":"Brand","url":"/wp-content/uploads/../../wp-config.woff2"}]`,
		"not a font":       `[{"family":"Brand","url":"/wp-content/uploads/a.svg"}]`,
		"query":            `[{"family":"Brand","url":"/wp-content/uploads/a.woff2?x=1"}]`,
		"css in family":    `[{"family":"x\";}body{color:red","url":"/wp-content/uploads/a.woff2"}]`,
		"quote in family":  `[{"family":"Bra'nd","url":"/wp-content/uploads/a.woff2"}]`,
		"long family":      `[{"family":"` + strings.Repeat("a", 41) + `","url":"/wp-content/uploads/a.woff2"}]`,
		"empty family":     `[{"family":"","url":"/wp-content/uploads/a.woff2"}]`,
		"library family":   `[{"family":"Inter","url":"/wp-content/uploads/a.woff2"}]`,
		"duplicate family": `[{"family":"Brand","url":"/wp-content/uploads/a.woff2"},{"family":"brand","url":"/wp-content/uploads/b.woff2"}]`,
		"bad weight":       `[{"family":"Brand","url":"/wp-content/uploads/a.woff2","weight":"bold"}]`,
		"too many":         "", // built below: distinct families, so only the count fails
	}
	for name, fonts := range cases {
		if name == "too many" {
			var parts []string
			for i := 0; i < MaxCustomFonts+1; i++ {
				parts = append(parts, `{"family":"Brand `+string(rune('A'+i))+`","url":"/wp-content/uploads/a.woff2"}`)
			}
			fonts = "[" + strings.Join(parts, ",") + "]"
		}
		r := mustParse(t, customFontDoc(fonts), DocOptions{})
		if r.Valid() {
			t.Errorf("%s: accepted", name)
		}
	}
	// Stored JSON is not trusted either: CustomFontFaceCSS skips needs that fail the checks.
	if css := CustomFontFaceCSS([]FontNeed{{Family: "x\"}*{", URL: "/wp-content/uploads/a.woff2"}, {Family: "Ok", URL: "https://evil.example/a.woff2"}}); css != "" {
		t.Fatalf("unsafe needs became CSS: %s", css)
	}
}
