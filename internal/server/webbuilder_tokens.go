package server

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"wpgo/internal/webbuilder"
)

// Design tokens of the Pursae Web Builder: site-wide colours and fonts kept as CSS custom
// properties. One <style id="wb-tokens"> in the head of every page with builder parts defines
// them on :root, so a snapshot or a part's CSS that reads var(--wb-color-primary) follows a change
// at once, without publishing the pages again. Edited in Settings › Web Builder and through
// web-builder/v2/site-settings ("tokens").

const wbTokensOption = "web_builder_tokens"

// wbTokenColors / wbTokenFonts are the token names (CSS: --wb-color-<name>, --wb-font-<name>).
var (
	wbTokenColors = []string{"primary", "secondary", "accent", "text", "background"}
	wbTokenFonts  = []string{"heading", "body"}
)

type wbTokens struct {
	Colors map[string]string `json:"colors"`
	Fonts  map[string]string `json:"fonts"`
	// Palette: the site's own colours, --wb-color-<slug>.
	Palette map[string]string `json:"palette"`
	// Values: the scales and global text, link and button styles of wbTokenSpecs, --wb-<key>.
	Values map[string]string `json:"values"`
	// Breakpoints: the widest tablet and mobile (px) of device styles and device visibility.
	Breakpoints webbuilder.Breakpoints `json:"breakpoints"`
}

// wbTokenSpecs are the names and kinds of wbTokens.Values, mirrored by builder/host/site-settings.ts
// (TOKEN_VALUES; TestWBTokenSpecsMatchEditor).
var wbTokenSpecs = []struct{ Key, Kind string }{
	{"text-sm", "len"}, {"text-md", "len"}, {"text-lg", "len"}, {"text-xl", "len"}, {"text-2xl", "len"},
	{"space-xs", "len"}, {"space-sm", "len"}, {"space-md", "len"}, {"space-lg", "len"}, {"space-xl", "len"},
	{"size-narrow", "len"}, {"size-content", "len"}, {"size-wide", "len"},
	{"radius-sm", "len"}, {"radius-md", "len"}, {"radius-lg", "len"},
	{"shadow-sm", "shadow"}, {"shadow-md", "shadow"}, {"shadow-lg", "shadow"},
	{"h-color", "color"}, {"h-scale", "num"}, {"h-weight", "weight"}, {"h-leading", "num"}, {"h-tracking", "len"}, {"h-transform", "transform"},
	{"p-size", "len"}, {"p-leading", "num"},
	{"a-color", "color"}, {"a-decoration", "decoration"},
	{"btn-radius", "len"}, {"btn-weight", "weight"}, {"btn-size", "len"}, {"btn-transform", "transform"},
}

const wbTokenPaletteMax = 24

var (
	wbTokenSlugRE   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	wbTokenLenRE    = regexp.MustCompile(`^(?:0|-?(?:[0-9]{1,5}(?:\.[0-9]{1,4})?|\.[0-9]{1,4})(?:px|rem|em|%|vw|vh|ch))$`)
	wbTokenNumRE    = regexp.MustCompile(`^[0-9]{1,2}(?:\.[0-9]{1,3})?$`)
	wbTokenWeightRE = regexp.MustCompile(`^[1-9]00$`)
	wbTokenShadowRE = regexp.MustCompile(`^(?:none|[0-9a-zA-Z#(),.%/ -]{3,200})$`)
	wbTokenClampRE  = regexp.MustCompile(`^(?:clamp|min|max|calc)\([0-9a-z.,%+*/() -]{3,100}\)$`)
)

