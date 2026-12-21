package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A subscription bought on the 31st renews on the last day of shorter months and back on the 31st
// after them, and a fixed-length one is charged exactly its length (WCS wcs_add_months), not once
// more because the renewals drifted to the 28th before the end date.
func TestGsubMonthEndSchedule(t *testing.T) {
	start := time.Date(2027, 1, 31, 10, 0, 0, 0, time.UTC)
	for _, length := range []int{2, 3, 6, 12} {
		end := gxaAddPeriod(start, "month", length)
		sub := &gooSubscription{Period: "month", Interval: 1, Start: start, End: &end, Meta: map[string]any{"_renewal_day": float64(31)}}
		np := gsubStep(sub, start)
		payments := []string{start.Format("01-02")}
		for i := 0; i < 50; i++ {
			payments = append(payments, np.Format("01-02"))
			next := gsubNextAfter(sub, np, np)
			if next == nil {
				break
			}
			np = *next
		}
		if len(payments) != length {
			t.Errorf("length %d: %d payments %v", length, len(payments), payments)
		}
		if length == 6 && strings.Join(payments, " ") != "01-31 02-28 03-31 04-30 05-31 06-30" {
			t.Errorf("6 months: %v", payments)
		}
	}
	// A date the store moved by hand is the new anchor.
	sub := &gooSubscription{Period: "month", Interval: 1, Start: start, Meta: map[string]any{"_renewal_day": float64(31)}}
	if got := gsubStep(sub, time.Date(2027, 3, 15, 10, 0, 0, 0, time.UTC)); got.Day() != 15 || got.Month() != 4 {
		t.Errorf("moved date: %v", got)
	}
}

