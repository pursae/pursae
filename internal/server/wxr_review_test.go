package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
)

const wxrReviewFixture = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel><wp:wxr_version>1.2</wp:wxr_version>
<wp:term><wp:term_id>5</wp:term_id><wp:term_taxonomy>nav_menu</wp:term_taxonomy><wp:term_slug>main</wp:term_slug><wp:term_name><![CDATA[Main]]></wp:term_name></wp:term>
<item><title>Hello</title><content:encoded><![CDATA[Hi]]></content:encoded>
<wp:post_id>10</wp:post_id><wp:post_date>2024-01-02 10:00:00</wp:post_date><wp:post_name>hello</wp:post_name><wp:status>publish</wp:status><wp:post_type>post</wp:post_type>
<wp:comment><wp:comment_id>1</wp:comment_id><wp:comment_author><![CDATA[Eve]]></wp:comment_author><wp:comment_author_url>javascript:alert(1)</wp:comment_author_url><wp:comment_content><![CDATA[Hi<script>alert(1)</script>]]></wp:comment_content><wp:comment_approved>1</wp:comment_approved><wp:comment_parent>0</wp:comment_parent></wp:comment>
</item>
<item><title>Evil link</title><wp:post_id>11</wp:post_id><wp:post_date>2024-01-02 10:00:00</wp:post_date><wp:post_name>evil-link</wp:post_name><wp:status>publish</wp:status><wp:post_type>nav_menu_item</wp:post_type><wp:menu_order>1</wp:menu_order>
<category domain="nav_menu" nicename="main"><![CDATA[Main]]></category>
<wp:postmeta><wp:meta_key>_menu_item_type</wp:meta_key><wp:meta_value><![CDATA[custom]]></wp:meta_value></wp:postmeta>
<wp:postmeta><wp:meta_key>_menu_item_menu_item_parent</wp:meta_key><wp:meta_value><![CDATA[0]]></wp:meta_value></wp:postmeta>
<wp:postmeta><wp:meta_key>_menu_item_url</wp:meta_key><wp:meta_value><![CDATA[javascript:alert(1)]]></wp:meta_value></wp:postmeta>
</item>
</channel></rss>`

// Imported menu item URLs pass wxrNavSafeURL; imported comments get commentAuthorURL and, for an
// importer without unfiltered_html, wp.KsesData.
func TestWXRImportFiltersMenuURLsAndComments(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installUsersSite(t, c, ts.URL)
	ctx := context.Background()
	uid, err := srv.store.CreateUser(ctx, store.NewUser{Login: "importer", Email: "importer@example.test", PasswordHash: "x", Role: "author"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := srv.store.UserByID(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if u.Can("unfiltered_html", nil) {
		t.Skip("authors have unfiltered_html here")
	}
	if _, err := srv.importWXRWith(ctx, u, []byte(wxrReviewFixture), wxrImportOptions{}); err != nil {
		t.Fatal(err)
	}
	var urls []string
	rows, err := srv.store.Pool.Query(ctx, `SELECT url FROM menu_items`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		urls = append(urls, s)
	}
	rows.Close()
	if len(urls) == 0 {
		t.Fatal("no menu item imported")
	}
	for _, s := range urls {
		if strings.Contains(strings.ToLower(s), "javascript") {
			t.Errorf("menu item URL kept: %q", s)
		}
	}
	var authorURL, content string
	if err := srv.store.Pool.QueryRow(ctx, `SELECT author_url, content FROM comments WHERE author_name = 'Eve'`).Scan(&authorURL, &content); err != nil {
		t.Fatal(err)
	}
	if authorURL != "" || strings.Contains(content, "<script") {
		t.Errorf("comment kept: url %q, content %q", authorURL, content)
	}
}

// The wxr_import_cleanup event deletes abandoned uploads older than a day, not newer or queued ones.
func TestWXRImportSweep(t *testing.T) {
	_, _, srv := testServerBuilderOff(t)
	ctx := context.Background()
	dir := srv.wxrImportDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old, fresh, queued := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32)
	for _, tok := range []string{old, fresh, queued} {
		if err := os.WriteFile(srv.wxrImportFile(tok), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * wxrImportMaxAge)
	_ = os.Chtimes(srv.wxrImportFile(old), past, past)
	_ = os.Chtimes(srv.wxrImportFile(queued), past, past)
	_ = srv.store.SetTransient(ctx, wxrStateKey(queued), wxrImportState{State: "queued"}, time.Hour)
	srv.wxrImportSweep(ctx, time.Now())
	for tok, want := range map[string]bool{old: false, fresh: true, queued: true} {
		_, err := os.Stat(filepath.Join(dir, tok+".xml"))
		if (err == nil) != want {
			t.Errorf("%s…: exists=%v, want %v", tok[:4], err == nil, want)
		}
	}
}
