package blocksupports

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"wpgo/internal/styleengine"
	tj "wpgo/internal/themejson"
)

// Layout support (wp-includes/block-supports/layout.php).

var unsafeGap = regexp.MustCompile(`[\\(&=}]|/\*`)

// sanitizeBlockGap is wp_sanitize_block_gap_value.
func sanitizeBlockGap(v any) any {
	if o := tj.AsObj(v); o != nil {
		out := tj.NewObj()
		for _, k := range o.Keys() {
			x := o.Value(k)
			switch {
			case !isScalar(x):
				out.Set(k, nil)
			case !tj.IsEmpty(x) && unsafeGap.MatchString(tj.ToString(x)):
				out.Set(k, nil)
			default:
				out.Set(k, x)
			}
		}
		return out
	}
	if l, ok := v.([]any); ok {
		out := make([]any, len(l))
		for i, x := range l {
			if !isScalar(x) || (!tj.IsEmpty(x) && unsafeGap.MatchString(tj.ToString(x))) {
				out[i] = nil
			} else {
				out[i] = x
			}
		}
		return out
	}
	if s, ok := v.(string); ok && s != "" && unsafeGap.MatchString(s) {
		return nil
	}
	return v
}

func isScalar(v any) bool {
	switch v.(type) {
	case nil, *tj.Obj, []any:
		return false
	}
	return true
}

var childKeys = []string{"selfStretch", "flexSize", "columnStart", "columnSpan", "rowStart", "rowSpan"}

// layoutChildValues is wp_get_layout_child_values.
func layoutChildValues(layout any) *tj.Obj {
	out := tj.NewObj()
	o := tj.AsObj(layout)
	for _, k := range o.Keys() {
		if slices.Contains(childKeys, k) {
			out.Set(k, o.Value(k))
		}
	}
	return out
}

// layoutContainerValues is wp_get_layout_container_values.
func layoutContainerValues(layout any) *tj.Obj {
	out := tj.NewObj()
	o := tj.AsObj(layout)
	for _, k := range o.Keys() {
		if !slices.Contains(childKeys, k) {
			out.Set(k, o.Value(k))
		}
	}
	return out
}

// presetSpacingVar turns "var:preset|spacing|40" into "var(--wp--preset--spacing--40)".
func presetSpacingVar(v any) any {
	s, ok := v.(string)
	if !ok || !strings.Contains(s, "var:preset|spacing|") {
		return v
	}
	return "var(--wp--preset--spacing--" + tj.KebabCase(s[strings.LastIndex(s, "|")+1:]) + ")"
}

// decls builds declarations from property/value pairs; non-string values are skipped (add_declaration).
func decls(pairs ...any) *styleengine.Decls {
	d := styleengine.NewDecls()
	for i := 0; i+1 < len(pairs); i += 2 {
		if s, ok := pairs[i+1].(string); ok {
			d.Add(pairs[i].(string), s)
		}
	}
	return d
}

// truthy is PHP's ! empty().
func truthy(v any) bool { return !tj.IsEmpty(v) }

type layoutStyleOptions struct {
	viewportOverrides   *tj.Obj // nil: none
	rulesGroup          string
	hasBlockGapOverride bool
}

