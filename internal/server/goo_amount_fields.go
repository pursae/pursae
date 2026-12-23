package server

import (
	"html"
	"maps"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/i18n"
)

// The amounts of admin forms. Every money and number field of the store and its modules is read with
// gooParseAmount (goo_money.go), so 1.250,50 means the same in a coupon, a shipping cost and a gift
// card, and is written back in the same format (gooAmountInput). A value that cannot be read is
// refused with a message naming the field: it is never stored as 0.

// gooAmountForm reads the amounts of one posted form and keeps the message of the first field it
// could not read (msg; refused adds that the form was not saved).
type gooAmountForm struct {
	s   *Server
	c   *gin.Context
	msg string
}

func (s *Server) gooAmounts(c *gin.Context) *gooAmountForm { return &gooAmountForm{s: s, c: c} }

// ptr is an amount as typed, nil for an empty field; label is the field's name in the message.
func (f *gooAmountForm) ptr(label, raw string) *float64 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	v := f.s.gooParseAmount(raw)
	if v == nil {
		f.bad(label, raw)
	}
	return v
}

// num is ptr with 0 for an empty field.
func (f *gooAmountForm) num(label, raw string) float64 {
	if v := f.ptr(label, raw); v != nil {
		return *v
	}
	return 0
}

// bad records a value that is not a number.
func (f *gooAmountForm) bad(label, raw string) {
	if f.msg == "" && f.c != nil {
		f.msg = f.s.gooAmountMsg(f.c, label, raw)
	}
}

// refused is the message of a form that is not saved because of an unreadable amount, "" when every
// field was read.
func (f *gooAmountForm) refused() string {
	if f.msg == "" {
		return ""
	}
	return f.msg + " " + f.s.__(f.c, "Nothing was saved.")
}

// gooAmountMsg is the message for a value that is not a number, in the user's language.
func (s *Server) gooAmountMsg(c *gin.Context, label, raw string) string {
	return i18n.Sprintf(s.__(c, "%1$s: \"%2$s\" is not a number this store can read. Write it like %3$s."),
		s.catalog(c).Text(gooPlainMsg(label)), strings.TrimSpace(raw), html.UnescapeString(s.gooNumberFormat(1250.5, 2)))
}

// Product editor -------------------------------------------------------------------------------------------

// gooPanelAmountsKey holds the gooAmountForm of the product tab being saved.
const gooPanelAmountsKey = "goo.panelAmounts"

// gooPanelAmounts reads the amounts of a product tab (gooProductPanel.Save). The product itself is saved
// even if one of them is not a number, so gooSavePanel puts the whole tab back in that case.
func (s *Server) gooPanelAmounts(c *gin.Context) *gooAmountForm {
	if f, ok := c.Value(gooPanelAmountsKey).(*gooAmountForm); ok {
		return f
	}
	f := s.gooAmounts(c)
	c.Set(gooPanelAmountsKey, f)
	return f
}

// gooSavePanel runs a tab's Save. A tab with an amount that is not a number keeps what the product had,
// and the message says so ("" when the tab was saved).
func (s *Server) gooSavePanel(c *gin.Context, pn *gooProductPanel, p *gooProduct) string {
	c.Set(gooPanelAmountsKey, s.gooAmounts(c))
	before := *p
	before.Meta = maps.Clone(p.Meta)
	pn.Save(s, c, p)
	f := s.gooPanelAmounts(c)
	if f.msg == "" {
		return ""
	}
	*p = before
	return f.msg + " " + i18n.Sprintf(s.__(c, "The \"%s\" tab was not saved."), s.catalog(c).Text(gooPlainMsg(pn.Label)))
}

// gooVariationAmountKey carries the message of a variation amount that could not be read.
const gooVariationAmountKey = "goo.variationAmount"

// gooTypedPlain is a typed weight or dimension as the plain decimal that is stored; "" clears it and text
// that is not a number keeps old.
func (s *Server) gooTypedPlain(raw, old string) string {
	return s.gooAmounts(nil).keepPlain("", raw, old)
}

// keep is an amount of the product form: empty clears it, text that is not a number keeps the
// stored amount and records the message.
func (f *gooAmountForm) keep(label, raw string, old *float64) *float64 {
	v := f.ptr(label, raw)
	if v == nil && strings.TrimSpace(raw) != "" {
		return old
	}
	return v
}

// keepPlain is keep for a number kept as text (weight and dimensions): "7,5" is stored as "7.5".
func (f *gooAmountForm) keepPlain(label, raw, old string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	v, ok := f.s.gooPlainAmount(raw)
	if !ok {
		f.bad(label, raw)
		return old
	}
	return v
}

// gooSplitPercent takes the percent sign off "10%", "%10" or "% 10" (the Turkish way to write it).
func gooSplitPercent(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if t, ok := strings.CutSuffix(v, "%"); ok {
		return strings.TrimSpace(t), true
	}
	if t, ok := strings.CutPrefix(v, "%"); ok {
		return strings.TrimSpace(t), true
	}
	return v, false
}

