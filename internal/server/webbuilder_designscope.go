package server

import (
	"bytes"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gin-gonic/gin"

	"wpgo/internal/webbuilder"
)

// The header and footer of an imported design on the site's other pages. The design's CSS is
// written for the design's own pages ("header{…}", ".grid{…}", "body{…}"). On a page of the same
// design it loads as it is. On every other page (a builder page, a post, another design) the header
// and the footer bring copies whose rules reach only their own markup (webbuilder.ScopeMarkup), in
// an element without a box that carries the design's names:
//
//	<div data-wb-design="p12 acme" class="(the design's body classes)">…the header…</div>
//
// <style> elements are scoped to the part (p<post>), a kit's stylesheets to the kit: the link asks
// for the kit file with wbKitScopeQuery and the uploads route answers with the scoped copy, at the
// same address, so the url() references in it stay right. A stylesheet on another host cannot be
// scoped and loads as it is.
//
// The other way round, a page of a design between a header and a footer of another look (or under a
// popup) keeps every rule of its own, except that they do not match those parts (wbScopePage).

// wbKitScopeQuery asks for the scoped copy of a kit's stylesheet: "1" for the kit's header and footer,
// "page" for its pages.
const wbKitScopeQuery = "wb-scope"

// wbDesignBase takes the box from the element around a scoped part, whatever its classes say.
const wbDesignBase = "<style>[" + webbuilder.AttrDesign + "]{display:contents!important}</style>\n"

// wbDesignReset starts a scoped part from a browser's own text settings, as on the design's pages, not
// from those of the page around it. It comes before the design's rules, with no specificity.
const wbDesignReset = "<style>:where([" + webbuilder.AttrDesign + "]){font-size:1rem;font-style:normal;font-weight:400;line-height:normal;letter-spacing:normal;word-spacing:normal;text-align:start;text-transform:none}</style>\n"

// wbOutsideCSSRE finds scripts and stylesheets on other hosts, fonts apart: they may set the text of
// the whole page (Bootstrap, Tailwind's script), which a scoped part then inherits as before.
var wbOutsideCSSRE = regexp.MustCompile(`(?i)<(?:script|link)\b[^>]*\b(?:src|href)=["']?(?:https?:)?//([^/"'\s>]+)`)

func wbOutsideCSS(head string) bool {
	for _, m := range wbOutsideCSSRE.FindAllStringSubmatch(head, -1) {
		if h := strings.ToLower(m[1]); h != "fonts.googleapis.com" && h != "fonts.gstatic.com" {
			return true
		}
	}
	return false
}

// wbScopeDesign limits the CSS of a header or footer to its own markup. key names the part and main
// is the head of the page's main part when that is a design's (code). It returns the names for the
// element around the part, "" when the page belongs to the same design and everything stays.
func (s *Server) wbScopeDesign(key, head, markup, main string) (newHead, newMarkup, names string) {
	kits := wbHeadKits(head)
	if strings.TrimSpace(head) == "" && !strings.Contains(markup, "<style") && !strings.Contains(markup, "<link") {
		return head, markup, "" // no CSS of its own
	}
	for _, k := range wbHeadKits(main) {
		if slices.Contains(kits, k) {
			return head, markup, ""
		}
	}
	if main != "" && webbuilder.HeadsShareStyle(head, main) {
		return head, markup, ""
	}
	sc := webbuilder.DesignScope(key)
	link := wbKitScopedURL("1")
	sc.Import = link
	base := wbDesignBase
	if !wbOutsideCSS(head) {
		base += wbDesignReset
	}
	head = base + webbuilder.ScopeMarkup(head+s.wbKitOverrideStyles(head), sc, "1", link)
	return head, webbuilder.ScopeMarkup(markup, sc, "1", link), strings.Join(append([]string{key}, kits...), " ")
}

// wbScopePage keeps the CSS of a design's page off the parts of another look around it.
func (s *Server) wbScopePage(head string) string {
	sc, link := webbuilder.PageScope(), wbKitScopedURL("page")
	sc.Import = link
	return webbuilder.ScopeMarkup(head+s.wbKitOverrideStyles(head), sc, "page", link)
}

// wbHeadKits lists the kits whose files a head loads.
func wbHeadKits(head string) []string {
	var kits []string
	wbKitRefs(head, func(_, _ int, _, slug, _ string) {
		if !slices.Contains(kits, slug) {
			kits = append(kits, slug)
		}
	})
	return kits
}

// wbKitScopedURL gives the address of the scoped copy (scope: a value of wbKitScopeQuery) of a kit's
// stylesheet; any other address as it is. Relative addresses (an @import in a kit file) are files of
// the same kit.
func wbKitScopedURL(scope string) func(ref string) string {
	return func(ref string) string { return wbKitScopedRef(ref, scope) }
}

func wbKitScopedRef(ref, scope string) string {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil || !strings.EqualFold(path.Ext(u.Path), ".css") {
		return ref
	}
	kit := strings.HasPrefix(u.Path, wbKitURLPrefix)
	if !kit && (u.Host != "" || u.Scheme != "" || strings.HasPrefix(u.Path, "/")) {
		return ref
	}
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += wbKitScopeQuery + "=" + scope
	return u.String()
}

// wbDesignPart is a header or footer for wbScopeDesigns: its key, head and markup, and the names of
// its designs once it is scoped.
type wbDesignPart struct {
	key, head, html string
	info            *webbuilder.CodeDocInfo
	names           string
}

