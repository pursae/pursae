package blocksupports

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/blocks"
	"wpgo/internal/fseref"
	tj "wpgo/internal/themejson"
)

// tt5Context returns block supports for Twenty Twenty-Five merged with a case's user global styles.
func tt5Context(t *testing.T, c *fseref.Case) *Context {
	t.Helper()
	dir := filepath.Join("..", "..", "web", "themes", "twentytwentyfive", "theme-json")
	raw, err := os.ReadFile(filepath.Join(dir, "base.json"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := tj.DecodeObj(raw)
	if err != nil {
		t.Fatal(err)
	}
	var styles map[string][]string
	b, _ := os.ReadFile(filepath.Join(dir, "block-styles.json"))
	if err := json.Unmarshal(b, &styles); err != nil {
		t.Fatal(err)
	}
	core, err := tj.CoreBlocks()
	if err != nil {
		t.Fatal(err)
	}
	reg := core.WithStyleVariations(styles)
	tree := tj.FromRaw(base, reg)
	if len(c.Fixture.UserStyles) > 0 {
		user, err := tj.DecodeObj(c.Fixture.UserStyles)
		if err != nil {
			t.Fatal(err)
		}
		tree.Merge(tj.New(user, "custom", reg))
	}
	return NewContext(tree, reg)
}

// render walks parsed blocks like WordPress' render_block: render_block_data before a block's inner
// blocks, render_block after its content. Blocks keep their saved HTML (the blocks' own renderers are
// not involved here).
func render(ctx *Context, list []*blocks.Block, parent *Block) string {
	var sb strings.Builder
	for _, pb := range list {
		sb.WriteString(renderOne(ctx, pb, parent))
	}
	return sb.String()
}

func renderOne(ctx *Context, pb *blocks.Block, parent *Block) string {
	if pb.Name() == "" {
		return pb.InnerHTML
	}
	b := &Block{Name: pb.Name(), Attrs: ParseAttrs(pb.RawAttrs), InnerContent: pb.InnerContent}
	if parent != nil {
		if l := tj.AsObj(parent.Attrs.Value("layout")); l != nil {
			b.ParentLayout = l
		}
	}
	ctx.PrepareBlock(b)
	var sb strings.Builder
	inner := 0
	for _, chunk := range pb.InnerContent {
		if chunk != nil {
			sb.WriteString(*chunk)
			continue
		}
		if inner < len(pb.InnerBlocks) {
			sb.WriteString(renderOne(ctx, pb.InnerBlocks[inner], b))
		}
		inner++
	}
	return ctx.Render(b, sb.String())
}

// supportClasses lists, in document order, the class names block supports add.
var supportClassRe = regexp.MustCompile(`^(wp-container-|wp-elements-|is-layout-|wp-block-[a-z0-9-]+-is-layout-|is-content-justification-|is-nowrap$|is-vertical$|is-horizontal$|has-global-padding$|is-style-[a-z0-9-]+--\d+$)`)

var classAttrRe = regexp.MustCompile(`class="([^"]*)"`)

func supportClasses(html string) []string {
	var out []string
	for _, m := range classAttrRe.FindAllStringSubmatch(html, -1) {
		var tokens []string
		for _, c := range strings.Fields(m[1]) {
			if supportClassRe.MatchString(c) {
				tokens = append(tokens, c)
			}
		}
		if len(tokens) > 0 {
			out = append(out, strings.Join(tokens, " "))
		}
	}
	return out
}

func TestBlockSupportsMatchWordPress(t *testing.T) {
	cases, err := fseref.CasesOf(fseref.KindBlocks)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			ctx := tt5Context(t, c)
			html := render(ctx, blocks.Parse(c.Fixture.Markup), nil)
			fseref.CompareCSS(t, c.Name+" core-block-supports", c.Style("core-block-supports"), ctx.SupportsCSS())
			fseref.CompareCSS(t, c.Name+" block-style-variation-styles", c.Style("block-style-variation-styles"), ctx.VariationCSS())
			want, got := strings.Join(supportClasses(c.WantHTML), "\n"), strings.Join(supportClasses(html), "\n")
			if d := fseref.Diff(want, got, 40); d != "" {
				t.Errorf("block support classes differ (- WordPress, + Pursae):\n%s", d)
			}
		})
	}
}
