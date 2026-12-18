package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
)

// The Query Loop block lists on the site what the editor previews over REST: offset skips posts,
// terms of different taxonomies must all match, and parents / format filter.
func TestQueryLoopOffsetTaxonomiesParents(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	_, _ = srv.store.Pool.Exec(ctx, `DELETE FROM posts WHERE type IN ('post', 'page')`)
	news := &store.Term{Taxonomy: "category", Name: "News", Slug: "news"}
	feat := &store.Term{Taxonomy: "post_tag", Name: "Feat", Slug: "feat"}
	for _, tm := range []*store.Term{news, feat} {
		if err := srv.store.InsertTerm(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Now().Add(-time.Hour)
	mk := func(title, typ string, i int, parent int64, cats, tags []int64) *store.Post {
		at := base.Add(time.Duration(i) * time.Minute)
		p := &store.Post{Type: typ, Status: "publish", Title: title, Slug: strings.ToLower(title), AuthorID: 1, PublishedAt: &at, ParentID: parent}
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		if len(cats) > 0 {
			_ = srv.store.SetPostTerms(ctx, p.ID, "category", cats)
		}
		if len(tags) > 0 {
			_ = srv.store.SetPostTerms(ctx, p.ID, "post_tag", tags)
		}
		return p
	}
	mk("PA-news-feat", "post", 1, 0, []int64{news.ID}, []int64{feat.ID})
	mk("PB-news", "post", 2, 0, []int64{news.ID}, nil)
	mk("PC-feat", "post", 3, 0, nil, []int64{feat.ID})
	mk("PD-newest", "post", 4, 0, nil, nil)
	parent := mk("ParentPage", "page", 5, 0, nil, nil)
	mk("ChildPage", "page", 6, parent.ID, nil, nil)
	mk("OtherPage", "page", 7, 0, nil, nil)

	loop := func(query string) string {
		return `<!-- wp:query {"queryId":1,"query":` + query + `} --><div class="wp-block-query"><!-- wp:post-template --><!-- wp:post-title /--><!-- /wp:post-template --></div><!-- /wp:query -->`
	}
	render := func(name, query string) string {
		t.Helper()
		host := &store.Post{Type: "page", Status: "publish", Title: "Host " + name, Slug: "host-" + name, AuthorID: 1, Content: loop(query)}
		if err := srv.store.InsertPost(ctx, host); err != nil {
			t.Fatal(err)
		}
		_, body, _ := get(t, c, ts.URL+"/host-"+name+"/")
		i := strings.Index(body, `Host `+name)
		if i >= 0 {
			body = body[i:]
		}
		i = strings.Index(body, `<ul class="wp-block-post-template`)
		if i < 0 {
			t.Fatalf("%s: no post template in the page", name)
		}
		body = body[i:]
		if j := strings.Index(body, "</ul>"); j >= 0 {
			body = body[:j]
		}
		return body
	}
	has := func(body string) string {
		var out []string
		for _, tt := range []string{"PA-news-feat", "PB-news", "PC-feat", "PD-newest", "ParentPage", "ChildPage", "OtherPage"} {
			if strings.Contains(body, ">"+tt+"<") {
				out = append(out, tt)
			}
		}
		return strings.Join(out, ",")
	}
	if got := has(render("offset", `{"postType":"post","perPage":10,"offset":1,"inherit":false}`)); got != "PA-news-feat,PB-news,PC-feat" {
		t.Errorf("offset 1: %s", got)
	}
	tax := fmt.Sprintf(`{"postType":"post","perPage":10,"inherit":false,"taxQuery":{"category":[%d],"post_tag":[%d]}}`, news.ID, feat.ID)
	if got := has(render("tax", tax)); got != "PA-news-feat" {
		t.Errorf("category AND tag: %s", got)
	}
	parents := fmt.Sprintf(`{"postType":"page","perPage":10,"inherit":false,"parents":[%d]}`, parent.ID)
	if got := has(render("parents", parents)); got != "ChildPage" {
		t.Errorf("parents: %s", got)
	}
}