// wbScopeDesigns limits the CSS of a page's header h and footer f (nil for none) to their own markup
// and puts them in the elements that name their design. mainHead is the head of the page's main part,
// mainCode whether that is a design's page, shell whether the parts share the design's wrappers.
func (s *Server) wbScopeDesigns(mainHead string, mainCode, shell bool, h, f *wbDesignPart) {
	if shell && mainCode { // the page sits in the same wrappers: one design
		return
	}
	var scoped []*wbDesignPart
	for _, p := range []*wbDesignPart{h, f} {
		if p == nil || p.html == "" {
			continue
		}
		if p.head, p.html, p.names = s.wbScopeDesign(p.key, p.head, p.html, mainHead); p.names != "" {
			scoped = append(scoped, p)
		}
	}
	if len(scoped) == 0 {
		return
	}
	if shell && h != nil && f != nil { // the page's content is inside the design's wrappers: one element around all of it
		names := strings.Fields(h.names + " " + f.names)
		slices.Sort(names)
		h.html = wbDesignOpen(strings.Join(slices.Compact(names), " "), true, h.info, f.info) + h.html
		f.html += "</div>"
		return
	}
	for _, p := range scoped {
		p.html = wbDesignOpen(p.names, false, p.info) + p.html + "</div>"
	}
}

// wbScopeParts is wbScopeDesigns for a page of the site.
func (s *Server) wbScopeParts(tp *wbThemeParts, header, main, footer *wbPart, hi, fi *webbuilder.CodeDocInfo, shell bool) {
	mainHead, mainCode := "", false
	if main != nil {
		mainHead, mainCode = main.codeHead, main.codePage
	}
	part := func(p *wbPart, markup template.HTML, info *webbuilder.CodeDocInfo) *wbDesignPart {
		if p == nil {
			return nil
		}
		return &wbDesignPart{key: "p" + itoa64(p.id), head: p.codeHead, html: string(markup), info: info}
	}
	h, f := part(header, tp.view.Header, hi), part(footer, tp.view.Footer, fi)
	s.wbScopeDesigns(mainHead, mainCode, shell, h, f)
	if h != nil {
		header.codeHead, header.scoped, tp.view.Header = h.head, h.names != "", template.HTML(h.html)
	}
	if f != nil {
		footer.codeHead, footer.scoped, tp.view.Footer = f.head, f.names != "", template.HTML(f.html)
	}
}

// wbDesignOpen is the opening tag around a scoped part: the design's <html> and <body> classes,
// which its CSS may hang the font and the colors on.
func wbDesignOpen(names string, shell bool, info ...*webbuilder.CodeDocInfo) string {
	var attrs []string
	for _, i := range info {
		if i != nil {
			attrs = append(attrs, i.HTMLAttrs, i.BodyAttrs)
		}
	}
	_, cls := webbuilder.MergeDocAttrs(nil, attrs...)
	out := `<div ` + webbuilder.AttrDesign + `="` + html.EscapeString(names) + `"`
	if shell {
		out += " " + webbuilder.AttrDesignShell
	}
	if cls != "" {
		out += ` class="` + html.EscapeString(cls) + `"`
	}
	return out + ">"
}

type wbScopedKitFile struct {
	mod  int64
	size int64
	css  []byte
}

var (
	wbScopedKitFiles sync.Map // scope and file path → *wbScopedKitFile
	wbScopedKitN     atomic.Int64
)

// wbKitScopedMax bounds the stylesheets that are scoped; a larger one is served as it is.
const wbKitScopedMax = 8 << 20

// wbServeScopedKit answers a request for the scoped copy of a kit's stylesheet; rel is the path
// under the uploads folder. It reports whether it answered.
func (s *Server) wbServeScopedKit(c *gin.Context, rel string) bool {
	scope := c.Query(wbKitScopeQuery)
	if (scope != "1" && scope != "page") || !strings.EqualFold(path.Ext(rel), ".css") {
		return false
	}
	slug, name, ok := strings.Cut(strings.TrimPrefix(rel, wbKitsDir+"/"), "/")
	if !ok {
		return false
	}
	if clean, good := wbKitRel(name); !good || clean != name || !wbKitSlugRE.MatchString(slug) {
		return false
	}
	file := filepath.Join(s.wbKitRoot(), slug, filepath.FromSlash(name))
	st, err := os.Stat(file) //nolint:gosec // G703: wbKitRel and wbKitSlugRE passed (no .. and no absolute path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > wbKitScopedMax {
		return false
	}
	var f *wbScopedKitFile
	key := scope + "\x00" + file
	if v, ok := wbScopedKitFiles.Load(key); ok && v.(*wbScopedKitFile).mod == st.ModTime().UnixNano() && v.(*wbScopedKitFile).size == st.Size() {
		f = v.(*wbScopedKitFile)
	} else {
		raw, err := os.ReadFile(file) //nolint:gosec // G703: checked above
		if err != nil {
			return false
		}
		sc := webbuilder.PageScope()
		if scope == "1" {
			sc = webbuilder.DesignScope(slug)
		}
		sc.Import = wbKitScopedURL(scope)
		f = &wbScopedKitFile{mod: st.ModTime().UnixNano(), size: st.Size(), css: []byte(webbuilder.ScopeCSS(string(raw), sc))}
		if wbScopedKitN.Add(1) > 64 {
			wbScopedKitFiles.Clear()
			wbScopedKitN.Store(0)
		}
		wbScopedKitFiles.Store(key, f)
	}
	c.Header("Content-Type", "text/css; charset=utf-8")
	c.Header("ETag", `"`+strconv.FormatInt(f.mod, 36)+"-"+strconv.Itoa(len(f.css))+"-"+scope+`"`)
	http.ServeContent(c.Writer, c.Request, path.Base(rel), st.ModTime(), bytes.NewReader(f.css))
	return true
}
