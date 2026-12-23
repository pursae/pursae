package server

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestGooTurkishNumbers(t *testing.T) {
	for v, want := range map[string]bool{"10000000146": true, "10000000145": false, "11111111111": false, "00000000000": false, "1000000014": false, "1000000014a": false, "": false} {
		if got := gooValidTCKN(v); got != want {
			t.Errorf("identity number %q: %v", v, got)
		}
	}
	for v, want := range map[string]bool{"4840847211": true, "1234567890": true, "4840847212": false, "484084721": false, "48408472111": false, "": false} {
		if got := gooValidVKN(v); got != want {
			t.Errorf("tax number %q: %v", v, got)
		}
	}
}

// The way of a customer: the fields on the checkout page, a refused number, the order with a person's and
// with a company's data, and where the shop finds them.
func TestGooInvoiceFieldsCheckout(t *testing.T) {
	base, admin, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "E-kitap", 10, func(p *gooProduct) { p.Virtual = true })
	if err := srv.gooSetOpts(ctx, map[string]any{"goo_test_settings": map[string]any{"enabled": "yes"}, "default_country": "TR:TR34"}); err != nil {
		t.Fatal(err)
	}
	order := func(v map[string]string) (map[string]any, *gooOrder) {
		t.Helper()
		c := gooFrontClient()
		get(t, c, base+"/?add-to-cart="+itoa64(p.ID))
		_, body, _ := get(t, c, base+"/checkout/")
		form := gooFrontCheckoutForm(gooHidden(t, body, "woocommerce-process-checkout-nonce"))
		form.Set("billing_country", "TR")
		form.Set("billing_state", "TR34")
		form.Set("billing_city", "Kadıköy")
		form.Set("billing_postcode", "34710")
		for k, x := range v {
			form.Set(k, x)
		}
		res := gooFrontAjax(t, c, base, "checkout", form)
		var id int64
		_ = srv.store.Pool.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM goo_orders`).Scan(&id)
		if res["result"] != "success" {
			return res, nil
		}
		o, err := srv.gooGetOrder(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return res, o
	}
	// Off: nothing is asked, and nothing posted is kept.
	if res, o := order(map[string]string{"billing_identity_number": "10000000146"}); o == nil || len(gooOrderInvoiceRows(o, true)) != 0 {
		t.Fatalf("fields off: %v", res)
	}
	// Through the settings screen.
	page := base + "/wp-admin/goocommerce?page=settings&tab=account"
	set := gooStoreGet(t, admin, page)
	form := gooBrowserForm(t, set)
	form.Set("woocommerce_"+gooInvoiceFieldsOption, "optional")
	post(t, admin, page, form)
	if srv.gooInvoiceFieldsMode() != "optional" {
		t.Fatal("the setting was not saved")
	}
	c := gooFrontClient()
	get(t, c, base+"/?add-to-cart="+itoa64(p.ID))
	_, body, _ := get(t, c, base+"/checkout/")
	gooMustContain(t, "checkout", body, `<select name="billing_invoice_type"`, `id="billing_tax_number_field" data-priority="44" data-goo-country="TR" data-goo-when="company"`)

	for name, x := range map[string]struct {
		form map[string]string
		want string
	}{
		"wrong identity number": {map[string]string{"billing_invoice_type": "individual", "billing_identity_number": "12345678901"}, "Turkish identity number</strong> is not valid. Please check the digits"},
		"company without data":  {map[string]string{"billing_invoice_type": "company", "billing_company": "Kahve Ltd."}, "Tax office</strong> is a required field"},
		"company without name":  {map[string]string{"billing_invoice_type": "company", "billing_tax_office": "Kadıköy", "billing_tax_number": "4840847211"}, "Company name</strong> is a required field"},
		"wrong tax number":      {map[string]string{"billing_invoice_type": "company", "billing_company": "A", "billing_tax_office": "B", "billing_tax_number": "4840847212"}, "Tax number</strong> is not valid. Please check the digits"},
		"unknown type":          {map[string]string{"billing_invoice_type": "x"}, "is not valid"},
	} {
		if res, o := order(x.form); o != nil || !strings.Contains(gooStr(res["messages"]), x.want) {
			t.Errorf("%s: %v", name, res)
		}
	}
	// Another country: the hidden fields do not stop the order and are not kept.
	if res, o := order(map[string]string{"billing_country": "US", "billing_state": "CA", "billing_postcode": "90210", "billing_invoice_type": "company", "billing_tax_number": "1"}); o == nil || len(gooOrderInvoiceRows(o, true)) != 0 {
		t.Errorf("order from another country: %v", res)
	}
	if res, o := order(map[string]string{"billing_invoice_type": "individual"}); o == nil {
		t.Errorf("the optional number is asked: %v", res)
	}

	// A person. What is typed for a company is dropped.
	res, o := order(map[string]string{"billing_invoice_type": "individual", "billing_identity_number": "100 000 001 46", "billing_tax_number": "4840847211"})
	if o == nil {
		t.Fatalf("order: %v", res)
	}
	if o.MetaString("_billing_identity_number") != "10000000146" || o.MetaString("_billing_tax_number") != "" || o.Billing["identity_number"] != "" {
		t.Errorf("stored: %v %v", o.Meta, o.Billing)
	}
	if gooOrderIdentityNumber(o) != "10000000146" {
		t.Error("the payment service does not get the number")
	}
	e, err := srv.gooRenderEmail(ctx, gooEmailDefByID("new_order"), srv.gooEmailSettings("new_order"), o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.HTML+e.Plain, "10000000146") || !strings.Contains(e.Plain, "•••••••0146") {
		t.Error("the mail should have the masked number")
	}

	// A company, with everything the shop needs for the invoice.
	res, o = order(map[string]string{"billing_invoice_type": "company", "billing_company": "Kahve Ltd.", "billing_tax_office": "Kadıköy", "billing_tax_number": "4840847211"})
	if o == nil {
		t.Fatalf("company order: %v", res)
	}
	screen := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	html := gooStoreGet(t, admin, screen)
	gooMustContain(t, "order screen", html, "4840847211", `name="_billing_tax_office"`, `value="Kadıköy"`)
	gooExtSwitch(t, srv, gooPDFKey, true)
	pdf, err := srv.gooPDFRender(ctx, "invoice", []*gooOrder{o})
	if err != nil {
		t.Fatal(err)
	}
	if text := gooPDFText(t, pdf); !strings.Contains(text, "Tax office: Kadıköy\n") || !strings.Contains(text, "Tax number: 4840847211\n") {
		t.Errorf("invoice: %s", text)
	}
	if data, _ := json.Marshal(pluginOrderData(o)); !strings.Contains(string(data), `"tax_number":"4840847211"`) {
		t.Errorf("plugins get %s", data)
	}
	// The shop corrects it on the order screen.
	form = gooBrowserForm(t, html)
	form.Set("_billing_tax_office", "Beşiktaş")
	post(t, admin, screen, form)
	if o, _ = srv.gooGetOrder(ctx, o.ID); o.MetaString("_billing_tax_office") != "Beşiktaş" || o.MetaString("_billing_tax_number") != "4840847211" {
		t.Errorf("after the edit: %v", o.Meta)
	}

	// Privacy: in the export, gone after the erasure.
	raw, _ := json.Marshal(gooPersonalDataExporter(ctx, srv, "ada@example.test"))
	for _, want := range []string{"10000000146", "4840847211", "Beşiktaş"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("export lacks %s", want)
		}
	}
	if _, err := srv.store.Pool.Exec(ctx, `UPDATE goo_orders SET status = 'completed'`); err != nil {
		t.Fatal(err)
	}
	_ = srv.gooSetOpts(ctx, map[string]any{"erasure_request_removes_order_data": true})
	if r := gooPersonalDataEraser(ctx, srv, "ada@example.test"); r.Err != nil {
		t.Fatal(r.Err)
	}
	var left int
	if err := srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM goo_orders WHERE meta::text LIKE '%10000000146%' OR meta::text LIKE '%4840847211%' OR meta::text LIKE '%tax_office%'`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d orders keep the numbers after the erasure (%v)", left, err)
	}
}

