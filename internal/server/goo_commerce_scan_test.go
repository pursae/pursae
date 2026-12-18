package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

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
