package server

import (
	"context"
	"html"
	"strconv"
	"strings"
	"time"

	"wpgo/internal/wp"
)

// Parts of the order e-mails next to the order table: how to pay (the bank accounts of a transfer), the
// files of a downloadable product, and the tax inside a total that is shown with tax.

// gooEmailInstructor is a payment method that tells the customer in the order's e-mails how to pay
// (woocommerce_email_before_order_table in WooCommerce's gateways).
type gooEmailInstructor interface {
	EmailInstructions(s *Server, ctx context.Context, o *gooOrder) (htmlPart, plain string)
}

// EmailInstructions are the instructions of the settings while the order waits for the money, and for a
// bank transfer the shop's accounts.
func (g *gooOfflineGateway) EmailInstructions(s *Server, ctx context.Context, o *gooOrder) (string, string) {
	waiting := o.Status == "on-hold" || o.Status == "pending" || o.Status == "failed" || g.id == "cod" && o.Status == "processing"
	if !waiting || o.Total <= 0 {
		return "", ""
	}
	var h, p strings.Builder
	if ins := strings.TrimSpace(s.gooEmailText(ctx, s.gooGatewaySetting(g.id, "instructions"))); ins != "" {
		h.WriteString(gooEmailP(strings.ReplaceAll(gooEsc(ins), "\n", "<br>")))
		p.WriteString(ins + "\n\n")
	}
	if g.id != "bacs" {
		return h.String(), p.String()
	}
	accounts := s.gooBACSAccounts()
	if len(accounts) == 0 {
		return h.String(), p.String()
	}
	title := gooET(ctx, "Our bank details")
	h.WriteString(s.gooEmailH2(title))
	p.WriteString(gooPlainMsg(title) + "\n\n")
	for _, a := range accounts {
		h.WriteString(`<p style="margin:0 0 16px;">`)
		if a.Name != "" {
			h.WriteString(`<strong>` + gooEsc(a.Name) + `</strong><br>`)
			p.WriteString(a.Name + "\n")
		}
		for _, f := range a.Rows {
			label := gooET(ctx, f[1])
			h.WriteString(label + `: <strong>` + gooEsc(f[2]) + `</strong><br>`)
			p.WriteString(gooPlainMsg(label) + ": " + f[2] + "\n")
		}
		h.WriteString("</p>\n")
		p.WriteString("\n")
	}
	return h.String(), p.String()
}

// gooBACSAccount is a bank account of the transfer settings: its holder and the filled fields as
// {key, label, value}.
type gooBACSAccount struct {
	Name string
	Rows [][3]string
}

func (s *Server) gooBACSAccounts() []gooBACSAccount {
	list, _ := s.gooGatewaySettings("bacs")["accounts"].([]any)
	var out []gooBACSAccount
	for _, a := range list {
		m, _ := a.(map[string]any)
		str := func(k string) string { v, _ := m[k].(string); return strings.TrimSpace(v) }
		acc := gooBACSAccount{Name: str("account_name")}
		for _, f := range [][2]string{{"bank_name", "Bank"}, {"account_number", "Account number"}, {"sort_code", "Sort code"}, {"iban", "IBAN"}, {"bic", "BIC"}} {
			if v := str(f[0]); v != "" {
				acc.Rows = append(acc.Rows, [3]string{f[0], f[1], v})
			}
		}
		if acc.Name != "" || len(acc.Rows) > 0 {
			out = append(out, acc)
		}
	}
	return out
}

func (s *Server) gooEmailH2(title string) string {
	return `<h2 style="color:` + s.gooEmailPalette().Base + `;display:block;font-family:` + gooEmailFont +
		`;font-size:18px;font-weight:bold;line-height:130%;margin:0 0 18px;text-align:left;">` + title + `</h2>`
}

// gooEmailPayment is how to pay for a customer's order that is not paid yet.
func (s *Server) gooEmailPayment(ctx context.Context, o *gooOrder) (string, string) {
	gw := s.gooGateway(o.PaymentMethod)
	if gw == nil {
		return "", ""
	}
	if g, ok := gw.gooGatewayDef.(gooEmailInstructor); ok {
		return g.EmailInstructions(s, ctx, o)
	}
	return "", ""
}

