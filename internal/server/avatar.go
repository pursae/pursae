package server

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
)

// defaultAvatar is WordPress Go's built-in "mystery person": no third-party avatar service is contacted.
const defaultAvatar = "/wp-includes/images/wpgo-avatar.svg"

// defaultCommenterEmail is the address of the sample comment the installer adds to "Hello world!"
// (install.go). It is not a user, so it has no media library avatar; builtinAvatars gives it the
// Pursae gopher, an original drawing shipped with Pursae (no attribution needed, no outside request).
const defaultCommenterEmail = "hello@pursae.com"

// builtinAvatars are local avatars for addresses that are not users (lower-cased email → image).
// A user with that email who picks an avatar on their profile still wins.
var builtinAvatars = map[string]string{
	defaultCommenterEmail: "/wp-includes/images/pursae-gopher.svg",
}

// avatarURL is get_avatar_url(): a user's chosen avatar from the media library, or the local default.
// Users pick their avatar on the Profile screen with the same media modal used for featured images.
// Without a request memo (admin screens, the toolbar) the lookups share one kept on the gin context, so
// the toolbar's several sizes of one avatar cost one lookup; it is not put on the request, where it
// would change the page's cache dependencies (pageCacheDeps).
func (s *Server) avatarURL(c *gin.Context, email string, size int) string {
	ctx := c.Request.Context()
	if viewMemoFrom(ctx) == nil {
		if v, ok := c.Get(avatarMemoKey); ok {
			ctx = v.(context.Context)
		} else {
			ctx = withViewMemo(ctx)
			c.Set(avatarMemoKey, ctx)
		}
	}
	return s.avatarFor(ctx, email, size)
}

const avatarMemoKey = "wpgo.avatar.memo"

func (s *Server) avatarFor(ctx context.Context, email string, size int) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return defaultAvatar
	}
	id := s.avatarID(ctx, email) // request memo (site_memo.go): one lookup per email and page
	if id == 0 {
		if b, ok := builtinAvatars[email]; ok {
			return b
		}
		return defaultAvatar
	}
	a, err := s.attachment(ctx, id)
	if err != nil {
		return defaultAvatar
	}
	// Smallest generated size that still covers the requested pixel size (2x for retina).
	best := a.FilePath
	bestW := a.Width
	for _, v := range a.Variants {
		if v.Width >= size*2 && (bestW == 0 || v.Width < bestW) {
			best, bestW = v.FilePath, v.Width
		}
	}
	return s.uploadURL(ctx, best)
}
