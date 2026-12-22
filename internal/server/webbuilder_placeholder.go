package server

import (
	"bytes"
	"context"
	"html/template"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// The default front page: while Pursae Web Builder is on with Hello Pursae and the home page has no
// design yet, "/" shows a short page instead of an empty theme (other/maketler/wb-varsayilan-onsayfa.html).
//
//   - Who may design the site (edit_theme_options) sees the three steps and the way to Get Started,
//     in their own language, never cached.
//   - Everyone else sees "This site is getting ready" in the site's language; the page is cached like
//     the home page it stands for (tag "home"), and asks search engines not to index it.
//
// The site "has a design" (wbHomeDesigned) when a published template (any type but popup) has
// content, or the static front page (Settings › Reading) has content, built with Web Builder or not,
// or the home page lists posts the site wrote (the installer's untouched sample post does not count).
// The header and footer that activation publishes (webbuilder_ready_parts.go) count only once
// someone changed and republished them. Empty means: no text and no picture, video, frame, form or
// drawing in the published HTML; an empty canvas published from the editor brings this page back.
// Server-rendered, no script and nothing loaded from elsewhere.

// wbPlaceholder serves the default front page when it applies; it reports whether it did.
func (s *Server) wbPlaceholder(c *gin.Context, v *siteView) bool {
	q := v.Q
	if q == nil || (q.Kind != "home" && q.Kind != "front-page") || q.Feed != "" || q.Paged > 1 || q.Preview || q.Forum != "" ||
		!s.wbFrontOn() || v.Theme == nil || v.Theme.Slug != wbHelloSlug {
		return false
	}
	if s.wbHomeDesigned(c.Request.Context(), q) {
		return false
	}
	u := currentUser(c)
	admin := u != nil && u.Can("edit_theme_options", nil)
	cat := s.lang.Catalog(s.siteLocale())
	if admin {
		cat = s.catalog(c)
	}
	tr := func(msgid string) string {
		if t, ok := cat.Lookup(msgid); ok {
			return t
		}
		return msgid
	}
	d := wbPlaceholderData{Admin: admin, Lang: strings.ReplaceAll(s.siteLocale(), "_", "-"), SiteName: s.settings.String("blogname"),
		Tagline: s.settings.String("blogdescription"), StartURL: wbStartURL(), DashURL: "/wp-admin/", T: tr, Logo: s.wbPlaceholderLogo(c)}
	d.Built = template.HTML(strings.Replace(template.HTMLEscapeString(tr("Built with %s")), "%s", `<a href="https://pursae.com/">Pursae</a>`, 1))
	var b bytes.Buffer
	if err := wbPlaceholderTmpl.Execute(&b, d); err != nil {
		return false
	}
	c.Header("X-Robots-Tag", "noindex")
	if admin {
		c.Header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0, private")
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", b.Bytes())
	return true
}

// wbHomeDesigned reports whether the home page shows a design (see the file comment).
func (s *Server) wbHomeDesigned(ctx context.Context, q *siteQuery) bool {
	wb := s.store.WebBuilder()
	if q.Kind == "front-page" && q.Post != nil {
		if d, err := wb.Doc(ctx, q.Post.ID); err == nil && d != nil {
			if !wbEmptyHTML(d.HTML) {
				return true
			}
		} else if !wbEmptyHTML(q.Post.Content) {
			return true // a static front page written in the block editor
		}
	}
	if q.Kind == "home" && s.wbHasOwnPosts(ctx) {
		return true // a blog: turning Web Builder on must not take its posts off the home page
	}
	list, err := wb.Templates(ctx, store.WBTemplateFilter{Statuses: []string{webbuilder.StatusPublish}})
	if err != nil {
		return true // on a read error show the site, not the placeholder
	}
	for _, t := range list {
		if t.Type == webbuilder.TemplatePopup {
			continue
		}
		if d, err := wb.Doc(ctx, t.ID); err == nil && d != nil && !wbEmptyHTML(d.HTML) && !s.wbStockPart(t.ID, d.Rev) {
			return true
		}
	}
	return false
}

// wbHasOwnPosts reports whether a published post other than the installer's sample ("Hello world!",
// never edited) exists; true on a read error, which shows the site.
func (s *Server) wbHasOwnPosts(ctx context.Context) bool {
	const title = "Hello world!"
	var own bool
	err := s.store.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE type = 'post' AND status = 'publish'
		AND NOT (slug IN ($1, $2) AND updated_at - created_at < interval '5 seconds'))`,
		"hello-world", installSlug(s.lang.Catalog(s.siteLocale()).T(title), "hello-world")).Scan(&own)
	return err != nil || own
}

var (
	wbMediaRe = regexp.MustCompile(`(?i)<(img|picture|video|audio|iframe|svg|canvas|form|input|object|embed)\b`)
	wbTagRe   = regexp.MustCompile(`(?s)<!--.*?-->|<style\b.*?</style>|<script\b.*?</script>|<[^>]*>`)
)

// wbEmptyHTML reports whether published HTML shows nothing: no text and no media.
func wbEmptyHTML(h string) bool {
	if wbMediaRe.MatchString(h) {
		return false
	}
	t := wbTagRe.ReplaceAllString(h, "")
	t = strings.NewReplacer("&nbsp;", "", "&#160;", "").Replace(t)
	return strings.TrimSpace(t) == ""
}

// wbPlaceholderLogo is the site logo (the theme's custom logo, else the site_logo setting), "" for none.
func (s *Server) wbPlaceholderLogo(c *gin.Context) template.HTML {
	id := int64(modInt(s.themeMods(wbHelloSlug), "custom_logo", 0))
	if id == 0 {
		id = int64(s.settings.Int("site_logo"))
	}
	if id == 0 {
		return ""
	}
	a, err := s.store.GetAttachment(c.Request.Context(), id)
	if err != nil {
		return ""
	}
	img := *a
	if img.Alt == "" {
		img.Alt = s.settings.String("blogname")
	}
	return s.attachmentImage(c.Request.Context(), &img, "medium", "wbp-logo")
}

type wbPlaceholderData struct {
	Admin                   bool
	Lang, SiteName, Tagline string
	StartURL, DashURL       string
	Logo, Built             template.HTML // Built: "Built with Pursae", the link in the translation
	T                       func(string) string
}

var wbPlaceholderTmpl = template.Must(template.New("wbp").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{if .SiteName}}{{.SiteName}} — {{end}}{{if .Admin}}{{call .T "Pursae Web Builder is installed"}}{{else}}{{call .T "This site is getting ready"}}{{end}}</title>
<style>
:root{--ink:#16171a;--ink-2:#50575e;--muted:#8c8f94;--line:#e2e4e7;--bg:#f6f7f7;--blue:#4c60ef;--blue-ink:#3a4bd6}
*{box-sizing:border-box}html,body{margin:0}
body{min-height:100vh;display:flex;flex-direction:column;background:var(--bg);color:var(--ink);font:16px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",sans-serif;-webkit-font-smoothing:antialiased}
main{flex:1;display:grid;place-items:center;padding:64px 24px}
.card{width:min(640px,100%);padding:48px 48px 40px;border:1px solid var(--line);background:#fff;text-align:center}
.mark{width:64px;height:64px;margin:0 auto 24px;display:block}
.wbp-logo{display:block;max-width:200px;max-height:80px;width:auto;height:auto;margin:0 auto 24px}
.eyebrow{margin:0 0 10px;color:var(--muted);font-size:12px;font-weight:600;letter-spacing:.08em;text-transform:uppercase}
h1{margin:0 0 12px;font-size:30px;line-height:1.2;letter-spacing:-.015em}
.lead{margin:0 auto;max-width:460px;color:var(--ink-2)}
.tagline{margin:0 0 12px;color:var(--ink-2);font-size:14px}
.admin{margin-top:32px;text-align:left}
.steps{margin:0;padding:0;list-style:none;border-top:1px solid var(--line)}
.steps li{display:flex;gap:14px;align-items:flex-start;padding:14px 0;border-bottom:1px solid var(--line)}
.steps .n{flex:none;display:grid;place-items:center;width:26px;height:26px;background:var(--ink);color:#fff;font-size:13px;font-weight:600}
.steps strong{display:block;font-size:15px}.steps .d{color:var(--ink-2);font-size:14px}
.actions{display:flex;flex-wrap:wrap;gap:10px;margin-top:24px}
.btn{display:inline-flex;align-items:center;justify-content:center;height:44px;padding:0 20px;border:1px solid var(--blue);background:var(--blue);color:#fff;font-size:15px;font-weight:500;text-decoration:none}
.btn:hover{background:var(--blue-ink);border-color:var(--blue-ink)}
.btn--line{background:#fff;color:var(--blue)}.btn--line:hover{background:#f0f2fe;color:var(--blue-ink)}
.note{margin:18px 0 0;color:var(--muted);font-size:13px}
footer{padding:20px 24px 28px;color:var(--muted);font-size:13px;text-align:center}footer a{color:var(--ink-2)}
@media (max-width:560px){.card{padding:36px 22px 28px}h1{font-size:25px}.btn{width:100%}}
</style>
</head>
<body class="wb-placeholder{{if not .Admin}} is-visitor{{end}}">
<main>
	<div class="card">
		{{if .Logo}}{{.Logo}}{{else}}<svg class="mark" viewBox="0 0 64 64" aria-hidden="true"><path d="M14 59C13.2 50 12.6 38 13 28C13.5 15.5 22.6 7 34 7C45.6 7 55 16 55 27C55 38.5 45.6 47 34 47L27.5 47C22.5 47 18.6 50.6 14 59Z" fill="none" stroke="#16171A" stroke-width="4.2" stroke-linejoin="round"/><ellipse cx="30" cy="24.5" rx="3.1" ry="4.1" fill="#16171A"/><ellipse cx="41.5" cy="24.5" rx="3.1" ry="4.1" fill="#16171A"/></svg>{{end}}
		{{if .SiteName}}<p class="eyebrow">{{.SiteName}}</p>{{end}}
		{{if .Admin}}<h1>{{call .T "Pursae Web Builder is installed"}}</h1>
		<p class="lead">{{call .T "Your site has no design yet, so visitors see a short “getting ready” page. Set it up from the admin panel: it takes a few minutes."}}</p>
		<div class="admin">
			<ol class="steps">
				<li><span class="n">1</span><div><strong>{{call .T "Pick a design or start blank"}}</strong><span class="d">{{call .T "Ready-made designs come with pages, a menu and a footer."}}</span></div></li>
				<li><span class="n">2</span><div><strong>{{call .T "Change the texts, photos and colours"}}</strong><span class="d">{{call .T "Click anything on the page in the editor to change it."}}</span></div></li>
				<li><span class="n">3</span><div><strong>{{call .T "Publish"}}</strong><span class="d">{{call .T "This page goes away by itself when your first design is live."}}</span></div></li>
			</ol>
			<div class="actions">
				<a class="btn" href="{{.StartURL}}">{{call .T "Set up my site"}}</a>
				<a class="btn btn--line" href="{{.DashURL}}">{{call .T "Go to the dashboard"}}</a>
			</div>
			<p class="note">{{call .T "Only you see these steps because you are logged in. Visitors see the short page."}}</p>
		</div>{{else}}<h1>{{call .T "This site is getting ready"}}</h1>
		{{if .Tagline}}<p class="tagline">{{.Tagline}}</p>{{end}}
		<p class="lead">{{call .T "We are building something new here. Please check back soon."}}</p>{{end}}
	</div>
</main>
<footer>{{.Built}}</footer>
</body>
</html>
`))
