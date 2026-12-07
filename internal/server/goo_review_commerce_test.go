package server

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/store"
)

// Minor units refuse amounts that int64 would wrap or float64 cannot carry exactly.
func TestGooPayMinorChecked(t *testing.T) {
	if v, ok := gooPayMinorChecked(12.34, "USD"); !ok || v != 1234 {
		t.Errorf("12.34 USD = %d %v", v, ok)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e18, -1e18} {
		if _, ok := gooPayMinorChecked(bad, "USD"); ok {
			t.Errorf("%v accepted", bad)
		}
	}
	if _, ok := gooStripeAmountChecked(1e18, "usd"); ok {
		t.Error("Stripe amount 1e18 accepted")
	}
	if v, ok := gooStripeAmountChecked(1.234, "kwd"); !ok || v != 1230 {
		t.Errorf("1.234 KWD = %d %v", v, ok)
	}
	// A basket whose lines overflow the exact range falls back to the single order line.
	o := &gooOrder{ID: 7, Currency: "USD", Items: []*gooOrderItem{
		{Type: "fee", Name: "a", Total: 4e13}, {Type: "fee", Name: "b", Total: 4e13}, {Type: "fee", Name: "c", Total: 4e13}}}
	items := (&Server{}).gooPayItems(context.Background(), o, 1)
	if len(items) != 1 || items[0].UnitPrice != 1 {
		t.Errorf("overflowing basket not collapsed: %+v", items)
	}
}

// An order total above gooMaxOrderTotal is refused before it becomes an order.
func TestGooCheckOrderLinesTotalCap(t *testing.T) {
	_, _, srv := gooSite(t)
	if err := srv.gooCheckOrderLines(&gooCart{Total: gooMaxOrderTotal * 2}); err == nil {
		t.Error("an order total above the cap was accepted")
	}
	if err := srv.gooCheckOrderLines(&gooCart{Total: 100}); err != nil {
		t.Errorf("a normal total refused: %v", err)
	}
}

// [product_page] of itself, or A → B → A, stops at the depth guard instead of recursing for ever.
func TestGooProductPageRecursionBounded(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	a := gooMakeSimple(t, srv, "Loop Alpha", 10, nil)
	b := gooMakeSimple(t, srv, "Loop Beta", 10, nil)
	a.Post.Content = `[product_page id="` + itoa64(a.ID) + `"] [product_page id="` + itoa64(b.ID) + `"]`
	b.Post.Content = `[product_page id="` + itoa64(a.ID) + `"]`
	for _, p := range []*gooProduct{a, b} {
		if err := srv.gooSaveProduct(ctx, p, 1); err != nil {
			t.Fatal(err)
		}
	}
	out := srv.gooShortcodes(gooTestCtx(), `[product_page id="`+itoa64(a.ID)+`"]`)
	if !strings.Contains(out, "Loop Alpha") {
		t.Fatalf("the product page is missing: %.300s", out)
	}
	if n := strings.Count(out, `class="single-product"`); n > 40 {
		t.Errorf("nesting not bounded: %d product pages", n)
	}
}

// [add_to_cart_url] gives no link for a draft or hidden product, as [add_to_cart].
func TestGooAddToCartURLPublicOnly(t *testing.T) {
	_, _, srv := gooSite(t)
	pub := gooMakeSimple(t, srv, "Public Cup", 5, nil)
	draft := gooMakeSimple(t, srv, "Draft Cup", 5, func(p *gooProduct) { p.Status = "draft" })
	if out := srv.gooShortcodes(gooTestCtx(), `[add_to_cart_url id="`+itoa64(pub.ID)+`"]`); !strings.Contains(out, "add-to-cart="+itoa64(pub.ID)) {
		t.Errorf("published product: %q", out)
	}
	if out := srv.gooShortcodes(gooTestCtx(), `[add_to_cart_url id="`+itoa64(draft.ID)+`"]`); strings.Contains(out, "add-to-cart=") {
		t.Errorf("draft product got a link: %q", out)
	}
}