// A next payment date long in the past (a migrated subscription, a site or module that was off for
// months) is charged once and then moved into the future, not once per hour for every missed period.
func TestGsubAccruedRenewalChargedOnce(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaEnableGateways(t, srv)
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "accrued@example.test")
	next := time.Now().AddDate(0, -4, 0)
	sub := &gooSubscription{CustomerID: u.ID, Status: "active", Period: "month", Interval: 1, Currency: "USD", Start: time.Now().AddDate(0, -5, 0),
		NextPayment: &next, Billing: map[string]string{"email": u.Email}, Shipping: map[string]string{}, PaymentMethod: "goo_test",
		Items: []gsubItem{{Name: "Box", Qty: 1, Price: 10, Total: 10}}, RecurringTotal: 10, Meta: map[string]any{}}
	if err := srv.gsubSave(ctx, sub); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		srv.gsubScheduler(ctx)
	}
	got, _ := srv.gsubGet(ctx, sub.ID)
	paid := 0
	for _, o := range srv.gsubRelatedOrders(ctx, got) {
		if containsStr(gooPaidStatuses, o.Status) {
			paid++
		}
	}
	if paid != 1 {
		t.Errorf("%d paid renewals for one overdue period", paid)
	}
	if got.NextPayment == nil || !got.NextPayment.After(time.Now()) || got.NextPayment.After(time.Now().AddDate(0, 1, 1)) {
		t.Errorf("next payment %v, want within the coming month", got.NextPayment)
	}

	// Created through the API with only an old start date: the first renewal is the next one ahead.
	old := time.Now().AddDate(0, -5, -3)
	m, err := srv.gsubManualCreate(ctx, gsubNew{CustomerID: u.ID, Status: "active", Period: "month", Interval: 1, Start: &old,
		PaymentMethod: "goo_test", Lines: []gsubNewLine{{ProductID: gsubTestProduct(t, srv).ID, Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if m.NextPayment == nil || !m.NextPayment.After(time.Now()) || m.NextPayment.After(time.Now().AddDate(0, 1, 1)) || m.NextPayment.Day() != old.Day() {
		t.Errorf("migrated subscription next payment %v (start %v)", m.NextPayment, old)
	}
}

// Renewal orders: a paid early renewal moves the date once (completing the shipped order later does
// not give a free period), the last period paid early ends the schedule, and completing an old renewal
// order does not reopen a subscription the customer suspended since.
func TestGsubRenewalOrderPaidOnce(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaEnableGateways(t, srv)
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "early@example.test")
	sub := gsubTestSub(t, srv, u.ID, "active")
	due := *sub.NextPayment
	o, err := srv.gsubCreateRenewal(ctx, sub, true)
	if err != nil {
		t.Fatal(err)
	}
	_ = srv.gooSetStatus(ctx, o, "processing", "", "")
	got, _ := srv.gsubGet(ctx, sub.ID)
	want := gxaAddMonths(due, 1)
	if got.NextPayment == nil || !got.NextPayment.Equal(want) {
		t.Fatalf("early renewal paid: next %v, want %v", got.NextPayment, want)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	_ = srv.gooSetStatus(ctx, o, "completed", "", "")
	if got, _ = srv.gsubGet(ctx, sub.ID); !got.NextPayment.Equal(want) {
		t.Errorf("completing the paid early renewal moved the date again: %v", got.NextPayment)
	}

	// The last period renewed early: nothing is due any more.
	last := gsubTestSub(t, srv, u.ID, "active")
	end := gxaAddMonths(*last.NextPayment, 1)
	last.End = &end
	_ = srv.gsubSave(ctx, last)
	o, _ = srv.gsubCreateRenewal(ctx, last, true)
	_ = srv.gooSetStatus(ctx, o, "processing", "", "")
	if got, _ = srv.gsubGet(ctx, last.ID); got.NextPayment != nil {
		t.Errorf("last period paid early: next payment %v", got.NextPayment)
	}

	// Paid renewal, then the customer suspends, then the store completes the order.
	susp := gsubTestSub(t, srv, u.ID, "active")
	o, _ = srv.gsubCreateRenewal(ctx, susp, false)
	_ = srv.gooSetStatus(ctx, o, "processing", "", "")
	susp, _ = srv.gsubGet(ctx, susp.ID)
	_ = srv.gsubUpdateStatus(ctx, susp, "on-hold", "Suspended by the subscriber.", "customer")
	o, _ = srv.gooGetOrder(ctx, o.ID)
	_ = srv.gooSetStatus(ctx, o, "completed", "", "")
	if got, _ = srv.gsubGet(ctx, susp.ID); got.Status != "on-hold" {
		t.Errorf("completing a paid renewal reopened a suspended subscription: %s", got.Status)
	}
}

// Withdrawing a cancellation puts the next payment back and drops the cancellation's end date.
func TestGsubPendingCancelReactivated(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "pc@example.test")
	sub := gsubTestSub(t, srv, u.ID, "active")
	due := *sub.NextPayment
	_ = srv.gsubUpdateStatus(ctx, sub, "pending-cancel", "", "")
	if sub.End == nil || sub.NextPayment != nil {
		t.Fatalf("pending-cancel: next %v end %v", sub.NextPayment, sub.End)
	}
	sub, _ = srv.gsubGet(ctx, sub.ID)
	_ = srv.gsubUpdateStatus(ctx, sub, "active", "", "")
	got, _ := srv.gsubGet(ctx, sub.ID)
	if got.Status != "active" || got.NextPayment == nil || !got.NextPayment.Equal(due) || got.End != nil {
		t.Errorf("reactivated: %s next %v (want %v) end %v", got.Status, got.NextPayment, due, got.End)
	}
}

// Cancelling while a renewal is unpaid ends the subscription now and withdraws the unpaid order.
func TestGsubCancelWithUnpaidRenewal(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaEnableGateways(t, srv)
	gxaOn(t, srv, gsubKey, true)
	gxaSetExt(t, srv, gsubKey, map[string]any{"cancel_at_period_end": true})
	u := gxaCustomer(t, srv, "unpaid@example.test")
	sub := gsubTestSub(t, srv, u.ID, "active")
	o, err := srv.gsubRunRenewal(ctx, sub) // cheque: the customer is invoiced
	if err != nil || o.Status != "pending" {
		t.Fatalf("renewal: %v %v", o, err)
	}
	view := "/my-account/view-subscription/" + itoa64(sub.ID) + "/"
	nonce := srv.nonce(gxaCtx(u, http.MethodGet, "/", nil), "gsub-"+itoa64(sub.ID))
	q := "?subscription_id=" + itoa64(sub.ID) + "&change_subscription_to=cancelled&_wpnonce=" + url.QueryEscape(nonce)
	if !gsubFrontRoute(srv, gxaCtx(u, http.MethodGet, view+q, nil), "") {
		t.Fatal("cancel not handled")
	}
	got, _ := srv.gsubGet(ctx, sub.ID)
	if got.Status != "cancelled" {
		t.Errorf("cancelled with an unpaid renewal: %s end %v", got.Status, got.End)
	}
	if o, _ = srv.gooGetOrder(ctx, o.ID); o.Status != "cancelled" {
		t.Errorf("unpaid renewal order: %s", o.Status)
	}
}

// A delayed switch payment keeps a renewal date that a renewal has moved on since checkout.
func TestGsubLateSwitchKeepsRenewedDate(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "switch@example.test")
	sub := gsubTestSub(t, srv, u.ID, "active")
	atCheckout := *sub.NextPayment
	renewed := gxaAddMonths(atCheckout, 1)
	sub.NextPayment = &renewed // a renewal ran before the switch order was paid
	_ = srv.gsubSave(ctx, sub)
	o := &gooOrder{Status: "on-hold", Type: "shop_order", Currency: "USD", CustomerID: u.ID, Billing: map[string]string{"email": u.Email}, Shipping: map[string]string{},
		Meta: map[string]any{"_subscription_switch": float64(sub.ID)},
		Items: []*gooOrderItem{{Type: "line_item", Name: "Big Box", Quantity: 1, Total: 30, Subtotal: 30, Meta: map[string]any{
			"_subscription_switch": float64(sub.ID), "_switched_subscription_item_index": float64(0), "_subscription_period": "month",
			"_subscription_interval": float64(1), "_subscription_recurring_amount": float64(30), "_subscription_recurring_line_total": float64(30),
			"_subscription_switch_next_payment": float64(atCheckout.Unix()), "_subscription_switch_from_next_payment": float64(atCheckout.Unix()),
			"_subscription_switch_end": 0.0}}}}
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}
	srv.gooSubsApplySwitch(ctx, o)
	got, _ := srv.gsubGet(ctx, sub.ID)
	if got.Items[0].Total != 30 || got.NextPayment == nil || got.NextPayment.Unix() != renewed.Unix() {
		t.Errorf("late switch: total %v next %v, want %v", got.Items[0].Total, got.NextPayment, renewed)
	}
}

