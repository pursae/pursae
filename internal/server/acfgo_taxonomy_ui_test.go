package server

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// formAsSent reads what a browser would send for a form of a page: every field that has a name, boxes and
// radios only when they are ticked. ticked names the boxes to leave out ("-show_ui").
func formAsSent(t *testing.T, body, start string, untick ...string) url.Values {
	t.Helper()
	i := strings.Index(body, start)
	if i < 0 {
		t.Fatalf("no %s on the page", start)
	}
	part := body[i:]
	if j := strings.Index(part, "</form>"); j > 0 {
		part = part[:j]
	}
	attrRe := func(tag, name string) (string, bool) {
		m := regexp.MustCompile(`\s` + name + `="([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			return "", false
		}
		return html.UnescapeString(m[1]), true
	}
	out := url.Values{}
	for _, tag := range regexp.MustCompile(`<(?:input|textarea)\b[^>]*>`).FindAllString(part, -1) {
		name, ok := attrRe(tag, "name")
		if !ok || name == "" || slices.Contains(untick, name) && strings.Contains(tag, "checkbox") {
			continue
		}
		typ, _ := attrRe(tag, "type")
		if (typ == "checkbox" || typ == "radio") && !strings.Contains(tag, "checked") || typ == "submit" || typ == "file" {
			continue
		}
		v, ok := attrRe(tag, "value")
		if !ok && typ == "checkbox" {
			v = "on"
		}
		out.Add(name, v)
	}
	return out
}

// acfgoTaxSetup makes the type Albums with the taxonomies Genres (a tree) and Moods (flat) through the real forms.
func acfgoTaxSetup(t *testing.T) (base string, c *http.Client, srv *Server) {
	t.Helper()
	ts, c, srv := testServerBuilderOff(t)
	base = ts.URL
	installAndLogin(t, ts, c)
	acfgoActivate(t, c, base)
	make := func(screen string, set url.Values) {
		_, body, _ := get(t, c, base+"/wp-admin/"+screen)
		form := formAsSent(t, body, `class="acf-type-form"`)
		for k, v := range set {
			form[k] = v
		}
		if code, out, _ := post(t, c, base+"/wp-admin/"+screen, form); code != http.StatusFound {
			t.Fatalf("%s: %d %s", screen, code, out)
		}
	}
	make("acf-post-type", url.Values{"plural_label": {"Albums"}, "singular_label": {"Album"}, "slug": {"album"}, "supports[]": {"title", "editor"}})
	make("acf-taxonomy", url.Values{"plural_label": {"Genres"}, "singular_label": {"Genre"}, "slug": {"genre"}, "hierarchical": {"1"}, "show_admin_column": {"1"}, "object_type[]": {"album", "post"}})
	make("acf-taxonomy", url.Values{"plural_label": {"Moods"}, "singular_label": {"Mood"}, "slug": {"mood"}, "show_admin_column": {"1"}, "object_type[]": {"album"}})
	return base, c, srv
}

func acfgoNewTerm(t *testing.T, srv *Server, tax, name, slug string, parent int64) *store.Term {
	t.Helper()
	tm := &store.Term{Taxonomy: tax, Name: name, Slug: slug, ParentID: parent}
	if err := srv.store.InsertTerm(context.Background(), tm); err != nil {
		t.Fatal(err)
	}
	return tm
}

func acfgoTermNames(t *testing.T, srv *Server, post int64, tax string) string {
	t.Helper()
	m, err := srv.store.TermsForPosts(context.Background(), []int64{post}, tax)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tm := range m[post] {
		names = append(names, tm.Name)
	}
	slices.Sort(names)
	return strings.Join(names, ",")
}

// A content type saved with the form's own defaults gets its menu; the two boxes switch it off.
func TestACFGoTypeFormMenu(t *testing.T) {
	base, c, srv := acfgoTaxSetup(t)
	ctx := context.Background()
	menu := func() string { _, body, _ := get(t, c, base+"/wp-admin/"); return body }
	body := menu()
	for _, want := range []string{`href="/wp-admin/edit?post_type=album"`, `edit-tags?taxonomy=genre&amp;post_type=album`, `edit-tags?taxonomy=mood&amp;post_type=album`, `edit-tags?taxonomy=genre"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the menu lacks %s", want)
		}
	}
	id := srv.acfgoItems(ctx, acfgoPostType, false)[0].ID
	edit := base + "/wp-admin/acf-post-type?post=" + itoa64(id)
	save := func(untick ...string) {
		_, body, _ := get(t, c, edit)
		if code, out, _ := post(t, c, edit, formAsSent(t, body, `class="acf-type-form"`, untick...)); code != http.StatusFound {
			t.Fatalf("save: %d %s", code, out)
		}
	}
	save("show_in_menu")
	if strings.Contains(menu(), `href="/wp-admin/edit?post_type=album"`) {
		t.Error("Show In Admin Menu is off, the menu is there")
	}
	if pt := srv.acfgoPostTypes(ctx)[0]; !pt.ShowUI || pt.ShowInMenu {
		t.Errorf("show_ui %v, show_in_menu %v", pt.ShowUI, pt.ShowInMenu)
	}
	// Both off on purpose stay off (an item of the new form is not repaired).
	save("show_in_menu", "show_ui")
	if pt := srv.acfgoPostTypes(ctx)[0]; pt.ShowUI || pt.ShowInMenu {
		t.Errorf("switched off, but show_ui %v, show_in_menu %v", pt.ShowUI, pt.ShowInMenu)
	}
	// What the form of 0.8.9 stored: both off without anyone asking.
	d := srv.acfgoItems(ctx, acfgoPostType, false)[0].Data
	d["rewrite"] = map[string]any{"slug": "", "with_front": "1"}
	if err := srv.acfgoSaveObject(ctx, acfgoPostType, d); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(menu(), `href="/wp-admin/edit?post_type=album"`) {
		t.Error("a type saved by 0.8.9 still has no menu")
	}
}

