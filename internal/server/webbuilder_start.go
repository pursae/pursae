package server

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Web Builder › Get Started (themes?page=web-builder-start): the first-run screen of Pursae Web
// Builder for people who have never built a site. The mascot asks one question with these answers:
//
//   - "Build it with AI": an Application Password is created on the spot (the same one AI Access
//     creates, aiConnectFor) and shown once inside a ready message to paste into the AI, with example
//     requests. The screen then watches the site (?status=1) and, once the AI has built something,
//     offers to open it in the editor.
//   - "Set it up step by step" (webbuilder_setup.go): name, logo and style, a design, what is missing.
//   - "I'll design it myself": the Theme Library gallery (the editor bundle in library mode, the same
//     frame as Web Builder › Theme Library); after an import, "Open in the editor" (?open=editor)
//     opens the new front page in the builder.
//
// The first activation of the plugin lands here instead of the generic setup question
// (pluginSetupOnActivate), and so does Theme Builder while the site has no template and the screen
// was never answered. Answering, skipping or opening the editor marks it done (web_builder_start).

const (
	wbStartPageSlug = "web-builder-start"
	wbStartOption   = "web_builder_start" // "done" once the first-run screen was answered or skipped
)

// wbStartURL is Web Builder › Get Started (site-relative).
func wbStartURL() string { return "/wp-admin/themes?page=" + wbStartPageSlug }

// wbStartDone reports whether the first-run screen was answered or skipped.
func (s *Server) wbStartDone() bool { return s.settings.String(wbStartOption) != "" }

func (s *Server) wbStartMarkDone(c *gin.Context) {
	if !s.wbStartDone() {
		_ = s.settings.Set(c.Request.Context(), map[string]any{wbStartOption: "done"})
	}
}

// wbStartPending: the first-run screen should greet this user (the plugin is on, it was never
// answered and the user may build templates).
func (s *Server) wbStartPending(u *store.User) bool {
	return s.wbOn() && !s.wbStartDone() && u != nil && u.Can(webbuilder.TemplateCap, nil)
}

// wbStartPrompts are example requests to the AI (msgids of the admin catalog).
var wbStartPrompts = []string{
	"Build a website for my bakery in Izmir: a home page, our menu, about us and contact. Warm colours, friendly tone.",
	"Make a portfolio site for a wedding photographer with a gallery, prices and a booking form.",
	"Create an online shop look for my handmade jewellery: header, footer, product pages and a cart.",
	"Change the header to dark green and put my phone number and Instagram in the footer.",
}

type wbStartData struct {
	Step        string       // "" (the question) | "ai" | "setup" | "self" | "finish"
	Setup       *wbSetupData // steps "setup" and "finish"
	InSetup     bool         // step "self" inside the setup: it has a next step
	SetupURL    string
	FinishURL   string
	Nonce       string
	CanAI       bool // may create an Application Password with full access (manage_options)
	Connect     *aiConnect
	ConnectErr  string
	Message     string // what to paste into the AI: the connection and the first request
	Prompts     []string
	FrameURL    string // the Theme Library gallery
	ChooseURL   string // back to the question
	AIURL       string
	SelfURL     string
	EditorURL   string // ?open=editor
	StatusURL   string // ?status=1
	SkipURL     string
	BuilderURL  string // Theme Builder (advanced)
	AIAccessURL string
	SkillURL    string
	Baseline    string // wbStartSignature when the page was drawn
}

// wbStartPost is POST /wp-admin/themes: only Get Started posts there.
func (s *Server) wbStartPost(c *gin.Context) {
	if c.Query("action") == "import-demo" { // Themes › Import Demo Content (theme_demo_confirm.go)
		s.themesScreen(c)
		return
	}
	if !s.wbStartPage(c) {
		c.Status(http.StatusNotFound)
	}
}

