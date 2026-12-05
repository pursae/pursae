package server

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// The head of a block theme bundled without a Go-template port (Theme.BlockTemplatesOnly): what
// WordPress prints in wp_head for it, from files tools/fse-reference/themejson-data.php --assets
// generates with WordPress (web/themes/<slug>/theme-json):
//
//   - font-faces.css: wp_print_font_faces() for theme.json's fonts (<style class='wp-fonts-local'>),
//     followed by the faces of the fonts the user activated in the Font Library (fontFacesStyle);
//   - the theme's style.css (WordPress' block themes enqueue none; linked for the theme's own rules);
//   - block-style-variations.css: the inline_style of the variations functions.php registers;
//   - the global styles come with the block supports' styles of every block template page
//     (blockSupportsStyles in block_supports.go: theme + user Styles, the rendered blocks' styles).
//
// "{{theme_uri}}" in those files is the theme's URL: web/themes/<slug>/assets/ (a copy of the theme's
// assets/ plus style.css and screenshot.png) is served at /wp-content/themes/<slug>/, like Twenty
// Twenty-Five's, so WordPress' …/themes/<slug>/assets/X is {{theme_uri}}/X.

// blockThemeHead is the Theme.Head of a BlockTemplatesOnly theme; extra prints theme-specific tags
// (functions.php's wp_enqueue_block_style, …) after the stylesheet.
func blockThemeHead(extra func(s *Server, v *siteView) string) func(s *Server, c *gin.Context, v *siteView) string {
	return func(s *Server, c *gin.Context, v *siteView) string {
		t := v.Theme
		var b strings.Builder
		b.WriteString(s.fontFacesStyle(t, v.ThemeURI))
		b.WriteString("<link rel='stylesheet' id='" + t.Slug + "-style-css' href='" + v.ThemeURI + "/style.css?ver=" + t.Version + "' media='all' />\n")
		if css := strings.TrimSpace(s.webFile("themes/" + t.Slug + "/theme-json/block-style-variations.css")); css != "" {
			b.WriteString("<style id='" + t.Slug + "-block-style-variations-inline-css'>\n" + strings.ReplaceAll(css, "{{theme_uri}}", v.ThemeURI) + "\n</style>\n")
		}
		if extra != nil {
			b.WriteString(extra(s, v))
		}
		return b.String()
	}
}

// fontFacesStyle is wp_print_font_faces()'s <style class='wp-fonts-local'>: the theme's pregenerated
// faces, then those of the user's activated fonts (font_faces_print.go). "" when there are none.
func (s *Server) fontFacesStyle(t *Theme, themeURI string) string {
	css := strings.ReplaceAll(strings.TrimSpace(s.webFile("themes/"+t.Slug+"/theme-json/font-faces.css")), "{{theme_uri}}", themeURI)
	if user := s.userFontFacesCSS(t); user != "" {
		if css != "" {
			css += "\n"
		}
		css += user
	}
	if css == "" {
		return ""
	}
	return "<style class='wp-fonts-local'>\n" + css + "\n</style>\n"
}
