package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

// Billing fields besides WooCommerce's: what a Turkish invoice needs (individual or company, identity
// number, tax number, tax office), and the fields a plugin adds with the woocommerce_billing_fields
// filter. They are billing fields for the customer (checkout, My account › Addresses, the Store API's
// billing_address) and order meta for the shop: _billing_invoice_type, _billing_identity_number,
// _billing_tax_number, _billing_tax_office, and _extra_billing_fields for the plugins' ones. All of them
// are personal data: the privacy export has them, and every erasure of an order drops them
// (gooOrderPersonalMetaDrop).

const (
	gooInvoiceFieldsOption = "tr_invoice_fields" // no, optional, required
	gooExtraBillingMeta    = "_extra_billing_fields"
	gooInvoiceCountry      = "TR"
	gooInvoicePerson       = "individual"
	gooInvoiceCompany      = "company"
	gooExtraBillingMax     = 10
)

// gooInvoiceKeys are the built-in keys (after billing_), with their labels.
var gooInvoiceKeys = [][2]string{{"invoice_type", "Invoice type"}, {"identity_number", "Turkish identity number"}, {"tax_office", "Tax office"}, {"tax_number", "Tax number"}}

func (s *Server) gooInvoiceFieldsMode() string {
	switch v := s.gooOptString(gooInvoiceFieldsOption); v {
	case "optional", "required":
		return v
	}
	return "no"
}

// gooExtraBillingFields are the billing fields besides the address, with full keys (billing_…).
func (s *Server) gooExtraBillingFields(ctx context.Context) []gooCheckoutField {
	var out []gooCheckoutField
	if mode := s.gooInvoiceFieldsMode(); mode != "no" {
		wide := []string{"form-row-wide", "goo-invoice-field"}
		out = append(out,
			gooCheckoutField{Key: "billing_invoice_type", Label: "Invoice type", Type: "select", Required: true, Class: wide, Priority: 41, Country: gooInvoiceCountry,
				Options: []gooOpt{{gooInvoicePerson, "Individual"}, {gooInvoiceCompany, "Corporate"}}},
			gooCheckoutField{Key: "billing_identity_number", Label: "Turkish identity number", Type: "text", Required: mode == "required", Class: wide, Priority: 42,
				Country: gooInvoiceCountry, When: gooInvoicePerson, Placeholder: "11 digits"},
			gooCheckoutField{Key: "billing_tax_office", Label: "Tax office", Type: "text", Required: true, Class: wide, Priority: 43, Country: gooInvoiceCountry, When: gooInvoiceCompany},
			gooCheckoutField{Key: "billing_tax_number", Label: "Tax number", Type: "text", Required: true, Class: wide, Priority: 44, Country: gooInvoiceCountry, When: gooInvoiceCompany,
				Placeholder: "10 digits, 11 for a sole trader"})
	}
	return append(out, s.gooPluginBillingFields(ctx)...)
}

// gooPluginBillingFields asks the plugins for billing fields: the filter's value is a list of
// {key, label, type, required, placeholder, options: [{value, label}], country}. Only new keys that start
// with billing_ are taken.
func (s *Server) gooPluginBillingFields(ctx context.Context) []gooCheckoutField {
	if s.plugins == nil || !s.plugins.hooks.HasFilter("woocommerce_billing_fields") {
		return nil
	}
	list, _ := s.applyFilters(ctx, "woocommerce_billing_fields", []any{}).([]any)
	var out []gooCheckoutField
	seen := map[string]bool{}
	for _, x := range list {
		m := gooObj(x)
		key := gooSanitizeKey(gooStr(m["key"]))
		short, ok := strings.CutPrefix(key, "billing_")
		if !ok || short == "" || len(key) > 60 || seen[key] || slices.Contains(gooAddressKeys, short) || gooIsInvoiceKey(short) || len(out) == gooExtraBillingMax {
			continue
		}
		seen[key] = true
		f := gooCheckoutField{Key: key, Label: gooClip(strings.TrimSpace(gooStr(m["label"])), gooFieldMax), Type: gooStr(m["type"]), Required: gooBool(m["required"]),
			Placeholder: gooClip(gooStr(m["placeholder"]), gooFieldMax), Class: []string{"form-row-wide"}, Priority: 120 + len(out), Country: strings.ToUpper(gooStr(m["country"])), Plugin: true}
		switch f.Type {
		case "email", "tel", "textarea":
		case "select":
			for _, o := range gooList(m["options"]) {
				om := gooObj(o)
				if len(f.Options) < 200 {
					f.Options = append(f.Options, gooOpt{gooClip(gooStr(om["value"]), gooFieldMax), gooClip(gooStr(om["label"]), gooFieldMax)})
				}
			}
		default:
			f.Type = "text"
		}
		if f.Label == "" {
			f.Label = key
		}
		out = append(out, f)
	}
	return out
}

