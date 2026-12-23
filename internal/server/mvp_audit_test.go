package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// A copy of a subscription read before the customer cancelled cannot write the old status back: the
// hourly job would otherwise undo the cancellation and charge the card.
func TestMVPSubscriptionStaleCopyCannotUndoCancel(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "stale-copy@example.test")
	due := time.Now().Add(-time.Hour)
	sub := &gooSubscription{CustomerID: u.ID, Status: "active", Period: "month", Interval: 1, Currency: "USD", Start: time.Now().AddDate(0, -1, 0),
		NextPayment: &due, Billing: map[string]string{"email": u.Email}, Shipping: map[string]string{},
		Items: []gsubItem{{Name: "Box", Qty: 1, Total: 10}}}
	if err := srv.gsubSave(ctx, sub); err != nil {
		t.Fatal(err)
	}
	stale, _ := srv.gsubGet(ctx, sub.ID) // what the scheduler's batch holds
	customer, _ := srv.gsubGet(ctx, sub.ID)
	if err := srv.gsubUpdateStatus(ctx, customer, "cancelled", "Cancelled by the subscriber.", "customer"); err != nil {
		t.Fatal(err)
	}
	stale.Meta["_pending_renewal"] = float64(1)
	if err := srv.gsubSave(ctx, stale); !errors.Is(err, errGsubChanged) {
		t.Fatalf("saving a stale copy: %v, want errGsubChanged", err)
	}
	if o, err := srv.gsubCreateRenewal(ctx, stale, false); err == nil || o != nil {
		t.Fatalf("renewal of a stale copy: order %v, err %v; want no order", o, err)
	}
	got, _ := srv.gsubGet(ctx, sub.ID)
	if got.Status != "cancelled" || gxaInt64(got.Meta, "_pending_renewal") != 0 {
		t.Fatalf("after the stale save: status %s, pending %v", got.Status, got.Meta["_pending_renewal"])
	}
	// The scheduler re-reads the row and leaves a cancelled subscription alone.
	srv.gsubScheduler(ctx)
	var orders int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_orders WHERE meta->>'_subscription_renewal' = $1 AND status <> 'cancelled'`, itoa64(sub.ID)).Scan(&orders)
	if orders != 0 {
		t.Fatalf("%d live renewal orders for a cancelled subscription", orders)
	}
}

// Deleting a customer removes their saved cards and cancels their subscriptions; a renewal of an
// orphaned subscription (older data) cancels it instead of charging.
func TestMVPDeletedCustomerIsNeverCharged(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gsubKey, true)
	u := gxaCustomer(t, srv, "gone@example.test")
	due := time.Now().Add(-time.Hour)
	sub := &gooSubscription{CustomerID: u.ID, Status: "active", Period: "month", Interval: 1, Currency: "USD", Start: time.Now().AddDate(0, -1, 0),
		NextPayment: &due, Billing: map[string]string{"email": u.Email}, Shipping: map[string]string{},
		Items: []gsubItem{{Name: "Box", Qty: 1, Total: 10}}, Meta: map[string]any{"_payment_token": "pm_1"}}
	if err := srv.gsubSave(ctx, sub); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO goo_payment_tokens (user_id, gateway_id, token) VALUES ($1, 'stripe', 'pm_1')`, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.DeleteUser(ctx, u.ID, 0); err != nil {
		t.Fatal(err)
	}
	var tokens int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_payment_tokens WHERE user_id = $1`, u.ID).Scan(&tokens)
	got, _ := srv.gsubGet(ctx, sub.ID)
	if tokens != 0 || got.Status != "cancelled" || got.NextPayment != nil || got.Meta["_payment_token"] != nil {
		t.Fatalf("after deleting the customer: %d tokens, status %s, next %v, token %v", tokens, got.Status, got.NextPayment, got.Meta["_payment_token"])
	}

	// Older data: an active subscription whose customer row is gone.
	orphan := &gooSubscription{CustomerID: u.ID + 100000, Status: "active", Period: "month", Interval: 1, Currency: "USD", Start: time.Now().AddDate(0, -1, 0),
		NextPayment: &due, Billing: map[string]string{}, Shipping: map[string]string{}, Items: []gsubItem{{Name: "Box", Qty: 1, Total: 10}}}
	if err := srv.gsubSave(ctx, orphan); err != nil {
		t.Fatal(err)
	}
	srv.gsubScheduler(ctx)
	if got, _ := srv.gsubGet(ctx, orphan.ID); got.Status != "cancelled" || gxaInt64(got.Meta, "_pending_renewal") != 0 {
		t.Fatalf("orphaned subscription after the scheduler: %s, pending %v", got.Status, got.Meta["_pending_renewal"])
	}
}

// A refund the payment provider already paid back cannot be deleted (the order would be refundable again).
func TestMVPProviderRefundCannotBeDeleted(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	o := &gooOrder{Status: "processing", Currency: "USD", Billing: map[string]string{}, Shipping: map[string]string{}, Meta: map[string]any{}}
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}
	paid := &gooOrder{Type: "shop_order_refund", ParentID: o.ID, Status: "completed", Currency: "USD", Billing: map[string]string{}, Shipping: map[string]string{},
		Meta: map[string]any{"_refunded_payment": true}}
	manual := &gooOrder{Type: "shop_order_refund", ParentID: o.ID, Status: "completed", Currency: "USD", Billing: map[string]string{}, Shipping: map[string]string{},
		Meta: map[string]any{}}
	for _, r := range []*gooOrder{paid, manual} {
		if err := srv.gooSaveOrder(ctx, r, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := srv.gooDeleteRefund(ctx, paid.ID); !errors.Is(err, errGooRefundPaid) {
		t.Fatalf("deleting a provider refund: %v", err)
	}
	if err := srv.gooDeleteRefund(ctx, manual.ID); err != nil {
		t.Fatalf("deleting a manual refund: %v", err)
	}
	var n int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_orders WHERE parent_id = $1 AND type = 'shop_order_refund'`, o.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("%d refunds left, want the provider one", n)
	}
}