// wbTokenValue returns v when it is a safe value of the kind. A colour, length or shadow may also
// read another token.
func wbTokenValue(kind, v string) (string, bool) {
	v = strings.TrimSpace(v)
	ok := false
	switch kind {
	case "len":
		ok = wbTokenLenRE.MatchString(v) || wbTokenClampRE.MatchString(v) && strings.Count(v, "(") == strings.Count(v, ")")
	case "num":
		ok = wbTokenNumRE.MatchString(v)
	case "weight":
		ok = wbTokenWeightRE.MatchString(v)
	case "shadow":
		ok = wbTokenShadowRE.MatchString(v) && strings.Count(v, "(") == strings.Count(v, ")") && !strings.Contains(strings.ToLower(v), "url") && !strings.Contains(strings.ToLower(v), "expression")
	case "transform":
		ok = v == "none" || v == "uppercase" || v == "lowercase" || v == "capitalize"
	case "decoration":
		ok = v == "none" || v == "underline"
	case "color":
		if m := wbTokenVarRE.FindStringSubmatch(v); m != nil {
			return v, true
		}
		return wbTokenColor(v)
	}
	if !ok {
		return "", false
	}
	return v, true
}

var wbTokenVarRE = regexp.MustCompile(`^var\(--wb-color-[a-z][a-z0-9-]{0,31}\)$`)

var (
	wbTokenHexRE  = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	wbTokenFuncRE = regexp.MustCompile(`^(?:rgb|rgba|hsl|hsla)\(\s*[0-9.]+(?:deg|%)?(?:\s*[,\s/]\s*[0-9.]+%?){2,3}\s*\)$`)
	wbTokenFontRE = regexp.MustCompile(`^[A-Za-z0-9 ,'"_-]{1,120}$`)
)

// wbColorNames are CSS's named colours, transparent and currentcolor.
var wbColorNames = func() map[string]bool {
	out := map[string]bool{}
	for n := range strings.FieldsSeq(`
	aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue blueviolet brown
	burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson cyan darkblue darkcyan
	darkgoldenrod darkgray darkgreen darkgrey darkkhaki darkmagenta darkolivegreen darkorange darkorchid
	darkred darksalmon darkseagreen darkslateblue darkslategray darkslategrey darkturquoise darkviolet deeppink
	deepskyblue dimgray dimgrey dodgerblue firebrick floralwhite forestgreen fuchsia gainsboro ghostwhite gold
	goldenrod gray green greenyellow grey honeydew hotpink indianred indigo ivory khaki lavender lavenderblush
	lawngreen lemonchiffon lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen lightgrey
	lightpink lightsalmon lightseagreen lightskyblue lightslategray lightslategrey lightsteelblue lightyellow
	lime limegreen linen magenta maroon mediumaquamarine mediumblue mediumorchid mediumpurple mediumseagreen
	mediumslateblue mediumspringgreen mediumturquoise mediumvioletred midnightblue mintcream mistyrose moccasin
	navajowhite navy oldlace olive olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise
	palevioletred papayawhip peachpuff peru pink plum powderblue purple rebeccapurple red rosybrown royalblue
	saddlebrown salmon sandybrown seagreen seashell sienna silver skyblue slateblue slategray slategrey snow
	springgreen steelblue tan teal thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen
	transparent currentcolor`) {
		out[n] = true
	}
	return out
}()

// wbTokenColor returns v when it is a safe CSS colour (hex, rgb/hsl function or a colour name).
func wbTokenColor(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if wbTokenHexRE.MatchString(v) || wbTokenFuncRE.MatchString(v) || wbColorNames[strings.ToLower(v)] {
		return v, true
	}
	return "", false
}

// wbTokenFont returns v when it is a plain font-family list (names, commas, quotes).
func wbTokenFont(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if wbTokenFontRE.MatchString(v) && strings.Count(v, `"`)%2 == 0 && strings.Count(v, `'`)%2 == 0 {
		return v, true
	}
	return "", false
}

