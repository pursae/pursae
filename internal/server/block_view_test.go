package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

const blockViewContent = `<!-- wp:accordion {"autoclose":true} -->
<div role="group" class="wp-block-accordion"><!-- wp:accordion-item -->
<div class="wp-block-accordion-item"><!-- wp:accordion-heading {"title":"First"} -->
<h3 class="wp-block-accordion-heading has-icon has-icon-right"><button type="button" class="wp-block-accordion-heading__toggle"><span class="wp-block-accordion-heading__toggle-title">First</span><span class="wp-block-accordion-heading__toggle-icon" aria-hidden="true">+</span></button></h3>
<!-- /wp:accordion-heading -->

<!-- wp:accordion-panel -->
<div role="region" class="wp-block-accordion-panel"><!-- wp:paragraph -->
<p id="inside">First answer</p>
<!-- /wp:paragraph --></div>
<!-- /wp:accordion-panel --></div>
<!-- /wp:accordion-item -->

<!-- wp:accordion-item {"openByDefault":true} -->
<div class="wp-block-accordion-item is-open"><!-- wp:accordion-heading {"title":"Second"} -->
<h3 class="wp-block-accordion-heading has-icon has-icon-right"><button type="button" class="wp-block-accordion-heading__toggle"><span class="wp-block-accordion-heading__toggle-title">Second</span><span class="wp-block-accordion-heading__toggle-icon" aria-hidden="true">+</span></button></h3>
<!-- /wp:accordion-heading -->

<!-- wp:accordion-panel -->
<div role="region" class="wp-block-accordion-panel"><!-- wp:paragraph -->
<p>Second answer</p>
<!-- /wp:paragraph --></div>
<!-- /wp:accordion-panel --></div>
<!-- /wp:accordion-item --></div>
<!-- /wp:accordion -->

<!-- wp:tabs {"activeTabIndex":1} -->
<div class="wp-block-tabs"><!-- wp:tab-list -->
<div role="tablist" class="wp-block-tab-list"><button type="button" role="tab">One</button><button type="button" role="tab">Two</button></div>
<!-- /wp:tab-list -->

<!-- wp:tab-panels -->
<div class="wp-block-tab-panels"><!-- wp:tab-panel {"label":"One"} -->
<section role="tabpanel" tabindex="0" class="wp-block-tab-panel" id="own-anchor"><!-- wp:tabs -->
<div class="wp-block-tabs"><!-- wp:tab-list -->
<div role="tablist" class="wp-block-tab-list"><button type="button" role="tab">Inner</button></div>
<!-- /wp:tab-list -->

<!-- wp:tab-panels -->
<div class="wp-block-tab-panels"><!-- wp:tab-panel {"label":"Inner"} -->
<section role="tabpanel" tabindex="0" class="wp-block-tab-panel"><!-- wp:paragraph --><p>Inner text</p><!-- /wp:paragraph --></section>
<!-- /wp:tab-panel --></div>
<!-- /wp:tab-panels --></div>
<!-- /wp:tabs --></section>
<!-- /wp:tab-panel -->

<!-- wp:tab-panel {"label":"Two"} -->
<section role="tabpanel" tabindex="0" class="wp-block-tab-panel"><!-- wp:paragraph --><p>Text two</p><!-- /wp:paragraph --></section>
<!-- /wp:tab-panel --></div>
<!-- /wp:tab-panels --></div>
<!-- /wp:tabs -->

<!-- wp:image {"lightbox":{"enabled":true},"sizeSlug":"large","linkDestination":"none"} -->
<figure class="wp-block-image size-large"><img src="/wp-includes/images/w-logo-blue.png" alt="A &quot;logo&quot;"/><figcaption class="wp-element-caption">See <a href="/x">x</a></figcaption></figure>
<!-- /wp:image -->

<!-- wp:image {"sizeSlug":"large","linkDestination":"none"} -->
<figure class="wp-block-image size-large"><img src="/wp-includes/images/rss.png" alt=""/></figure>
<!-- /wp:image -->`