// Tax rates are saved only within 0…1000; coupons only with a non-negative amount.
func TestGooTaxRateAndCouponAmountValidated(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	for _, bad := range []float64{-100, -1, 1000.5, math.NaN(), math.Inf(1)} {
		if err := srv.gooSaveTaxRate(ctx, &gooTaxRate{Rate: bad, Name: "Bad"}); err == nil {
			t.Errorf("tax rate %v saved", bad)
		}
	}
	if err := srv.gooSaveTaxRate(ctx, &gooTaxRate{Rate: 20, Name: "VAT"}); err != nil {
		t.Errorf("tax rate 20: %v", err)
	}
	if err := srv.gooSaveCoupon(ctx, &gooCoupon{Code: "minus", DiscountType: "fixed_cart", Amount: -5}); err == nil {
		t.Error("negative coupon amount saved")
	}
	if err := srv.gooSaveCoupon(ctx, &gooCoupon{Code: "plus", DiscountType: "fixed_cart", Amount: 5}); err != nil {
		t.Errorf("coupon 5: %v", err)
	}
}

// The invoice route answers a missing order like a wrong key, and a registered customer's invoice
// is not served to someone holding only the key.
func TestGooPDFRouteAccess(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gooExtSwitch(t, srv, gooPDFKey, true)
	o := gooPDFTestOrder(t, srv, 1, 10)
	c, rec := gooXCRequest("GET", "/?goo-pdf=invoice&order_id=99999999&key=nope", nil, nil, nil)
	if gooXCRoute(srv, c); rec.Code != http.StatusForbidden {
		t.Errorf("missing order: %d", rec.Code)
	}
	owned := gooPDFTestOrder(t, srv, 1, 12)
	owned.CustomerID = 5
	_ = srv.gooSaveOrder(ctx, owned, false)
	c, rec = gooXCRequest("GET", "/?goo-pdf=invoice&order_id="+itoa64(owned.ID)+"&key="+owned.OrderKey, nil, nil, nil)
	if gooXCRoute(srv, c); rec.Code != http.StatusForbidden {
		t.Errorf("registered customer's invoice by key while logged out: %d", rec.Code)
	}
	c, rec = gooXCRequest("GET", "/?goo-pdf=invoice&order_id="+itoa64(owned.ID)+"&key="+owned.OrderKey, nil, nil, &store.User{ID: 6})
	if gooXCRoute(srv, c); rec.Code != http.StatusForbidden {
		t.Errorf("registered customer's invoice by key for another account: %d", rec.Code)
	}
	c, rec = gooXCRequest("GET", "/?goo-pdf=invoice&order_id="+itoa64(o.ID)+"&key="+o.OrderKey, nil, nil, nil)
	if gooXCRoute(srv, c); rec.Code != http.StatusOK {
		t.Errorf("guest order by key: %d", rec.Code)
	}
}

// Consent required with Pursae Cookie off: no server-side event goes anywhere (fail closed), and
// an order keeps no visitor snapshot without a consented platform.
func TestPixelServerSideFailsClosedWithoutConsentManager(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.pixelActivate(ctx); err != nil {
		t.Fatal(err)
	}
	st := srv.pixelLoad()
	st.Platforms["meta"] = pixelPlatformCfg{Enabled: true, IDs: []string{"123456789012345"}, Token: "T", ServerSide: true}
	st.RequireConsent = true
	if err := srv.pixelSave(ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{gooikeSetting: false}); err != nil {
		t.Fatal(err)
	}
	st = srv.pixelLoad()
	ready := st.serverReady()
	if len(ready) == 0 {
		t.Fatal("setup: no server-side platform")
	}
	if got := srv.pixelAllowed(gooTestCtx(), &st, ready); len(got) != 0 {
		t.Errorf("platforms allowed without a consent manager: %v", got)
	}
	if srv.pixelPendingAny(&gooOrder{Meta: map[string]any{}}, map[string]bool{}) {
		t.Error("a purchase is pending without a consent manager")
	}
	o := &gooOrder{Meta: map[string]any{}}
	srv.pixelOrderCreated(gooTestCtx(), o)
	if _, ok := o.Meta[pixelOrderMeta]; ok {
		t.Error("the visitor snapshot was kept without consent")
	}
	// Control: consent not required, the platform is a target.
	st.RequireConsent = false
	if got := srv.pixelAllowed(gooTestCtx(), &st, ready); len(got) == 0 {
		t.Error("no platform allowed with consent not required")
	}
}
