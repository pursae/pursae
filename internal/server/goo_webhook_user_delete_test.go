package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// gooWebhookInsertStatus stores a webhook with the given status and owner and returns its id.
func gooWebhookInsertStatus(t *testing.T, srv *Server, name, status, topic, url string, owner int64) int64 {
	t.Helper()
	var id int64
	if err := srv.store.Pool.QueryRow(context.Background(), `INSERT INTO goo_webhooks (name, status, topic, delivery_url, secret, user_id)
		VALUES ($1, $2, $3, $4, 's', $5) RETURNING id`, name, status, topic, url, owner).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Deleting a user disables the active webhooks it owns in the same transaction, so the admin list and
// the delivery set show the outcome of the deletion at once. A paused row keeps the status the admin
// chose, and a row owned by another user keeps its status. A row with no owner (user_id 0) is refused
// by the delivery check and disabled; the deletion does not remove it. No row and no delivery-log
// entry is removed, and the next event of the topic reaches no endpoint of the deleted owner.
func TestGooWebhookDeleteUserDisablesOwnedRows(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	base, c, srv := gooSite(t)
	ctx := context.Background()
	var owned, others atomic.Int32
	ownedHook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { owned.Add(1) }))
	defer ownedHook.Close()
	otherHook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { others.Add(1) }))
	defer otherHook.Close()

	owner := asCreateUser(t, srv, "delete-owner", "shop_manager", asStrongPass)
	bystander := asCreateUser(t, srv, "delete-bystander", "shop_manager", asStrongPass)
	activeID := gooWebhookInsertStatus(t, srv, "Owned", "active", "order.created", ownedHook.URL, owner)
	pausedID := gooWebhookInsertStatus(t, srv, "Paused", "paused", "order.created", ownedHook.URL, owner)
	bystanderID := gooWebhookInsertStatus(t, srv, "Bystander", "active", "order.created", otherHook.URL, bystander)
	ownerlessID := gooWebhookInsertStatus(t, srv, "Ownerless", "active", "order.created", otherHook.URL, 0)
	if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO goo_webhook_deliveries (webhook_id, topic, url, status_code, success)
		VALUES ($1, 'order.created', $2, 200, true)`, activeID, ownedHook.URL); err != nil {
		t.Fatal(err)
	}
	hooksBefore := asCount(t, `SELECT count(*) FROM goo_webhooks`)

	// The owned row delivers while its owner exists.
	p := gooMakeSimple(t, srv, "Delete owner product", 3, nil)
	order := func() {
		t.Helper()
		if o := gooAdminAPI(t, base, c)("POST", "/orders", map[string]any{"billing": gooTestAddress,
			"line_items": []any{map[string]any{"product_id": p.ID, "quantity": 1}}}); o.Code != http.StatusCreated {
			t.Fatalf("create order: %d %s", o.Code, o.Raw)
		}
		gooWebhookWG.Wait()
	}
	order()
	if got := owned.Load(); got != 1 {
		t.Fatalf("requests before the deletion: %d, want 1", got)
	}
	if got := others.Load(); got != 1 {
		t.Fatalf("requests of the other rows before the deletion: %d, want 1", got)
	}
	gooWebhookAssertRow(t, srv, ownerlessID, "disabled", 0)

	deliveriesBefore := asCount(t, `SELECT count(*) FROM goo_webhook_deliveries`)
	if err := srv.store.DeleteUser(ctx, owner, 0); err != nil {
		t.Fatal(err)
	}
	gooWebhookAssertRow(t, srv, activeID, "disabled", 0)
	gooWebhookAssertRow(t, srv, pausedID, "paused", 0)
	gooWebhookAssertRow(t, srv, bystanderID, "active", 0)
	gooWebhookAssertRow(t, srv, ownerlessID, "disabled", 0)
	if got := asCount(t, `SELECT count(*) FROM goo_webhooks`); got != hooksBefore {
		t.Errorf("webhook rows after the deletion: %d, want %d", got, hooksBefore)
	}
	if got := asCount(t, `SELECT count(*) FROM goo_webhook_deliveries`); got != deliveriesBefore {
		t.Errorf("delivery-log entries after the deletion: %d, want %d", got, deliveriesBefore)
	}
	if got := asCount(t, `SELECT count(*) FROM goo_webhook_deliveries WHERE webhook_id = $1`, activeID); got != 2 {
		t.Errorf("delivery log of the deleted owner's webhook: %d entries, want 2 (one stored, one delivered before the deletion)", got)
	}

	// The next event of the topic leaves the deleted owner's endpoint alone: its row is not selected
	// again, so no delivery and no delivery-log entry is added; the other rows still deliver.
	order()
	if got := owned.Load(); got != 1 {
		t.Errorf("requests after the deletion: %d, want 1", got)
	}
	if got := others.Load(); got != 2 {
		t.Errorf("requests of the other rows after the deletion: %d, want 2", got)
	}
	if got := asCount(t, `SELECT count(*) FROM goo_webhook_deliveries WHERE webhook_id = $1`, activeID); got != 2 {
		t.Errorf("delivery log of the deleted owner's webhook after an event: %d entries, want 2", got)
	}
	if got := asCount(t, `SELECT count(*) FROM goo_webhook_deliveries WHERE webhook_id = $1`, pausedID); got != 0 {
		t.Errorf("delivery log of the paused webhook: %d entries, want 0", got)
	}
}

// Deleting a user whose webhook the admin paused keeps the chosen status: only active rows of the
// deleted owner are disabled.
func TestGooWebhookDeleteUserKeepsPausedRow(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	owner := asCreateUser(t, srv, "paused-owner", "shop_manager", asStrongPass)
	pausedID := gooWebhookInsertStatus(t, srv, "Paused", "paused", "order.created", "https://example.test/hook", owner)
	activeID := gooWebhookInsertStatus(t, srv, "Owned", "active", "product.updated", "https://example.test/hook", owner)
	if err := srv.store.DeleteUser(ctx, owner, 0); err != nil {
		t.Fatal(err)
	}
	gooWebhookAssertRow(t, srv, pausedID, "paused", 0)
	gooWebhookAssertRow(t, srv, activeID, "disabled", 0)
	var n int
	if err := srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_webhooks WHERE user_id = $1`, owner).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("webhook rows of the deleted user: %d, want 2", n)
	}
}
