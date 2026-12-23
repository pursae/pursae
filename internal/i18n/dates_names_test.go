package i18n

import (
	"testing"
	"testing/fstest"
)

func trCatalog(t *testing.T, own string) *Catalog {
	t.Helper()
	return NewManager("", fstest.MapFS{"wpgo-tr_TR.json": {Data: []byte(own)}}).Catalog("tr_TR")
}

// Dates are written the way the language writes them, wherever the server put an English one.
func TestDatesInTheLanguagesOrder(t *testing.T) {
	c := trCatalog(t, `{"December":"Aralık","November":"Kasım","May":"Mayıs","April":"Nisan","Dec":"Ara","Nov":"Kas","Mar":"Mar","am":"öö","pm":"ös",
		"F j, Y":"j F Y","M j, Y":"j M Y","g:i a":"H:i","%1$s at %2$s":"%1$s, %2$s","added on %s":"%s tarihinde eklendi","Edit “%s”":"“%s” ögesini düzenle"}`)
	for in, want := range map[string]string{
		"December 22, 2026":                      "22 Aralık 2026",
		"Dec 2, 2026":                            "2 Ara 2026",
		"Nov 24":                                 "24 Kas",
		"November 24":                            "24 Kasım",
		"Mar 24":                                 "24 Mar",
		"May 5, 2026":                            "5 Mayıs 2026",
		"December 22, 2026 at 11:58 pm":          "22 Aralık 2026, 23:58",
		"December 22, 2026 @ 12:05 am":           "22 Aralık 2026 @ 00:05",
		"Dec 22, 2026 3:04:05 pm":                "22 Ara 2026 15:04:05",
		"Dec 22, 15:04":                          "22 Ara, 15:04",
		"added on December 22, 2026 at 11:58 pm": "22 Aralık 2026, 23:58 tarihinde eklendi",
		"Edit “May 5”":                           "“May 5” ögesini düzenle", // a title somebody typed
		"December 32, 2026":                      "December 32, 2026",
		"Version 5":                              "Version 5",
	} {
		if got := string(c.TranslateHTML([]byte("<p>" + in + "</p>"))); got != "<p>"+want+"</p>" {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
	de := NewManager("", fstest.MapFS{"wpgo-de_DE.json": {Data: []byte(`{"April":"April","Apr":"Apr.","F j, Y":"j. F Y","M j, Y":"j. M Y"}`)}}).Catalog("de_DE")
	for in, want := range map[string]string{"April 5, 2026": "5. April 2026", "Apr 5": "5. Apr."} {
		if got := de.Text(in); got != want {
			t.Errorf("de %q: %s, want %s", in, got, want)
		}
	}
	if got := (*Catalog)(nil).Text("Nov 24"); got != "Nov 24" {
		t.Errorf("English: %s", got)
	}
}

func TestProductNamesTakeTheirTurkishEnding(t *testing.T) {
	for in, want := range map[string]string{
		"WooCommerce'in ayarları":     "Pursae Commerce'in ayarları",
		"WP Mail SMTP'yi kurun":       "Pursae SMTP'yi kurun",
		"Contact Form 7&#8217;nin":    "Pursae Contact Form&#8217;un",
		"Yoast SEO’dan":               "Pursae SEO’dan",
		"Polylang'ın dili":            "Pursae Multi Language'in dili",
		"WooCommerce ile":             "Pursae Commerce ile",
		"CookieYes'in bildirimi":      "Pursae Cookie'nin bildirimi",
		"Rank Math'e":                 "Pursae SEO'ya",
		"WooCommerce'deki siparişler": "Pursae Commerce'teki siparişler",
	} {
		if got := rebrandString(in, "tr_TR"); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if got := swapName("WordPress'in ve WordPress'i, WordPress’ten", "WordPress", "Pursae", "tr_TR"); got != "Pursae'nin ve Pursae'yi, Pursae’den" {
		t.Error(got)
	}
	if got := rebrandString("WooCommerce's", "en_GB"); got != "Pursae Commerce's" {
		t.Error(got)
	}
}

// Our own strings fill what the packs leave open; one marked "!" corrects a pack.
func TestOwnStringsMarkedFirst(t *testing.T) {
	c := trCatalog(t, `{"!Rename":"Yeniden adlandır","Plain":"Düz"}`)
	c.layers = append(c.layers[:1:1], append([]layer{
		{domain: "default", mo: &moFile{entries: map[string]entry{"Rename": {"Yenile"}, "Slug": {"Slug"}}}},
		{domain: "polylang", mo: &moFile{entries: map[string]entry{"Sweden": {"Sweden"}, "Slug": {"Kısa isim"}}}},
	}, c.layers[1:]...)...)
	c.layers[len(c.layers)-1].mo.entries["Sweden"] = entry{"İsveç"}
	for in, want := range map[string]string{"Rename": "Yeniden adlandır", "Plain": "Düz", "Sweden": "İsveç", "Slug": "Slug"} {
		if got := c.T(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if _, ok := c.Lookup("!Rename"); ok {
		t.Error("the mark is a message of its own")
	}
}

// A message takes a name or a number, never the rest of an English sentence: "Select a store theme"
// must not come out as half Turkish, half English.
func TestNoHalfTranslatedSentences(t *testing.T) {
	c := trCatalog(t, `{"Select %s":"%s seç","%s plugin":"%s eklentisi","%s users":"%s kullanıcı","Page %s":"Sayfa %s","Product %s":"%s ürünü","Search %s":"Ara: %s",
		"Status: %s":"Durum: %s","Not active":"Etkin değil","%s Comments":["%s yorum","%s yorum"],"Comments %s":"Yorumlar %s","Edit “%s”":"“%s” ögesini düzenle",
		"Last checked on %1$s at %2$s.":"Son denetim: %1$s / %2$s.","F j, Y":"j F Y","g:i a":"H:i","December":"Aralık"}`)
	for in, want := range map[string]string{
		"<p>Select Blue shirt</p>":                                "<p>Blue shirt seç</p>",
		"<p>Select a store theme</p>":                             "<p>Select a store theme</p>",
		"<p>Forum plugin</p>":                                     "<p>Forum eklentisi</p>",
		"<p>Your first plugin</p>":                                "<p>Your first plugin</p>",
		"<p>Sandboxed plugin</p>":                                 "<p>Sandboxed plugin</p>",
		"<p>All users</p>":                                        "<p>All users</p>",
		"<p>12 users</p>":                                         "<p>12 kullanıcı</p>",
		"<p>Edit “Cart” with Web Builder</p>":                     "<p>Edit “Cart” with Web Builder</p>",
		"<h1>Product Feed ‹ Pixel</h1>":                           "<h1>Product Feed ‹ Pixel</h1>",
		"<p>Page <b>3</b> is empty</p>":                           "<p>Page <b>3</b> is empty</p>",
		"<p>Page 3</p>":                                           "<p>Sayfa 3</p>",
		"<p>Status: <b>Not active</b></p>":                        "<p>Durum: <b>Etkin değil</b></p>",
		`<p>Status: <b translate="no">Not active</b></p>`:         `<p>Durum: <b translate="no">Not active</b></p>`,
		"<a>Comments <span>0</span><span>0 Comments</span></a>":   "<a>Yorumlar <span>0</span><span>0 yorum</span></a>",
		"<p>Last checked on December 3, 2026 at 9:05 pm.</p>":     "<p>Son denetim: 3 Aralık 2026 / 21:05.</p>",
		"<template><button>Select Blue shirt</button></template>": "<template><button>Blue shirt seç</button></template>",
	} {
		if got := string(c.TranslateHTML([]byte(in))); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
	keep := func(s string) bool { return s == "Not active" }
	if got := string(c.TranslateHTMLKeep([]byte("<p>Status: <b>Not active</b></p>"), keep)); got != "<p>Durum: <b>Not active</b></p>" {
		t.Errorf("a name somebody typed: %s", got)
	}
}

// One English word can be two things. An element that names its plugin takes that plugin's word.
func TestWordsOfAPlugin(t *testing.T) {
	c := trCatalog(t, `{"Order":"Sırala","woocommerce\u0004Order":"Sipariş","Total":"Toplam"}`)
	for in, want := range map[string]string{
		`<th>Order</th>`:                                    `<th>Sırala</th>`,
		`<th data-l10n="woocommerce">Order</th>`:            `<th data-l10n="woocommerce">Sipariş</th>`,
		`<th data-l10n="woocommerce">Total</th>`:            `<th data-l10n="woocommerce">Toplam</th>`,
		`<td data-colname="Total">5</td>`:                   `<td data-colname="Toplam">5</td>`,
		`<td data-l10n="woocommerce" data-title="Order"/>x`: `<td data-l10n="woocommerce" data-title="Sipariş"/>x`,
	} {
		if got := string(c.TranslateHTML([]byte(in))); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
