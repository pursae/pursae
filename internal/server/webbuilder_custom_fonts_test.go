package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Uploaded fonts: a real .woff2 goes into the media library (a renamed file does not), a doc whose
// site.customFonts names it publishes, and the published page declares the face with @font-face
// from the site's own uploads; a font URL on another host or a script URL is refused at publish.
func TestWebBuilderCustomFonts(t *testing.T) {
	srv, base, admin := wbrStart(t)
	woff2 := append([]byte("wOF2\x00\x01\x00\x00"), make([]byte, 128)...)
	code, raw := authzUpload(t, admin.c, base, "Brand Sans.woff2", woff2, nil)
	if code != http.StatusCreated {
		t.Fatalf("upload woff2: %d %s", code, raw)
	}
	var m struct {
		SourceURL string `json:"source_url"`
		MimeType  string `json:"mime_type"`
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m.MimeType != "font/woff2" || !strings.HasPrefix(m.SourceURL, base+"/wp-content/uploads/") {
		t.Fatalf("upload answer: %v %s", err, raw)
	}
	if code, raw := authzUpload(t, admin.c, base, "evil.woff2", []byte("<html><script>alert(1)</script></html>"), nil); code < 400 {
		t.Fatalf("a fake woff2 was stored: %d %s", code, raw)
	}
	fontPath := strings.TrimPrefix(m.SourceURL, base)

	page := wbrPost(t, srv, "page", "Fonts Page", "draft", 1)
	doc, render := wbrFixture(t, "initial")
	site := doc["site"].(map[string]any)
	publish := func(fonts []map[string]any, rev int) (int, any) {
		t.Helper()
		site["customFonts"] = fonts
		site["headingFont"] = "Brand Sans"
		c, v, _ := admin.do(http.MethodPost, wbrDocPath(page.ID, "/publish"), wbrPublishBody(doc, render, rev, "publish", map[string]any{"title": "Fonts Page", "slug": "fonts-page", "description": "", "indexable": true}), nil)
		return c, v
	}
	for name, url := range map[string]string{"other host": "https://evil.example" + fontPath, "script": "javascript:alert(1)", "absolute": m.SourceURL} {
		if c, v := publish([]map[string]any{{"family": "Brand Sans", "url": url}}, 0); c != http.StatusUnprocessableEntity {
			t.Errorf("%s font url: %d %v", name, c, v)
		}
	}
	if c, v := publish([]map[string]any{{"family": "Brand\"}body{x", "url": fontPath}}, 0); c != http.StatusUnprocessableEntity {
		t.Errorf("bad family: %d %v", c, v)
	}
	if c, v := publish([]map[string]any{{"family": "Brand Sans", "url": fontPath}}, 0); c != http.StatusOK {
		t.Fatalf("publish: %d %v", c, v)
	}
	wbfPurge(srv)
	body := bodyOf(anonGet(t, base+"/fonts-page/"))
	want := `@font-face{font-family:"Brand Sans";src:url("` + fontPath + `") format("woff2");font-weight:100 900;font-style:normal;font-display:swap}`
	if !strings.Contains(body, `<style id="wb-custom-fonts">`) || !strings.Contains(body, want) {
		t.Fatalf("published page lacks the face %s", want)
	}
}
