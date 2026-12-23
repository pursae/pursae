package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The way of the shop and of the customer: the module gives a sample, asks nobody before the shop says so,
// then takes an order only with consent, and the accepted copy is in the order, the mail and the download.
func TestGooSalesContracts(t *testing.T) {
	base, admin, srv := gooSite(t)
	gooTRSetup(t, srv)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Bakır Cezve", 250, func(p *gooProduct) { p.Virtual = true })
	if err := srv.gooSetOpts(ctx, map[string]any{"goo_test_settings": map[string]any{"enabled": "yes"}, "default_country": "TR:TR34", "store_address": "Moda Cd. 5", gooInvoiceFieldsOption: "optional"}); err != nil {
		t.Fatal(err)
	}
	gooExtSwitch(t, srv, gooContractsKey, true)
	if txt := srv.gooExtString(gooContractsKey, "contract_text"); !strings.Contains(txt, "ÖRNEK METİN") || !strings.Contains(txt, "<h3>1. Taraflar</h3>") || strings.Contains(txt, "The ") {
		t.Fatalf("the sample is not in the site's language: %s", txt)
	}
	if v := srv.gooExtString(gooContractsKey, "seller"); !strings.Contains(v, "Moda Cd. 5") {
		t.Errorf("seller: %s", v)
	}
	form := func(body string) url.Values {
		f := gooFrontCheckoutForm(gooHidden(t, body, "woocommerce-process-checkout-nonce"))
		for k, v := range map[string]string{"billing_country": "TR", "billing_state": "TR34", "billing_city": "Kadıköy", "billing_postcode": "34710", "billing_first_name": "Ayşe {items}",
			"billing_last_name": "<b>Yılmaz</b>", "billing_invoice_type": "individual", "billing_identity_number": "10000000146"} {
			f.Set(k, v)
		}
		return f
	}
	c := gooFrontClient()
	get(t, c, base+"/?add-to-cart="+itoa64(p.ID))
	_, body, _ := get(t, c, base+"/checkout/")
	if strings.Contains(body, gooContractsField) {
		t.Fatal("the sample is shown before the shop turned it on")
	}

	// The shop turns it on in the settings.
	page := base + "/wp-admin/goocommerce?page=ext&ext=" + gooContractsKey
	set := gooStoreGet(t, admin, page)
	f := gooBrowserForm(t, set)
	f.Set("show", "1")
	f.Set("seller", "Kahve Ltd.\nModa Cd. 5")
	f.Set("info_text", "<h3>Satıcı</h3>\n\n{seller}\n\n{buyer}\n\n{items}\n\n{totals}<script>alert(1)</script>")
	f.Set("contract_text", "Sipariş: {date}, {buyer_name}, {order_total}")
	post(t, admin, page, f)
	if !srv.gooContractsOn() {
		t.Fatalf("the setting was not saved: %v", srv.gooExtSettings(gooContractsKey))
	}
	_, body, _ = get(t, c, base+"/checkout/")
	gooMustContain(t, "checkout", body, "<summary>Ön bilgilendirme formu</summary>", "<summary>Mesafeli satış sözleşmesi</summary>", `name="goo_contracts"`, "Kahve Ltd.<br />Moda Cd. 5", "<li>Bakır Cezve × 1: ")
	if strings.Contains(body, "alert(1)</script>") {
		t.Error("a script of the text is on the page")
	}
	// An opened text has what the form says now.
	fm := form(body)
	nonce := srvReviewNonce(t, body)
	res := gooFrontAjax(t, c, base, "contracts", url.Values{"security": {nonce}, "post_data": {fm.Encode()}})
	docs, _ := json.Marshal(res["documents"])
	var list []string
	_ = json.Unmarshal(docs, &list)
	if len(list) != 2 || !strings.Contains(list[0], "Ayşe {items} &lt;b&gt;Yılmaz&lt;/b&gt;<br />") || !strings.Contains(list[0], "10000000146") {
		t.Errorf("opened: %q", list)
	}
	// No consent, no order.
	if res := gooFrontAjax(t, c, base, "checkout", fm); res["result"] == "success" || !strings.Contains(gooStr(res["messages"]), "sözleşmeleri okuyup") {
		t.Fatalf("without consent: %v", res)
	}
	fm.Set(gooContractsField, "1")
	if res := gooFrontAjax(t, c, base, "checkout", fm); res["result"] != "success" {
		t.Fatalf("with consent: %v", res)
	}
	var id int64
	_ = srv.store.Pool.QueryRow(ctx, `SELECT max(id) FROM goo_orders`).Scan(&id)
	o, err := srv.gooGetOrder(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	accepted, consent, at := gooContractsOf(o)
	if len(accepted) != 2 || at.IsZero() || !strings.Contains(consent, "kabul ediyorum") || !strings.Contains(accepted[1].HTML, "Ayşe {items}") {
		t.Fatalf("stored: %v %q %v", accepted, consent, at)
	}

	// Later changes of the texts do not change the accepted copy.
	st := srv.gooExtSettings(gooContractsKey)
	st["info_text"] = "Yeni metin"
	_ = srv.gooSetOpts(ctx, map[string]any{"ext_" + gooContractsKey + "_settings": st})
	files := gooContractsAttach(srv, ctx, "customer_processing_order", o)
	pdf := files["contracts-"+o.Number()+".pdf"]
	if pdf == nil {
		t.Fatalf("mail attachments: %d", len(files))
	}
	text := gooPDFText(t, pdf)
	for _, want := range []string{"Ön bilgilendirme formu", "Satıcı", "Kahve Ltd.", "• Bakır Cezve × 1: ", "Kabul tarihi: ", "kabul ediyorum"} {
		if !strings.Contains(text, want) {
			t.Errorf("the PDF lacks %q: %s", want, text)
		}
	}
	if strings.Contains(text, "Yeni metin") {
		t.Error("the copy has the new text")
	}
	if gooContractsAttach(srv, ctx, "customer_note", o) != nil {
		t.Error("attached to a mail that was not chosen")
	}
	// The order screen links it; the customer's link needs the key.
	gooMustContain(t, "order screen", gooStoreGet(t, admin, base+"/wp-admin/goocommerce?page=orders&action=edit&id="+itoa64(id)), "/?goo-contracts="+itoa64(id))
	if code, _, _ := get(t, gooFrontClient(), base+"/?goo-contracts="+itoa64(id)+"&key=wrong"); code != http.StatusForbidden {
		t.Errorf("a stranger gets %d", code)
	}
	resp, err := gooFrontClient().Get(base + gooContractsURL(o))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if data, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(data), "%PDF") {
		t.Errorf("download: %d", resp.StatusCode)
	}

	// An order the shop made asks on its payment page.
	made := gooTestOrder(t, srv, p, 1)
	pay := srv.gooOrderPayURL(ctx, made)
	pay = base + pay[strings.Index(pay[8:], "/")+8:]
	v := gooFrontClient()
	_, body, _ = get(t, v, pay)
	gooMustContain(t, "pay page", body, `name="goo_contracts"`)
	pf := url.Values{"woocommerce_pay": {"1"}, "order_id": {itoa64(made.ID)}, "key": {made.OrderKey}, "payment_method": {"goo_test"}, "woocommerce-pay-nonce": {gooHidden(t, body, "woocommerce-pay-nonce")}}
	post(t, v, pay, pf)
	if made, _ = srv.gooGetOrder(ctx, made.ID); made.IsPaid() || gooContractsURL(made) != "" {
		t.Error("paid without consent")
	}
	pf.Set(gooContractsField, "1")
	post(t, v, pay, pf)
	if made, _ = srv.gooGetOrder(ctx, made.ID); gooContractsURL(made) == "" {
		t.Error("the accepted copy of a paid order is missing")
	}

	// Privacy.
	raw, _ := json.Marshal(gooPersonalDataExporter(ctx, srv, "ada@example.test"))
	if !strings.Contains(string(raw), "Ön bilgilendirme formu (") {
		t.Error("the export lacks the contracts")
	}
	_, _ = srv.store.Pool.Exec(ctx, `UPDATE goo_orders SET status = 'completed'`)
	_ = srv.gooSetOpts(ctx, map[string]any{"erasure_request_removes_order_data": true})
	if r := gooPersonalDataEraser(ctx, srv, "ada@example.test"); r.Err != nil {
		t.Fatal(r.Err)
	}
	if o, _ = srv.gooGetOrder(ctx, id); gooContractsURL(o) != "" {
		t.Error("the erased order keeps the contracts")
	}
}