// The terms of a custom taxonomy are chosen in the classic editor, Quick Edit and Bulk Edit, and shown in the list.
func TestACFGoTaxonomyBoxes(t *testing.T) {
	base, c, srv := acfgoTaxSetup(t)
	ctx := context.Background()
	jazz := acfgoNewTerm(t, srv, "genre", "Jazz", "jazz", 0)
	bebop := acfgoNewTerm(t, srv, "genre", "Bebop", "bebop", jazz.ID)
	rock := acfgoNewTerm(t, srv, "genre", "Rock", "rock", 0)
	p := &store.Post{Type: "album", Title: "Kind of Blue", Slug: "kind-of-blue", Status: "publish", AuthorID: 1, Content: "x"}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{"native_classic_editor": true, "classic-editor-replace": "classic"}); err != nil {
		t.Fatal(err)
	}
	edit := base + "/wp-admin/post?post=" + itoa64(p.ID) + "&action=edit&classic-editor"
	_, body, _ := get(t, c, edit)
	for _, want := range []string{`id="genrediv" class="postbox`, `id="tagsdiv-mood" class="postbox`, `name="tax_input[mood]"`, `name="genrediv-hide"`, `>Genres</h2>`} {
		if !strings.Contains(body, want) {
			t.Errorf("classic editor lacks %s", want)
		}
	}
	for _, not := range []string{`id="categorydiv"`, `id="pageparentdiv"`} { // the type has neither categories nor parents
		if strings.Contains(body, not) {
			t.Errorf("classic editor of an album has %s", not)
		}
	}
	form := formAsSent(t, body, `<form name="post"`)
	form["tax_input[genre][]"] = []string{"0", itoa64(bebop.ID)}
	form.Set("tax_input[mood]", "Calm, Blue")
	form.Set("save", "Update")
	if code, out, _ := post(t, c, base+"/wp-admin/post", form); code != http.StatusFound {
		t.Fatalf("save: %d %.300s", code, out)
	}
	if g, m := acfgoTermNames(t, srv, p.ID, "genre"), acfgoTermNames(t, srv, p.ID, "mood"); g != "Bebop" || m != "Blue,Calm" {
		t.Fatalf("saved genre %q, mood %q", g, m)
	}
	_, body, _ = get(t, c, edit)
	if !regexp.MustCompile(`id="in-genre-`+itoa64(bebop.ID)+`" checked="checked"`).MatchString(body) || !strings.Contains(body, `value="Blue, Calm"`) {
		t.Error("the boxes do not show the saved terms")
	}
	// A form without the boxes keeps the terms.
	form = formAsSent(t, body, `<form name="post"`)
	form.Del("tax_input[genre][]")
	form.Del("tax_input[mood]")
	form.Set("save", "Update")
	post(t, c, base+"/wp-admin/post", form)
	if g, m := acfgoTermNames(t, srv, p.ID, "genre"), acfgoTermNames(t, srv, p.ID, "mood"); g != "Bebop" || m != "Blue,Calm" {
		t.Errorf("terms lost without the boxes: %q %q", g, m)
	}

	// The list: columns, Quick Edit values and fields, the filter behind the links.
	_, body, _ = get(t, c, base+"/wp-admin/edit?post_type=album")
	for _, want := range []string{`id="taxonomy-genre" class="manage-column column-taxonomy-genre"`, `href="/wp-admin/edit?post_type=album&amp;genre=bebop" translate="no">Bebop</a>`,
		`<div class="post_category" id="genre_` + itoa64(p.ID) + `" translate="no">` + itoa64(bebop.ID) + `</div>`, `<div class="tags_input" id="mood_` + itoa64(p.ID) + `" translate="no">Blue, Calm</div>`,
		`<ul class="cat-checklist genre-checklist">`, `class="tax_input_mood"`} {
		if !strings.Contains(body, want) {
			t.Errorf("list lacks %s", want)
		}
	}
	if strings.Contains(body, `name="tax_input[post_tag]"`) {
		t.Error("Quick Edit offers Tags for a type without them")
	}
	if _, body, _ := get(t, c, base+"/wp-admin/edit?post_type=album&genre=rock"); strings.Contains(body, "Kind of Blue") {
		t.Error("the genre filter shows an album of another genre")
	}
	if _, body, _ := get(t, c, base+"/wp-admin/edit?post_type=album&genre=bebop"); !strings.Contains(body, "Kind of Blue") {
		t.Error("the genre filter hides its album")
	}
	nonce := attr(t, body, `name="_inline_edit" value="([^"]+)"`)
	code, row, _ := post(t, c, base+"/wp-admin/admin-ajax", url.Values{"action": {"inline-save"}, "_inline_edit": {nonce}, "post_ID": {itoa64(p.ID)}, "post_type": {"album"},
		"post_title": {"Kind of Blue"}, "post_name": {"kind-of-blue"}, "_status": {"publish"}, "tax_input[genre][]": {"0", itoa64(rock.ID)}, "tax_input[mood]": {"Blue"}})
	if code != http.StatusOK || !strings.Contains(row, ">Rock</a>") || strings.Contains(row, ">Bebop</a>") || strings.Count(row, "<td") != strings.Count(body[strings.Index(body, `<tr id="post-`):strings.Index(body, "</tbody>")], "<td") {
		t.Errorf("Quick Edit row: %d %s", code, row)
	}
	if g, m := acfgoTermNames(t, srv, p.ID, "genre"), acfgoTermNames(t, srv, p.ID, "mood"); g != "Rock" || m != "Blue" {
		t.Errorf("Quick Edit saved genre %q, mood %q", g, m)
	}
	// Bulk Edit adds.
	bulk := url.Values{"post_type": {"album"}, "bulk_edit": {"Update"}, "action": {"edit"}, "post[]": {itoa64(p.ID)}, "_wpnonce": {attr(t, body, `name="_wpnonce" value="([^"]+)"`)},
		"tax_input[genre][]": {"0", itoa64(jazz.ID)}, "tax_input[mood]": {"Late"}, "_status": {"-1"}}
	if code, _, loc := get(t, c, base+"/wp-admin/edit?"+bulk.Encode()); code != http.StatusFound || !strings.Contains(loc, "updated=1") {
		t.Fatalf("bulk edit: %d %s", code, loc)
	}
	if g, m := acfgoTermNames(t, srv, p.ID, "genre"), acfgoTermNames(t, srv, p.ID, "mood"); g != "Jazz,Rock" || m != "Blue,Late" {
		t.Errorf("Bulk Edit saved genre %q, mood %q", g, m)
	}
	// Posts have the box of Genres beside their own.
	pid := editorPost(t, c, base, "post", "News", "x", url.Values{"tax_input[genre][]": {"0", itoa64(jazz.ID)}})
	_, body, _ = get(t, c, base+"/wp-admin/post?post="+pid+"&action=edit&classic-editor")
	if !strings.Contains(body, `id="genrediv"`) || !strings.Contains(body, `id="categorydiv"`) || strings.Contains(body, `id="tagsdiv-mood"`) ||
		!strings.Contains(body, `id="in-genre-`+itoa64(jazz.ID)+`" checked="checked"`) {
		t.Error("the post editor's taxonomy boxes")
	}
}

