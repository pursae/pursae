package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// gcFeeOf is the amount the gift card fees of a calculated cart pay (positive).
func gcFeeOf(cart *gooCart) float64 {
	paid := 0.0
	for _, f := range cart.Fees {
		if strings.HasPrefix(f.ID, gcFeePref) {
			paid -= f.Total
		}
	}
	return paid
}

// A gift card pays what is left after the points redemption and the cart discounts, so it keeps the
// rest of its balance (WooCommerce Gift Cards applies the card to the final total).
func TestGooGiftCardAfterDiscounts(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	gxaOn(t, srv, gcKey, true)
	gxaOn(t, srv, gptsKey, true)
	p := gooMakeSimple(t, srv, "Lamp", 100, func(p *gooProduct) { p.Virtual = true })
	card := &gcCard{Initial: 100, Recipient: "r@example.test", Sender: "Shop"}
	if err := srv.gcCreate(ctx, card, 1, "t"); err != nil {
		t.Fatal(err)
	}
	u := gxaCustomer(t, srv, "gc-points@example.test")
	if err := srv.gptsLog(ctx, u.ID, 5000, "admin-adjustment", 0, "test"); err != nil {
		t.Fatal(err)
	}
	c := gxaCtx(u, http.MethodGet, "/", nil)
	cart := srv.gooCartFor(c)
	if _, err := cart.Add(ctx, p.ID, 1, 0, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	gcSetApplied(cart.sess, []string{card.Code})
	cart.sess.Data.Extra[gptsKey] = map[string]any{"points": float64(0)}
	cart.Calculate()
	gooAlmost(t, "total with 50 in points and a gift card", cart.Total, 0)
	gooAlmost(t, "gift card pays the rest", gcFeeOf(cart), 50)

	// A 10% cart rule: the card pays 90 and keeps 10.
	delete(cart.sess.Data.Extra, gptsKey)
	gxaOn(t, srv, gooDPKey, true)
	if err := srv.gooDPSaveRule(ctx, &gooDPRule{Name: "Ten off", Type: gooDPCartTotal, Active: true, Priority: 1, Conditions: gooDPConditions{Who: "everyone"},
		Rules: gooDPRules{Tiers: []gooDPTier{{Min: 1, Type: "percentage_discount", Amount: 10}}}}); err != nil {
		t.Fatal(err)
	}
	cart.Calculate()
	gooAlmost(t, "total with a 10% rule and a gift card", cart.Total, 0)
	gooAlmost(t, "gift card after the cart rule", gcFeeOf(cart), 90)

	// Both: the rule first (10), then the points (50 of the 90 left), then the card (40).
	cart.sess.Data.Extra[gptsKey] = map[string]any{"points": float64(0)}
	cart.Calculate()
	gooAlmost(t, "gift card after the rule and the points", gcFeeOf(cart), 40)
}

// Prices entered with tax: a 60 points discount or a "60 off" cart rule takes 60 off the price the
// customer sees, not 72, and points never push the order's tax below zero.
func TestGooFixedDiscountsInclusiveTax(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"calc_taxes": true, "prices_include_tax": "yes", "tax_display_cart": "incl",
		"default_country": "DE", "tax_based_on": "base", "currency": "EUR"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooSaveTaxRate(ctx, &gooTaxRate{Country: "DE", Rate: 20, Name: "VAT", Priority: 1}); err != nil {
		t.Fatal(err)
	}
	gxaOn(t, srv, gptsKey, true)
	p := gooMakeSimple(t, srv, "Chair", 120, func(p *gooProduct) { p.Virtual = true })
	u := gxaCustomer(t, srv, "incl@example.test")
	if err := srv.gptsLog(ctx, u.ID, 6000, "admin-adjustment", 0, "test"); err != nil {
		t.Fatal(err)
	}
	c := gxaCtx(u, http.MethodGet, "/", nil)
	cart := srv.gooCartFor(c)
	cart.sess.Data.Customer.Billing = map[string]string{"country": "DE"}
	if _, err := cart.Add(ctx, p.ID, 1, 0, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	cart.sess.Data.Extra[gptsKey] = map[string]any{"points": float64(0)}
	cart.Calculate()
	gooAlmost(t, "120 with 60 in points", cart.Total, 60)
	gooAlmost(t, "tax of 60", cart.TotalTax, 10)

	if err := srv.gptsLog(ctx, u.ID, 6000, "admin-adjustment", 0, "test"); err != nil {
		t.Fatal(err)
	}
	cart.Calculate()
	gooAlmost(t, "120 paid in points", cart.Total, 0)
	gooAlmost(t, "tax of a free order", cart.TotalTax, 0)

	delete(cart.sess.Data.Extra, gptsKey)
	gxaOn(t, srv, gooDPKey, true)
	if err := srv.gooDPSaveRule(ctx, &gooDPRule{Name: "Sixty off", Type: gooDPCartTotal, Active: true, Priority: 1, Conditions: gooDPConditions{Who: "everyone"},
		Rules: gooDPRules{Tiers: []gooDPTier{{Min: 1, Type: "fixed", Amount: 60}}}}); err != nil {
		t.Fatal(err)
	}
	cart.Calculate()
	gooAlmost(t, "120 with a 60 off rule", cart.Total, 60)
}
