package server

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/i18n"
)

// Appearance › Themes › Import Demo Content first shows what comes with the demo and what it changes on
// the site; the import starts when that form is sent. The site's title, tagline and front page are the
// owner's: on a site that already has content of its own they stay unless their boxes are ticked.

// demoChoices are the parts of an import the owner decides about.
type demoChoices struct {
	Title bool // the demo's site title and tagline
	Front bool // the demo's home page as the front page, with its other reading settings
}

// demoDefaults are the choices offered: everything on a new site, neither once the site has content.
func (s *Server) demoDefaults(ctx context.Context) demoChoices {
	own := s.siteHasOwnContent(ctx)
	return demoChoices{Title: !own, Front: !own}
}

// sampleSlugs are the slugs of the first post and page a new site gets, in English and in its language.
func (s *Server) sampleSlugs() (post, page []string) {
	cat := s.lang.Catalog(s.siteLocale())
	return []string{"hello-world", installSlug(cat.T("Hello world!"), "hello-world")},
		[]string{"sample-page", installSlug(cat.T("Sample Page"), "sample-page")}
}

// siteHasOwnContent reports whether somebody wrote a page, post or product: not the untouched samples of
// the installer, the store's own pages or demo content. True on a read error.
func (s *Server) siteHasOwnContent(ctx context.Context) bool {
	posts, pages := s.sampleSlugs()
	pages = append(pages, "privacy-policy")
	shop := []int64{}
	for _, p := range gooPages {
		if id := s.gooPageID(p.Key); id > 0 {
			shop = append(shop, id)
		}
	}
	var own bool
	err := s.store.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE type IN ('post', 'page', 'product')
		AND status NOT IN ('auto-draft', 'trash') AND coalesce(meta->>$1, '') = '' AND NOT (id = ANY($4))
		AND NOT (updated_at - created_at < interval '5 seconds' AND ((type = 'post' AND slug = ANY($2)) OR (type = 'page' AND slug = ANY($3)))))`,
		demoMetaKey, posts, pages, shop).Scan(&own)
	return err != nil || own
}

type demoPart struct {
	N    int
	Text string
}

type demoConfirmData struct {
	Theme              *Theme
	Set                string // the name of a bundled theme's set
	SetSlug            string
	Action             string // the form's address
	BackURL            string
	Parts              []demoPart
	Activates          bool   // the theme is not the active one yet
	Replaces           string // the set on the site that goes first
	HasTitle, HasFront bool
	Title, NewTitle    string
	Tagline, NewTag    string
	Home               string // the title of the demo's front page ("": the latest posts)
	Default            demoChoices
	Own                bool
}

// demoParts counts what a demo brings, most important first.
func (s *Server) demoParts(c *gin.Context, d *themeDemo) []demoPart {
	var parts []demoPart
	add := func(n int, one, many string) {
		if n > 0 {
			parts = append(parts, demoPart{n, i18n.Sprintf(s.catalog(c).N(one, many, n), strconv.Itoa(n))})
		}
	}
	add(len(d.Pages), "%s page", "%s pages")
	add(len(d.Posts), "%s post", "%s posts")
	if len(d.Store) > 0 {
		var g gooDemo
		if json.Unmarshal(d.Store, &g) == nil {
			add(len(g.Products), "%s product", "%s products")
			add(len(g.Coupons), "%s coupon", "%s coupons")
		}
	}
	if len(d.Forum) > 0 {
		var f struct {
			Forums []json.RawMessage `json:"forums"`
			Topics []json.RawMessage `json:"topics"`
		}
		if json.Unmarshal(d.Forum, &f) == nil {
			add(len(f.Forums), "%s forum", "%s forums")
			add(len(f.Topics), "%s topic", "%s topics")
		}
	}
	add(len(d.Media), "%s image", "%s images")
	add(len(d.Categories)+len(d.Tags), "%s category or tag", "%s categories and tags")
	add(len(d.Menus), "%s menu", "%s menus")
	n := 0
	for _, w := range d.Widgets {
		n += len(w)
	}
	add(n, "%s widget", "%s widgets")
	return parts
}

// themeDemoConfirm is the screen before an import. set is nil for a package theme.
func (s *Server) themeDemoConfirm(c *gin.Context, t *Theme, set *themeDemoSet) {
	d, back := (*themeDemo)(nil), "/wp-admin/themes"
	q := url.Values{"action": {"import-demo"}, "stylesheet": {t.Slug}, "_wpnonce": {s.nonce(c, "import-demo_"+t.Slug)}}
	data := &demoConfirmData{Theme: t, Activates: s.activeTheme().Slug != t.Slug}
	if set != nil {
		back = demoChooserURL(t.Slug)
		q.Set("demo", set.Slug)
		src, err := s.bundledDemoSource(t, set)
		if err != nil {
			c.Redirect(http.StatusFound, back+"&error="+url.QueryEscape("The demo content could not be imported: "+err.Error()))
			return
		}
		d, data.Set, data.SetSlug = src.Demo, set.Name, set.Slug
		if cur := s.importedDemoSet(t); cur != nil && cur.Slug != set.Slug {
			data.Replaces = cur.Name
		}
	} else {
		var err error
		if d, err = themeDemoOf(t); err != nil || d == nil {
			msg := "This theme has no demo content."
			if err != nil {
				msg = err.Error()
			}
			c.Redirect(http.StatusFound, back+"?error="+url.QueryEscape("The demo content could not be imported: "+msg))
			return
		}
	}
	data.Action, data.BackURL = "/wp-admin/themes?"+q.Encode(), back
	data.Parts = s.demoParts(c, d)
	text := func(k string) (string, bool) {
		v, ok := d.Options[k].(string)
		return strings.TrimSpace(czTagRe.ReplaceAllString(v, "")), ok
	}
	var hasName, hasTag bool
	data.NewTitle, hasName = text("blogname")
	data.NewTag, hasTag = text("blogdescription")
	data.HasTitle = hasName || hasTag
	data.Title, data.Tagline = s.settings.String("blogname"), s.settings.String("blogdescription")
	if !hasName {
		data.NewTitle = data.Title
	}
	if !hasTag {
		data.NewTag = data.Tagline
	}
	for _, p := range d.Pages {
		if p.FrontPage {
			data.Home, data.HasFront = p.Title, true
		}
	}
	data.HasFront = data.HasFront || s.settings.String("show_on_front") == "page"
	data.Own = s.siteHasOwnContent(c.Request.Context())
	data.Default = demoChoices{Title: !data.Own, Front: !data.Own}
	s.adminPage(c, "themes", "Import Demo Content", "themes-php wpgo-demo-confirm", "admin/theme-demo-confirm", data)
}

// demoFormChoices reads the confirm form.
func demoFormChoices(c *gin.Context) demoChoices {
	return demoChoices{Title: c.PostForm("demo_title") == "1", Front: c.PostForm("demo_front") == "1"}
}

// demoRemovedNotices are the notices after Remove Demo Content: what went, what stayed and why.
func (s *Server) demoRemovedNotices(c *gin.Context) []notice {
	ctx, u := c.Request.Context(), currentUser(c)
	msg := template.HTMLEscapeString(s.__(c, "Demo content removed."))
	if n, _ := strconv.Atoi(c.Query("trashed")); n > 0 {
		msg += " " + template.HTMLEscapeString(i18n.Sprintf(s.catalog(c).N("%s item was moved to the Trash.", "%s items were moved to the Trash.", n), strconv.Itoa(n)))
	}
	out := []notice{{Type: "success", Message: template.HTML(msg), Dismissible: true}}
	var links []string
	for _, f := range strings.Split(c.Query("kept"), ",") {
		id, _ := strconv.ParseInt(f, 10, 64)
		p, err := s.store.GetPost(ctx, id)
		if id < 1 || err != nil || !u.Can("edit_post", p) {
			continue
		}
		title := defaultStr(p.Title, s.__(c, "(no title)"))
		links = append(links, `<a translate="no" href="/wp-admin/post?post=`+strconv.FormatInt(id, 10)+`&amp;action=edit">`+template.HTMLEscapeString(title)+`</a>`)
	}
	if len(links) > 0 {
		out = append(out, notice{Type: "info", Dismissible: true, Message: template.HTML(template.HTMLEscapeString(
			s.__(c, "These stayed because you had changed them, with the images, categories and menus they use:")) + " " + strings.Join(links, ", "))})
	}
	var labels []string
	for _, l := range c.QueryArray("setting") {
		if demoSettingLabels[l] {
			labels = append(labels, template.HTMLEscapeString(s.__(c, l)))
		}
	}
	if len(labels) > 0 {
		out = append(out, notice{Type: "info", Dismissible: true, Message: template.HTML(template.HTMLEscapeString(
			s.__(c, "These settings were changed after the import and stay as they are:")) + " " + strings.Join(labels, ", "))})
	}
	return out
}

// demoSettingLabels are the labels removeDemo reports.
var demoSettingLabels = map[string]bool{"Site Title": true, "Tagline": true, "Blog pages show at most": true, "Date Format": true,
	"Your homepage displays": true, "Customizer": true, "Pursae Commerce settings": true}

// query carries a removal to the Themes screen (demoRemovedNotices).
func (r *demoRemoval) query() string {
	q := url.Values{"demo": {"removed"}}
	if r.Trashed > 0 {
		q.Set("trashed", strconv.Itoa(r.Trashed))
	}
	var ids []string
	for i, k := range r.Kept {
		if i == 50 { // the address has to stay short
			break
		}
		ids = append(ids, strconv.FormatInt(k.ID, 10))
	}
	if len(ids) > 0 {
		q.Set("kept", strings.Join(ids, ","))
	}
	if len(r.Settings) > 0 {
		q["setting"] = r.Settings
	}
	return q.Encode()
}

var errDemoNotActive = errors.New("Activate the theme before importing its demo content.")

// demoActivate makes t the active theme before its demo comes in (the confirm screen says so).
func (s *Server) demoActivate(c *gin.Context, t *Theme) error {
	if s.activeTheme().Slug == t.Slug {
		return nil
	}
	if u := currentUser(c); u == nil || !u.Can("switch_themes", nil) {
		return errDemoNotActive
	}
	return s.switchTheme(c.Request.Context(), t.Slug)
}
