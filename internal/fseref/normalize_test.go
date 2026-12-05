package fseref

import (
	"strings"
	"testing"
)

func TestNormalizeHTMLEquivalent(t *testing.T) {
	for _, tc := range []struct{ a, b string }{
		// Attribute order, class order and duplicates, quoting.
		{`<div class="b a a" id=x>t</div>`, `<div id="x" class="a b">t</div>`},
		// Style declarations: spacing and the trailing semicolon.
		{`<p style="color: red ; margin:0 !important;">x</p>`, `<p style="color:red;margin:0!important">x</p>`},
		// Indentation between tags, comments, void elements.
		{"<ul>\n\t<li>a</li>\n\t<!-- c -->\n\t<li>b<br/></li>\n</ul>", `<ul><li>a</li><li>b<br></li></ul>`},
		// Whitespace runs inside text.
		{"<p>a \n  b</p>", "<p>a b</p>"},
		// Entities.
		{`<p>a &amp; b &#8211; c</p>`, `<p>a &amp; b – c</p>`},
	} {
		na, err := NormalizeHTML(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		nb, err := NormalizeHTML(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		if na != nb {
			t.Errorf("%q and %q should be equal:\n%s\n---\n%s", tc.a, tc.b, na, nb)
		}
	}
}

func TestNormalizeHTMLDifferent(t *testing.T) {
	for _, tc := range []struct{ a, b string }{
		{`<div class="wp-container-core-group-is-layout-1">x</div>`, `<div class="wp-container-core-group-is-layout-2">x</div>`},
		{`<p>Hello</p>`, `<p>Hello!</p>`},
		{`<p><a href="/a">x</a></p>`, `<p><a href="/b">x</a></p>`},
		{`<div><p>x</p></div>`, `<div><span>x</span></div>`},
		{`<p style="color:red;margin:0">x</p>`, `<p style="margin:0;color:red">x</p>`}, // declaration order kept
		{"<pre>a  b</pre>", "<pre>a b</pre>"},                                          // pre keeps whitespace
	} {
		na, _ := NormalizeHTML(tc.a)
		nb, _ := NormalizeHTML(tc.b)
		if na == nb {
			t.Errorf("%q and %q should differ", tc.a, tc.b)
		}
	}
}

func TestNormalizeCSS(t *testing.T) {
	got := NormalizeCSS(`/* c */ :root { --wp--preset--color--Base : #fff ; }
.a > .b ,  .c+.d { margin : 0 auto ;  color:red!important }
@media (min-width: 600px) { .x { gap: 1rem 2rem; } .empty{} }
.empty {  }
@charset "utf-8";`)
	want := `:root{--wp--preset--color--Base:#fff}
.a>.b,.c+.d{margin:0 auto;color:red !important}
@media (min-width: 600px){
  .x{gap:1rem 2rem}
}
@charset "utf-8";
`
	if got != want {
		t.Errorf("NormalizeCSS:\n%s\nwant:\n%s", got, want)
	}
	// Strings and parentheses keep their semicolons and braces.
	css := `ul{list-style-type:"\2713;{"}.u{background:url(data:image/svg+xml;base64,AAA)}`
	if n := NormalizeCSS(css); strings.Count(n, "\n") != 2 {
		t.Errorf("rules in quotes/parentheses split wrongly:\n%s", n)
	}
}

func TestDiff(t *testing.T) {
	if d := Diff("a\nb\n", "a\nb\n", 0); d != "" {
		t.Errorf("equal texts: %q", d)
	}
	d := Diff("1\n2\n3\n4\n5\n6\n7\n8\n", "1\n2\n3\n4\nX\n6\n7\n8\n", 0)
	want := "  3\n  4\n- 5\n+ X\n  6\n  7"
	if d != want {
		t.Errorf("Diff:\n%s\nwant:\n%s", d, want)
	}
	far := Diff("a\nb\nc\nd\ne\nf\ng\nh\ni\n", "A\nb\nc\nd\ne\nf\ng\nh\nI\n", 0)
	if !strings.Contains(far, "…") || !strings.HasPrefix(far, "- a\n+ A") {
		t.Errorf("separate hunks:\n%s", far)
	}
}
