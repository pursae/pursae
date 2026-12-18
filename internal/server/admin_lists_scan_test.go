package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// An author sees their own private post in Posts › All; another author's private post stays hidden.
func TestAuthorOwnPrivatePostsInAllList(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	annID := asCreateUser(t, srv, "ann", "author", asStrongPass)
	bobID := asCreateUser(t, srv, "bob", "author", asStrongPass)
	for _, p := range []*store.Post{
		{Type: "post", Status: "private", Title: "Ann secret", Slug: "ann-secret", AuthorID: annID},
		{Type: "post", Status: "private", Title: "Bob secret", Slug: "bob-secret", AuthorID: bobID},
	} {
		if err := srv.store.InsertPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	ann := asNewClient()
	if code, _, _ := post(t, ann, ts.URL+"/wp-login", url.Values{"log": {"ann"}, "pwd": {asStrongPass}}); code != http.StatusFound {
		t.Fatalf("login: %d", code)
	}
	_, body, _ := get(t, ann, ts.URL+"/wp-admin/edit")
	if !strings.Contains(body, "Ann secret") || strings.Contains(body, "Bob secret") {
		t.Errorf("All list: own private shown %v, other's private shown %v", strings.Contains(body, "Ann secret"), strings.Contains(body, "Bob secret"))
	}
}

// upload.php?author=ID lists only that user's uploads.
func TestMediaLibraryAuthorFilter(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	other := asCreateUser(t, srv, "uploader2", "author", asStrongPass)
	for _, a := range []*store.Attachment{
		{UploaderID: 1, Slug: "admin-file", FilePath: "2026/12/admin-file.pdf", Mime: "application/pdf", Title: "AdminUploadFile"},
		{UploaderID: other, Slug: "other-file", FilePath: "2026/12/other-file.pdf", Mime: "application/pdf", Title: "OtherUploadFile"},
	} {
		if err := srv.store.InsertAttachment(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	_, body, _ := get(t, c, ts.URL+"/wp-admin/upload?mode=list&author="+itoa64(other))
	if !strings.Contains(body, "OtherUploadFile") || strings.Contains(body, "AdminUploadFile") {
		t.Errorf("author filter: other shown %v, admin's shown %v", strings.Contains(body, "OtherUploadFile"), strings.Contains(body, "AdminUploadFile"))
	}
	_, grid, _ := get(t, c, ts.URL+"/wp-admin/upload?mode=grid&author="+itoa64(other))
	if !strings.Contains(grid, `"queryVars":{"author":"`+itoa64(other)+`"}`) {
		t.Error("grid mode does not pass the author to the media grid")
	}
}
