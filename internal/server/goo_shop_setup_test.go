package server

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// gooBrowserForm reads the fields a browser would send for the settings form of a page: the selected
// option of a select, or its first one when none is selected.
func gooBrowserForm(t *testing.T, body string) url.Values {
	t.Helper()
	f := url.Values{}
	for _, m := range regexp.MustCompile(`<input\b[^>]*>`).FindAllString(body, -1) {
		attr := func(k string) string {
			if v := regexp.MustCompile(`\b` + k + `="([^"]*)"`).FindStringSubmatch(m); v != nil {
				return html.UnescapeString(v[1])
			}
			return ""
		}
		if typ := attr("type"); attr("name") == "" || typ == "submit" || (typ == "checkbox" || typ == "radio") && !strings.Contains(m, "checked") {
			continue
		}
		f.Add(attr("name"), attr("value"))
	}
	for _, m := range regexp.MustCompile(`(?s)<select\b[^>]*\bname="([^"]+)"([^>]*)>(.*?)</select>`).FindAllStringSubmatch(body, -1) {
		opts := regexp.MustCompile(`<option\b[^>]*value="([^"]*)"([^>]*)>`).FindAllStringSubmatch(m[3], -1)
		val, found := "", false
		for _, o := range opts {
			if strings.Contains(o[2], "selected") {
				val, found = o[1], true
				if strings.Contains(m[2], "multiple") {
					f.Add(html.UnescapeString(m[1]), html.UnescapeString(o[1]))
				}
			}
		}
		if strings.Contains(m[2], "multiple") {
			continue
		}
		if !found && len(opts) > 0 {
			val = opts[0][1]
		}
		f.Set(html.UnescapeString(m[1]), html.UnescapeString(val))
	}
	return f
}

// A shop whose stored country has no province (what a Turkish install stores) showed "Afghanistan", and
// saving any other setting stored it.
func TestGooSettingsKeepCountryWithoutState(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	page := base + "/wp-admin/goocommerce?page=settings&tab=general"
	for _, stored := range []string{"TR", "TR:TR34", "US", "DE", "AF", "XX"} {
		if err := srv.gooSetOpts(ctx, map[string]any{"default_country": stored}); err != nil {
			t.Fatal(err)
		}
		f := gooBrowserForm(t, gooStoreGet(t, c, page))
		if got := f.Get("woocommerce_default_country"); got != stored {
			t.Errorf("stored %q: the form sends %q", stored, got)
		}
		f.Set("woocommerce_store_city", "Bursa")
		gooStorePost(t, c, page, f)
		if got := srv.gooOptString("default_country"); got != stored {
			t.Errorf("stored %q became %q after saving the city", stored, got)
		}
	}
	// Nothing stored: a prompt, not the first country.
	if opts := string(gooCountryStateOptions("")); !strings.HasPrefix(opts, `<option value="" selected="selected">`) {
		t.Errorf("empty country: %.120s", opts)
	}
}

// The module's panel was printed inside the panel of the product screen and stayed hidden.
func TestGooPreOrderPanelNotNested(t *testing.T) {
	base, c, srv := gooSite(t)
	if err := srv.gooSetExtension(context.Background(), gpreKey, true); err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Coming Soon", 10, nil)
	body := gooStoreGet(t, c, base+"/wp-admin/post?post="+itoa64(p.ID)+"&action=edit")
	if n := strings.Count(body, `id="wc_pre_orders_data"`); n != 1 {
		t.Errorf("wc_pre_orders_data printed %d times", n)
	}
	if !strings.Contains(body, `id="_wc_pre_orders_enabled"`) {
		t.Error("no pre-order fields")
	}
	// No module prints a panel of its own inside its tab.
	for _, pn := range gooProductPanels {
		if pn.Module != "" {
			_ = srv.gooSetExtension(context.Background(), pn.Module, true)
		}
		if out := string(pn.Render(srv, gxaCtx(nil, http.MethodGet, "/", nil), p)); strings.Contains(out, `class="panel`) {
			t.Errorf("panel %s prints a nested panel", pn.ID)
		}
	}
}

