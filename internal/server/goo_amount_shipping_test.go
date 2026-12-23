package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestGooPlainAmount(t *testing.T) {
	for _, tc := range []struct {
		in, dec, thousand string
		want              string // "" = not a number
	}{
		{"1.250,50", ",", ".", "1250.50"}, {"1.250", ",", ".", "1250"}, {"12,50", ",", ".", "12.50"}, {"12.50", ",", ".", "12.50"},
		{"1.250.000", ",", ".", "1250000"}, {"0.125", ",", ".", "0.125"}, {"0.125,5", ",", ".", ""}, {"0.125.000", ",", ".", ""},
		{"+100.000", ",", ".", "100000"}, {"-1.250,50", ",", ".", "-1250.50"}, {"+-5", ",", ".", ""}, {"--5", ",", ".", ""}, {"1 250,50", ",", ".", "1250.50"},
		{"1,250.50", ".", ",", "1250.50"}, {"1,250", ".", ",", "1250"}, {"0,125", ".", ",", "0.125"}, {"12,50", ".", ",", "12.50"},
		{"1.250,50", ".", ",", ""}, {"abc", ",", ".", ""}, {"12,5,0", ",", ".", ""}, {"12 TL", ",", ".", ""}, {"1e3", ",", ".", ""}, {"NaN", ",", ".", ""}, {"", ",", ".", ""},
	} {
		got, ok := gooPlainAmountSep(tc.in, tc.dec, tc.thousand)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%q with %q %q = %q %v, want %q", tc.in, tc.dec, tc.thousand, got, ok, tc.want)
		}
	}
}