// wbSanitizeTokens keeps only the known, valid tokens; invalid values are dropped.
func wbSanitizeTokens(in wbTokens) wbTokens {
	out := wbTokens{Colors: map[string]string{}, Fonts: map[string]string{}, Palette: map[string]string{}, Values: map[string]string{}, Breakpoints: in.Breakpoints.Normalize()}
	for _, k := range wbTokenColors {
		if v, ok := wbTokenColor(in.Colors[k]); ok {
			out.Colors[k] = v
		}
	}
	for _, k := range wbTokenFonts {
		if v, ok := wbTokenFont(in.Fonts[k]); ok {
			out.Fonts[k] = v
		}
	}
	for _, k := range slices.Sorted(maps.Keys(in.Palette)) {
		if v, ok := wbTokenColor(in.Palette[k]); ok && wbTokenSlugRE.MatchString(k) && !slices.Contains(wbTokenColors, k) && len(out.Palette) < wbTokenPaletteMax {
			out.Palette[k] = v
		}
	}
	for _, d := range wbTokenSpecs {
		if v, ok := wbTokenValue(d.Kind, in.Values[d.Key]); ok {
			out.Values[d.Key] = v
		}
	}
	return out
}

// wbTokenError is what is wrong with the values somebody wants to store: the first one that is not what its
// field holds, with the field's name ("" for none). wbSanitizeTokens would drop it without a word.
func wbTokenError(in wbTokens) (field, value string, color bool) {
	for _, k := range wbTokenColors {
		if v := strings.TrimSpace(in.Colors[k]); v != "" {
			if _, ok := wbTokenColor(v); !ok {
				return "--wb-color-" + k, v, true
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(in.Palette)) {
		if v := strings.TrimSpace(in.Palette[k]); v != "" {
			if _, ok := wbTokenColor(v); !ok {
				return "--wb-color-" + k, v, true
			}
		}
	}
	for _, k := range wbTokenFonts {
		if v := strings.TrimSpace(in.Fonts[k]); v != "" {
			if _, ok := wbTokenFont(v); !ok {
				return "--wb-font-" + k, v, false
			}
		}
	}
	for _, d := range wbTokenSpecs {
		if v := strings.TrimSpace(in.Values[d.Key]); v != "" {
			if _, ok := wbTokenValue(d.Kind, v); !ok {
				return "--wb-" + d.Key, v, d.Kind == "color"
			}
		}
	}
	return "", "", false
}

// wbSiteTokens is the stored tokens (always sanitized, never nil maps).
func (s *Server) wbSiteTokens() wbTokens {
	var t wbTokens
	if raw := s.settings.String(wbTokensOption); raw != "" {
		_ = json.Unmarshal([]byte(raw), &t)
	}
	return wbSanitizeTokens(t)
}

// wbLiveTokens is what pages and the canvas get: the stored tokens, with the site style's brand colour
// as Primary while Primary has no value of its own (one brand colour, not two).
func (s *Server) wbLiveTokens() wbTokens {
	t := s.wbSiteTokens()
	if st := s.wbSiteStyle(); t.Colors["primary"] == "" && st != nil {
		if v, ok := wbTokenColor(st.Brand); ok {
			t.Colors["primary"] = v
		}
	}
	return t
}

// wbTokenRules is the tokens' own CSS: the variables, the global text, link and button styles and the
// device visibility at custom breakpoints. The editor puts the same rules on its canvas, so the
// selectors go through .cv (the page root there and in a snapshot). "" while nothing is set.
//
// An element's own styles win over a global style: headings read the variables in their style
// attribute (sections.tsx useType), the other rules lose to it.
func wbTokenRules(t wbTokens) string {
	var decl []string
	for _, k := range wbTokenColors {
		if v := t.Colors[k]; v != "" {
			decl = append(decl, "--wb-color-"+k+":"+v)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(t.Palette)) {
		decl = append(decl, "--wb-color-"+k+":"+t.Palette[k])
	}
	for _, k := range wbTokenFonts {
		if v := t.Fonts[k]; v != "" {
			decl = append(decl, "--wb-font-"+k+":"+v)
		}
	}
	for _, d := range wbTokenSpecs {
		if v := t.Values[d.Key]; v != "" {
			decl = append(decl, "--wb-"+d.Key+":"+v)
		}
	}
	var b strings.Builder
	if len(decl) > 0 {
		b.WriteString(":root{" + strings.Join(decl, ";") + "}\n")
	}
	for _, r := range []struct{ key, sel, prop string }{
		{"h-color", wbTokenHead + wbTokenOnLight, "color"}, {"h-transform", wbTokenHead, "text-transform"},
		{"p-size", wbTokenPara, "font-size"}, {"p-leading", wbTokenPara, "line-height"},
		{"a-color", ".cv .rt a" + wbTokenOnLight, "color"}, {"a-decoration", ".cv .rt a", "text-decoration-line"},
		{"btn-weight", wbTokenBtn, "font-weight"}, {"btn-size", wbTokenBtn, "font-size"}, {"btn-transform", wbTokenBtn, "text-transform"},
	} {
		if t.Values[r.key] != "" {
			b.WriteString(r.sel + "{" + r.prop + ":var(--wb-" + r.key + ")}\n")
		}
	}
	if t.Values["btn-radius"] != "" { // the root's style attribute sets --r-btn from the design's corners
		b.WriteString(".cv{--r-btn:var(--wb-btn-radius)!important}\n")
	}
	if bp := t.Breakpoints; wbCustomBreakpoints(bp) {
		m, tb := strconv.Itoa(bp.Mobile), strconv.Itoa(bp.Tablet)
		b.WriteString("@container (max-width:" + m + "px){.wb-hide-mobile{display:none!important}}\n" +
			"@container (min-width:" + strconv.Itoa(bp.Mobile+1) + "px) and (max-width:" + tb + "px){.wb-hide-tablet{display:none!important}}\n" +
			"@container (min-width:" + strconv.Itoa(bp.Tablet+1) + "px){.wb-hide-desktop{display:none!important}}\n")
	}
	return b.String()
}

// Small print (12-14 px) keeps its size.
const (
	wbTokenHead = `.cv [style*="--wb-h-scale"]` //nolint:gosec // G101: a CSS selector, not a credential
	// The heading and link colors are chosen for light backgrounds: a section in the Brand or Dark
	// palette (light text: data.ts palette()) keeps its own, or they could not be read. The style
	// attribute is "--fg:#fff…" in published markup and "--fg: #fff…" on the editor's canvas.
	wbTokenOnLight = `:not(:is([style*="--fg:#ffffff"],[style*="--fg: #ffffff"],[style*="--fg:#f2f3f5"],[style*="--fg: #f2f3f5"]) *)` //nolint:gosec // G101: a CSS selector, not a credential
	wbTokenPara    = `.cv p:not([class*="text-[12"],[class*="text-[13"],[class*="text-[14"])`                                         //nolint:gosec // G101: a CSS selector, not a credential
	wbTokenBtn     = `.cv :is(a,button)[style*="--r-btn"]`                                                                            //nolint:gosec // G101: a CSS selector, not a credential
)

func wbCustomBreakpoints(b webbuilder.Breakpoints) bool {
	return b != (webbuilder.Breakpoints{}) && b.Normalize() != webbuilder.DefaultBreakpoints
}

// wbBreakpointCSS moves a snapshot's device styles (webbuilder.NativeLocalCSS prints the default
// widths) to the site's breakpoints, so a change applies without publishing the pages again.
func wbBreakpointCSS(css string, b webbuilder.Breakpoints) string {
	if !wbCustomBreakpoints(b) {
		return css
	}
	return wbLocalQueryRE.ReplaceAllStringFunc(css, func(m string) string {
		if strings.Contains(m, strconv.Itoa(webbuilder.DefaultBreakpoints.Tablet)) {
			return "@container (max-width:" + strconv.Itoa(b.Tablet) + "px)"
		}
		return "@container (max-width:" + strconv.Itoa(b.Mobile) + "px)"
	})
}

var wbLocalQueryRE = regexp.MustCompile(`@container \(max-width: ?(?:1023|639)px\)`)

// wbBreakpointHTML gives the parts that are hidden on a device (sections.tsx hideOnClass) the
// classes of wbTokenRules, at the site's breakpoints.
func wbBreakpointHTML(h string, b webbuilder.Breakpoints) string {
	if !wbCustomBreakpoints(b) {
		return h
	}
	return wbHideClasses.Replace(h)
}

var wbHideClasses = strings.NewReplacer(
	"@min-[640px]:@max-[1024px]:hidden!", "wb-hide-tablet",
	"@max-[640px]:hidden!", "wb-hide-mobile",
	"@min-[1024px]:hidden!", "wb-hide-desktop",
)

// wbTokensBoot is what the editor needs of the tokens (Boot.site.tokens, site-settings tokens_view):
// the canvas's CSS, the variables its fields offer and the breakpoints.
type wbTokensBoot struct {
	CSS         string                 `json:"css"`
	Vars        []wbTokenVar           `json:"vars"`
	Breakpoints webbuilder.Breakpoints `json:"breakpoints"`
}

type wbTokenVar struct {
	Group string `json:"group"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

func wbTokensView(t wbTokens) wbTokensBoot {
	out := wbTokensBoot{CSS: wbTokenRules(t), Vars: []wbTokenVar{}, Breakpoints: t.Breakpoints}
	add := func(group, name, v string) {
		if v != "" {
			out.Vars = append(out.Vars, wbTokenVar{group, name, v})
		}
	}
	for _, k := range wbTokenColors {
		add("color", "color-"+k, t.Colors[k])
	}
	for _, k := range slices.Sorted(maps.Keys(t.Palette)) {
		add("color", "color-"+k, t.Palette[k])
	}
	for _, k := range wbTokenFonts {
		add("font", "font-"+k, t.Fonts[k])
	}
	for _, d := range wbTokenSpecs {
		if group, _, _ := strings.Cut(d.Key, "-"); slices.Contains([]string{"text", "space", "size", "radius", "shadow"}, group) {
			add(group, d.Key, t.Values[d.Key])
		}
	}
	return out
}

// wbTokenCSS is the <style> element of the tokens, with the base rules of sub-menu levels (a
// menu-bound list indents wb-menu-d<level> links). Always printed on a page with builder parts: the
// menu rules are static, the :root block only appears once a token is set.
func wbTokenCSS(t wbTokens) string {
	var b strings.Builder
	b.WriteString("<style id=\"wb-tokens\">\n")
	b.WriteString(wbTokenRules(t))
	b.WriteString(".wb-menu-d1{padding-inline-start:1em}.wb-menu-d2{padding-inline-start:2em}\n")
	b.WriteString(wbDropdownCSS)
	b.WriteString("</style>\n")
	return b.String()
}

// wbSetTokens stores sanitized tokens (empty values clear a token).
func (s *Server) wbSetTokens(ctx context.Context, t wbTokens) error {
	raw, err := json.Marshal(wbSanitizeTokens(t))
	if err != nil {
		return err
	}
	return s.settings.Set(ctx, map[string]any{wbTokensOption: string(raw)})
}

// wbTokenField is one input of the design tokens section of Settings › Web Builder.
type wbTokenField struct {
	Name, Label, CSSVar, Value string
	Color                      bool
}

func (s *Server) wbTokenFields() []wbTokenField {
	t := s.wbSiteTokens()
	var out []wbTokenField
	for _, k := range wbTokenColors {
		out = append(out, wbTokenField{Name: "wb_token_color_" + k, Label: strings.ToUpper(k[:1]) + k[1:] + " color", CSSVar: "--wb-color-" + k, Value: t.Colors[k], Color: true})
	}
	for _, k := range wbTokenFonts {
		out = append(out, wbTokenField{Name: "wb_token_font_" + k, Label: strings.ToUpper(k[:1]) + k[1:] + " font", CSSVar: "--wb-font-" + k, Value: t.Fonts[k]})
	}
	return out
}

// wbDropdownCSS folds the sub-menus of a builder nav (data-wb-menu-tree="dropdown": a top-level
// item with sub-items is span.wb-menu-group holding its link and span.wb-menu-sub) into drop-downs
// that open on hover and keyboard focus, in the section's own colours (--bg, --fg, --line). In a
// mobile menu (details[data-wb-menu]) and a column menu (.wb-menu-col) they stay open below their
// parent, indented.
const wbDropdownCSS = `.wb-menu-group{position:relative;display:inline-flex;align-items:center}` +
	`.wb-menu-group>a.has-children::after{content:"";display:inline-block;width:.34em;height:.34em;margin-inline-start:.45em;border:solid currentColor;border-width:0 1.5px 1.5px 0;transform:translateY(-.18em) rotate(45deg);opacity:.7}` +
	`.wb-menu-sub{display:none;position:absolute;top:100%;inset-inline-start:0;z-index:60;min-width:12rem;flex-direction:column;padding:.4rem 0;background:var(--bg,#fff);color:var(--fg,#121418);border:1px solid var(--line,rgba(0,0,0,.1));border-radius:10px;box-shadow:0 18px 40px -18px rgba(0,0,0,.35)}` +
	`.wb-menu-group:hover>.wb-menu-sub,.wb-menu-group:focus-within>.wb-menu-sub{display:flex}` +
	`.wb-menu-sub>a{display:block;padding:.45em 1.1em;white-space:nowrap;color:inherit;text-align:start}` +
	`.wb-menu-sub>a.wb-menu-d2{padding-inline-start:2.1em}` +
	`details[data-wb-menu] .wb-menu-group,.wb-menu-col .wb-menu-group{display:block}` +
	`details[data-wb-menu] .wb-menu-sub,.wb-menu-col .wb-menu-sub{display:flex;position:static;min-width:0;padding:0 0 0 1em;background:none;border:0;border-radius:0;box-shadow:none}` +
	`details[data-wb-menu] .wb-menu-sub>a,.wb-menu-col .wb-menu-sub>a{padding:.35em 0}` +
	`details[data-wb-menu] .wb-menu-sub>a.wb-menu-d2,.wb-menu-col .wb-menu-sub>a.wb-menu-d2{padding-inline-start:1em}` + "\n"

// wbRegionCSS: a site layout's region settings (webbuilder.LayoutSettings, contract §11.13) on
// Hello Pursae's part wrappers: a sticky / overlay header region, the footer at the bottom of a
// short page (body.wb-foot-bottom). Printed only on a page where one of them is on.
const wbRegionCSS = `<style id="wb-regions">
.wb-part-header.wb-part-sticky{position:sticky;top:0;z-index:40}
.wb-part-header.wb-part-overlay{position:absolute;left:0;right:0;top:0;z-index:40}
.wb-part-header.wb-part-overlay.wb-part-sticky{position:fixed}
.wb-part-overlay>.wb-page>*,.wb-part-overlay>[data-wb-design]>.wb-page>*{background-color:transparent!important;background-image:none!important;box-shadow:none!important}
.admin-bar .wb-part-sticky,.admin-bar .wb-part-overlay{top:32px}
@media screen and (max-width:782px){.admin-bar .wb-part-sticky,.admin-bar .wb-part-overlay{top:46px}}
body.wb-foot-bottom{min-height:100vh;display:flex;flex-direction:column}
body.admin-bar.wb-foot-bottom{min-height:calc(100vh - 32px)}
body.wb-foot-bottom>#content{flex:1 0 auto}
</style>
`
