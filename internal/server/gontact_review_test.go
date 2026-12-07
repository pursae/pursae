package server

import (
	"context"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// The _post_* mail tags resolve the client-sent _wpcf7_container_post only for a published,
// password-free post of a public type.
func TestGontactContainerPostPublic(t *testing.T) {
	_, _, srv := gontactSetup(t, false)
	ctx := context.Background()
	sub := &gfSubmission{s: srv, ctx: ctx}
	for _, tc := range []struct {
		p    store.Post
		want bool
	}{
		{store.Post{Type: "post", Title: "Pub", Slug: "pub", Status: "publish"}, true},
		{store.Post{Type: "page", Title: "Draft", Slug: "draft", Status: "draft"}, false},
		{store.Post{Type: "page", Title: "Priv", Slug: "priv", Status: "private"}, false},
		{store.Post{Type: "post", Title: "Pw", Slug: "pw", Status: "publish", Password: "x"}, false},
		{store.Post{Type: "wp_block", Title: "Pattern", Slug: "pattern", Status: "publish"}, false},
	} {
		p := tc.p
		p.AuthorID = 1
		if err := srv.store.InsertPost(ctx, &p); err != nil {
			t.Fatal(err)
		}
		sub.containerPost = p.ID
		if got := sub.containerPostPublic(&p); got != tc.want {
			t.Errorf("%s: %v, want %v", p.Title, got, tc.want)
		}
		if v, _ := sub.specialMailTag("_post_title"); (v == p.Title) != tc.want {
			t.Errorf("%s: _post_title = %q", p.Title, v)
		}
	}
}

// With Pursae Cookie holding reCAPTCHA back, a submission without a token is spam, and the visitor
// is told to allow the cookies.
func TestGontactRecaptchaEmptyTokenFailsClosed(t *testing.T) {
	_, _, srv, _, _, post := gontactEntryEnv(t)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"gontact_recaptcha_sitekey": "SITE", "gontact_recaptcha_secret": "SEC", gooikeSetting: true}); err != nil {
		t.Fatal(err)
	}
	if !srv.gooikeOn() {
		t.Skip("Pursae Cookie could not be switched on in this test")
	}
	_, out, raw := post()
	if out["status"] != "spam" || !strings.Contains(raw, "allow its cookies") {
		t.Fatalf("empty token: %s", raw)
	}
}
