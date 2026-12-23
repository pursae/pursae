package webbuilder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopeCSS(t *testing.T) {
	in := CSSScope{Within: []string{".p"}}
	des := CSSScope{Design: true, Within: []string{".p"}, Import: func(u string) string { return u + "?s" }}
	const w = ":where(.p,.p *)"
	const r = "var(--wb-code-rem,1rem)"
	for name, tc := range map[string]struct {
		sc       CSSScope
		in, want string
	}{
		"list":            {in, "h1, .a > b{color:red}", "h1" + w + ",.a > b" + w + "{color:red;}"},
		"pseudo-elements": {in, "*,:after,a:hover::before,::file-selector-button{margin:0}", "*" + w + "," + w + ":after,a:hover" + w + "::before," + w + "::file-selector-button{margin:0;}"},
		"document inside": {in, ":root,html{--a:1}body{margin:0}", ":where(.p){--a:1;}:where(.p){margin:0;}"},
		"document font":   {in, "html,:host{line-height:1.5;font-family:A;font-feature-settings:normal;--font-x:B}", ":where(.p){line-height:1.5;--font-x:B;}"},
		"commas inside":   {in, `:is(h1,h2):not([a="x,y"]) i{top:0}`, `:is(h1,h2):not([a="x,y"]) i` + w + "{top:0;}"},
		"at-rules": {in, `@charset "utf-8";@layer a,b;@layer base{h1{top:0}}@media (min-width:1px){@supports (top:0){.b{top:0}}}`,
			`@charset "utf-8";@layer a,b;@layer base{h1` + w + "{top:0;}}@media (min-width:1px){@supports (top:0){.b" + w + "{top:0;}}}"},
		"left alone": {in, "@font-face{font-family:A;src:url(a.woff2)}@keyframes k{0%{top:0}to{top:1px}}@property --x{syntax:'*';inherits:false}",
			"@font-face{font-family:A;src:url(a.woff2)}@keyframes k{0%{top:0}to{top:1px}}@property --x{syntax:'*';inherits:false}"},
		"nested":         {in, ".a{color:red;&:hover{top:0}@media print{top:1px}}", ".a" + w + "{color:red;&:hover" + w + "{top:0;}@media print{top:1px;}}"},
		"comments":       {in, "/* h1{ */.a{/* } */top:0}", ".a" + w + "{top:0;}"},
		"escapes":        {in, `.sm\:a,.\@b{top:0}`, `.sm\:a` + w + `,.\@b` + w + "{top:0;}"},
		"except":         {CSSScope{Within: []string{".p"}, Except: []string{"#m"}}, "h1{top:0}", "h1:where(:is(.p,.p *):not(#m,#m *)){top:0;}"},
		"except only":    {CSSScope{Except: []string{"#m"}}, "html,h1{top:0}body.a{margin:0}a::after{top:0}", "html,h1:where(:not(#m,#m *)){top:0;}body.a{margin:0;}a:where(:not(#m,#m *))::after{top:0;}"},
		"body in a list": {in, "h1,body{margin:0}", ":where(.p){margin:0;}h1" + w + "{margin:0;}"},
		"body state":     {in, "body.dark{margin:0}body::before{top:0}", ""},
		"rem":            {des, `.a{margin:-1.6rem auto 0 .5rem;width:calc(100% - 2REM);content:"1rem";background:url(1rem.png);--b-1rem:3rem}`, ".a" + w + "{margin:calc(-1.6*" + r + ") auto 0 calc(.5*" + r + ");width:calc(100% - calc(2*" + r + "));content:\"1rem\";background:url(1rem.png);--b-1rem:calc(3*" + r + ");}"},
		"rem media":      {des, "@media (min-width:40rem){h1{top:1rem}}", "@media (min-width:40rem){h1" + w + "{top:calc(1*" + r + ");}}"},
		"design root": {des, "html{font-size:62.5%;scroll-behavior:smooth}body{margin:0;display:flex;opacity:0;font:400 1.6rem/1.5 A;color:red;line-height:inherit}",
			":where(.p){--wb-code-rem:calc(62.5*.01rem);font-size:calc(62.5*.01rem);}:where(.p){font:400 calc(1.6*" + r + ")/1.5 A;color:red;}"},
		"design body percent": {des, "body{font-size:160%}", ":where(.p){font-size:calc(160*calc(.01*" + r + "));}"},
		"design page color": {des, "body{background:#111}body{background:url(a.png)}",
			":where(:where(.p)>:where(header,footer,nav),:where(.p):where([data-wb-design-shell])>*){background:#111;}"},
		"design state":    {des, "body.dark{color:red;margin:0}.dark{--a:1}body::before{color:red}", "body.dark :where(.p){color:red;}.dark" + w + ",.dark :where(.p){--a:1;}"},
		"design children": {des, "body > header{top:0}html body .a{top:0}", "body :where(.p) > header" + w + "{top:0;}html body .a" + w + "{top:0;}"},
		"design import":   {des, `@import "a.css";@import url( 'b.css' ) print;@import url(c.css);`, `@import "a.css?s";@import url( 'b.css?s' ) print;@import url(c.css?s);`},
	} {
		if got := ScopeCSS(tc.in, tc.sc); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tc.want)
		}
	}
}