// An automatic renewal whose order was created but never charged (the job was cut off) is charged on
// a later run instead of being left for the customer and put on hold.
func TestGsubInterruptedRenewalRetried(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaEnableGateways(t, srv)
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "retry@example.test")
	sub := gsubTestSub(t, srv, u.ID, "active")
	sub.PaymentMethod = "goo_test"
	_ = srv.gsubSave(ctx, sub)
	o, err := srv.gsubCreateRenewal(ctx, sub, false) // created, then the process stopped
	if err != nil {
		t.Fatal(err)
	}
	defer func(d time.Duration) { gsubRetryAfter = d }(gsubRetryAfter)
	srv.gsubScheduler(ctx)
	if o, _ = srv.gooGetOrder(ctx, o.ID); o.Status != "pending" {
		t.Fatalf("a fresh renewal order was charged again at once: %s", o.Status)
	}
	gsubRetryAfter = 0
	srv.gsubScheduler(ctx)
	if o, _ = srv.gooGetOrder(ctx, o.ID); !containsStr(gooPaidStatuses, o.Status) {
		t.Errorf("interrupted renewal not retried: %s", o.Status)
	}
	if got, _ := srv.gsubGet(ctx, sub.ID); got.Status != "active" || got.Meta["_pending_renewal"] != nil {
		t.Errorf("subscription after retry: %s %v", got.Status, got.Meta["_pending_renewal"])
	}
}

// Admin edit: "Never" removes the end date, and an on-hold subscription whose payment date has passed
// can still be edited (the unchanged date is not validated again).
func TestGsubAdminEditDates(t *testing.T) {
	base, cl, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "dates@example.test")
	sub := gsubTestSub(t, srv, u.ID, "active")
	end := time.Now().AddDate(0, 6, 0)
	sub.End = &end
	_ = srv.gsubSave(ctx, sub)
	edit := base + "/wp-admin/goocommerce?page=subscriptions&action=edit&id=" + itoa64(sub.ID)
	body := gxaAdminOK(t, cl, edit)
	form := func(kv ...string) url.Values {
		v := url.Values{"_wpnonce": {formNonce(t, body)}, "action": {"editsubscription"}, "id": {itoa64(sub.ID)},
			"next_payment": {srv.gxaInputDate(sub.NextPayment, true)}, "end": {srv.gxaInputDate(sub.End, true)}}
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}
	if code, _, loc := post(t, cl, edit, form("end_never", "1")); code != http.StatusFound || strings.Contains(loc, "goo-err") {
		t.Fatalf("end never: %d %s", code, loc)
	}
	if got, _ := srv.gsubGet(ctx, sub.ID); got.End != nil {
		t.Errorf("end date kept after Never: %v", got.End)
	}
	past := time.Now().Add(-24 * time.Hour)
	sub, _ = srv.gsubGet(ctx, sub.ID)
	sub.NextPayment, sub.Status = &past, "on-hold"
	_ = srv.gsubSave(ctx, sub)
	body = gxaAdminOK(t, cl, edit)
	if code, _, loc := post(t, cl, edit, form("billing_city", "Izmir")); code != http.StatusFound || strings.Contains(loc, "goo-err") {
		t.Fatalf("edit of an overdue on-hold subscription: %d %s", code, loc)
	}
	if got, _ := srv.gsubGet(ctx, sub.ID); got.Billing["city"] != "Izmir" {
		t.Errorf("city not saved: %v", got.Billing)
	}
}