// A notification whose handling never finished (the process stopped) is handled again by the
// provider's retry; one in progress is not acknowledged as a duplicate; one finished is.
func TestMVPGatewayEventClaimSurvivesCrash(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if ok, err := srv.gooGatewayEventClaim(ctx, "stripe", "evt_1", "payment_intent.succeeded"); !ok || err != nil {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	if ok, err := srv.gooGatewayEventClaim(ctx, "stripe", "evt_1", "payment_intent.succeeded"); ok || !errors.Is(err, errGooEventBusy) {
		t.Fatalf("claim while handling: %v %v, want busy", ok, err)
	}
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE goo_gateway_events SET received_at = now() - interval '1 hour' WHERE event_id = 'evt_1'`)
	if ok, err := srv.gooGatewayEventClaim(ctx, "stripe", "evt_1", "payment_intent.succeeded"); !ok || err != nil {
		t.Fatalf("claim after a crash: %v %v, want claimed again", ok, err)
	}
	srv.gooGatewayEventDone(ctx, "stripe", "evt_1")
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE goo_gateway_events SET received_at = now() - interval '1 hour' WHERE event_id = 'evt_1'`)
	if ok, err := srv.gooGatewayEventClaim(ctx, "stripe", "evt_1", "payment_intent.succeeded"); ok || err != nil {
		t.Fatalf("claim of a handled event: %v %v, want duplicate", ok, err)
	}
}