// Settings › Shipping through the page's own forms: a method's cost, a zone's name, a new zone, adding
// and deleting a method. The form's action has to carry the instance and the zone.
func TestGooShippingSettingsForms(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	gooTurkishStore(t, srv)
	z := &gooZone{Name: "Türkiye", Locations: []gooZoneLocation{{Code: "TR", Type: "country"}}, Position: 1}
	if err := srv.gooSaveZone(ctx, z); err != nil {
		t.Fatal(err)
	}
	m, err := srv.gooAddMethod(ctx, z.ID, "flat_rate", nil)
	if err != nil {
		t.Fatal(err)
	}
	page := base + "/wp-admin/goocommerce?page=settings&tab=shipping"
	inst := page + "&instance_id=" + itoa64(m.InstanceID)
	p := gooMakeSimple(t, srv, "Kupa", 100, nil)
	cost := func() float64 {
		t.Helper()
		m := srv.gooMethodInstance(ctx, m.InstanceID)
		rates := gooFlatRate(srv, ctx, m, &gooPackage{Items: []*gooCartItem{{Quantity: 2, product: p, LineTotal: 200}}, Contents: 200})
		if len(rates) != 1 {
			t.Fatalf("cost %q gives no rate", m.Setting("cost"))
		}
		return rates[0].Cost
	}
	for _, tc := range []struct {
		typed, stored, shown string
		want                 float64
	}{
		{"63,50", "63.50", "63,50", 63.5}, {"1.250,00", "1250.00", "1250,00", 1250}, {"1.250", "1250", "1250", 1250}, {"63.50", "63.50", "63,50", 63.5},
		{"10,50 * [qty]", "10.50 * [qty]", "10,50 * [qty]", 21},
		{`1.000 + [fee percent="7,5" min_fee="1.250"]`, `1000 + [fee percent="7.5" min_fee="1250"]`, `1000 + [fee percent="7,5" min_fee="1250"]`, 2250},
	} {
		gooPageForm(t, c, inst, "woocommerce_flat_rate_cost").set("woocommerce_flat_rate_cost", tc.typed).saved("")
		if got := srv.gooMethodInstance(ctx, m.InstanceID).Setting("cost"); got != tc.stored {
			t.Errorf("cost %q stored as %q, want %q", tc.typed, got, tc.stored)
		}
		f := gooPageForm(t, c, inst, "woocommerce_flat_rate_cost")
		if got := f.value("woocommerce_flat_rate_cost"); got != tc.shown {
			t.Errorf("cost %q shown as %q, want %q", tc.typed, got, tc.shown)
		}
		gooAlmost(t, "shipping for "+tc.typed, cost(), tc.want)
		f.saved("save=Save changes") // saving the form as shown changes nothing
		gooAlmost(t, "shipping for "+tc.typed+" saved again", cost(), tc.want)
	}
	// What cannot be calculated is refused; the cost stays, the rest of the form is saved.
	for _, bad := range []string{"abc", "10 *", "1.25.0", `[fee percent="on"]`} {
		loc := gooPageForm(t, c, inst, "woocommerce_flat_rate_cost").set("woocommerce_flat_rate_cost", bad).set("woocommerce_flat_rate_title", "Kargo "+bad[:2]).submit("")
		if msg := gooFormError(loc); !strings.Contains(msg, "Cost") || strings.Contains(loc, "goo-msg") {
			t.Errorf("cost %q: %s", bad, loc)
		}
		gooAlmost(t, "shipping after "+bad, cost(), 2250)
		if got := srv.gooMethodInstance(ctx, m.InstanceID).Title(); got != "Kargo "+bad[:2] {
			t.Errorf("title after %q: %q", bad, got)
		}
	}
	// A cost an older version stored as typed is read in the store's format; a plain decimal stays one.
	for raw, want := range map[string]float64{"1.250,00": 1250, "63,50": 63.5, "1.250": 1.25} {
		mm := srv.gooMethodInstance(ctx, m.InstanceID)
		mm.Settings["cost"] = raw
		if err := srv.gooSaveMethod(ctx, mm); err != nil {
			t.Fatal(err)
		}
		gooAlmost(t, "stored cost "+raw, cost(), want)
	}

	// The zone: its name, and Return in the name field saves instead of deleting the first method.
	zone := page + "&zone_id=" + itoa64(z.ID)
	gooPageForm(t, c, zone, "zone_name").set("zone_name", "Türkiye geneli").saved("")
	got, err := srv.gooZone(ctx, z.ID)
	if err != nil || got.Name != "Türkiye geneli" || len(got.Methods) != 1 || len(got.Locations) != 1 {
		t.Fatalf("zone after rename: %+v %v", got, err)
	}
	gooPageForm(t, c, zone, "zone_name").set("add_method_id", "local_pickup").saved("goo_do=add_method")
	got, _ = srv.gooZone(ctx, z.ID)
	if len(got.Methods) != 2 || got.Methods[1].MethodID != "local_pickup" {
		t.Fatalf("methods after adding: %+v", got.Methods)
	}
	pickup := page + "&instance_id=" + itoa64(got.Methods[1].InstanceID)
	gooPageForm(t, c, pickup, "woocommerce_local_pickup_cost").set("woocommerce_local_pickup_cost", "12,50").saved("")
	pk := srv.gooMethodInstance(ctx, got.Methods[1].InstanceID)
	if r := gooShippingMethods["local_pickup"].Calculate(srv, ctx, pk, &gooPackage{}); len(r) != 1 || r[0].Cost != 12.5 {
		t.Errorf("pickup cost: %+v", r)
	}
	gooPageForm(t, c, zone, "zone_name").saved("goo_do=delete_method:" + itoa64(pk.InstanceID))
	if got, _ = srv.gooZone(ctx, z.ID); len(got.Methods) != 1 || got.Methods[0].MethodID != "flat_rate" {
		t.Fatalf("methods after deleting: %+v", got.Methods)
	}
	gooPageForm(t, c, page+"&zone_id=new", "zone_name").set("zone_name", "Ege").saved("")
	zones, _ := srv.gooZones(ctx, false)
	if len(zones) != 2 || zones[1].Name != "Ege" {
		t.Fatalf("zones after creating one: %d", len(zones))
	}
}

