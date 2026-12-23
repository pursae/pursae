package server

import (
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Popups of the Pursae Web Builder (docs/developer/web-builder.md "Popups"). A popup is a Theme
// Builder template of type "popup": its display conditions pick the pages (any number of popups can
// match one page), its PopupSettings (post meta _wb_popup, GET/PUT templates/{id}/popup) say when
// it opens and how often one visitor sees it. wbRenderTheme prints every matching popup hidden
// before </body>, with one inline script that opens them; the markup is the same for every visitor,
// so Pursae Cache keeps serving the page and the choice lives in the visitor's localStorage.

// wbPopup is one popup of the request.
type wbPopup struct {
	id       int64
	links    []int64 // the ids a link may name it by besides its own: its translations
	settings webbuilder.PopupSettings
	doc      *store.WebBuilderDoc
	filled   wbFilled
}

// wbPopups picks and fills the popups of the request. A previewed popup (?wb_template_preview=<id>)
// is the only one shown, and opens at once.
func (s *Server) wbPopups(c *gin.Context, v *siteView) []*wbPopup {
	if c == nil || v == nil || v.Q == nil || v.Q.Feed != "" || !s.wbOn() {
		return nil
	}
	q := v.Q
	if d, id, ok := s.wbTemplatePreview(c, webbuilder.LocationPopup); ok {
		st := s.wbPopupSettings(c, id)
		st.Trigger, st.Delay, st.Frequency, st.AfterConsent = webbuilder.PopupTriggerLoad, 0, webbuilder.PopupFreqAlways, false
		return []*wbPopup{{id: id, settings: st, doc: d, filled: s.wbFill(c, v, d, false)}}
	}
	if s.wbTemplatePreviewing(c) {
		return nil // previewing another template: no popup over it
	}
	ctx := c.Request.Context()
	idx := s.wbTemplateIndex(ctx)
	if idx.failed || len(idx.cands) == 0 {
		return nil
	}
	lang, def := "", ""
	if l := s.pllCurrent(ctx); l != nil {
		lang = l.Slug
	}
	if len(idx.group) > 0 {
		if d := s.pllDefault(ctx); d != nil {
			def = d.Slug
		}
	}
	usable := idx.candidates(lang, def)
	s.wbAudienceGuard(c, idx)
	hits := webbuilder.PickTemplates(webbuilder.LocationPopup, usable, s.wbQueryFacts(c, q, idx.needTerms))
	var out []*wbPopup
	for _, i := range hits {
		if len(out) >= wbPopupMax {
			break
		}
		if p := s.wbPopupFor(c, v, idx, usable[i].ID, lang); p != nil {
			out = append(out, p)
		}
	}
	return out
}

// wbPopupFor fills the published popup id in its translation for lang; nil when it has no snapshot.
func (s *Server) wbPopupFor(c *gin.Context, v *siteView, idx *wbTemplateIndex, id int64, lang string) *wbPopup {
	if t := idx.translation(id, lang); t != id {
		if e := idx.entry(t); e != nil && e.HasHTML {
			id = t
		}
	}
	d := idx.doc(c.Request.Context(), s, id)
	if d == nil {
		return nil
	}
	cp := *d
	p := &wbPopup{id: id, settings: webbuilder.DefaultPopupSettings(), doc: &cp, filled: s.wbFill(c, v, &cp, false)}
	if e := idx.entry(id); e != nil {
		p.settings = webbuilder.ParsePopup(e.Popup)
	}
	if g, ok := idx.group[id]; ok {
		for _, e := range idx.entries {
			if e.ID != id && idx.group[e.ID] == g {
				p.links = append(p.links, e.ID)
			}
		}
	}
	return p
}

// wbPopupMax caps the popups printed on one page by their display conditions, and again those its
// links open.
const wbPopupMax = 5

// wbPopupTriggerLink is the trigger of a popup that is on the page only because a link opens it: its
// own trigger belongs to the pages its display conditions name.
const wbPopupTriggerLink = "link"

// wbPopupLinkRE is a link that opens a popup (the editor's link field, or typed by hand).
var wbPopupLinkRE = regexp.MustCompile(`href=["']#wb-popup-(\d{1,18})["']`)

// wbLinkedPopups adds to popups the published ones that links in the page's markups open.
func (s *Server) wbLinkedPopups(c *gin.Context, v *siteView, popups []*wbPopup, markups ...string) []*wbPopup {
	if c == nil || v == nil || v.Q == nil || v.Q.Feed != "" || !s.wbOn() || s.wbTemplatePreviewing(c) {
		return popups
	}
	has := map[int64]bool{}
	for _, p := range popups {
		has[p.id] = true
		for _, id := range p.links {
			has[id] = true
		}
	}
	var idx *wbTemplateIndex
	lang, added := "", 0
	for _, m := range markups {
		if !strings.Contains(m, "#wb-popup-") {
			continue
		}
		for _, g := range wbPopupLinkRE.FindAllStringSubmatch(m, -1) {
			id, err := strconv.ParseInt(g[1], 10, 64)
			if err != nil || has[id] || added >= wbPopupMax {
				continue
			}
			has[id] = true
			if idx == nil {
				idx = s.wbTemplateIndex(c.Request.Context())
				if l := s.pllCurrent(c.Request.Context()); l != nil {
					lang = l.Slug
				}
			}
			e := idx.entry(id)
			if e == nil || e.Type != webbuilder.TemplatePopup || !e.HasHTML {
				continue
			}
			p := s.wbPopupFor(c, v, idx, id, lang)
			if p == nil {
				continue
			}
			has[p.id] = true
			p.settings.Trigger = wbPopupTriggerLink
			popups = append(popups, p)
			added++
		}
	}
	return popups
}

// wbPostMarkup is the stored content of the view's post or page, for the popup links in it.
func wbPostMarkup(v *siteView) string {
	if v == nil || v.Q == nil || v.Q.Post == nil {
		return ""
	}
	return v.Q.Post.Content
}

// wbPopupChoices are the published popups for the editor's link field (SiteBoot.Popups), at most 100.
func (s *Server) wbPopupChoices(c *gin.Context) []webbuilder.PopupChoice {
	idx := s.wbTemplateIndex(c.Request.Context())
	var out []webbuilder.PopupChoice
	for _, e := range idx.entries {
		if e.Type != webbuilder.TemplatePopup || !e.HasHTML || len(out) >= 100 {
			continue
		}
		p, err := s.store.GetPost(c, e.ID)
		if err != nil || p.Status != "publish" {
			continue
		}
		out = append(out, webbuilder.PopupChoice{ID: e.ID, Title: p.Title})
	}
	return out
}

func (s *Server) wbPopupSettings(c *gin.Context, id int64) webbuilder.PopupSettings {
	raw, _ := s.store.WebBuilder().TemplatePopup(c.Request.Context(), id)
	return webbuilder.ParsePopup(raw)
}

// wbPopupHTML is the hidden dialog of a popup.
func (s *Server) wbPopupHTML(p *wbPopup) string {
	st := p.settings
	id := strconv.FormatInt(p.id, 10)
	var b strings.Builder
	b.WriteString(`<div id="wb-popup-` + id + `" class="wb-popup wb-popup-` + st.Position + ` wb-popup-l-` + st.Layout + ` wb-popup-a-` + st.Animation + `" role="dialog" aria-label="Dialog" hidden`)
	if st.Layout != webbuilder.PopupLayoutNotification {
		b.WriteString(` aria-modal="true"`)
	}
	attrs := [][2]string{{"data-wb-popup", id}, {"data-trigger", st.Trigger}, {"data-delay", strconv.Itoa(st.Delay)},
		{"data-scroll", strconv.Itoa(st.Scroll)}, {"data-frequency", st.Frequency}, {"data-days", strconv.Itoa(st.Days)},
		{"data-version", strconv.Itoa(st.Version)}, {"data-overlay", b2s(st.Overlay)}}
	if st.Trigger == webbuilder.PopupTriggerClick {
		attrs = append(attrs, [2]string{"data-selector", st.Selector})
	}
	if len(p.links) > 0 {
		ids := make([]string, len(p.links))
		for i, n := range p.links {
			ids[i] = strconv.FormatInt(n, 10)
		}
		attrs = append(attrs, [2]string{"data-links", strings.Join(ids, " ")})
	}
	if st.AfterConsent && s.gooikeOn() {
		attrs = append(attrs, [2]string{"data-consent", "1"})
	}
	for _, a := range attrs {
		b.WriteString(` ` + a[0] + `="` + html.EscapeString(a[1]) + `"`)
	}
	b.WriteString(` style="--wb-popup-w:` + strconv.Itoa(st.Width) + `px">`)
	if st.Layout != webbuilder.PopupLayoutNotification {
		b.WriteString(`<div class="wb-popup-backdrop" data-wb-popup-close></div>`)
	}
	b.WriteString(`<div class="wb-popup-box" tabindex="-1">`)
	if st.ShowsClose() {
		b.WriteString(`<button type="button" class="wb-popup-x" data-wb-popup-close aria-label="Close">&times;</button>`)
	}
	b.WriteString(`<div class="wb-popup-body">` + p.filled.html + `</div></div></div>` + "\n")
	return b.String()
}

func b2s(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

const wbPopupCSS = `<style id="wb-popups">
.wb-popup[hidden]{display:none}.wb-popup{position:fixed;inset:0;z-index:100000;display:flex;align-items:center;justify-content:center;padding:16px}
.wb-popup-top{align-items:flex-start}.wb-popup-bottom{align-items:flex-end}
.wb-popup-backdrop{position:absolute;inset:0;background:rgba(0,0,0,.55)}
.wb-popup-box{position:relative;box-sizing:border-box;width:min(100%,var(--wb-popup-w,640px));max-height:100%;overflow:auto;background:#fff;color:#1d2327;border-radius:8px;box-shadow:0 20px 60px rgba(0,0,0,.35);outline:0}
.wb-popup-x{position:absolute;top:6px;right:8px;z-index:1;width:36px;height:36px;border:0;background:transparent;color:inherit;font:28px/1 system-ui,sans-serif;cursor:pointer}
.wb-popup-open{overflow:hidden}
.wb-popup-l-slide-left,.wb-popup-l-slide-right,.wb-popup-l-fullscreen{padding:0;align-items:stretch}
.wb-popup-l-slide-left{justify-content:flex-start}.wb-popup-l-slide-right{justify-content:flex-end}
.wb-popup-l-slide-left .wb-popup-box,.wb-popup-l-slide-right .wb-popup-box{width:min(calc(100% - 40px),var(--wb-popup-w,420px));border-radius:0}
.wb-popup-l-fullscreen .wb-popup-box{width:100%;border-radius:0;box-shadow:none}
.wb-popup-l-notification{inset:auto 0 0 auto;width:min(100%,calc(var(--wb-popup-w,360px) + 32px));box-sizing:border-box;max-height:100%}
.wb-popup-l-notification.wb-popup-top{inset:0 0 auto auto}
.wb-popup-l-notification .wb-popup-box{max-height:calc(100vh - 32px);box-shadow:0 8px 30px rgba(0,0,0,.25)}
@media (prefers-reduced-motion:no-preference){
.wb-popup:not(.wb-popup-a-none) .wb-popup-backdrop{animation:wb-pop-fade .2s ease-out}
.wb-popup-a-fade .wb-popup-box{animation:wb-pop-fade .25s ease-out}
.wb-popup-a-zoom .wb-popup-box{animation:wb-pop-zoom .25s ease-out}
.wb-popup-a-slide .wb-popup-box{--wb-pop-y:40px;animation:wb-pop-slide .3s ease-out}
.wb-popup-a-slide.wb-popup-top .wb-popup-box{--wb-pop-y:-40px}
.wb-popup-a-slide.wb-popup-l-slide-left .wb-popup-box{--wb-pop-x:-100%;--wb-pop-y:0}
.wb-popup-a-slide.wb-popup-l-slide-right .wb-popup-box{--wb-pop-x:100%;--wb-pop-y:0}
}
@keyframes wb-pop-fade{from{opacity:0}}@keyframes wb-pop-zoom{from{opacity:0;transform:scale(.92)}}
@keyframes wb-pop-slide{from{opacity:0;transform:translate(var(--wb-pop-x,0),var(--wb-pop-y,0))}}
</style>
`

// wbPopupJS opens the popups on their trigger and remembers the visitor's choice. Values come from
// data attributes the server validated (PopupSettings); the click selector is #id or .class only.
func wbPopupJS() string {
	return `<script` + cspNonceAttr() + ` id="wb-popup-js">` + wbPopupJSCode + "</script>\n"
}

// wbPopupJSCode is the body of wbPopupJS's script. Closing a popup stops what plays in it: its
// videos and audio pause, its embeds (YouTube, Vimeo) load again (a hidden player keeps playing).
const wbPopupJSCode = `(function(){
var D=document,H=D.documentElement,K='wb-popup:',list=D.querySelectorAll('[data-wb-popup]');
function st(s){try{return window[s]}catch(e){return null}}
function seen(el){var f=el.getAttribute('data-frequency'),k=K+el.getAttribute('data-wb-popup'),v=el.getAttribute('data-version');
if(f==='always')return false;try{if(f==='session'){var a=st('sessionStorage');return !!a&&a.getItem(k)===v}
var l=st('localStorage');if(!l)return false;var raw=l.getItem(k);if(!raw)return false;var o=JSON.parse(raw);if(o.v!==v)return false;
if(f==='once')return true;return Date.now()-o.t<(+el.getAttribute('data-days'))*864e5}catch(e){return false}}
function mark(el){var f=el.getAttribute('data-frequency'),k=K+el.getAttribute('data-wb-popup'),v=el.getAttribute('data-version');
try{if(f==='session'){var a=st('sessionStorage');if(a)a.setItem(k,v)}else if(f!=='always'){var l=st('localStorage');if(l)l.setItem(k,JSON.stringify({v:v,t:Date.now()}))}}catch(e){}}
var M='[data-wb-popup][aria-modal]:not([hidden])';
function open(el){if(!el.hidden)return;el.hidden=false;mark(el);if(!el.hasAttribute('aria-modal'))return;
el._wbPrev=D.activeElement;H.classList.add('wb-popup-open');var box=el.querySelector('.wb-popup-box');if(box)box.focus()}
function close(el){if(el.hidden)return;el.hidden=true;
Array.prototype.forEach.call(el.querySelectorAll('video,audio'),function(m){try{m.pause()}catch(e){}});
Array.prototype.forEach.call(el.querySelectorAll('iframe'),function(f){var s=f.getAttribute('src');if(s)f.setAttribute('src',s)});
if(!D.querySelector(M))H.classList.remove('wb-popup-open');
if(el._wbPrev&&el._wbPrev.focus)try{el._wbPrev.focus()}catch(e){}}
function consent(el,cb){var re=/(^|; )gooike_consent=/;if(!el.getAttribute('data-consent')||re.test(D.cookie))return cb();
var t=setInterval(function(){if(re.test(D.cookie)){clearInterval(t);cb()}},500)}
function auto(el,fn){if(seen(el))return;consent(el,function(){if(!seen(el))fn()})}
Array.prototype.forEach.call(list,function(el){
el.addEventListener('click',function(e){var t=e.target;if(t&&t.closest){var x=t.closest('[data-wb-popup-close]');if(x&&(x.className!=='wb-popup-backdrop'||el.getAttribute('data-overlay')==='1')){close(el)}}});
var tr=el.getAttribute('data-trigger'),delay=(+el.getAttribute('data-delay')||0)*1000;
if(tr==='load'){auto(el,function(){setTimeout(function(){open(el)},delay)})}
else if(tr==='scroll'){var n=+el.getAttribute('data-scroll')||50,on=function(){var h=H.scrollHeight-window.innerHeight;
if(h<=0||(window.pageYOffset/h)*100>=n){window.removeEventListener('scroll',on);auto(el,function(){open(el)})}};window.addEventListener('scroll',on,{passive:true});on()}
else if(tr==='exit'){if(window.matchMedia&&window.matchMedia('(hover:none)').matches){auto(el,function(){setTimeout(function(){open(el)},delay||30000)})}
else{var out=function(e){if(e.clientY<=0&&!e.relatedTarget){D.removeEventListener('mouseout',out);auto(el,function(){open(el)})}};D.addEventListener('mouseout',out)}}
else if(tr==='click'){var sel=el.getAttribute('data-selector');D.addEventListener('click',function(e){var t=e.target;
if(sel&&t&&t.closest&&t.closest(sel)){e.preventDefault();open(el)}})}});
D.addEventListener('click',function(e){var a=e.target&&e.target.closest&&e.target.closest('a[href^="#wb-popup-"]');if(!a)return;
var id=a.getAttribute('href').slice(10);Array.prototype.some.call(list,function(el){
if(el.getAttribute('data-wb-popup')!==id&&(' '+(el.getAttribute('data-links')||'')+' ').indexOf(' '+id+' ')<0)return false;
var from=a.closest('[data-wb-popup]');if(from===el){e.preventDefault();return true}if(from)close(from);e.preventDefault();open(el);return true})});
D.addEventListener('keydown',function(e){var el=D.querySelector(M)||D.querySelector('[data-wb-popup]:not([hidden])');if(!el)return;
if(e.key==='Escape'||e.key==='Esc'){close(el);return}
if(e.key==='Tab'&&el.hasAttribute('aria-modal')){var f=el.querySelectorAll('a[href],button:not([disabled]),input:not([disabled]),select,textarea,[tabindex]:not([tabindex="-1"])');
if(!f.length){e.preventDefault();return}var a=f[0],z=f[f.length-1];
if(e.shiftKey&&(D.activeElement===a||!el.contains(D.activeElement))){e.preventDefault();z.focus()}
else if(!e.shiftKey&&(D.activeElement===z||!el.contains(D.activeElement))){e.preventDefault();a.focus()}}});
})();`

// --- REST: GET/PUT templates/{id}/popup ----------------------------------------------------------

// wbPopupTemplate loads the {id} template and answers 422 unless it is a popup.
func (s *Server) wbPopupTemplate(c *gin.Context, r *restRequest) *store.WBTemplate {
	_, t := s.wbTemplateFor(c, r)
	if t == nil {
		return nil
	}
	if t.Type != webbuilder.TemplatePopup {
		wbBadTemplate(c, "Only a popup template has popup settings.")
		return nil
	}
	return t
}

// wbRESTPopupGet is GET templates/{id}/popup → PopupSettings (the defaults when none is stored).
func (s *Server) wbRESTPopupGet(c *gin.Context, r *restRequest) {
	t := s.wbPopupTemplate(c, r)
	if t == nil {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, s.wbPopupSettings(c, t.ID))
}

// wbRESTPopupPut is PUT templates/{id}/popup: a full PopupSettings object; 422 on an invalid value.
func (s *Server) wbRESTPopupPut(c *gin.Context, r *restRequest) {
	t := s.wbPopupTemplate(c, r)
	if t == nil {
		return
	}
	raw, ok := wbBody(c, r, 4<<10)
	if !ok {
		return
	}
	in := webbuilder.DefaultPopupSettings()
	if !wbDecode(c, raw, &in) {
		return
	}
	in.Selector = strings.TrimSpace(in.Selector)
	if msg := webbuilder.ValidatePopup(in); msg != "" {
		wbBadTemplate(c, msg)
		return
	}
	b, _ := json.Marshal(in)
	if err := s.store.WebBuilder().SetTemplatePopup(c, t.ID, string(b)); err != nil {
		restErr(c, http.StatusInternalServerError, "db_error", "Could not save the popup settings.")
		return
	}
	s.wbTemplatesChanged(c)
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, in)
}

// wbPopupAssets is what popups need outside Hello Pursae (any other theme, or the canvas of a built
// page): the head (the site stylesheet unless the page already links it, in the copy that reaches
// only the popups (webbuilder_partscss.go), fonts, design tokens,
// each popup's CSS, the popup rules) and the footer (the hidden dialogs, their script and, when a
// popup uses interactive features, the runtime unless the page already loads it).
func (s *Server) wbPopupAssets(c *gin.Context, popups []*wbPopup, haveSiteCSS, haveRuntime bool) (head, foot string) {
	if len(popups) == 0 {
		return "", ""
	}
	site, err := s.wbSiteAssets()
	if err != nil {
		site = webbuilder.SiteManifest{}
	}
	lb := s.links(c)
	var h, f strings.Builder
	if !haveSiteCSS && site.CSS != "" {
		h.WriteString("<link rel='stylesheet' id='web-builder-css' href='" + html.EscapeString(lb.HomeURL(webbuilder.SiteAssetsPath+s.wbPartsCSS(site.CSS))) + "' media='all' />\n")
	}
	var fonts []webbuilder.FontNeed
	feats := false
	for _, p := range popups {
		var needs []webbuilder.FontNeed
		if len(p.doc.Fonts) > 0 && json.Unmarshal(p.doc.Fonts, &needs) == nil {
			fonts = append(fonts, needs...)
		}
		feats = feats || len(p.doc.Features) > 0
	}
	if len(fonts) > 0 {
		if raw, err := json.Marshal(fonts); err == nil {
			h.WriteString(s.wbFontLinks(c, raw))
		}
	}
	h.WriteString(wbTokenCSS(s.wbLiveTokens()))
	{
		var markups []string
		for _, p := range popups {
			markups = append(markups, p.filled.html)
		}
		h.WriteString(s.wbClassesStyle(markups...))
	}
	for _, p := range popups {
		h.WriteString(s.wbPartCSS(c, p.doc, "wb-css-"+itoa64(p.id), func() bool { return !s.wbTemplatePreviewing(c) }))
		f.WriteString(s.wbPopupHTML(p))
		wbEmbedCSP(c, p.filled.html)
	}
	h.WriteString(wbPopupCSS)
	f.WriteString(wbPopupJS())
	if feats && !haveRuntime && site.Runtime != "" {
		f.WriteString("<script" + cspNonceAttr() + ">document.documentElement.classList.add('" + webbuilder.ClassJS + "')</script>\n")
		f.WriteString("<script" + cspNonceAttr() + " defer src=\"" + html.EscapeString(lb.HomeURL(webbuilder.SiteAssetsPath+site.Runtime)) + "\" id=\"web-builder-runtime-js\"></script>\n")
	}
	wbAddCacheTags(c, true, false)
	return h.String(), f.String()
}
