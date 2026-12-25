package server

import (
	"context"
	"maps"
	"net/url"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// The link counter reads every post once and then only the saved ones (issue 372). After any change it
// must hold what reading everything again gives.
func TestSEOGoLinkIndexFollowsSaves(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	seogoToggle(t, c, ts.URL, "activate")
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"permalink_structure": "/%postname%/"}); err != nil {
		t.Fatal(err)
	}
	add := func(typ, slug string, parent int64, content string) *store.Post {
		t.Helper()
		p := &store.Post{Type: typ, AuthorID: 1, ParentID: parent, Slug: slug, Title: slug, Status: "publish", Content: content, Meta: map[string]any{}}
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		srv.afterPostSave(ctx, p)
		return p
	}
	target := add("post", "target", 0, `<p>No links</p>`)
	home := strings.TrimSuffix(srv.links(ctx).HomeURL("/"), "/")
	from := add("post", "from", 0, `<a href="/target/">a</a> <a href="`+home+`/target/#part">b</a> <a href="/?p=`+itoa64(target.ID)+`">c</a>
		<a href="https://example.org/">d</a> <a href="#top">e</a> <a href="mailto:a@example.org">f</a> <a href="/parent/child/">g</a>`)
	parent := add("page", "parent", 0, "")
	child := add("page", "child", parent.ID, "")
	idle := add("post", "idle", 0, `<a href="/target/">a</a>`)

	check := func(step string, want map[int64]int) {
		t.Helper()
		got := srv.seogoLinkRows(ctx, false)
		for id, n := range want {
			if r, ok := got[id]; !ok || r.Inbound != n {
				t.Errorf("%s: post %d has %d incoming links (listed %v), want %d", step, id, r.Inbound, ok, n)
			}
		}
		if all := srv.seogoLinkRows(ctx, true); !maps.Equal(got, all) {
			t.Errorf("%s: the kept index differs from a new reading:\n%v\n%v", step, got, all)
		}
	}
	check("start", map[int64]int{target.ID: 2, from.ID: 0, child.ID: 1, parent.ID: 0})
	if r := srv.seogoLinkRows(ctx, false)[from.ID]; r.Internal != 4 || r.External != 1 {
		t.Errorf("links of a post: %d internal, %d external, want 4 and 1", r.Internal, r.External)
	}

	save := func(p *store.Post) {
		t.Helper()
		if err := srv.store.UpdatePost(ctx, p, 1); err != nil {
			t.Fatal(err)
		}
		srv.afterPostSave(ctx, p)
	}
	kept := srv.seogoLinks.posts[idle.ID]
	from.Content = `<a href="/idle/">a</a> <a href="/parent/child/">g</a>`
	save(from)
	check2 := srv.seogoLinkRows(ctx, false)
	if check2[target.ID].Inbound != 1 || check2[idle.ID].Inbound != 1 {
		t.Errorf("after an edit: %+v", check2)
	}
	if srv.seogoLinks.posts[idle.ID] != kept {
		t.Error("saving one post read another one again")
	}
	check("edit", map[int64]int{target.ID: 1, idle.ID: 1, child.ID: 1})

	parent.Slug = "renamed" // the child's address changes with it
	save(parent)
	check("parent renamed", map[int64]int{child.ID: 0})

	idle.Status = "draft"
	save(idle)
	if _, ok := srv.seogoLinkRows(ctx, false)[idle.ID]; ok {
		t.Error("a draft is still in the link counter")
	}
	check("draft", map[int64]int{target.ID: 0})

	// A request that ends while the posts are read leaves no half index behind.
	srv.seogoLinkChanged(from.ID, from.Type)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if rows := srv.seogoLinkRows(gone, false); rows != nil {
		t.Errorf("an ended request got %d rows", len(rows))
	}
	if srv.seogoLinks.posts[target.ID] == nil {
		t.Error("an ended request threw the index away")
	}
	check("after an ended request", map[int64]int{target.ID: 0, from.ID: 0})
	_, page, _ := get(t, c, ts.URL+"/wp-admin/seogo?page=links&filter=orphaned")
	if !strings.Contains(page, ">target<") || strings.Contains(page, ">idle<") {
		t.Error("the Link Counter screen does not list the orphaned posts")
	}
	index := srv.seogoLinks.posts[target.ID]
	if rows := srv.seogoLinkRows(gone, true); rows != nil || srv.seogoLinks.posts[target.ID] != index {
		t.Errorf("an ended visit to the Link Counter got %d rows or threw the index away", len(rows))
	}
	// The posts were read, but the request ended while their addresses were made.
	if _, err := srv.seogoLinkPosts(endedContext{ctx}, []int64{target.ID}, []string{"post"}); err == nil {
		t.Error("the addresses of an ended request are kept")
	}

	// A list loaded between the hooks of a trashed post and the change itself reads the post as published.
	from.Content = `<a href="/target/">a</a> <a href="/hidden/leaf/">b</a>`
	save(from)
	check("linked again", map[int64]int{target.ID: 1})
	srv.afterPostSave(ctx, from)
	srv.seogoLinkRows(ctx, false)
	if err := srv.store.TrashPost(ctx, from.ID); err != nil {
		t.Fatal(err)
	}
	srv.purgePostAgain(ctx, from)
	check("trashed", map[int64]int{target.ID: 0})
	if err := srv.store.UntrashPost(ctx, from.ID); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.UpdatePost(ctx, from, 1); err != nil {
		t.Fatal(err)
	}
	srv.purgePostAgain(ctx, from)

	// The address of a published page has the slug of its parent, a draft too.
	hidden := add("page", "secret", 0, "")
	leaf := add("page", "leaf", hidden.ID, "")
	hidden.Status = "draft"
	save(hidden)
	check("draft parent", map[int64]int{target.ID: 1, leaf.ID: 0})
	hidden.Slug = "hidden"
	save(hidden)
	check("draft parent renamed", map[int64]int{leaf.ID: 1})

	// Its child pages move up when it is deleted for good.
	from.Content = `<a href="/leaf/">a</a>`
	save(from)
	check("linked to the later address", map[int64]int{leaf.ID: 0})
	if err := srv.store.DeletePost(ctx, hidden.ID); err != nil {
		t.Fatal(err)
	}
	srv.purgePostAgain(ctx, hidden)
	check("draft parent deleted", map[int64]int{leaf.ID: 1})

	// Many posts at once, without a note for each.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE posts SET status = 'draft' WHERE id = $1`, from.ID); err != nil {
		t.Fatal(err)
	}
	srv.seogoLinkForget()
	check("everything changed", map[int64]int{leaf.ID: 0})
}

