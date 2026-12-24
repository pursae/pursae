package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/wp"
)

// Shipment tracking: the carrier and the tracking number of an order. They are kept in the order's meta
// the way WooCommerce Shipment Tracking keeps them (a list, so an order can go out in several parcels),
// are entered in the order screen's Shipment tracking box and shown on the customer's order page and in
// the customer's order e-mails. The carriers and the addresses of their tracking pages are a setting
// (Commerce › Settings › Shipping), because carriers change those addresses.

const gooTrackingMeta = "_wc_shipment_tracking_items"

const gooDefaultCarriers = `Yurtiçi Kargo | https://www.yurticikargo.com/tr/online-servisler/gonderi-sorgula?code={number}
Aras Kargo | https://kargotakip.araskargo.com.tr/mainpage.aspx?code={number}
DHL eCommerce (MNG Kargo) | https://kargotakip.dhlecommerce.com.tr/?takipNo={number}
PTT Kargo | https://www.ptt.gov.tr/
Sürat Kargo | https://www.suratkargo.com.tr/KargoTakip/?kargotakipno={number}
HepsiJet | https://www.hepsijet.com/gonderi-takibi/{number}
UPS | https://www.ups.com/track?tracknum={number}
DHL | https://www.dhl.com/global-en/home/tracking.html?tracking-id={number}
FedEx | https://www.fedex.com/fedextrack/?trknbr={number}
USPS | https://tools.usps.com/go/TrackConfirmAction?tLabels={number}`

type gooCarrier struct{ Slug, Name, URL string }

// gooCarriers reads the setting: one "Name | https://…{number}" per line; the address is optional ("%s"
// works too, as in lists copied from WooCommerce).
func (s *Server) gooCarriers() []gooCarrier {
	var out []gooCarrier
	for _, line := range strings.Split(s.gooOptString("tracking_carriers"), "\n") {
		name, link, _ := strings.Cut(line, "|")
		link = strings.ReplaceAll(link, "%s", "{number}")
		if name, link = strings.TrimSpace(name), strings.TrimSpace(link); name != "" {
			if !gooTrackingURL(link) {
				link = ""
			}
			out = append(out, gooCarrier{Slug: wp.SanitizeTitle(name), Name: name, URL: link})
		}
	}
	return out
}