// Settings that hold numbers as text -------------------------------------------------------------------

// The number formats of a gooField (its Num): what a text setting that a calculation reads consists of.
const (
	gooNumAmount  = "amount"  // one number (fields of the type "price" are amounts too)
	gooNumPercent = "percent" // a number or a percentage: "2.5", "10%"
	gooNumCost    = "cost"    // a flat rate cost: "10 * [qty] + [fee percent="10"]"
	gooNumRates   = "rates"   // table rate rows
)

func (f gooField) num() string {
	if f.Num == "" && f.Type == "price" {
		return gooNumAmount
	}
	return f.Num
}

// gooFieldNumbers rewrites the numbers of a setting's text with read (typed text to the plain decimals
// that are stored, or stored text to what the form shows). bad is the first part that is not a number.
func gooFieldNumbers(kind, v string, read func(string) (string, bool)) (out, bad string) {
	if strings.TrimSpace(v) == "" {
		return v, ""
	}
	switch kind {
	case gooNumAmount:
		if n, ok := read(v); ok {
			return n, ""
		}
		return v, strings.TrimSpace(v)
	case gooNumPercent:
		raw, pct := gooSplitPercent(v)
		n, ok := read(raw)
		if !ok {
			return v, strings.TrimSpace(v)
		}
		if pct {
			n += "%"
		}
		return n, ""
	case gooNumCost:
		return gooCostNumbers(v, read)
	case gooNumRates:
		return gooTRNumbers(v, read)
	}
	return v, ""
}

// gooFieldTyped is a posted setting as it is stored; bad is what could not be read as a number.
func (s *Server) gooFieldTyped(f gooField, v string) (out, bad string) {
	return gooFieldNumbers(f.num(), v, s.gooPlainAmount)
}

// gooFieldStored is a setting's stored text with plain decimals, whatever older version or REST client
// wrote it; parts that are not numbers stay and are returned as bad.
func (s *Server) gooFieldStored(f gooField, v string) (out, bad string) {
	return gooFieldNumbers(f.num(), v, s.gooStoredPlain)
}

// gooNumValue is valueOf of a settings form with the numbers as the form shows them.
func (s *Server) gooNumValue(valueOf func(gooField) any) func(gooField) any {
	return func(f gooField) any {
		if v, ok := valueOf(f).(string); ok {
			return s.gooFieldInput(f, v)
		}
		return valueOf(f)
	}
}

// gooFieldInput is a setting's stored text as the form shows it.
func (s *Server) gooFieldInput(f gooField, v string) string {
	out, _ := gooFieldNumbers(f.num(), v, func(n string) (string, bool) {
		_, ok := s.gooStoredPlain(n)
		return s.gooLocalAmount(n), ok
	})
	return out
}

// gooFieldsStored makes the numbers of posted settings plain decimals in place. A value that is not a
// number is put back to what old has, and the message of the first one is returned.
func (s *Server) gooFieldsStored(c *gin.Context, fields []gooField, vals, old map[string]any) string {
	msg := ""
	for _, f := range fields {
		v, ok := vals[f.ID].(string)
		if !ok || f.num() == "" {
			continue
		}
		out, bad := s.gooFieldTyped(f, v)
		if bad == "" {
			vals[f.ID] = out
			continue
		}
		if msg == "" {
			msg = s.gooAmountMsg(c, gooPlainMsg(f.Title), bad)
		}
		if prev, ok := old[f.ID]; ok {
			vals[f.ID] = prev
		} else {
			delete(vals, f.ID)
		}
	}
	return msg
}

// gooCostNumberRe finds the numbers of a cost expression, with their grouping ("1.250,50", "1 250").
var gooCostNumberRe = regexp.MustCompile(`(?:\d[\d.,]*|[.,]\d[\d.,]*)(?:[ '\x{00a0}\x{202f}\x{2009}]\d{3}\b[\d.,]*)*`)

// gooCostNumbers rewrites the numbers of a flat rate cost; the whole cost is bad when it cannot be
// calculated (WC_Shipping_Flat_Rate::sanitize_cost()).
func gooCostNumbers(v string, read func(string) (string, bool)) (out, bad string) {
	out = gooCostNumberRe.ReplaceAllStringFunc(v, func(n string) string {
		p, ok := read(n)
		if !ok {
			if bad == "" {
				bad = n
			}
			return n
		}
		return p
	})
	if bad == "" && !gooCostValid(out) {
		bad = strings.TrimSpace(v)
	}
	return out, bad
}

// gooCostValid reports whether a stored cost can be calculated, its fee attributes included.
func gooCostValid(expr string) bool {
	for _, fee := range gooFeeRe.FindAllString(expr, -1) {
		for _, a := range gooFeeAttrRe.FindAllStringSubmatch(fee, -1) {
			if a[2] != "" && !gooIsPlainAmount(a[2]) {
				return false
			}
		}
	}
	_, ok := gooEvalCost(expr, 1, 1)
	return ok
}
