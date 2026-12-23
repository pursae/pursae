package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestStorePagesFromCommandLine checks that a store opened from the command line gets its pages in
// the language of the site, as one opened in the admin does.
func TestStorePagesFromCommandLine(t *testing.T) {
	_, _, srv := newTestServer(t, false)
	gooTRSetup(t, srv)
	ctx := context.Background()
	cli := (&cliEnv{cfg: srv.cfg}).cliServer(ctx, srv.store, srv.settings)
	if err := cli.gooCreatePages(ctx, 0); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"shop": "Mağaza", "cart": "Sepet", "checkout": "Ödeme", "myaccount": "Hesabım"} {
		p, err := srv.store.GetPost(ctx, cli.gooPageID(key))
		if err != nil {
			t.Fatal(key, err)
		}
		if p.Title != want {
			t.Errorf("the %s page is called %q, want %q", key, p.Title, want)
		}
	}
}

// TestSiteDateBeforeLanguagesAreSetUp: Pursae Multi Language switched on, no language added yet: dates
// keep the language of the site.
func TestSiteDateBeforeLanguagesAreSetUp(t *testing.T) {
	base, c, srv := gooSite(t)
	gooTRSetup(t, srv)
	golylangToggle(t, c, base, "activate")
	ctx := context.Background()
	if n := len(srv.pllLanguages(ctx)); n != 0 {
		t.Skipf("%d languages after activation", n)
	}
	if got := srv.siteDate(ctx, time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC), "j F Y"); got != "23 Aralık 2026" {
		t.Errorf("siteDate = %q", got)
	}
}

// TestOrderNotesInTurkish checks the store's own notes on the order screen: the status names inside
// the sentence, the texts next to them, and the way a method is named in the list.
func TestOrderNotesInTurkish(t *testing.T) {
	base, c, srv := gooSite(t)
	ctx := context.Background()
	p := gooMakeSimple(t, srv, "Mug", 10, nil)
	o := gooTestOrder(t, srv, p, 1)
	for _, n := range []string{
		"Order status changed from Pending payment to On hold.",
		"Refund issued. Order status changed from On hold to Refunded.",
		"Order status changed from what the customer wrote",
	} {
		if err := srv.gooAddOrderNote(ctx, o, n, false, "Ada"); err != nil {
			t.Fatal(err)
		}
	}
	screen := base + "/wp-admin/goocommerce?page=orders&action=edit&id=" + itoa64(o.ID)
	if _, body, _ := get(t, c, screen); !strings.Contains(body, "Order status changed from Pending payment to On hold.") {
		t.Error("the note is not shown as stored on an English site")
	}
	gooTRSetup(t, srv)
	code, body, _ := get(t, c, screen)
	if code != http.StatusOK {
		t.Fatal(code)
	}
	gooTRWant(t, "the order screen", body, "Sipariş durumu değişti: Ödeme bekleniyor → Beklemede.", "Beklemede → İade edildi.", "Order status changed from what the customer wrote", "Notu sil")
	if _, list, _ := get(t, c, base+"/wp-admin/goocommerce?page=orders"); !strings.Contains(list, "Banka havalesi/EFT ile") {
		t.Error("the order list does not name the payment method in Turkish")
	}
	if strings.Contains(body, "from Pending payment to") || strings.Contains(body, "Pending payment →") {
		t.Error("a status name inside a note stayed English")
	}
}

// TestHelloPursaeSearchHeading: the theme's own words follow the language of the site.
func TestHelloPursaeSearchHeading(t *testing.T) {
	srv, base, _ := wbrStart(t)
	if err := srv.switchTheme(context.Background(), wbHelloSlug); err != nil {
		t.Fatal(err)
	}
	gooTRSetup(t, srv)
	page := bodyOf(anonGet(t, base+"/?s="+url.QueryEscape("hello")))
	if !strings.Contains(page, "Arama sonuçları: <span>hello</span>") {
		t.Errorf("the search heading is not in Turkish: %q", between(page, "<h1", "</h1>"))
	}
}