func gooIsInvoiceKey(k string) bool {
	return slices.ContainsFunc(gooInvoiceKeys, func(x [2]string) bool { return x[0] == k })
}

// gooFieldApplies reports whether a field counts for the posted country and invoice type: the page hides
// the others, and what was typed into them is not used.
func gooFieldApplies(f gooCheckoutField, get func(string) string) bool {
	if f.Country != "" && f.Country != get("billing_country") {
		return false
	}
	return f.When == "" || f.When == defaultStr(get("billing_invoice_type"), gooInvoicePerson)
}

// gooCompanyInvoice reports whether the customer asked for a company's invoice (which needs its name).
func (s *Server) gooCompanyInvoice(get func(string) string) bool {
	return s.gooInvoiceFieldsMode() != "no" && get("billing_country") == gooInvoiceCountry && get("billing_invoice_type") == gooInvoiceCompany
}

// gooCheckExtraField validates a filled extra field; "" is fine, else the notice.
func gooCheckExtraField(f gooCheckoutField, label, v string) string {
	bad := func(why string) string { return "<strong>" + gooEsc(label) + "</strong> " + why }
	switch f.Key {
	case "billing_identity_number":
		if !gooValidTCKN(v) {
			return bad("is not valid. Please check the digits.")
		}
	case "billing_tax_number":
		if !gooValidVKN(v) && !gooValidTCKN(v) {
			return bad("is not valid. Please check the digits.")
		}
	}
	if f.Type == "select" && !slices.ContainsFunc(f.Options, func(o gooOpt) bool { return o.Value == v }) {
		return bad("is not valid.")
	}
	return ""
}

func gooDigits(v string, n int) ([]int, bool) {
	if len(v) != n {
		return nil, false
	}
	out := make([]int, n)
	for i := range n {
		if v[i] < '0' || v[i] > '9' {
			return nil, false
		}
		out[i] = int(v[i] - '0')
	}
	return out, true
}

// gooValidTCKN checks a Turkish identity number: 11 digits, not starting with 0, the last two computed
// from the others.
func gooValidTCKN(v string) bool {
	d, ok := gooDigits(v, 11)
	if !ok || d[0] == 0 {
		return false
	}
	odd, even := d[0]+d[2]+d[4]+d[6]+d[8], d[1]+d[3]+d[5]+d[7]
	return ((odd*7-even)%10+10)%10 == d[9] && (odd+even+d[9])%10 == d[10]
}

// gooValidVKN checks a Turkish tax number: 10 digits, the last one computed from the others.
func gooValidVKN(v string) bool {
	d, ok := gooDigits(v, 10)
	if !ok {
		return false
	}
	sum := 0
	for i := range 9 {
		x := (d[i] + 9 - i) % 10
		if x == 0 {
			continue
		}
		x = x << (9 - i) % 9
		if x == 0 {
			x = 9
		}
		sum += x
	}
	return (10-sum%10)%10 == d[9]
}

// gooReadExtraBilling adds the posted extra fields to the checkout data (numbers without the spaces
// people type into them).
func (s *Server) gooReadExtraBilling(ctx context.Context, form map[string][]string, d *gooCheckoutData) {
	for _, f := range s.gooExtraBillingFields(ctx) {
		if v := form[f.Key]; len(v) > 0 {
			d.Fields[f.Key] = gooCleanExtra(f, v[0])
			d.Extra = append(d.Extra, f)
		}
	}
}

