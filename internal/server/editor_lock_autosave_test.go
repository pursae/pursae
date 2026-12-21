package server

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"wpgo/internal/store"
)

// The block editor opens with the lock state of edit-form-blocks.php, and its "Take over" link
// (get-post-lock with the lock-post nonce) moves the lock to the editor who follows it.
func TestBlockEditorPostLockTakeOver(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	p := &store.Post{Type: "post", Title: "Locked", Slug: "locked", Content: "x", Status: "draft", AuthorID: 1}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	editURL := ts.URL + "/wp-admin/post?post=" + strconv.FormatInt(p.ID, 10) + "&action=edit"

	// Free post: the editor takes the lock and hands it to the page as activePostLock.
	_, body, _ := get(t, c, editURL)
	if !strings.Contains(body, `"isLocked":false`) || !regexp.MustCompile(`"activePostLock":"[0-9]+:1"`).MatchString(body) {
		t.Fatalf("free post: no activePostLock in the block editor settings")
	}

	// Another user's live lock: the editor opens locked and names the holder.
	other := asCreateUser(t, srv, "lockholder", "editor", asStrongPass)
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET display_name = 'Edith' WHERE id = $1`, other); err != nil {
		t.Fatal(err)
	}
	live := strconv.FormatInt(time.Now().Unix(), 10) + ":" + strconv.FormatInt(other, 10)
	wbSetMeta(t, srv, p.ID, "_edit_lock", live)
	_, body, _ = get(t, c, editURL)
	if !strings.Contains(body, `"isLocked":true`) || !strings.Contains(body, `"name":"Edith"`) {
		t.Fatalf("locked post: the block editor does not show the holder")
	}
	if got, _ := srv.store.GetPost(ctx, p.ID); got.Meta["_edit_lock"] != live {
		t.Fatalf("opening stole a live lock: %v", got.Meta["_edit_lock"])
	}
	// Heartbeat names the holder for the block editor's dialog.
	out := ceHeartbeat(t, c, ts.URL, map[string][]string{"action": {"heartbeat"}, "data[wp-refresh-post-lock][post_id]": {strconv.FormatInt(p.ID, 10)}})
	le, _ := out["wp-refresh-post-lock"].(map[string]any)["lock_error"].(map[string]any)
	if le["name"] != "Edith" {
		t.Errorf("lock_error = %v", le)
	}
	// Take over without the nonce changes nothing; with it the lock moves.
	_, _, _ = get(t, c, editURL+"&get-post-lock=1&lockKey=true&_wpnonce=bogus")
	if got, _ := srv.store.GetPost(ctx, p.ID); got.Meta["_edit_lock"] != live {
		t.Fatalf("take over without a nonce worked")
	}
	nonce := regexp.MustCompile(`"postLockUtils":\{[^}]*"nonce":"([0-9a-f]+)"`).FindStringSubmatch(body)
	if nonce == nil {
		t.Fatal("no lock nonce in the block editor settings")
	}
	_, body, _ = get(t, c, editURL+"&get-post-lock=1&lockKey=true&_wpnonce="+nonce[1])
	if got, _ := srv.store.GetPost(ctx, p.ID); !strings.HasSuffix(got.Meta["_edit_lock"].(string), ":1") {
		t.Fatalf("take over did not move the lock: %v", got.Meta["_edit_lock"])
	}
	if !strings.Contains(body, `"isLocked":false`) {
		t.Error("after take over the editor still opens locked")
	}
}

// An autosave from the author's stale tab does not overwrite the post while another user holds the
// lock, never writes a pending post in place, and an in-place draft autosave stores no revision.
func TestAutosaveRespectsLockAndKeepsRevisions(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	author := hgSecondUser(t, srv, ts.URL, "autosaver", "author")
	var aid int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT id FROM users WHERE login = 'autosaver'`).Scan(&aid)

	autosave := func(id int64, text string) {
		t.Helper()
		code, body := restSend(t, author, ts.URL, http.MethodPost, fmt.Sprintf("/wp-json/wp/v2/posts/%d/autosaves", id), `{"content":"`+text+`"}`)
		if code != http.StatusOK && code != http.StatusCreated {
			t.Fatalf("autosave %q: %d %s", text, code, body)
		}
	}
	for _, status := range []string{"draft", "pending"} {
		p := &store.Post{Type: "post", Title: "T " + status, Slug: "t-" + status, Content: "ORIGINAL", Status: status, AuthorID: aid}
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
		if status == "draft" {
			// The admin takes the post over: lock plus an edit.
			wbSetMeta(t, srv, p.ID, "_edit_lock", strconv.FormatInt(time.Now().Unix(), 10)+":1")
		}
		if code, body := restSend(t, c, ts.URL, http.MethodPost, fmt.Sprintf("/wp-json/wp/v2/posts/%d", p.ID), `{"content":"ADMIN EDIT"}`); code != http.StatusOK {
			t.Fatalf("admin edit: %d %s", code, body)
		}
		autosave(p.ID, "stale author tab")
		if got, _ := srv.store.GetPost(ctx, p.ID); got.Content != "ADMIN EDIT" {
			t.Errorf("%s: autosave overwrote the other editor's text: %q", status, got.Content)
		}
	}

	// Own draft, no other lock: written in place, the saved versions stay.
	p := &store.Post{Type: "post", Title: "Mine", Slug: "mine", Content: "ORIGINAL", Status: "draft", AuthorID: aid}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if code, body := restSend(t, author, ts.URL, http.MethodPost, fmt.Sprintf("/wp-json/wp/v2/posts/%d", p.ID), `{"content":"MANUAL SAVE 1"}`); code != http.StatusOK {
		t.Fatalf("manual save: %d %s", code, body)
	}
	for i := 0; i < 30; i++ {
		autosave(p.ID, fmt.Sprintf("typing %d", i))
	}
	if got, _ := srv.store.GetPost(ctx, p.ID); got.Content != "typing 29" {
		t.Fatalf("own draft autosave not written in place: %q", got.Content)
	}
	var n int
	var contents []string
	rows, _ := srv.store.Pool.Query(ctx, `SELECT content FROM post_revisions WHERE post_id = $1 AND NOT is_autosave ORDER BY id`, p.ID)
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		contents = append(contents, s)
		n++
	}
	rows.Close()
	if n != 2 || contents[0] != "ORIGINAL" || contents[1] != "MANUAL SAVE 1" {
		t.Fatalf("revisions after autosaves: %q", contents)
	}
}
