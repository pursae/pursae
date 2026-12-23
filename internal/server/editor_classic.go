package server

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"wpgo/internal/blocks"
	"wpgo/internal/store"
	"wpgo/internal/wp"
)

// The Classic Editor ships as a native plugin: wp_editor() with TinyMCE and Quicktags, exactly as
// WordPress prints it (exported from class-wp-editor.php by tools/wp-registry/editor.php).

//go:embed defaults/classic-editor.json
var classicEditorJSON []byte

var classicEditorOnce sync.Once
var classicEditorParts struct {
	Markup string `json:"markup"`
	JS     string `json:"js"`
	Link   string `json:"link"`
}

func classicEditor() (markup, js, link string) {
	classicEditorOnce.Do(func() { _ = json.Unmarshal(classicEditorJSON, &classicEditorParts) })
	return classicEditorParts.Markup, classicEditorParts.JS, classicEditorParts.Link
}

const tinymceVersion = "49110-20250317"

// classicEditorJSStr escapes a value put inside a double-quoted string of the editor's nonced inline
// scripts (post type and status, theme editor-style URLs), so it cannot end the string or the script.
var classicEditorJSStr = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `'`, `\'`, "<", `\u003C`, ">", `\u003E`, "&", `\u0026`, "\n", `\n`, "\r", `\r`, "\u2028", `\u2028`, "\u2029", `\u2029`)

// wpEditor returns the editor markup for the post content and queues TinyMCE's settings, scripts and the
// link dialog after the footer scripts (admin_print_footer_scripts priority 50 in WordPress).
func (s *Server) wpEditor(c *gin.Context, p *store.Post) template.HTML {
	markup, js, link := classicEditor()
	// The three inline scripts of the embedded asset (tinyMCEPreInit, addI18n, init) are ours: give
	// them the CSP nonce before any per-request value goes in.
	js = strings.ReplaceAll(js, "<script>", "<script"+cspNonceAttr()+">")
	markup = strings.Replace(markup, "POSTCONTENT", html.EscapeString(p.Content), 1)

	bodyClass := "content post-type-" + p.Type + " post-status-" + p.Status
	if f := store.CanonicalPostFormat(p.Format); f != "standard" {
		bodyClass += " post-format-" + f
	}
	js = strings.Replace(js, "content post-type-post post-status-draft", classicEditorJSStr.Replace(bodyClass), 1)
	// Like class-wp-editor.php: 'wpautop' => ! has_blocks(), so block markup survives the visual editor.
	if blocks.HasBlocks(p.Content) {
		js = strings.Replace(js, "wpautop:true", "wpautop:false", 1)
	}
	theme := s.activeTheme()
	themeCSS := ""
	for _, f := range theme.EditorStyles {
		themeCSS += "," + theme.URI() + "/" + f + "?ver=" + theme.Version
	}
	themeCSS += ",/wp-includes/css/wpgo-editor-neutral.css?ver=1"
	js = strings.Replace(js, `wp-content.css?ver=7.1.3"`, `wp-content.css?ver=7.1.3`+classicEditorJSStr.Replace(themeCSS)+`"`, 1)
	js = strings.Replace(js, "<script"+cspNonceAttr()+">\ntinymce.addI18n",
		`<script`+cspNonceAttr()+` src="/wp-includes/js/tinymce/wp-tinymce.js?ver=`+tinymceVersion+`"></script>`+"\n<script"+cspNonceAttr()+">\ntinymce.addI18n", 1)
	link = strings.Replace(link, "NONCE:internal-linking", s.nonce(c, "internal-linking"), 1)
	addLateFooterHTML(c, template.HTML(js+"\n"+link))

	a := s.pageAssets(c)
	a.Script("editor", "quicktags", "wplink", "jquery-ui-autocomplete", "word-count", "post", "editor-expand")
	// wp_editor() enqueues editor-buttons after <head> is printed, so WordPress prints it as a late
	// style in the footer. That puts it after the TinyMCE skin (which TinyMCE appends to <head>), and
	// its .mce-btn.mce-active rules win over the skin's white active icons.
	if r := registry.Styles["editor-buttons"]; r != nil {
		a.Style("editor-buttons") // in <head> as well: without it the editor paints unstyled, then jumps
		addLateFooterHTML(c, template.HTML(fmt.Sprintf("<link rel='stylesheet' id='editor-buttons-css' href='%s?ver=%s' media='all' />\n",
			html.EscapeString(s.assetSrc(srcString(r.Src))), html.EscapeString(verString(r.Ver)))))
	}
	return template.HTML(markup)
}

