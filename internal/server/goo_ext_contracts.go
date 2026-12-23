package server

import (
	"context"
	"html"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	xhtml "golang.org/x/net/html"

	"wpgo/internal/wp"
)

// Sales contracts: the pre-information form and the distance sales contract a shop must show before an
// order (in Turkey: Mesafeli Sözleşmeler Yönetmeliği). The shop writes both texts; {placeholders} are
// filled with the order's data. The checkout shows them with a required box of their own, the accepted
// copy is stored in the order (_goo_contracts) and attached to e-mails as a PDF. Pursae gives a sample to
// start from, not legal advice: the box stays off until the shop turns it on.

const (
	gooContractsKey   = "sales_contracts"
	gooContractsMeta  = "_goo_contracts"
	gooContractsField = "goo_contracts" // the consent box
	gooContractMax    = 60000           // characters of one filled document

	gooTermsCheckbox     = "I have read and agree to the website [terms]"
	gooContractsConsent  = "I have read the pre-information form and the distance sales contract, and I accept them."
	gooContractsRequired = "Please read and accept the contracts to place your order."
)

type gooContractDoc struct{ Title, HTML string }

// gooContractsSample is the text a shop starts from, by setting; paragraphs are translated one by one.
var gooContractsSample = map[string][]string{
	"seller": {"{site_title}", "{shop_address}", "Phone: (fill in)", "E-mail: {shop_email}", "Trade register and tax number: (fill in)"},
	"info_text": {
		"SAMPLE TEXT. Have a lawyer check and complete it for your shop, then delete this line.",
		"<h3>1. Seller</h3>", "{seller}",
		"<h3>2. Buyer</h3>", "{buyer}",
		"<h3>3. Goods and services, and their price</h3>", "{items}", "{totals}",
		"The prices include all taxes. The delivery cost is paid by the buyer unless it says otherwise above.",
		"<h3>4. Payment and delivery</h3>", "Payment method: {payment_method}", "Delivery address:", "{delivery_address}",
		"The goods are delivered within 30 days of the order at the latest.",
		"<h3>5. Right of withdrawal</h3>",
		"The buyer can withdraw from the contract within 14 days of receiving the goods, without giving a reason and without a penalty, by telling the seller in writing or by e-mail. The seller refunds the payment within 14 days of receiving the notice.",
		"The right of withdrawal does not apply to goods made to the buyer's wishes, goods that spoil quickly, unsealed goods that cannot be returned for health and hygiene reasons, and digital content delivered at once.",
		"<h3>6. Complaints</h3>",
		"The buyer can send complaints to the seller at the addresses above, and can apply to the consumer arbitration committee or the consumer court of the place where they live or bought the goods.",
	},
	"contract_text": {
		"SAMPLE TEXT. Have a lawyer check and complete it for your shop, then delete this line.",
		"<h3>1. Parties</h3>", "Seller:", "{seller}", "Buyer:", "{buyer}",
		"<h3>2. Subject</h3>",
		"This contract sets out the rights and duties of the parties for the sale and delivery of the goods below, which the buyer ordered electronically from {site_url} on {date}.",
		"<h3>3. Goods and price</h3>", "{items}", "{totals}", "Payment method: {payment_method}",
		"<h3>4. Delivery</h3>", "{delivery_address}",
		"The goods are delivered within 30 days of the order at the latest. The seller is responsible for loss and damage until the goods are handed over to the buyer.",
		"<h3>5. Right of withdrawal</h3>",
		"The buyer can withdraw from the contract within 14 days of receiving the goods, without giving a reason and without a penalty, by telling the seller in writing or by e-mail. The seller refunds the payment within 14 days of receiving the notice.",
		"The right of withdrawal does not apply to goods made to the buyer's wishes, goods that spoil quickly, unsealed goods that cannot be returned for health and hygiene reasons, and digital content delivered at once.",
		"<h3>6. Disputes</h3>",
		"The buyer can apply to the consumer arbitration committee or the consumer court of the place where they live or bought the goods, within the limits set by law.",
		"The buyer confirms having read the pre-information form before the order and accepts this contract electronically.",
	},
}