func gooCleanExtra(f gooCheckoutField, v string) string {
	v = gooClip(strings.TrimSpace(v), gooFieldMax)
	if f.Key == "billing_identity_number" || f.Key == "billing_tax_number" {
		v = strings.NewReplacer(" ", "", ".", "", "-", "").Replace(v)
	}
	return v
}

// gooExtraBillingToOrder stores the fields that apply in the order's meta.
func gooExtraBillingToOrder(o *gooOrder, d *gooCheckoutData) {
	get := func(k string) string { return d.Fields[k] }
	var plugin []any
	for _, f := range d.Extra {
		v := d.Fields[f.Key]
		if v == "" || !gooFieldApplies(f, get) {
			continue
		}
		if !f.Plugin {
			o.Meta["_"+f.Key] = v
			continue
		}
		for _, opt := range f.Options {
			if opt.Value == v {
				v = opt.Label
			}
		}
		plugin = append(plugin, map[string]any{"key": f.Key, "label": f.Label, "value": v})
	}
	if len(plugin) > 0 {
		o.Meta[gooExtraBillingMeta] = plugin
	}
}

// gooMaskIdentity leaves the last four digits of an identity number, for pages and mails.
func gooMaskIdentity(v string) string {
	if len(v) < 8 {
		return strings.Repeat("•", len(v))
	}
	return strings.Repeat("•", len(v)-4) + v[len(v)-4:]
}

// gooOrderInvoiceRows are the extra billing data of an order as {label, value}, labels in English. full
// shows the whole identity number (the order screen, the invoice, the privacy export); elsewhere it is
// masked. An individual's invoice type says nothing on its own and is left out unless full.
func gooOrderInvoiceRows(o *gooOrder, full bool) []gooKV {
	var out []gooKV
	company := o.MetaString("_billing_invoice_type") == gooInvoiceCompany
	for _, k := range gooInvoiceKeys {
		v := o.MetaString("_billing_" + k[0])
		switch {
		case v == "":
			continue
		case k[0] == "invoice_type":
			if !company {
				continue
			}
			v = "Corporate"
		case k[0] == "identity_number" && !full, k[0] == "tax_number" && len(v) == 11 && !full: // a sole trader's is the identity number
			v = gooMaskIdentity(v)
		}
		out = append(out, gooKV{k[1], v})
	}
	for _, x := range gooList(o.Meta[gooExtraBillingMeta]) {
		m := gooObj(x)
		if v := gooStr(m["value"]); v != "" {
			out = append(out, gooKV{gooStr(m["label"]), v})
		}
	}
	return out
}

// gooOrderInvoiceHTML is those rows below an address (order page, order screen).
func gooOrderInvoiceHTML(o *gooOrder, full bool) string {
	var b strings.Builder
	for _, r := range gooOrderInvoiceRows(o, full) {
		if r.Key == "Invoice type" {
			continue
		}
		b.WriteString(`<br/><span class="goo-invoice-data"><span>` + gooEsc(r.Key) + `</span>: <span translate="no">` + gooEsc(r.Value) + `</span></span>`)
	}
	return b.String()
}

// gooInvoiceTextLines are the rows as "Label: value" in an e-mail's or document's language.
func gooInvoiceTextLines(ctx context.Context, o *gooOrder, full bool) []string {
	var out []string
	for _, r := range gooOrderInvoiceRows(o, full) {
		if r.Key != "Invoice type" {
			out = append(out, html.UnescapeString(gooET(ctx, r.Key))+": "+r.Value)
		}
	}
	return out
}

// gooOrderIdentityNumber is the identity number a payment service asks for, "" when the order has none.
func gooOrderIdentityNumber(o *gooOrder) string {
	for _, k := range []string{"_billing_identity_number", "_billing_tax_number"} {
		if v := o.MetaString(k); gooValidTCKN(v) {
			return v
		}
	}
	return ""
}

// The order screen --------------------------------------------------------------------------------------

