package themejson

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wpgo/internal/fseref"
)

// tt5 loads Twenty Twenty-Five's base tree (default + blocks + theme origins, generated from WordPress)
// and the registry with the theme's block style variations.
func tt5(t *testing.T) *Tree { return bundledTheme(t, "twentytwentyfive") }

// caseTheme loads the tree of the theme a case renders with (Twenty Twenty-Five unless it names another).
func caseTheme(t *testing.T, c *fseref.Case) *Tree {
	if c.Fixture.Theme != "" {
		return bundledTheme(t, c.Fixture.Theme)
	}
	return tt5(t)
}

// bundledTheme loads a bundled block theme's base tree (web/themes/<slug>/theme-json).
func bundledTheme(t *testing.T, slug string) *Tree {
	t.Helper()
	dir := filepath.Join("..", "..", "web", "themes", slug, "theme-json")
	raw, err := os.ReadFile(filepath.Join(dir, "base.json"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := DecodeObj(raw)
	if err != nil {
		t.Fatal(err)
	}
	var styles map[string][]string
	b, err := os.ReadFile(filepath.Join(dir, "block-styles.json"))
	if err != nil {
		t.Fatal(err)
	}
	// PHP's json_encode writes an empty array for a theme without block style variations (Twenty Twenty-Three).
	if strings.TrimSpace(string(b)) == "[]" {
		b = []byte("{}")
	}
	if err := json.Unmarshal(b, &styles); err != nil {
		t.Fatal(err)
	}
	core, err := CoreBlocks()
	if err != nil {
		t.Fatal(err)
	}
	return FromRaw(base, core.WithStyleVariations(styles))
}

// withUser merges a case's user global styles into the theme tree.
func withUser(t *testing.T, tree *Tree, c *fseref.Case) *Tree {
	t.Helper()
	if len(c.Fixture.UserStyles) == 0 {
		return tree
	}
	user, err := DecodeObj(c.Fixture.UserStyles)
	if err != nil {
		t.Fatal(err)
	}
	tree.Merge(New(user, "custom", tree.blocks))
	return tree
}

func TestGlobalStylesheetMatchesWordPress(t *testing.T) {
	cases, err := fseref.CasesOf(fseref.KindStylesheet)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			tree := withUser(t, caseTheme(t, c), c)
			fseref.CompareCSS(t, c.Name, c.Style("global-styles"), tree.GlobalStylesheet())
		})
	}
}

// renderedBlocks returns the core blocks whose stylesheet a reference page enqueued (wp-block-<name>,
// inline or linked): WordPress adds a block's global styles only for those.
func renderedBlocks(c *fseref.Case) func(string) bool {
	set := map[string]bool{}
	for _, h := range c.Enqueued {
		if strings.HasPrefix(h, "wp-block-") {
			set["core/"+strings.TrimPrefix(h, "wp-block-")] = true
		}
	}
	return func(name string) bool { return set[name] }
}

func TestPageGlobalStylesMatchWordPress(t *testing.T) {
	all, err := fseref.Cases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		if c.Fixture.Kind == fseref.KindStylesheet {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			tree := withUser(t, caseTheme(t, c), c)
			got := tree.PageGlobalStyles("", renderedBlocks(c))
			fseref.CompareCSS(t, c.Name, c.Style("global-styles"), got)
		})
	}
}
