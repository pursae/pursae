package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// The term screens of a product attribute show the attribute's stored name, not its slug.
func TestAdminTermsAttributeLabels(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSaveAttribute(ctx, &gooAttribute{Name: "Size", Slug: "size"}); err != nil {
		t.Fatal(err)
	}
	code, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_size&message=1")
	if code != http.StatusOK {
		t.Fatalf("pa_size screen: %d %.300s", code, body)
	}
	for _, want := range []string{`<h1 class="wp-heading-inline" translate="no">Size</h1>`, `<p>Size added.</p>`} {
		if !strings.Contains(body, want) {
			t.Errorf("pa_size screen lacks %q", want)
		}
	}
	if err := srv.gooSaveAttribute(ctx, &gooAttribute{Name: "Shoe size", Slug: "shoe-size"}); err != nil {
		t.Fatal(err)
	}
	code, body, _ = get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_shoe-size&message=1")
	if code != http.StatusOK {
		t.Fatalf("pa_shoe-size screen: %d %.300s", code, body)
	}
	for _, want := range []string{"Shoe size added.", "Add new Shoe size"} {
		if !strings.Contains(body, want) {
			t.Errorf("pa_shoe-size screen lacks %q", want)
		}
	}
	if strings.Contains(body, "shoe-size added.") {
		t.Error("pa_shoe-size screen shows the slug in the notice")
	}
}

// An attribute name is text: the notice shows it escaped, and the raw markup never reaches the page.
func TestAdminTermsAttributeLabelsEscaped(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSaveAttribute(ctx, &gooAttribute{Name: `Size <b data-x="1">`, Slug: "sz"}); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_sz&message=1")
	if !strings.Contains(body, `<p>Size &lt;b data-x=&#34;1&#34;&gt; added.</p>`) {
		t.Errorf("pa_sz notice is not escaped: %.400s", body)
	}
	if strings.Contains(body, `<b data-x="1">`) {
		t.Error("pa_sz screen contains the attribute name as markup")
	}
	if err := srv.gooSaveAttribute(ctx, &gooAttribute{Name: `Size <i data-x="2">`, Slug: "sq"}); err != nil {
		t.Fatal(err)
	}
	_, body, _ = get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_sq&message=1")
	if !strings.Contains(body, `<p>Size &lt;i data-x=&#34;2&#34;&gt; added.</p>`) {
		t.Errorf("pa_sq notice is not escaped: %.400s", body)
	}
	if strings.Contains(body, `<i data-x="2">`) {
		t.Error("pa_sq screen contains the attribute name as markup")
	}
}

// A pa_* name without an attribute row is not a taxonomy of the site.
func TestAdminTermsAttributeLabelsUnknown(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	code, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_size&message=1")
	if code != http.StatusBadRequest || body != "Invalid taxonomy." {
		t.Fatalf("pa_size without an attribute: %d %.100s", code, body)
	}
	if strings.Contains(body, "size") {
		t.Error("the refused screen mentions the request's taxonomy")
	}

	if err := srv.store.InsertTerm(ctx, &store.Term{Taxonomy: "category", Name: "News", Slug: "news"}); err != nil {
		t.Fatal(err)
	}
	terms, _, err := srv.store.QueryTerms(ctx, store.TermQuery{Taxonomy: "category", Search: "News"})
	if err != nil || len(terms) != 1 {
		t.Fatalf("category term: %v %v", terms, err)
	}
	catID := terms[0].ID

	if code, _, _ := get(t, c, base+"/wp-admin/term?taxonomy=pa_unknown&tag_ID="+itoa64(catID)+"&message=3"); code != http.StatusForbidden {
		t.Errorf("termEdit on an unknown pa_ name: %d", code)
	}
	_, editBody, _ := get(t, c, base+"/wp-admin/term?taxonomy=category&tag_ID="+itoa64(catID))
	code, _, _ = post(t, c, base+"/wp-admin/term", url.Values{"_wpnonce": {formNonce(t, editBody)}, "tag_ID": {itoa64(catID)},
		"taxonomy": {"pa_unknown"}, "name": {"News"}, "slug": {"news"}})
	if code != http.StatusForbidden {
		t.Errorf("termSave on an unknown pa_ name: %d", code)
	}
	code, _, _ = post(t, c, base+"/wp-admin/edit-tags", url.Values{"taxonomy": {"pa_unknown"}, "action": {"add-tag"}, "tag-name": {"Other"}})
	if code != http.StatusBadRequest {
		t.Errorf("termsAction on an unknown pa_ name: %d", code)
	}

	_, listBody, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=category")
	inline := attr(t, listBody, `id="_inline_edit" name="_inline_edit" value="([^"]+)"`)
	code, body, _ = post(t, c, base+"/wp-admin/admin-ajax", url.Values{"action": {"inline-save-tax"}, "_inline_edit": {inline},
		"taxonomy": {"pa_unknown"}, "tax_ID": {itoa64(catID)}, "name": {"Other"}, "slug": {"other"}})
	if code != http.StatusOK || body != "0" {
		t.Errorf("inlineSaveTax on an unknown pa_ name: %d %q", code, body)
	}
	code, body, _ = get(t, c, base+"/wp-admin/admin-ajax?action=ajax-tag-search&tax=pa_unknown&q=ab")
	if code != http.StatusOK || body != "0" {
		t.Errorf("tagSearchAjax on an unknown pa_ name: %d %q", code, body)
	}
}

