package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// gooWebhookInsert stores an active webhook owned by owner and returns its id.
func gooWebhookInsert(t *testing.T, srv *Server, topic, url string, owner int64) int64 {
	t.Helper()
	var id int64
	if err := srv.store.Pool.QueryRow(context.Background(), `INSERT INTO goo_webhooks (name, status, topic, delivery_url, secret, user_id)
		VALUES ('Hook', 'active', $1, $2, 's', $3) RETURNING id`, topic, url, owner).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// gooWebhookAssertRow checks a stored webhook's status and failure count.
func gooWebhookAssertRow(t *testing.T, srv *Server, id int64, status string, failures int) {
	t.Helper()
	var gotStatus string
	var gotFailures int
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT status, failures FROM goo_webhooks WHERE id = $1`, id).Scan(&gotStatus, &gotFailures); err != nil {
		t.Fatalf("webhook %d: %v", id, err)
	}
	if gotStatus != status || gotFailures != failures {
		t.Errorf("webhook %d: status %q failures %d, want %q %d", id, gotStatus, gotFailures, status, failures)
	}
}

// gooWebhookAssertLastDelivery checks the newest delivery-log entry of a webhook: no HTTP status, the
// expected success value and an error text containing wantError.
func gooWebhookAssertLastDelivery(t *testing.T, srv *Server, id int64, wantSuccess bool, wantError string) {
	t.Helper()
	var success bool
	var errText string
	var code int
	if err := srv.store.Pool.QueryRow(context.Background(), `SELECT success, error, status_code FROM goo_webhook_deliveries
		WHERE webhook_id = $1 ORDER BY id DESC LIMIT 1`, id).Scan(&success, &errText, &code); err != nil {
		t.Fatalf("delivery log of webhook %d: %v", id, err)
	}
	if success != wantSuccess || !strings.Contains(errText, wantError) || !wantSuccess && code != 0 {
		t.Errorf("delivery log of webhook %d: success %v error %q code %d, want success %v, error containing %q, code 0 when refused",
			id, success, errText, code, wantSuccess, wantError)
	}
}

// One attempt at a webhook whose owner lost the resource capability makes no request, logs the reason
// and disables the row without counting a failed delivery.
func TestGooWebhookOwnerCheckedOnAttempt(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	base, _, srv := gooSite(t)
	ctx := context.Background()
	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer hook.Close()
	mgr := asCreateUser(t, srv, "attempt-owner", "shop_manager", asStrongPass)
	id := gooWebhookInsert(t, srv, "order.created", hook.URL, mgr)
	if err := srv.store.SetUserRoles(ctx, mgr, "editor", nil); err != nil {
		t.Fatal(err)
	}
	h := gooWebhookRow{ID: id, Topic: "order.created", URL: hook.URL, Secret: "s", UserID: mgr}
	ok, retryable, rec := srv.gooWebhookAttempt(ctx, h, base+"/", []byte("{}"), "owner-gate-1")
	if ok || retryable {
		t.Errorf("attempt: ok %v retryable %v, want false false", ok, retryable)
	}
	if hits.Load() != 0 {
		t.Errorf("requests: %d, want 0", hits.Load())
	}
	if rec.Success || !strings.Contains(rec.Error, gooWebhookOwnerRefused) {
		t.Errorf("record: success %v error %q", rec.Success, rec.Error)
	}
	gooWebhookAssertRow(t, srv, id, "disabled", 0)
	gooWebhookAssertLastDelivery(t, srv, id, false, gooWebhookOwnerRefused)
}

// A test delivery to a webhook whose owner lost the resource capability answers with the refusal
// instead of a request, through gooWebhookPing and POST /wc/v3/webhooks/{id}/ping.
func TestGooWebhookOwnerCheckedOnPing(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	base, c, srv := gooSite(t)
	ctx := context.Background()
	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer hook.Close()
	mgr := asCreateUser(t, srv, "ping-owner", "shop_manager", asStrongPass)
	id := gooWebhookInsert(t, srv, "order.created", hook.URL, mgr)
	if err := srv.store.SetUserRoles(ctx, mgr, "editor", nil); err != nil {
		t.Fatal(err)
	}
	rec, err := srv.gooWebhookPing(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Success || rec.StatusCode != 0 || !strings.Contains(rec.Error, gooWebhookOwnerRefused) {
		t.Errorf("ping record: success %v status %d error %q", rec.Success, rec.StatusCode, rec.Error)
	}
	if hits.Load() != 0 {
		t.Errorf("requests: %d, want 0", hits.Load())
	}
	gooWebhookAssertRow(t, srv, id, "disabled", 0)
	r := gooAdminAPI(t, base, c)("POST", fmt.Sprintf("/webhooks/%d/ping", id), nil)
	if r.Code != http.StatusOK || gooJ(r.Body, "success") != false || gooJS(r.Body, "error") == "" {
		t.Errorf("REST ping: %d %s", r.Code, r.Raw)
	}
}

// The capability a topic needs follows its resource: a user who keeps edit_shop_orders but lost
// manage_woocommerce keeps the order webhook and loses the action one.
func TestGooWebhookOwnerCapabilityByTopic(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	base, c, srv := gooSite(t)
	ctx := context.Background()
	var mu sync.Mutex
	hits := map[string]int{}
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Header.Get("X-WC-Webhook-ID")]++
		mu.Unlock()
	}))
	defer hook.Close()
	mgr := asCreateUser(t, srv, "topic-owner", "shop_manager", asStrongPass)
	if err := srv.store.SetUserCapExceptions(ctx, mgr, map[string]string{"manage_woocommerce": "deny"}); err != nil {
		t.Fatal(err)
	}
	orderID := gooWebhookInsert(t, srv, "order.created", hook.URL, mgr)
	actionID := gooWebhookInsert(t, srv, "action.order_created", hook.URL, mgr)
	p := gooMakeSimple(t, srv, "Topic owner product", 3, nil)
	if o := gooAdminAPI(t, base, c)("POST", "/orders", map[string]any{"billing": gooTestAddress, "line_items": []any{map[string]any{"product_id": p.ID, "quantity": 1}}}); o.Code != 201 {
		t.Fatalf("create order: %d %s", o.Code, o.Raw)
	}
	gooWebhookWG.Wait()
	mu.Lock()
	gotOrder, gotAction := hits[itoa64(orderID)], hits[itoa64(actionID)]
	mu.Unlock()
	if gotOrder != 1 || gotAction != 0 {
		t.Errorf("requests: order.created %d, action %d, want 1 and 0", gotOrder, gotAction)
	}
	gooWebhookAssertRow(t, srv, orderID, "active", 0)
	gooWebhookAssertRow(t, srv, actionID, "disabled", 0)
	gooWebhookAssertLastDelivery(t, srv, actionID, false, gooWebhookOwnerRefused)
}

// A store error while reading the owner is not a refusal: the attempt makes no request and logs the
// reason, but the row keeps its status and its failure count, so one database hiccup cannot disable
// every active webhook.
func TestGooWebhookOwnerLookupErrorKeepsRowActive(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	base, _, srv := gooSite(t)
	ctx := context.Background()
	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer hook.Close()
	id := gooWebhookInsert(t, srv, "order.created", hook.URL, 1)
	h := gooWebhookRow{ID: id, Topic: "order.created", URL: hook.URL, Secret: "s", UserID: 1}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	ok, _, rec := srv.gooWebhookAttempt(cctx, h, base+"/", []byte("{}"), "owner-gate-lookup")
	if ok || hits.Load() != 0 {
		t.Errorf("attempt: ok %v requests %d, want false 0", ok, hits.Load())
	}
	if rec.Success || !strings.Contains(rec.Error, gooWebhookOwnerRefused) {
		t.Errorf("record: success %v error %q", rec.Success, rec.Error)
	}
	gooWebhookAssertRow(t, srv, id, "active", 0)
	gooWebhookAssertLastDelivery(t, srv, id, false, gooWebhookOwnerRefused)
}

// A refused webhook is disabled on its first attempt, so the next event of the same topic does not
// select it again: two consecutive events leave one delivery-log entry and no request.
func TestGooWebhookRefusedRowLeavesDeliverySet(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	_, _, srv := gooSite(t)
	ctx := context.Background()
	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer hook.Close()
	owner := asCreateUser(t, srv, "stale-owner", "subscriber", asStrongPass)
	id := gooWebhookInsert(t, srv, "order.created", hook.URL, owner)
	srv.gooWebhookFireAny(ctx, []string{"order.created"}, 1, map[string]any{"id": 1})
	gooWebhookWG.Wait()
	srv.gooWebhookFireAny(ctx, []string{"order.created"}, 2, map[string]any{"id": 2})
	gooWebhookWG.Wait()
	if hits.Load() != 0 {
		t.Errorf("requests: %d, want 0", hits.Load())
	}
	var n int
	if err := srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_webhook_deliveries WHERE webhook_id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("delivery log entries: %d, want 1", n)
	}
	gooWebhookAssertRow(t, srv, id, "disabled", 0)
}

// A webhook stored with user_id 0 has no owner. It does not skip the capability check: an event
// and a test delivery make no request, the reason is logged, and the row is disabled.
func TestGooWebhookOwnerlessRowDoesNotDeliver(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	_, _, srv := gooSite(t)
	ctx := context.Background()
	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer hook.Close()
	id := gooWebhookInsert(t, srv, "order.created", hook.URL, 0)
	srv.gooWebhookFireAny(ctx, []string{"order.created"}, 1, map[string]any{"id": 1})
	gooWebhookWG.Wait()
	if hits.Load() != 0 {
		t.Fatalf("requests after an event: %d, want 0", hits.Load())
	}
	gooWebhookAssertRow(t, srv, id, "disabled", 0)
	gooWebhookAssertLastDelivery(t, srv, id, false, gooWebhookOwnerRefused)
	rec, err := srv.gooWebhookPing(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Success || rec.StatusCode != 0 || !strings.Contains(rec.Error, gooWebhookOwnerRefused) {
		t.Errorf("ping record: success %v status %d error %q", rec.Success, rec.StatusCode, rec.Error)
	}
	if hits.Load() != 0 {
		t.Errorf("requests after a test delivery: %d, want 0", hits.Load())
	}
	gooWebhookAssertRow(t, srv, id, "disabled", 0)
}

// Holding manage_woocommerce still covers every topic: its own capability is only an addition, so an
// owner who lost edit_shop_orders but keeps manage_woocommerce keeps receiving order.created.
func TestGooWebhookOwnerManageWooCommerceCoversTopics(t *testing.T) {
	gooWebhookAllowPrivate.Store(true) // deliveries go to httptest servers on 127.0.0.1
	defer gooWebhookAllowPrivate.Store(false)
	base, c, srv := gooSite(t)
	ctx := context.Background()
	var hits atomic.Int32
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer hook.Close()
	mgr := asCreateUser(t, srv, "site-manager", "shop_manager", asStrongPass)
	if err := srv.store.SetUserCapExceptions(ctx, mgr, map[string]string{"edit_shop_orders": "deny"}); err != nil {
		t.Fatal(err)
	}
	id := gooWebhookInsert(t, srv, "order.created", hook.URL, mgr)
	p := gooMakeSimple(t, srv, "Site manager product", 3, nil)
	if o := gooAdminAPI(t, base, c)("POST", "/orders", map[string]any{"billing": gooTestAddress, "line_items": []any{map[string]any{"product_id": p.ID, "quantity": 1}}}); o.Code != 201 {
		t.Fatalf("create order: %d %s", o.Code, o.Raw)
	}
	gooWebhookWG.Wait()
	if hits.Load() != 1 {
		t.Errorf("requests: %d, want 1", hits.Load())
	}
	gooWebhookAssertRow(t, srv, id, "active", 0)
}