// layoutStyle is wp_get_layout_style.
func (c *Context) layoutStyle(selector string, layout *tj.Obj, hasGapSupport bool, gap any, skipGap bool, fallbackGap any, blockSpacing any, opts layoutStyleOptions) string {
	base := layout
	if base == nil {
		base = tj.NewObj()
	}
	forStyles := base
	if opts.viewportOverrides != nil {
		forStyles = base.Clone()
		for _, k := range opts.viewportOverrides.Keys() {
			forStyles.Set(k, opts.viewportOverrides.Value(k))
		}
	}
	layoutType := "default"
	if t, ok := base.Value("type").(string); ok {
		layoutType = t
	} else if base.Has("type") && base.Value("type") != nil {
		layoutType = tj.ToString(base.Value("type"))
	}
	hasOverride := func(p string) bool { return opts.viewportOverrides != nil && opts.viewportOverrides.Has(p) }
	outputGap := opts.viewportOverrides == nil || opts.hasBlockGapOverride
	var rules []styleengine.CSSRule
	add := func(sel string, d *styleengine.Decls) {
		rules = append(rules, styleengine.CSSRule{Selector: sel, Decls: d})
	}
	gapRules := func() {
		g := gap
		if o := tj.AsObj(g); o != nil {
			g = o.Value("top")
		}
		if g != nil && !skipGap {
			g = presetSpacingVar(g)
			add(selector+" > *", decls("margin-block-start", "0", "margin-block-end", "0"))
			add(selector+" > * + *", decls("margin-block-start", g, "margin-block-end", "0"))
		}
	}

	switch layoutType {
	case "default":
		if hasGapSupport && outputGap {
			gapRules()
		}
	case "constrained":
		contentSize := strOr(forStyles.Value("contentSize"), "")
		wideSize := strOr(forStyles.Value("wideSize"), "")
		justify := strOr(forStyles.Value("justifyContent"), "center")
		hasJustifyOverride := hasOverride("justifyContent")
		hasContentOverride := hasOverride("contentSize")
		hasWideOverride := hasOverride("wideSize")
		outputSizes := opts.viewportOverrides == nil || hasContentOverride || hasWideOverride
		resetting := opts.viewportOverrides != nil && ((hasContentOverride && contentSize == "") || (hasWideOverride && wideSize == ""))
		allMax := contentSize
		if allMax == "" {
			if wideSize != "" && !hasContentOverride {
				allMax = wideSize
			} else {
				allMax = "var(--wp--style--global--content-size, none)"
			}
		}
		wideMax := wideSize
		if wideMax == "" {
			if contentSize != "" && !hasWideOverride {
				wideMax = contentSize
			} else {
				wideMax = "var(--wp--style--global--wide-size, none)"
			}
		}
		allMax = tj.SafecssFilterAttr(strings.Split(allMax, ";")[0])
		wideMax = tj.SafecssFilterAttr(strings.Split(wideMax, ";")[0])
		marginLeft, marginRight := "auto !important", "auto !important"
		if justify == "left" {
			marginLeft = "0 !important"
		}
		if justify == "right" {
			marginRight = "0 !important"
		}
		inner := selector + " > :where(:not(.alignleft):not(.alignright):not(.alignfull))"
		if outputSizes && (contentSize != "" || wideSize != "" || resetting) {
			d := decls("max-width", allMax)
			if opts.viewportOverrides == nil || hasJustifyOverride {
				d.Add("margin-left", marginLeft)
				d.Add("margin-right", marginRight)
			}
			add(inner, d)
			add(selector+" > .alignwide", decls("max-width", wideMax))
			add(selector+" .alignfull", decls("max-width", "none"))
		}
		if opts.viewportOverrides == nil && blockSpacing != nil {
			sp := styleengine.GetStyles(wrap("spacing", blockSpacing), "", nil)
			if v, ok := sp.Decls.Get("padding-right"); ok {
				if v == "0" {
					v = "0px"
				}
				add(selector+" > .alignfull", decls("margin-right", "calc("+v+" * -1)"))
			}
			if v, ok := sp.Decls.Get("padding-left"); ok {
				if v == "0" {
					v = "0px"
				}
				add(selector+" > .alignfull", decls("margin-left", "calc("+v+" * -1)"))
			}
		}
		if hasJustifyOverride && !outputSizes {
			add(inner, decls("margin-left", marginLeft, "margin-right", marginRight))
		} else if opts.viewportOverrides == nil {
			if justify == "left" {
				add(inner, decls("margin-left", "0 !important"))
			}
			if justify == "right" {
				add(inner, decls("margin-right", "0 !important"))
			}
		}
		if hasGapSupport && outputGap {
			gapRules()
		}
	case "flex":
		orientation := strOr(forStyles.Value("orientation"), "horizontal")
		justifyOptions := []kvs{{"left", "flex-start"}, {"right", "flex-end"}, {"center", "center"}}
		verticalOptions := []kvs{{"top", "flex-start"}, {"center", "center"}, {"bottom", "flex-end"}}
		if orientation == "horizontal" {
			justifyOptions = append(justifyOptions, kvs{"space-between", "space-between"})
			verticalOptions = append(verticalOptions, kvs{"stretch", "stretch"})
		} else {
			justifyOptions = append(justifyOptions, kvs{"stretch", "stretch"})
			verticalOptions = append(verticalOptions, kvs{"space-between", "space-between"})
		}
		outWrap := opts.viewportOverrides == nil || hasOverride("flexWrap")
		outOrientation := opts.viewportOverrides == nil || hasOverride("orientation")
		outJustify := opts.viewportOverrides == nil || hasOverride("justifyContent") || hasOverride("orientation")
		outAlign := opts.viewportOverrides == nil || hasOverride("verticalAlignment") || hasOverride("orientation")
		if outWrap && truthy(forStyles.Value("flexWrap")) && forStyles.Value("flexWrap") == "nowrap" {
			add(selector, decls("flex-wrap", "nowrap"))
		}
		if hasGapSupport && outputGap && gap != nil {
			if g, ok := combinedGap(gap, fallbackGap); ok && !skipGap {
				add(selector, decls("gap", g))
			}
		}
		jc, hasJC := lookup(justifyOptions, forStyles.Value("justifyContent"))
		va, hasVA := lookup(verticalOptions, forStyles.Value("verticalAlignment"))
		if orientation == "horizontal" {
			if outJustify && hasJC {
				add(selector, decls("justify-content", jc))
			}
			if outAlign && hasVA {
				add(selector, decls("align-items", va))
			}
		} else {
			if outOrientation {
				add(selector, decls("flex-direction", "column"))
			}
			if outJustify && hasJC {
				add(selector, decls("align-items", jc))
			} else if outJustify {
				add(selector, decls("align-items", "flex-start"))
			}
			if outAlign && hasVA {
				add(selector, decls("justify-content", va))
			}
		}
	case "grid":
		var responsiveGap any = fallbackGap
		if o := tj.AsObj(fallbackGap); o != nil {
			responsiveGap = o.Value("left")
			if responsiveGap == nil && o.Len() > 0 {
				responsiveGap = o.Value(o.Keys()[0])
			}
		}
		if hasGapSupport && gap != nil {
			if g, ok := combinedGap(gap, fallbackGap); ok {
				gap = g
				responsiveGap = g
			}
		}
		if s, ok := numberString(responsiveGap); ok && s == "0" {
			responsiveGap = "0px"
		}
		rg := tj.ToString(responsiveGap)
		outColumns := opts.viewportOverrides == nil || hasOverride("minimumColumnWidth") || hasOverride("columnCount") || hasOverride("autoFit")
		usesGap := truthy(forStyles.Value("columnCount")) && truthy(forStyles.Value("minimumColumnWidth"))
		if opts.hasBlockGapOverride && usesGap {
			outColumns = true
		}
		outRows := (opts.viewportOverrides == nil || hasOverride("rowCount")) && truthy(forStyles.Value("columnCount")) && truthy(forStyles.Value("rowCount"))
		gd := styleengine.NewDecls()
		placement := "auto-fill"
		if truthy(forStyles.Value("autoFit")) {
			placement = "auto-fit"
		}
		cc := tj.ToString(forStyles.Value("columnCount"))
		mcw := tj.ToString(forStyles.Value("minimumColumnWidth"))
		switch {
		case outColumns && truthy(forStyles.Value("columnCount")) && truthy(forStyles.Value("minimumColumnWidth")):
			maxV := "max(min(" + mcw + ", 100%), (100% - (" + rg + " * (" + cc + " - 1))) /" + cc + ")"
			gd.Add("grid-template-columns", "repeat("+placement+", minmax("+maxV+", 1fr))")
		case outColumns && truthy(forStyles.Value("columnCount")):
			gd.Add("grid-template-columns", "repeat("+cc+", minmax(0, 1fr))")
		case outColumns:
			m := "12rem"
			if truthy(forStyles.Value("minimumColumnWidth")) {
				m = mcw
			}
			gd.Add("grid-template-columns", "repeat("+placement+", minmax(min("+m+", 100%), 1fr))")
		}
		if gd.Len() > 0 {
			baseHasContainer := !truthy(base.Value("columnCount")) || truthy(base.Value("minimumColumnWidth"))
			if !truthy(forStyles.Value("columnCount")) || truthy(forStyles.Value("minimumColumnWidth")) {
				if opts.viewportOverrides == nil || !baseHasContainer {
					gd.Add("container-type", "inline-size")
				}
			}
			add(selector, gd)
		}
		if outRows {
			add(selector, decls("grid-template-rows", "repeat("+tj.ToString(forStyles.Value("rowCount"))+", minmax(1rem, auto))"))
		}
		if hasGapSupport && outputGap && gap != nil && !skipGap {
			add(selector, decls("gap", gap))
		}
	}
	if len(rules) == 0 {
		return ""
	}
	if opts.rulesGroup != "" {
		for i := range rules {
			rules[i].RulesGroup = opts.rulesGroup
		}
	}
	return styleengine.StylesheetFromCSSRules(rules, c.Store)
}

