package server

import (
	"html/template"

	"wpgo/internal/webbuilder"
)

// Plugin art: the built-in plugins' icon in Pursae Modern, the same picture as on the pursae.com
// marketplace — the Pursae mascot on a soft two-colour tile, with a round badge in the plugin's
// own colour carrying what it does. Colours live in plugins.css (.pm-pa--<key>), not in style
// attributes, so the admin CSP stays strict.

// pluginArtMark is the Pursae mascot (marketplace #mark), white with a dark outline.
const pluginArtMark = `<svg class="pm-pa__mark" viewBox="0 0 64 64" aria-hidden="true"><path d="M14 59C13.2 50 12.6 38 13 28C13.5 15.5 22.6 7 34 7C45.6 7 55 16 55 27C55 38.5 45.6 47 34 47L27.5 47C22.5 47 18.6 50.6 14 59Z" fill="#fff" stroke="#16171A" stroke-width="4.2" stroke-linejoin="round"/><ellipse cx="30" cy="24.5" rx="3.1" ry="4.1" fill="#16171A"/><ellipse cx="41.5" cy="24.5" rx="3.1" ry="4.1" fill="#16171A"/></svg>`

// pluginArtGlyphs are the badge glyphs (256×256), drawn in currentColor.
var pluginArtGlyphs = map[string]string{
	"cart":      `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round"><path d="M20 36h32l28 124h120l24-92H62"/><circle cx="96" cy="212" r="14"/><circle cx="188" cy="212" r="14"/></g>`,
	"columns":   `<path fill="currentColor" d="M104,32H64A16,16,0,0,0,48,48V208a16,16,0,0,0,16,16h40a16,16,0,0,0,16-16V48A16,16,0,0,0,104,32Zm0,176H64V48h40ZM192,32H152a16,16,0,0,0-16,16V208a16,16,0,0,0,16,16h40a16,16,0,0,0,16-16V48A16,16,0,0,0,192,32Zm0,176H152V48h40Z"/>`,
	"search":    `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round"><circle cx="112" cy="112" r="72"/><path d="m164 164 56 56"/></g>`,
	"translate": `<rect x="20" y="28" width="116" height="116" rx="18" fill="none" stroke="currentColor" stroke-width="16"/><path d="M78 58 50 118M78 58l28 60M60 98h36" fill="none" stroke="currentColor" stroke-width="14" stroke-linecap="round" stroke-linejoin="round"/><rect x="112" y="108" width="124" height="124" rx="18" fill="currentColor"/><path class="pm-pa__cut" d="M140 150h68M174 138v12M154 204c18-10 30-26 34-54M172 170c8 18 20 30 38 38" fill="none" stroke-width="14" stroke-linecap="round" stroke-linejoin="round"/>`,
	"lightning": `<path fill="currentColor" d="M215.79,118.17a8,8,0,0,0-5-5.66L153.18,90.9l14.66-73.33a8,8,0,0,0-13.69-7l-112,120a8,8,0,0,0,3,13l57.63,21.61L88.16,238.43a8,8,0,0,0,13.69,7l112-120A8,8,0,0,0,215.79,118.17ZM109.37,214l10.47-52.38a8,8,0,0,0-5-9.06L62,132.71l84.62-90.66L136.16,94.43a8,8,0,0,0,5,9.06l52.8,19.8Z"/>`,
	"image":     `<path fill="currentColor" d="M216,40H40A16,16,0,0,0,24,56V200a16,16,0,0,0,16,16H216a16,16,0,0,0,16-16V56A16,16,0,0,0,216,40Zm0,16V158.75l-26.07-26.06a16,16,0,0,0-22.63,0l-20,20-44-44a16,16,0,0,0-22.62,0L40,149.37V56ZM40,172l52-52,80,80H40Zm176,28H194.63l-36-36,20-20L216,181.38V200ZM144,100a12,12,0,1,1,12,12A12,12,0,0,1,144,100Z"/>`,
	"shield":    `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round"><path d="M128 24 40 58v62c0 58 40 96 88 112 48-16 88-54 88-112V58Z"/><path d="m90 128 26 26 50-50"/></g>`,
	"restore":   `<path fill="currentColor" d="M224,128a96,96,0,0,1-94.71,96H128A95.38,95.38,0,0,1,62.1,197.8a8,8,0,0,1,11-11.63A80,80,0,1,0,71.43,71.39a3.07,3.070,0,0,1-.26.25L44.59,96H72a8,8,0,0,1,0,16H24a8,8,0,0,1-8-8V56a8,8,0,0,1,16,0V85.8L60.25,60A96,96,0,0,1,224,128Z"/>`,
	"rows":      `<path fill="currentColor" d="M208,136H48a16,16,0,0,0-16,16v40a16,16,0,0,0,16,16H208a16,16,0,0,0,16-16V152A16,16,0,0,0,208,136Zm0,56H48V152H208v40Zm0-144H48A16,16,0,0,0,32,64v40a16,16,0,0,0,16,16H208a16,16,0,0,0,16-16V64A16,16,0,0,0,208,48Zm0,56H48V64H208v40Z"/>`,
	"mail":      `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linejoin="round"><rect x="32" y="56" width="192" height="144" rx="16"/><path d="m36 64 92 72 92-72"/></g>`,
	"send":      `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round"><path d="M224 32 112 144"/><path d="M224 32 152 224l-40-80-80-40Z"/></g>`,
	"cookie":    `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round"><path d="M218 124a90 90 0 1 1-86-90 34 34 0 0 0 42 44 34 34 0 0 0 44 46Z"/><path d="M92 112h.1M100 168h.1M156 160h.1"/></g>`,
	"chart":     `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round"><path d="M36 36v184h184"/><path d="M84 180v-52M132 180V92M180 180v-80"/></g>`,
	"gauge":     `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round"><path d="M36 184a92 92 0 1 1 184 0"/><path d="m128 184 44-60"/><path d="M60 184h16M180 184h16"/></g>`,
	"chat":      `<path d="M40 64a24 24 0 0 1 24-24h128a24 24 0 0 1 24 24v88a24 24 0 0 1-24 24H104l-48 40v-40h0a16 16 0 0 1-16-16Z" fill="none" stroke="currentColor" stroke-width="18" stroke-linejoin="round"/>`,
	"code":      `<path fill="currentColor" d="M69.12,94.15,28.5,128l40.62,33.85a8,8,0,1,1-10.24,12.29l-48-40a8,8,0,0,1,0-12.29l48-40a8,8,0,0,1,10.24,12.3Zm176,27.7-48-40a8,8,0,1,0-10.24,12.3L227.5,128l-40.62,33.85a8,8,0,1,0,10.24,12.29l48-40a8,8,0,0,0,0-12.29ZM162.73,32.48a8,8,0,0,0-10.25,4.79l-64,176a8,8,0,0,0,4.79,10.26A8.14,8.14,0,0,0,96,224a8,8,0,0,0,7.52-5.27l64-176A8,8,0,0,0,162.73,32.48Z"/>`,
	"clock":     `<path fill="currentColor" d="M128,24A104,104,0,1,0,232,128,104.11,104.11,0,0,0,128,24Zm0,192a88,88,0,1,1,88-88A88.1,88.1,0,0,1,128,216Zm64-88a8,8,0,0,1-8,8H128a8,8,0,0,1-8-8V72a8,8,0,0,1,16,0v48h48A8,8,0,0,1,192,128Z"/>`,
	"pencil":    `<path fill="currentColor" d="M227.31,73.37,182.63,28.68a16,16,0,0,0-22.63,0L36.69,152A15.86,15.86,0,0,0,32,163.31V208a16,16,0,0,0,16,16H92.69A15.86,15.86,0,0,0,104,219.31L227.31,96a16,16,0,0,0,0-22.63ZM92.69,208H48V163.31l88-88L180.69,120ZM192,108.68,147.31,64l24-24L216,84.68Z"/>`,
	"book":      `<g fill="none" stroke="currentColor" stroke-width="18" stroke-linejoin="round"><path d="M128 72c-20-18-52-24-92-20v136c40-4 72 2 92 20 20-18 52-24 92-20V52c-40-4-72 2-92 20Z"/><path d="M128 72v136"/></g>`,
}