// Accordion, Tabs and "Enlarge on click" work on the site.
func TestBlockViews(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	raw, _ := json.Marshal(map[string]any{"title": "Views", "status": "publish", "content": blockViewContent})
	code, body := restSend(t, c, ts.URL, http.MethodPost, "/wp-json/wp/v2/posts", string(raw))
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, body)
	}
	var post struct {
		Link    string
		Content struct{ Rendered string }
	}
	if err := json.Unmarshal([]byte(body), &post); err != nil {
		t.Fatal(err)
	}
	_, page, _ := get(t, c, post.Link)
	for _, want := range []string{
		` data-autoclose="1">`,
		`class="wp-block-accordion-heading__toggle" id="accordion-item-1" aria-controls="accordion-item-1-panel" aria-expanded="false">`,
		` id="accordion-item-1-panel" aria-labelledby="accordion-item-1" hidden="until-found">`,
		`id="accordion-item-2" aria-controls="accordion-item-2-panel" aria-expanded="true">`,
		`id="accordion-item-2-panel" aria-labelledby="accordion-item-2">`,
		`<button type="button" role="tab" id="tabs-2-tab-1" aria-controls="own-anchor" aria-selected="false" tabindex="-1">One</button>`,
		`<button type="button" role="tab" id="tabs-2-tab-2" aria-controls="tabs-2-panel-2" aria-selected="true">Two</button>`,
		`id="own-anchor" aria-labelledby="tabs-2-tab-1" hidden>`,
		`id="tabs-2-panel-2" aria-labelledby="tabs-2-tab-2">`,
		`id="tabs-1-tab-1" aria-controls="tabs-1-panel-1" aria-selected="true">Inner</button>`,
		`id="tabs-1-panel-1" aria-labelledby="tabs-1-tab-1">`,
		`<button class="lightbox-trigger" type="button" aria-haspopup="dialog" aria-label="Enlarge: A &#34;logo&#34;">`,
		`<noscript><style>.wp-block-accordion-panel[hidden]`, `src="/wp-includes/js/wpgo-blocks.js?ver=`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if n := len(regexp.MustCompile(`<figure[^>]*wp-lightbox-container`).FindAllString(page, -1)); n != 1 || strings.Count(page, "lightbox-trigger\"") != 1 {
		t.Errorf("%d images enlarge, want 1", n)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		if seen[m[1]] {
			t.Errorf("the id %s is on the page twice", m[1])
		}
		seen[m[1]] = true
	}
	if t.Failed() {
		if i := strings.Index(page, "wp-block-accordion\""); i > 0 {
			t.Log(page[max(0, i-200):min(len(page), i+6000)])
		}
	}
	// Feeds and REST clients have no script: the text stays open.
	_, feed, _ := get(t, c, ts.URL+"/feed/")
	for where, got := range map[string]string{"REST": post.Content.Rendered, "feed": feed} {
		if !strings.Contains(got, "First answer") || strings.Contains(got, "until-found") || strings.Contains(got, "lightbox-trigger") {
			t.Errorf("%s: %s", where, got)
		}
	}
	if _, home, _ := get(t, c, ts.URL+"/?p=1"); strings.Contains(home, "wpgo-blocks.js") {
		t.Error("the script is on a page without these blocks")
	}
	if code, js, _ := get(t, c, ts.URL+"/wp-includes/js/wpgo-blocks.js"); code != http.StatusOK || !strings.Contains(js, "wp-lightbox-container") {
		t.Errorf("script: %d", code)
	}
}

// The comment form's block classes are on #respond, the element "Reply" moves.
func TestCommentFormBlockWrapper(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	_, _, loc := get(t, c, ts.URL+"/?p=1")
	_, page, _ := get(t, c, loc)
	m := regexp.MustCompile(`<div id="respond" class="([^"]*)"`).FindStringSubmatch(page)
	if m == nil || !strings.Contains(" "+m[1]+" ", " comment-respond ") || !strings.Contains(m[1], "wp-block-post-comments-form") {
		t.Fatalf("#respond has the classes %v", m)
	}
	if n := len(regexp.MustCompile(`<div[^>]*comment-respond`).FindAllString(page, -1)); n != 1 {
		t.Errorf("%d elements are the form's wrapper, want 1", n)
	}
}
