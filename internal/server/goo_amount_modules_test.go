package server

import (
	"context"
	"os"
	"strings"
	"testing"
)

// Every amount of the product screen and of the modules' screens is typed in the store's format, through
// the pages' own forms: 1.250,50 in Turkey. Text that is not a number keeps what was stored and says so.
func TestGooProductFormAmounts(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	gooTurkishStore(t, srv)
	for _, k := range []string{bkKey, gcKey, paoKey, gptsKey} {
		if err := srv.gooSetExtension(ctx, k, true); err != nil {
			t.Fatal(k, err)
		}
	}
	p := gooMakeSimple(t, srv, "Koltuk", 100, nil)
	p.Weight = "7,5" // as 0.8.9 stored it
	p.Meta["_product_addons"] = gxRoundTrip([]paoAddon{{Name: "Paket", Type: "multiple_choice", Options: []paoOption{{Label: "Basit", Price: 10, PriceType: "flat_fee"}}}})
	if err := srv.gooSaveProduct(ctx, p, 1); err != nil {
		t.Fatal(err)
	}
	if got := srv.gooWeightOf(ctx, p); got != 7.5 {
		t.Errorf("a stored 7,5 weighs %v", got)
	}
	page := base + "/wp-admin/post?post=" + itoa64(p.ID) + "&action=edit"
	load := func() *gooProduct {
		t.Helper()
		p, err := srv.gooGetProduct(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	save := func(f *gooPostForm) string { t.Helper(); return f.submit("") }

	loc := save(gooPageForm(t, c, page, "_regular_price").set("_regular_price", "1.250,50").set("_weight", "2,75").set("_length", "1.000").
		set("product_addon_options[]", "Lüks | 1.250 | flat_fee\nBasit | 12,50"))
	if strings.Contains(loc, "goo_amount") {
		t.Fatalf("refused: %s", loc)
	}
	got := load()
	addons := paoDecode(got.Meta["_product_addons"])
	if *got.RegularPrice != 1250.5 || got.Weight != "2.75" || got.Length != "1000" || addons[0].Options[0].Price != 1250 || addons[0].Options[1].Price != 12.5 {
		t.Errorf("price %v, weight %q, length %q, add-ons %+v", *got.RegularPrice, got.Weight, got.Length, addons)
	}
	f := gooPageForm(t, c, page, "_regular_price")
	if f.value("_regular_price") != "1250,5" {
		t.Errorf("shown price %q", f.value("_regular_price"))
	}
	// Three decimals are not read as thousands when the shown price is saved again.
	fine := 1.125
	got.RegularPrice = &fine
	if err := srv.gooSaveProduct(ctx, got, 1); err != nil {
		t.Fatal(err)
	}
	save(gooPageForm(t, c, page, "_regular_price"))
	if again := load(); again.RegularPrice == nil || *again.RegularPrice != 1.125 {
		t.Errorf("1.125 saved again gives %v", again.RegularPrice)
	}
	save(gooPageForm(t, c, page, "_regular_price").set("_regular_price", "1.250,50"))
	if f.value("_weight") != "2,75" || !strings.Contains(f.value("product_addon_options[]"), "Basit | 12,5 |") {
		t.Errorf("shown weight %q, options %q", f.value("_weight"), f.value("product_addon_options[]"))
	}

	loc = save(f.set("_regular_price", "abc").set("_weight", "ağır").set("product_addon_options[]", "Lüks | çok"))
	if strings.Count(loc, "goo_amount") != 1 {
		t.Errorf("no message: %s", loc)
	}
	got = load()
	addons = paoDecode(got.Meta["_product_addons"])
	if got.RegularPrice == nil || *got.RegularPrice != 1250.5 || got.Weight != "2.75" || len(addons) != 1 || len(addons[0].Options) != 2 {
		t.Errorf("after refused values: %v %q %+v", got.RegularPrice, got.Weight, addons)
	}
}

func TestGooModuleFormAmounts(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	gooTurkishStore(t, srv)
	for _, k := range []string{bkKey, gcKey, paoKey, gptsKey, gooDPKey} {
		if err := srv.gooSetExtension(ctx, k, true); err != nil {
			t.Fatal(k, err)
		}
	}
	adm := base + "/wp-admin/goocommerce?page="

	// Bookings: the costs of the product and of a person type.
	room := gooMakeSimple(t, srv, "Oda", 0, nil)
	room.Type = bkType
	room.Meta["_wc_booking_has_person_types"] = true
	room.Meta["_wc_booking_person_types"] = []any{map[string]any{"id": "a1", "name": "Yetişkin", "cost": 1.0, "block_cost": 1.0}}
	if err := srv.gooSaveProduct(ctx, room, 1); err != nil {
		t.Fatal(err)
	}
	page := base + "/wp-admin/post?post=" + itoa64(room.ID) + "&action=edit"
	gooPageForm(t, c, page, "_wc_booking_cost").set("_wc_booking_cost", "12,50").set("_wc_booking_block_cost", "1.250").set("person_cost[]", "99,90").submit("")
	room, _ = srv.gooGetProduct(ctx, room.ID)
	if k := bkConfOf(room); k.BaseCost != 12.5 || k.BlockCost != 1250 || len(k.PersonTypes) != 1 || k.PersonTypes[0].BaseCost != 99.9 {
		t.Errorf("booking costs %+v", k)
	}
	f := gooPageForm(t, c, page, "_wc_booking_cost")
	if f.value("_wc_booking_cost") != "12,5" || f.value("person_cost[]") != "99,9" {
		t.Errorf("shown %q %q", f.value("_wc_booking_cost"), f.value("person_cost[]"))
	}
	if loc := f.set("_wc_booking_cost", "bedava").set("_wc_booking_block_cost", "5").submit(""); !strings.Contains(loc, "goo_amount") {
		t.Errorf("unreadable cost: %s", loc)
	}
	room, _ = srv.gooGetProduct(ctx, room.ID)
	if k := bkConfOf(room); k.BaseCost != 12.5 || k.BlockCost != 1250 {
		t.Errorf("a refused tab changed the costs: %+v", k)
	}

	// Gift cards: the list of amounts on the product, issuing and adjusting a card.
	card := gooMakeSimple(t, srv, "Hediye", 0, nil)
	card.Type = gcType
	if err := srv.gooSaveProduct(ctx, card, 1); err != nil {
		t.Fatal(err)
	}
	page = base + "/wp-admin/post?post=" + itoa64(card.ID) + "&action=edit"
	for typed, want := range map[string]string{"25, 50, 100": "25, 50, 100", "12,50; 1.250,00": "12.5, 1250", "25,50,100": "25, 50, 100"} {
		gooPageForm(t, c, page, "_gift_card_amounts").set("_gift_card_amounts", typed).set("_gift_card_max", "1.500").submit("")
		card, _ = srv.gooGetProduct(ctx, card.ID)
		if got := gxStr(card.Meta["_gift_card_amounts"]); got != want || gxNum(card.Meta["_gift_card_max"]) != 1500 {
			t.Errorf("amounts %q stored as %q, max %v", typed, got, card.Meta["_gift_card_max"])
		}
		if again := gooPageForm(t, c, page, "_gift_card_amounts"); strings.Join(strings.Fields(again.value("_gift_card_amounts")), "") == "" {
			t.Errorf("amounts %q are not shown", typed)
		} else if again.submit(""); true {
			card, _ = srv.gooGetProduct(ctx, card.ID)
			if got := gxStr(card.Meta["_gift_card_amounts"]); got != want {
				t.Errorf("saving %q again gives %q", typed, got)
			}
		}
	}
	if loc := gooPageForm(t, c, adm+"gift-cards&action=new", "amount").set("amount", "abc").set("recipient", "a@example.test").submit(""); gooFormError(loc) == "" {
		t.Errorf("gift card of abc: %s", loc)
	}
	gooPageForm(t, c, adm+"gift-cards&action=new", "amount").set("amount", "1.500,50").set("recipient", "a@example.test").submit("")
	var id int64
	var balance float64
	if err := srv.store.Pool.QueryRow(ctx, `SELECT id, balance FROM goo_gift_cards ORDER BY id DESC LIMIT 1`).Scan(&id, &balance); err != nil || balance != 1500.5 {
		t.Errorf("gift card balance %v (%v), want 1500.5", balance, err)
	}

	// Pricing rules: the amount of a tier.
	gooPageForm(t, c, adm+"pricing-rules&action=new", "tier_amount[]").set("name", "Toptan").setAt("tier_min[]", 0, "2").setAt("tier_amount[]", 0, "1.250,75").submit("")
	rules, err := srv.gooDPRuleList(ctx, false)
	if err != nil || len(rules) != 1 || len(rules[0].Rules.Tiers) != 1 || rules[0].Rules.Tiers[0].Amount != 1250.75 {
		t.Fatalf("rules %+v %v", rules, err)
	}
	f = gooPageForm(t, c, adm+"pricing-rules&action=edit&id="+itoa64(rules[0].ID), "tier_amount[]")
	if f.value("tier_amount[]") != "1250,75" {
		t.Errorf("tier shown as %q", f.value("tier_amount[]"))
	}
	if loc := f.setAt("tier_amount[]", 0, "az").submit(""); gooFormError(loc) == "" {
		t.Errorf("tier of az: %s", loc)
	}

	// Points: a percentage per category, and as the calculation reads it.
	for in, want := range map[string]float64{"5%": 50, "%7,5": 75, "7.5%": 75, "12,5": 12.5, "1250.5": 1250.5} {
		if got, ok := srv.gptsOverride(in, 1000); !ok || got != want {
			t.Errorf("points %q = %v %v, want %v", in, got, ok, want)
		}
	}
}

// post.js already opens and closes the "Add new category" box: a second handler closed it again.
func TestGooAddCategoryOpensOnce(t *testing.T) {
	b, err := os.ReadFile("../../web/goocommerce/assets/js/admin/catalog.js")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "wp-hidden-children") || strings.Contains(string(b), "product_cat-add-toggle") {
		t.Error("catalog.js toggles the add-category box that post.js toggles")
	}
}
