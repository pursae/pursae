package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/wp"
)

// templates holds the admin and theme template sets. Each page is a uniquely named
// template ("admin/dashboard", "theme/single"), so one set per area is enough.
//
// Sets are parsed on first use, not at start-up: the parsed trees of the admin and of every bundled
// theme took about 8 MiB of heap, resident for the life of the process although a site shows one theme
// and most servers answer no admin request for hours. A set that fails to parse is remembered in
// failed so it is logged once, not parsed again on every request.
type templates struct {
	s      *Server
	mu     sync.Mutex
	admin  *template.Template
	themes map[string]*template.Template // by theme slug, filled on first use
	failed map[string]bool               // theme slugs whose templates did not parse
}

func newTemplates(s *Server) (*templates, error) {
	return &templates{s: s, themes: map[string]*template.Template{}, failed: map[string]bool{}}, nil
}

// load drops every parsed set and parses again the ones that were in use (and the themes named in
// slugs), so a template that does not parse is reported to the caller, as the theme file editor and
// the theme installer need. Sets that were never used stay unparsed until their first use. With
// WebDir set the templates are read from disk on each request, so an edit shows without a restart.
func (t *templates) load(slugs ...string) error {
	t.mu.Lock()
	hadAdmin := t.admin != nil
	want := map[string]bool{}
	for slug := range t.themes {
		want[slug] = true
	}
	t.admin, t.themes, t.failed = nil, map[string]*template.Template{}, map[string]bool{}
	t.mu.Unlock()
	for _, slug := range slugs {
		want[slug] = true
	}
	if hadAdmin {
		admin, err := t.loadAdmin()
		if err != nil {
			return err
		}
		t.mu.Lock()
		t.admin = admin
		t.mu.Unlock()
	}
	for slug := range want {
		set, err := t.loadTheme(slug)
		if err != nil {
			return err
		}
		if set == nil {
			continue
		}
		t.mu.Lock()
		t.themes[slug] = set
		t.mu.Unlock()
	}
	return nil
}

// loadAdmin parses the admin templates (web/admin/templates).
func (t *templates) loadAdmin() (*template.Template, error) {
	admin, err := parseTree(t.s.web, "admin/templates", t.adminFuncs())
	if err != nil {
		return nil, fmt.Errorf("admin templates: %w", err)
	}
	return admin, nil
}

// loadTheme parses the templates of the theme with this slug; nil when there is no such theme, it has
// no template set (custom), or a theme package's templates are broken (logged, never a reason to fail).
func (t *templates) loadTheme(slug string) (*template.Template, error) {
	for _, th := range t.s.themeList() {
		if th.Slug != slug || th.Custom {
			continue
		}
		if th.Package != nil { // a theme package: a broken one is logged, never a reason to fail
			set, err := parsePackageTemplates(t.s.web, "themes/"+th.Slug+"/templates", t.funcs())
			if err != nil {
				log.Printf("theme package %s templates: %v", th.Slug, err)
				return nil, nil
			}
			return set, nil
		}
		set, err := parseTree(t.s.web, "themes/"+th.Slug+"/templates", t.funcs())
		if err != nil {
			return nil, fmt.Errorf("theme %s templates: %w", th.Slug, err)
		}
		return set, nil
	}
	return nil, nil
}

func parseTree(fsys fs.FS, dir string, funcs template.FuncMap) (*template.Template, error) {
	root := template.New("").Funcs(funcs)
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if _, err := root.New(p).Parse(string(b)); err != nil {
			return err
		}
		return nil
	})
	return root, err
}

func (t *templates) get(theme bool) *template.Template {
	return t.getTheme(theme, defaultTheme)
}

func (t *templates) getTheme(theme bool, slug string) *template.Template {
	if t.s.cfg.WebDir != "" {
		_ = t.load()
	}
	if !theme {
		return t.adminSet()
	}
	if set := t.themeSet(slug); set != nil {
		return set
	}
	return t.themeSet(defaultTheme)
}

