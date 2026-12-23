package server

import (
	"context"
	"encoding/json"
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/links"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

type activityItem struct {
	Title, EditURL, When, ISO string
	ViewURL                   string        // the post itself, for users who may not edit it
	Excerpt                   template.HTML // wp.TrimWords output: already escaped
}

type dashboardComment struct {
	ID                                int64
	Author, AuthorURL, Avatar, Status string
	PostTitle, PostEditURL, Link      string
	PostURL                           string
	Excerpt                           template.HTML // wp.TrimWords output: already escaped
}

type dashboardData struct {
	ShowWelcome                       bool
	Posts, Pages, Comments            int
	Pending, Spam, Trash, AllComments int
	Discouraged                       bool
	Future, Published, Drafts         []activityItem
	RecentComments                    []dashboardComment
	QuickDraftNonce                   string
	ClosedNonce, OrderNonce           string
	Normal, Side, Col3, Col4          []string        // widget ids per column, in the user's saved order
	Closed                            map[string]bool // collapsed widgets
	ThemeName                         string
	Health                            healthSummary
	MailSMTP                          template.HTML            // WPGO Mail SMTP widget
	Plugin                            map[string]template.HTML // Wasm plugin widgets by id (plugins_ui.go)
	News                              *dashboardNews           // Pursae News box: the latest release the Hub announced
	Home                              *modernHome              // the Pursae Modern dashboard (admin_dashboard_modern.go)
	Can                               map[string]bool          // which screens the boxes may link to
}

// healthSummary is what the Site Health Status widget shows: the counts of the Site Health tests
// and the score site-health.js's recalculateProgression() draws from them.
type healthSummary struct {
	Good, Recommended, Critical int
	Issues                      int     // recommended + critical
	Class                       string  // green or orange (loading when there are no tests)
	Label                       string  // Good / Should be improved
	Offset                      float64 // stroke-dashoffset of the progress circle
}

// siteHealthSummary runs the checks of the Site Health screen (siteHealth in admin_misc.go) that
// do not need the screen's details and scores them the way site-health.js does.
func (s *Server) siteHealthSummary(ctx context.Context) healthSummary {
	var h healthSummary
	for _, t := range s.healthTests(ctx) {
		switch t.Status {
		case "good":
			h.Good++
		case "recommended":
			h.Recommended++
		default:
			h.Critical++
		}
	}
	if t, ok := s.msHealthTest(ctx); ok {
		switch t.Status {
		case "good":
			h.Good++
		case "recommended":
			h.Recommended++
		default:
			h.Critical++
		}
	}
	h.Issues = h.Recommended + h.Critical
	// site-health.js recalculateProgression().
	total := float64(h.Good) + float64(h.Recommended) + 1.5*float64(h.Critical)
	failed := 0.5*float64(h.Recommended) + 1.5*float64(h.Critical)
	val := 100
	if total > 0 {
		val = 100 - int(math.Ceil(failed/total*100))
	}
	val = max(0, min(100, val))
	h.Offset = math.Round(float64(100-val)/100*math.Pi*180*100) / 100 // r=90: circumference 565.48
	h.Class, h.Label = "orange", "Should be improved"
	if val >= 80 && h.Critical == 0 {
		h.Class, h.Label = "green", "Good"
	}
	return h
}

func (s *Server) dashboard(c *gin.Context) {
	u := currentUser(c)
	if !u.Can("edit_posts", nil) {
		c.Redirect(http.StatusFound, "/wp-admin/profile")
		return
	}
	if w := c.Query("welcome"); w == "0" || w == "1" {
		_ = s.setUserMeta(c, u, "show_welcome_panel", w == "1")
		c.Redirect(http.StatusFound, "/wp-admin/")
		return
	}
	if s.themePanelSimple(u) { // the active theme's panel is the start screen (theme_admin_panel.go)
		s.themePanelHome(c, s.themePanel(), "")
		return
	}
	ctx := c.Request.Context()
	d := dashboardData{QuickDraftNonce: s.nonce(c, "add-post"), ClosedNonce: s.nonce(c, "closedpostboxes"), OrderNonce: s.nonce(c, "meta-box-order"), Discouraged: !s.settings.Bool("blog_public"), ThemeName: s.activeTheme().Name}
	d.Can = map[string]bool{"edit_pages": u.Can("edit_pages", nil), "themes": u.Can("switch_themes", nil) || u.Can("edit_theme_options", nil),
		"manage_options": u.Can("manage_options", nil), "update_core": u.Can("update_core", nil), "moderate": u.Can("moderate_comments", nil)}
	d.Health.Class = "loading" // nothing to show without the screen
	if d.Can["manage_options"] {
		d.Health = s.siteHealthSummary(ctx)
	}
	d.MailSMTP = s.mailSMTPDashboardWidget(c)
	d.ShowWelcome = true
	if v, ok := u.Meta["show_welcome_panel"].(bool); ok {
		d.ShowWelcome = v
	}

	postCounts, _ := s.store.StatusCounts(ctx, "post", 0)
	pageCounts, _ := s.store.StatusCounts(ctx, "page", 0)
	commentCounts, _ := s.store.CommentCounts(ctx)
	d.Posts, d.Pages = postCounts["publish"], pageCounts["publish"]
	d.Comments, d.Pending = commentCounts["approved"], commentCounts["pending"]
	d.Spam, d.Trash = commentCounts["spam"], commentCounts["trash"]
	d.AllComments = d.Comments + d.Pending

	loc := s.loc()
	when := func(t time.Time) string {
		t = t.In(loc)
		now := time.Now().In(loc)
		y, m, dd := now.Date()
		ty, tm, td := t.Date()
		tf := s.settings.String("time_format")
		switch {
		case y == ty && m == tm && dd == td:
			return s.__(c, "Today") + ", " + s.adminDate(c, t, tf)
		case now.AddDate(0, 0, 1).Format("2006-01-02") == t.Format("2006-01-02"):
			return s.__(c, "Tomorrow") + ", " + s.adminDate(c, t, tf)
		case y == ty:
			return s.adminDate(c, t, "M jS") + " " + s.adminDate(c, t, tf)
		}
		return s.adminDate(c, t, "M jS Y") + " " + s.adminDate(c, t, tf)
	}
	title := func(p *store.Post) string {
		if strings.TrimSpace(p.Title) == "" {
			return "(no title)"
		}
		return p.Title
	}

	// Publishing Soon lists the scheduled posts the user may edit (wp_dashboard_recent_posts() with
	// perm "editable"): their own unless they may edit everyone's.
	fq := store.PostQuery{Types: []string{"post"}, Statuses: []string{"future"}, OrderBy: "date", Order: "asc", PerPage: 5}
	if !u.Can("edit_others_posts", nil) {
		fq.AuthorID = u.ID
	}
	future, _, _ := s.store.QueryPosts(ctx, fq)
	for _, p := range future {
		d.Future = append(d.Future, activityItem{Title: title(p), EditURL: links.EditLink(p.ID), When: when(p.Date())})
	}
	published, _, _ := s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"post"}, Statuses: []string{"publish"}, PerPage: 5})
	for _, p := range published {
		it := activityItem{Title: title(p), ViewURL: s.links(ctx).Permalink(p), When: when(p.Date())}
		if u.Can("edit_post", p) {
			it.EditURL = links.EditLink(p.ID)
		}
		d.Published = append(d.Published, it)
	}
	drafts, _, _ := s.store.QueryPosts(ctx, store.PostQuery{Types: []string{"post"}, Statuses: []string{"draft"}, AuthorID: u.ID, OrderBy: "modified", PerPage: 3})
	for _, p := range drafts {
		d.Drafts = append(d.Drafts, activityItem{
			Title: title(p), EditURL: links.EditLink(p.ID), ISO: p.ModifiedAt.In(loc).Format(time.RFC3339),
			When: wp.FormatDate(p.ModifiedAt.In(loc), "F j, Y"), Excerpt: template.HTML(wp.TrimWords(p.Content, 10, "&hellip;")),
		})
	}

	lb := s.links(ctx)
	// wp_dashboard_recent_comments() fetches more than it shows and skips the comments of posts the
	// user may not edit when the post is password protected or not readable to them; Memberships'
	// restricted posts are skipped the same way.
	comments, _ := s.store.RecentComments(ctx, 25, u.Can("moderate_comments", nil))
	for _, cm := range comments {
		if len(d.RecentComments) >= 5 {
			break
		}
		p, err := s.store.GetPost(ctx, cm.PostID)
		if err != nil {
			continue
		}
		if !u.Can("edit_post", p) && (p.Password != "" || !u.Can("read_post", p) || s.gmemHidesComments(ctx, u, p.ID)) {
			continue
		}
		status := "approved"
		if cm.Status == "pending" {
			status = "unapproved"
		}
		author := cm.AuthorName
		if author == "" {
			author = "Anonymous"
		}
		edit := "" // whoever may edit the post may edit its comments
		if u.Can("edit_post", p) {
			edit = links.EditLink(p.ID)
		}
		d.RecentComments = append(d.RecentComments, dashboardComment{
			ID: cm.ID, Author: author, AuthorURL: cm.AuthorURL, Avatar: s.avatarURL(c, cm.AuthorEmail, 50), Status: status,
			PostTitle: title(p), PostEditURL: edit, PostURL: lb.Permalink(p), Link: lb.Permalink(p) + "#comment-" + itoa64(cm.ID),
			Excerpt: template.HTML(wp.TrimWords(cm.Content, 20, "&hellip;")),
		})
	}

	d.News = s.dashboardNewsCached(c)
	d.Closed = userMetaSet(u, "closedpostboxes_dashboard")
	var pluginIDs []string
	pluginIDs, d.Plugin = s.pluginDashboardWidgets(c, u, d.Closed) // Wasm plugins (plugins_ui.go)
	d.Normal, d.Side, d.Col3, d.Col4 = dashboardLayout(u, d.MailSMTP != "", d.Can["manage_options"], pluginIDs...)
	page := "admin/dashboard"
	if adminThemeFor(u).Modern() {
		d.Home = s.modernHome(ctx, u, &d, postCounts["draft"])
		page = "admin/dashboard-modern"
		c.Set("wpgo.screenOptions", modernHomeScreenOptions)
	} else {
		// Drag, collapse and move up/down of the boxes (postbox.js on top of jquery-ui-sortable).
		s.pageAssets(c).Script("postbox").AddInline("postbox", `jQuery(function(){postboxes.add_postbox_toggles(pagenow);});`)
	}
	s.adminPage(c, "", "Dashboard", "index-php", page, d, s.themeLoadNotices(c)...) // theme packages that failed to load (theme_safety.go)
}

