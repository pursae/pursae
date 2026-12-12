package server

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// The installer's sample commenter (hello@pursae.com) is not a user: it gets the bundled gopher, any
// other unknown address the local default, and a user with that address who picked a profile picture
// keeps their own. No avatar is ever fetched from another host.
func TestAvatarBuiltinGopher(t *testing.T) {
	_, _, srv := newTestServer(t, false)
	ctx := context.Background()
	const gopher = "/wp-includes/images/pursae-gopher.svg"
	for email, want := range map[string]string{
		"hello@pursae.com":     gopher,
		" Hello@Pursae.com ":   gopher,
		"someone@example.test": defaultAvatar,
		"":                     defaultAvatar,
	} {
		if got := srv.avatarFor(withViewMemo(ctx), email, 32); got != want {
			t.Errorf("avatarFor(%q) = %q, want %q", email, got, want)
		}
	}

	uid, err := srv.store.CreateUser(ctx, store.NewUser{Login: "pursae", Email: "hello@pursae.com", Role: "author"})
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.avatarFor(withViewMemo(ctx), "hello@pursae.com", 32); got != gopher {
		t.Errorf("user without a profile picture: %q, want the gopher", got)
	}
	a, err := srv.insertAttachmentFile(ctx, "me.png", bytes.NewReader(forumTestImage(t, 100, 100, "png", false)), uid, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET meta = meta || $2::jsonb WHERE id = $1`, uid, `{"avatar_id":`+strconv.FormatInt(a.ID, 10)+`}`); err != nil {
		t.Fatal(err)
	}
	if got := srv.avatarFor(withViewMemo(ctx), "hello@pursae.com", 32); got == gopher || !strings.Contains(got, "me") {
		t.Errorf("user's own profile picture should win, got %q", got)
	}
}
