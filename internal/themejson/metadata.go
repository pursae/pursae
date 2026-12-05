package themejson

// Constants of WP_Theme_JSON (WordPress 7.1). Ordered tables are slices: their order is the order of
// the generated CSS.

const (
	rootCSSPropertiesSelector = ":root"
	rootBlockSelector         = "body"
	latestSchema              = 3
)

var validOrigins = []string{"default", "blocks", "theme", "custom"}

// presetMeta is one entry of PRESETS_METADATA.
type presetMeta struct {
	path            []string
	preventOverride []string // nil: false
	useDefaultNames bool
	valueKey        string
	valueFunc       func(preset, settings, global *Obj) (any, bool) // nil unless value_func
	cssVars         string                                          // "" for duotone (null)
	classes         []presetClass
	properties      []string
}

type presetClass struct{ class, property string }

var presetsMetadata = []presetMeta{
	{path: []string{"dimensions", "aspectRatios"}, preventOverride: []string{"dimensions", "defaultAspectRatios"},
		valueKey: "ratio", cssVars: "--wp--preset--aspect-ratio--$slug", properties: []string{"aspect-ratio"}},
	{path: []string{"color", "palette"}, preventOverride: []string{"color", "defaultPalette"},
		valueKey: "color", cssVars: "--wp--preset--color--$slug",
		classes: []presetClass{
			{".has-$slug-color", "color"},
			{".has-$slug-background-color", "background-color"},
			{".has-$slug-border-color", "border-color"},
		},
		properties: []string{"color", "background-color", "border-color"}},
	{path: []string{"color", "gradients"}, preventOverride: []string{"color", "defaultGradients"},
		valueKey: "gradient", cssVars: "--wp--preset--gradient--$slug",
		classes:    []presetClass{{".has-$slug-gradient-background", "background"}},
		properties: []string{"background"}},
	{path: []string{"color", "duotone"}, preventOverride: []string{"color", "defaultDuotone"},
		properties: []string{"filter"}},
	{path: []string{"typography", "fontSizes"}, preventOverride: []string{"typography", "defaultFontSizes"},
		useDefaultNames: true, valueFunc: fontSizePresetValue, cssVars: "--wp--preset--font-size--$slug",
		classes:    []presetClass{{".has-$slug-font-size", "font-size"}},
		properties: []string{"font-size"}},
	{path: []string{"typography", "fontFamilies"},
		valueKey: "fontFamily", cssVars: "--wp--preset--font-family--$slug",
		classes:    []presetClass{{".has-$slug-font-family", "font-family"}},
		properties: []string{"font-family"}},
	{path: []string{"spacing", "spacingSizes"}, preventOverride: []string{"spacing", "defaultSpacingSizes"},
		useDefaultNames: true, valueKey: "size", cssVars: "--wp--preset--spacing--$slug",
		properties: []string{"padding", "margin"}},
	{path: []string{"shadow", "presets"}, preventOverride: []string{"shadow", "defaultPresets"},
		valueKey: "shadow", cssVars: "--wp--preset--shadow--$slug", properties: []string{"box-shadow"}},
	{path: []string{"border", "radiusSizes"},
		valueKey: "size", cssVars: "--wp--preset--border-radius--$slug", properties: []string{"border-radius"}},
	{path: []string{"dimensions", "dimensionSizes"},
		valueKey: "size", cssVars: "--wp--preset--dimension--$slug", properties: []string{"width", "height", "min-height"}},
}

// propertyMeta is one entry of PROPERTIES_METADATA: CSS property → path in a styles node.
type propertyMeta struct {
	name string
	path []string
}