// quickDraft saves the Quick Draft box (wp_dashboard_quick_press()).
func (s *Server) quickDraft(c *gin.Context) {
	u := currentUser(c)
	if !u.Can("edit_posts", nil) {
		c.Status(http.StatusForbidden)
		return
	}
	if !s.checkNonce(c, "add-post") {
		s.denyNonce(c)
		return
	}
	title := strings.TrimSpace(c.PostForm("post_title"))
	content := strings.TrimSpace(c.PostForm("content"))
	if title != "" || content != "" {
		content = paragraphsToBlocks(content)
		// Same content_save_pre filter as every other save path: no raw HTML without unfiltered_html.
		if !u.Can("unfiltered_html", nil) {
			content = wp.KsesPost(content)
		}
		p := &store.Post{Type: "post", AuthorID: u.ID, Status: "draft", Title: title, Content: content}
		p.CommentStatus, p.PingStatus = s.newPostDiscussion(p.Type)
		if err := s.store.InsertPost(c, p); err != nil {
			c.String(http.StatusInternalServerError, "Could not save draft.")
			return
		}
		_ = s.store.SetPostTerms(c, p.ID, "category", []int64{int64(s.settings.Int("default_category"))})
		s.afterPostSave(c, p)
	}
	c.Redirect(http.StatusFound, "/wp-admin/")
}

