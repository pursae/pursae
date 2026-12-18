package server

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wpgo/internal/store"
)

func TestWXRURLRewriter(t *testing.T) {
	m := map[string]string{
		"https://old.test/up/2020/01/photo.jpg":      "/uploads/2026/12/photo.jpg",
		"https://old.test/up/2020/01/big-scaled.jpg": "/uploads/2026/12/big-scaled.jpg",
	}
	sizes := map[string][]wxrSized{
		"/uploads/2026/12/big-scaled.jpg": {{W: 300, H: 200, URL: "/uploads/2026/12/big-scaled-300x200.jpg"}, {W: 1024, H: 683, URL: "/uploads/2026/12/big-scaled-1024x683.jpg"}},
	}
	r := wxrURLRewriterSized(m, sizes)
	in := `<img src="https://old.test/up/2020/01/photo.jpg"> <img src="https://old.test/up/2020/01/photography.jpg">` +
		` <img src="https://old.test/up/2020/01/big-1024x683.jpg" srcset="https://old.test/up/2020/01/big-768x512.jpg 768w, https://old.test/up/2020/01/big-2000x1333.jpg 2000w">` +
		` <a href="https://old.test/up/2020/01/photo-300x200.jpg?x=1">see https://old.test/up/2020/01/big-scaled.jpg.</a>`
	want := `<img src="/uploads/2026/12/photo.jpg"> <img src="https://old.test/up/2020/01/photography.jpg">` +
		` <img src="/uploads/2026/12/big-scaled-1024x683.jpg" srcset="/uploads/2026/12/big-scaled-1024x683.jpg 768w, /uploads/2026/12/big-scaled.jpg 2000w">` +
		` <a href="/uploads/2026/12/photo-300x200.jpg?x=1">see /uploads/2026/12/big-scaled.jpg.</a>`
	if got := r.Replace(in); got != want {
		t.Fatalf("rewrite:\n got %s\nwant %s", got, want)
	}
}

const wxrScanFixture = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/"
	xmlns:wfw="http://wellformedweb.org/CommentAPI/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
	<wp:wxr_version>1.2</wp:wxr_version>
	<wp:author><wp:author_id>1</wp:author_id><wp:author_login><![CDATA[admin]]></wp:author_login></wp:author>
	<wp:category><wp:term_id>3</wp:term_id><wp:category_nicename><![CDATA[alfa]]></wp:category_nicename><wp:category_parent><![CDATA[mid]]></wp:category_parent><wp:cat_name><![CDATA[Alfa Child]]></wp:cat_name><wp:category_description><![CDATA[alfa desc]]></wp:category_description></wp:category>
	<wp:category><wp:term_id>4</wp:term_id><wp:category_nicename><![CDATA[mid]]></wp:category_nicename><wp:category_parent><![CDATA[zebra]]></wp:category_parent><wp:cat_name><![CDATA[Mid Level]]></wp:cat_name></wp:category>
	<wp:category><wp:term_id>5</wp:term_id><wp:category_nicename><![CDATA[zebra]]></wp:category_nicename><wp:category_parent><![CDATA[]]></wp:category_parent><wp:cat_name><![CDATA[Zebra Root]]></wp:cat_name><wp:category_description><![CDATA[root desc]]></wp:category_description></wp:category>
	<wp:tag><wp:term_id>6</wp:term_id><wp:tag_slug><![CDATA[news]]></wp:tag_slug><wp:tag_name><![CDATA[News]]></wp:tag_name><wp:tag_description><![CDATA[tag desc]]></wp:tag_description></wp:tag>
	<item>
		<title>Привет</title><dc:creator><![CDATA[admin]]></dc:creator>
		<content:encoded><![CDATA[<p>Kiril</p>]]></content:encoded><excerpt:encoded><![CDATA[]]></excerpt:encoded>
		<wp:post_id>10</wp:post_id><wp:post_date><![CDATA[2020-01-02 10:00:00]]></wp:post_date><wp:post_date_gmt><![CDATA[2020-01-02 10:00:00]]></wp:post_date_gmt>
		<wp:post_name><![CDATA[%d0%bf%d1%80%d0%b8%d0%b2%d0%b5%d1%82]]></wp:post_name><wp:status><![CDATA[publish]]></wp:status><wp:post_parent>0</wp:post_parent>
		<wp:post_type><![CDATA[post]]></wp:post_type>
		<category domain="category" nicename="alfa"><![CDATA[Alfa Child]]></category>
		<wp:postmeta><wp:meta_key><![CDATA[_wp_old_slug]]></wp:meta_key><wp:meta_value><![CDATA[eski-adres]]></wp:meta_value></wp:postmeta>
		<wp:postmeta><wp:meta_key><![CDATA[_wp_old_slug]]></wp:meta_key><wp:meta_value><![CDATA[daha-eski]]></wp:meta_value></wp:postmeta>
		<wp:comment><wp:comment_id>1</wp:comment_id><wp:comment_author><![CDATA[Bin]]></wp:comment_author><wp:comment_date><![CDATA[2020-01-03 10:00:00]]></wp:comment_date><wp:comment_content><![CDATA[trashed one]]></wp:comment_content><wp:comment_approved><![CDATA[trash]]></wp:comment_approved><wp:comment_parent>0</wp:comment_parent></wp:comment>
	</item>
	<item>
		<title>Taslak</title><dc:creator><![CDATA[admin]]></dc:creator>
		<content:encoded><![CDATA[draft body]]></content:encoded><excerpt:encoded><![CDATA[]]></excerpt:encoded>
		<wp:post_id>11</wp:post_id><wp:post_date><![CDATA[2017-01-02 10:00:00]]></wp:post_date><wp:post_date_gmt><![CDATA[0000-00-00 00:00:00]]></wp:post_date_gmt>
		<wp:post_name><![CDATA[]]></wp:post_name><wp:status><![CDATA[draft]]></wp:status><wp:post_parent>0</wp:post_parent>
		<wp:post_type><![CDATA[post]]></wp:post_type>
	</item>
