package themejson

import (
	"html"
	"regexp"
	"strings"
)

// A port of safecss_filter_attr (wp-includes/kses.php, WordPress 7.1) without its filters: the CSS
// properties a style may set, url() values only with allowed protocols, gradients and CSS functions
// allowed, and nothing else that could break out of a declaration (\ ( & = } or a comment).

var safeStyleCSS = map[string]bool{}

func init() {
	for _, p := range strings.Fields(`background background-color background-image background-position background-repeat
		background-size background-attachment background-blend-mode border border-radius border-width border-color
		border-style border-right border-right-color border-right-style border-right-width border-bottom
		border-bottom-color border-bottom-left-radius border-bottom-right-radius border-bottom-style border-bottom-width
		border-left border-left-color border-left-style border-left-width border-top border-top-color
		border-top-left-radius border-top-right-radius border-top-style border-top-width border-spacing border-collapse
		caption-side columns column-count column-fill column-gap column-rule column-span column-width display color
		filter font font-family font-size font-style font-variant font-weight letter-spacing line-height text-align
		text-decoration text-indent text-transform white-space height min-height max-height width min-width max-width
		margin margin-right margin-bottom margin-left margin-top margin-block-start margin-block-end
		margin-inline-start margin-inline-end padding padding-right padding-bottom padding-left padding-top
		padding-block-start padding-block-end padding-inline-start padding-inline-end flex flex-basis flex-direction
		flex-flow flex-grow flex-shrink flex-wrap gap row-gap grid-template-columns grid-auto-columns
		grid-column-start grid-column-end grid-column grid-column-gap grid-template-rows grid-auto-rows grid-row-start
		grid-row-end grid-row grid-row-gap grid-gap justify-content justify-items justify-self align-content
		align-items align-self clear cursor direction float list-style-type object-fit object-position opacity
		overflow vertical-align writing-mode position top right bottom left z-index box-shadow aspect-ratio
		container-type fill fill-opacity fill-rule stroke stroke-dasharray stroke-dashoffset stroke-linecap
		stroke-linejoin stroke-miterlimit stroke-opacity stroke-width color-interpolation color-interpolation-filters
		paint-order stop-color stop-opacity flood-color flood-opacity lighting-color marker marker-end marker-mid
		marker-start clip-path clip-rule mask mask-type cx cy r rx ry x y d alignment-baseline baseline-shift
		dominant-baseline glyph-orientation-horizontal glyph-orientation-vertical text-anchor unicode-bidi
		word-spacing font-size-adjust font-stretch color-rendering image-rendering shape-rendering text-rendering
		vector-effect transform transform-origin pointer-events visibility`) {
		safeStyleCSS[p] = true
	}
}

var cssURLDataTypes = map[string]bool{"background": true, "background-image": true, "cursor": true, "filter": true,
	"list-style": true, "list-style-image": true, "clip-path": true, "fill": true, "marker": true, "marker-end": true,
	"marker-mid": true, "marker-start": true, "mask": true, "stroke": true}

var cssGradientDataTypes = map[string]bool{"background": true, "background-image": true}

// allowedProtocols is wp_allowed_protocols().
var allowedProtocols = []string{"http", "https", "ftp", "ftps", "mailto", "news", "irc", "irc6", "ircs", "gopher",
	"nntp", "feed", "telnet", "mms", "rtsp", "sms", "svn", "tel", "fax", "xmpp", "webcal", "urn"}

var (
	customVarName = regexp.MustCompile(`^--[a-zA-Z0-9-_]+$`)
	urlMatch      = regexp.MustCompile(`url\([^)]+\)`)
	gradientMatch = regexp.MustCompile(`(?:repeating-)?(?:linear|radial|conic)-gradient\((?:[^()]|\([^()]*\))*\)`)
	urlPieces     = regexp.MustCompile(`^url\(\s*(['"]?)(.*)\s*\)$`)
	cssFuncName   = regexp.MustCompile(`\b(?:var|calc|min|max|minmax|clamp|repeat|matrix|matrix3d|perspective|rotate|rotate3d|rotateX|rotateY|rotateZ|scale|scale3d|scaleX|scaleY|scaleZ|skew|skewX|skewY|translate|translate3d|translateX|translateY|translateZ|circle|ellipse|inset|path|polygon|rect|shape|xywh)\(`)
	unsafeCSS     = regexp.MustCompile(`[\\(&=}]|/\*`)
)