// The numbers are kept with the customer's address, and My account checks them the same way.
func TestGooInvoiceFieldsAccount(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{gooInvoiceFieldsOption: "required", "checkout_company_field": "hidden"}); err != nil {
		t.Fatal(err)
	}
	page := base + "/my-account/edit-address/billing/"
	_, body, _ := get(t, c, page)
	form := gooBrowserForm(t, body)
	for k, v := range map[string]string{"billing_first_name": "Ayşe", "billing_last_name": "Yılmaz", "billing_country": "TR", "billing_state": "TR34", "billing_address_1": "Moda Cd. 1",
		"billing_city": "Kadıköy", "billing_postcode": "34710", "billing_phone": "05550000000", "billing_email": "ayse@example.test", "billing_invoice_type": "individual"} {
		form.Set(k, v)
	}
	post(t, c, page, form)
	if _, body, _ = get(t, c, page); !strings.Contains(body, "Turkish identity number</strong> is a required field") {
		t.Error("the required number was not asked for")
	}
	form.Set("billing_identity_number", "10000000146")
	post(t, c, page, form)
	if _, body, _ = get(t, c, page); !strings.Contains(body, `value="10000000146"`) {
		t.Error("the number was not kept")
	}
	// The company name is asked for although the shop hides the field.
	form.Set("billing_invoice_type", "company")
	form.Set("billing_tax_office", "Kadıköy")
	form.Set("billing_tax_number", "4840847211")
	post(t, c, page, form)
	if _, body, _ = get(t, c, page); !strings.Contains(body, "Company name</strong> is a required field") || !strings.Contains(body, `id="billing_company_field"`) {
		t.Error("a company without a name")
	}
}