// The compare and wishlist pages printed their short code: their filters wanted a gin context, which a
// real page request does not pass.
func TestGooComparePagesRealRequest(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	for _, k := range []string{gooCmpKey, gooWLKey} {
		if err := srv.gooSetExtension(ctx, k, true); err != nil {
			t.Fatal(err)
		}
	}
	v := gooFrontClient()
	a, b := gooMakeSimple(t, srv, "Oak Chair", 10, nil), gooMakeSimple(t, srv, "Pine Chair", 20, nil)
	for _, p := range []*gooProduct{a, b} {
		if code, _, _ := post(t, v, base+"/", url.Values{"goo_module": {"compare"}, "goo_compare_action": {"add"}, "product_id": {itoa64(p.ID)}}); code >= 400 {
			t.Fatalf("add to compare: %d", code)
		}
	}
	for path, want := range map[string]string{"/compare/": "goo-compare-table", "/wishlist/": "goo-wishlist"} {
		code, body, _ := get(t, v, base+path)
		if code != http.StatusOK || strings.Contains(body, "[goocommerce_") || !strings.Contains(body, want) {
			t.Errorf("%s: %d, short code %v, %s %v", path, code, strings.Contains(body, "[goocommerce_"), want, strings.Contains(body, want))
		}
	}
	if _, body, _ := get(t, v, base+"/compare/"); !strings.Contains(body, "Oak Chair") || !strings.Contains(body, "Pine Chair") {
		t.Error("the compared products are missing")
	}
	// Another visitor does not get this one's list.
	if _, body, _ := get(t, gooFrontClient(), base+"/compare/"); strings.Contains(body, "Oak Chair") {
		t.Error("another visitor sees the list")
	}
}

