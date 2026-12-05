package fseref

import (
	"strings"
	"testing"
)

// TestCases checks the reference cases themselves: every fixture loads, has the outputs of its kind,
// was produced by the WordPress line Pursae bundles, and normalizes cleanly.
func TestCases(t *testing.T) {
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases")
	}
	kinds := map[string]int{}
	for _, c := range cases {
		kinds[c.Fixture.Kind]++
		t.Run(c.Name, func(t *testing.T) {
			if c.Fixture.Description == "" {
				t.Error("fixture has no description")
			}
			if !strings.HasPrefix(c.WordPress, "7.1.") {
				t.Errorf("produced by WordPress %q; the bundled editor is 7.1 (regenerate the cases)", c.WordPress)
			}
			if c.Style("global-styles") == "" {
				t.Error("no global-styles")
			}
			if NormalizeCSS(c.Style("global-styles")) == "" {
				t.Error("global-styles normalizes to nothing")
			}
			switch c.Fixture.Kind {
			case KindBlocks:
				if c.Fixture.Markup == "" {
					t.Error("blocks case without markup")
				}
			case KindTemplate:
				if !strings.Contains(c.WantHTML, `<div class="wp-site-blocks">`) {
					t.Error("template output has no wp-site-blocks")
				}
				if !strings.Contains(c.WantPage, "<html") {
					t.Error("want.page.html is not a document")
				}
			}
			if c.Fixture.Kind != KindStylesheet {
				n, err := NormalizeHTML(c.WantHTML)
				if err != nil || n == "" {
					t.Errorf("want.html: %v (%d bytes normalized)", err, len(n))
				}
			}
			// A case compared with itself passes (the comparison helpers are usable on it).
			CompareCSS(t, c.Name, c.Style("global-styles"), c.Style("global-styles"))
			if c.WantHTML != "" {
				CompareHTML(t, c.Name, c.WantHTML, c.WantHTML)
			}
		})
	}
	for _, k := range []string{KindStylesheet, KindBlocks, KindTemplate} {
		if kinds[k] == 0 {
			t.Errorf("no %s cases", k)
		}
	}
}

// TestReferenceFacts pins a few things the reference shows about WordPress' output that the port has to
// reproduce; if one fails after regenerating the cases, WordPress changed and the port must follow.
func TestReferenceFacts(t *testing.T) {
	c, err := Load("blocks-layout")
	if err != nil {
		t.Fatal(err)
	}
	// Layout support: a per-instance container class with a content hash, and its CSS.
	for _, s := range []string{"wp-container-core-group-is-layout-", "wp-container-core-columns-is-layout-"} {
		if !strings.Contains(c.WantHTML, s) || !strings.Contains(c.Style("core-block-supports"), "."+s) {
			t.Errorf("blocks-layout: %s missing from the HTML or core-block-supports", s)
		}
	}
	c, err = Load("template-custom-header")
	if err != nil {
		t.Fatal(err)
	}
	// A user template part replaces the theme's file part.
	if !strings.Contains(c.WantHTML, "has-accent-1-background-color") {
		t.Error("template-custom-header: the user's header part is not rendered")
	}
	if !strings.Contains(c.Style("global-styles"), "#fafaf5") {
		t.Error("template-custom-header: the user's background color is not in global-styles")
	}
}

func TestLoadUnknown(t *testing.T) {
	if _, err := Load("no-such-case"); err == nil {
		t.Error("Load of a missing case should fail")
	}
}
