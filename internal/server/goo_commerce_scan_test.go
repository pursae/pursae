package server

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/pay"
)

// Regression tests of the 2026-12-17 commerce scan (payments, coupons, stock, tax, reports).

// gooScanNotes counts the order's notes that contain text.
func gooScanNotes(t *testing.T, srv *Server, orderID int64, text string) int {
	t.Helper()
	notes, err := srv.gooOrderNotes(context.Background(), orderID, false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range notes {
		if strings.Contains(x.Content, text) {
			n++
		}
	}
	return n
}

// A Stripe return whose browser went away (its GET context is cancelled) still completes the order
// and reduces its stock; a status change started on a cancelled context runs to its end.
func TestGooStripeReturnClosedTab(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	fake := newGooFakeStripe(t)
	gooStripeEnable(t, srv)
	p := gooMakeSimple(t, srv, "Closed Tab Lamp", 20, func(p *gooProduct) {
		p.Virtual, p.ManageStock, p.StockQuantity = true, true, gooIntPtr(10)
	})
	c := gooTestCtx()
	if _, err := srv.gooCartFor(c).Add(ctx, p.ID, 1, 0, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	form := map[string][]string{}
	for k, v := range gxCheckoutForm {
		form[k] = v
	}
	form["payment_method"] = []string{gooStripeID}
	res, o, errs := srv.gooProcessCheckout(c, form)
	if len(errs) > 0 || o == nil || res == nil || res.Result != "success" {
		t.Fatalf("checkout: %v %+v", errs, res)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	sid := gxaStr(o.Meta, "_stripe_session_id")
	fake.succeed(gxaStr(fake.sessions[sid], "payment_intent"), false)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	rc, _ := gin.CreateTestContext(httptest.NewRecorder())
	rc.Request = httptest.NewRequest(http.MethodGet, "/wc-api/goo_stripe/?order_id="+itoa64(o.ID)+"&key="+url.QueryEscape(o.OrderKey)+"&session_id="+sid, nil).WithContext(cancelled)
	srv.gooStripeReturn(rc)
	o, _ = srv.gooGetOrder(ctx, o.ID)
	if !o.IsPaid() || !o.StockReduced {
		t.Fatalf("after a return with a closed tab: status %s, stock reduced %v", o.Status, o.StockReduced)
	}
	if got, _ := srv.gooGetProduct(ctx, p.ID); got.StockQuantity == nil || *got.StockQuantity != 9 {
		t.Fatalf("stock after the return: %v", got.StockQuantity)
	}
}

// Two submits of the Pay for order form with a saved card charge the card once; a second Stripe
// payment that does reach a paid order is noted once.
func TestGooStripePayOrderDoubleSubmit(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	fake := newGooFakeStripe(t)
	gooStripeEnable(t, srv)
	u := gxaCustomer(t, srv, "double-click@example.test")
	tok := &gooPaymentToken{UserID: u.ID, GatewayID: gooStripeID, Token: "pm_card", CustomerRef: "cus_fake", Mode: gooStripeGateway{}.TokenMode(srv),
		Brand: "visa", Last4: "4242", ExpMonth: 4, ExpYear: 2030}
	if err := srv.gooSaveToken(ctx, tok); err != nil {
		t.Fatal(err)
	}
	tok = srv.gooUserTokens(ctx, u.ID, gooStripeID)[0]
	p := gooMakeSimple(t, srv, "Double Lamp", 10, func(p *gooProduct) { p.Virtual = true })
	o := &gooOrder{Status: "pending", Type: "shop_order", Currency: "USD", CustomerID: u.ID, PaymentMethod: gooStripeID, Total: 10,
		Billing: map[string]string{"email": u.Email, "first_name": "Ada", "last_name": "Lovelace", "country": "US"}, Shipping: map[string]string{}, Meta: map[string]any{},
		Items: []*gooOrderItem{{Type: "line_item", Name: p.Name, ProductID: p.ID, Quantity: 1, Total: 10, Subtotal: 10, Meta: map[string]any{}}}}
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}
	submit := func() {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(ctxUser, u)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		nonce := srv.nonce(c, "woocommerce-pay")
		form := url.Values{"order_id": {itoa64(o.ID)}, "key": {o.OrderKey}, "woocommerce-pay-nonce": {nonce}, "payment_method": {gooStripeID},
			"wc-goo_stripe-payment-token": {itoa64(tok.ID)}}
		c.Request = httptest.NewRequest(http.MethodPost, gooPayPath(t, srv, o), strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		srv.gooPayPost(c)
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); submit() }()
	}
	wg.Wait()
	if n := fake.count("/v1/payment_intents"); n != 1 {
		t.Fatalf("the saved card was charged %d times", n)
	}
	if call := fake.last("/v1/payment_intents"); call.Idem == "" {
		t.Error("the saved-card charge has no idempotency key")
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	if !o.IsPaid() {
		t.Fatalf("order after the double submit: %s", o.Status)
	}
	// Another PaymentIntent of the order succeeded too (a second Stripe page): noted once, the order stays as paid.
	second := map[string]any{"id": "pi_second", "status": "succeeded", "amount": float64(1000), "amount_received": float64(1000), "currency": "usd",
		"metadata": map[string]any{"order_id": itoa64(o.ID), "order_key": o.OrderKey}}
	for range 2 {
		if err := srv.gooStripeApplyIntent(ctx, o, second); err != nil {
			t.Fatal(err)
		}
	}
	if n := gooScanNotes(t, srv, o.ID, "A second Stripe payment"); n != 1 {
		t.Fatalf("second payment notes: %d", n)
	}
	if o, _ = srv.gooGetOrder(ctx, o.ID); o.TransactionID == "pi_second" {
		t.Error("the second payment replaced the order's transaction")
	}
}

// A refund the provider accepted as pending (PayPal's PENDING) is kept: recorded on the order and the
// attempt, so a retry does not send the money a second time.
func TestGooPayPendingRefundKept(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	fake, _ := gooFakePayRegister(t, srv)
	o, _ := gooFakePayCheckout(t, srv, "Pending Refund Lamp", 50)
	a := gooFakePayAttempts(t, srv, o.ID)[0]
	if code, _, _ := post(t, gooGuestClient(), base+"/wc-api/"+gooFakePayID+"/?pay=notify",
		url.Values{"ref": {a.Ref}, "sig": {"ok"}, "status": {"success"}, "amount": {"10000"}, "cur": {"USD"}}); code != http.StatusOK {
		t.Fatalf("notify: %d", code)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	fake.refundStatus = pay.StatusPending
	if _, err := srv.gooCreateRefund(ctx, o, 20, "", nil, false, true, 1); err != nil {
		t.Fatalf("pending refund: %v", err)
	}
	if got := srv.gooTotalRefunded(ctx, o.ID); got != 20 {
		t.Fatalf("refunded on the order: %v", got)
	}
	if a = gooFakePayAttempts(t, srv, o.ID)[0]; a.Refunded != 2000 {
		t.Fatalf("refunded on the attempt: %d", a.Refunded)
	}
	if gooScanNotes(t, srv, o.ID, "is processing it") != 1 {
		t.Error("no note about the refund being processed")
	}
}

// Attempts of a payment method whose keys were removed go to the end of the resolver's line.
func TestGooPayResolveSkipsUnconfigured(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gooFakePayRegister(t, srv)
	gooFakePaySettings(t, srv, map[string]any{"enabled": "yes", "testmode": "yes"}) // no keys: the provider cannot be made
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO goo_payment_attempts (order_id, gateway, ref, amount_minor, currency, test, created_at, updated_at)
		VALUES (999998, $1, $2, 100, 'USD', true, now() - interval '1 hour', now() - interval '1 hour')`, gooFakePayID, gooPayRef()); err != nil {
		t.Fatal(err)
	}
	srv.gooPayResolve(ctx)
	var stale int
	if err := srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_payment_attempts WHERE order_id = 999998 AND updated_at < now() - interval '30 minutes'`).Scan(&stale); err != nil {
		t.Fatal(err)
	}
	if stale != 0 {
		t.Fatal("an attempt that could not be asked stays at the head of the resolver's line")
	}
}

// gooScanStock is a product's stock quantity.
func gooScanStock(t *testing.T, srv *Server, id int64) int {
	t.Helper()
	p, err := srv.gooGetProduct(context.Background(), id)
	if err != nil || p.StockQuantity == nil {
		t.Fatalf("stock of %d: %v", id, err)
	}
	return *p.StockQuantity
}

// gooScanUsage is a coupon's usage count.
func gooScanUsage(t *testing.T, srv *Server, code string) int {
	t.Helper()
	cp, err := srv.gooCouponByCode(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	return cp.UsageCount
}

// Quantity changes, new lines and removed lines of an order whose stock was reduced move the stock,
// on the admin's order screen and through wc/v3 (wc_maybe_adjust_line_item_product_stock).
func TestGooOrderEditAdjustsStock(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Edited Lamp", 10, func(p *gooProduct) { p.ManageStock, p.StockQuantity = true, gooIntPtr(100) })
	o := gooTestOrder(t, srv, p, 1)
	if err := srv.gooSetStatus(ctx, o, "on-hold", "", ""); err != nil {
		t.Fatal(err)
	}
	if n := gooScanStock(t, srv, p.ID); n != 99 {
		t.Fatalf("stock after on-hold: %d", n)
	}
	line := o.ItemsOf("line_item")[0]
	page := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	f := gooOrderForm(t, gooStoreGet(t, c, page))
	f.Set("order_item_qty["+itoa64(line.ID)+"]", "5")
	f.Set("goo_do", "save")
	if _, _, loc := post(t, c, page, f); strings.Contains(loc, "goo-error") {
		t.Fatal(loc)
	}
	if n := gooScanStock(t, srv, p.ID); n != 95 {
		t.Fatalf("stock after the admin set the quantity to 5: %d", n)
	}
	v3 := gooAdminAPI(t, base, c)
	put := func(body map[string]any) {
		t.Helper()
		if r := v3("PUT", "/orders/"+itoa64(o.ID), body); r.Code != 200 {
			t.Fatalf("PUT: %d %s", r.Code, r.Raw)
		}
	}
	put(map[string]any{"line_items": []any{map[string]any{"id": line.ID, "quantity": 2}}})
	if n := gooScanStock(t, srv, p.ID); n != 98 {
		t.Fatalf("stock after wc/v3 set the quantity to 2: %d", n)
	}
	put(map[string]any{"line_items": []any{map[string]any{"product_id": p.ID, "quantity": 3}}})
	if n := gooScanStock(t, srv, p.ID); n != 95 {
		t.Fatalf("stock after wc/v3 added a line of 3: %d", n)
	}
	put(map[string]any{"line_items": []any{map[string]any{"id": line.ID, "quantity": 0}}})
	if n := gooScanStock(t, srv, p.ID); n != 97 {
		t.Fatalf("stock after wc/v3 removed the line of 2: %d", n)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	if err := srv.gooSetStatus(ctx, o, "cancelled", "", ""); err != nil {
		t.Fatal(err)
	}
	if n := gooScanStock(t, srv, p.ID); n != 100 {
		t.Fatalf("stock after the order was cancelled: %d", n)
	}
}

// A failed payment and an abandoned unpaid order give their coupon uses back; paying later counts again.
func TestGooCouponUsageReleasedUnpaid(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"hold_stock_minutes": 0}); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"failonce", "leftonce"} {
		if err := srv.gooSaveCoupon(ctx, &gooCoupon{Code: code, DiscountType: "fixed_cart", Amount: 1, UsageLimit: gooIntPtr(1)}); err != nil {
			t.Fatal(err)
		}
	}
	p := gooMakeSimple(t, srv, "Coupon Lamp", 10, nil)
	withCoupon := func(code string) *gooOrder {
		o := gooTestOrder(t, srv, p, 1)
		o.Items = append(o.Items, &gooOrderItem{Type: "coupon", Name: code, Quantity: 1, Meta: map[string]any{}})
		o.CreatedVia = "checkout"
		if err := srv.gooSaveOrder(ctx, o, true); err != nil {
			t.Fatal(err)
		}
		if err := srv.gooRecordCouponUsage(ctx, o, true, true); err != nil {
			t.Fatal(err)
		}
		return o
	}
	o := withCoupon("failonce")
	if err := srv.gooSetStatus(ctx, o, "failed", "Card declined.", ""); err != nil {
		t.Fatal(err)
	}
	if n := gooScanUsage(t, srv, "failonce"); n != 0 {
		t.Fatalf("usage after a failed payment: %d", n)
	}
	if err := srv.gooPaymentComplete(ctx, o, "txn"); err != nil {
		t.Fatal(err)
	}
	if n := gooScanUsage(t, srv, "failonce"); n != 1 {
		t.Fatalf("usage after the failed order was paid: %d", n)
	}
	left := withCoupon("leftonce")
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE goo_orders SET date_modified = now() - interval '2 hours' WHERE id = $1`, left.ID); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooHourly(ctx); err != nil {
		t.Fatal(err)
	}
	if n := gooScanUsage(t, srv, "leftonce"); n != 0 {
		t.Fatalf("usage of an abandoned unpaid order: %d", n)
	}
	if left, _ = srv.gooGetOrder(ctx, left.ID); left.Status != "pending" {
		t.Errorf("the abandoned order became %s", left.Status)
	}
}

// A coupon the admin adds to or removes from an order whose uses are counted moves its usage count,
// so a later cancellation gives back only what the order holds.
func TestGooAdminCouponEditUsage(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	for _, code := range []string{"adminx", "adminy"} {
		if err := srv.gooSaveCoupon(ctx, &gooCoupon{Code: code, DiscountType: "fixed_cart", Amount: 1, UsageLimit: gooIntPtr(5)}); err != nil {
			t.Fatal(err)
		}
	}
	p := gooMakeSimple(t, srv, "Admin Coupon Lamp", 10, nil)
	paid := func(codes ...string) *gooOrder {
		o := gooTestOrder(t, srv, p, 1)
		for _, code := range codes {
			o.Items = append(o.Items, &gooOrderItem{Type: "coupon", Name: code, Quantity: 1, Meta: map[string]any{}})
		}
		if err := srv.gooSaveOrder(ctx, o, true); err != nil {
			t.Fatal(err)
		}
		if err := srv.gooSetStatus(ctx, o, "processing", "", ""); err != nil {
			t.Fatal(err)
		}
		return o
	}
	edit := func(o *gooOrder, set func(f url.Values)) {
		t.Helper()
		page := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
		f := gooOrderForm(t, gooStoreGet(t, c, page))
		set(f)
		if _, _, loc := post(t, c, page, f); strings.Contains(loc, "goo-error") {
			t.Fatal(loc)
		}
	}
	a := paid("adminx")
	b := paid()
	edit(b, func(f url.Values) { f.Set("goo_do", "apply_coupon"); f.Set("coupon_code", "adminx") })
	if n := gooScanUsage(t, srv, "adminx"); n != 2 {
		t.Fatalf("usage after the admin added the coupon to a paid order: %d", n)
	}
	b, _ = srv.gooGetOrder(ctx, b.ID)
	if err := srv.gooSetStatus(ctx, b, "cancelled", "", ""); err != nil {
		t.Fatal(err)
	}
	if n := gooScanUsage(t, srv, "adminx"); n != 1 {
		t.Fatalf("usage after that order was cancelled (order %d still uses it): %d", a.ID, n)
	}
	y := paid("adminy")
	edit(y, func(f url.Values) { f.Set("goo_do", "remove_coupon:adminy") })
	if n := gooScanUsage(t, srv, "adminy"); n != 0 {
		t.Fatalf("usage after the admin removed the coupon: %d", n)
	}
	y, _ = srv.gooGetOrder(ctx, y.ID)
	if err := srv.gooSetStatus(ctx, y, "cancelled", "", ""); err != nil {
		t.Fatal(err)
	}
	if n := gooScanUsage(t, srv, "adminy"); n != 0 {
		t.Fatalf("usage after the order without the coupon was cancelled: %d", n)
	}
}

// Two partial refunds from copies of the order loaded before either ran restock the line once each;
// cancelling the order afterwards puts back only what is still reduced.
func TestGooRefundsFromStaleCopies(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Refund Lamp", 10, func(p *gooProduct) { p.ManageStock, p.StockQuantity = true, gooIntPtr(100) })
	o := gooTestOrder(t, srv, p, 2)
	if err := srv.gooSetStatus(ctx, o, "processing", "", ""); err != nil {
		t.Fatal(err)
	}
	a, _ := srv.gooGetOrder(ctx, o.ID)
	b, _ := srv.gooGetOrder(ctx, o.ID)
	line := a.ItemsOf("line_item")[0]
	for _, cp := range []*gooOrder{a, b} {
		if _, err := srv.gooCreateRefund(ctx, cp, 10, "", []gooRefundLine{{ItemID: line.ID, Qty: 1, Total: 10}}, true, false, 1); err != nil {
			t.Fatal(err)
		}
	}
	if n := gooScanStock(t, srv, p.ID); n != 100 {
		t.Fatalf("stock after two restocked refunds: %d", n)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	if err := srv.gooSetStatus(ctx, o, "cancelled", "", ""); err != nil {
		t.Fatal(err)
	}
	if n := gooScanStock(t, srv, p.ID); n != 100 {
		t.Fatalf("stock after the refunded order was cancelled: %d", n)
	}
}

// An order set to Refunded by hand gets a refund record for what is left (wc_order_fully_refunded).
func TestGooManualRefundedStatusRecordsRefund(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Manual Refund Lamp", 10, nil)
	o := gooTestOrder(t, srv, p, 3)
	if err := srv.gooSetStatus(ctx, o, "processing", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.gooCreateRefund(ctx, o, 5, "", nil, false, false, 1); err != nil {
		t.Fatal(err)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	if err := srv.gooSetStatus(ctx, o, "refunded", "", "admin"); err != nil {
		t.Fatal(err)
	}
	if got := srv.gooTotalRefunded(ctx, o.ID); got != o.Total {
		t.Fatalf("refunded total after the status was set by hand: %v of %v", got, o.Total)
	}
	if o, _ = srv.gooGetOrder(ctx, o.ID); o.Status != "refunded" {
		t.Fatalf("status: %s", o.Status)
	}
}

// A posted "shipping" country does not change the tax of a cart that ships nowhere, nor of a store that
// ships to the billing address only.
func TestGooTaxIgnoresUnusedShippingAddress(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gooShopSetup(t, srv)
	if err := srv.gooSetOpts(ctx, map[string]any{"calc_taxes": true, "tax_based_on": "shipping"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooSaveTaxRate(ctx, &gooTaxRate{Country: "US", Rate: 10, Name: "Tax", Priority: 1, Shipping: true}); err != nil {
		t.Fatal(err)
	}
	virtual := gooMakeSimple(t, srv, "Ebook", 100, func(p *gooProduct) { p.Virtual = true })
	box := gooMakeSimple(t, srv, "Box", 100, nil)
	buy := func(p *gooProduct) *gooOrder {
		t.Helper()
		c := gooTestCtx()
		if _, err := srv.gooCartFor(c).Add(ctx, p.ID, 1, 0, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		form := map[string][]string{}
		for k, v := range gxCheckoutForm {
			form[k] = v
		}
		form["ship_to_different_address"] = []string{"1"}
		form["shipping_first_name"], form["shipping_last_name"] = []string{"A"}, []string{"B"}
		form["shipping_country"], form["shipping_address_1"], form["shipping_city"], form["shipping_postcode"] = []string{"JP"}, []string{"1-1"}, []string{"Tokyo"}, []string{"100-0001"}
		_, o, errs := srv.gooProcessCheckout(c, form)
		if o == nil {
			t.Fatalf("checkout: %v", errs)
		}
		o, _ = srv.gooGetOrder(ctx, o.ID)
		return o
	}
	if o := buy(virtual); o.TotalTax != 10 {
		t.Fatalf("virtual cart with a posted Japanese shipping address: tax %v, total %v", o.TotalTax, o.Total)
	}
	if err := srv.gooSetOpts(ctx, map[string]any{"ship_to_destination": "billing_only"}); err != nil {
		t.Fatal(err)
	}
	if o := buy(box); o.TotalTax < 10 || o.Shipping["country"] == "JP" {
		t.Fatalf("billing-only store with a posted Japanese shipping address: tax %v, shipping to %q", o.TotalTax, o.Shipping["country"])
	}
}

// A wc/v3 update that recalculates taxes keeps the tax of a line whose product was deleted.
func TestGooV3DeletedProductKeepsTax(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	gooShopSetup(t, srv)
	if err := srv.gooSetOpts(ctx, map[string]any{"calc_taxes": true, "tax_based_on": "billing"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooSaveTaxRate(ctx, &gooTaxRate{Country: "US", Rate: 10, Name: "Tax", Priority: 1, Shipping: true}); err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Gone Lamp", 100, nil)
	v3 := gooAdminAPI(t, base, c)
	r := v3("POST", "/orders", map[string]any{"billing": gooTestAddress, "line_items": []any{map[string]any{"product_id": p.ID, "quantity": 1}}})
	if r.Code != 201 || gooJS(r.Body, "total") != "110.00" {
		t.Fatalf("create: %d %s", r.Code, r.Raw)
	}
	oid := gooInt(gooJ(r.Body, "id"))
	if _, err := srv.store.Pool.Exec(ctx, `DELETE FROM goo_products WHERE post_id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `DELETE FROM posts WHERE id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.gooGetProduct(ctx, p.ID); err == nil {
		t.Fatal("the product is still there")
	}
	r = v3("PUT", "/orders/"+itoa64(oid), map[string]any{"fee_lines": []any{map[string]any{"name": "Wrap", "total": "1.00", "tax_status": "none"}}})
	if r.Code != 200 || gooJS(r.Body, "total") != "111.00" || gooJS(r.Body, "total_tax") != "10.00" {
		t.Fatalf("after a fee on an order whose product was deleted: %d %s", r.Code, r.Raw)
	}
}

// The discount tax of a recalculated order is the items' tax difference; a taxed fee does not hide it.
func TestGooRecalculateDiscountTaxWithFee(t *testing.T) {
	_, _, srv := gooSite(t)
	o := &gooOrder{Items: []*gooOrderItem{
		{Type: "line_item", Quantity: 1, Subtotal: 100, Total: 90, SubtotalTax: 20, TotalTax: 18},
		{Type: "fee", Quantity: 1, Total: 10, TotalTax: 2},
	}}
	srv.gooRecalculate(o)
	gooAlmost(t, "discount tax", o.DiscountTax, 2)
	gooAlmost(t, "total tax", o.TotalTax, 20)
}

// Reports: a fully refunded order nets to zero (not below), the shipping tax is counted once, and the
// tax a refund gave back is not reported as collected.
func TestGooReportTotalsRefundedAndShippingTax(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	from, to := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	p := gooMakeSimple(t, srv, "Report Lamp", 100, nil)
	mk := func() *gooOrder {
		o := &gooOrder{Status: "pending", Billing: map[string]string{"email": "r@example.test"}, Shipping: map[string]string{}, Meta: map[string]any{},
			Items: []*gooOrderItem{
				{Type: "line_item", Name: p.Name, ProductID: p.ID, Quantity: 1, Subtotal: 100, Total: 100, SubtotalTax: 10, TotalTax: 10, Meta: map[string]any{}},
				{Type: "shipping", Name: "Flat", Quantity: 1, Total: 20, TotalTax: 2, Meta: map[string]any{}},
			}}
		srv.gooRecalculate(o)
		if err := srv.gooSaveOrder(ctx, o, true); err != nil {
			t.Fatal(err)
		}
		if err := srv.gooSetStatus(ctx, o, "completed", "", ""); err != nil {
			t.Fatal(err)
		}
		return o
	}
	o := mk()
	gooAlmost(t, "order total", o.Total, 132)
	tot := srv.gooTotals(ctx, from, to)
	gooAlmost(t, "net sales", tot.Net, 100)
	gooAlmost(t, "taxes", tot.Taxes(), 12)
	// A partial refund of the item with its tax: net and taxes both lose their part.
	line := o.ItemsOf("line_item")[0]
	taxKey := "1"
	if _, err := srv.gooCreateRefund(ctx, o, 55, "", []gooRefundLine{{ItemID: line.ID, Qty: 0, Total: 50, TaxTotal: map[string]float64{taxKey: 5}}}, false, false, 1); err != nil {
		t.Fatal(err)
	}
	tot = srv.gooTotals(ctx, from, to)
	gooAlmost(t, "net sales after a partial refund", tot.Net, 50)
	gooAlmost(t, "taxes after a partial refund", tot.Taxes(), 7)
	// The rest refunded: the order is refunded and nets to zero.
	if _, err := srv.gooCreateRefund(ctx, o, 77, "", nil, false, false, 1); err != nil {
		t.Fatal(err)
	}
	if o, _ = srv.gooGetOrder(ctx, o.ID); o.Status != "refunded" {
		t.Fatalf("status: %s", o.Status)
	}
	tot = srv.gooTotals(ctx, from, to)
	gooAlmost(t, "total sales of a fully refunded order", tot.Gross-tot.Refunds, 0)
	if tot.Orders != 1 {
		t.Errorf("orders: %d", tot.Orders)
	}
	byIv := srv.gooTotalsByInterval(ctx, []gooInterval{{Start: from, End: to}})
	gooAlmost(t, "interval net", byIv[0].Net, tot.Net)
	gooAlmost(t, "interval total sales", byIv[0].Gross-byIv[0].Refunds, 0)
}

// The order screen's product search finds a product past the first 500 by name.
func TestGooAdminProductSearchPast500(t *testing.T) {
	base, c, srv := gooSite(t)
	for i := range 501 {
		gooMakeSimple(t, srv, fmt.Sprintf("Aaa %04d", i), 1, nil)
	}
	z := gooMakeSimple(t, srv, "Zeytin Yağı", 5, func(p *gooProduct) { p.SKU = "ZY-1" })
	for _, term := range []string{"zeytin", "ZEYTİN", "zy-1"} {
		_, body, _ := get(t, c, base+"/wp-admin/goocommerce?page=orders&action=search_products&term="+url.QueryEscape(term))
		if !strings.Contains(body, `"`+itoa64(z.ID)+`"`) {
			t.Errorf("search %q does not find the product: %s", term, body[:min(len(body), 200)])
		}
	}
}

// Moving an order to another customer moves its download permissions; an edit that keeps the status
// delivers order.updated.
func TestGooAdminOrderEditPermissionsAndWebhook(t *testing.T) {
	gooWebhookAllowPrivate.Store(true)
	defer gooWebhookAllowPrivate.Store(false)
	base, c, srv := gooSite(t)
	ctx := context.Background()
	var mu sync.Mutex
	var topics []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		topics = append(topics, r.Header.Get("X-WC-Webhook-Topic"))
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer hook.Close()
	p := gooMakeSimple(t, srv, "Ebook", 5, func(p *gooProduct) { p.Virtual, p.Downloadable = true, true })
	o := gooTestOrder(t, srv, p, 1)
	if err := srv.gooSetStatus(ctx, o, "processing", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO goo_download_permissions (download_id, product_id, order_id, order_key, user_email, user_id)
		VALUES ('f1', $1, $2, $3, $4, 0)`, p.ID, o.ID, o.OrderKey, o.Billing["email"]); err != nil {
		t.Fatal(err)
	}
	gooWebhookWG.Wait()
	if r := gooAdminAPI(t, base, c)("POST", "/webhooks", map[string]any{"topic": "order.updated", "delivery_url": hook.URL, "secret": "s"}); r.Code != 201 {
		t.Fatalf("webhook: %d %s", r.Code, r.Raw)
	}
	u := gxaCustomer(t, srv, "right-customer@example.test")
	page := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	f := gooOrderForm(t, gooStoreGet(t, c, page))
	f.Set("customer_user", itoa64(u.ID))
	f.Set("_billing_email", u.Email)
	f.Set("goo_do", "save")
	if _, _, loc := post(t, c, page, f); strings.Contains(loc, "goo-error") {
		t.Fatal(loc)
	}
	var uid int64
	var email string
	if err := srv.store.Pool.QueryRow(ctx, `SELECT user_id, user_email FROM goo_download_permissions WHERE order_id = $1`, o.ID).Scan(&uid, &email); err != nil {
		t.Fatal(err)
	}
	if uid != u.ID || email != u.Email {
		t.Errorf("download permission after the order moved: user %d %q", uid, email)
	}
	gooWebhookWG.Wait()
	mu.Lock()
	defer mu.Unlock()
	if !containsStr(topics, "order.updated") {
		t.Errorf("no order.updated delivery after an admin edit: %v", topics)
	}
}