func (s *Server) gooInvoiceAddrFields(o *gooOrder) []gooAddrField {
	has := slices.ContainsFunc(gooInvoiceKeys, func(k [2]string) bool { return o.MetaString("_billing_"+k[0]) != "" })
	if !has && s.gooInvoiceFieldsMode() == "no" {
		return nil
	}
	var out []gooAddrField
	for i, k := range gooInvoiceKeys {
		f := gooAddrField{Key: k[0], Name: "_billing_" + k[0], Label: k[1], Value: o.MetaString("_billing_" + k[0]), Type: "text", Class: "form-field"}
		if i%2 == 1 {
			f.Class += " last"
		}
		if k[0] == "invoice_type" {
			f.Type = "select"
			f.Options = []gooOpt{{"", "Select an option…"}, {gooInvoicePerson, "Individual"}, {gooInvoiceCompany, "Corporate"}}
		}
		out = append(out, f)
	}
	return out
}

func gooApplyInvoiceForm(c *gin.Context, o *gooOrder) {
	for _, k := range gooInvoiceKeys {
		key := "_billing_" + k[0]
		v, ok := c.GetPostForm(key)
		if !ok {
			continue
		}
		if v = gooCleanExtra(gooCheckoutField{Key: key[1:]}, v); v == "" {
			delete(o.Meta, key)
		} else {
			if o.Meta == nil {
				o.Meta = map[string]any{}
			}
			o.Meta[key] = v
		}
	}
}

// Validation by plugins ---------------------------------------------------------------------------------

// gooPluginCheckoutErrors asks the plugins about a checkout (woocommerce_after_checkout_validation): the
// value is a list of messages, the argument the posted fields. Passwords are left out.
func (s *Server) gooPluginCheckoutErrors(ctx context.Context, d *gooCheckoutData) []string {
	if s.plugins == nil || !s.plugins.hooks.HasFilter("woocommerce_after_checkout_validation") {
		return nil
	}
	fields := map[string]any{"payment_method": d.PaymentMethod}
	for k, v := range d.Fields {
		if !strings.HasPrefix(k, "account_") {
			fields[k] = v
		}
	}
	list, _ := s.applyFilters(ctx, "woocommerce_after_checkout_validation", []any{}, fields).([]any)
	var out []string
	for _, x := range list {
		if m := strings.TrimSpace(gooStr(x)); m != "" && len(out) < 20 {
			out = append(out, html.EscapeString(gooClip(m, 500)))
		}
	}
	return out
}

// Privacy ------------------------------------------------------------------------------------------------

// gooInvoiceExportItems are the rows of an order's meta for the personal data export.
func gooInvoiceExportItems(raw []byte) []exportItem {
	o := &gooOrder{Meta: map[string]any{}}
	_ = json.Unmarshal(raw, &o.Meta)
	var out []exportItem
	for _, r := range gooOrderInvoiceRows(o, true) {
		out = append(out, exportItem{"Billing " + r.Key, r.Value})
	}
	docs, _, at := gooContractsOf(o)
	for _, d := range docs {
		var lines []string
		for _, l := range gooContractLines(d.HTML) {
			lines = append(lines, l.Text)
		}
		out = append(out, exportItem{d.Title + " (" + at.Format("2006-01-02 15:04") + " UTC)", strings.Join(lines, "\n")})
	}
	return out
}

func (f gooCheckoutField) attrs() string {
	a := ""
	if f.Country != "" {
		a += ` data-goo-country="` + gooEsc(f.Country) + `"`
	}
	if f.When != "" {
		a += ` data-goo-when="` + gooEsc(f.When) + `"`
	}
	return a
}

func gooFieldSelect(f gooCheckoutField, value, reqAttr string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<select name="%s" id="%s" class="select"%s>`, f.Key, f.Key, reqAttr)
	for _, o := range f.Options {
		sel := ""
		if o.Value == value {
			sel = ` selected="selected"`
		}
		b.WriteString(`<option value="` + gooEsc(o.Value) + `"` + sel + `>` + gooEsc(o.Label) + `</option>`)
	}
	b.WriteString(`</select>`)
	return b.String()
}
