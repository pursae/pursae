package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every field text the form designs draw themselves is known (wbFormWords) and, on a Turkish site, shown in
// Turkish; the texts of an imported design and of the rest of the page stay as written.
func TestWBFormTranslate(t *testing.T) {
	_, _, srv := testServerBuilderOff(t)
	var page struct {
		HTML string `json:"html"`
	}
	raw, err := os.ReadFile(filepath.Join("..", "webbuilder", "testdata", "render", "variants-form.render.json"))
	if err != nil || json.Unmarshal(raw, &page) != nil || page.HTML == "" {
		t.Fatalf("fixture: %v", err)
	}
	seen := 0
	for _, form := range wbFormWholeRE.FindAllString(page.HTML, -1) {
		for _, m := range regexp.MustCompile(`placeholder="([^"]+)"`).FindAllStringSubmatch(form, -1) {
			seen++
			if !wbFormWords[m[1]] && !strings.ContainsAny(m[1], "@+") {
				t.Errorf("the form text %q is not in wbFormWords", m[1])
			}
		}
	}
	if seen < 20 {
		t.Fatalf("only %d placeholders found: the fixture's forms changed", seen)
	}
	if got := srv.wbFormTranslate(t.Context(), page.HTML); got != page.HTML {
		t.Error("an English site's forms changed")
	}
	gooTRSetup(t, srv)
	got := srv.wbFormTranslate(t.Context(), page.HTML)
	if strings.Contains(got, `placeholder="How can we help you?"`) || !strings.Contains(got, `placeholder="Size nasıl yardımcı olabiliriz?"`) {
		t.Error("the forms of a Turkish site are English")
	}
	own := `<p>Special requests</p><form data-wb-form="" data-wb-code-form=""><input placeholder="Special requests"></form>`
	if got := srv.wbFormTranslate(t.Context(), own); got != own {
		t.Errorf("an imported design's text changed: %s", got)
	}
	if got := srv.wbFormMessage(t.Context(), "", "", wbFormSentMsg); got != "Teşekkürler, mesajınız gönderildi." {
		t.Errorf("thank-you: %q", got)
	}
}