// The block editor's panels work over REST: the taxonomy, its terms, and the posts' fields.
func TestACFGoTaxonomyREST(t *testing.T) {
	base, c, srv := acfgoTaxSetup(t)
	code, body := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/genre", `{"name":"Jazz"}`)
	var term struct {
		ID, Parent int64
		Taxonomy   string
	}
	_ = json.Unmarshal([]byte(body), &term)
	if code != http.StatusCreated || term.Taxonomy != "genre" {
		t.Fatalf("create term: %d %s", code, body)
	}
	jazz := term.ID
	code, body = restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/genre", `{"name":"Bebop","parent":`+itoa64(jazz)+`}`)
	_ = json.Unmarshal([]byte(body), &term)
	if code != http.StatusCreated || term.Parent != jazz {
		t.Fatalf("create child term: %d %s", code, body)
	}
	bebop := term.ID
	if code, body := restGet(t, c, base, "/wp-json/wp/v2/genre?parent="+itoa64(jazz)); code != http.StatusOK || strings.Contains(body, `"name":"Jazz"`) || !strings.Contains(body, "Bebop") {
		t.Errorf("children: %d %s", code, body)
	}
	if code, body := restGet(t, c, base, "/wp-json/wp/v2/categories/"+itoa64(jazz)); code != http.StatusNotFound {
		t.Errorf("a genre answers as a category: %d %s", code, body)
	}
	_, body = restGet(t, c, base, "/wp-json/wp/v2/taxonomies/genre?context=edit")
	var tax struct {
		RestBase   string `json:"rest_base"`
		Types      []string
		Labels     map[string]string
		Visibility map[string]bool
	}
	if err := json.Unmarshal([]byte(body), &tax); err != nil || tax.RestBase != "genre" || strings.Join(tax.Types, ",") != "post,album" || !tax.Visibility["show_ui"] || tax.Labels["add_new_item"] != "Add New Genre" {
		t.Errorf("taxonomy: %s", body)
	}
	for typ, want := range map[string]string{"album": `"taxonomies":["genre","mood"]`, "post": `"taxonomies":["category","post_tag","genre"]`, "page": `"taxonomies":[]`} {
		if _, body := restGet(t, c, base, "/wp-json/wp/v2/types/"+typ+"?context=edit"); !strings.Contains(body, want) {
			t.Errorf("type %s lacks %s: %.400s", typ, want, body)
		}
	}
	// What the editor's panel sends.
	code, body = restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/album", `{"title":"Kind of Blue","status":"publish","genre":[`+itoa64(bebop)+`]}`)
	var album struct {
		ID    int64
		Genre []int64
		Links map[string]any `json:"_links"`
	}
	if err := json.Unmarshal([]byte(body), &album); err != nil || code != http.StatusCreated || !slices.Equal(album.Genre, []int64{bebop}) {
		t.Fatalf("create album: %d %s", code, body)
	}
	for _, k := range []string{"wp:term", "wp:action-assign-genre", "wp:action-create-genre", "wp:action-create-mood"} {
		if album.Links[k] == nil {
			t.Errorf("album lacks the link %s", k)
		}
	}
	id := itoa64(album.ID)
	if code, body := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/album/"+id, `{"title":"Kind of Blue (1959)"}`); code != http.StatusOK || !strings.Contains(body, `"genre":[`+itoa64(bebop)+`]`) {
		t.Errorf("a save without the field changed the terms: %d %.300s", code, body)
	}
	if code, body := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/album/"+id, `{"genre":"jazz"}`); code != http.StatusBadRequest || !strings.Contains(body, `"genre"`) {
		t.Errorf("a value that is no list: %d %s", code, body)
	}
	if _, body := restGet(t, c, base, "/wp-json/wp/v2/album?genre="+itoa64(jazz)); strings.Contains(body, "Kind of Blue") {
		t.Error("filter by another genre shows the album")
	}
	if _, body := restGet(t, c, base, "/wp-json/wp/v2/album?genre="+itoa64(bebop)+"&_embed"); !strings.Contains(body, "Kind of Blue") || !strings.Contains(body, `"name":"Bebop"`) {
		t.Error("filter by genre, or the embedded term")
	}
	if _, body := restGet(t, c, base, "/wp-json/wp/v2/album?genre_exclude="+itoa64(bebop)); strings.Contains(body, "Kind of Blue") {
		t.Error("genre_exclude shows the album")
	}
	// A contributor may make a mood (flat, like a tag), not a genre (a tree, like a category).
	for tax, want := range map[string]bool{"genre": false, "mood": true, "post_tag": true, "category": false} {
		if got := restCanCreateTerm(&store.User{Caps: map[string]bool{"edit_posts": true}}, tax); got != want {
			t.Errorf("a contributor creates %s terms: %v", tax, got)
		}
	}
	// A key that is a field of posts never takes that field's place.
	if srv.rest.acfgoRESTTaxServed(&acfgoTaxonomyDef{Name: "status", RestBase: "status", ShowInREST: true}) {
		t.Error("a taxonomy named status is served over REST")
	}
}

