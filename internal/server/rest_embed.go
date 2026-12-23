package server

import (
	"context"
	"crypto/subtle"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// Post passwords --------------------------------------------------------------------------------------

// restPostPassThrottles is each server's per-IP limit on wrong post passwords sent to the REST API: the
// answer tells right from wrong, so without it a short password can be guessed.
var restPostPassThrottles sync.Map // *Server -> *gooThrottle

func (s *Server) restPostPassThrottle() *gooThrottle {
	if t, ok := restPostPassThrottles.Load(s); ok {
		return t.(*gooThrottle)
	}
	t, _ := restPostPassThrottles.LoadOrStore(s, newGooThrottle(20, 10*time.Minute))
	return t.(*gooThrottle)
}

const restPostUnlockedKey = "wpgo.rest.unlocked"

// restPostPassword checks the ?password= of a request against a protected post. The right one opens the
// post's content for the rest of the request (restPostUnlocked). After too many wrong ones from an
// address, no password is accepted from it for a while.
func (s *Server) restPostPassword(c *gin.Context, p *store.Post, password string) bool {
	if restPostUnlocked(c, p) {
		return true
	}
	ip, limit := clientIP(c), s.restPostPassThrottle()
	if p.Password == "" || limit.Blocked(ip) {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(password), []byte(p.Password)) != 1 {
		limit.Fail(ip)
		return false
	}
	c.Set(restPostUnlockedKey, p.ID)
	return true
}

// restPostUnlocked reports whether this request sent the right password of p.
func restPostUnlocked(c *gin.Context, p *store.Post) bool {
	return p != nil && p.ID != 0 && c.GetInt64(restPostUnlockedKey) == p.ID
}

// Avatars ---------------------------------------------------------------------------------------------

// restAvatarURL is an avatar as the API gives it: with the site's address, since a client has no page to
// resolve a path against.
func (s *Server) restAvatarURL(ctx context.Context, email string, size int) string {
	u := s.avatarFor(ctx, email, size)
	if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") {
		u = strings.TrimSuffix(s.settings.String("home"), "/") + u
	}
	return u
}

func (s *Server) restAvatarURLs(ctx context.Context, email string) map[string]string {
	return map[string]string{"24": s.restAvatarURL(ctx, email, 24), "48": s.restAvatarURL(ctx, email, 48), "96": s.restAvatarURL(ctx, email, 96)}
}

// _embed ----------------------------------------------------------------------------------------------

// restUserPublic reports whether the caller may read a user through wp/v2/users/{id} (getUser): oneself,
// anyone for those who list users, else the authors of published content.
func (api *restAPI) restUserPublic(c *gin.Context, id int64) bool {
	if cur := restCurrent(c); cur != nil && (cur.ID == id || cur.Can("list_users", nil)) {
		return true
	}
	var public bool
	_ = api.s.store.Pool.QueryRow(c, `SELECT EXISTS (SELECT 1 FROM posts WHERE author_id = $1 AND status = 'publish' AND type IN ('post','page'))`, id).Scan(&public)
	return public
}

// restPostEmbed is a post in the embed context: what a link to it shows.
func (s *Server) restPostEmbed(c *gin.Context, p *store.Post) map[string]any {
	full, out := s.restPost(c, p, "view"), map[string]any{}
	for _, k := range []string{"id", "date", "slug", "type", "link", "title", "excerpt", "author", "featured_media", "_links"} {
		if v, ok := full[k]; ok {
			out[k] = v
		}
	}
	return out
}

// embedAuthor puts a user into _embedded.author, if the caller could read it on its own.
func (api *restAPI) embedAuthor(c *gin.Context, id int64, emb map[string]any) {
	if id == 0 || !api.restUserPublic(c, id) {
		return
	}
	if u := api.s.displayUser(c.Request.Context(), id); u != nil {
		emb["author"] = []any{api.s.restUser(c, u, "embed")}
	}
}

// embedComment adds what a comment links to as embeddable: its author, its post ("up") and the comment
// it answers. Nothing is embedded that the caller could not read at the link itself.
func (api *restAPI) embedComment(c *gin.Context, cm *store.Comment, p *store.Post, item map[string]any) {
	emb := map[string]any{}
	api.embedAuthor(c, cm.UserID, emb)
	if p != nil && api.readable(c, p) {
		emb["up"] = []any{api.s.restPostEmbed(c, p)}
	}
	if cm.ParentID != 0 {
		parent, err := api.s.store.GetComment(c, cm.ParentID)
		u := restCurrent(c)
		if err == nil && parent.PostID == cm.PostID && (parent.Status == "approved" || canModerate(u) || (u != nil && parent.UserID == u.ID)) {
			emb["in-reply-to"] = []any{api.s.restCommentOf(c, parent, p, "embed")}
		}
	}
	if len(emb) > 0 {
		item["_embedded"] = emb
	}
}

// embedMedia adds the uploader and the post a media item belongs to.
func (api *restAPI) embedMedia(c *gin.Context, a *store.Attachment, item map[string]any) {
	emb := map[string]any{}
	api.embedAuthor(c, a.UploaderID, emb)
	if a.PostID != 0 {
		if p, err := api.s.store.GetPost(c, a.PostID); err == nil && api.readable(c, p) && restBaseFor(p.Type) != "" {
			emb["wp:attached-to"] = []any{api.s.restPostEmbed(c, p)}
		}
	}
	if len(emb) > 0 {
		item["_embedded"] = emb
	}
}