// Units of refunds of cancelled orders were taken off the units sold, although the order itself no
// longer counted.
func TestGooAnalyticsRefundOfCancelledOrder(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Counted Cup", 10, nil)
	kept, gone := gooTestOrder(t, srv, p, 3), gooTestOrder(t, srv, p, 2)
	for _, o := range []*gooOrder{kept, gone} {
		if err := srv.gooSetStatus(ctx, o, "completed", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	items, _ := srv.gooOrderItems(ctx, gone.ID)
	if _, err := srv.gooCreateRefund(ctx, gone, 20, "", []gooRefundLine{{ItemID: items[0].ID, Qty: 2, Total: 20}}, false, false, 1); err != nil {
		t.Fatal(err)
	}
	if gone, _ = srv.gooGetOrder(ctx, gone.ID); gone.Status != "cancelled" {
		if err := srv.gooSetStatus(ctx, gone, "cancelled", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	from, to := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	if r := srv.gooTotals(ctx, from, to); r.Items != 3 || r.RefundedItems != 0 || r.Orders != 1 {
		t.Errorf("totals: %d orders, %d items, %d refunded items", r.Orders, r.Items, r.RefundedItems)
	}
	if r := srv.gooTotalsByInterval(ctx, []gooInterval{{Start: from, End: to}}); r[0].Items != 3 || r[0].RefundedItems != 0 {
		t.Errorf("interval: %d items, %d refunded items", r[0].Items, r[0].RefundedItems)
	}
	// A refund of an order that still counts is taken off.
	items, _ = srv.gooOrderItems(ctx, kept.ID)
	if _, err := srv.gooCreateRefund(ctx, kept, 10, "", []gooRefundLine{{ItemID: items[0].ID, Qty: 1, Total: 10}}, false, false, 1); err != nil {
		t.Fatal(err)
	}
	if r := srv.gooTotals(ctx, from, to); r.RefundedItems != 1 {
		t.Errorf("refunded items: %d", r.RefundedItems)
	}
}

// gooUploadCSV sends a product file the way the importer's first screen does, without a delimiter.
func gooUploadCSV(t *testing.T, c *http.Client, base string, data []byte) string {
	t.Helper()
	_, page, _ := get(t, c, base+"/wp-admin/edit?post_type=product&page=product_importer")
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("import", "products.csv")
	_, _ = fw.Write(data)
	_ = mw.WriteField("_wpnonce", formNonce(t, page))
	_ = mw.WriteField("step", "mapping")
	_ = mw.WriteField("delimiter", "")
	mw.Close()
	resp, err := c.Post(base+"/wp-admin/goocommerce?page=product_importer", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(resp.Body)
	return out.String()
}

// gooImportForm is the mapping screen's form as the browser sends it.
func gooImportForm(t *testing.T, body, step string) url.Values {
	t.Helper()
	i := strings.Index(body, `id="goo-importer-mapping"`)
	if i < 0 {
		t.Fatalf("no mapping form: %.600s", body)
	}
	body = body[i:]
	f := gooBrowserForm(t, body[:strings.Index(body, "</form>")])
	f.Set("step", step)
	return f
}

func TestGooCSVTurkishFile(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"price_thousand_sep": ".", "price_decimal_sep": ",", "manage_stock": true}); err != nil {
		t.Fatal(err)
	}
	imp := base + "/wp-admin/goocommerce?page=product_importer"

	// What WooCommerce writes on a Turkish shop.
	wc := "\ufeffKimlik,Tür,\"Stok kodu (SKU)\",İsim,Yayımlanmış,\"Öne çıkan?\",\"Kısa açıklama\",Stokta?,Stok,\"Ağırlık (kg)\",\"İndirimli satış fiyatı\",\"Normal fiyat\",Kategoriler,\"Nitelik 1 ismi\",\"Nitelik 1 değer(ler)i\",\"Nitelik 1 görünür\"\n" +
		"501,simple,WC-1,WooCommerce Ürünü,1,1,kısa,1,7,\"0,5\",,\"129,90\",Mutfak,Renk,\"Kırmızı, Mavi\",1\n"
	_, done, _ := post(t, c, imp, gooImportForm(t, gooUploadCSV(t, c, base, []byte(wc)), "import"))
	if !strings.Contains(done, "Import complete!") {
		t.Fatalf("import: %.900s", done)
	}
	p, err := srv.gooGetProduct(ctx, srv.gooRefID(ctx, "WC-1", nil))
	if err != nil || p.Name != "WooCommerce Ürünü" || p.RegularPrice == nil || *p.RegularPrice != 129.9 || p.StockQuantity == nil || *p.StockQuantity != 7 || !p.Featured || p.Weight != "0.5" {
		t.Fatalf("product: %v %+v", err, p)
	}
	if len(p.Attributes) != 1 || p.Attributes[0].Name != "Renk" || len(p.Attributes[0].Options) != 2 {
		t.Errorf("attributes: %+v", p.Attributes)
	}

	// A spreadsheet file: semicolons, typed titles, Windows character set, grouped prices.
	xls := []byte("\xddsim;SKU;F\xddYAT;\xddndirimli fiyat;Stok\r\n\xddpek \xdeal;SAL-1;1.249;999,90;8\r\nBak\xfdr Cezve;CEZ-1;12.500,00;;3\r\n")
	_ = srv.settings.Set(ctx, map[string]any{"WPLANG": "tr_TR"})
	body := gooUploadCSV(t, c, base, xls)
	f := gooImportForm(t, body, "batch")
	if f.Get("delimiter") != ";" {
		t.Errorf("delimiter %q", f.Get("delimiter"))
	}
	_, out, _ := post(t, c, imp, f)
	var r map[string]any
	if err := json.Unmarshal([]byte(out), &r); err != nil || r["imported"] != float64(2) || r["done"] != true {
		t.Fatalf("batch: %v %.400s", err, out)
	}
	p, err = srv.gooGetProduct(ctx, srv.gooRefID(ctx, "SAL-1", nil))
	if err != nil || p.Name != "İpek Şal" || *p.RegularPrice != 1249 || p.SalePrice == nil || *p.SalePrice != 999.9 {
		t.Fatalf("spreadsheet product: %v %+v", err, p)
	}
	if p, _ = srv.gooGetProduct(ctx, srv.gooRefID(ctx, "CEZ-1", nil)); p == nil || *p.RegularPrice != 12500 {
		t.Errorf("grouped price: %+v", p)
	}
	_ = srv.settings.Set(ctx, map[string]any{"WPLANG": ""})

	// Nothing recognised: a warning on the mapping screen and no "Import complete!".
	body = gooUploadCSV(t, c, base, []byte("Foo,Bar\n1,2\n3,4\n"))
	if !strings.Contains(body, "None of the column titles was recognised.") {
		t.Error("no warning on the mapping screen")
	}
	_, done, _ = post(t, c, imp, gooImportForm(t, body, "import"))
	if !strings.Contains(done, "No product was imported.") || strings.Contains(done, "Import complete!</") || strings.Contains(done, "dashicons-yes-alt") {
		t.Errorf("empty import reports success: %.900s", done[strings.Index(done, "woocommerce-importer"):])
	}
}

func TestGooCSVTitles(t *testing.T) {
	_, _, srv := gooSite(t)
	for title, want := range map[string]string{"Name": "name", "Regular price": "regular_price", "Attribute 2 value(s)": "attributes:value2", "NORMAL FİYAT": "regular_price",
		"KATEGORİLER": "category_ids", "Ön Siparişe İzin Ver?": "backorders", "Ayrı ayrı mı satılıyor?": "sold_individually", "Uzunluk (cm)": "length", "Çapraz Satışlar": "cross_sell_ids",
		"Nitelik 3 varsayılan": "attributes:default3", "Nitelik 1 genel": "attributes:taxonomy1", "İndirme 2 ismi": "downloads:name2", "İndirme 2 URL'si": "downloads:url2",
		"1 kimliğini indir": "downloads:id1", "Meta: _x": "meta:_x", "Harici URL": "product_url", "İndirimli fiyatın başladığı tarih": "date_on_sale_from", "Foo": ""} {
		if got := srv.gooCSVHeaderKey(title); got != want {
			t.Errorf("%q → %q, want %q", title, got, want)
		}
	}
	for data, want := range map[string]string{"Name,SKU\n": ",", "Name;SKU;\"a,b\"\n": ";", "Name\tSKU\n": "\t", "Name|SKU\n": "|", "Name\n": ",", "Ad;Fiyat, KDV dahil;Stok\n": ";"} {
		if got := srv.gooCSVDetect([]byte(data)); got != want {
			t.Errorf("%q: delimiter %q, want %q", data, got, want)
		}
	}
	for v, want := range map[string]bool{"1.249": true, "12.500.000": true, "0.125": false, "1.25": false, "1249": false, "1.2495": false, "1.249,50": false} {
		if got := gooCSVThousands(v, ".", 2); got != want {
			t.Errorf("thousands %q: %v", v, got)
		}
	}
	if gooCSVThousands("1.249", ",", 2) || gooCSVThousands("1.249", ".", 3) {
		t.Error("a dot is a decimal point there")
	}
}

// Placed orders and failed attempts of guests have limits of their own.
func TestGooGuestLimitsApart(t *testing.T) {
	base, c, srv := gooSite(t)
	gooRealThrottles(srv)
	ctx := context.Background()
	gxaEnableGateways(t, srv)
	if err := srv.gooSetOpts(ctx, map[string]any{"guest_checkout_limit": float64(14)}); err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Popular Pen", 5, func(p *gooProduct) { p.Virtual = true })
	order := func(ip string, sold bool) []string {
		t.Helper()
		cc := gxaCtx(nil, http.MethodPost, "/", nil)
		cc.Request.RemoteAddr = ip + ":1000"
		if _, err := srv.gooCartFor(cc).Add(cc, p.ID, 1, 0, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		if sold { // sold out between the cart and the order
			srv.gooCartFor(cc).Items[0].product.StockStatus = "outofstock"
			q := *p
			q.StockStatus = "outofstock"
			if err := srv.gooSaveProduct(ctx, &q, 1); err != nil {
				t.Fatal(err)
			}
			defer func() {
				q.StockStatus = "instock"
				if err := srv.gooSaveProduct(ctx, &q, 1); err != nil {
					t.Fatal(err)
				}
			}()
		}
		_, _, errs := srv.gooProcessCheckout(cc, gxaCheckoutForm("pop@example.test", "cheque"))
		return errs
	}
	if gooStoreGet(t, c, base+"/wp-admin/goocommerce?page=orders") == "" || strings.Contains(gooStoreGet(t, c, base+"/wp-admin/goocommerce?page=orders"), "Guest checkouts were refused") {
		t.Error("notice shown before the limit was reached")
	}
	for i := range 14 {
		if errs := order("198.51.100.7", false); len(errs) > 0 {
			t.Fatalf("order %d: %v", i+1, errs)
		}
	}
	if errs := order("198.51.100.7", false); len(errs) != 1 || errs[0] != gooThrottledMsg {
		t.Fatalf("15th order not limited: %v", errs)
	}
	if errs := order("198.51.100.8", false); len(errs) > 0 {
		t.Fatalf("another address: %v", errs)
	}
	if !strings.Contains(gooStoreGet(t, c, base+"/wp-admin/goocommerce?page=orders"), "Guest checkouts were refused") {
		t.Error("no notice on the Orders screen")
	}
	// Failures: the limiter itself, 10 whatever the setting says.
	l := srv.gooGuestCheckoutLimits()
	for i := range gooGuestFailures {
		done, ok := srv.gooGuestCheckoutStart(ctx, "198.51.100.9")
		if !ok {
			t.Fatalf("attempt %d refused", i+1)
		}
		done(false)
	}
	if _, ok := srv.gooGuestCheckoutStart(ctx, "198.51.100.9"); ok {
		t.Error("the 11th attempt after 10 failures went through")
	}
	if l.placed.Blocked("198.51.100.9") || len(l.placed.fails["198.51.100.9"]) != 0 {
		t.Error("failures use up orders")
	}
	// Attempts in progress count for both limits.
	n := 0
	for range 50 {
		if _, ok := srv.gooGuestCheckoutStart(ctx, "198.51.100.10"); ok {
			n++
		}
	}
	if n != gooGuestFailures {
		t.Errorf("%d checkouts in parallel", n)
	}
}

func TestGooShipmentTracking(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Parcel", 10, nil)
	o := gooTestOrder(t, srv, p, 1)
	if err := srv.gooSetStatus(ctx, o, "processing", "", ""); err != nil {
		t.Fatal(err)
	}
	page := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	send := func(set url.Values) string {
		t.Helper()
		f := gooOrderForm(t, gooStoreGet(t, c, page))
		for k, v := range set {
			f[k] = v
		}
		_, _, loc := post(t, c, page, f)
		return loc
	}
	before := len(mailJobs(t, srv))
	if loc := send(url.Values{"goo_do": {"add_tracking"}, "tracking_provider": {"yurtici-kargo"}, "tracking_number": {" 1234 5/6 "}, "tracking_date": {"2026-12-20"}, "tracking_notify": {"1"}}); !strings.Contains(loc, "goo-msg=") {
		t.Fatalf("add: %s", loc)
	}
	o, _ = srv.gooGetOrder(ctx, o.ID)
	list := srv.gooTrackings(o)
	if len(list) != 1 || list[0].Carrier != "Yurtiçi Kargo" || list[0].Number != "1234 5/6" || !strings.HasSuffix(list[0].URL, "?code=1234+5%2F6") || list[0].Date.Format("2006-01-02") != "2026-12-20" {
		t.Fatalf("stored: %+v", list)
	}
	jobs := mailJobs(t, srv)
	if len(jobs) != before+1 {
		t.Fatalf("%d mails for the customer", len(jobs)-before)
	}
	raw, _ := json.Marshal(jobs[len(jobs)-1])
	for _, want := range []string{"1234 5/6", "Yurti", "yurticikargo.com"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the mail lacks %q", want)
		}
	}
	// Another carrier, no mail; a link that is not http is refused, and so is an empty number.
	if loc := send(url.Values{"goo_do": {"add_tracking"}, "tracking_provider": {""}, "custom_tracking_provider": {"Bisikletli <Kurye>"}, "custom_tracking_link": {"javascript:alert(1)"}, "tracking_number": {"B1"}}); !strings.Contains(loc, "goo-error=") {
		t.Errorf("javascript link accepted: %s", loc)
	}
	if loc := send(url.Values{"goo_do": {"add_tracking"}, "tracking_provider": {"yurtici-kargo"}, "tracking_number": {" "}}); !strings.Contains(loc, "goo-error=") {
		t.Errorf("empty number accepted: %s", loc)
	}
	if loc := send(url.Values{"goo_do": {"add_tracking"}, "tracking_provider": {""}, "custom_tracking_provider": {"Bisikletli <Kurye>"}, "custom_tracking_link": {"https://kurye.example/{number}"}, "tracking_number": {"B1"}}); !strings.Contains(loc, "goo-msg=") {
		t.Fatalf("custom carrier: %s", loc)
	}
	if n := len(mailJobs(t, srv)); n != before+1 {
		t.Errorf("a mail went out without the box ticked")
	}
	body := gooStoreGet(t, c, page)
	if !strings.Contains(body, `href="https://kurye.example/B1"`) || !strings.Contains(body, "Bisikletli &lt;Kurye&gt;") {
		t.Error("the box does not list the custom carrier")
	}
	// The customer's order page and the order mails show it, the shop's own mail does not need it.
	o, _ = srv.gooGetOrder(ctx, o.ID)
	_, view, _ := get(t, gooFrontClient(), base+"/checkout/order-received/"+itoa64(o.ID)+"/?key="+o.OrderKey)
	for _, want := range []string{"Shipment tracking", "Yurtiçi Kargo", `href="https://kurye.example/B1"`, "Bisikletli &lt;Kurye&gt;"} {
		if !strings.Contains(view, want) {
			t.Errorf("order page lacks %q", want)
		}
	}
	for id, want := range map[string]bool{"customer_completed_order": true, "new_order": false} {
		e, err := srv.gooRenderEmail(ctx, gooEmailDefByID(id), srv.gooEmailSettings(id), o, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(e.HTML, "https://kurye.example/B1") && strings.Contains(e.Plain, "https://kurye.example/B1"); got != want {
			t.Errorf("%s has the tracking link: %v", id, got)
		}
	}
	// REST: the key is readable, other private meta is not.
	o.Meta["_secret"] = "x"
	js, _ := json.Marshal(gooMetaJSON(o.Meta))
	if !strings.Contains(string(js), gooTrackingMeta) || strings.Contains(string(js), "_secret") {
		t.Errorf("REST meta: %s", js)
	}
	// Meta written elsewhere: bad links are dropped, entries without a number ignored.
	o.Meta[gooTrackingMeta] = []any{map[string]any{"tracking_number": "9", "custom_tracking_provider": "X", "custom_tracking_link": "javascript:alert(1)"}, map[string]any{"custom_tracking_provider": "Y"}, "junk"}
	if l := srv.gooTrackings(o); len(l) != 1 || l[0].URL != "" {
		t.Errorf("foreign meta: %+v", l)
	}
	// Remove both.
	for range 2 {
		o, _ = srv.gooGetOrder(ctx, o.ID)
		send(url.Values{"goo_do": {"delete_tracking:" + srv.gooTrackings(o)[0].ID}})
	}
	if o, _ = srv.gooGetOrder(ctx, o.ID); len(srv.gooTrackings(o)) != 0 {
		t.Error("tracking not removed")
	}
}

func TestGooCODFee(t *testing.T) {
	base, _, srv := gooSite(t)
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"goo_test_settings": map[string]any{"enabled": "yes"},
		"cod_settings": map[string]any{"enabled": "yes", "enable_for_virtual": "yes", "fee": "7.50"}}); err != nil {
		t.Fatal(err)
	}
	p := gooMakeSimple(t, srv, "Doorbell", 20, func(p *gooProduct) { p.Virtual = true })
	v := gooFrontClient()
	get(t, v, base+"/?add-to-cart="+itoa64(p.ID))
	_, body, _ := get(t, v, base+"/checkout/")
	// The page preselects the first method of the store: its fee is in the total from the start.
	if !strings.Contains(body, "Cash on delivery fee") || !strings.Contains(body, "27.50") {
		t.Error("the page preselects cash on delivery without its fee")
	}
	nonce := gooHidden(t, body, "woocommerce-process-checkout-nonce")
	sec := regexp.MustCompile(`"update_order_review_nonce":"([^"]+)"`).FindStringSubmatch(body)[1]
	// checkout.js sends the whole form, the nonce of the order submission included.
	review := func(method string) string {
		f := gooFrontCheckoutForm(nonce)
		f.Set("payment_method", method)
		r := gooFrontAjax(t, v, base, "update_order_review", url.Values{"security": {sec}, "post_data": {f.Encode()}})
		return r["fragments"].(map[string]any)[".woocommerce-checkout-review-order-table"].(string)
	}
	if out := review("cod"); !strings.Contains(out, "Cash on delivery fee") || !strings.Contains(out, "27.50") {
		t.Errorf("review with cod: %s", out)
	}
	if out := review("goo_test"); strings.Contains(out, "Cash on delivery fee") {
		t.Errorf("review with another method: %s", out)
	}
	// Submitting cod while the page showed the other method's total: refused once, with the new total.
	f := gooFrontCheckoutForm(nonce)
	f.Set("payment_method", "cod")
	res := gooFrontAjax(t, v, base, "checkout", f)
	if res["result"] != "failure" || !strings.Contains(html.UnescapeString(res["messages"].(string)), "27.50") {
		t.Fatalf("fee not shown before the order: %+v", res)
	}
	res = gooFrontAjax(t, v, base, "checkout", f)
	if res["result"] != "success" {
		t.Fatalf("checkout: %+v", res)
	}
	m := regexp.MustCompile(`order-received/(\d+)/`).FindStringSubmatch(res["redirect"].(string))
	o, err := srv.gooGetOrder(ctx, gooAtoi64(m[1]))
	if err != nil || o.Total != 27.5 || len(o.ItemsOf("fee")) != 1 || o.PaymentMethod != "cod" {
		t.Fatalf("order: %v %+v", err, o)
	}
	// Shown by the review: accepted at once.
	get(t, v, base+"/?add-to-cart="+itoa64(p.ID))
	_, body, _ = get(t, v, base+"/checkout/")
	nonce, sec = gooHidden(t, body, "woocommerce-process-checkout-nonce"), regexp.MustCompile(`"update_order_review_nonce":"([^"]+)"`).FindStringSubmatch(body)[1]
	review("goo_test")
	review("cod")
	f = gooFrontCheckoutForm(nonce)
	f.Set("payment_method", "cod")
	if res = gooFrontAjax(t, v, base, "checkout", f); res["result"] != "success" {
		t.Fatalf("the fee was on the page, the order was refused: %+v", res)
	}
	// Another method: no fee, no question.
	get(t, v, base+"/?add-to-cart="+itoa64(p.ID))
	_, body, _ = get(t, v, base+"/checkout/")
	res = gooFrontAjax(t, v, base, "checkout", gooFrontCheckoutForm(gooHidden(t, body, "woocommerce-process-checkout-nonce")))
	if res["result"] != "success" {
		t.Fatalf("test gateway: %+v", res)
	}
	// Not offered (virtual orders switched off): no fee, although it is still the chosen method.
	_ = srv.gooSetOpts(ctx, map[string]any{"cod_settings": map[string]any{"enabled": "yes", "enable_for_virtual": "no", "fee": "7.50"}})
	cc := gxaCtx(nil, http.MethodGet, "/", nil)
	cart := srv.gooCartFor(cc)
	cart.sess.Data.ChosenPayment = "cod"
	if _, err := cart.Add(cc, p.ID, 1, 0, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	cart.Calculate()
	if len(cart.Fees) != 0 {
		t.Errorf("fee of a method that is not offered: %+v", cart.Fees)
	}
}

// The order review refresh carries the nonce of the order submission (the script posts the whole form):
// its totals are what the customer sees. Installment surcharges use the same rule.
func TestGooTotalsShown(t *testing.T) {
	form := url.Values{"payment_method": {"iyzico"}, "woocommerce-process-checkout-nonce": {"x"}}
	c := gxaCtx(nil, http.MethodPost, "/?goo-ajax=checkout", form)
	_ = c.Request.ParseForm()
	cart := &gooCart{c: c}
	if gooTotalsShown(cart) {
		t.Error("the order submission counts as shown")
	}
	c.Set(gooReviewKey, true)
	if !gooTotalsShown(cart) {
		t.Error("the order review does not count as shown")
	}
	if !gooTotalsShown(&gooCart{c: gxaCtx(nil, http.MethodGet, "/checkout/", nil)}) {
		t.Error("the page itself does not count as shown")
	}
}