// Fields and checks of a plugin.
func TestGooPluginBillingFields(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "E-kitap", 10, func(p *gooProduct) { p.Virtual = true })
	_ = srv.gooSetOpts(ctx, map[string]any{"goo_test_settings": map[string]any{"enabled": "yes"}})
	srv.plugins.hooks.AddFilter("woocommerce_billing_fields", 10, func(_ context.Context, v any, _ ...any) any {
		return append(gooList(v), map[string]any{"key": "billing_delivery_day", "label": "Delivery <day>", "type": "select", "required": true,
			"options": []any{map[string]any{"value": "mon", "label": "Monday"}, map[string]any{"value": "tue", "label": "Tuesday"}}},
			map[string]any{"key": "billing_email", "label": "Taken"}, map[string]any{"key": "account_password", "label": "Not a billing field"})
	})
	srv.plugins.hooks.AddFilter("woocommerce_after_checkout_validation", 10, func(_ context.Context, v any, args ...any) any {
		if f := gooObj(args[0]); f["account_password"] != nil {
			t.Error("the password goes to plugins")
		} else if f["billing_city"] == "Nowhere" {
			return append(gooList(v), "We do not deliver <b>there</b>.")
		}
		return v
	})
	c := gooFrontClient()
	get(t, c, base+"/?add-to-cart="+itoa64(p.ID))
	_, body, _ := get(t, c, base+"/checkout/")
	gooMustContain(t, "checkout", body, `<select name="billing_delivery_day"`, "Delivery &lt;day&gt;", ">Tuesday</option>")
	if strings.Contains(body, "Not a billing field") || strings.Contains(body, "Taken") {
		t.Error("a plugin replaced a field of the shop")
	}
	send := func(k, v string) map[string]any {
		form := gooFrontCheckoutForm(gooHidden(t, body, "woocommerce-process-checkout-nonce"))
		form.Set("billing_delivery_day", "tue")
		form.Set("createaccount", "1")
		form.Set("account_password", "S3cret-passw0rd!")
		form.Set(k, v)
		return gooFrontAjax(t, c, base, "checkout", url.Values(form))
	}
	if res := send("billing_delivery_day", "sun"); !strings.Contains(gooStr(res["messages"]), "is not valid") {
		t.Errorf("a value the plugin does not offer: %v", res)
	}
	if res := send("billing_city", "Nowhere"); !strings.Contains(gooStr(res["messages"]), "We do not deliver &lt;b&gt;there") {
		t.Errorf("the plugin's check: %v", res)
	}
	if res := send("billing_city", "Springfield"); res["result"] != "success" {
		t.Fatalf("order: %v", res)
	}
	var id int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT max(id) FROM goo_orders`).Scan(&id)
	o, err := srv.gooGetOrder(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if r := gooOrderInvoiceRows(o, true); len(r) != 1 || r[0] != (gooKV{"Delivery <day>", "Tuesday"}) {
		t.Errorf("stored: %v", o.Meta)
	}
}