// setUserMeta merges one key into users.meta and the in-memory user.
func (s *Server) setUserMeta(c *gin.Context, u *store.User, key string, value any) error {
	u.Meta[key] = value
	raw, _ := json.Marshal(map[string]any{key: value})
	_, err := s.store.Pool.Exec(c, `UPDATE users SET meta = meta || $2::jsonb WHERE id = $1`, u.ID, raw)
	return err
}

// paragraphsToBlocks wraps plain text the way the editor would store it: one paragraph block per paragraph.
// Content that already has block delimiters is kept as is.
func paragraphsToBlocks(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(text) == "" || strings.Contains(text, "<!-- wp:") {
		return text
	}
	var parts []string
	for _, para := range strings.Split(text, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if strings.HasPrefix(para, "<!--more") && strings.HasSuffix(para, "-->") {
			parts = append(parts, "<!-- wp:more -->\n"+para+"\n<!-- /wp:more -->")
			continue
		}
		para = strings.ReplaceAll(para, "\n", "<br>")
		parts = append(parts, "<!-- wp:paragraph -->\n<p>"+para+"</p>\n<!-- /wp:paragraph -->")
	}
	return strings.Join(parts, "\n\n")
}

// Dashboard widgets and their default columns (normal = left, side = second column).
var dashboardDefaultNormal = []string{"dashboard_site_health", "dashboard_right_now", "dashboard_activity"}
var dashboardDefaultSide = []string{"dashboard_quick_press", "dashboard_primary", "wp_mail_smtp_reports_widget_lite"}

