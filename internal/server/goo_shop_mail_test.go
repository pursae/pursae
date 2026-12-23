package server

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/text/encoding/charmap"
)

var (
	gooPDFObjRe  = regexp.MustCompile(`(?s)(\d+) 0 obj\n(.*?)\nendobj\n`)
	gooPDFTextRe = regexp.MustCompile(`/F(\d) [\d.]+ Tf (?:[\d.\-]+ [\d.\-]+ Td )?(?:<([0-9A-F]*)>|\(((?:[^()\\]|\\.)*)\)) Tj|ET`)
)

// gooPDFObjects are a document's objects by number, streams unpacked.
func gooPDFObjects(t *testing.T, data []byte) map[int]string {
	t.Helper()
	out := map[int]string{}
	for _, m := range gooPDFObjRe.FindAllSubmatch(data, -1) {
		n, _ := strconv.Atoi(string(m[1]))
		body := m[2]
		if i := bytes.Index(body, []byte(">>\nstream\n")); i >= 0 && bytes.Contains(body[:i], []byte("/FlateDecode")) {
			zr, err := zlib.NewReader(bytes.NewReader(body[i+10:]))
			if err != nil {
				t.Fatalf("object %d: %v", n, err)
			}
			b, err := io.ReadAll(zr)
			if err != nil {
				t.Fatalf("object %d: %v", n, err)
			}
			body = append(append([]byte{}, body[:i+10]...), b...)
		}
		out[n] = string(body)
	}
	return out
}

// gooPDFText is a document's text as a reader copies it: one line per piece of text.
func gooPDFText(t *testing.T, data []byte) string {
	t.Helper()
	objs := gooPDFObjects(t, data)
	uni := map[string]map[string]string{} // font → code → text
	fonts := regexp.MustCompile(`/Font << (.*?) >>`).FindStringSubmatch(string(data))
	if fonts == nil {
		t.Fatal("no fonts")
	}
	for _, f := range regexp.MustCompile(`/F(\d) (\d+) 0 R`).FindAllStringSubmatch(fonts[1], -1) {
		n, _ := strconv.Atoi(f[2])
		m := regexp.MustCompile(`/ToUnicode (\d+) 0 R`).FindStringSubmatch(objs[n])
		if m == nil {
			continue
		}
		n, _ = strconv.Atoi(m[1])
		uni[f[1]] = map[string]string{}
		for _, c := range regexp.MustCompile(`(?m)^<([0-9A-F]+)> <([0-9A-F]{4})>$`).FindAllStringSubmatch(objs[n], -1) {
			r, _ := strconv.ParseInt(c[2], 16, 32)
			uni[f[1]][c[1]] = string(rune(r))
		}
	}
	var b strings.Builder
	for _, m := range gooPDFTextRe.FindAllStringSubmatch(string(data), -1) {
		switch {
		case m[0] == "ET":
			b.WriteString("\n")
		case m[2] != "":
			for i := 0; i+4 <= len(m[2]); i += 4 {
				r, ok := uni[m[1]][m[2][i:i+4]]
				if !ok {
					t.Fatalf("font F%s: no text for glyph %s", m[1], m[2][i:i+4])
				}
				b.WriteString(r)
			}
		case uni[m[1]] != nil:
			for _, c := range []byte(m[3]) {
				b.WriteString(uni[m[1]][strings.ToUpper(strconv.FormatInt(int64(c), 16))])
			}
		default:
			v, _ := charmap.Windows1252.NewDecoder().String(regexp.MustCompile(`\\(.)`).ReplaceAllString(m[3], "$1"))
			b.WriteString(v)
		}
	}
	return b.String()
}