// pluginArtSpec is one built-in's badge glyph and colour key (.pm-pa--<key> in plugins.css).
type pluginArtSpec struct{ glyph, key string }

var pluginArtSpecs = map[string]pluginArtSpec{
	gooSlug:               {"cart", "commerce"},
	webbuilder.PluginSlug: {"columns", "builder"},
	seogoSlug:             {"search", "seo"},
	golylangSlug:          {"translate", "lang"},
	"wpgo-cache":          {"lightning", "cache"},
	gocdnSlug:             {"image", "cdn"},
	asSlug:                {"shield", "security"},
	bmgrSlug:              {"restore", "backup"},
	acfgoSlug:             {"rows", "fields"},
	gontactSlug:           {"mail", "contact"},
	msSlug:                {"send", "smtp"},
	gooikeSlug:            {"cookie", "cookie"},
	pixelSlug:             {"chart", "pixel"},
	analyticsSlug:         {"gauge", "analytics"},
	forumSlug:             {"chat", "forum"},
	hgSlug:                {"code", "headless"},
	maintSlug:             {"clock", "maint"},
	"classic-editor":      {"pencil", "classic"},
	flipbookSlug:          {"book", "flipbook"},
}

// pluginArt is the icon of a built-in plugin, or "" for any other plugin (they keep their own
// icon or the letter tile).
func pluginArt(slug string) template.HTML {
	sp, ok := pluginArtSpecs[slug]
	if !ok {
		return ""
	}
	return template.HTML(`<span class="pm-pa pm-pa--` + sp.key + `" aria-hidden="true">` + pluginArtMark +
		`<b class="pm-pa__g"><svg viewBox="0 0 256 256">` + pluginArtGlyphs[sp.glyph] + `</svg></b></span>`)
}

// Art is the row's built-in plugin icon ("" when it has none).
func (r pluginRow) Art() template.HTML { return pluginArt(r.Slug) }

// Art is the listing's built-in plugin icon ("" when it has none).
func (m marketItem) Art() template.HTML {
	if !m.Native {
		return ""
	}
	return pluginArt(m.Slug)
}