func init() {
	gooRegisterExtension(&gooExtension{
		Key:         gooContractsKey,
		Name:        "Sales contracts",
		Description: "Show a pre-information form and a distance sales contract filled with the order's data at the checkout, ask for consent, and keep and e-mail the accepted copy.",
		Icon:        "dashicons-clipboard",
		Category:    "Payments & checkout",
		OnActivate:  func(s *Server, ctx context.Context) error { return s.gooContractsSeed(ctx) },
		Fields: []gooField{
			{ID: "contracts_start", Title: "Sales contracts", Type: "title",
				Desc: "The texts are a sample to start from, not legal advice. Have a lawyer check them before you show them to customers."},
			{ID: "show", Title: "Ask for consent", Type: "checkbox", Default: false, Desc: "Show the texts at the checkout and take orders only from customers who accept them"},
			{ID: "seller", Title: "Seller", Type: "textarea", Default: "", Desc: "Name or company, address, phone, e-mail and registration numbers of the shop: {seller} in the texts."},
			{ID: "info_title", Title: "First text: title", Type: "text", Default: "Pre-information form"},
			{ID: "info_text", Title: "First text", Type: "textarea", Default: "",
				Desc: "Filled in: {seller}, {buyer}, {buyer_name}, {buyer_email}, {buyer_phone}, {delivery_address}, {items}, {totals}, {order_total}, {payment_method}, {date}, {site_title}, {site_url}. Leave the text empty to show only the other one."},
			{ID: "contract_title", Title: "Second text: title", Type: "text", Default: "Distance sales contract"},
			{ID: "contract_text", Title: "Second text", Type: "textarea", Default: "", Desc: "The same placeholders."},
			{ID: "consent", Title: "Consent text", Type: "text", Default: gooContractsConsent, Desc: "The text beside the box."},
			{ID: "attach_to", Title: "Attach to", Type: "multiselect", Default: []any{"customer_on_hold_order", "customer_processing_order"}, Options: gooPDFEmailOpts,
				Desc: "The e-mails the accepted texts are attached to, as a PDF."},
			{ID: "contracts_end", Type: "sectionend"},
		},
	})
	gooOnPage("checkout_before_payment", func(s *Server, c *gin.Context) template.HTML {
		if !s.gooContractsOn() {
			return ""
		}
		return s.gooContractsBox(c, s.gooContractsPreview(c, nil))
	})
	gooCheckoutValidateHooks = append(gooCheckoutValidateHooks, func(s *Server, c *gin.Context, _ *gooCart, _ *gooCheckoutData) []string {
		if s.gooContractsOn() && c.PostForm(gooContractsField) == "" {
			return []string{gooContractsRequired}
		}
		return nil
	})
	gooEmailAttachHooks = append(gooEmailAttachHooks, gooContractsAttach)
	gooFrontRoutes = append(gooFrontRoutes, gooContractsRoute)
}

// gooContractsSeed stores the sample in the site's language when the shop has no texts yet.
func (s *Server) gooContractsSeed(ctx context.Context) error {
	st := map[string]any{}
	for k, v := range s.gooOptMap("ext_" + gooContractsKey + "_settings") {
		st[k] = v
	}
	if gooStr(st["info_text"]) != "" || gooStr(st["contract_text"]) != "" {
		return nil
	}
	ctx = s.gooEmailL10n(ctx, &gooEmailDef{}, nil) // the site's language
	var addr []string
	for _, k := range []string{"store_address", "store_address_2", "store_postcode", "store_city"} {
		if v := strings.TrimSpace(s.gooOptString(k)); v != "" {
			addr = append(addr, v)
		}
	}
	rep := strings.NewReplacer("{shop_address}", defaultStr(strings.Join(addr, ", "), gooET(ctx, "Address: (fill in)")), "{shop_email}", s.gooEmailFromAddress(),
		"{site_title}", s.settings.String("blogname"))
	for k, list := range gooContractsSample {
		sep := "\n\n"
		if k == "seller" {
			sep = "\n"
		}
		lines := make([]string, 0, len(list))
		for _, l := range list {
			if inner, ok := strings.CutPrefix(l, "<h3>"); ok {
				l = "<h3>" + gooET(ctx, strings.TrimSuffix(inner, "</h3>")) + "</h3>"
			} else {
				l = gooET(ctx, l)
			}
			lines = append(lines, l)
		}
		st[k] = strings.Join(lines, sep)
		if k == "seller" {
			st[k] = rep.Replace(st[k].(string))
		}
	}
	for _, f := range gooExtensions[gooContractsKey].Fields {
		if (f.ID == "info_title" || f.ID == "contract_title" || f.ID == "consent") && gooStr(st[f.ID]) == "" {
			st[f.ID] = gooET(ctx, f.Default.(string))
		}
	}
	return s.gooSetOpts(ctx, map[string]any{"ext_" + gooContractsKey + "_settings": st})
}