// dashboardLayout applies the user's saved meta-box-order_dashboard (postbox.js drag and move up/down):
// saved ids keep their saved column and position, unknown or missing widgets fall back to their
// default column, so a widget added later still shows up.
// The Site Health box is for those who may open the screen (view_site_health_checks in WordPress).
// extra are more widgets (Wasm plugins'), placed in the normal column by default.
func dashboardLayout(u *store.User, mail, health bool, extra ...string) (normal, side, col3, col4 []string) {
	avail := map[string]bool{}
	for _, id := range extra {
		avail[id] = true
	}
	for _, id := range append(append([]string{}, dashboardDefaultNormal...), dashboardDefaultSide...) {
		avail[id] = (id != "wp_mail_smtp_reports_widget_lite" || mail) && (id != "dashboard_site_health" || health)
	}
	placed := map[string]bool{}
	cols := map[string]*[]string{"normal": &normal, "side": &side, "column3": &col3, "column4": &col4}
	saved, _ := u.Meta["meta-box-order_dashboard"].(map[string]any)
	for _, key := range []string{"normal", "side", "column3", "column4"} {
		str, _ := saved[key].(string)
		for _, id := range strings.Split(str, ",") {
			if id = strings.TrimSpace(id); id != "" && avail[id] && !placed[id] {
				placed[id] = true
				*cols[key] = append(*cols[key], id)
			}
		}
	}
	for _, id := range dashboardDefaultNormal {
		if avail[id] && !placed[id] {
			normal = append(normal, id)
		}
	}
	for _, id := range dashboardDefaultSide {
		if avail[id] && !placed[id] {
			side = append(side, id)
		}
	}
	for _, id := range extra {
		if !placed[id] {
			placed[id] = true
			normal = append(normal, id)
		}
	}
	return
}