var propertiesMetadata = []propertyMeta{
	{"aspect-ratio", []string{"dimensions", "aspectRatio"}},
	{"background", []string{"color", "gradient"}},
	{"background-color", []string{"color", "background"}},
	{"background-image", []string{"background", "backgroundImage"}},
	{"background-position", []string{"background", "backgroundPosition"}},
	{"background-repeat", []string{"background", "backgroundRepeat"}},
	{"background-size", []string{"background", "backgroundSize"}},
	{"background-attachment", []string{"background", "backgroundAttachment"}},
	{"border-radius", []string{"border", "radius"}},
	{"border-top-left-radius", []string{"border", "radius", "topLeft"}},
	{"border-top-right-radius", []string{"border", "radius", "topRight"}},
	{"border-bottom-left-radius", []string{"border", "radius", "bottomLeft"}},
	{"border-bottom-right-radius", []string{"border", "radius", "bottomRight"}},
	{"border-color", []string{"border", "color"}},
	{"border-width", []string{"border", "width"}},
	{"border-style", []string{"border", "style"}},
	{"border-top-color", []string{"border", "top", "color"}},
	{"border-top-width", []string{"border", "top", "width"}},
	{"border-top-style", []string{"border", "top", "style"}},
	{"border-right-color", []string{"border", "right", "color"}},
	{"border-right-width", []string{"border", "right", "width"}},
	{"border-right-style", []string{"border", "right", "style"}},
	{"border-bottom-color", []string{"border", "bottom", "color"}},
	{"border-bottom-width", []string{"border", "bottom", "width"}},
	{"border-bottom-style", []string{"border", "bottom", "style"}},
	{"border-left-color", []string{"border", "left", "color"}},
	{"border-left-width", []string{"border", "left", "width"}},
	{"border-left-style", []string{"border", "left", "style"}},
	{"color", []string{"color", "text"}},
	{"text-align", []string{"typography", "textAlign"}},
	{"column-count", []string{"typography", "textColumns"}},
	{"font-family", []string{"typography", "fontFamily"}},
	{"font-size", []string{"typography", "fontSize"}},
	{"font-style", []string{"typography", "fontStyle"}},
	{"font-weight", []string{"typography", "fontWeight"}},
	{"letter-spacing", []string{"typography", "letterSpacing"}},
	{"line-height", []string{"typography", "lineHeight"}},
	{"margin", []string{"spacing", "margin"}},
	{"margin-top", []string{"spacing", "margin", "top"}},
	{"margin-right", []string{"spacing", "margin", "right"}},
	{"margin-bottom", []string{"spacing", "margin", "bottom"}},
	{"margin-left", []string{"spacing", "margin", "left"}},
	{"min-height", []string{"dimensions", "minHeight"}},
	{"min-width", []string{"dimensions", "minWidth"}},
	{"outline-color", []string{"outline", "color"}},
	{"outline-offset", []string{"outline", "offset"}},
	{"outline-style", []string{"outline", "style"}},
	{"outline-width", []string{"outline", "width"}},
	{"padding", []string{"spacing", "padding"}},
	{"padding-top", []string{"spacing", "padding", "top"}},
	{"padding-right", []string{"spacing", "padding", "right"}},
	{"padding-bottom", []string{"spacing", "padding", "bottom"}},
	{"padding-left", []string{"spacing", "padding", "left"}},
	{"--wp--style--root--padding", []string{"spacing", "padding"}},
	{"--wp--style--root--padding-top", []string{"spacing", "padding", "top"}},
	{"--wp--style--root--padding-right", []string{"spacing", "padding", "right"}},
	{"--wp--style--root--padding-bottom", []string{"spacing", "padding", "bottom"}},
	{"--wp--style--root--padding-left", []string{"spacing", "padding", "left"}},
	{"text-decoration", []string{"typography", "textDecoration"}},
	{"text-shadow", []string{"typography", "textShadow"}},
	{"text-transform", []string{"typography", "textTransform"}},
	{"text-indent", []string{"typography", "textIndent"}},
	{"filter", []string{"filter", "duotone"}},
	{"box-shadow", []string{"shadow"}},
	{"height", []string{"dimensions", "height"}},
	{"width", []string{"dimensions", "width"}},
	{"writing-mode", []string{"typography", "writingMode"}},
}

var validTopLevelKeys = []string{"blockTypes", "customTemplates", "description", "patterns", "settings", "slug",
	"styles", "templateParts", "title", "version"}

// elements is ELEMENTS, in order.
var elements = []struct{ name, selector string }{
	{"link", "a:where(:not(.wp-element-button))"},
	{"heading", "h1, h2, h3, h4, h5, h6"},
	{"h1", "h1"},
	{"h2", "h2"},
	{"h3", "h3"},
	{"h4", "h4"},
	{"h5", "h5"},
	{"h6", "h6"},
	{"button", ".wp-element-button, .wp-block-button__link"},
	{"caption", ".wp-element-caption, .wp-block-audio figcaption, .wp-block-embed figcaption, .wp-block-gallery figcaption, .wp-block-image figcaption, .wp-block-table figcaption, .wp-block-video figcaption"},
	{"cite", "cite"},
	{"textInput", "textarea, input:where([type=email],[type=number],[type=password],[type=search],[type=text],[type=tel],[type=url])"},
	{"select", "select"},
}

func elementSelector(name string) (string, bool) {
	for _, e := range elements {
		if e.name == name {
			return e.selector, true
		}
	}
	return "", false
}

var validElementPseudoSelectors = map[string][]string{
	"link":   {":link", ":any-link", ":visited", ":hover", ":focus", ":focus-visible", ":active"},
	"button": {":link", ":any-link", ":visited", ":hover", ":focus", ":focus-visible", ":active"},
}

var validBlockPseudoSelectors = map[string][]string{
	"core/button":          {":hover", ":focus", ":focus-visible", ":active"},
	"core/navigation-link": {":hover", ":focus", ":focus-visible", ":active"},
}

var validBlockCustomStates = map[string][]string{
	"core/navigation-link": {"-current"},
}

var defaultViewportBreakpoints = []struct{ name, value string }{{"mobile", "480px"}, {"tablet", "782px"}}

var appearanceToolsOptIns = [][]string{
	{"background", "backgroundImage"},
	{"background", "backgroundSize"},
	{"background", "gradient"},
	{"border", "color"},
	{"border", "radius"},
	{"border", "style"},
	{"border", "width"},
	{"color", "link"},
	{"color", "heading"},
	{"color", "button"},
	{"color", "caption"},
	{"dimensions", "aspectRatio"},
	{"dimensions", "height"},
	{"dimensions", "minHeight"},
	{"dimensions", "minWidth"},
	{"dimensions", "width"},
	{"position", "sticky"},
	{"spacing", "blockGap"},
	{"spacing", "margin"},
	{"spacing", "padding"},
	{"typography", "lineHeight"},
	{"typography", "textColumns"},
}