// gooContractsOn reports whether the checkout asks for consent.
func (s *Server) gooContractsOn() bool {
	return s.gooExtOn(gooContractsKey) && s.gooExtBool(gooContractsKey, "show") &&
		strings.TrimSpace(s.gooExtString(gooContractsKey, "info_text")+s.gooExtString(gooContractsKey, "contract_text")) != ""
}

// gooContractsPreview is the order the checkout would create, from the posted fields (d) or the session.
func (s *Server) gooContractsPreview(c *gin.Context, d *gooCheckoutData) *gooOrder {
	ctx := c.Request.Context()
	cart, sess := s.gooCartFor(c), s.gooSessionFor(c)
	o := &gooOrder{Type: "shop_order", Currency: s.gooCurrency(), PricesIncludeTax: s.gooPricesIncludeTax(), DateCreated: time.Now(), Billing: map[string]string{}, Shipping: map[string]string{},
		PaymentMethod: sess.Data.ChosenPayment, Meta: map[string]any{}}
	for _, k := range gooAddressKeys {
		o.Billing[k], o.Shipping[k] = sess.Data.Customer.Billing[k], sess.Data.Customer.Shipping[k]
		if d != nil {
			o.Billing[k] = d.Fields["billing_"+k]
			if d.ShipToDifferent {
				o.Shipping[k] = d.Fields["shipping_"+k]
			}
		}
	}
	if !cart.NeedsShipping() {
		o.Shipping = map[string]string{}
	}
	if d != nil {
		o.PaymentMethod = defaultStr(d.PaymentMethod, o.PaymentMethod)
		gooExtraBillingToOrder(o, d)
	}
	if gw := s.gooGateway(o.PaymentMethod); gw != nil && cart.NeedsPayment() {
		o.PaymentMethodTitle = gw.Title()
	}
	o.Items = s.gooOrderItemsFromCart(ctx, cart)
	o.DiscountTotal, o.DiscountTax, o.ShippingTotal, o.ShippingTax = cart.DiscountTotal, cart.DiscountTax, cart.ShippingTotal, cart.ShippingTax
	o.CartTax, o.TotalTax, o.Total = gooRound(gooSumTaxes(cart.Taxes), s.gooDecimals()), cart.TotalTax, cart.Total
	return o
}