// The renewal price and tax: product add-ons are part of the recurring price, a free trial does not
// make renewals tax-free, and a resubscription pays no sign-up fee and gets no new trial.
func TestGsubRecurringPriceAddonsTaxResubscribe(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaEnableGateways(t, srv)
	gxaOn(t, srv, gsubKey, true)
	gxaOn(t, srv, paoKey, true)
	if err := srv.gooSetOpts(ctx, map[string]any{"calc_taxes": true, "prices_include_tax": "no", "tax_based_on": "billing", "default_country": "US:TX"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooSaveTaxRate(ctx, &gooTaxRate{Country: "US", Rate: 20, Name: "Tax", Priority: 1}); err != nil {
		t.Fatal(err)
	}
	if err := srv.paoSaveGroup(ctx, &paoGroup{Name: "Size", Priority: 5, AllProducts: true, Fields: []paoAddon{
		{Name: "Size", Type: "checkbox", Options: []paoOption{{Label: "Large", Price: 50, PriceType: "flat_fee"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, trial int, fee float64) *gooProduct {
		p := gooNewProduct("subscription")
		p.Name, p.RegularPrice, p.Virtual, p.TaxStatus = name, gooFloatPtr(100), true, "taxable"
		p.Meta = map[string]any{"_subscription_period": "month", "_subscription_period_interval": float64(1), "_subscription_price": float64(100),
			"_subscription_trial_length": float64(trial), "_subscription_trial_period": "day", "_subscription_sign_up_fee": fee}
		if err := srv.gooSaveProduct(ctx, p, 1); err != nil {
			t.Fatal(err)
		}
		return p
	}
	checkout := func(email string, p *gooProduct, data map[string]any, large bool) *gooOrderItem {
		t.Helper()
		u := gxaCustomer(t, srv, email)
		c := gxaCtx(u, http.MethodGet, "/", nil)
		cart := srv.gooCartFor(c)
		cart.sess.Data.Customer.Billing = map[string]string{"country": "US", "state": "TX"}
		var form map[string][]string
		if large {
			addons := srv.paoAddonsFor(ctx, p)
			form = map[string][]string{paoFieldName(p.ID, addons[0], 0) + "[]": {"large-1"}}
		}
		if _, err := cart.Add(ctx, p.ID, 1, 0, nil, form, data); err != nil {
			t.Fatal(err)
		}
		cart.Calculate()
		_, o, errs := srv.gooProcessCheckout(c, gxaCheckoutForm(email, "goo_test"))
		if len(errs) > 0 || o == nil {
			t.Fatalf("checkout: %v", errs)
		}
		o, _ = srv.gooGetOrder(ctx, o.ID)
		return o.ItemsOf("line_item")[0]
	}
	line := checkout("trial@example.test", mk("Trial box", 7, 0), nil, true)
	if gxaFloat(line.Meta, "_subscription_recurring_line_total") != 150 || gxaFloat(line.Meta, "_subscription_recurring_line_tax") != 30 {
		t.Errorf("trial with the Large option: recurring %v tax %v, want 150 and 30", line.Meta["_subscription_recurring_line_total"], line.Meta["_subscription_recurring_line_tax"])
	}
	if line.Total != 0 {
		t.Errorf("first payment during the trial: %v", line.Total)
	}
	resub := mk("Fee box", 7, 25)
	line = checkout("resub@example.test", resub, map[string]any{"subscription_resubscribe": float64(1)}, false)
	if line.Total != 100 || gxaFloat(line.Meta, "_subscription_trial_length") != 0 || gxaFloat(line.Meta, "_subscription_sign_up_fee") != 0 {
		t.Errorf("resubscription: first payment %v trial %v fee %v, want 100 with no trial or fee", line.Total, line.Meta["_subscription_trial_length"], line.Meta["_subscription_sign_up_fee"])
	}
}