// addLateFooterHTML queues markup printed after the footer scripts.
func addLateFooterHTML(c *gin.Context, h template.HTML) {
	prev, _ := c.Get("wpgo.lateFooterHTML")
	cur, _ := prev.(template.HTML)
	c.Set("wpgo.lateFooterHTML", cur+h)
}

// wpLinkAjax is wp_ajax_wp_link_ajax() / _WP_Editors::wp_link_query(): the classic editor's
// Insert/edit link dialog lists recent content and searches it, 20 published items of the public
// post types per page. No results answer false, which tells wplink.js the list is complete.
func (s *Server) wpLinkAjax(c *gin.Context) {
	u := currentUser(c)
	if !s.checkNonceValue(c, c.PostForm("_ajax_linking_nonce"), "internal-linking") {
		c.String(http.StatusForbidden, "-1")
		return
	}
	if !u.Can("edit_posts", nil) {
		c.String(http.StatusForbidden, "0")
		return
	}
	page, _ := strconv.Atoi(c.PostForm("page"))
	if page < 1 {
		page = 1
	}
	types := siteSearchTypes()
	if s.gooOn() {
		types = append(types, "product")
	}
	q := store.PostQuery{Types: types, Statuses: []string{"publish"}, Search: strings.TrimSpace(c.PostForm("search")),
		OrderBy: "date", Order: "DESC", Page: page, PerPage: 20}
	if q.Search != "" {
		q.OrderBy = "relevance" // _WP_Editors::wp_link_query: search results by relevance
	}
	posts, _, err := s.store.QueryPosts(c, q)
	if err != nil || len(posts) == 0 {
		c.String(http.StatusOK, "false\n")
		return
	}
	lb := s.links(c)
	loc := s.loc()
	out := make([]gin.H, 0, len(posts))
	for _, p := range posts {
		info := labelsFor(p.Type).Singular
		switch p.Type {
		case "post":
			info = p.Date().In(loc).Format("2006/01/02")
		case "product":
			info = "Product"
		}
		out = append(out, gin.H{"ID": p.ID, "title": strings.TrimSpace(html.EscapeString(wp.StripTags(p.Title))), "permalink": lb.Permalink(p), "info": info})
	}
	c.JSON(http.StatusOK, out)
}

var classicBlockSettingsRe = regexp.MustCompile(`mceInit: \{'content':(\{.*\})\},\s*qtInit`)

// classicBlockAssets loads TinyMCE for the block editor's Classic block (wp_enqueue_editor() and
// wp_tinymce_inline_scripts()). Without window.wp.oldEditor the block library does not make core/freeform the
// handler of HTML without blocks, and every older post opens with "Your site doesn't include support for
// the "" block". Call it before the scripts that depend on wp-editor are added.
func (s *Server) classicBlockAssets(c *gin.Context, a *assets) {
	_, js, link := classicEditor()
	m := classicBlockSettingsRe.FindStringSubmatch(js)
	if m == nil {
		return
	}
	// The post editor's settings without what belongs to its own field.
	settings := strings.NewReplacer(`selector:"#content",`, "", `tabfocus_elements:"content-html,save-post",`, "", `wp_autoresize_on:true,`, "",
		`link,wp_more,spellchecker,wp_adv,dfw"`, `link,wp_more,spellchecker,wp_add_media,wp_adv"`).Replace(m[1])
	a.Script("wp-tinymce", "editor", "quicktags", "wplink")
	a.AddInline("editor", `window.wp.oldEditor = window.wp.editor;
( function() {
	var settings = `+settings+`;
	window.wpEditorL10n = { tinymce: { baseURL: '/wp-includes/js/tinymce', suffix: '.min', settings: settings } };
	window.wpgoEditorDefaults = function() {
		return { tinymce: Object.assign( {}, settings ), quicktags: { buttons: 'strong,em,link,ul,ol,li,code' } };
	};
} )();`)
	// editor.min.js asks window.wp.editor for the defaults, which is the block editor's wp-editor by then.
	a.AddInline("wp-edit-post", "window.wp.editor.getDefaultSettings = window.wpgoEditorDefaults;")
	a.Style("editor-buttons")
	addLateFooterHTML(c, template.HTML(strings.Replace(link, "NONCE:internal-linking", s.nonce(c, "internal-linking"), 1)))
}