</channel>
</rss>`

// Importing a WordPress file: the category tree, names and descriptions as in the file even when a
// child comes first; several _wp_old_slug rows redirect; a re-import adds no copies of a non-Latin
// post or an undated draft; the draft gets its date when published; trashed comments stay trashed.
func TestWXRImportTermsSlugsDraftsComments(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	admin, _ := srv.store.UserByLoginOrEmail(ctx, "admin")
	for i := 0; i < 2; i++ {
		if _, err := srv.importWXRWith(ctx, admin, []byte(wxrScanFixture), wxrImportOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	term := func(slug string) *store.Term {
		tm, err := srv.store.TermBySlug(ctx, "category", slug)
		if err != nil {
			t.Fatalf("category %s: %v", slug, err)
		}
		return tm
	}
	alfa, mid, zebra := term("alfa"), term("mid"), term("zebra")
	if zebra.Name != "Zebra Root" || zebra.ParentID != 0 || zebra.Description != "root desc" ||
		mid.Name != "Mid Level" || mid.ParentID != zebra.ID || alfa.ParentID != mid.ID || alfa.Description != "alfa desc" {
		t.Fatalf("category tree: alfa=%+v mid=%+v zebra=%+v", alfa, mid, zebra)
	}
	if tag, err := srv.store.TermBySlug(ctx, "post_tag", "news"); err != nil || tag.Description != "tag desc" {
		t.Fatalf("tag description: %+v %v", tag, err)
	}
	var cyr, drafts int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE title = 'Привет'`).Scan(&cyr)
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM posts WHERE title = 'Taslak'`).Scan(&drafts)
	if cyr != 1 || drafts != 1 {
		t.Fatalf("after two imports: %d non-Latin posts, %d drafts", cyr, drafts)
	}
	for _, old := range []string{"/eski-adres/", "/daha-eski/"} {
		res, err := asNewClient().Get(ts.URL + old)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusMovedPermanently && res.StatusCode != http.StatusFound {
			t.Errorf("old slug %s: %d", old, res.StatusCode)
		}
	}
	var st string
	_ = srv.store.Pool.QueryRow(ctx, `SELECT status FROM comments WHERE content = 'trashed one'`).Scan(&st)
	if st != "trash" {
		t.Errorf("trashed comment imported as %q", st)
	}
	var draftID int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM posts WHERE title = 'Taslak'`).Scan(&draftID)
	code, body := restSend(t, c, ts.URL, http.MethodPost, fmt.Sprintf("/wp-json/wp/v2/posts/%d", draftID), `{"status":"publish"}`)
	if code != http.StatusOK || strings.Contains(body, `"date":"2017-`) {
		t.Errorf("publishing the undated draft: %d, date from 2017: %v", code, strings.Contains(body, `"date":"2017-`))
	}
}