// A stored attribute wins over an ACF-Go registration of the same name; a lone registration still
// supplies the labels and keeps its own capability.
func TestAdminTermsAttributeLabelsACFGoPrecedence(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSaveAttribute(ctx, &gooAttribute{Name: "Color", Slug: "color"}); err != nil {
		t.Fatal(err)
	}
	acfgoRegistry.Lock()
	acfgoRegistry.taxes["pa_color"] = &acfgoTaxonomyDef{Name: "pa_color", Labels: map[string]string{"name": "ACF colors", "singular_name": "ACF color"}}
	acfgoRegistry.taxes["pa_acf"] = &acfgoTaxonomyDef{Name: "pa_acf", Labels: map[string]string{"name": "ACF topics", "singular_name": "ACF topic"}}
	acfgoRegistry.Unlock()
	t.Cleanup(func() {
		acfgoRegistry.Lock()
		delete(acfgoRegistry.taxes, "pa_color")
		delete(acfgoRegistry.taxes, "pa_acf")
		acfgoRegistry.Unlock()
	})

	editor := hgSecondUser(t, srv, base, "eddie", "editor")
	_, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_color")
	if !strings.Contains(body, `<h1 class="wp-heading-inline" translate="no">Color</h1>`) {
		t.Error("the stored attribute does not win over the ACF-Go registration")
	}
	// The stored attribute keeps manage_product_terms: an editor manages the blog's categories but
	// not the store's attributes.
	if code, _, _ := get(t, editor, base+"/wp-admin/edit-tags?taxonomy=pa_color"); code != http.StatusForbidden {
		t.Errorf("editor opened pa_color terms: %d", code)
	}
	code, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_acf")
	if code != http.StatusOK || !strings.Contains(body, "ACF topics") {
		t.Errorf("ACF-Go only taxonomy: %d %.300s", code, body)
	}
	// A lone ACF-Go registration is not a product attribute: manage_categories applies.
	if code, _, _ := get(t, editor, base+"/wp-admin/edit-tags?taxonomy=pa_acf"); code != http.StatusOK {
		t.Errorf("editor lost the ACF-Go taxonomy: %d", code)
	}
	// A pa_ name whose attribute row cannot be read (and that ACF-Go does not register) keeps the
	// store's capability rather than falling back to the blog's.
	if got := srv.termsCap(ctx, "pa_unread"); got != "manage_product_terms" {
		t.Errorf("termsCap for an unread attribute: %s", got)
	}
	if got := srv.termsCap(ctx, "pa_acf"); got != "manage_categories" {
		t.Errorf("termsCap for an ACF-Go taxonomy: %s", got)
	}
}

// The attribute row is the only criterion: it is read while the plugin is off too.
func TestAdminTermsAttributeLabelsPluginOff(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	base := ts.URL
	if srv.gooOn() {
		t.Fatal("Pursae Commerce is active")
	}
	if _, err := srv.store.Pool.Exec(context.Background(), `INSERT INTO goo_attributes (name, slug) VALUES ('Size', 'size')`); err != nil {
		t.Fatal(err)
	}
	code, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_size&message=1")
	if code != http.StatusOK || !strings.Contains(body, `<p>Size added.</p>`) {
		t.Errorf("pa_size while the plugin is off: %d %.300s", code, body)
	}
	code, body, _ = get(t, c, base+"/wp-admin/edit-tags?taxonomy=pa_unknown&message=1")
	if code != http.StatusBadRequest || body != "Invalid taxonomy." {
		t.Errorf("pa_unknown while the plugin is off: %d %.100s", code, body)
	}
}

// The unaffected term screens keep their labels.
func TestAdminTermsCoreLabelsUnchanged(t *testing.T) {
	base, c, _ := gooSite(t)
	for _, tc := range []struct{ tax, want string }{{"category", "Categories"}, {"product_cat", "Product categories"}} {
		code, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy="+tc.tax)
		if code != http.StatusOK || !strings.Contains(body, `<h1 class="wp-heading-inline">`+tc.want+`</h1>`) {
			t.Errorf("%s screen: %d", tc.tax, code)
		}
	}
	if code, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=nosuchtax"); code != http.StatusBadRequest || body != "Invalid taxonomy." {
		t.Errorf("unknown taxonomy: %d %q", code, body)
	}
}