// endedContext is the context of a request that ended just now: nothing waits for it any more.
type endedContext struct{ context.Context }

func (endedContext) Err() error { return context.Canceled }

// The filter views of the posts list are counted together; a score that is no score does not empty them.
func TestSEOGoListFilterCounts(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	seogoToggle(t, c, ts.URL, "activate")
	ctx := context.Background()
	for i, m := range []map[string]any{
		{"_seogo_focus": "a", "_seogo_seo_score": "10", "_seogo_read_score": "90"},
		{"_seogo_focus": "a", "_seogo_seo_score": "80", "_seogo_read_score": "20"},
		{"_seogo_focus": "a", "_seogo_seo_score": "95", "_seogo_noindex": "1"},
		{"_seogo_focus": "a", "_seogo_seo_score": "123456789012345", "_seogo_read_score": "n/a"},
	} {
		p := &store.Post{Type: "page", AuthorID: 1, Slug: "f" + string(rune('a'+i)), Title: "F", Status: "publish", Meta: m}
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	_, page, _ := get(t, c, ts.URL+"/wp-admin/edit?post_type=page")
	for key, want := range map[string]string{"seo_bad": "(1)", "seo_good": "(2)", "read_bad": "(1)", "noindex": "(1)"} {
		_, rest, ok := strings.Cut(page, "seo_filter="+url.QueryEscape(key))
		line, _, _ := strings.Cut(rest, "</li>")
		if !ok || !strings.Contains(line, want) {
			t.Errorf("filter %s: want %s in %q", key, want, line)
		}
	}
}