// gooContractDocs are the texts filled with an order's data, in the customer's language.
func (s *Server) gooContractDocs(ctx context.Context, o *gooOrder) []gooContractDoc {
	ctx = s.gooPDFCtx(ctx, o)
	plain := func(v string) string { return gooEsc(strings.TrimSpace(html.UnescapeString(wp.StripTags(v)))) }
	lines := func(l []string) string {
		out := make([]string, 0, len(l))
		for _, v := range l {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, gooEsc(v))
			}
		}
		return strings.Join(out, "<br />")
	}
	list := func(l []string) string {
		if len(l) == 0 {
			return ""
		}
		return "<ul><li>" + strings.Join(l, "</li><li>") + "</li></ul>"
	}
	var items []string
	incl := s.gooOptString("tax_display_cart") == "incl"
	for _, it := range o.ItemsOf("line_item") {
		v := it.Subtotal
		if incl {
			v += it.SubtotalTax
		}
		items = append(items, plain(s.gooEmailText(ctx, it.Name))+" × "+itoa64(int64(it.Qty()))+": "+plain(string(s.gooPriceIn(v, o.Currency))))
	}
	var totals []string
	for _, r := range s.gooOrderTotals(ctx, o) {
		if r[0] != "payment_method" {
			totals = append(totals, plain(gooET(ctx, r[1]))+" "+plain(r[2]))
		}
	}
	buyer := append(gooPDFAddress(ctx, o.Billing), gooInvoiceTextLines(ctx, o, true)...)
	buyer = append(buyer, o.Billing["phone"], o.Billing["email"])
	delivery := gooPDFAddress(ctx, o.Shipping)
	if len(delivery) == 0 {
		delivery = gooPDFAddress(ctx, o.Billing)
	}
	seller := s.gooEmailText(ctx, s.gooExtString(gooContractsKey, "seller"))
	fill := strings.NewReplacer(
		"{seller}", strings.ReplaceAll(strings.TrimSpace(wp.KsesPost(seller)), "\n", "<br />"),
		"{buyer}", lines(buyer), "{buyer_name}", lines([]string{o.Billing["first_name"] + " " + o.Billing["last_name"]}),
		"{buyer_email}", gooEsc(o.Billing["email"]), "{buyer_phone}", gooEsc(o.Billing["phone"]), "{delivery_address}", lines(delivery),
		"<p>{items}</p>", list(items), "{items}", strings.Join(items, ", "), "<p>{totals}</p>", list(totals), "{totals}", strings.Join(totals, ", "),
		"{order_total}", plain(string(s.gooPriceIn(o.Total, o.Currency))), "{payment_method}", plain(s.gooEmailText(ctx, o.PaymentMethodTitle)),
		"{date}", gooEsc(s.gooPDFDate(ctx, o.DateCreated)), "{site_title}", gooEsc(s.settings.String("blogname")), "{site_url}", gooEsc(s.links(ctx).HomeURL("/")))
	var out []gooContractDoc
	for _, k := range []string{"info", "contract"} {
		text := strings.TrimSpace(s.gooEmailText(ctx, s.gooExtString(gooContractsKey, k+"_text")))
		if text == "" {
			continue
		}
		// The owner's markup is cleaned before the values go in: they are escaped text.
		h := fill.Replace(wp.Autop(wp.KsesPost(text)))
		if len(h) > gooContractMax*4 {
			h = gooEsc(gooClip(wp.StripTags(h), gooContractMax))
		}
		out = append(out, gooContractDoc{html.UnescapeString(s.gooEmailText(ctx, s.gooExtString(gooContractsKey, k+"_title"))), h})
	}
	return out
}

func (s *Server) gooContractsConsentText(ctx context.Context, o *gooOrder) string {
	return html.UnescapeString(s.gooEmailText(s.gooPDFCtx(ctx, o), defaultStr(s.gooExtString(gooContractsKey, "consent"), gooContractsConsent)))
}

// gooContractsBox is the texts (closed) with the consent box.
func (s *Server) gooContractsBox(c *gin.Context, o *gooOrder) template.HTML {
	ctx := c.Request.Context()
	var b strings.Builder
	b.WriteString(`<div class="goo-contracts" translate="no">`)
	for _, d := range s.gooContractDocs(ctx, o) {
		b.WriteString(`<details class="goo-contract"><summary>` + gooEsc(d.Title) + `</summary><div class="goo-contract__text">` + d.HTML + `</div></details>`)
	}
	chk := ""
	if gooCheckoutForm(c).Get(gooContractsField) != "" {
		chk = ` checked="checked"`
	}
	b.WriteString(`<p class="form-row validate-required"><label class="woocommerce-form__label woocommerce-form__label-for-checkbox checkbox"><input type="checkbox" class="woocommerce-form__input woocommerce-form__input-checkbox input-checkbox" name="` +
		gooContractsField + `" id="` + gooContractsField + `" value="1"` + chk + ` /> <span>` + gooEsc(s.gooContractsConsentText(ctx, o)) + `</span>&nbsp;<abbr class="required" title="` + gooEsc(s.gooL10nText(ctx, "required")) + `">*</abbr></label></p></div>`)
	return template.HTML(s.gooKeep(c, b.String())) //nolint:gosec // G203: the owner's text through KsesPost, escaped values
}