// ?taxonomy=genre&term=jazz goes to the pretty address, and switching the plugin off takes the types off the site at once.
func TestACFGoTaxonomyLinksAndOff(t *testing.T) {
	base, c, srv := acfgoTaxSetup(t)
	ctx := context.Background()
	jazz := acfgoNewTerm(t, srv, "genre", "Jazz", "jazz", 0)
	p := &store.Post{Type: "album", Title: "Kind of Blue", Slug: "kind-of-blue", Status: "publish", AuthorID: 1, Content: "x"}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.SetPostTerms(ctx, p.ID, "genre", []int64{jazz.ID}); err != nil {
		t.Fatal(err)
	}
	if code, _, loc := get(t, c, base+"/?taxonomy=genre&term=jazz&utm_source=x"); code != http.StatusMovedPermanently || !strings.HasSuffix(loc, "/genre/jazz/?utm_source=x") {
		t.Errorf("plain term link: %d %s", code, loc)
	}
	for _, u := range []string{"/genre/jazz/", "/album/kind-of-blue/"} {
		if code, _, loc := get(t, c, base+u); code != http.StatusOK {
			t.Errorf("%s: %d %s", u, code, loc)
		}
	}
	_, body, _ := get(t, c, base+"/wp-admin/plugins")
	m := regexp.MustCompile(`href="(/wp-admin/plugins\?action=deactivate&amp;plugin=acf-go[^"]*)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no Deactivate link")
	}
	_, _, loc := get(t, c, base+html.UnescapeString(m[1]))
	if _, body, _ := get(t, c, base+loc); !strings.Contains(body, `<strong translate="no">Albums, Genres, Moods</strong>`) {
		t.Errorf("no notice names the types that went off (%s)", loc)
	}
	for _, u := range []string{"/genre/jazz/", "/album/kind-of-blue/"} {
		if code, _, _ := get(t, c, base+u); code != http.StatusNotFound {
			t.Errorf("%s with the plugin off: %d", u, code)
		}
	}
	if code, _ := restGet(t, c, base, "/wp-json/wp/v2/album"); code != http.StatusNotFound {
		t.Errorf("REST with the plugin off: %d", code)
	}
	acfgoActivate(t, c, base)
	if code, _, _ := get(t, c, base+"/album/kind-of-blue/"); code != http.StatusOK {
		t.Errorf("after activating again: %d", code)
	}
}

// The labels nobody typed, and the messages about fields, are in the site's language; typed labels stay.
func TestACFGoSiteLanguage(t *testing.T) {
	base, c, srv := acfgoTaxSetup(t)
	ctx := context.Background()
	gooTRSetup(t, srv)
	if err := os.WriteFile(filepath.Join(srv.lang.Dir, "admin-tr_TR.mo"), i18nMO(map[string]string{"": "Plural-Forms: nplurals=2; plural=(n > 1);\n",
		"All %s": "Tüm %s", "No %s found": "%s bulunamadı", "Separate %s with commas": "%s içeriklerini virgülle ayırın", "No %s found in Trash": "Çöpte %s bulunamadı", "%s value is required": "%s değeri gerekli"}), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.lang.Reset()
	d := srv.acfgoItems(ctx, acfgoPostType, false)[0].Data
	labels, _ := d["labels"].(map[string]any)
	labels["add_new_item"] = "Albüm ekle"
	labels["name"], labels["singular_name"] = "Izgaralar", "Izgara"
	for k, v := range acfgoGenerateLabels(false, "Izgara", "Izgaralar") {
		if k != "add_new_item" {
			labels[k] = v
		}
	}
	if err := srv.acfgoSaveObject(ctx, acfgoPostType, d); err != nil {
		t.Fatal(err)
	}
	l, _ := acfgoTypeLabels("album")
	if l.AddNew != "Albüm ekle" || l.NotFound != "Izgaralar bulunamadı" || l.NotFoundTrash != "Çöpte ızgaralar bulunamadı" {
		t.Errorf("labels: %+v", l)
	}
	if _, body, _ := get(t, c, base+"/wp-admin/"); !strings.Contains(body, ">Tüm Izgaralar</a>") {
		t.Error("the menu says All")
	}
	if got := acfgoStr(srv.acfgoItems(ctx, acfgoPostType, false)[0].Data["labels"].(map[string]any)["all_items"]); got != "All Izgaralar" {
		t.Errorf("the stored label (exports) changed: %q", got)
	}
	if _, err := srv.acfgoImport(ctx, []byte(`[{"key":"group_lang","title":"Info","active":true,"location":[[{"param":"post_type","operator":"==","value":"album"}]],
		"fields":[{"key":"field_lang","label":"Mekan","name":"mekan","type":"text","required":1}]}]`)); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, c, base+"/wp-admin/post-new?post_type=album")
	_, out, _ := post(t, c, base+"/wp-admin/admin-ajax", url.Values{"action": {"acfgo/validate_save_post"}, "_acfnonce": {attr(t, body, `data-validate="([^"]+)"`)}, "acf[field_lang]": {""}})
	if !strings.Contains(out, "Mekan değeri gerekli") {
		t.Errorf("validation message: %s", out)
	}
}
