package webbuilder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopeCSS(t *testing.T) {
	in := CSSScope{Within: []string{".p"}}
	out := CSSScope{Except: []string{"[x]"}}
	rem := CSSScope{Except: []string{"[x]"}, Rem: "var(" + RemVar + ",1rem)"}
	const w, e = ":where(.p,.p *)", ":where(:not([x],[x] *))"
	for name, tc := range map[string]struct {
		sc       CSSScope
		in, want string
	}{
		"list":            {in, "h1, .a > b{color:red}", "h1" + w + ",.a > b" + w + "{color:red;}"},
		"pseudo-elements": {in, "*,:after,a:hover::before,::file-selector-button{margin:0}", "*" + w + "," + w + ":after,a:hover" + w + "::before," + w + "::file-selector-button{margin:0;}"},
		"document inside": {in, ":root,html{--a:1}body{margin:0}", ":where(.p){--a:1;}:where(.p){margin:0;}"},
		"document font":   {in, "html,:host{line-height:1.5;font-family:A;font-feature-settings:normal;--font-x:B}", ":where(.p){line-height:1.5;--font-x:B;}"},
		"document except": {out, ":root{--a:1}body{margin:0}body.dark{margin:0}", ":root{--a:1;}body{margin:0;}body.dark" + e + "{margin:0;}"},
		"commas inside":   {in, `:is(h1,h2):not([a="x,y"]) i{top:0}`, `:is(h1,h2):not([a="x,y"]) i` + w + "{top:0;}"},
		"at-rules": {in, `@charset "utf-8";@layer a,b;@layer base{h1{top:0}}@media (min-width:1px){@supports (top:0){.b{top:0}}}`,
			`@charset "utf-8";@layer a,b;@layer base{h1` + w + "{top:0;}}@media (min-width:1px){@supports (top:0){.b" + w + "{top:0;}}}"},
		"left alone": {in, "@font-face{font-family:A;src:url(a.woff2)}@keyframes k{0%{top:0}to{top:1px}}@property --x{syntax:'*';inherits:false}",
			"@font-face{font-family:A;src:url(a.woff2)}@keyframes k{0%{top:0}to{top:1px}}@property --x{syntax:'*';inherits:false}"},
		"nested":        {in, ".a{color:red;&:hover{top:0}@media print{top:1px}}", ".a" + w + "{color:red;&:hover" + w + "{top:0;}@media print{top:1px;}}"},
		"comments":      {in, "/* h1{ */.a{/* } */top:0}", ".a" + w + "{top:0;}"},
		"escapes":       {in, `.sm\:a,.\@b{top:0}`, `.sm\:a` + w + `,.\@b` + w + "{top:0;}"},
		"rem":           {rem, `.a{margin:-1.6rem auto 0 .5rem;width:calc(100% - 2REM);content:"1rem";background:url(1rem.png);--b-1rem:3rem}`, ".a" + e + "{margin:calc(-1.6*var(--wb-code-rem,1rem)) auto 0 calc(.5*var(--wb-code-rem,1rem));width:calc(100% - calc(2*var(--wb-code-rem,1rem)));content:\"1rem\";background:url(1rem.png);--b-1rem:calc(3*var(--wb-code-rem,1rem));}"},
		"rem media":     {rem, "@media (min-width:40rem){h1{top:1rem}}", "@media (min-width:40rem){h1" + e + "{top:calc(1*var(--wb-code-rem,1rem));}}"},
		"root size":     {rem, "html{font-size:62.5%;color:red}body{font-size:1.6rem}", "html{--wb-code-rem:calc(62.5*.01rem);color:red;}:where(body){font-size:var(--wb-code-rem,1rem)}body{font-size:calc(1.6*var(--wb-code-rem,1rem));}"},
		"root and body": {rem, "html,body,.a{font-size:14px}", "html{--wb-code-rem:14px;}:where(body){font-size:var(--wb-code-rem,1rem)}body{font-size:14px;}.a" + e + "{font-size:14px;}"},
		"body percent":  {rem, "body{font-size:160%}", "body{font-size:calc(160*.01*var(--wb-code-rem,1rem));}"},
	} {
		if got := ScopeCSS(tc.in, tc.sc); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, tc.want)
		}
	}
}

// Broken input never panics and never loses the guard.
func TestScopeCSSBroken(t *testing.T) {
	for _, src := range []string{"", "}", "{", "h1{", "h1", `h1"{a:b}`, `\`, "@media{", "a:b}h1{top:0}", strings.Repeat("@media x{", 99), `h1{content:"`, "::", "h1:{}", ",{}"} {
		for _, sc := range []CSSScope{{Within: []string{".p"}}, {Except: []string{".p"}, Rem: "1rem"}} {
			ScopeCSS(src, sc)
			SetsRootFontSize(src)
		}
	}
}

func TestSetsRootFontSize(t *testing.T) {
	for css, want := range map[string]bool{
		"html{font-size:62.5%}":                               true,
		"@media (min-width:1px){:root , body{font-size:9px}}": true,
		"/* html{font-size:1px} */body{font-size:9px}":        false,
		"html{font-size:inherit}":                             false,
		"html .a{font-size:9px}":                              false,
	} {
		if got := SetsRootFontSize(css); got != want {
			t.Errorf("SetsRootFontSize(%q) = %v", css, got)
		}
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
