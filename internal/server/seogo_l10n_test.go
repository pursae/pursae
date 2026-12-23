package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestSEOTextsInTurkish checks the texts Pursae SEO puts together itself on a Turkish site: the page
// titles of its default templates and the hints of the analysis box.
func TestSEOTextsInTurkish(t *testing.T) {
	base, c, srv := gooSite(t)
	gooTRSetup(t, srv)
	if !srv.seogoOn() {
		seogoToggle(t, c, base, "activate")
	}
	title := func(path string) string {
		t.Helper()
		page := bodyOf(anonGet(t, base+path))
		_, rest, _ := strings.Cut(page, "<title>")
		s, _, _ := strings.Cut(rest, "</title>")
		return s
	}
	for path, want := range map[string]string{
		"/category/uncategorized/": " arşivleri - ",
		"/?s=x":                    "için arama sonuçları - ",
		"/no-such-page/":           "Sayfa bulunamadı - ",
	} {
		if got := title(path); !strings.Contains(got, want) {
			t.Errorf("%s: title %q, want %q in it", path, got, want)
		}
	}

	// A template the site changed stays as written.
	o := *srv.seogoOpts()
	types := map[string]seogoTypeOpts{}
	for k, v := range o.Types {
		types[k] = v
	}
	types["404"] = seogoTypeOpts{Title: "Page not found | %sitename%", Noindex: true}
	o.Types = types
	if err := srv.seogoSave(t.Context(), &o); err != nil {
		t.Fatal(err)
	}
	if got := title("/no-such-page/"); !strings.HasPrefix(got, "Page not found | ") {
		t.Errorf("a changed template was translated: %q", got)
	}

	text := strings.Repeat("Green tea is made from leaves that are steamed soon after they were picked, and because of that it keeps a colour and a taste which black tea lost a long time ago. ", 12)
	code, res := restSend(t, c, base, http.MethodPost, "/wp-json/seogo/v1/analyze",
		`{"title":"Hello","content":"<h2>Tea</h2><p>`+text+`</p><p><a href=\"https://example.com/\">more</a></p>","fields":{"focus":"green tea"}}`)
	if code != http.StatusOK {
		t.Fatalf("analyze: %d %s", code, res)
	}
	var out struct {
		SEO, Readability struct {
			Results []seogoResult `json:"results"`
		}
	}
	if err := json.Unmarshal([]byte(res), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.SEO.Results) < 10 {
		t.Fatalf("only %d results: %s", len(out.SEO.Results), res)
	}
	for _, r := range append(out.SEO.Results, out.Readability.Results...) {
		if !strings.ContainsAny(r.Text, "çğıöşüÇĞİÖŞÜ") {
			t.Errorf("%s is not in Turkish: %q", r.ID, r.Text)
		}
	}
}
