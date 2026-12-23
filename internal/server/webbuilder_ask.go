package server

import (
	"context"
	"log"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// The question on the Plugins screen before Pursae Web Builder is turned on or off. Visitors see
// both at once: turning it on moves the site to the Hello Pursae theme (and an empty site to the
// "getting ready" page), turning it off shows built pages without their design. The Activate and
// Deactivate links of the plugin lead here when that is the case; the answers are the plain
// links. The command line, the REST API and MCP act without asking, as for every plugin.

// wbAsk is the question.
type wbAsk struct {
	On        bool   // the plugin is on: turn it off?
	Theme     string // the theme the site uses now
	Empty     bool   // the home page has nothing of its own: visitors get the "getting ready" page
	Pages     int    // published pages and posts made with the builder
	YesURL    string // turn on and switch the theme, or turn off
	KeepURL   string // turn on and keep the theme
	CancelURL string
}

// wbFormNote stands where a form was on a built page while the plugin is off.
const wbFormNote = `<p>The form on this page is not available at the moment.</p>`

const wbAskURL = "/wp-admin/plugins?confirm="

// wbAskLinks points the plugin's Activate or Deactivate link at the question when visitors would see
// the difference.
func (s *Server) wbAskLinks(c *gin.Context, r *pluginRow) {
	ask := wbAskURL + pluginURLSlug(r.Slug)
	if r.Active && s.wbBuiltPages(c) > 0 {
		r.DeactivateURL = ask
	} else if !r.Active && s.settings.String("stylesheet") != wbHelloSlug {
		r.ActivateURL = ask
	}
}

// wbAskFor is the question for this request.
func (s *Server) wbAskFor(c *gin.Context) *wbAsk {
	link := func(action string) string {
		return "/wp-admin/plugins?action=" + action + "&plugin=" + pluginURLSlug(webbuilder.PluginSlug) + "&_wpnonce=" + s.nonce(c, action+"-plugin_"+webbuilder.PluginSlug)
	}
	a := &wbAsk{On: s.wbOn(), CancelURL: "/wp-admin/plugins"}
	if a.On {
		a.Pages, a.YesURL = s.wbBuiltPages(c), link("deactivate")
		return a
	}
	if t := s.installedTheme(s.settings.String("stylesheet")); t != nil {
		a.Theme = t.Name
	}
	q := &siteQuery{Kind: "home"}
	if id := s.settings.Int("page_on_front"); s.settings.String("show_on_front") == "page" && id > 0 {
		q.Kind = "front-page"
		q.Post, _ = s.store.GetPost(c, int64(id))
	}
	a.Empty = !s.wbHomeDesigned(c, q)
	a.YesURL = link("activate")
	a.KeepURL = a.YesURL + "&theme=keep"
	return a
}

// wbBuiltPages counts the published pages and posts whose design is the builder's.
func (s *Server) wbBuiltPages(ctx context.Context) int {
	var n int
	if err := s.store.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM web_builder_docs d JOIN posts p ON p.id = d.post_id
		WHERE d.detached = FALSE AND p.status = 'publish' AND p.type <> $1`, webbuilder.TemplatePostType).Scan(&n); err != nil {
		log.Printf("web builder: counting pages: %v", err)
		return 0
	}
	return n
}