// wbStartPage runs Get Started when the Themes request asks for it (themesScreen calls it).
func (s *Server) wbStartPage(c *gin.Context) bool {
	if c.Query("page") != wbStartPageSlug {
		return false
	}
	u := currentUser(c)
	if !s.wbOn() || u == nil || !u.Can(webbuilder.TemplateCap, nil) {
		s.wbTBDeny(c)
		return true
	}
	switch {
	case c.Query("status") == "1":
		s.wbStartStatus(c)
		return true
	case c.Query("open") == "editor":
		s.wbStartMarkDone(c)
		c.Redirect(http.StatusFound, s.wbStartEditorTarget(c))
		return true
	case c.Query("open") == "blank":
		s.wbStartBlank(c, u)
		return true
	}
	canAI := u.Can("manage_options", nil)
	d := wbStartData{
		Step: c.Query("step"), Nonce: s.nonce(c, "web-builder-start"), CanAI: canAI, Prompts: wbStartPrompts,
		FrameURL: wbLibraryURL() + "&frame=1", ChooseURL: wbStartURL(), AIURL: wbStartURL() + "&step=ai", SelfURL: wbStartURL() + "&step=self",
		SetupURL: wbStartURL() + "&step=setup", FinishURL: wbStartURL() + "&step=finish", InSetup: c.Query("setup") == "1",
		EditorURL: wbStartURL() + "&open=editor", StatusURL: wbStartURL() + "&status=1", SkipURL: wbStartURL(),
		BuilderURL: wbThemeBuilderURL() + "&from=start", AIAccessURL: "/wp-admin/ai-access", SkillURL: "/wp-admin/ai-access?download=skill",
	}
	if c.Request.Method == http.MethodPost {
		if !s.checkNonce(c, "web-builder-start") {
			s.denyNonce(c)
			return true
		}
		switch c.PostForm("do") {
		case "skip":
			s.wbStartMarkDone(c)
			c.Redirect(http.StatusSeeOther, wbThemeBuilderURL())
			return true
		case "setup":
			if s.wbSetupPost(c, u, &d) {
				return true
			}
		case "connect":
			if !canAI {
				s.wbTBDeny(c)
				return true
			}
			// Shown once, never redirected: the password must not end up in a URL.
			plain, _, err := s.createAppPassword(c, u.ID, "AI site builder", "", appScopeFullAccess)
			if err != nil {
				d.ConnectErr = err.Error()
			} else {
				d.Connect = s.aiConnectFor(c, u.Login, "AI site builder", plain)
				d.Message = s.wbStartMessage(c, d.Connect)
				s.wbStartMarkDone(c)
			}
			d.Step = "ai"
		}
	}
	switch d.Step {
	case "ai":
		if !canAI {
			d.Step = ""
		}
	case "setup", "finish":
		if d.Setup == nil {
			d.Setup = s.wbSetupData(c, u)
		}
		if d.Step == "finish" {
			s.wbStartMarkDone(c)
		}
	case "self":
		s.wbStartMarkDone(c)
	default:
		d.Step = ""
	}
	d.Baseline = s.wbStartSignature(c)
	c.Header("Cache-Control", "no-store")
	s.adminPage(c, "themes?page="+wbStartPageSlug, "Get Started", "appearance_page_"+wbStartPageSlug+" pursae-wb-start",
		"admin/web-builder-start", d)
	return true
}

// wbStartMessage is the text the user pastes into the AI chat: what to connect to, then the
// first request in the user's own words to come.
func (s *Server) wbStartMessage(c *gin.Context, a *aiConnect) string {
	t := func(msg string) string { return s.__(c, msg) }
	return t("Connect to my Pursae website with these details and build it with Pursae Web Builder.") + "\n" +
		a.Chat + "\n\n" + t("My website:") + " "
}

// wbStartSignature summarises the site's builder content (published builder documents and their
// revisions) so the AI screen can tell when the AI has built something.
func (s *Server) wbStartSignature(c *gin.Context) string {
	var n, revs int64
	_ = s.store.Pool.QueryRow(c, `SELECT count(*), coalesce(sum(d.rev), 0) FROM web_builder_docs d
		JOIN posts p ON p.id = d.post_id WHERE p.status = 'publish'`).Scan(&n, &revs)
	return strconv.FormatInt(n, 10) + "." + strconv.FormatInt(revs, 10)
}

// wbStartStatus answers the AI screen's poll: the current signature.
func (s *Server) wbStartStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"signature": s.wbStartSignature(c)})
}