type kvs struct{ k, v string }

func lookup(list []kvs, key any) (string, bool) {
	s, ok := key.(string)
	if !ok || s == "" {
		return "", false
	}
	for _, e := range list {
		if e.k == s {
			return e.v, true
		}
	}
	return "", false
}

func strOr(v any, def string) string {
	if v == nil {
		return def
	}
	if s, ok := v.(string); ok {
		return s
	}
	return tj.ToString(v)
}

func wrap(key string, v any) *tj.Obj {
	o := tj.NewObj()
	o.Set(key, v)
	return o
}

// combinedGap builds the flex/grid gap shorthand ("row column") from a block gap value.
func combinedGap(gap, fallback any) (string, bool) {
	sides := []string{"top"}
	gapObj := tj.AsObj(gap)
	if gapObj != nil {
		sides = []string{"top", "left"}
	}
	var parts []string
	for _, side := range sides {
		v := gap
		if gapObj != nil {
			var fb any = fallback
			if fo := tj.AsObj(fallback); fo != nil {
				fb = fo.Value(side)
				if fb == nil && fo.Len() > 0 {
					fb = fo.Value(fo.Keys()[0])
				}
			}
			v = gapObj.Value(side)
			if v == nil {
				v = fb
			}
		}
		v = presetSpacingVar(v)
		parts = append(parts, tj.ToString(v)+" ")
	}
	return strings.TrimSpace(strings.Join(parts, "")), true
}

