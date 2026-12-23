package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func userTextCatalog(t *testing.T, core, extra map[string]string) *Catalog {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]map[string]string{"admin-tr_TR.mo": core, "plugins/shop-tr_TR.mo": extra} {
		if m == nil {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), writeMO(m), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return NewManager(dir, nil).Catalog("tr_TR")
}

// A text with several contexts reads the same after every start, and a letter is only translated by the
// message without a context: "M" is a size in a shop, Monday's or a month's initial elsewhere.
func TestLookupIsStable(t *testing.T) {
	core := map[string]string{
		"Monday initial" + ctxSep + "M": "P", "genitive" + ctxSep + "M": "A",
		"verb" + ctxSep + "Order": "Sırala", "noun" + ctxSep + "Order": "Sipariş", "column" + ctxSep + "Order": "Düzen",
		"%s by date": "%s tarihe göre", "a" + ctxSep + "Add %s now": "Şimdi %s ekle", "b" + ctxSep + "Add %s now": "%s eklensin",
	}
	for i := range 30 {
		c := userTextCatalog(t, core, nil)
		for in, want := range map[string]string{"M": "M", "Order": "Düzen", "Add Shoe now": "Şimdi Shoe ekle"} {
			if got := c.Text(in); got != want {
				t.Fatalf("start %d: %q: got %q, want %q", i, in, got, want)
			}
		}
	}
}

// Names somebody typed stay: marked elements, and the texts keep() knows.
func TestUserTextStays(t *testing.T) {
	c := userTextCatalog(t, map[string]string{"Settings": "Ayarlar", "Size": "Boyut", "Red": "Kırmızı", "Orders": "Siparişler", "Uncategorized": "Kategorisiz"}, nil)
	names := map[string]bool{"Size": true, "Red": true, "Orders": true}
	keep := func(s string) bool { return names[s] }
	for in, want := range map[string]string{
		`<h2 data-l10n="no">Settings</h2><b>Settings</b>`:                 `<h2 data-l10n="no">Settings</h2><b>Ayarlar</b>`,
		`<td translate="no">Settings <i>Settings</i></td><b>Settings</b>`: `<td translate="no">Settings <i>Settings</i></td><b>Ayarlar</b>`,
		`<option translate="no" value="1">&nbsp;Uncategorized</option>`:   `<option translate="no" value="1">&nbsp;Kategorisiz</option>`,
		`<th>Size</th><td> Red </td><img alt="Orders"><b>Settings</b>`:    `<th>Size</th><td> Red </td><img alt="Orders"><b>Ayarlar</b>`,
	} {
		if got := string(c.TranslateHTMLKeep([]byte(in), keep)); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
	if got := string(c.TranslateHTML([]byte(`<th>Size</th>`))); got != `<th>Boyut</th>` {
		t.Errorf("without names: %s", got)
	}
}

// Short messages take names, not the rest of a sentence, and add nothing the page did not say.
func TestLoosePatterns(t *testing.T) {
	c := userTextCatalog(t, map[string]string{
		"plugin" + ctxSep + "Delete %s": "%s eklentisini sil", "Delete": "Sil",
		"Select %s": "%s bloğunu seç", "Select": "Seç",
		"Install %s":        "%s eklentisini kur",
		"%1$s is not %2$s.": "%1$s, %2$s değil.",
	}, map[string]string{"Select %s": "%s seç", "Save": "Kaydet", "Save %s": "%s tasarruf et", "Order #%s": "Sipariş #%s"})
	for in, want := range map[string]string{
		"Delete Hello Pursae":     "Sil: Hello Pursae",
		"Select Mavi Gömlek":      "Mavi Gömlek seç", // another package says it without the noun
		"Select all items":        "Select all items",
		"Install Hello":           "Install Hello", // neither a neutral wording nor the verb: not a guess
		"Save 20%":                "20% tasarruf et",
		"Sending is not working.": "Sending is not working.",
		"Ada is not Admin.":       "Ada, Admin değil.",
		"Order #12":               "Sipariş #12",
		"Order #12 details":       "Order #12 details",
	} {
		if got := c.Text(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
