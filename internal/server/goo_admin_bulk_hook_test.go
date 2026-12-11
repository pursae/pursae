package server

import (
	"context"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestOrderBulkActionHook(t *testing.T) {
	orig := append([]gooOrderBulkActionDef(nil), gooOrderBulkActions...)
	t.Cleanup(func() {
		gooOrderBulkActions = orig
	})

	base, c, srv := gooSite(t)
	ctx := context.Background()
	o := &gooOrder{
		Status:   "processing",
		Billing:  map[string]string{"first_name": "Ada", "last_name": "Lovelace", "email": "ada@example.test", "country": "US"},
		Shipping: map[string]string{},
	}
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}

	var gotIDs []int64
	gooRegisterOrderBulkAction(gooOrderBulkActionDef{
		Key:     "test_bulk_enabled",
		Label:   "Test Bulk Enabled",
		Enabled: func(*Server) bool { return true },
		Run: func(_ *Server, _ context.Context, ids []int64) string {
			gotIDs = append([]int64(nil), ids...)
			return "Processed 1 order."
		},
	})
	gooRegisterOrderBulkAction(gooOrderBulkActionDef{
		Key:     "test_bulk_disabled",
		Label:   "Test Bulk Disabled",
		Enabled: func(*Server) bool { return false },
		Run: func(*Server, context.Context, []int64) string {
			t.Error("disabled bulk action should not run")
			return ""
		},
	})

	page := base + "/wp-admin/goocommerce?page=orders"
	body := gooStoreGet(t, c, page)
	if !strings.Contains(body, `value="test_bulk_enabled"`) || !strings.Contains(body, "Test Bulk Enabled") {
		t.Error("orders page missing enabled bulk action")
	}
	if strings.Contains(body, "test_bulk_disabled") || strings.Contains(body, "Test Bulk Disabled") {
		t.Error("orders page showed disabled bulk action")
	}

	trashBody := gooStoreGet(t, c, page+"&status=trash")
	if strings.Contains(trashBody, "test_bulk_enabled") || strings.Contains(trashBody, "Test Bulk Enabled") {
		t.Error("trash view should not include non-trash bulk action hooks")
	}

	loc := gooStorePost(t, c, page, url.Values{"action": {"test_bulk_enabled"}, "id[]": {itoa64(o.ID), "999999"}})
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("goo-msg"); got != "Processed 1 order." {
		t.Fatalf("redirect goo-msg = %q, want %q", got, "Processed 1 order.")
	}
	if !reflect.DeepEqual(gotIDs, []int64{o.ID}) {
		t.Fatalf("hook received ids %v, want %v", gotIDs, []int64{o.ID})
	}

	gooStorePost(t, c, page, url.Values{"action": {"test_bulk_disabled"}, "id[]": {itoa64(o.ID)}})
}