// childLayoutStyleRules is wp_get_child_layout_style_rules.
func childLayoutStyleRules(selector string, childLayout, parentLayout, overrides *tj.Obj) []styleengine.CSSRule {
	base := childLayout
	if base == nil {
		base = tj.NewObj()
	}
	cl := base
	if overrides != nil {
		cl = base.Clone()
		for _, k := range overrides.Keys() {
			cl.Set(k, overrides.Value(k))
		}
	}
	hasOverride := func(p string) bool { return overrides != nil && overrides.Has(p) }
	d := styleengine.NewDecls()
	self := cl.Value("selfStretch")
	baseSelf := base.Value("selfStretch")
	flexSizeValues := []string{"fixed", "fixedNoShrink"}
	in := func(v any, list []string) bool { s, ok := v.(string); return ok && slices.Contains(list, s) }
	if overrides == nil || hasOverride("selfStretch") || hasOverride("flexSize") {
		if overrides != nil && (self == "fit" || self == "fill") && in(baseSelf, flexSizeValues) && base.Value("flexSize") != nil {
			d.Add("flex-basis", "unset")
			if baseSelf == "fixedNoShrink" {
				d.Add("flex-shrink", "unset")
			}
		}
		if in(self, flexSizeValues) && cl.Value("flexSize") != nil {
			if s, ok := cl.Value("flexSize").(string); ok {
				d.Add("flex-basis", s)
			}
			if self == "fixedNoShrink" {
				d.Add("flex-shrink", "0")
			} else if overrides != nil && baseSelf == "fixedNoShrink" {
				d.Add("flex-shrink", "unset")
			}
			d.Add("box-sizing", "border-box")
		} else if self == "fill" {
			d.Add("flex-grow", "1")
		}
	}
	cs, csp := cl.Value("columnStart"), cl.Value("columnSpan")
	if overrides == nil || hasOverride("columnStart") || hasOverride("columnSpan") {
		switch {
		case truthy(cs) && truthy(csp):
			d.Add("grid-column", tj.ToString(cs)+" / span "+tj.ToString(csp))
		case truthy(cs):
			d.Add("grid-column", tj.ToString(cs))
		case truthy(csp):
			d.Add("grid-column", "span "+tj.ToString(csp))
		}
	}
	rs, rsp := cl.Value("rowStart"), cl.Value("rowSpan")
	if overrides == nil || hasOverride("rowStart") || hasOverride("rowSpan") {
		switch {
		case truthy(rs) && truthy(rsp):
			d.Add("grid-row", tj.ToString(rs)+" / span "+tj.ToString(rsp))
		case truthy(rs):
			d.Add("grid-row", tj.ToString(rs))
		case truthy(rsp):
			d.Add("grid-row", "span "+tj.ToString(rsp))
		}
	}
	var out []styleengine.CSSRule
	if d.Len() > 0 {
		out = append(out, styleengine.CSSRule{Selector: selector, Decls: d})
	}
	mcw := parentLayout.Value("minimumColumnWidth")
	colCount := parentLayout.Value("columnCount")
	if overrides == nil && (truthy(csp) || truthy(cs)) && (truthy(mcw) || !truthy(colCount)) {
		spanN := floatval(csp)
		startN := floatval(cs)
		width := "12rem"
		if truthy(mcw) {
			width = tj.ToString(mcw)
		}
		val := floatval(width)
		numStr := strconv.FormatFloat(val, 'f', -1, 64)
		unitParts := strings.SplitN(width, numStr, 2)
		var breakAt float64
		switch {
		case spanN != 0 && startN != 0:
			breakAt = startN + spanN - 1
		case spanN != 0:
			breakAt = spanN
		default:
			breakAt = startN
		}
		var unit string
		if len(unitParts) <= 1 {
			unit, val = "rem", 12
		} else {
			unit = unitParts[1]
			if !slices.Contains([]string{"px", "rem", "em"}, unit) {
				unit = "rem"
			}
		}
		gapDefault := 1.5
		if unit == "px" {
			gapDefault = 24
		}
		q := breakAt*val + (breakAt-1)*gapDefault
		minQ := val*2 + gapDefault - 1
		qs := strconv.FormatFloat(maxf(q, minQ), 'f', -1, 64) + unit
		gridColumn := "auto"
		if truthy(csp) && floatval(csp) > 1 {
			gridColumn = "1/-1"
		}
		out = append(out, styleengine.CSSRule{RulesGroup: "@container (max-width: " + qs + " )", Selector: selector,
			Decls: decls("grid-column", gridColumn, "grid-row", "auto")})
	}
	return out
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// floatval is PHP's floatval.
func floatval(v any) float64 {
	s := tj.ToString(v)
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || s[end] == '.' || (end == 0 && (s[end] == '-' || s[end] == '+'))) {
		end++
	}
	f, _ := strconv.ParseFloat(s[:end], 64)
	return f
}

