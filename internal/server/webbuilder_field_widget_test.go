package server

import (
	"context"
	"testing"

	"wpgo/internal/store"
)

// The editor's sample post lists the registered custom fields a custom-field widget can show:
// never protected or unregistered meta, and nothing of a password-protected post.
func TestWBDynFields(t *testing.T) {
	srv, base, admin := wbtfStart(t)
	ctx := context.Background()
	p := &store.Post{Type: "post", Title: "W", Status: "publish", AuthorID: 1, Meta: map[string]any{
		"subtitle": "Best widget", "_subtitle": "field_subtitle", "private_note": "hush"}}
	if err := srv.store.InsertPost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := srv.wbDynFields(ctx, nil, p); got != nil {
		t.Errorf("fields while Pursae Custom Fields is off: %+v", got)
	}
	acfgoActivate(t, admin, base)
	acfgoSaveGroupForm(t, admin, base, 0, acfgoTestGroup())
	found := false
	for _, f := range srv.wbDynFields(ctx, nil, p) {
		if f.Name == "private_note" || f.Text == "hush" || f.Name[0] == '_' {
			t.Errorf("unregistered meta listed: %+v", f)
		}
		if f.Name == "subtitle" {
			found = f.Label == "Subtitle" && f.Text == "Best widget" && f.Type == "text"
		}
	}
	if !found {
		t.Error("the subtitle field is missing or has no value")
	}
	p.Password = "x"
	if got := srv.wbDynFields(ctx, nil, p); got != nil {
		t.Errorf("fields of a password-protected post: %+v", got)
	}
}
