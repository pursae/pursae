package server

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"wpgo/internal/store"
)

func TestApplyPatternOverrides(t *testing.T) {
	content := `<!-- wp:group --><div class="wp-block-group"><!-- wp:heading {"metadata":{"name":"Title","bindings":{"__default":{"source":"core/pattern-overrides"}}}} -->
<h2 class="wp-block-heading">ORIGINALTEXT</h2>
<!-- /wp:heading -->
<!-- wp:paragraph {"metadata":{"name":"Fixed"}} --><p>KEEP</p><!-- /wp:paragraph -->
<!-- wp:button {"metadata":{"name":"Cta","bindings":{"text":{"source":"core/pattern-overrides"},"url":{"source":"core/pattern-overrides"}}}} --><div class="wp-block-button"><a class="wp-block-button__link" href="https://old.test/">Old</a></div><!-- /wp:button -->
<!-- wp:image {"metadata":{"name":"Pic","bindings":{"__default":{"source":"core/pattern-overrides"}}}} --><figure class="wp-block-image"><img src="https://old.test/a.jpg" alt=""/></figure><!-- /wp:image --></div><!-- /wp:group -->`
	ov := map[string]any{
		"Title": map[string]any{"content": "OVERRIDDEN <script>x()</script><em>ok</em>"},
		"Fixed": map[string]any{"content": "NOT BOUND"},
		"Cta":   map[string]any{"text": "Buy", "url": "javascript:alert(1)"},
		"Pic":   map[string]any{"url": "https://new.test/b.jpg?a=1&b=2", "alt": `Say "hi"`},
	}
	got := applyPatternOverrides(content, ov)
	for _, want := range []string{`<h2 class="wp-block-heading">OVERRIDDEN <em>ok</em></h2>`, `<p>KEEP</p>`, `>Buy</a>`, `href=""`,
		`src="https://new.test/b.jpg?a=1&amp;b=2"`, `alt="Say &#34;hi&#34;"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "ORIGINALTEXT") || strings.Contains(got, "NOT BOUND") || strings.Contains(got, "<script") {
		t.Errorf("overrides not applied as bound:\n%s", got)
	}
	if applyPatternOverrides(content, nil) != content {
		t.Error("no overrides changed the content")
	}
}

// The old text goes completely, whatever letters it holds: "İ" is shorter in lower case and "Ⱥ" longer, so a
// position found in a lower-cased copy left pieces of the text behind, or pointed past its end.
func TestSetFirstTagInner(t *testing.T) {
	for _, tc := range []struct {
		in   string
		tags []string
		want string
	}{
		{"<p>İstanbul ofisimiz</p>", []string{"p"}, "<p>NEW</p>"},
		{"\n<h2 class=\"a\">İLETİŞİM BİLGİLERİ</h2>\n", []string{"h1", "h2"}, "\n<h2 class=\"a\">NEW</h2>\n"},
		{"<p>" + strings.Repeat("Ⱥ", 12) + "</p>", []string{"p"}, "<p>NEW</p>"},
		{"<P>Old</P >", []string{"p"}, "<P>NEW</P >"},
		{`<div><a href="/"><abbr>İK</abbr> Old</a></div>`, []string{"a", "button"}, `<div><a href="/">NEW</a></div>`},
		{"<p>never closed", []string{"p"}, "<p>never closed"},
		{"<p>a</pre>", []string{"p"}, "<p>a</pre>"},
	} {
		if got := setFirstTagInner(tc.in, tc.tags, "NEW"); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
		}
	}
}

// A synced pattern instance with overrides shows its own text on the site.
func TestPatternOverridesOnSite(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	pat := &store.Post{Type: "wp_block", Status: "publish", Title: "Card", Slug: "card", AuthorID: 1,
		Content: `<!-- wp:heading {"metadata":{"name":"Title","bindings":{"__default":{"source":"core/pattern-overrides"}}}} --><h2 class="wp-block-heading">ORIGINALTEXT</h2><!-- /wp:heading -->`}
	if err := srv.store.InsertPost(ctx, pat); err != nil {
		t.Fatal(err)
	}
	page := &store.Post{Type: "page", Status: "publish", Title: "Team", Slug: "team-po", AuthorID: 1,
		Content: fmt.Sprintf(`<!-- wp:block {"ref":%d,"content":{"Title":{"content":"OVERRIDDENTEXT"}}} /--><!-- wp:block {"ref":%d} /-->`, pat.ID, pat.ID)}
	if err := srv.store.InsertPost(ctx, page); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, c, ts.URL+"/team-po/")
	if !strings.Contains(body, "OVERRIDDENTEXT") || !strings.Contains(body, "ORIGINALTEXT") {
		t.Fatalf("override instance and plain instance not both shown")
	}
}