// variationNameFromRegisteredStyle is wp_get_block_style_variation_name_from_registered_style.
func variationNameFromRegisteredStyle(className string, registered *tj.Obj) string {
	if className == "" {
		return ""
	}
	for _, cl := range strings.Split(className, " ") {
		if strings.HasPrefix(cl, "is-style-") {
			v := cl[len("is-style-"):]
			if v != "default" && registered.Has(v) {
				return v
			}
		}
	}
	return ""
}

// layoutSupport is wp_render_layout_support_flag.
func (c *Context) layoutSupport(b *Block, content string) string {
	m := c.meta(b.Name)
	supportsLayout := m != nil && (hasSupport(m, "layout") || hasSupport(m, "__experimentalLayout"))
	style := tj.AsObj(b.Attrs.Value("style"))
	if !supportsLayout && tj.IsEmpty(style) {
		return content
	}
	settings := c.settings()
	mq := tj.ViewportMediaQueries(settings.Value("viewport"))
	childLayout := style.Value("layout")

	type viewportChild struct {
		state, query string
		child        *tj.Obj
	}
	var viewportChildren []viewportChild
	for _, q := range mq {
		vc := layoutChildValues(tj.GetPath(style, []string{q.State, "layout"}, nil))
		if vc.Len() > 0 {
			viewportChildren = append(viewportChildren, viewportChild{q.State, q.Query, vc})
		}
	}
	if !supportsLayout && tj.IsEmpty(childLayout) && len(viewportChildren) == 0 {
		return content
	}
	var outerClasses []string
	if !tj.IsEmpty(childLayout) || len(viewportChildren) > 0 {
		baseChild := layoutChildValues(childLayout)
		parent := b.ParentLayout
		if parent == nil {
			parent = tj.NewObj()
		}
		hashIn := tj.NewObj()
		hashIn.Set("layout", baseChild)
		pl := tj.NewObj()
		for _, k := range parent.Keys() {
			if k == "minimumColumnWidth" || k == "columnCount" {
				pl.Set(k, parent.Value(k))
			}
		}
		hashIn.Set("parentLayout", pl)
		for _, vc := range viewportChildren {
			hashIn.Set(vc.state, vc.child)
		}
		contentClass := uniqueIDFromValues(hashIn, "wp-container-content-")
		rules := childLayoutStyleRules("."+contentClass, baseChild, parent, nil)
		for _, vc := range viewportChildren {
			vr := childLayoutStyleRules("."+contentClass, baseChild, parent, vc.child)
			for i := range vr {
				vr[i].RulesGroup = vc.query
			}
			rules = append(rules, vr...)
		}
		if css := styleengine.StylesheetFromCSSRules(rules, c.Store); css != "" {
			outerClasses = append(outerClasses, contentClass)
		}
	}

	p := newTagProcessor(content)
	if !p.nextTag(false) {
		return content
	}
	if !supportsLayout && len(outerClasses) > 0 {
		p.addClass(outerClasses...)
		return p.String()
	} else if !supportsLayout {
		return content
	}

	fallbackLayout := tj.AsObj(tj.GetPath(m.Supports, []string{"layout", "default"}, nil))
	if tj.IsEmpty(fallbackLayout) {
		fallbackLayout = tj.AsObj(tj.GetPath(m.Supports, []string{"__experimentalLayout", "default"}, nil))
	}
	var usedLayout *tj.Obj
	if b.Attrs.Has("layout") && b.Attrs.Value("layout") != nil {
		usedLayout = tj.AsObj(tj.CloneValue(b.Attrs.Value("layout")))
		if usedLayout == nil {
			usedLayout = tj.NewObj()
		}
	} else if fallbackLayout != nil {
		usedLayout = fallbackLayout.Clone()
	} else {
		usedLayout = tj.NewObj()
	}
	if truthy(usedLayout.Value("inherit")) || truthy(usedLayout.Value("contentSize")) {
		usedLayout.Set("type", "constrained")
	}
	var classNames []string
	if truthy(settings.Value("useRootPaddingAwareAlignments")) && usedLayout.Value("type") == "constrained" {
		classNames = append(classNames, "has-global-padding")
	}
	attrLayout := tj.AsObj(b.Attrs.Value("layout"))
	if v := attrLayout.Value("orientation"); truthy(v) {
		classNames = append(classNames, "is-"+sanitizeTitle(tj.ToString(v)))
	}
	if v := attrLayout.Value("justifyContent"); truthy(v) {
		classNames = append(classNames, "is-content-justification-"+sanitizeTitle(tj.ToString(v)))
	}
	if v := attrLayout.Value("flexWrap"); truthy(v) && v == "nowrap" {
		classNames = append(classNames, "is-nowrap")
	}
	layoutClass := ""
	if t := usedLayout.Value("type"); t != nil {
		layoutClass = layoutClassName(tj.ToString(t))
	} else {
		layoutClass = layoutClassName("default")
	}
	if layoutClass != "" {
		classNames = append(classNames, sanitizeTitle(layoutClass))
	}

	gapValue := sanitizeBlockGap(tj.GetPath(style, []string{"spacing", "blockGap"}, nil))
	var fallbackGap any = tj.GetPath(m.Supports, []string{"spacing", "blockGap", "__experimentalDefault"}, nil)
	if fallbackGap == nil {
		fallbackGap = "0.5em"
	}
	blockSpacing := style.Value("spacing")
	skipGap := skipSerialization(m, "spacing", "blockGap")
	hasGapSupport := tj.GetPath(settings, []string{"spacing", "blockGap"}, nil) != nil
	globalStyles := c.styles()
	var variationGap any
	if cn := className(b); cn != "" && strings.Contains(cn, "is-style-") {
		if v := variationNameFromRegisteredStyle(cn, m.StyleVariations); v != "" {
			variationGap = tj.GetPath(globalStyles, []string{"blocks", b.Name, "variations", v, "spacing", "blockGap"}, nil)
		}
	}
	globalGap := variationGap
	if globalGap == nil {
		globalGap = tj.GetPath(globalStyles, []string{"blocks", b.Name, "spacing", "blockGap"}, nil)
	}
	if globalGap == nil {
		globalGap = tj.GetPath(globalStyles, []string{"spacing", "blockGap"}, nil)
	}
	if globalGap != nil {
		fallbackGap = globalGap
	}
	hashIn := []any{usedLayout, hasGapSupport, gapValue, skipGap, fallbackGap, blockSpacing}
	for _, q := range mq {
		vs := tj.AsObj(style.Value(q.State))
		if vs == nil {
			continue
		}
		if vl := layoutContainerValues(vs.Value("layout")); vl.Len() > 0 {
			e := tj.NewObj()
			e.Set("breakpoint", q.State)
			e.Set("layout", vl)
			hashIn = append(hashIn, e)
		}
		if g := tj.GetPath(vs, []string{"spacing", "blockGap"}, nil); g != nil {
			e := tj.NewObj()
			e.Set("breakpoint", q.State)
			e.Set("blockGap", sanitizeBlockGap(g))
			hashIn = append(hashIn, e)
		}
	}
	containerClass := uniqueIDFromValues(hashIn, "wp-container-"+sanitizeTitle(b.Name)+"-is-layout-")
	css := c.layoutStyle("."+containerClass, usedLayout, hasGapSupport, gapValue, skipGap, fallbackGap, blockSpacing, layoutStyleOptions{})
	for _, q := range mq {
		vs := tj.AsObj(style.Value(q.State))
		if vs == nil {
			continue
		}
		vl := layoutContainerValues(vs.Value("layout"))
		hasVL := vl.Len() > 0
		vg := tj.GetPath(vs, []string{"spacing", "blockGap"}, nil)
		hasVG := vg != nil
		if !hasVL && !hasVG {
			continue
		}
		viewportGap := gapValue
		if hasVG {
			viewportGap = sanitizeBlockGap(vg)
		}
		viewportSpacing := blockSpacing
		if vsp := tj.AsObj(vs.Value("spacing")); vsp != nil {
			merged := tj.NewObj()
			if bs := tj.AsObj(blockSpacing); bs != nil {
				merged = bs.Clone()
			}
			for _, k := range vsp.Keys() {
				merged.Set(k, vsp.Value(k))
			}
			viewportSpacing = merged
		}
		var overrides *tj.Obj
		if hasVL {
			overrides = vl
		} else {
			overrides = tj.NewObj()
		}
		vcss := c.layoutStyle("."+containerClass, usedLayout, hasGapSupport, viewportGap, skipGap, fallbackGap, viewportSpacing,
			layoutStyleOptions{rulesGroup: q.Query, viewportOverrides: overrides, hasBlockGapOverride: hasVG})
		if vcss != "" && !slices.Contains(classNames, containerClass) {
			classNames = append(classNames, containerClass)
		}
	}
	if css != "" {
		classNames = append(classNames, containerClass)
	}
	parts := strings.Split(b.Name, "/")
	full := strings.Join(parts, "-")
	if parts[0] == "core" {
		full = parts[len(parts)-1]
	}
	classNames = append(classNames, "wp-block-"+full+"-"+layoutClass)
	if len(outerClasses) > 0 {
		p.addClass(outerClasses...)
	}

	// The inner block wrapper: the innermost open tag of the first HTML chunk with a class attribute.
	innerClasses := ""
	if len(b.InnerContent) > 1 && b.InnerContent[0] != nil {
		fp := newTagProcessor(*b.InnerContent[0])
		var stack []*string
		for fp.nextTag(true) {
			if fp.closer {
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			} else if !voidTags[fp.name] {
				if v, ok := fp.getClass(); ok {
					vv := v
					stack = append(stack, &vv)
				} else {
					stack = append(stack, nil)
				}
			}
		}
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i] != nil && *stack[i] != "" {
				innerClasses = *stack[i]
				break
			}
		}
	}
	found := true
	for innerClasses != "" {
		if v, ok := p.getClass(); ok && strings.Contains(v, innerClasses) {
			break
		}
		if !p.nextTag(false) {
			found = false // WP_HTML_Tag_Processor has no current tag: add_class does nothing
			break
		}
	}
	if found {
		p.addClass(classNames...)
	}
	return p.String()
}

func layoutClassName(t string) string {
	switch t {
	case "default":
		return "is-layout-flow"
	case "constrained":
		return "is-layout-constrained"
	case "flex":
		return "is-layout-flex"
	case "grid":
		return "is-layout-grid"
	}
	return ""
}

// hasSupport is block_has_support( $block_type, $feature, false ).
func hasSupport(m *tj.BlockMeta, feature string) bool {
	v := tj.GetPath(m.Supports, strings.Split(feature, "."), false)
	_, isObj := v.(*tj.Obj)
	_, isList := v.([]any)
	return v == true || isObj || isList
}
