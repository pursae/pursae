package server

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

// The script's amounts (admin/amount.js) read and round like the server's.
func TestGooAmountScriptTwin(t *testing.T) {
	src, err := os.ReadFile("../../web/goocommerce/assets/js/admin/amount.js")
	if err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	if _, err := vm.RunString(string(src)); err != nil {
		t.Fatal(err)
	}
	call := func(expr string) any {
		t.Helper()
		v, err := vm.RunString(expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		return v.Export()
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	inputs := []string{"", "12.50", "12,50", "12,5", "1,234.50", "1.234,50", "1,234", "1.234", "1.250.000", "1,250,000", "-3,25", "-1.250,50", "+100.000", "+-5", "--5", "5-", ".5", ",5", "5,", "5.",
		"0.125", "0,125", "0.125,5", "0.125.000", " 1 234.50 ", "1 250,50", "1'250.50", "1\u00a0250,5", "1.250,50 ₺", "abc", "$12", "1,2,3", "1.2.3", "12,50.1", "1e3", "NaN", "Infinity", "0x10", "-", ".", ",", "%10", "0", "007", "12345678901,99"}
	for _, sep := range [][2]string{{".", ","}, {",", "."}, {",", ""}, {".", ""}, {".", " "}, {",", " "}, {",", "\u00a0"}, {".", "'"}, {"\u2009", "."}} {
		fmtJS := "gooAmount(" + js(sep[0]) + "," + js(sep[1]) + ",2)"
		for _, in := range inputs {
			got := call(fmtJS + ".parse(" + js(in) + ")")
			want := gooParseAmountSep(in, sep[0], sep[1])
			switch v := got.(type) {
			case nil:
				if want != nil {
					t.Errorf("%q with %q: script null, server %v", in, sep, *want)
				}
			case int64:
				if want == nil || *want != float64(v) {
					t.Errorf("%q with %q: script %d, server %v", in, sep, v, want)
				}
			case float64:
				if want == nil || *want != v {
					t.Errorf("%q with %q: script %v, server %v", in, sep, v, want)
				}
			}
		}
	}
	for _, v := range []float64{0, 1.005, 0.285, 2.675, 1250.5, 1234567.891, 12345678.005, 0.1 + 0.2} {
		for _, dp := range []int{0, 2, 3} {
			got := call("gooAmount(',', '.', " + js(dp) + ").input(" + js(v) + ")")
			if want := strings.Replace(gooFormatDecimal(v, dp), ".", ",", 1); got != want {
				t.Errorf("input %v with %d decimals: script %v, server %s", v, dp, got, want)
			}
		}
	}
	for v, want := range map[float64]string{1250.5: "1.250,50", 0: "0,00", 999.999: "1.000,00", 1234567: "1.234.567,00", -1250.5: "-1.250,50"} {
		if got := call("gooAmount(',', '.', 2).format(" + js(v) + ")"); got != want {
			t.Errorf("format %v = %v, want %s", v, got, want)
		}
	}
}

// gooTaxedOrder is a processing order of 2 lamps (stock already reduced) with 20 % tax.
func gooTaxedOrder(t *testing.T, srv *Server, price float64) (*gooProduct, *gooOrder, string) {
	t.Helper()
	ctx := context.Background()
	gooTurkishStore(t, srv)
	if err := srv.gooSetOpts(ctx, map[string]any{"calc_taxes": true, "tax_based_on": "billing", "manage_stock": true, "default_country": "TR"}); err != nil {
		t.Fatal(err)
	}
	rate := &gooTaxRate{Country: "TR", Rate: 20, Name: "KDV", Priority: 1, Shipping: true}
	if err := srv.gooSaveTaxRate(ctx, rate); err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Lamba", price, func(p *gooProduct) { p.ManageStock, p.StockQuantity = true, gooIntPtr(100) })
	id := itoa64(rate.ID)
	sub := price * 2
	tax := gooRound(sub*0.2, 2)
	o := &gooOrder{Status: "pending", Currency: "TRY", Billing: map[string]string{"first_name": "Ayşe", "last_name": "Yılmaz", "email": "ayse@example.test", "country": "TR"}, Shipping: map[string]string{},
		Items: []*gooOrderItem{{Type: "line_item", Name: p.Name, ProductID: p.ID, Quantity: 2, Subtotal: sub, Total: sub, Meta: map[string]any{},
			Taxes: gooItemTaxes{Total: map[string]float64{id: tax}, Subtotal: map[string]float64{id: tax}}, TotalTax: tax, SubtotalTax: tax}}}
	srv.gooSumTaxItems(o)
	srv.gooRecalculate(o)
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}
	if err := srv.gooSetStatus(ctx, o, "processing", "", ""); err != nil {
		t.Fatal(err)
	}
	o, err := srv.gooGetOrder(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	gooAlmost(t, "order total", o.Total, sub+tax)
	return p, o, id
}

// Editing a line's quantity scales its amounts and taxes, with the script and without it.
func TestGooOrderQuantityScalesLine(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	p, o, rate := gooTaxedOrder(t, srv, 1250.5)
	page := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	line := func() (string, *gooOrderItem) {
		t.Helper()
		o, _ = srv.gooGetOrder(ctx, o.ID)
		it := o.ItemsOf("line_item")[0]
		return itoa64(it.ID), it
	}
	check := func(what string, qty, total float64, stock int) {
		t.Helper()
		_, it := line()
		tax := gooRound(total*0.2, 2)
		if it.Quantity != qty {
			t.Errorf("%s: quantity %v, want %v", what, it.Quantity, qty)
		}
		gooAlmost(t, what+": line total", it.Total, total)
		gooAlmost(t, what+": line tax", it.Taxes.Total[rate], tax)
		gooAlmost(t, what+": order total", o.Total, total+tax)
		gooAlmost(t, what+": order tax", o.TotalTax, tax)
		if pp, _ := srv.gooGetProduct(ctx, p.ID); *pp.StockQuantity != stock {
			t.Errorf("%s: stock %d, want %d", what, *pp.StockQuantity, stock)
		}
	}
	// Without the script: the posted amounts are still those of the old quantity.
	id, _ := line()
	f := gooPageForm(t, c, page, "line_total["+id+"]")
	if got := f.value("line_total[" + id + "]"); got != "2501,00" {
		t.Errorf("line total shown as %q", got)
	}
	f.set("order_item_qty["+id+"]", "5").saved("goo_do=save_items")
	check("no script, 5", 5, 6252.5, 95)
	id, _ = line()
	gooPageForm(t, c, page, "line_total["+id+"]").set("order_item_qty["+id+"]", "2").saved("goo_do=recalculate")
	check("no script, back to 2", 2, 2501, 98)
	// An amount typed along with the quantity is the merchant's: nothing is scaled over it.
	id, _ = line()
	gooPageForm(t, c, page, "line_total["+id+"]").set("order_item_qty["+id+"]", "3").set("line_total["+id+"]", "3.000,00").
		set("line_subtotal["+id+"]", "3.000,00").set("line_tax["+id+"]["+rate+"]", "600").saved("goo_do=save_items")
	check("typed amounts", 3, 3000, 97)
	// Text that is not a number changes nothing.
	id, _ = line()
	loc := gooPageForm(t, c, page, "line_total["+id+"]").set("order_item_qty["+id+"]", "9").set("line_total["+id+"]", "12o").submit("goo_do=save_items")
	if msg := gooFormError(loc); !strings.Contains(msg, "12o") {
		t.Errorf("unreadable line total: %s", loc)
	}
	check("unreadable amount", 3, 3000, 97)

	// With the script: the fields follow the quantity, and an amount changed afterwards stays as typed.
	id, _ = line()
	f = gooPageForm(t, c, page, "line_total["+id+"]")
	out := f.scripted("line_total["+id+"]", gooStoreScripts, []gooScriptStep{
		gooType(`[name="order_item_qty[`+id+`]"]`, "7"), gooType(`[name="order_item_qty[`+id+`]"]`, "6"), gooClick(".calculate-action")})
	if got := f.value("line_total[" + id + "]"); got != "6000,00" {
		t.Errorf("line total after typing the quantity: %q", got)
	}
	if got := f.value("line_tax[" + id + "][" + rate + "]"); got != "1200,00" {
		t.Errorf("line tax after typing the quantity: %q", got)
	}
	if len(out.Confirms) != 1 || out.Pressed != "goo_do=recalculate" { // it asked twice
		t.Errorf("Recalculate asked %d times, pressed %q", len(out.Confirms), out.Pressed)
	}
	f.saved("goo_do=recalculate")
	check("script, 6", 6, 6000, 94)
	id, _ = line()
	f = gooPageForm(t, c, page, "line_total["+id+"]")
	f.scripted("line_total["+id+"]", gooStoreScripts, []gooScriptStep{gooType(`[name="order_item_qty[`+id+`]"]`, "2"), gooType(`[name="line_total[`+id+`]"]`, "6.000")})
	f.saved("goo_do=save_items")
	if _, it := line(); it.Quantity != 2 || it.Total != 6000 || it.Subtotal != 2000 {
		t.Errorf("total typed after the quantity: %+v", it)
	}
}

// Refund amounts are typed in the store's format: the sum, the button and the saved refund agree.
func TestGooOrderRefundAmountsInStoreFormat(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	_, o, rate := gooTaxedOrder(t, srv, 5000)
	page := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	id := itoa64(o.ItemsOf("line_item")[0].ID)
	const button = ".do-manual-refund .wc-order-refund-amount"
	type tc struct {
		steps  []gooScriptStep
		amount string
		button string
		want   float64
	}
	total, tax, qty := `[name="refund_line_total[`+id+`]"]`, `[name="refund_line_tax[`+id+`][`+rate+`]"]`, `[name="refund_order_item_qty[`+id+`]"]`
	refunded := 0.0
	for _, x := range []tc{
		{[]gooScriptStep{gooType(total, "1.250,50")}, "1250,50", "₺1.250,50", 1250.5},
		{[]gooScriptStep{gooType(total, "1.000"), gooType(tax, "200,25")}, "1200,25", "₺1.200,25", 1200.25},
		{[]gooScriptStep{gooType("#refund_amount", "1.250,50")}, "1.250,50", "₺1.250,50", 1250.5},
		{[]gooScriptStep{gooType(qty, "1")}, "6000,00", "₺6.000,00", 6000},
	} {
		f := gooPageForm(t, c, page, "refund_amount")
		out := f.scripted("refund_amount", gooStoreScripts, append(x.steps, gooClick(".do-manual-refund")), button)
		if got := f.value("refund_amount"); got != x.amount || out.Text[button] != x.button {
			t.Errorf("%v: amount %q, button %q, want %q and %q", *x.steps[0].Value, got, out.Text[button], x.amount, x.button)
		}
		if len(out.Confirms) != 1 {
			t.Errorf("the refund asked %d times", len(out.Confirms))
		}
		f.saved("goo_do=refund")
		refunded += x.want
		gooAlmost(t, "refunded after "+*x.steps[0].Value, srv.gooTotalRefunded(ctx, o.ID), refunded)
	}
	refunds, _ := srv.gooRefunds(ctx, o.ID)
	lines := 0.0
	for _, r := range refunds {
		for _, it := range r.Items {
			lines -= it.Total + it.TotalTax
		}
	}
	gooAlmost(t, "refunded line amounts", lines, 1250.5+1200.25+6000)
	// Unreadable: nothing is refunded, in either field.
	for _, bad := range []string{"refund_amount", "refund_line_total[" + id + "]", "refund_line_tax[" + id + "][" + rate + "]"} {
		loc := gooPageForm(t, c, page, "refund_amount").set("refund_amount", "10").set(bad, "10,50 TL").submit("goo_do=refund")
		if msg := gooFormError(loc); !strings.Contains(msg, "10,50 TL") {
			t.Errorf("%s: %s", bad, loc)
		}
	}
	gooAlmost(t, "refunded in the end", srv.gooTotalRefunded(ctx, o.ID), refunded)
}

// The refund buttons follow the store's currency position and separators.
func TestGooOrderRefundButtonFormat(t *testing.T) {
	base, c, srv := gooSite(t)
	_, o, _ := gooTaxedOrder(t, srv, 100)
	if err := srv.gooSetOpts(t.Context(), map[string]any{"currency_pos": "right_space"}); err != nil {
		t.Fatal(err)
	}
	body := gooStoreGet(t, c, base+"/wp-admin/goocommerce?page=orders&action=edit&id="+itoa64(o.ID))
	if want := `<span class="wc-order-refund-amount"><span class="amount">0,00</span>&nbsp;` + gooCurrencySymbol("TRY") + `</span> manually`; !strings.Contains(body, want) {
		t.Errorf("refund button lacks %s", want)
	}
}

func TestGooOrderFeeAmounts(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	_, o, _ := gooTaxedOrder(t, srv, 500) // lines: 1000
	page := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	add := func(v string) string {
		t.Helper()
		return gooPageForm(t, c, page, "add_fee_amount").set("add_fee_amount", v).submit("goo_do=add_fee")
	}
	want := 0
	for _, x := range []struct {
		typed, name string
		total       float64
	}{{"%10", "%10 fee", 100}, {"10%", "10% fee", 100}, {"% 7,5", "% 7,5 fee", 75}, {"12,50", "₺12,50 fee", 12.5}, {"1.250", "₺1.250,00 fee", 1250}, {"-5", "-₺5,00 fee", -5}} {
		if loc := add(x.typed); gooFormError(loc) != "" {
			t.Fatalf("%q: %s", x.typed, loc)
		}
		want++
		o, _ = srv.gooGetOrder(ctx, o.ID)
		fees := o.ItemsOf("fee")
		if len(fees) != want {
			t.Fatalf("%q: %d fees", x.typed, len(fees))
		}
		var got *gooOrderItem
		for _, it := range fees {
			if it.Name == x.name {
				got = it
			}
		}
		if got == nil || got.Total != x.total {
			t.Errorf("%q: no fee %q of %v: %+v", x.typed, x.name, x.total, *fees[len(fees)-1])
		}
	}
	for _, bad := range []string{"on", "10%%", "%", "", "12,50 TL"} {
		if loc := add(bad); gooFormError(loc) == "" || strings.Contains(loc, "goo-msg") {
			t.Errorf("fee %q: %s", bad, loc)
		}
	}
	if o, _ = srv.gooGetOrder(ctx, o.ID); len(o.ItemsOf("fee")) != want {
		t.Errorf("%d fees after the refused ones, want %d", len(o.ItemsOf("fee")), want)
	}
}