// gooTrackingURL reports whether v is an address a tracking link may have: http or https with a host.
func gooTrackingURL(v string) bool {
	u, err := url.Parse(strings.ReplaceAll(v, "{number}", "0"))
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

type gooTracking struct {
	ID, Carrier, Number, URL string
	Date                     time.Time
}

// gooTrackings are the parcels of an order. Meta written by the REST API or an import is read with care:
// an entry without a number is left out and a link that is not http(s) is dropped.
func (s *Server) gooTrackings(o *gooOrder) []gooTracking {
	var out []gooTracking
	if o == nil || o.Meta[gooTrackingMeta] == nil {
		return nil
	}
	carriers := s.gooCarriers()
	for _, x := range gooList(o.Meta[gooTrackingMeta]) {
		m := gooObj(x)
		t := gooTracking{ID: gooStr(m["tracking_id"]), Number: strings.TrimSpace(gooStr(m["tracking_number"])),
			Carrier: gooStr(m["custom_tracking_provider"]), URL: gooStr(m["custom_tracking_link"])}
		if t.Number == "" {
			continue
		}
		if p := gooStr(m["tracking_provider"]); p != "" {
			t.Carrier = defaultStr(t.Carrier, p)
			for _, c := range carriers {
				if c.Slug == wp.SanitizeTitle(p) {
					t.Carrier, t.URL = c.Name, c.URL
				}
			}
		}
		t.URL = strings.ReplaceAll(strings.ReplaceAll(t.URL, "%s", "{number}"), "{number}", url.QueryEscape(t.Number))
		if !gooTrackingURL(t.URL) {
			t.URL = ""
		}
		if n := gooInt(m["date_shipped"]); n > 0 {
			t.Date = time.Unix(n, 0).In(s.loc())
		}
		out = append(out, t)
	}
	return out
}

// gooAddTracking stores the parcel posted by the order screen and, when asked, tells the customer.
func (s *Server) gooAddTracking(c *gin.Context, o *gooOrder, by string) error {
	ctx := c.Request.Context()
	number := strings.TrimSpace(c.PostForm("tracking_number"))
	if number == "" {
		return errors.New("Please enter the tracking number.")
	}
	if len(number) > 100 {
		return errors.New("The tracking number is too long.")
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	date := time.Now()
	if v := c.PostForm("tracking_date"); v != "" {
		if d, err := time.ParseInLocation("2006-01-02", v, s.loc()); err == nil {
			date = d
		}
	}
	item := map[string]any{"tracking_id": hex.EncodeToString(raw), "tracking_number": number, "date_shipped": strconv.FormatInt(date.Unix(), 10),
		"tracking_provider": "", "custom_tracking_provider": "", "custom_tracking_link": ""}
	slug := c.PostForm("tracking_provider")
	for _, k := range s.gooCarriers() {
		if k.Slug == slug {
			item["tracking_provider"] = slug
		}
	}
	if item["tracking_provider"] == "" {
		name, link := truncate(strings.TrimSpace(c.PostForm("custom_tracking_provider")), 80), strings.ReplaceAll(strings.TrimSpace(c.PostForm("custom_tracking_link")), "%s", "{number}")
		if name == "" {
			return errors.New("Please choose a carrier or enter its name.")
		}
		if link != "" && !gooTrackingURL(link) {
			return errors.New("The tracking link must start with https://.")
		}
		item["custom_tracking_provider"], item["custom_tracking_link"] = name, link
	}
	if o.Meta == nil {
		o.Meta = map[string]any{}
	}
	o.Meta[gooTrackingMeta] = append(append([]any{}, gooList(o.Meta[gooTrackingMeta])...), item)
	if err := s.gooSaveOrder(ctx, o, false); err != nil {
		return err
	}
	list := s.gooTrackings(o)
	t := list[len(list)-1]
	if c.PostForm("tracking_notify") == "" {
		return s.gooAddOrderNote(ctx, o, "Shipment tracking added: "+gooEsc(t.Carrier)+", "+gooEsc(t.Number), false, by)
	}
	// The customer note goes out as an e-mail that also has the order with its tracking link.
	octx := s.gooPllOrderCtx(ctx, o)
	return s.gooAddOrderNote(octx, o, gooEsc(s.gooL10nf(octx, "Your order is on its way with %1$s. Tracking number: %2$s", t.Carrier, t.Number)), true, by)
}

// gooDeleteTracking removes a parcel by its id.
func (s *Server) gooDeleteTracking(ctx context.Context, o *gooOrder, id string) error {
	var keep []any
	for _, x := range gooList(o.Meta[gooTrackingMeta]) {
		if gooStr(gooObj(x)["tracking_id"]) != id {
			keep = append(keep, x)
		}
	}
	if len(keep) == 0 {
		delete(o.Meta, gooTrackingMeta)
	} else {
		o.Meta[gooTrackingMeta] = keep
	}
	return s.gooSaveOrder(ctx, o, false)
}

// gooTrackingHTML is the tracking section of the customer's order page.
func (s *Server) gooTrackingHTML(ctx context.Context, o *gooOrder) string {
	list := s.gooTrackings(o)
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="woocommerce-order-tracking"><h2 class="woocommerce-order-tracking__title">Shipment tracking</h2><table class="woocommerce-table shop_table shop_table_responsive my_account_tracking"><thead><tr><th>Carrier</th><th>Tracking number</th><th>Shipped on</th><th></th></tr></thead><tbody>`)
	for _, t := range list {
		date, link := "", ""
		if !t.Date.IsZero() {
			date = gooEsc(s.gooEmailDate(ctx, t.Date))
		}
		if t.URL != "" {
			link = `<a class="button" href="` + gooEsc(t.URL) + `" target="_blank" rel="noopener">Track</a>`
		}
		b.WriteString(`<tr><td data-title="Carrier" translate="no">` + gooEsc(t.Carrier) + `</td><td data-title="Tracking number" translate="no">` + gooEsc(t.Number) + `</td><td data-title="Shipped on">` + date + `</td><td>` + link + `</td></tr>`)
	}
	b.WriteString(`</tbody></table></section>`)
	return b.String()
}

// gooEmailTracking is the tracking block of the customer's order e-mails (HTML and plain text).
func (s *Server) gooEmailTracking(ctx context.Context, o *gooOrder) (string, string) {
	list := s.gooTrackings(o)
	if len(list) == 0 {
		return "", ""
	}
	base := s.gooEmailPalette().Base
	h := `<h2 style="color:` + base + `;font-family:` + gooEmailFont + `;font-size:18px;font-weight:bold;line-height:130%;margin:0 0 12px;text-align:left;">` + gooET(ctx, "Shipment tracking") + `</h2>`
	p := gooPlainMsg(gooET(ctx, "Shipment tracking")) + "\n"
	for _, t := range list {
		line := gooEsc(t.Carrier) + ": <strong>" + gooEsc(t.Number) + "</strong>"
		p += t.Carrier + ": " + t.Number
		if t.URL != "" {
			line += ` &mdash; <a href="` + gooEsc(t.URL) + `" style="color:` + base + `;font-weight:normal;text-decoration:underline;">` + gooET(ctx, "Track") + `</a>`
			p += "\n" + t.URL
		}
		h += gooEmailP(line)
		p += "\n"
	}
	return h, p + "\n"
}

// gooTrackingBox is the data of the order screen's box.
type gooTrackingBox struct {
	Items    []gooTracking
	Carriers []gooCarrier
	Today    string
}

func (s *Server) gooTrackingBoxOf(o *gooOrder) gooTrackingBox {
	return gooTrackingBox{Items: s.gooTrackings(o), Carriers: s.gooCarriers(), Today: time.Now().In(s.loc()).Format("2006-01-02")}
}

// Cash on delivery fee ------------------------------------------------------------------------------------

const (
	gooCODFeeID    = "cod_fee"
	gooCODShownKey = "cod_fee_shown"
)

func init() {
	gooCartFeesHooks = append(gooCartFeesHooks, gooCODFee)
	gooCheckoutHooks = append(gooCheckoutHooks, gooCODFeeCheck)
}

// gooCODFee adds the fee of Cash on delivery while that method is chosen.
func gooCODFee(s *Server, ctx context.Context, cart *gooCart) {
	if cart.sess == nil || cart.noCODFee {
		return
	}
	chosen := cart.sess.Data.ChosenPayment
	if form := gooPayInstForm(cart.c); form != nil {
		chosen = form.Get("payment_method")
	}
	if chosen != "cod" || !gooPayCartHasGoods(cart) {
		return
	}
	if gw := s.gooGateway("cod"); gw != nil && gw.Enabled() && gw.Available(s, cart.c, cart) {
		if v := s.gooParseAmount(s.gooGatewaySetting("cod", "fee")); v != nil && *v > 0 {
			cart.AddFee(gooCODFeeID, s.gooL10nf(ctx, "Cash on delivery fee"), *v, s.gooGatewaySetting("cod", "fee_taxable") == "yes", "")
		}
	}
}

func (cart *gooCart) codFee() *gooFee {
	for _, f := range cart.Fees {
		if f.ID == gooCODFeeID {
			return f
		}
	}
	return nil
}

// onlyCODFeeLeft reports whether the calculated cart costs nothing without its cash on delivery fee: a
// gift card, a coupon or a free product paid for everything else. Gift cards are applied after the fee,
// so a total up to the fee means that they cover the rest.
func (cart *gooCart) onlyCODFeeLeft() bool {
	f := cart.codFee()
	return f != nil && cart.Total <= f.Total+f.Tax+1e-6
}

// rememberCODFeeShown notes the fee of the totals the customer sees: any calculation other than the order
// submission itself. (The Store API has no form until its checkout is posted; it shows the fee after
// PUT /checkout.)
func (cart *gooCart) rememberCODFeeShown() {
	if cart.sess == nil || !gooTotalsShown(cart) || gooPayInstForm(cart.c) != nil && cart.c.GetBool(gooStoreAPIKey) {
		return
	}
	shown := ""
	if f := cart.codFee(); f != nil {
		shown = strconv.FormatFloat(f.Amount, 'f', -1, 64)
	}
	gooRememberCODFee(cart, shown)
}

func gooRememberCODFee(cart *gooCart, v string) {
	if cart.sess.Data.Extra == nil {
		cart.sess.Data.Extra = map[string]any{}
	}
	if old, _ := cart.sess.Data.Extra[gooCODShownKey].(string); old != v {
		cart.sess.Data.Extra[gooCODShownKey] = v
		cart.sess.touch()
	}
}

// gooCODFeeCheck refuses an order whose cash on delivery fee the customer was not shown (the payment
// method changed without the totals being refreshed) and names the total; the next attempt goes through.
func gooCODFeeCheck(s *Server, ctx context.Context, cart *gooCart, o *gooOrder) error {
	if cart == nil || cart.sess == nil {
		return nil
	}
	if f := cart.codFee(); f != nil {
		v := strconv.FormatFloat(f.Amount, 'f', -1, 64)
		if shown, _ := cart.sess.Data.Extra[gooCODShownKey].(string); shown != v {
			gooRememberCODFee(cart, v)
			return errors.New(s.gooL10nf(ctx, "Cash on delivery adds a fee, so your total is now %s. Please check it and place the order again.", s.gooPricePlain(cart.Total, s.gooCurrency())))
		}
	}
	return nil
}
