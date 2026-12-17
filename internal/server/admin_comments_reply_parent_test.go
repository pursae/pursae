package server

import (
	"context"
	"net/url"
	"testing"

	"wpgo/internal/store"
)

// TestReplyToCommentNeedsParentOnSamePost: the inline Reply box answers "-1" for a parent comment that
// is gone (deleted in another tab) or belongs to another post, as the front end drops such a parent
// (site_comments.go); it neither stores an orphaned reply nor shows the database's error text.
func TestReplyToCommentNeedsParentOnSamePost(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	base := ts.URL
	ctx := context.Background()
	pool := srv.store.Pool
	var helloID int64
	_ = pool.QueryRow(ctx, `SELECT id FROM posts WHERE type = 'post' AND status = 'publish' ORDER BY id LIMIT 1`).Scan(&helloID)
	other := &store.Post{Type: "page", Status: "publish", AuthorID: 1, Title: "Other", Content: "x"}
	if err := srv.store.InsertPost(ctx, other); err != nil {
		t.Fatal(err)
	}
	foreign := &store.Comment{PostID: other.ID, UserID: 1, AuthorName: "a", Content: "on other page", Status: "approved"}
	if err := srv.store.InsertComment(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	own := &store.Comment{PostID: helloID, UserID: 1, AuthorName: "a", Content: "on hello", Status: "approved"}
	if err := srv.store.InsertComment(ctx, own); err != nil {
		t.Fatal(err)
	}
	_, body, _ := get(t, c, base+"/wp-admin/edit-comments")
	rn := attr(t, body, `id="_ajax_nonce-replyto-comment" name="_ajax_nonce-replyto-comment" value="([^"]+)"`)
	reply := func(parent int64, text string) string {
		_, out, _ := post(t, c, base+"/wp-admin/admin-ajax", url.Values{"action": {"replyto-comment"}, "_ajax_nonce-replyto-comment": {rn},
			"comment_ID": {itoa64(parent)}, "comment_post_ID": {itoa64(helloID)}, "content": {text}})
		return out
	}
	stored := func(text string) (n int, parent int64) {
		_ = pool.QueryRow(ctx, `SELECT count(*), coalesce(max(parent_id),0) FROM comments WHERE content = $1`, text).Scan(&n, &parent)
		return
	}
	reply(own.ID, "ctl")
	if n, p := stored("ctl"); n != 1 || p != own.ID {
		t.Fatalf("control: stored=%d parent=%d", n, p)
	}
	if out := reply(987654, "ghost"); out != "-1" {
		t.Errorf("reply to a missing parent = %q, want -1", out)
	}
	if n, _ := stored("ghost"); n != 0 {
		t.Errorf("reply to a missing parent stored %d comment(s)", n)
	}
	if out := reply(foreign.ID, "cross"); out != "-1" {
		t.Errorf("reply to a parent of another post = %q, want -1", out)
	}
	if n, p := stored("cross"); n != 0 {
		t.Errorf("reply under a parent of another post stored: parent_id=%d", p)
	}
}
