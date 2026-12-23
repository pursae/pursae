package server

import (
	"context"
	"encoding/json"
	"testing"
)

// A demo store import never switches on the test gateway (which approves every payment), and Remove
// Demo Content switches cash on delivery back off.
func TestGooDemoImportLeavesTestGatewayOff(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	if _, err := srv.gooImportDemo(ctx, 1, "demo-gw", json.RawMessage(`{}`), nil); err != nil {
		t.Fatal(err)
	}
	if v := srv.gooOptMap("goo_test_settings")["enabled"]; v == "yes" {
		t.Fatal("the demo import enabled the test gateway")
	}
	if v := srv.gooOptMap("cod_settings")["enabled"]; v != "yes" {
		t.Fatalf("cash on delivery not enabled by the demo: %v", v)
	}
	srv.gooRemoveDemo(ctx, "demo-gw", &demoRecord{}, &demoChanges{}, &demoRemoval{})
	if v := srv.gooOptMap("cod_settings")["enabled"]; v == "yes" {
		t.Fatal("Remove Demo Content left cash on delivery on")
	}
}
