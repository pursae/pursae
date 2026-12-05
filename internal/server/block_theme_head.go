package server

import (
	"html/template"
	"strings"

	"github.com/gin-gonic/gin"
)

// The head of a block theme bundled without a Go-template port (Theme.BlockTemplatesOnly): what
// WordPress prints in wp_head for it, from files tools/fse-reference/themejson-data.php --assets
// generates with WordPress (web/themes/<slug>/theme-json):
//
//   - font-faces.css: wp_print_font_faces() for theme.json's fonts (<style class='wp-fonts-local'>);
//   - the theme's style.css (WordPress' block themes enqueue none; linked for the theme's own rules);
//   - block-style-variations.css: the inline_style of the variations functions.php registers;
//   - the global styles (wp_enqueue_global_styles + wp_add_global_styles_for_blocks) from the Go port
//     of WP_Theme_JSON: Tree.PageGlobalStyles of the theme's base tree, with the block nodes of the
//     blocks the page renders. They depend on the rendered page, so the head carries globalStylesMarker
//     and renderSiteTemplate fills it in (fillGlobalStyles) once the block template is rendered.
//
// "{{theme_uri}}" in those files is the theme's URL: web/themes/<slug>/assets/ (a copy of the theme's
// assets/ plus style.css and screenshot.png) is served at /wp-content/themes/<slug>/, like Twenty
// Twenty-Five's, so WordPress' …/themes/<slug>/assets/X is {{theme_uri}}/X.

const globalStylesMarker = "<!--wpgo:global-styles-->\n"

// blockThemeHead is the Theme.Head of a BlockTemplatesOnly theme; extra prints theme-specific tags
// (functions.php's wp_enqueue_block_style, …) after the stylesheet.
func blockThemeHead(extra func(s *Server, v *siteView) string) func(s *Server, c *gin.Context, v *siteView) string {
	return func(s *Server, c *gin.Context, v *siteView) string {
		t := v.Theme
		var b strings.Builder
		if css := strings.TrimSpace(s.webFile("themes/" + t.Slug + "/theme-json/font-faces.css")); css != "" {
			b.WriteString("<style class='wp-fonts-local'>\n" + strings.ReplaceAll(css, "{{theme_uri}}", v.ThemeURI) + "\n</style>\n")
		}
		b.WriteString("<link rel='stylesheet' id='" + t.Slug + "-style-css' href='" + v.ThemeURI + "/style.css?ver=" + t.Version + "' media='all' />\n")
		if css := strings.TrimSpace(s.webFile("themes/" + t.Slug + "/theme-json/block-style-variations.css")); css != "" {
			b.WriteString("<style id='" + t.Slug + "-block-style-variations-inline-css'>\n" + strings.ReplaceAll(css, "{{theme_uri}}", v.ThemeURI) + "\n</style>\n")
		}
		b.WriteString(globalStylesMarker)
		if extra != nil {
			b.WriteString(extra(s, v))
		}
		return b.String()
	}
}

// fillGlobalStyles replaces globalStylesMarker in the page's head with the global styles of the
// theme's theme.json tree and of the blocks the rendered block template uses.
func (s *Server) fillGlobalStyles(v *siteView) {
	head := string(v.Head)
	if !strings.Contains(head, globalStylesMarker) {
		return
	}
	css := ""
	if d := s.themeTreeData(v.Theme); d != nil && d.tree != nil {
		page, _ := v.Data["BlockTemplate"].(template.HTML)
		used := map[string]bool{}
		for _, name := range s.pageBlocks([]byte(page)) {
			used["core/"+name] = true
		}
		css = d.tree.PageGlobalStyles("", func(name string) bool { return used[name] })
	}
	v.Head = template.HTML(strings.Replace(head, globalStylesMarker, "<style id='global-styles-inline-css'>\n"+css+"\n</style>\n", 1)) //nolint:gosec // generated CSS
}