// The export writes categories parents first and every old slug as its own row, and an export
// round trip keeps the tree.
func TestWXRExportCategoriesAndOldSlugs(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	root := &store.Term{Taxonomy: "category", Name: "Zebra Root", Slug: "zebra"}
	if err := srv.store.InsertTerm(ctx, root); err != nil {
		t.Fatal(err)
	}
	child := &store.Term{Taxonomy: "category", Name: "Alfa Child", Slug: "alfa", ParentID: root.ID}
	if err := srv.store.InsertTerm(ctx, child); err != nil {
		t.Fatal(err)
	}
	p := &store.Post{Type: "post", Status: "publish", Title: "Moved", Slug: "moved", AuthorID: 1, Meta: map[string]any{store.OldSlugMeta: []any{"one", "two"}}}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	_, xml, _ := get(t, c, ts.URL+"/wp-admin/export?_wpnonce="+exportNonce(t, c, ts.URL)+"&download=true&content=all")
	zi, ai := strings.Index(xml, "<wp:category_nicename><![CDATA[zebra]]>"), strings.Index(xml, "<wp:category_nicename><![CDATA[alfa]]>")
	if zi < 0 || ai < 0 || zi > ai {
		t.Errorf("category order: zebra at %d, alfa at %d", zi, ai)
	}
	if !strings.Contains(xml, "<wp:meta_value><![CDATA[one]]></wp:meta_value>") || !strings.Contains(xml, "<wp:meta_value><![CDATA[two]]></wp:meta_value>") {
		t.Error("old slugs not exported one per row")
	}
	if !strings.Contains(xml, "<wp:author_login><![CDATA[admin]]></wp:author_login>") {
		t.Error("the writer is missing from the authors list")
	}
}

// Importing without the files and then again with them points the existing posts at the downloaded
// files and gives them their featured image.
func TestWXRReimportWithFilesRewritesExistingPosts(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	img.Set(2, 2, color.RGBA{G: 200, A: 255})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wp-content/uploads/2020/01/photo.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBuf.Bytes())
			return
		}
		http.NotFound(w, r)
	}))
	defer files.Close()
	old := wxrFetchTransport
	wxrFetchTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r2 := r.Clone(r.Context())
		r2.URL.Scheme, r2.URL.Host, r2.Host = "http", files.Listener.Addr().String(), r.URL.Host
		return http.DefaultTransport.RoundTrip(r2)
	})
	t.Cleanup(func() { wxrFetchTransport = old })
	fixture := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><wp:wxr_version>1.2</wp:wxr_version>
	<item><title>photo</title><dc:creator><![CDATA[admin]]></dc:creator><content:encoded><![CDATA[]]></content:encoded><excerpt:encoded><![CDATA[]]></excerpt:encoded>
		<wp:post_id>20</wp:post_id><wp:post_date><![CDATA[2020-01-02 10:00:00]]></wp:post_date><wp:post_name><![CDATA[photo]]></wp:post_name><wp:status><![CDATA[inherit]]></wp:status>
		<wp:post_parent>0</wp:post_parent><wp:post_type><![CDATA[attachment]]></wp:post_type><wp:attachment_url><![CDATA[https://old.example.test/wp-content/uploads/2020/01/photo.png]]></wp:attachment_url></item>
	<item><title>With image</title><dc:creator><![CDATA[admin]]></dc:creator>
		<content:encoded><![CDATA[<img src="https://old.example.test/wp-content/uploads/2020/01/photo.png">]]></content:encoded><excerpt:encoded><![CDATA[]]></excerpt:encoded>
		<wp:post_id>21</wp:post_id><wp:post_date><![CDATA[2020-01-03 10:00:00]]></wp:post_date><wp:post_date_gmt><![CDATA[2020-01-03 10:00:00]]></wp:post_date_gmt>
		<wp:post_name><![CDATA[with-image]]></wp:post_name><wp:status><![CDATA[publish]]></wp:status><wp:post_parent>0</wp:post_parent><wp:post_type><![CDATA[post]]></wp:post_type>
		<wp:postmeta><wp:meta_key><![CDATA[_thumbnail_id]]></wp:meta_key><wp:meta_value><![CDATA[20]]></wp:meta_value></wp:postmeta></item>
</channel></rss>`
	admin, _ := srv.store.UserByLoginOrEmail(ctx, "admin")
	if _, err := srv.importWXRWith(ctx, admin, []byte(fixture), wxrImportOptions{}); err != nil {
		t.Fatal(err)
	}
	rep, err := srv.importWXRWith(ctx, admin, []byte(fixture), wxrImportOptions{FetchAttachments: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Attachments != 1 {
		t.Fatalf("second run: %+v", rep)
	}
	var p store.Post
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id, content, coalesce(featured_media_id, 0) FROM posts WHERE slug = 'with-image'`).Scan(&p.ID, &p.Content, &p.FeaturedMediaID)
	if strings.Contains(p.Content, "old.example.test") || p.FeaturedMediaID == 0 {
		t.Fatalf("existing post after the run with files: featured %d, content %s", p.FeaturedMediaID, p.Content)
	}
}