func TestGooShippingAmountsOfOtherMethods(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	gooTurkishStore(t, srv)
	gooExtSwitch(t, srv, gooTRKey, true)
	page := base + "/wp-admin/goocommerce?page=settings&tab=shipping&instance_id="
	free, err := srv.gooAddMethod(ctx, 0, "free_shipping", map[string]any{"requires": "min_amount"})
	if err != nil {
		t.Fatal(err)
	}
	gooPageForm(t, c, page+itoa64(free.InstanceID), "woocommerce_free_shipping_min_amount").set("woocommerce_free_shipping_min_amount", "1.250,00").saved("")
	free = srv.gooMethodInstance(ctx, free.InstanceID)
	if n := len(gooFreeShipping(srv, ctx, free, &gooPackage{Subtotal: 500})); n != 0 {
		t.Error("free shipping under its minimum")
	}
	if n := len(gooFreeShipping(srv, ctx, free, &gooPackage{Subtotal: 1250})); n != 1 {
		t.Error("no free shipping at its minimum")
	}

	tr, err := srv.gooAddMethod(ctx, 0, "table_rate", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Koltuk", 100, func(p *gooProduct) { p.Weight = "7.5" })
	cost := func() float64 {
		t.Helper()
		rates := gooTableRate(srv, ctx, srv.gooMethodInstance(ctx, tr.InstanceID), &gooPackage{Items: []*gooCartItem{{Quantity: 1, product: p, LineTotal: 100}}, Contents: 100})
		if len(rates) != 1 {
			t.Fatalf("no table rate")
		}
		return rates[0].Cost
	}
	const field = "woocommerce_table_rate_rates"
	table := "# desi\nweight|0|1||30\nweight|1|7,5||45,50\nweight|7,5|||1.250,00 ₺"
	gooPageForm(t, c, page+itoa64(tr.InstanceID), field).set(field, "weight|0|||1.250,00").saved("")
	gooAlmost(t, "table rate 1.250,00", cost(), 1250)
	gooPageForm(t, c, page+itoa64(tr.InstanceID), field).set(field, "weight|0|||1.250").set("woocommerce_table_rate_handling_fee", "%10").saved("")
	gooAlmost(t, "table rate 1.250 and %10", cost(), 1260)
	gooPageForm(t, c, page+itoa64(tr.InstanceID), field).set(field, table).set("woocommerce_table_rate_handling_fee", "").set("woocommerce_table_rate_max_cost", "1.000,50").saved("")
	f := gooPageForm(t, c, page+itoa64(tr.InstanceID), field)
	if got := f.value(field); got != "# desi\nweight|0|1||30\nweight|1|7,5||45,50\nweight|7,5|||1250,00 ₺" {
		t.Errorf("rates shown as %q", got)
	}
	gooAlmost(t, "table rate, first match", cost(), 45.5)
	loc := f.set(field, "weight|0|||30\nweight|1|||kırk").submit("")
	if msg := gooFormError(loc); !strings.Contains(msg, "2: kırk") {
		t.Errorf("unreadable rate: %s", loc)
	}
	gooAlmost(t, "table rate after a refused table", cost(), 45.5)
}

// The REST API keeps plain decimals, reads a decimal comma in the store's format and refuses a cost
// that would drop the method from the cart.
func TestGooV3ShippingCostChecked(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	gooTurkishStore(t, srv)
	hdr := gooCommerceToken(t, base, c)
	anon := &http.Client{}
	u := base + "/wp-json/wc/v3/shipping/zones/0/methods"
	r := gooReq(t, anon, http.MethodPost, u, map[string]any{"method_id": "flat_rate", "settings": map[string]any{"cost": "abc"}}, hdr)
	if list, _ := srv.gooMethodInstances(ctx, 0); r.Code != http.StatusBadRequest || len(list) != 0 {
		t.Fatalf("create with an unreadable cost: %d %s, %d methods", r.Code, r.Raw, len(list))
	}
	r = gooReq(t, anon, http.MethodPost, u, map[string]any{"method_id": "flat_rate", "settings": map[string]any{"cost": "10"}}, hdr)
	if r.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", r.Code, r.Raw)
	}
	list, _ := srv.gooMethodInstances(ctx, 0)
	one := u + "/" + itoa64(list[0].InstanceID)
	for in, want := range map[string]string{"1250.00": "1250.00", "1.25": "1.25", "63,50": "63.50", "1.250,00": "1250.00", "12.5 * [qty]": "12.5 * [qty]", "": ""} {
		r := gooReq(t, anon, http.MethodPut, one, map[string]any{"settings": map[string]any{"cost": in}}, hdr)
		got := srv.gooMethodInstance(ctx, list[0].InstanceID).Setting("cost")
		if r.Code != http.StatusOK || got != want {
			t.Errorf("cost %q: %d, stored %q, want %q", in, r.Code, got, want)
		}
	}
	gooReq(t, anon, http.MethodPut, one, map[string]any{"settings": map[string]any{"cost": "7.5"}}, hdr)
	for _, bad := range []string{"abc", "10 *", "1.25.0"} {
		r := gooReq(t, anon, http.MethodPut, one, map[string]any{"settings": map[string]any{"cost": bad}}, hdr)
		if r.Code != http.StatusBadRequest || gooJS(r.Body, "code") != "rest_setting_value_invalid" {
			t.Errorf("cost %q: %d %s", bad, r.Code, r.Raw)
		}
		if got := srv.gooMethodInstance(ctx, list[0].InstanceID).Setting("cost"); got != "7.5" {
			t.Errorf("cost %q was stored: %q", bad, got)
		}
	}
}