// The embedded fonts: Turkish letters and the lira sign stay as they are, and a font program with the
// used letters only is still a valid TrueType font.
func TestGooPDFEmbeddedFont(t *testing.T) {
	const text = "Müşteri Kadıköy İĞÜŞÖÇ ₺1.249,90 → α Ж"
	p, err := gooPDFBuild(gooPDFA4W, gooPDFA4H, func(p *gooPDF) error {
		p.Title = "Fatura Şube"
		p.AddPage()
		p.Text(40, 40, 12, true, text)
		p.TextRight(300, 60, 9, false, text+"é") // é is a composite glyph
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	data := p.Bytes()
	gooPDFCheck(t, data)
	if got := gooPDFText(t, data); got != text+"\n"+text+"é\n" {
		t.Errorf("text: %q", got)
	}
	if len(data) > 60_000 {
		t.Errorf("%d bytes: the whole fonts were embedded", len(data))
	}
	if !bytes.Contains(data, []byte("/Title <FEFF00460061")) {
		t.Error("title is not UTF-16")
	}
	fonts := 0
	for _, o := range gooPDFObjects(t, data) {
		i := strings.Index(o, ">>\nstream\n")
		if i < 0 || !strings.Contains(o[:i], "/Length1") {
			continue
		}
		fonts++
		f, err := sfnt.Parse(append([]byte(o[i+10:]), make([]byte, 0)...))
		if err != nil && !strings.Contains(err.Error(), "cmap") {
			t.Errorf("font program: %v", err)
		}
		_ = f
	}
	if fonts != 2 {
		t.Errorf("%d font programs", fonts)
	}
	if w := p.Width("₺", 10, false); w != 6 {
		t.Errorf("width of the lira sign: %v", w)
	}
	// Western text needs none of it.
	p, _ = gooPDFBuild(gooPDFA4W, gooPDFA4H, func(p *gooPDF) error { p.Text(40, 40, 12, false, "Café – 12 €"); return nil })
	if data := p.Bytes(); bytes.Contains(data, []byte("FontFile2")) || gooPDFText(t, data) != "Café – 12 €\n" {
		t.Error("a Western document should use the standard fonts")
	}
	if dir := os.Getenv("PURSAE_TEST_PDF_DIR"); dir != "" {
		_ = os.WriteFile(dir+"/font.pdf", data, 0o644)
	}
}

func gooMailTestTaxOrder(t *testing.T, srv *Server) *gooOrder {
	t.Helper()
	ctx := context.Background()
	if err := srv.gooSetOpts(ctx, map[string]any{"calc_taxes": "yes", "tax_display_cart": "incl", "currency": "TRY", "currency_pos": "left",
		"price_thousand_sep": ".", "price_decimal_sep": ",", "default_country": "TR:TR34"}); err != nil {
		t.Fatal(err)
	}
	tax := func(id string, v float64) gooItemTaxes {
		return gooItemTaxes{Total: map[string]float64{id: v}, Subtotal: map[string]float64{id: v}}
	}
	o := &gooOrder{Status: "on-hold", Currency: "TRY", PaymentMethod: "bacs", PaymentMethodTitle: "Direct bank transfer",
		Billing: map[string]string{"first_name": "Ayşe", "last_name": "Yılmaz", "address_1": "Moda Cd. 1", "city": "Kadıköy", "state": "TR34", "postcode": "34710",
			"country": "TR", "email": "ayse@example.test"}, Meta: map[string]any{}}
	o.Items = append(o.Items,
		&gooOrderItem{Type: "line_item", Name: "İpek Şal", Quantity: 1, Subtotal: 100, SubtotalTax: 20, Total: 100, TotalTax: 20, Taxes: tax("1", 20), Meta: map[string]any{}},
		&gooOrderItem{Type: "line_item", Name: "Kitap", Quantity: 1, Subtotal: 50, SubtotalTax: 5, Total: 50, TotalTax: 5, Taxes: tax("2", 5), Meta: map[string]any{}},
		&gooOrderItem{Type: "shipping", Name: "Flat rate", Total: 10, TotalTax: 2, Taxes: tax("1", 2), Meta: map[string]any{"method_id": "flat_rate"}},
		&gooOrderItem{Type: "tax", Name: "TR-KDV-20", Meta: map[string]any{"rate_id": float64(1), "label": "KDV", "rate_percent": 20.0, "tax_amount": 20.0, "shipping_tax_amount": 2.0}},
		&gooOrderItem{Type: "tax", Name: "TR-KDV-10", Meta: map[string]any{"rate_id": float64(2), "label": "KDV %10", "rate_percent": 10.0, "tax_amount": 5.0, "shipping_tax_amount": 0.0}},
	)
	o.ShippingTotal, o.ShippingTax, o.CartTax, o.TotalTax, o.Total = 10, 2, 25, 27, 187
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestGooOrderMailPaymentAndTax(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	o := gooMailTestTaxOrder(t, srv)
	if err := srv.gooSetOpts(ctx, map[string]any{"bacs_settings": map[string]any{"enabled": "yes", "title": "Direct bank transfer", "instructions": "Write the order number <b>",
		"accounts": []any{map[string]any{"account_name": "Kahve Dükkânı Ltd.", "bank_name": "Örnek Bank", "iban": "TR00 0000 0000 0000 0000 0000 00"}}}}); err != nil {
		t.Fatal(err)
	}
	mail := func(id string) *gooEmail {
		t.Helper()
		e, err := srv.gooRenderEmail(ctx, gooEmailDefByID(id), srv.gooEmailSettings(id), o, nil)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := mail("customer_on_hold_order")
	for _, want := range []string{"Our bank details", "Kahve Dükkânı Ltd.", "IBAN: <strong>TR00 0000 0000 0000 0000 0000 00</strong>", "Write the order number &lt;b&gt;", "(includes "} {
		if !strings.Contains(e.HTML, want) {
			t.Errorf("on-hold mail lacks %q", want)
		}
	}
	for _, want := range []string{"IBAN: TR00 0000 0000 0000 0000 0000 00", "Write the order number <b>", "(includes ₺22,00 KDV, ₺5,00 KDV %10)"} {
		if !strings.Contains(e.Plain, want) {
			t.Errorf("plain on-hold mail lacks %q:\n%s", want, e.Plain)
		}
	}
	if e := mail("customer_invoice"); !strings.Contains(e.HTML, "IBAN: <strong>TR00") {
		t.Error("the invoice mail of an unpaid order lacks the bank account")
	}
	if e := mail("new_order"); strings.Contains(e.HTML, "Our bank details") {
		t.Error("the shop's own mail tells how to pay")
	}
	o.Status = "completed"
	if e := mail("customer_completed_order"); strings.Contains(e.HTML, "Our bank details") {
		t.Error("a paid order still asks for the transfer")
	}
	_ = srv.gooSetOpts(ctx, map[string]any{"tax_total_display": "single"})
	if e := mail("customer_completed_order"); !strings.Contains(e.Plain, "(includes ₺27,00 VAT)") {
		t.Errorf("tax as one total:\n%s", e.Plain)
	}
	_ = srv.gooSetOpts(ctx, map[string]any{"tax_display_cart": "excl"})
	if e := mail("customer_completed_order"); strings.Contains(e.Plain, "(includes") {
		t.Error("tax twice when prices are shown without it")
	}
}

func TestGooOrderMailDownloads(t *testing.T) {
	_, _, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "E-kitap", 10, func(p *gooProduct) {
		p.Virtual, p.Downloadable = true, true
		p.Downloads = []gooDownload{{ID: "f1", Name: "Kitap (PDF)", File: "https://files.example.test/kitap.pdf"}}
	})
	o := &gooOrder{Status: "on-hold", Currency: srv.gooCurrency(), PaymentMethod: "bacs", PaymentMethodTitle: "Direct bank transfer",
		Billing: map[string]string{"first_name": "Ali", "email": "ali@example.test"}, Meta: map[string]any{}, Total: 10}
	o.Items = append(o.Items, &gooOrderItem{Type: "line_item", Name: "E-kitap", ProductID: p.ID, Quantity: 1, Subtotal: 10, Total: 10, Meta: map[string]any{}})
	if err := srv.gooSaveOrder(ctx, o, true); err != nil {
		t.Fatal(err)
	}
	link := "download_file=" + itoa64(p.ID)
	render := func(id string) *gooEmail {
		t.Helper()
		e, err := srv.gooRenderEmail(ctx, gooEmailDefByID(id), srv.gooEmailSettings(id), o, nil)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	if e := render("customer_on_hold_order"); strings.Contains(e.HTML, link) {
		t.Error("the file is linked before the payment")
	}
	// The real way: the shop completes the order, and the mail that goes out has the link.
	if err := srv.gooSetStatus(ctx, o, "completed", "", ""); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, j := range mailJobs(t, srv) {
		if raw, _ := json.Marshal(j); strings.Contains(string(raw), "complete") {
			found = true
			if !strings.Contains(string(raw), link) || !strings.Contains(string(raw), "Kitap (PDF)") {
				t.Errorf("the completed mail has no download link: %s", raw)
			}
		}
	}
	if !found {
		t.Error("no completed mail")
	}
	if e := render("customer_refunded_order"); strings.Contains(e.HTML, link) {
		t.Error("the refund mail links the file")
	}
}

func TestGooPDFTurkishInvoice(t *testing.T) {
	_, _, srv := gooSite(t)
	gooTRSetup(t, srv)
	ctx := context.Background()
	o := gooMailTestTaxOrder(t, srv)
	gooExtSwitch(t, srv, gooPDFKey, true)
	_ = srv.gooSetOpts(ctx, map[string]any{"ext_pdf_invoices_settings": map[string]any{"shop_name": "Kahve Dükkânı", "not_fiscal": true}})
	data, err := srv.gooPDFRender(ctx, "invoice", []*gooOrder{o})
	if err != nil {
		t.Fatal(err)
	}
	gooPDFCheck(t, data)
	text := gooPDFText(t, data)
	if dir := os.Getenv("PURSAE_TEST_PDF_DIR"); dir != "" {
		_ = os.WriteFile(dir+"/fatura.pdf", data, 0o644)
	}
	for _, want := range []string{"FATURA\n", "Fatura numarası:\n", "Ayşe Yılmaz\n", "Kadıköy", "İpek Şal\n", "₺187,00", "₺27,00", "mali değeri yoktur", "Matrah\n",
		"KDV %20\n₺110,00\n₺22,00\n", "KDV %10\n₺50,00\n₺5,00\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("invoice lacks %q", want)
		}
	}
	for _, bad := range []string{"INVOICE", "Net total", "TL"} {
		if strings.Contains(text, bad) {
			t.Errorf("invoice has %q", bad)
		}
	}
	if t.Failed() {
		t.Log(text)
	}
	slip, err := srv.gooPDFRender(ctx, "packing-slip", []*gooOrder{o})
	if err != nil {
		t.Fatal(err)
	}
	if text := gooPDFText(t, slip); !strings.Contains(text, "PAKET LİSTESİ\n") || strings.Contains(text, "₺") {
		t.Errorf("packing slip: %s", text)
	}
}