// gooContractsAjax answers ?goo-ajax=contracts: the texts with what the form says now, for a customer who
// opens them.
func (s *Server) gooContractsAjax(c *gin.Context) {
	form := gooCheckoutForm(c)
	if !s.gooContractsOn() || !s.checkNonceValue(c, form.Get("security"), "update-order-review") {
		c.JSON(http.StatusOK, gin.H{"documents": []string{}})
		return
	}
	d := gooPostedCheckout(form)
	s.gooReadExtraBilling(c.Request.Context(), form, d)
	out := []string{}
	for _, doc := range s.gooContractDocs(c.Request.Context(), s.gooContractsPreview(c, d)) {
		out = append(out, doc.HTML)
	}
	c.JSON(http.StatusOK, gin.H{"documents": out})
}

// gooContractsStoreJSON is the texts for a shop front that uses the Store API: it shows them and sends
// extensions.sales_contracts.accepted = true with the checkout.
func (s *Server) gooContractsStoreJSON(c *gin.Context, o *gooOrder) map[string]any {
	ctx := c.Request.Context()
	docs, consent, at := gooContractsOf(o)
	if len(docs) == 0 {
		docs, consent = s.gooContractDocs(ctx, o), s.gooContractsConsentText(ctx, o)
	}
	list := make([]map[string]string, 0, len(docs))
	for _, d := range docs {
		list = append(list, map[string]string{"title": d.Title, "html": d.HTML})
	}
	return map[string]any{"accepted": !at.IsZero(), "consent": consent, "documents": list}
}

// gooContractsAccept puts the accepted texts, filled with the order's own data, into its meta.
func (s *Server) gooContractsAccept(ctx context.Context, o *gooOrder) map[string]any {
	when := o.DateCreated
	if o.DateCreated.IsZero() {
		o.DateCreated = time.Now()
	}
	docs := []any{}
	for _, d := range s.gooContractDocs(ctx, o) {
		docs = append(docs, map[string]any{"title": d.Title, "html": d.HTML})
	}
	o.DateCreated = when
	if o.Meta == nil {
		o.Meta = map[string]any{}
	}
	v := map[string]any{"accepted_at": time.Now().UTC().Format(time.RFC3339), "consent": s.gooContractsConsentText(ctx, o), "documents": docs}
	o.Meta[gooContractsMeta] = v
	return map[string]any{gooContractsMeta: v}
}

// gooContractsOf are the accepted texts of an order.
func gooContractsOf(o *gooOrder) (docs []gooContractDoc, consent string, at time.Time) {
	m := gooObj(o.Meta[gooContractsMeta])
	for _, x := range gooList(m["documents"]) {
		d := gooObj(x)
		docs = append(docs, gooContractDoc{gooStr(d["title"]), gooStr(d["html"])})
	}
	at, _ = time.Parse(time.RFC3339, gooStr(m["accepted_at"]))
	return docs, gooStr(m["consent"]), at
}

// The copy -------------------------------------------------------------------------------------------------

type gooContractLine struct {
	Text string
	Head bool
}

