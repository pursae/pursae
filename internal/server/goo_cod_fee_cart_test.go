package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Nothing is left to collect at the door: the cash on delivery fee must not be the only thing to pay,
// nor be taken from a gift card, however the cart came to nothing.
func TestGooCODFeeNothingToCollect(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gcKey, true)
	if err := srv.gooSetOpts(ctx, map[string]any{"cod_settings": map[string]any{"enabled": "yes", "enable_for_virtual": "yes", "fee": "7.50"}}); err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Lamp", 100, func(p *gooProduct) { p.Virtual = true })
	for _, tc := range []struct {
		name             string
		balance          float64
		total, fee, card float64
	}{
		{"no card", 0, 107.5, 7.5, 0},
		{"a card for a part", 40, 67.5, 7.5, 40},
		{"a card for all but a cent", 99.99, 7.51, 7.5, 99.99},
		{"a card for exactly the goods", 100, 0, 0, 100},
		{"a card for the goods and a part of the fee", 103, 0, 0, 100},
		{"a card for everything", 500, 0, 0, 100},
	} {
		cart := srv.gooCartFor(gxaCtx(nil, http.MethodGet, "/", nil))
		if _, err := cart.Add(ctx, p.ID, 1, 0, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		cart.sess.Data.ChosenPayment = "cod"
		if tc.balance > 0 {
			card := &gcCard{Initial: tc.balance, Recipient: "r@example.test", Sender: "Shop"}
			if err := srv.gcCreate(ctx, card, 1, "t"); err != nil {
				t.Fatal(err)
			}
			gcSetApplied(cart.sess, []string{card.Code})
		}
		for range 2 { // the page calculates more than once
			cart.Calculate()
			fee := 0.0
			for _, f := range cart.Fees {
				if f.ID == gooCODFeeID {
					fee += f.Total
				}
			}
			gooAlmost(t, tc.name+": total", cart.Total, tc.total)
			gooAlmost(t, tc.name+": fee", fee, tc.fee)
			gooAlmost(t, tc.name+": card", gcFeeOf(cart), tc.card)
			want := ""
			if tc.fee > 0 {
				want = "7.5"
			}
			if got, _ := cart.sess.Data.Extra[gooCODShownKey].(string); got != want {
				t.Errorf("%s: the fee shown is remembered as %q, want %q", tc.name, got, want)
			}
		}
	}

	// A free cart (a coupon for everything) has nothing to pay either; with tax on the fee too.
	if err := srv.gooSetOpts(ctx, map[string]any{"cod_settings": map[string]any{"enabled": "yes", "enable_for_virtual": "yes", "fee": "7.50", "fee_taxable": "yes"}}); err != nil {
		t.Fatal(err)
	}
	free := gooMakeSimple(t, srv, "Sample", 0, func(p *gooProduct) { p.Virtual = true })
	cart := srv.gooCartFor(gxaCtx(nil, http.MethodGet, "/", nil))
	if _, err := cart.Add(ctx, free.ID, 1, 0, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	cart.sess.Data.ChosenPayment = "cod"
	cart.Calculate()
	if cart.Total != 0 || len(cart.Fees) != 0 || cart.NeedsPayment() {
		t.Errorf("a free cart costs the cash on delivery fee: total %v, fees %+v", cart.Total, cart.Fees)
	}
}

// A shop front on the Store API gets the same rules as the checkout page: the fee is shown before the
// order, the contracts must be accepted, and the invoice fields are checked and kept.
func TestGooStoreAPICheckoutTR(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"default_country": "TR:TR34", gooInvoiceFieldsOption: "required",
		"cod_settings": map[string]any{"enabled": "yes", "enable_for_virtual": "yes", "fee": "7.50"}}); err != nil {
		t.Fatal(err)
	}
	gooExtSwitch(t, srv, gooContractsKey, true)
	st := map[string]any{}
	for k, v := range srv.gooOptMap("ext_" + gooContractsKey + "_settings") {
		st[k] = v
	}
	st["show"], st["info_text"], st["contract_text"] = "yes", "Buyer: {buyer}", "Total: {order_total}"
	if err := srv.gooSetOpts(ctx, map[string]any{"ext_" + gooContractsKey + "_settings": st}); err != nil {
		t.Fatal(err)
	}
	if !srv.gooContractsOn() {
		t.Fatal("contracts are off")
	}
	p := gooMakeSimple(t, srv, "E-kitap", 20, func(p *gooProduct) { p.Virtual = true })
	api, guest := base+"/wp-json/wc/store/v1", gooGuest()
	r := gooReq(t, guest, "GET", api+"/cart", nil, nil)
	nonce := map[string]string{"Nonce": r.Header.Get("Nonce")}
	if r = gooReq(t, guest, "POST", api+"/cart/add-item", map[string]any{"id": p.ID, "quantity": 1}, nonce); r.Code != 201 {
		t.Fatalf("add-item: %d %s", r.Code, r.Raw)
	}
	addr := func(more map[string]any) map[string]any {
		a := map[string]any{"first_name": "Ayşe", "last_name": "Yılmaz", "company": "", "address_1": "Moda Cd. 5", "address_2": "", "city": "Kadıköy", "state": "TR34",
			"postcode": "34710", "country": "TR", "email": "ayse@example.test", "phone": "05320000000"}
		for k, v := range more {
			a[k] = v
		}
		return a
	}
	good := addr(map[string]any{"invoice_type": "company", "company": "Kahve Ltd.", "tax_office": "Kadıköy", "tax_number": "4840847211"})
	post := func(billing map[string]any, accepted bool) gooResp {
		return gooReq(t, guest, "POST", api+"/checkout", map[string]any{"billing_address": billing, "payment_method": "cod",
			"extensions": map[string]any{gooContractsKey: map[string]any{"accepted": accepted}}}, nonce)
	}

	// The first submission names the fee that was not shown.
	if r = post(good, true); r.Code != 400 || !strings.Contains(r.Raw, "27.50") {
		t.Fatalf("a fee the customer never saw: %d %s", r.Code, r.Raw)
	}
	if r = post(good, false); r.Code != 400 {
		t.Fatalf("contracts not accepted: %d %s", r.Code, r.Raw)
	}
	if r = post(addr(nil), true); r.Code != 400 || !strings.Contains(r.Raw, "identity number") {
		t.Fatalf("a required identity number is missing: %d %s", r.Code, r.Raw)
	}
	if r = post(addr(map[string]any{"identity_number": "10000000145"}), true); r.Code != 400 {
		t.Fatalf("a wrong identity number: %d %s", r.Code, r.Raw)
	}

	// PUT /checkout: the texts and the draft carry what the customer typed.
	r = gooReq(t, guest, "PUT", api+"/checkout", map[string]any{"billing_address": good, "payment_method": "cod"}, nonce)
	if r.Code != 200 || !strings.Contains(r.Raw, "27.50") {
		t.Fatalf("PUT checkout: %d %s", r.Code, r.Raw)
	}
	if !strings.Contains(r.Raw, "4840847211") {
		t.Errorf("the pre-information text lacks the invoice data the customer sent: %s", r.Raw)
	}

	if r = post(good, true); r.Code != 200 {
		t.Fatalf("checkout: %d %s", r.Code, r.Raw)
	}
	o, err := srv.gooGetOrder(ctx, int64(gooJ(r.Body, "order_id").(float64)))
	if err != nil {
		t.Fatal(err)
	}
	gooAlmost(t, "order total", o.Total, 27.5)
	if len(o.ItemsOf("fee")) != 1 || o.PaymentMethod != "cod" {
		t.Errorf("fee lines %d, method %s", len(o.ItemsOf("fee")), o.PaymentMethod)
	}
	if o.MetaString("_billing_tax_number") != "4840847211" || o.MetaString("_billing_tax_office") != "Kadıköy" || o.MetaString("_billing_invoice_type") != "company" {
		t.Errorf("invoice data of the order: %v", o.Meta)
	}
	docs, _, at := gooContractsOf(o)
	if at.IsZero() || len(docs) != 2 || !strings.Contains(docs[0].HTML, "4840847211") || !strings.Contains(docs[1].HTML, "27.50") {
		t.Errorf("accepted texts: %v %+v", at, docs)
	}
}
