package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
)

// A comment cannot be made its own parent or the parent of one of its ancestors over REST, and
// the comment-page walk ends on a loop that is already stored.
func TestRESTCommentParentLoopRefused(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	p := &store.Post{Type: "post", Status: "publish", Title: "Loop", Slug: "loop", AuthorID: 1, CommentStatus: "open"}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	a := &store.Comment{PostID: p.ID, AuthorName: "A", Content: "a", Status: "approved"}
	if err := srv.store.InsertComment(ctx, a); err != nil {
		t.Fatal(err)
	}
	b := &store.Comment{PostID: p.ID, ParentID: a.ID, AuthorName: "B", Content: "b", Status: "approved"}
	if err := srv.store.InsertComment(ctx, b); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, parent int64 }{{a.ID, a.ID}, {a.ID, b.ID}} {
		code, body := restSend(t, c, ts.URL, http.MethodPost, fmt.Sprintf("/wp-json/wp/v2/comments/%d", tc.id), fmt.Sprintf(`{"parent":%d}`, tc.parent))
		if code != http.StatusBadRequest || !strings.Contains(body, "rest_comment_invalid_parent") {
			t.Fatalf("parent %d for %d: %d %s", tc.parent, tc.id, code, body)
		}
	}
	// A legal move still works.
	c2 := &store.Comment{PostID: p.ID, AuthorName: "C", Content: "c", Status: "approved"}
	if err := srv.store.InsertComment(ctx, c2); err != nil {
		t.Fatal(err)
	}
	if code, body := restSend(t, c, ts.URL, http.MethodPost, fmt.Sprintf("/wp-json/wp/v2/comments/%d", c2.ID), fmt.Sprintf(`{"parent":%d}`, b.ID)); code != http.StatusOK {
		t.Fatalf("legal parent: %d %s", code, body)
	}
	// A loop left by old data: pageOfComment returns instead of spinning.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE comments SET parent_id = $2 WHERE id = $1`, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{"page_comments": true, "thread_comments": true, "thread_comments_depth": 5, "comments_per_page": 2}); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- srv.pageOfComment(ctx, &store.Comment{PostID: p.ID, ParentID: b.ID}) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("pageOfComment did not return on a parent loop")
	}
}

// The comments title prints the post title once escaped: theTitle already escapes and texturizes.
func TestCommentsTitleEscapedOnce(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	p := &store.Post{Type: "post", Status: "publish", Title: "Don't A & B", Slug: "dont-a-b", AuthorID: 1, CommentStatus: "open",
		Content: "<!-- wp:comments --><div class=\"wp-block-comments\"><!-- wp:comments-title /--></div><!-- /wp:comments -->"}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.InsertComment(ctx, &store.Comment{PostID: p.ID, AuthorName: "A", Content: "a", Status: "approved"}); err != nil {
		t.Fatal(err)
	}
	link := srv.links(ctx).Permalink(p)
	if strings.HasPrefix(link, "/") {
		link = ts.URL + link
	}
	_, body, _ := get(t, c, link)
	if !strings.Contains(body, "One response to &#8220;Don&#8217;t A &amp; B&#8221;") || strings.Contains(body, "&amp;#8217;") {
		t.Fatalf("comments title escaped twice:\n%s", body)
	}
}

// A page parent loop in stored data (A under B under A) does not overflow the stack in the Page
// List block, and a WXR import whose parents loop stores them loop-free.
func TestPageListParentLoop(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	a := &store.Post{Type: "page", Status: "publish", Title: "Loop A", Slug: "loop-a", AuthorID: 1}
	b := &store.Post{Type: "page", Status: "publish", Title: "Loop B", Slug: "loop-b", AuthorID: 1}
	for _, p := range []*store.Post{a, b} {
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE posts SET parent_id = $2 WHERE id = $1`, a.ID, b.ID)
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE posts SET parent_id = $2 WHERE id = $1`, b.ID, a.ID)
	host := &store.Post{Type: "page", Status: "publish", Title: "Host", Slug: "pl-host", AuthorID: 1,
		Content: fmt.Sprintf(`<!-- wp:page-list {"parentPageID":%d} /--><!-- wp:page-list /-->`, a.ID)}
	if err := srv.store.InsertPost(ctx, host); err != nil {
		t.Fatal(err)
	}
	res, err := c.Get(ts.URL + "/pl-host/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "Loop B") {
		t.Fatalf("page list on a loop: %d", res.StatusCode)
	}

	// SetPostParent (the WXR backfill) refuses the link that would close a loop.
	x := &store.Post{Type: "page", Status: "publish", Title: "X", Slug: "x-page", AuthorID: 1}
	y := &store.Post{Type: "page", Status: "publish", Title: "Y", Slug: "y-page", AuthorID: 1}
	for _, p := range []*store.Post{x, y} {
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := srv.store.SetPostParent(ctx, x.ID, y.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.SetPostParent(ctx, y.ID, x.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.SetPostParent(ctx, x.ID, x.ID, false); err != nil {
		t.Fatal(err)
	}
	var px, py int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT coalesce(parent_id, 0) FROM posts WHERE id = $1`, x.ID).Scan(&px)
	_ = srv.store.Pool.QueryRow(ctx, `SELECT coalesce(parent_id, 0) FROM posts WHERE id = $1`, y.ID).Scan(&py)
	if py != 0 || px != 0 {
		t.Fatalf("parents after loop links: x=%d y=%d", px, py)
	}
}