// gooContractLines is a text as paragraphs, for the PDF.
func gooContractLines(h string) []gooContractLine {
	var out []gooContractLine
	var b strings.Builder
	head := false
	flush := func() {
		if t := strings.Join(strings.Fields(b.String()), " "); t != "" && t != "•" {
			out = append(out, gooContractLine{t, head})
		}
		b.Reset()
	}
	z := xhtml.NewTokenizer(strings.NewReader(h))
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			flush()
			return out
		case xhtml.TextToken:
			b.WriteString(string(z.Text())) // Text() unescapes
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			switch n, _ := z.TagName(); string(n) {
			case "br", "p", "div", "tr", "ul", "ol", "table", "blockquote":
				flush()
			case "li":
				flush()
				b.WriteString("• ")
			case "td", "th":
				b.WriteString(" ")
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flush()
				head = true
			}
		case xhtml.EndTagToken:
			switch n, _ := z.TagName(); string(n) {
			case "p", "div", "tr", "li", "blockquote":
				flush()
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flush()
				head = false
			}
		}
	}
}

// gooContractsPDF is the accepted copy of an order, nil when it has none.
func (s *Server) gooContractsPDF(ctx context.Context, o *gooOrder) ([]byte, error) {
	docs, consent, at := gooContractsOf(o)
	if len(docs) == 0 {
		return nil, nil
	}
	ctx = s.gooPDFCtx(ctx, o)
	const m, size, step = 50.0, 9.5, 13.5
	p, err := gooPDFBuild(gooPDFA4W, gooPDFA4H, func(p *gooPDF) error {
		p.Title = docs[0].Title
		y := 0.0
		put := func(t string, sz float64, bold bool, before float64) {
			y += before
			for _, l := range p.Wrap(t, sz, bold, p.W-2*m) {
				if y > p.H-m-20 {
					p.AddPage()
					y = m + sz
				}
				p.Text(m, y, sz, bold, l)
				y += step * sz / size
			}
		}
		for _, d := range docs {
			p.AddPage()
			y = m + 14
			put(d.Title, 14, true, 0)
			put(gooPDFLabel(ctx, "Order number")+" "+o.Number(), size, false, 2)
			y += 6
			for _, l := range gooContractLines(d.HTML) {
				if l.Head {
					put(l.Text, 11, true, 8)
				} else {
					put(l.Text, size, false, 2)
				}
			}
		}
		put(gooPDFLabel(ctx, "Accepted on")+" "+s.gooPDFDate(ctx, at)+" "+at.In(s.loc()).Format("15:04"), size, true, 14)
		put(consent, size, false, 0)
		for i := range p.PageCount() {
			p.TextCenterOn(i, p.W/2, p.H-28, 8, false, itoa64(int64(i+1))+" / "+itoa64(int64(p.PageCount())))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return p.Bytes(), nil
}

func gooContractsFile(o *gooOrder) string { return "contracts-" + gooSanitizeKey(o.Number()) + ".pdf" }

func gooContractsAttach(s *Server, ctx context.Context, emailID string, o *gooOrder) map[string][]byte {
	if o == nil || o.Type != "shop_order" || !s.gooExtOn(gooContractsKey) || !containsStr(gooXCStringList(s.gooExtSettings(gooContractsKey)["attach_to"]), emailID) {
		return nil
	}
	data, err := s.gooContractsPDF(ctx, o)
	if err != nil || data == nil {
		return nil
	}
	return map[string][]byte{gooContractsFile(o): data}
}

// gooContractsURL is the customer's link to the copy, "" when the order has none.
func gooContractsURL(o *gooOrder) string {
	if docs, _, _ := gooContractsOf(o); len(docs) == 0 {
		return ""
	}
	return "/?goo-contracts=" + itoa64(o.ID) + "&key=" + o.OrderKey
}

// gooContractsRoute serves the copy to who may see the order (as the invoice, gooPDFRoute), also after the
// module was switched off: it belongs to the order.
func gooContractsRoute(s *Server, c *gin.Context, _ string) bool {
	if c.Query("goo-contracts") == "" {
		return false
	}
	o, code, msg := s.gooDocumentOrder(c, c.Query("goo-contracts"))
	if o != nil {
		data, err := s.gooContractsPDF(c.Request.Context(), o)
		if err == nil && data != nil {
			gooPDFStream(c, data, gooContractsFile(o), false)
			return true
		}
		code, msg = http.StatusNotFound, "This document is not available."
	}
	c.Header("X-Robots-Tag", "noindex")
	c.String(code, msg)
	return true
}
