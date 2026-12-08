package server

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// Web Builder slots follow Memberships for a non-member: a restricted post's excerpt is the
// restriction message (Show excerpts off), and a raw post.content slot still resolves the
// members-only shortcodes; the preview context's DynPost excerpt follows the same rule.
func TestWBSlotsMemberships(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	restricted := &store.Post{Type: "post", Title: "Paid B", Status: "publish", AuthorID: 1, Content: "<p>VFC4-SECRET-B-8812 paid body text</p>", Meta: map[string]any{}}
	open := &store.Post{Type: "post", Title: "Open C", Status: "publish", AuthorID: 1, Content: "<p>Open words [goocommerce_members_only]MEMBERS-ONLY-SC-77[/goocommerce_members_only] tail</p>", Meta: map[string]any{}}
	for _, p := range []*store.Post{restricted, open} {
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	plan := &gooMembershipPlan{Name: "Paid", AccessMethod: "manual", AccessLength: "unlimited", Rules: gmemRules{ContentPostIDs: []int64{restricted.ID}}}
	if err := srv.gmemSavePlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	gxaOn(t, srv, gmemKey, true)
	gxaSetExt(t, srv, gmemKey, map[string]any{"show_excerpts": false})

	env := &wbSlotEnv{s: srv, ctx: ctx, v: &siteView{}}
	excerpt := func(p *store.Post) string {
		return wbExec(t, `<p data-wb-slot="post.excerpt" data-wb-words="20"></p>`, &wbSlotResolver{env: env, post: &wbSlotPost{p: p}})
	}
	if out := excerpt(open); !strings.Contains(out, "Open words") {
		t.Fatalf("control: open post excerpt: %s", out)
	}
	if out := excerpt(restricted); strings.Contains(out, "VFC4-SECRET") {
		t.Errorf("post.excerpt prints a restricted post's text: %s", out)
	}
	raw := wbExec(t, `<div data-wb-slot="post.content" data-wb-raw=""></div>`, &wbSlotResolver{env: env, post: &wbSlotPost{p: open}})
	if !strings.Contains(raw, "Open words") || strings.Contains(raw, "MEMBERS-ONLY-SC-77") {
		t.Errorf("raw post.content: members-only shortcode text printed or content missing: %s", raw)
	}
	if dp := srv.wbDynPost(ctx, nil, &postView{Post: restricted}, srv.links(ctx)); strings.Contains(dp.Excerpt, "VFC4-SECRET") {
		t.Errorf("preview context excerpt of a restricted post: %q", dp.Excerpt)
	}
	if dp := srv.wbDynPost(ctx, nil, &postView{Post: open}, srv.links(ctx)); !strings.Contains(dp.Excerpt, "Open words") {
		t.Errorf("control: preview context excerpt of an open post: %q", dp.Excerpt)
	}
}

// The public form endpoint refuses the form of a page Memberships restricts, as it refuses a
// password-protected page's: a non-member's (stale) anonymous token answers 404.
func TestWebBuilderFormMembershipsRestricted(t *testing.T) {
	w := wbformStart(t)
	ctx := context.Background()
	_, body, _ := get(t, w.user, w.base+"/wp-admin/plugin-install?tab=pursae")
	m := regexp.MustCompile(`href="(/wp-admin/plugins\?action=activate&amp;plugin=goocommerce[^"]*)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no Activate link for Pursae Commerce")
	}
	get(t, w.user, w.base+html.UnescapeString(m[1]))
	if !w.srv.gooOn() {
		t.Fatal("Pursae Commerce is off")
	}
	open := wbformPage(t, w.srv, "Open", "publish")
	plan := &gooMembershipPlan{Name: "Members", AccessMethod: "manual", AccessLength: "unlimited", Rules: gmemRules{ContentPostIDs: []int64{w.page.ID}}}
	if err := w.srv.gmemSavePlan(ctx, plan); err != nil {
		t.Fatal(err)
	}
	gxaOn(t, w.srv, gmemKey, true)
	if code, out, _ := w.submit(t, nil, open.ID, wbfNewsletter, url.Values{"email": {"o@example.test"}}, true); code != http.StatusOK {
		t.Fatalf("control: open page form: %d %v", code, out)
	}
	if code, out, _ := w.submit(t, nil, w.page.ID, wbfNewsletter, url.Values{"email": {"x@example.test"}}, true); code != http.StatusNotFound {
		t.Errorf("non-member submitted to a restricted page's form: %d %v", code, out)
	}
	if code, out, _ := w.submit(t, w.user, w.page.ID, wbfNewsletter, url.Values{"email": {"a@example.test"}}, true); code != http.StatusOK {
		t.Errorf("control: the administrator's submission: %d %v", code, out)
	}
}