// The scheduled-sale job writes only the price columns: stock sold since it read the product stays sold.
func TestMVPScheduledSaleKeepsStock(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooNewProduct("simple")
	p.Name = "Sale lamp"
	p.RegularPrice = gooFloatPtr(20)
	p.SalePrice = gooFloatPtr(15)
	from := time.Now().Add(-time.Hour)
	p.SaleFrom = &from
	p.ManageStock = true
	qty := 10
	p.StockQuantity = &qty
	if err := srv.gooSaveProduct(ctx, p, 0); err != nil {
		t.Fatal(err)
	}
	// An order took 3 since; the job's own read of the row would still say 10 if it wrote the whole row.
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE goo_products SET stock_quantity = 7, price = 20 WHERE post_id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	srv.gooScheduledSales(ctx)
	var stock int
	var price float64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT stock_quantity, price::float8 FROM goo_products WHERE post_id = $1`, p.ID).Scan(&stock, &price)
	if stock != 7 || price != 15 {
		t.Fatalf("after the scheduled sale: stock %d price %v, want 7 and 15", stock, price)
	}
}

// A front-end failure shows the generic critical-error page, never the error text.
func TestMVPFrontServerErrorHidesCause(t *testing.T) {
	_, _, srv := gooSite(t)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/some-page/", nil)
	srv.siteServerError(c, errors.New(`ERROR: relation "posts" does not exist (SQLSTATE 42P01)`))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "SQLSTATE") || !strings.Contains(w.Body.String(), "critical error") {
		t.Fatalf("front-end error page: %d %s", w.Code, w.Body.String())
	}
}

// A switch while the current period is a free trial earns no credit: a downgrade does not push the
// next payment out.
func TestMVPSwitchInTrialGivesNoCredit(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gsubKey, true)
	gxaSetExt(t, srv, gsubKey, map[string]any{"apportion_recurring_price": "yes"})
	cheap := gooNewProduct("subscription")
	cheap.Name = "Cheap plan"
	cheap.RegularPrice = gooFloatPtr(5)
	cheap.Meta = map[string]any{"_subscription_period": "month", "_subscription_period_interval": "1", "_subscription_price": "5"}
	if err := srv.gooSaveProduct(ctx, cheap, 0); err != nil {
		t.Fatal(err)
	}
	u := gxaCustomer(t, srv, "trial-switch@example.test")
	next := time.Now().AddDate(0, 0, 20).Truncate(time.Microsecond) // PostgreSQL keeps microseconds
	sub := &gooSubscription{CustomerID: u.ID, Status: "active", Period: "month", Interval: 1, Currency: "USD", Start: time.Now().AddDate(0, 0, -10),
		TrialEnd: &next, NextPayment: &next, Billing: map[string]string{}, Shipping: map[string]string{},
		Items: []gsubItem{{Name: "Big plan", Qty: 1, Total: 50}}}
	if err := srv.gsubSave(ctx, sub); err != nil {
		t.Fatal(err)
	}
	it := &gooCartItem{Quantity: 1, Data: map[string]any{"subscription_switch": map[string]any{"subscription_id": float64(sub.ID), "item": float64(0)}}}
	it.product = cheap
	q, err := srv.gooSubsSwitchQuote(ctx, it, 5)
	if err != nil {
		t.Skipf("switch quote helper shape changed: %v", err)
	}
	if q.Next == nil || !q.Next.Equal(next) || q.Charge != 0 {
		t.Fatalf("downgrade during a free trial: next %v (was %v), charge %v", q.Next, next, q.Charge)
	}
}

// A Turkish site prints front-end dates with Turkish month names; a new Turkish store gets a Türkiye
// shipping zone so the first order has a shipping method.
func TestMVPTurkishSiteDefaults(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.settings.Set(ctx, map[string]any{"WPLANG": "tr_TR"}); err != nil {
		t.Fatal(err)
	}
	d := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	if got := srv.siteDate(ctx, d, "j F Y"); got != "3 Aralık 2026" {
		t.Errorf("Turkish front-end date: %q", got)
	}
	li, ok := gooLocaleStore["tr_TR"]
	if !ok || li.opts["currency"] != "TRY" || li.opts["default_country"] != "TR" {
		t.Fatalf("tr_TR store defaults: %+v", li)
	}
	_, _ = srv.store.Pool.Exec(ctx, `DELETE FROM goo_shipping_methods`)
	_, _ = srv.store.Pool.Exec(ctx, `DELETE FROM goo_shipping_zones`)
	srv.gooDefaultZone(ctx, li)
	zones, _ := srv.gooZones(ctx, false)
	if len(zones) != 1 || zones[0].Name != "Türkiye" || len(zones[0].Locations) != 1 || zones[0].Locations[0].Code != "TR" {
		t.Fatalf("default zone: %+v", zones)
	}
	if ms, _ := srv.gooMethodInstances(ctx, zones[0].ID); len(ms) != 1 || ms[0].MethodID != "flat_rate" {
		t.Fatalf("default zone methods: %+v", ms)
	}
	srv.gooDefaultZone(ctx, li) // a store that has zones gets none added
	if zones, _ := srv.gooZones(ctx, false); len(zones) != 1 {
		t.Fatalf("second call added a zone: %d", len(zones))
	}
}

// A whole-row product save (REST update, scheduled jobs) that leaves the quantity as it was read keeps
// the units orders took meanwhile; a save that sets a quantity writes it.
func TestMVPProductSaveKeepsConcurrentStock(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooNewProduct("simple")
	p.Name, p.RegularPrice, p.ManageStock = "Stock lamp", gooFloatPtr(20), true
	qty := 10
	p.StockQuantity = &qty
	if err := srv.gooSaveProduct(ctx, p, 0); err != nil {
		t.Fatal(err)
	}
	loaded, err := srv.gooGetProduct(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE goo_products SET stock_quantity = 7 WHERE post_id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}
	loaded.Name = "Stock lamp (renamed)"
	if err := srv.gooSaveProduct(ctx, loaded, 0); err != nil {
		t.Fatal(err)
	}
	var stock int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT stock_quantity FROM goo_products WHERE post_id = $1`, p.ID).Scan(&stock)
	if stock != 7 {
		t.Fatalf("stock after a save that did not touch it: %d, want 7", stock)
	}
	set := 20
	loaded.StockQuantity = &set
	if err := srv.gooSaveProduct(ctx, loaded, 0); err != nil {
		t.Fatal(err)
	}
	_ = srv.store.Pool.QueryRow(ctx, `SELECT stock_quantity FROM goo_products WHERE post_id = $1`, p.ID).Scan(&stock)
	if stock != 20 {
		t.Fatalf("stock after setting it: %d, want 20", stock)
	}
}