// The text of the terms box is the shop's.
func TestGooTermsCheckboxText(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Mug", 10, nil)
	var page int64
	if err := srv.store.Pool.QueryRow(ctx, `INSERT INTO posts (type, status, title, slug, content) VALUES ('page', 'publish', 'Terms', 'terms', '') RETURNING id`).Scan(&page); err != nil {
		t.Fatal(err)
	}
	_ = srv.gooSetOpts(ctx, map[string]any{"terms_page_id": page})
	c := gooFrontClient()
	get(t, c, base+"/?add-to-cart="+itoa64(p.ID))
	_, body, _ := get(t, c, base+"/checkout/")
	gooMustContain(t, "default", body, `I have read and agree to the website <a href="`, `>terms and conditions</a></span>`)
	_ = srv.gooSetOpts(ctx, map[string]any{"checkout_terms_and_conditions_checkbox_text": "I accept the [terms] of the club<script>x</script>"})
	_, body, _ = get(t, c, base+"/checkout/")
	gooMustContain(t, "own text", body, `translate="no">I accept the <a href="`, `</a> of the club`)
	if strings.Contains(body, "club<script>") {
		t.Error("a script in the text")
	}
}

func srvReviewNonce(t *testing.T, body string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, `"update_order_review_nonce":"`)
	if !ok {
		t.Fatal("no review nonce on the page")
	}
	n, _, _ := strings.Cut(rest, `"`)
	return n
}