// isSafeCSSDeclaration is WP_Theme_JSON::is_safe_css_declaration, plus (Pursae, beyond WordPress) a
// value may not hold a declaration separator: WordPress filters "red; <anything>" item by item, accepts
// it when the first item is safe and then stores the raw value, so the later items reach the output
// unchecked. A ";" inside parentheses or quotes (url(data:image/png;base64,…)) is not a separator.
func isSafeCSSDeclaration(property, value string) bool {
	if hasTopLevelSemicolon(value) {
		return false
	}
	return strings.TrimSpace(html.EscapeString(safecssFilterAttr(property+": "+value))) != ""
}

var stripNewlinesTabs = strings.NewReplacer("\n", "", "\r", "", "\t", "")

// safecssFilterAttr is safecss_filter_attr.
func safecssFilterAttr(css string) string {
	css = strings.ReplaceAll(css, "\x00", "")
	css = stripNewlinesTabs.Replace(css)
	var out []string
	for _, item := range strings.Split(strings.TrimSpace(css), ";") {
		if item == "" {
			continue
		}
		item = strings.TrimSpace(item)
		test := item
		found, urlAttr, gradientAttr := false, false, false
		var value string
		if !strings.Contains(item, ":") {
			found = true
		} else {
			parts := strings.SplitN(item, ":", 2)
			prop := strings.TrimSpace(parts[0])
			value = parts[1]
			isCustomVar := customVarName.MatchString(prop)
			if safeStyleCSS[prop] || isCustomVar {
				found = true
				urlAttr = cssURLDataTypes[prop]
				gradientAttr = cssGradientDataTypes[prop]
			}
			if isCustomVar {
				v := strings.TrimSpace(value)
				urlAttr = strings.HasPrefix(v, "url(")
				gradientAttr = strings.Contains(v, "-gradient(")
			}
		}
		if found && urlAttr {
			for _, m := range urlMatch.FindAllString(value, -1) {
				p := urlPieces.FindStringSubmatch(m)
				u := ""
				if p != nil {
					u = strings.TrimSuffix(p[2], p[1])
				}
				u = strings.TrimSpace(u)
				if u == "" || !goodProtocol(u) {
					found = false
					break
				}
				test = strings.ReplaceAll(test, m, "")
			}
		}
		if found && gradientAttr {
			for _, m := range gradientMatch.FindAllString(test, -1) {
				test = strings.ReplaceAll(test, m, "")
			}
		}
		if !found {
			continue
		}
		test = stripCSSFunctions(test)
		if !unsafeCSS.MatchString(test) {
			out = append(out, item)
		}
	}
	return strings.Join(out, ";")
}

// stripCSSFunctions removes the allowed CSS functions with their (balanced) arguments, as the recursive
// PCRE pattern of safecss_filter_attr does; an unbalanced call is left in place (and then rejected).
func stripCSSFunctions(s string) string {
	for {
		loc := cssFuncName.FindStringIndex(s)
		if loc == nil {
			return s
		}
		depth := 0
		end := -1
		for i := loc[1] - 1; i < len(s); i++ {
			switch s[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					end = i + 1
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			return s
		}
		s = s[:loc[0]] + s[end:]
	}
}

// goodProtocol reports whether wp_kses_bad_protocol( $url, wp_allowed_protocols() ) leaves the URL as it
// is: no scheme, or an allowed one.
func goodProtocol(u string) bool {
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, u)
	i := strings.IndexByte(clean, ':')
	if i < 0 {
		return true
	}
	scheme := strings.ToLower(strings.TrimSpace(clean[:i]))
	if strings.ContainsAny(scheme, "/?#") {
		return true // a ':' after a path: no scheme
	}
	for _, p := range allowedProtocols {
		if scheme == p {
			return true
		}
	}
	return false
}

// hasTopLevelSemicolon reports whether value has a ";" outside parentheses and quotes.
func hasTopLevelSemicolon(value string) bool {
	depth := 0
	var quote rune
	for _, r := range value {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(':
			depth++
		case r == ')':
			if depth > 0 {
				depth--
			}
		case r == ';' && depth == 0:
			return true
		}
	}
	return false
}