// wbStartEditorTarget is where "Open in the editor" goes: the front page when it is built with the
// builder, else the published front-page template, the header, the most recently changed builder
// page, and finally Theme Builder.
func (s *Server) wbStartEditorTarget(c *gin.Context) string {
	ctx := c.Request.Context()
	built := func(id int64) bool {
		var ok bool
		_ = s.store.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM web_builder_docs d JOIN posts p ON p.id = d.post_id
			WHERE d.post_id = $1 AND p.status <> 'trash' AND p.status <> 'auto-draft')`, id).Scan(&ok)
		return ok
	}
	if s.settings.String("show_on_front") == "page" {
		if id, err := strconv.ParseInt(strings.TrimSpace(s.settings.String("page_on_front")), 10, 64); err == nil && id > 0 && built(id) {
			return wbEditURL(id)
		}
	}
	for _, typ := range []webbuilder.TemplateType{webbuilder.TemplateFrontPage, webbuilder.TemplateLayout, webbuilder.TemplateHeader} {
		ts, err := s.store.WebBuilder().Templates(ctx, store.WBTemplateFilter{Type: typ, Statuses: []string{webbuilder.StatusPublish}, Limit: 1})
		if err == nil && len(ts) > 0 {
			return wbEditURL(ts[0].ID)
		}
	}
	var id int64
	if s.store.Pool.QueryRow(ctx, `SELECT p.id FROM web_builder_docs d JOIN posts p ON p.id = d.post_id
		WHERE p.type = 'page' AND p.status = 'publish' ORDER BY p.modified_at DESC, p.id DESC LIMIT 1`).Scan(&id) == nil && id > 0 {
		return wbEditURL(id)
	}
	return wbThemeBuilderURL()
}

// wbStartRedirect sends Theme Builder to Get Started while the screen was never answered and the
// site has no template at all (a new builder site). It reports whether it redirected.
func (s *Server) wbStartRedirect(c *gin.Context) bool {
	if c.Request.Method != http.MethodGet || c.Query("action") != "" || c.Query("s") != "" || c.Query("template_type") != "" || c.Query("from") != "" ||
		!s.wbStartPending(currentUser(c)) {
		return false
	}
	// The header and footer activation publishes (webbuilder_ready_parts.go) do not count: a site
	// whose only templates are those has not been designed yet.
	ts, err := s.store.WebBuilder().Templates(c.Request.Context(), store.WBTemplateFilter{Limit: 3})
	if err != nil {
		return false
	}
	for _, t := range ts {
		if t.Type != webbuilder.TemplateHeader && t.Type != webbuilder.TemplateFooter {
			return false
		}
	}
	if len(ts) > 2 {
		return false
	}
	c.Redirect(http.StatusFound, wbStartURL())
	return true
}

// wbSitePartTypes are the parts of the editor's checklist with the starter a new one begins from;
// store parts only while Pursae Commerce is on (wbTemplateTypeOffered).
var wbSitePartTypes = []struct {
	Type    webbuilder.TemplateType
	Starter webbuilder.StarterID
}{
	{webbuilder.TemplateHeader, webbuilder.StarterHeader},
	{webbuilder.TemplateFooter, webbuilder.StarterFooter},
	{webbuilder.TemplateFrontPage, webbuilder.StarterBlank},
	{webbuilder.TemplateSinglePost, webbuilder.StarterSingle},
	{webbuilder.TemplateSinglePage, webbuilder.StarterSingle},
	{webbuilder.TemplateArchive, webbuilder.StarterArchive},
	{webbuilder.TemplateSearch, webbuilder.StarterSearch},
	{webbuilder.Template404, webbuilder.StarterBlank},
	{webbuilder.TemplateSingleProduct, webbuilder.StarterProduct},
	{webbuilder.TemplateProductArchive, webbuilder.StarterProductArchive},
}

// wbSiteBootParts is wbSiteBoot with Parts for users who may build templates.
func (s *Server) wbSiteBootParts(c *gin.Context, u *store.User, dyn *webbuilder.DynContext) webbuilder.SiteBoot {
	out := s.wbSiteBoot(c, dyn)
	s.wbBootClasses(&out, u)
	if u != nil && u.Can(webbuilder.TemplateCap, nil) {
		out.Parts = s.wbSiteParts(c)
	}
	return out
}

// wbSiteParts lists the checklist: per type the live template (or the newest draft) and the links
// that edit it or create a new one from its starter. While a site-wide site layout is live it
// stands for the header and the footer: one ready Site Layout entry takes their place.
func (s *Server) wbSiteParts(c *gin.Context) []webbuilder.SitePart {
	all, err := s.store.WebBuilder().Templates(c.Request.Context(), store.WBTemplateFilter{})
	if err != nil {
		return nil
	}
	lb := s.links(c)
	nonce := s.nonce(c, wbTBCreateNonce)
	var layout *store.WBTemplate
	for _, t := range all { // newest first
		if t.Type == webbuilder.TemplateLayout && t.Status == webbuilder.StatusPublish && slices.Contains(t.Conditions, "include/general") {
			layout = t
			break
		}
	}
	var out []webbuilder.SitePart
	for _, pt := range wbSitePartTypes {
		if !s.wbTemplateTypeOffered(pt.Type) {
			continue
		}
		if layout != nil && (pt.Type == webbuilder.TemplateHeader || pt.Type == webbuilder.TemplateFooter) {
			if pt.Type == webbuilder.TemplateHeader {
				out = append(out, webbuilder.SitePart{Type: webbuilder.TemplateLayout, Label: s.wbTemplateTypeLabel(c, webbuilder.TemplateLayout),
					Status: webbuilder.SitePartReady, ID: layout.ID, Edit: lb.HomeURL(wbEditURL(layout.ID))})
			}
			continue
		}
		label := s.wbTemplateTypeLabel(c, pt.Type) // also the title of the template it creates
		q := url.Values{"page": {webbuilder.ThemeBuilderPage}, "action": {"create"}, "type": {string(pt.Type)},
			"starter": {string(pt.Starter)}, "title": {label}, "_wpnonce": {nonce}}
		part := webbuilder.SitePart{Type: pt.Type, Label: label, Status: webbuilder.SitePartMissing,
			Create: lb.HomeURL("/wp-admin/themes?" + q.Encode())}
		for _, t := range all { // newest first
			if t.Type != pt.Type {
				continue
			}
			switch {
			case t.Status == webbuilder.StatusPublish:
				part.Status, part.ID = webbuilder.SitePartReady, t.ID
			case t.Status == "draft" && part.Status == webbuilder.SitePartMissing:
				part.Status, part.ID = webbuilder.SitePartDraft, t.ID
			default:
				continue
			}
			if part.Status == webbuilder.SitePartReady {
				break
			}
		}
		if part.ID > 0 {
			part.Edit = lb.HomeURL(wbEditURL(part.ID))
		}
		out = append(out, part)
	}
	return out
}

// wbStartBlankURL is the gallery's "Start from a blank design" card (the library frame's boot):
// GET with the Get Started nonce, the same shape as Theme Builder's Add New link.
func (s *Server) wbStartBlankURL(c *gin.Context) string {
	return wbStartURL() + "&open=blank&_wpnonce=" + url.QueryEscape(s.nonce(c, "web-builder-start"))
}

// wbStartBlank is "Start from a blank design": Theme Builder's Add New › Front Page › Blank
// (wbTemplateCreate) without the dialog. It creates an empty front-page template as a draft (shown
// on the site's home page once published) and opens it in the builder; Get Started counts as answered.
// A blank draft the user started before and has not saved anything in is opened again.
func (s *Server) wbStartBlank(c *gin.Context, u *store.User) {
	if !s.checkNonce(c, "web-builder-start") {
		s.denyNonce(c)
		return
	}
	s.wbStartMarkDone(c)
	if !s.wbTemplateTypeOffered(webbuilder.TemplateFrontPage) {
		c.Redirect(http.StatusFound, wbThemeBuilderURL())
		return
	}
	if id := s.wbUntouchedBlank(c, u.ID); id > 0 {
		c.Redirect(http.StatusFound, wbEditURL(id))
		return
	}
	t, err := s.store.WebBuilder().CreateTemplate(c, store.NewWBTemplate{Type: webbuilder.TemplateFrontPage,
		Title: s.__(c, "Home page"), Starter: webbuilder.StarterBlank, AuthorID: u.ID})
	if err != nil {
		log.Printf("web builder: blank start: %v", err)
		c.Redirect(http.StatusFound, wbThemeBuilderURL())
		return
	}
	c.Redirect(http.StatusFound, wbEditURL(t.ID))
}

// wbUntouchedBlank is the user's newest blank front-page draft without a design or an autosave, 0 for none.
func (s *Server) wbUntouchedBlank(c *gin.Context, userID int64) int64 {
	wb := s.store.WebBuilder()
	list, err := wb.Templates(c, store.WBTemplateFilter{Type: webbuilder.TemplateFrontPage, Statuses: []string{"draft"}}) // newest first
	if err != nil {
		return 0
	}
	for _, t := range list {
		if t.AuthorID != userID || t.Starter != webbuilder.StarterBlank {
			continue
		}
		if _, err := wb.Doc(c, t.ID); !errors.Is(err, store.ErrNotFound) {
			continue
		}
		if _, err := wb.Draft(c, t.ID, userID); errors.Is(err, store.ErrNotFound) {
			return t.ID
		}
	}
	return 0
}