// gooEmailDownloads is email-downloads.php: the files the order gives access to.
func (s *Server) gooEmailDownloads(ctx context.Context, o *gooOrder) (string, string) {
	if o.ID == 0 || !o.IsPaid() && o.Status != "completed" {
		return "", ""
	}
	rows := s.gooOrderDownloads(ctx, o)
	if len(rows) == 0 {
		return "", ""
	}
	c := s.gooEmailPalette()
	td := `color:` + c.TextLighter20 + `;border:1px solid #e5e5e5;vertical-align:middle;padding:12px;text-align:left;`
	title := gooET(ctx, "Downloads")
	var h, p strings.Builder
	h.WriteString(s.gooEmailH2(title))
	h.WriteString(`<table class="td" cellspacing="0" cellpadding="6" border="1" style="color:` + c.TextLighter20 +
		`;border:1px solid #e5e5e5;vertical-align:middle;width:100%;font-family:` + gooEmailFont + `;margin-bottom:40px;"><thead><tr>`)
	for _, l := range []string{"Product", "Expires", "Download"} {
		h.WriteString(`<th class="td" scope="col" style="` + td + `">` + gooET(ctx, l) + `</th>`)
	}
	h.WriteString(`</tr></thead><tbody>`)
	p.WriteString(gooPlainMsg(title) + "\n\n")
	for _, r := range rows {
		exp := gooET(ctx, "Never")
		if r.Expires != nil {
			exp = gooEsc(s.gooEmailDate(ctx, *r.Expires))
		}
		h.WriteString(`<tr><td class="td" style="` + td + `">` + gooEsc(r.ProductName) + `</td><td class="td" style="` + td + `">` + exp + `</td><td class="td" style="` + td +
			`"><a href="` + gooEsc(r.URL) + `" style="color:` + c.Base + `;font-weight:normal;text-decoration:underline;">` + gooEsc(r.FileName) + `</a></td></tr>`)
		p.WriteString(r.ProductName + "\n" + r.FileName + ": " + r.URL + "\n" + gooPlainMsg(gooET(ctx, "Expires")) + ": " + gooPlainMsg(exp) + "\n\n")
	}
	h.WriteString("</tbody></table>\n")
	return h.String(), p.String()
}

// gooTaxInTotal lists the tax inside an order's total ("₺3,33 KDV"), one entry per rate when the shop
// itemizes its taxes. label translates VAT / Tax.
func (s *Server) gooTaxInTotal(o *gooOrder, price func(float64) string, label func(string) string) string {
	var parts []string
	if s.gooOptString("tax_total_display") == "itemized" {
		for _, t := range o.ItemsOf("tax") {
			amt := gooPDFMetaFloat(t.Meta["tax_amount"]) + gooPDFMetaFloat(t.Meta["shipping_tax_amount"])
			if amt != 0 {
				parts = append(parts, price(amt)+" "+gooEsc(defaultStr(t.MetaString("label"), label("Tax"))))
			}
		}
	}
	if len(parts) == 0 {
		parts = append(parts, price(o.TotalTax)+" "+label(s.gooTaxLabel()))
	}
	return strings.Join(parts, ", ")
}

// gooOrderTaxRow is the tax of one rate: the amount it was calculated on, and the tax.
type gooOrderTaxRow struct {
	Label        string
	Rate         float64
	Taxable, Tax float64
}

// gooOrderTaxRows adds up an order's items, fees and shipping per tax rate.
func gooOrderTaxRows(o *gooOrder) []gooOrderTaxRow {
	var out []gooOrderTaxRow
	for _, t := range o.ItemsOf("tax") {
		r := gooOrderTaxRow{Label: defaultStr(t.MetaString("label"), t.Name), Rate: gooPDFMetaFloat(t.Meta["rate_percent"]),
			Tax: gooPDFMetaFloat(t.Meta["tax_amount"]) + gooPDFMetaFloat(t.Meta["shipping_tax_amount"])}
		id := gooTaxRateKey(t.Meta["rate_id"])
		found := false
		for _, it := range o.Items {
			if it.Type != "line_item" && it.Type != "fee" && it.Type != "shipping" {
				continue
			}
			if v, ok := it.Taxes.Total[id]; ok && (v != 0 || r.Rate == 0) {
				r.Taxable += it.Total
				found = true
			}
		}
		if !found && r.Rate > 0 { // an order without taxes per item (imported): the tax tells the amount
			r.Taxable = r.Tax * 100 / r.Rate
		}
		if r.Tax != 0 || r.Taxable != 0 {
			out = append(out, r)
		}
	}
	return out
}

func gooTaxRateKey(v any) string {
	if f, ok := gooFloat(v); ok {
		return strconv.FormatInt(int64(f), 10)
	}
	return gooStr(v)
}

// PDF documents ----------------------------------------------------------------------------------------

// gooPDFCtx is ctx in the customer's language: a document reads like the e-mail it is attached to.
func (s *Server) gooPDFCtx(ctx context.Context, o *gooOrder) context.Context {
	return s.gooEmailL10n(s.gooPllOrderCtx(ctx, o), &gooEmailDef{Customer: true}, nil)
}

// gooPDFT is a label of a document in its language, as plain text.
func gooPDFT(ctx context.Context, format string, args ...string) string {
	return html.UnescapeString(gooET(ctx, format, args...))
}

// gooPDFLabel is a label followed by a colon.
func gooPDFLabel(ctx context.Context, label string) string { return gooPDFT(ctx, label) + ":" }

// gooPDFDate is a date of a document.
func (s *Server) gooPDFDate(ctx context.Context, t time.Time) string {
	return html.UnescapeString(wp.StripTags(s.gooEmailDate(ctx, t)))
}

// gooPDFPercent writes a tax rate: "%20" in Turkish, "20%" elsewhere.
func gooPDFPercent(ctx context.Context, rate float64) string {
	v := strconv.FormatFloat(rate, 'f', -1, 64)
	switch lang := gooEmailInfo(ctx).locale; {
	case strings.HasPrefix(lang, "tr"):
		return "%" + strings.ReplaceAll(v, ".", ",")
	case strings.HasPrefix(lang, "en"):
		return v + "%"
	}
	return strings.ReplaceAll(v, ".", ",") + "%"
}
