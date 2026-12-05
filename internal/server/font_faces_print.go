package server

import (
	"path"
	"strings"

	"wpgo/internal/themejson"
)

// wp_print_font_faces() for the fonts the user installed and activated: the faces of the merged
// theme.json's custom origin (settings.typography.fontFamilies.custom, which the Fonts modal saves into
// the user's global styles), in WP_Font_Face's format. The theme origin's faces come pregenerated
// (theme-json/font-faces.css); WordPress prints both in one <style class='wp-fonts-local'>, theme first.
//
// Hardening (on for everyone): a src must be an http(s) URL or a site-relative path, and is
// percent-encoded where CSS would end the url('…') string; data: URIs are not printed. Other values lose
// the characters that could end the declaration or the style element.

var fontFaceDefaults = []string{"font-family", "font-style", "font-weight", "font-display"}

var fontFaceValidProps = map[string]bool{"ascent-override": true, "descent-override": true, "font-display": true, "font-family": true,
	"font-stretch": true, "font-style": true, "font-weight": true, "font-variant": true, "font-feature-settings": true,
	"font-variation-settings": true, "line-gap-override": true, "size-adjust": true, "src": true, "unicode-range": true}

// userFontFacesCSS is the @font-face rules of theme t's custom-origin fonts ("" when there are none).
func (s *Server) userFontFacesCSS(t *Theme) string {
	d := s.themeTreeData(t)
	if d == nil || !d.blockTheme {
		return ""
	}
	st := d.tree.Settings()
	if st == nil {
		return ""
	}
	fams := st.Obj("typography").Obj("fontFamilies")
	if fams == nil {
		return ""
	}
	list, _ := fams.Value("custom").([]any)
	return fontFacesCSS(list)
}

// fontFacesCSS is WP_Font_Face::get_css() for theme.json font family definitions
// (WP_Font_Face_Resolver::parse_settings()).
func fontFacesCSS(families []any) string {
	var b strings.Builder
	for _, fv := range families {
		fam := themejson.AsObj(fv)
		if fam == nil {
			continue
		}
		faces, _ := fam.Value("fontFace").([]any)
		ff, _ := fam.Value("fontFamily").(string)
		if len(faces) == 0 || ff == "" {
			continue
		}
		name := ff
		if i := strings.IndexByte(name, ','); i >= 0 {
			name = name[:i]
		}
		name = fontCSSValue(strings.Trim(name, `"'`), true)
		if name == "" {
			continue
		}
		for _, fcv := range faces {
			if rule := fontFaceRule(themejson.AsObj(fcv), name); rule != "" {
				b.WriteString("@font-face{" + rule + "}\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func fontFaceRule(face *themejson.Obj, family string) string {
	if face == nil {
		return ""
	}
	props := map[string]any{"font-style": "normal", "font-weight": "400", "font-display": "fallback"}
	order := append([]string(nil), fontFaceDefaults...)
	for _, k := range face.Keys() {
		kk := themejson.KebabCase(k)
		if _, seen := props[kk]; !seen && kk != "font-family" {
			order = append(order, kk)
		}
		props[kk] = face.Value(k)
	}
	props["font-family"] = family
	var srcs []string
	switch v := props["src"].(type) {
	case string:
		srcs = []string{v}
	case []any:
		for _, it := range v {
			str, ok := it.(string)
			if !ok || str == "" {
				return ""
			}
			srcs = append(srcs, str)
		}
	}
	if len(srcs) == 0 {
		return ""
	}
	if d, _ := props["font-display"].(string); d != "auto" && d != "block" && d != "fallback" && d != "swap" && d != "optional" {
		props["font-display"] = "fallback"
	}
	if f, _ := props["font-family"].(string); strings.Contains(f, " ") {
		props["font-family"] = `"` + f + `"`
	}
	var b strings.Builder
	for _, k := range order {
		if !fontFaceValidProps[k] {
			continue
		}
		var val string
		if k == "src" {
			if val = fontCompileSrc(srcs); val == "" {
				return "" // no src left that may be printed
			}
		} else {
			switch t := props[k].(type) {
			case string:
				val = t
				if k != "font-family" {
					val = fontCSSValue(val, k == "font-variation-settings" || k == "font-feature-settings")
				}
			default:
				if t == nil {
					continue
				}
				val = fontCSSValue(themejson.ToString(t), false)
			}
		}
		if val != "" && val != "0" {
			b.WriteString(k + ":" + val + ";")
		}
	}
	return b.String()
}

// fontCompileSrc is order_src() + compile_src(): woff2, woff, ttf, eot, otf, one URL each.
func fontCompileSrc(srcs []string) string {
	byExt := map[string]string{}
	for _, u := range srcs {
		if safe := fontSafeURL(u); safe != "" {
			p := u
			if i := strings.IndexAny(p, "?#"); i >= 0 {
				p = p[:i]
			}
			byExt[strings.TrimPrefix(path.Ext(p), ".")] = safe
		}
	}
	var parts []string
	for _, f := range [][2]string{{"woff2", "woff2"}, {"woff", "woff"}, {"ttf", "truetype"}, {"eot", "embedded-opentype"}, {"otf", "opentype"}} {
		if u := byExt[f[0]]; u != "" {
			parts = append(parts, "url('"+u+"') format('"+f[1]+"')")
		}
	}
	return strings.Join(parts, ", ")
}

// fontSafeURL keeps http(s) URLs and site-relative paths, percent-encoding what would end the CSS
// string or the style element; anything else is "".
func fontSafeURL(u string) string {
	u = strings.TrimSpace(u)
	lower := strings.ToLower(u)
	switch {
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
	case strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.HasPrefix(u, `/\`):
	default:
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		ch := u[i]
		switch {
		case ch <= 0x20 || ch == 0x7f || strings.IndexByte(`'"()\<>{};`, ch) >= 0:
			b.WriteString("%" + strings.ToUpper(hex2(ch)))
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func hex2(c byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[c>>4], digits[c&15]})
}

// fontCSSValue drops what could end a declaration, rule or style element from a value; quotes are
// kept only where the property takes strings (font-family names, the *-settings tags), and only when
// they are balanced.
func fontCSSValue(v string, quotesOK bool) string {
	v = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`;{}<>\`, r) {
			return -1
		}
		if !quotesOK && (r == '"' || r == '\'') {
			return -1
		}
		return r
	}, v)
	if quotesOK && (strings.Count(v, `"`)%2 != 0 || strings.Count(v, "'")%2 != 0) {
		v = strings.NewReplacer(`"`, "", "'", "").Replace(v)
	}
	return strings.TrimSpace(strings.ReplaceAll(v, "/*", ""))
}