// The parts of one download (Range requests past the first byte) count once; with two permissions for
// the same file, the one with downloads left is used.
func TestGooDownloadRangesAndSecondPermission(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Parts", 5, func(p *gooProduct) {
		p.Downloadable, p.Virtual, p.DownloadLimit = true, true, 2
		p.Downloads = []gooDownload{{ID: "part1", Name: "file.zip", File: "https://files.example.test/file.zip"}}
	})
	line := func() *gooOrderItem {
		return &gooOrderItem{Type: "line_item", Name: "Parts", ProductID: p.ID, Quantity: 1, Subtotal: 5, Total: 5, Meta: map[string]any{}}
	}
	o := &gooOrder{Status: "completed", Currency: "USD", Total: 10, Billing: map[string]string{"email": "parts@example.test"}, Shipping: map[string]string{}, Meta: map[string]any{},
		Items: []*gooOrderItem{line(), line()}}
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}
	srv.gooGrantDownloads(ctx, o)
	u := fmt.Sprintf("%s/?download_file=%d&order=%s&email=%s&key=part1", base, p.ID, o.OrderKey, "parts@example.test")
	fetch := func(rng string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := gooGuest().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	remaining := func() []int {
		t.Helper()
		rows, err := srv.store.Pool.Query(ctx, `SELECT downloads_remaining FROM goo_download_permissions WHERE order_id = $1 ORDER BY id`, o.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []int
		for rows.Next() {
			var n int
			_ = rows.Scan(&n)
			out = append(out, n)
		}
		return out
	}
	for _, rng := range []string{"bytes=0-249", "bytes=250-499", "bytes=500-749", "bytes=750-999"} {
		if code := fetch(rng); code != http.StatusFound {
			t.Fatalf("part %s: %d", rng, code)
		}
	}
	if r := remaining(); len(r) != 2 || r[0] != 1 || r[1] != 2 {
		t.Fatalf("remaining after one download in four parts: %v", r)
	}
	for i := range 3 {
		if code := fetch(""); code != http.StatusFound {
			t.Fatalf("download %d with the second line's permission left: %d", i+2, code)
		}
	}
	if r := remaining(); r[0] != 0 || r[1] != 0 {
		t.Fatalf("remaining after both permissions were used: %v", r)
	}
	if code := fetch(""); code != http.StatusForbidden {
		t.Errorf("download past both limits: %d", code)
	}
}

// The tax rates CSV import reads a decimal comma and a semicolon-separated file, and refuses a rate it
// cannot read (with its line) instead of importing it as 0%.
func TestGooTaxImportDecimalComma(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	imp := func(csv string) (int, error) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("import_file", "rates.csv")
		_, _ = fw.Write([]byte(csv))
		_ = w.Close()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", &buf)
		c.Request.Header.Set("Content-Type", w.FormDataContentType())
		return srv.gooTaxImport(c, "")
	}
	rateOf := func(country string) float64 {
		t.Helper()
		var r float64
		if err := srv.store.Pool.QueryRow(ctx, `SELECT rate::float8 FROM goo_tax_rates WHERE country = $1`, country).Scan(&r); err != nil {
			t.Fatalf("rate of %s: %v", country, err)
		}
		return r
	}
	if n, err := imp("Country code,State code,Postcode / ZIP,City,Rate %,Tax name,Priority,Compound,Shipping,Tax class\nDE,*,*,*,\"19,0000\",MwSt,1,0,1,\n"); err != nil || n != 1 {
		t.Fatalf("comma file: %d %v", n, err)
	}
	gooAlmost(t, "DE rate", rateOf("DE"), 19)
	if n, err := imp("Country code;State code;Postcode / ZIP;City;Rate %;Tax name;Priority;Compound;Shipping;Tax class\nTR;*;*;*;20,0000;KDV;1;0;1;\n"); err != nil || n != 1 {
		t.Fatalf("semicolon file: %d %v", n, err)
	}
	gooAlmost(t, "TR rate", rateOf("TR"), 20)
	if n, err := imp("FR,*,*,*,5.5,TVA,1,0,1,\nIT,*,*,*,ventidue,IVA,1,0,1,\n"); err == nil || !strings.Contains(err.Error(), "Line 2") || n != 0 {
		t.Fatalf("unreadable rate: %d %v", n, err)
	}
	var fr int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_tax_rates WHERE country IN ('FR', 'IT')`).Scan(&fr)
	if fr != 0 {
		t.Error("a file with an unreadable rate was partly imported")
	}
}

// Store API cart items give the regular price on the same tax basis as the price.
func TestGooStoreItemRegularPriceTaxBasis(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"calc_taxes": true, "prices_include_tax": true, "tax_display_cart": "excl", "tax_based_on": "base", "default_country": "US:CA"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooSaveTaxRate(ctx, &gooTaxRate{Country: "US", Rate: 20, Name: "Tax", Priority: 1, Shipping: true}); err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Sale Lamp", 120, func(p *gooProduct) { p.SalePrice = gooFloatPtr(100) })
	c := gooTestCtx()
	cart := srv.gooCartFor(c)
	key, err := cart.Add(ctx, p.ID, 1, 0, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cart.Calculate()
	j := srv.gooStoreItemJSON(ctx, cart, cart.Item(key))
	prices, _ := j["prices"].(map[string]any)
	if prices["regular_price"] != "10000" || prices["price"] != "8333" {
		t.Fatalf("regular %v, price %v (want 10000 and 8333: both without tax)", prices["regular_price"], prices["price"])
	}
}

// Retain inactive accounts keeps customers who signed in, were active or have a running subscription
// within the period, and deletes only the ones with no activity at all.
func TestGooInactiveAccountsKeepActive(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"delete_inactive_accounts": 6}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(-2, 0, 0)
	mk := func(email string) int64 {
		t.Helper()
		u := gxaCustomer(t, srv, email)
		if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET registered_at = $2 WHERE id = $1`, u.ID, old); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	idle := mk("idle@example.test")
	login := mk("login@example.test")
	active := mk("active@example.test")
	sub := mk("subscriber@example.test")
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE users SET last_login_at = $2 WHERE id = $1`, login, time.Now().AddDate(0, -1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooSetUserMeta(ctx, active, map[string]any{"_goo_last_active": float64(time.Now().AddDate(0, -2, 0).Unix())}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO goo_subscriptions (customer_id, status, billing_period, billing_interval, recurring_total) VALUES ($1, 'active', 'year', 1, 120)`, sub); err != nil {
		t.Fatal(err)
	}
	srv.gooDeleteInactiveCustomers(ctx)
	exists := func(id int64) bool {
		var n int
		_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE id = $1`, id).Scan(&n)
		return n == 1
	}
	if exists(idle) {
		t.Error("the inactive customer was kept")
	}
	for name, id := range map[string]int64{"signed in": login, "active at checkout": active, "subscriber": sub} {
		if !exists(id) {
			t.Errorf("customer who %s was deleted", name)
		}
	}
}
