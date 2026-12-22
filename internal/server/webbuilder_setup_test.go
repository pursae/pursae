package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// The setup steps save what the user filled in and nothing else.
func TestWBSetupSteps(t *testing.T) {
	srv, base, admin := wbrStart(t)
	start := base + wbStartURL()
	_, body, _ := get(t, admin.c, start)
	if !strings.Contains(body, "Set it up step by step") {
		t.Fatal("Get Started does not offer the setup")
	}
	code, body, _ := get(t, admin.c, start+"&step=setup")
	if code != http.StatusOK || !strings.Contains(body, `name="blogname"`) || srv.wbStartDone() {
		t.Fatalf("setup form: %d, done %v", code, srv.wbStartDone())
	}
	nonce := wbsNonce(t, body)
	code, body, _ = post(t, admin.c, start+"&step=setup", url.Values{"_wpnonce": {nonce}, "do": {"setup"}, "blogname": {" "}})
	if code != http.StatusOK || !strings.Contains(body, "Give your website a name.") {
		t.Errorf("empty name: %d", code)
	}
	tagline := srv.settings.String("blogdescription")
	code, _, loc := post(t, admin.c, start+"&step=setup", url.Values{"_wpnonce": {nonce}, "do": {"setup"}, "blogname": {"Lamp & Co"}, "blogdescription": {tagline}, "brand": {"#112233"}})
	if code != http.StatusSeeOther || !strings.Contains(loc, "step=self") {
		t.Fatalf("save: %d %q", code, loc)
	}
	if srv.settings.String("blogname") != "Lamp & Co" || srv.wbSiteStyle() != nil {
		t.Errorf("name %q, style %v (not asked for)", srv.settings.String("blogname"), srv.wbSiteStyle())
	}
	post(t, admin.c, start+"&step=setup", url.Values{"_wpnonce": {nonce}, "do": {"setup"}, "blogname": {"Lamp & Co"}, "blogdescription": {tagline},
		"set_style": {"1"}, "brand": {"#112233"}, "font_pair": {"elegant"}, "corners": {"round"}})
	if st := srv.wbSiteStyle(); st == nil || st.Brand != "#112233" || st.FontPair != "elegant" || st.Corners != "round" {
		t.Errorf("style %+v", srv.wbSiteStyle())
	}
	if code, body, _ := post(t, admin.c, start+"&step=setup", url.Values{"_wpnonce": {nonce}, "do": {"setup"}, "blogname": {"x"}, "set_style": {"1"}, "brand": {"red;}"}}); code != http.StatusOK || !strings.Contains(body, "Choose a main color.") {
		t.Errorf("bad colour: %d", code)
	}
	if code, _, _ := post(t, admin.c, start+"&step=setup", url.Values{"_wpnonce": {"nope"}, "do": {"setup"}, "blogname": {"Hacked"}}); code == http.StatusSeeOther || srv.settings.String("blogname") == "Hacked" {
		t.Errorf("saved without a nonce: %d", code)
	}
	_, body, _ = get(t, admin.c, start+"&step=finish")
	for _, want := range []string{"Not made yet", "action=create", "Theme Builder", "Dynamic content"} {
		if !strings.Contains(body, want) {
			t.Errorf("last step lacks %q", want)
		}
	}
	gc, _ := wbtCtx(srv, nil, "/")
	for _, p := range srv.wbSiteParts(gc) {
		if p.Status != webbuilder.SitePartMissing {
			t.Errorf("the setup made a template: %+v", p)
		}
	}
}

// Choosing parts, the preview and the version note of the theme library.
func TestWBThemeChoicePreviewVersion(t *testing.T) {
	srv, base, admin := wbrStart(t)
	srv.themeLibrary = os.DirFS(themeLibraryDir)
	const slug = "kite-and-crayon"
	route := "/web-builder/v2/themes/" + slug

	code, v, _ := admin.do(http.MethodGet, route+"/preview", nil, nil)
	parts, _ := wbrObj(v)["parts"].([]any)
	if code != http.StatusOK || len(parts) != 9 {
		t.Fatalf("preview: %d, %d parts", code, len(parts))
	}
	b, _ := json.Marshal(v)
	raw := strings.ReplaceAll(string(b), `\u0026`, "&")
	if strings.Contains(raw, "{{media:") {
		t.Error("the preview has unfilled images")
	}
	i := strings.Index(raw, "media="+slug)
	if i < 0 {
		t.Fatal("the preview names no image")
	}
	id := raw[i+len("media="):]
	id = id[:strings.IndexAny(id, `"\)' &`)]
	if code, b, _ := get(t, admin.c, base+wbLibraryURL()+"&media="+id); code != http.StatusOK || len(b) < 500 {
		t.Errorf("preview image %q: %d, %d bytes", id, code, len(b))
	}
	for _, bad := range []string{slug + "/nope", slug + "/../theme.json", "nope/hero"} {
		if code, _, _ := get(t, admin.c, base+wbLibraryURL()+"&media="+url.QueryEscape(bad)); code != http.StatusNotFound {
			t.Errorf("media %q: %d", bad, code)
		}
	}
	ed := wbrUser(t, srv, base, "wbp-editor", "editor")
	if code, _, _ := ed.do(http.MethodGet, route+"/preview", nil, nil); code != http.StatusForbidden {
		t.Errorf("an editor reads the preview: %d", code)
	}

	for name, choice := range map[string]any{"nothing": map[string]any{}, "unknown": map[string]any{"templates": []string{"archive", "nope"}}} {
		if code, _, _ := admin.do(http.MethodPost, route+"/import", map[string]any{"parts": choice}, nil); code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", name, code)
		}
	}
	code, v, _ = admin.do(http.MethodPost, route+"/import", map[string]any{"mode": "keep", "parts": map[string]any{"templates": []string{"archive"}, "pages": []string{"about"}}}, nil)
	if code != http.StatusOK || len(wbrObj(v)["templates"].([]any)) != 1 || len(wbrObj(v)["pages"].([]any)) != 1 {
		t.Fatalf("chosen parts: %d %v", code, v)
	}

	card := func() map[string]any {
		_, v, _ := admin.do(http.MethodGet, "/web-builder/v2/themes", nil, nil)
		for _, x := range wbrObj(v)["themes"].([]any) {
			if wbrObj(x)["slug"] == slug {
				return wbrObj(x)
			}
		}
		t.Fatal("no card")
		return nil
	}
	if c := card(); c["importedVersion"] != c["version"] || c["update"] == true {
		t.Errorf("fresh import: %v %v %v", c["importedVersion"], c["version"], c["update"])
	}
	if _, err := srv.store.Pool.Exec(t.Context(), `UPDATE posts SET meta = meta || jsonb_build_object($1::text, '0.0.1') WHERE meta->>$2 = $3`, wbThemeMetaVersion, wbThemeMetaSlug, slug); err != nil {
		t.Fatal(err)
	}
	if c := card(); c["update"] != true || c["importedVersion"] != "0.0.1" {
		t.Errorf("older import: %v %v", c["importedVersion"], c["update"])
	}
}