// metaBoxOrderAjax is wp_ajax_meta_box_order(): postbox.js saves the box order of a screen after a drag
// or a move up/down. Stored as the user meta meta-box-order_{page} ({"normal": "a,b", "side": "c"}).
func (s *Server) metaBoxOrderAjax(c *gin.Context) {
	// postbox.js sends the nonce as _ajax_nonce (check_ajax_referer also accepts _wpnonce).
	nonce := c.PostForm("_ajax_nonce")
	if nonce == "" {
		nonce = c.PostForm("_wpnonce")
	}
	if !s.checkNonceValue(c, nonce, "meta-box-order") {
		c.String(http.StatusForbidden, "-1")
		return
	}
	page := c.PostForm("page")
	if page == "" || page != sanitizeKey(page) {
		c.String(http.StatusOK, "0")
		return
	}
	order := map[string]string{}
	for loc, ids := range c.PostFormMap("order") {
		if loc = sanitizeKey(loc); loc != "" {
			order[loc] = ids
		}
	}
	u := currentUser(c)
	_ = s.setUserMeta(c, u, "meta-box-order_"+page, order)
	if cols, err := strconv.Atoi(c.PostForm("page_columns")); err == nil && cols > 0 && cols <= 4 {
		_ = s.setUserMeta(c, u, "screen_layout_"+page, cols)
	}
	c.String(http.StatusOK, "1")
}

// dashboardNews is the Pursae News box: the latest core release the Hub announced in /api/v1/index,
// with a digest of its notes (release_notes.go).
type dashboardNews struct {
	Version  string
	NotesURL string // the full notes: the Hub's notes_url, else Dashboard › Updates
	External bool   // NotesURL leaves the site (opened in a new tab)
	// Released: the release date in the site's time zone ("21 November 2026"; month names are
	// translated with the page), ReleasedISO its RFC 3339 form for <time datetime>, Ago "2 hours ago".
	Released, ReleasedISO, Ago string
	Digest                     *notesDigest
	Newer                      bool // newer than the running version
	Behind                     bool // older than the running version: the Hub does not list this release yet
	Fresh                      bool // released in the last two weeks: the "New" badge
	CanUpdate                  bool // Newer and the user may update core: the "Update now" button
}

// dashboardNewsCached reads the cached Hub index only: the Dashboard never waits on the network.
// Nil while the site has not contacted the Hub (or the Hub is off).
func (s *Server) dashboardNewsCached(c *gin.Context) *dashboardNews {
	var idx hubIndex
	if !s.hubCacheGet(c.Request.Context(), s.hubCacheKey("wpgo_hub_index"), &idx) || idx.Core == nil || idx.Core.Latest == "" {
		return nil
	}
	n := &dashboardNews{Version: idx.Core.Latest, NotesURL: "/wp-admin/update-core#release-notes"}
	if u := notesSafeURL(idx.Core.NotesURL); u != "" {
		n.NotesURL, n.External = u, true
	}
	if t, ok := parseReleaseDate(idx.Core.Released); ok {
		now := time.Now()
		n.Released = wp.FormatDate(t.In(s.loc()), "j F Y")
		n.ReleasedISO = t.UTC().Format(time.RFC3339)
		if !t.After(now) {
			n.Ago = strings.Replace(s.__(c, "%s ago"), "%s", wp.HumanTimeDiffN(t, now, s.catalog(c).N), 1)
		}
		n.Fresh = now.Sub(t) < 14*24*time.Hour
	} else if r := strings.TrimSpace(idx.Core.Released); r != "" {
		n.Released = r
	}
	n.Digest = releaseNotesDigest(idx.Core.Notes, notesDigestItems)
	n.Newer = versionLess(Version, idx.Core.Latest)
	n.Behind = versionLess(idx.Core.Latest, Version) // the Hub has not heard of this release yet
	n.Fresh = n.Fresh && !n.Behind
	if !n.External && !currentUser(c).Can("update_core", nil) {
		n.NotesURL = ""
	}
	n.CanUpdate = n.Newer && currentUser(c).Can("update_core", nil)
	return n
}

// parseReleaseDate reads the Hub's release date: RFC 3339, or a plain date (UTC midnight).
func parseReleaseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, true
	}
	return time.Time{}, false
}
