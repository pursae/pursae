package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
)

// adminTheme is one admin theme: the Pursae stylesheet layer (admin-overrides, responsive, colors/,
// pages/, screens/, wpgo/) drawn on top of WordPress's vendored admin CSS. Classic is the layer in
// web/admin/assets/css; any other theme keeps its own copy under web/admin/assets/themes/<slug>/css,
// laid out the same way, so a screen asks for "pages/media.css" and gets the active theme's file.
type adminTheme struct {
	Slug, Name, Description string
	Styles                  []string // the theme's own stylesheets (relative to CSSBase), loaded after admin-overrides.css
	LoginStyles             []string // the same for the login screens, loaded after pages/login.css
}

// CSSBase is the URL prefix of the theme's stylesheet layer, ending in "/".
func (t adminTheme) CSSBase() string {
	if t.Slug == "classic" {
		return "/wp-admin/assets/css/"
	}
	return "/wp-admin/assets/themes/" + t.Slug + "/css/"
}

// Modern reports whether the theme is not Classic (templates switch markup on it).
func (t adminTheme) Modern() bool { return t.Slug != "classic" }

// CSS returns the URL of one stylesheet of the theme's layer (a path relative to CSSBase).
func (t adminTheme) CSS(rel string) string {
	return t.CSSBase() + strings.TrimPrefix(rel, "/")
}

// adminThemes lists the admin themes in the order the profile screen shows them; the first is the default.
var adminThemes = []adminTheme{
	{Slug: "classic", Name: "Classic", Description: "The WordPress admin with Pursae's styles.", Styles: []string{"classic-content.css", "classic-chrome.css", "classic-dark.css"}},
	{Slug: "pursae-modern", Name: "Pursae Modern", Description: "Pursae's new admin design (in progress).",
		Styles: []string{"modern/menu.css", "modern/topbar.css", "modern/content-dark.css", "modern/home.css", "modern/components.css", "modern/lists.css", "modern/plugin-pages.css", "modern/analytics.css", "modern/updates.css", "modern/about.css", "modern/editor.css", "modern/editor-dark.css", "modern/plugins.css", "modern/plugin-install.css", "modern/themes.css", "modern/posts.css", "modern/terms.css", "modern/media.css", "modern/media-modal.css", "modern/menus.css", "modern/code.css", "modern/settings.css", "modern/users.css", "modern/mobile.css"}, LoginStyles: []string{"modern/login.css"}},
}

// adminThemeFor returns the user's admin theme (user meta pursae_admin_theme; Classic when unset or unknown).
func adminThemeFor(u *store.User) adminTheme {
	if u != nil {
		if slug, ok := u.Meta["pursae_admin_theme"].(string); ok {
			for _, t := range adminThemes {
				if t.Slug == slug {
					return t
				}
			}
		}
	}
	return adminThemes[0]
}

// adminThemeCookie remembers the admin theme last used in this browser, so the login screens (no
// user yet) are drawn with it. It only ever names one of adminThemes; anything else means Classic.
const adminThemeCookie = "pursae_admin_theme"

// rememberAdminTheme keeps adminThemeCookie in step with the theme of the signed-in user. The first
// administrator seen with a theme also sets the site's login theme when none is set yet (installs that
// chose a theme before pursae_login_admin_theme existed); after that only the profile changes it.
func (s *Server) rememberAdminTheme(c *gin.Context, t adminTheme) {
	if c.Request == nil {
		return
	}
	if t.Modern() && s.settings != nil && s.settings.String("pursae_login_admin_theme") == "" {
		if u := currentUser(c); u != nil && u.Can("manage_options", nil) {
			_ = s.settings.Set(c, map[string]any{"pursae_login_admin_theme": t.Slug})
		}
	}
	if ck, err := c.Request.Cookie(adminThemeCookie); err == nil && ck.Value == t.Slug {
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: adminThemeCookie, Value: t.Slug, Path: "/", MaxAge: 365 * 24 * 3600, //nolint:gosec // G124: HttpOnly and SameSite set; Secure on https requests
		Secure: s.requestHTTPS(c.Request), HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// loginAdminTheme is the admin theme of the login screens: the one adminThemeCookie names; in a browser
// without it (never signed in here, private window) the site's pursae_login_admin_theme; else Classic.
func (s *Server) loginAdminTheme(c *gin.Context) adminTheme {
	slug := ""
	if c.Request != nil {
		if ck, err := c.Request.Cookie(adminThemeCookie); err == nil {
			slug = ck.Value
		}
	}
	if slug == "" && s.settings != nil {
		slug = s.settings.String("pursae_login_admin_theme")
	}
	for _, t := range adminThemes {
		if t.Slug == slug {
			return t
		}
	}
	return adminThemes[0]
}

// siteInitial is the first letter of the site title, upper case ("P" when the title is empty).
func siteInitial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return "P"
}

// hubOffDismissedMeta marks a user who dismissed the "updates are off" notice (either admin theme).
const hubOffDismissedMeta = "pursae_hub_off_dismissed"

// adminDismissNotice is the dismiss button of a Pursae Modern notice (GET with a nonce, so it also
// works without JavaScript): it records the choice in the user's meta and returns to the screen, or
// answers 204 to the button's fetch.
func (s *Server) adminDismissNotice(c *gin.Context) {
	u := currentUser(c)
	if c.Query("notice") != "hub_off" || !u.Can("update_core", nil) {
		c.Status(http.StatusBadRequest)
		return
	}
	if !s.checkNonce(c, "pm-dismiss-hub_off") {
		s.denyNonce(c)
		return
	}
	_ = s.setUserMeta(c, u, hubOffDismissedMeta, true)
	if c.GetHeader("X-Requested-With") == "fetch" {
		c.Status(http.StatusNoContent)
		return
	}
	back := "/wp-admin/"
	if ref, err := url.Parse(c.Request.Referer()); err == nil && ref.Host == c.Request.Host && strings.HasPrefix(ref.Path, "/wp-admin/") {
		back = ref.RequestURI()
	}
	c.Redirect(http.StatusFound, back)
}