// adminSet returns the admin templates, parsing them on first use. Parsing runs outside the lock (it
// calls back into the server for its function map); if two requests race, the first stored set wins.
func (t *templates) adminSet() *template.Template {
	t.mu.Lock()
	set := t.admin
	t.mu.Unlock()
	if set != nil {
		return set
	}
	set, err := t.loadAdmin()
	if err != nil {
		log.Printf("template reload: %v", err)
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.admin == nil {
		t.admin = set
	}
	return t.admin
}

// themeSet returns the template set of a theme, parsing it on first use; nil for an unknown theme.
func (t *templates) themeSet(slug string) *template.Template {
	t.mu.Lock()
	set, bad := t.themes[slug], t.failed[slug]
	t.mu.Unlock()
	if set != nil || bad {
		return set
	}
	set, err := t.loadTheme(slug)
	if err != nil {
		log.Printf("template reload: %v", err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if set == nil {
		t.failed[slug] = true
		return nil
	}
	if cur := t.themes[slug]; cur != nil {
		return cur
	}
	t.themes[slug] = set
	return set
}

func (s *Server) renderAdminTemplate(c *gin.Context, status int, name string, data any) {
	s.renderTemplate(c, status, s.tmpl.get(false), name, data)
}

func (s *Server) renderTemplate(c *gin.Context, status int, set *template.Template, name string, data any) {
	s.renderTemplateFiltered(c, status, set, name, data, false)
}

// renderTemplateFiltered renders a template; site pages (front) also pass Gooike's embed blocking.
func (s *Server) renderTemplateFiltered(c *gin.Context, status int, set *template.Template, name string, data any, front bool) {
	var buf bytes.Buffer
	if err := set.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
		lastRenderError.Store(err.Error())
		c.String(http.StatusInternalServerError, "Template error")
		return
	}
	out := buf.Bytes()
	if bytes.Contains(out, []byte(blockStylesMarker)) { // a theme with per-block core styles (Theme.BlockStyles)
		out = s.blockStylesFor(data, out)
	}
	if !front && strings.HasPrefix(name, "admin/login") && !strings.HasPrefix(name, "admin/login-adminsec") {
		out = s.withLoginLanguageSwitcher(c, out) // wp-login's language dropdown (i18n.go)
	}
	if front {
		out = s.mediaRefreshHTML(c, out) // replaced files' versions and new names, focal points (media_front.go)
		out = s.gooikeFilterPage(c, out) // Gooike: YouTube, Vimeo and Maps iframes wait for consent
	} else {
		out = s.translateAdminPage(c, out) // the admin in the user's language (i18n.go)
	}
	c.Data(status, "text/html; charset=UTF-8", s.asStripVersion(c, s.golylangHTML(c, out)))
}

// funcs are the functions of every template set except the admin's: themes (bundled, packages,
// library previews), ACF blocks and the plugins' own templates. Their setting* functions read only
// the public settings (themeSettingFuncs); adminFuncs adds full access for the core admin screens.
func (t *templates) funcs() template.FuncMap {
	s := t.s
	m := themeTemplateFuncs() // nav_menu, dynamic_sidebar, theme_mod, … (theme_package.go)
	for k, f := range t.coreFuncs(s) {
		m[k] = f
	}
	for k, f := range s.acfgoTemplateFuncs() { // get_field, have_rows, … (acfgo_api.go)
		m[k] = f
	}
	for k, f := range s.golylangTemplateFuncs() { // pll_* template functions
		m[k] = f
	}
	for k, f := range s.gooTemplateFuncs() { // Goocommerce: goo_cart_link, goo_mini_cart, … (goo_theme.go)
		m[k] = f
	}
	for k, f := range s.forumTemplateFuncs() { // Pursae Forum: forum_url, forum_user_menu, … (forum_funcs.go)
		m[k] = f
	}
	return m
}

// adminFuncs are the functions of the core admin templates (web/admin/templates, embedded in the
// binary): funcs with setting* reading any setting, since the option screens show private values.
func (t *templates) adminFuncs() template.FuncMap {
	m := t.funcs()
	for k, f := range t.s.adminSettingFuncs() {
		m[k] = f
	}
	return m
}

// coreFuncs are the functions every template set shares; setting* read the public settings only.
func (t *templates) coreFuncs(s *Server) template.FuncMap {
	m := template.FuncMap{
		"customizerOn":      func() bool { return !s.wbOn() }, // the Customizer is hidden while the Web Builder is active
		"customizeURL":      s.customizeURL,
		"wbThemeBuilderURL": wbThemeBuilderURL,
		"safe":              func(v string) template.HTML { return template.HTML(v) },
		// cspNonce is the nonce attribute of a trusted <script> (csp_nonce.go): <script {{cspNonce}}>.
		"cspNonce": func() template.HTMLAttr { return template.HTMLAttr(strings.TrimSpace(cspNonceAttr())) },
		"kses":     func(v string) template.HTML { return template.HTML(wp.KsesPost(v)) }, // wp_kses_post()
		"safeURL":  func(v string) template.URL { return template.URL(v) },
		"safeAttr": func(v string) template.HTMLAttr {
			return template.HTMLAttr(v)
		},
		"json": func(v any) template.JS {
			b, _ := json.Marshal(v)
			return template.JS(b)
		},
		"date": func(t time.Time, format string) string {
			if format == "" {
				format = s.settings.String("date_format")
			}
			return wp.FormatDate(t.In(s.loc()), format)
		},
		"dateFormat": func() string { return s.settings.String("date_format") },
		"timeFormat": func() string { return s.settings.String("time_format") },
		"plural": func(n int, one, many string) string {
			if n == 1 {
				return strings.Replace(one, "%s", "1", 1)
			}
			return strings.Replace(many, "%s", strconv.Itoa(n), 1)
		},
		"num": func(n any) string {
			switch v := n.(type) {
			case int64:
				return formatNumber(int(v))
			case int:
				return formatNumber(v)
			}
			return fmt.Sprint(n)
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"seq": func(a, b int) []int {
			var out []int
			for i := a; i <= b; i++ {
				out = append(out, i)
			}
			return out
		},
		"query":     func(v string) string { return url.QueryEscape(v) },
		"loginURL":  func() string { return s.loginPath() }, // wp_login_url(): AdminSecGo may move it
		"repeat":    strings.Repeat,
		"contains":  strings.Contains,
		"lower":     strings.ToLower,
		"texturize": func(v string) template.HTML { return template.HTML(wp.Texturize(wp.EscText(v))) },
		"dict": func(kv ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				m[fmt.Sprint(kv[i])] = kv[i+1]
			}
			return m
		},
		"version": func() string { return Version },
		// brandStockLogo: the logo is the stock Pursae mark, drawn inline and animated on the login
		// screens; false when the Hub replaced it with another image (brand_mascot.go).
		"brandStockLogo": s.brandStockLogo,
		"list":           func(v ...string) []string { return v },
		"split":          strings.Split,
		"checklist": func(it checklistItem, idx int, disabled ...bool) template.HTML {
			return checklistHTML(it, idx, disabled...)
		},
		"ucfirst": func(v string) string {
			if v == "" {
				return v
			}
			return strings.ToUpper(v[:1]) + v[1:]
		},
		"trimSlash": func(v string) string { return strings.TrimRight(v, "/") },
	}
	for k, f := range s.themeSettingFuncs() { // setting, settingStr, …: public settings only (theme_template_settings.go)
		m[k] = f
	}
	return m
}

// formatNumber is number_format_i18n() for English: thousands separated by commas.
func formatNumber(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func urlEscape(v string) string { return url.QueryEscape(v) }
