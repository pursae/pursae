package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func gooStripeTestOrder(t *testing.T, srv *Server, uid int64, meta map[string]any) *gooOrder {
	t.Helper()
	if meta == nil {
		meta = map[string]any{}
	}
	o := &gooOrder{Status: "pending", Type: "shop_order", Currency: "USD", CustomerID: uid, PaymentMethod: gooStripeID, Total: 10,
		Billing: map[string]string{}, Shipping: map[string]string{}, Meta: meta,
		Items: []*gooOrderItem{{Type: "line_item", Name: "Box", Quantity: 1, Total: 10, Subtotal: 10, Meta: map[string]any{}}}}
	if err := srv.gooSaveOrder(context.Background(), o, true); err != nil {
		t.Fatal(err)
	}
	return o
}

func gooStripeTestIntent(o *gooOrder, id string) map[string]any {
	return map[string]any{"id": id, "status": "succeeded", "amount": float64(1000), "amount_received": float64(1000), "currency": "usd",
		"metadata": map[string]any{"order_id": itoa64(o.ID), "order_key": o.OrderKey}}
}

func gooStripeTestNotes(t *testing.T, srv *Server, id int64, part string) int {
	t.Helper()
	var n int
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT count(*) FROM goo_order_notes WHERE order_id = $1 AND content LIKE $2`, id, "%"+part+"%").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A payment is applied once: seen again after the order went on hold for a dispute, it changes nothing.
// A second payment of a paid order is noted once, and its refund does not refund the order.
func TestGooStripeAppliesAPaymentOnce(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	newGooFakeStripe(t)
	gooStripeEnable(t, srv)
	o := gooStripeTestOrder(t, srv, 0, nil)
	load := func() *gooOrder {
		t.Helper()
		got, err := srv.gooGetOrder(ctx, o.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first, second := gooStripeTestIntent(o, "pi_first"), gooStripeTestIntent(o, "pi_second")
	if err := srv.gooStripeApplyIntent(ctx, load(), first); err != nil {
		t.Fatal(err)
	}
	if got := load(); !got.IsPaid() {
		t.Fatalf("control: %s", got.Status)
	}
	for range 2 {
		if err := srv.gooStripeApplyIntent(ctx, load(), second); err != nil {
			t.Fatal(err)
		}
	}
	if n := gooStripeTestNotes(t, srv, o.ID, "second Stripe payment"); n != 1 {
		t.Errorf("%d notes about the second payment, want 1", n)
	}
	refund := map[string]any{"id": "ch_2", "payment_intent": "pi_second", "amount_refunded": float64(1000), "metadata": second["metadata"]}
	for range 2 {
		if err := srv.gooStripeEvent(ctx, "charge.refunded", refund); err != nil {
			t.Fatal(err)
		}
	}
	if got := load(); !got.IsPaid() || srv.gooTotalRefunded(ctx, o.ID) != 0 || gooStripeTestNotes(t, srv, o.ID, "pi_second, which is not") != 1 {
		t.Errorf("refund of the second payment: status %s, refunded %v", got.Status, srv.gooTotalRefunded(ctx, o.ID))
	}
	if err := srv.gooStripeEvent(ctx, "charge.dispute.created", map[string]any{"payment_intent": "pi_first", "reason": "fraudulent"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooStripeApplyIntent(ctx, load(), first); err != nil {
		t.Fatal(err)
	}
	if got := load(); got.Status != "on-hold" {
		t.Errorf("disputed order after its payment was seen again: %s", got.Status)
	}
	// Disputed before the order was marked paid.
	o = gooStripeTestOrder(t, srv, 0, nil)
	pi := gooStripeTestIntent(o, "pi_third")
	pi["latest_charge"] = map[string]any{"id": "ch_3", "disputed": true}
	if err := srv.gooStripeApplyIntent(ctx, load(), pi); err != nil {
		t.Fatal(err)
	}
	if got := load(); got.Status != "on-hold" {
		t.Errorf("order paid with a disputed charge: %s", got.Status)
	}
}

// Paying one order with a saved card several times at once charges once; a decline allows a new attempt.
func TestGooStripeSavedCardChargesOnce(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	fake := newGooFakeStripe(t)
	gooStripeEnable(t, srv)
	u := gxaCustomer(t, srv, "saved-card@example.test")
	if err := srv.gooSetUserMeta(ctx, u.ID, map[string]any{"_goo_stripe_customer_id_test": "cus_fake"}); err != nil {
		t.Fatal(err)
	}
	pay := func(o *gooOrder, card string) (gooPaymentResult, error) {
		var id int64
		for _, tok := range srv.gooUserTokens(ctx, u.ID, gooStripeID) {
			if tok.Token == card {
				id = tok.ID
			}
		}
		cur, err := srv.gooGetOrder(ctx, o.ID)
		if err != nil {
			return gooPaymentResult{}, err
		}
		c, _ := gooXCRequest(http.MethodPost, "/checkout/order-pay/", map[string][]string{"wc-goo_stripe-payment-token": {itoa64(id)}}, nil, u)
		return (gooStripeGateway{}).ProcessPayment(srv, c, cur)
	}
	for _, card := range []string{"pm_card", "pm_decline"} {
		srv.gooStripeSaveCard(ctx, u.ID, "cus_fake", card, map[string]any{"card": map[string]any{"brand": "visa", "last4": "4242"}})
	}
	o := gooStripeTestOrder(t, srv, u.ID, nil)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, err := pay(o, "pm_card"); err != nil || res.Result != "success" {
				t.Errorf("pay: %+v %v", res, err)
			}
		}()
	}
	wg.Wait()
	call := fake.last("/v1/payment_intents")
	if n := fake.count("/v1/payment_intents"); n != 1 || call.Idem == "" {
		t.Fatalf("%d charges, key %q", n, call.Idem)
	}
	// Two declines are two attempts; then another card pays.
	o = gooStripeTestOrder(t, srv, u.ID, nil)
	keys := map[string]bool{}
	for range 2 {
		if _, err := pay(o, "pm_decline"); err == nil {
			t.Fatal("a declined card paid")
		}
		keys[fake.last("/v1/payment_intents").Idem] = true
	}
	if len(keys) != 2 {
		t.Errorf("declined attempts share a key: %v", keys)
	}
	if _, err := pay(o, "pm_card"); err != nil {
		t.Fatal(err)
	}
	// No answer: the retry carries the same key.
	o = gooStripeTestOrder(t, srv, u.ID, nil)
	api := gooStripeAPIBase
	gooStripeAPIBase = "http://127.0.0.1:1"
	_, err := pay(o, "pm_card")
	gooStripeAPIBase = api
	if err == nil {
		t.Fatal("paid with Stripe unreachable")
	}
	if got, _ := srv.gooGetOrder(ctx, o.ID); gxaInt(got.Meta, "_stripe_charge_attempt") != 0 {
		t.Error("a lost answer counted as an attempt")
	}
	if _, err := pay(o, "pm_card"); err != nil || !strings.HasPrefix(fake.last("/v1/payment_intents").Idem, "goo-pay-"+itoa64(o.ID)+"-0-") {
		t.Errorf("retry: %v, key %q", err, fake.last("/v1/payment_intents").Idem)
	}
}

// An early renewal adds one period, however often its order becomes paid.
func TestGsubEarlyRenewalAddsOnePeriod(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "early@example.test")
	sub := gsubTestSub(t, srv, u.ID, "active")
	next := time.Now().Add(240 * time.Hour).Truncate(time.Second)
	sub.NextPayment = &next
	if err := srv.gsubSave(ctx, sub); err != nil {
		t.Fatal(err)
	}
	want := gxaAddPeriod(next, sub.Period, sub.Interval)
	o := gooStripeTestOrder(t, srv, u.ID, map[string]any{"_subscription_renewal": float64(sub.ID), "_subscription_renewal_early": true})
	for _, st := range []string{"processing", "completed", "on-hold", "processing"} {
		if err := srv.gooSetStatus(ctx, o, st, "", "admin"); err != nil {
			t.Fatal(err)
		}
		if got, _ := srv.gsubGet(ctx, sub.ID); got.NextPayment == nil || !got.NextPayment.Equal(want) {
			t.Fatalf("next payment after %s: %v, want %v", st, got.NextPayment, want)
		}
	}
}
