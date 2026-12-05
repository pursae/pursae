package themejson

import (
	"math"
	"regexp"
	"slices"
	"strconv"
)

// Fluid typography (wp-includes/block-supports/typography.php).

type sizeUnit struct {
	value float64
	unit  string
}

func (s sizeUnit) String() string { return phpFloat(s.value) + s.unit }

var sizeRe = regexp.MustCompile(`^(\d*\.?\d+)([a-zA-Z]+|%)$`)

// typographyValueAndUnit is wp_get_typography_value_and_unit (acceptable units rem, px, em; root 16).
func typographyValueAndUnit(raw any, coerceTo string) (sizeUnit, bool) {
	var s string
	switch t := raw.(type) {
	case string:
		s = t
	default:
		if !isNumber(t) {
			return sizeUnit{}, false
		}
		s = toString(t)
	}
	if isEmpty(raw) {
		return sizeUnit{}, false
	}
	if isNumeric(s) {
		s += "px"
	}
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return sizeUnit{}, false
	}
	value, _ := strconv.ParseFloat(m[1], 64)
	unit := m[2]
	if !slices.Contains([]string{"rem", "px", "em"}, unit) {
		return sizeUnit{}, false
	}
	const root = 16.0
	if coerceTo == "px" && (unit == "em" || unit == "rem") {
		value *= root
		unit = coerceTo
	}
	if unit == "px" && (coerceTo == "em" || coerceTo == "rem") {
		value /= root
		unit = coerceTo
	}
	if (coerceTo == "em" || coerceTo == "rem") && (unit == "em" || unit == "rem") {
		unit = coerceTo
	}
	return sizeUnit{phpRound(value, 3), unit}, true
}

// phpRound is PHP's round() (half away from zero, with PHP's pre-rounding of the value).
func phpRound(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	x := v * p
	// PHP pre-rounds to 15 significant digits to undo representation error (round(1.955, 2) = 1.96).
	if pre, err := strconv.ParseFloat(strconv.FormatFloat(x, 'g', 15, 64), 64); err == nil {
		x = pre
	}
	r := math.Round(x)
	return r / p
}

// computedFluidTypographyValue is wp_get_computed_fluid_typography_value.
func computedFluidTypographyValue(minViewport, maxViewport, minFont, maxFont string, scale float64) (string, bool) {
	minSize, okMin := typographyValueAndUnit(minFont, "")
	unit := "rem"
	if okMin {
		unit = minSize.unit
	}
	maxSize, okMax := typographyValueAndUnit(maxFont, unit)
	if !okMax || !okMin {
		return "", false
	}
	minRem, _ := typographyValueAndUnit(minFont, "rem")
	maxVW, ok1 := typographyValueAndUnit(maxViewport, unit)
	minVW, ok2 := typographyValueAndUnit(minViewport, unit)
	if !ok1 || !ok2 {
		return "", false
	}
	den := maxVW.value - minVW.value
	if den == 0 {
		return "", false
	}
	offset := phpFloat(phpRound(minVW.value/100, 3)) + unit
	linear := 100 * ((maxSize.value - minSize.value) / den)
	scaled := phpRound(linear*scale, 3)
	if scaled == 0 {
		scaled = 1
	}
	target := minRem.String() + " + ((1vw - " + offset + ") * " + phpFloat(scaled) + ")"
	return "clamp(" + minFont + ", " + target + ", " + maxFont + ")", true
}

// fontSizePresetValue is the value_func of the font size presets: wp_get_typography_font_size_value
// ( $preset, $settings ).
func fontSizePresetValue(preset, settings, global *Obj) (any, bool) {
	if !preset.Has("size") || preset.Value("size") == nil {
		return nil, false
	}
	return fontSizeValue(preset.Value("size"), preset.Value("fluid"), preset.Has("fluid"), settings, global), true
}

// typographyFontSizeValue is wp_get_typography_font_size_value( array( 'size' => $value ), $settings ).
func typographyFontSizeValue(size any, settings, global *Obj) any {
	return fontSizeValue(size, nil, false, settings, global)
}

func fontSizeValue(size, fluidPreset any, hasFluid bool, settings, global *Obj) any {
	if hasFluid && fluidPreset == false || isEmpty(size) {
		return size
	}
	// wp_parse_args( $settings, $global_settings ): the node's top-level keys win.
	typography := settings.Obj("typography")
	if !settings.Has("typography") {
		typography = global.Obj("typography")
	}
	layout := settings.Obj("layout")
	if !settings.Has("layout") {
		layout = global.Obj("layout")
	}
	fluidSetting := typography.Value("fluid")
	if isEmpty(fluidSetting) && isEmpty(fluidPreset) {
		return size
	}
	fluid, _ := fluidSetting.(*Obj)

	minViewport := "320px"
	if v := fluid.Value("minViewportWidth"); v != nil {
		minViewport = toString(v)
	}
	maxViewport := "1600px"
	if w := layout.Value("wideSize"); w != nil {
		if _, ok := typographyValueAndUnit(w, ""); ok {
			maxViewport = toString(w)
		}
	}
	if v := fluid.Value("maxViewportWidth"); v != nil {
		maxViewport = toString(v)
	}
	minLimit := "14px"
	if v := fluid.Value("minFontSize"); v != nil {
		if _, ok := typographyValueAndUnit(v, ""); ok {
			minLimit = toString(v)
		}
	}
	var minRaw, maxRaw string
	if fp, ok := fluidPreset.(*Obj); ok {
		if v := fp.Value("min"); v != nil {
			minRaw = toString(v)
		}
		if v := fp.Value("max"); v != nil {
			maxRaw = toString(v)
		}
	}
	preferred, ok := typographyValueAndUnit(size, "")
	if !ok || preferred.unit == "" {
		return size
	}
	limit, hasLimit := typographyValueAndUnit(minLimit, preferred.unit)
	if hasLimit && minRaw == "" && maxRaw == "" {
		if preferred.value <= limit.value {
			return size
		}
	}
	if maxRaw == "" {
		maxRaw = preferred.String()
	}
	if minRaw == "" {
		px := preferred.value
		if preferred.unit != "px" {
			px = preferred.value * 16
		}
		factor := math.Min(math.Max(1-0.075*math.Log2(px), 0.25), 0.75)
		calculated := phpRound(preferred.value*factor, 3)
		if hasLimit && calculated <= limit.value {
			minRaw = limit.String()
		} else {
			minRaw = phpFloat(calculated) + preferred.unit
		}
	}
	if v, ok := computedFluidTypographyValue(minViewport, maxViewport, minRaw, maxRaw, 1); ok && v != "" {
		return v
	}
	return size
}

// TypographyFontSizeValue is wp_get_typography_font_size_value( array( 'size' => $size ) ) with the
// merged global settings: a fluid clamp() when fluid typography applies, else the size.
func TypographyFontSizeValue(size any, global *Obj) any {
	return fontSizeValue(size, nil, false, NewObj(), global)
}