// Broken input never panics and never loses the guard.
func TestScopeCSSBroken(t *testing.T) {
	for _, src := range []string{"", "}", "{", "h1{", "h1", `h1"{a:b}`, `\`, "@media{", "a:b}h1{top:0}", strings.Repeat("@media x{", 99), `h1{content:"`, "::", "h1:{}", ",{}"} {
		for _, sc := range []CSSScope{{Within: []string{".p"}}, {Within: []string{".p"}, Except: []string{"#m"}, Design: true}} {
			ScopeCSS(src, sc)
		}
	}
}

// A design's head: its styles and stylesheet links are scoped, everything else stays as written.
func TestScopeMarkup(t *testing.T) {
	const head = `<!-- a --><meta name="x" content="&amp;"><link rel="stylesheet" href="/k/a.css?v=2"><link rel=icon href="/k/a.css"><style media="print">h1>b{top:0}</style><script>var s="<style>h1{}";</script><noscript><style>p{top:0}</style></noscript>`
	got := ScopeMarkup(head, DesignScope("p1"), "test", func(u string) string { return u + "&s=1" })
	const g = `:where(:is([data-wb-design~="p1"],[data-wb-design~="p1"] *):not(#content.site-main,#content.site-main *))`
	want := `<!-- a --><meta name="x" content="&amp;"><link rel="stylesheet" href="/k/a.css?v=2&amp;s=1"><link rel=icon href="/k/a.css"><style media="print">h1>b` + g + `{top:0;}</style><script>var s="<style>h1{}";</script><noscript><style>p` + g + `{top:0;}</style></noscript>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if HeadsShareStyle(head, "<style>h1{}</style>") || !HeadsShareStyle(head, "<title>x</title><style>\nh1>b{top:0}\n</style>") {
		t.Error("shared styles")
	}
}

// The site stylesheet of the current build, scoped: no rule for elements stays without a guard.
func TestScopeCSSSiteStylesheet(t *testing.T) {
	files, _ := filepath.Glob("../../web/web-builder/site/wb.*.css")
	if len(files) != 1 {
		t.Fatalf("site stylesheets: %v", files)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	const guard = ":where(.wb-page,.wb-page *)"
	var walk func(src string)
	n := 0
	walk = func(src string) {
		for _, it := range splitCSSItems(src) {
			text := strings.TrimSpace(it.text)
			if !it.block {
				continue
			}
			if strings.HasPrefix(text, "@") {
				if name, _ := atRuleName(text); name != "keyframes" && name != "property" && name != "font-face" {
					walk(it.body)
				}
				continue
			}
			for _, sel := range splitSelectors(text) {
				if n++; !strings.Contains(sel, guard) && sel != ":where(.wb-page)" {
					t.Errorf("no guard: %s", sel)
				}
			}
		}
	}
	walk(ScopeCSS(string(raw), CSSScope{Within: []string{".wb-page"}}))
	if n < 500 {
		t.Errorf("only %d selectors", n)
	}
}
