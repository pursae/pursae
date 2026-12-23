package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The editor's dialog and the server know the same tokens.
func TestWBTokenSpecsMatchEditor(t *testing.T) {
	raw, err := os.ReadFile("../../builder/host/site-settings.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)TOKEN_VALUES = \{(.*?)\} as const`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("no TOKEN_VALUES")
	}
	var ts, goKeys []string
	for _, k := range regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(m[1], -1) {
		ts = append(ts, string(k[1]))
	}
	for _, d := range wbTokenSpecs {
		goKeys = append(goKeys, d.Key)
	}
	slices.Sort(ts)
	slices.Sort(goKeys)
	if !slices.Equal(ts, goKeys) {
		t.Errorf("editor %v\nserver %v", ts, goKeys)
	}
}

func TestWBTokenValues(t *testing.T) {
	for _, tc := range []struct {
		kind, v string
		ok      bool
	}{
		{"len", "16px", true}, {"len", "0", true}, {"len", "-0.02em", true}, {"len", ".5rem", true}, {"len", "clamp(1rem, 2vw + 4px, 3rem)", true},
		{"len", "16", false}, {"len", "1px;color:red", false}, {"len", "calc(1px", false}, {"len", "url(x)", false},
		{"num", "1.15", true}, {"num", "1;x", false}, {"weight", "700", true}, {"weight", "750", false},
		{"shadow", "0 8px 24px rgba(0,0,0,.12)", true}, {"shadow", "none", true}, {"shadow", "0 0 url(//x)", false}, {"shadow", "0 0 0 red}body{", false}, {"shadow", "0 0 rgba(0", false},
		{"color", "#fff", true}, {"color", "var(--wb-color-brand)", true}, {"color", "var(--x)", false}, {"color", "red;}", false},
		{"color", "Tomato", true}, {"color", "transparent", true}, {"color", "currentColor", true}, {"color", "kirmizimsi", false}, {"color", "inherit", false},
		{"transform", "uppercase", true}, {"transform", "full-width", false}, {"decoration", "underline", true}, {"decoration", "blink", false},
	} {
		if _, ok := wbTokenValue(tc.kind, tc.v); ok != tc.ok {
			t.Errorf("%s %q: %v", tc.kind, tc.v, ok)
		}
	}
	got := wbSanitizeTokens(wbTokens{Palette: map[string]string{"brand": "#123456", "Bad Name": "#111", "primary": "#222", "x": "red;}"}, Values: map[string]string{"space-md": "24px", "other": "1px"}})
	if len(got.Palette) != 1 || len(got.Values) != 1 {
		t.Errorf("kept %v %v", got.Palette, got.Values)
	}
	if css := wbTokenRules(wbSanitizeTokens(wbTokens{})); css != "" {
		t.Errorf("rules without a token: %s", css)
	}
}

// Settings › Web Builder keeps the stored colour when the new one is none, saves the rest and says which.
func TestWBTokenSettingsScreen(t *testing.T) {
	srv, base, admin := wbrStart(t)
	_, body, _ := get(t, admin.c, base+wbSettingsURL)
	nonce := regexp.MustCompile(`name="_wpnonce" value="([^"]+)"`).FindStringSubmatch(body)
	save := func(primary, accent string) string {
		t.Helper()
		code, _, loc := post(t, admin.c, base+"/wp-admin/options", url.Values{"option_page": {"plugin:web-builder"}, "action": {"update"}, "_wpnonce": {nonce[1]},
			"wb_token_color_primary": {primary}, "wb_token_color_accent": {accent}})
		if code != http.StatusFound {
			t.Fatalf("save: %d", code)
		}
		_, page, _ := get(t, admin.c, base+loc)
		return page
	}
	if page := save("#112233", "tomato"); !strings.Contains(page, "Settings saved.") {
		t.Error("a valid save is not confirmed")
	}
	page := save("kirmizimsi", "teal")
	if strings.Contains(page, "<strong>Settings saved.</strong>") || !strings.Contains(page, "Settings saved, except: Primary color") {
		i := strings.Index(page, "Settings saved")
		t.Errorf("the screen does not say that the colour was refused: %.300s", page[max(i, 0):])
	}
	if c := srv.wbSiteTokens().Colors; c["primary"] != "#112233" || c["accent"] != "teal" {
		t.Errorf("stored %v", c)
	}
}

// Every group is saved, reaches the page, and stays when a client sends only another one.
func TestWBTokensOnThePage(t *testing.T) {
	srv, base, admin := wbrStart(t)
	doc := `{"site":{"brand":"#4058e3","fontPair":"modern","corners":"soft"},"sections":[{"id":"s1","kind":"text","name":"T","content":{"title":"Hello"},"items":[],"style":{"palette":"light","align":"left","padding":40,"titleSize":40,"hideOn":["mobile"]}}]}`
	pg := wbtfPage(t, srv, "page", "Tokens", `<section class="@max-[640px]:hidden! @min-[640px]:@max-[1024px]:hidden!">x</section>`, doc, `{"layout":"site"}`)
	if _, err := srv.store.Pool.Exec(t.Context(), `UPDATE web_builder_docs SET css = $1 WHERE post_id = $2`,
		"@container (max-width:1023px){\n[data-wb-el=\"s1:title\"]{color:red}\n}\n@container (max-width:639px){\n[data-wb-el=\"s1:title\"]{color:blue}\n}", pg.ID); err != nil {
		t.Fatal(err)
	}
	_, out, _ := get(t, gooFrontClient(), base+"/tokens/")
	if !strings.Contains(out, "max-width:1023px") || !strings.Contains(out, "@max-[640px]:hidden!") {
		t.Fatal("the default breakpoints changed")
	}
	const path = "/web-builder/v2/site-settings"
	put := func(body string) map[string]any {
		t.Helper()
		var tok any
		if err := json.Unmarshal([]byte(body), &tok); err != nil {
			t.Fatal(err)
		}
		code, v, _ := admin.do(http.MethodPut, path, map[string]any{"tokens": tok}, nil)
		if code != http.StatusOK {
			t.Fatalf("put: %d %v", code, v)
		}
		return wbrObj(v)
	}
	put(`{"palette":{"brand-blue":"#123456","old":"#111111"},"values":{"space-md":"24px","a-color":"var(--wb-color-brand-blue)","btn-radius":"999px"},"breakpoints":{"tablet":900,"mobile":500}}`)
	v := put(`{"colors":{"primary":"#abcdef"},"palette":{"brand-blue":"#123456"}}`) // one colour removed, the other groups stay
	if view := wbrObj(v["tokens_view"]); view == nil || !strings.Contains(view["css"].(string), "--wb-space-md:24px") || strings.Contains(view["css"].(string), "--wb-color-old") {
		t.Errorf("view: %v", view)
	}
	code, out, _ := get(t, gooFrontClient(), base+"/tokens/")
	if code != http.StatusOK {
		t.Fatal(code)
	}
	for _, want := range []string{"--wb-color-primary:#abcdef", "--wb-color-brand-blue:#123456", "--wb-space-md:24px", ".cv .rt a" + wbTokenOnLight + "{color:var(--wb-a-color)}", "--r-btn:var(--wb-btn-radius)!important",
		"@container (max-width:900px){\n[data-wb-el", "@container (max-width:500px){\n[data-wb-el", `class="wb-hide-mobile wb-hide-tablet"`, "(min-width:501px) and (max-width:900px){.wb-hide-tablet"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, "max-width:1023px") {
		t.Error("a device style kept the default breakpoint")
	}
}

// The global heading color stays off sections with light text, whose palette the selector names.
func TestWBTokenHeadingColorOnDark(t *testing.T) {
	css := wbTokenRules(wbTokens{Values: map[string]string{"h-color": "#123456"}})
	src, err := os.ReadFile("../../builder/editor/src/builder/data.ts")
	if err != nil {
		t.Skip("the builder submodule is not checked out")
	}
	for _, p := range []string{"brand", "dark"} {
		m := regexp.MustCompile(`case '` + p + `':\s+return \{ bg: [^,]+, fg: '(#[0-9a-f]{6})'`).FindSubmatch(src)
		if m == nil {
			t.Fatalf("no %s palette in data.ts", p)
		}
		for _, sep := range []string{"", " "} {
			if !strings.Contains(css, `[style*="--fg:`+sep+string(m[1])+`"]`) {
				t.Errorf("%s palette (%s) is not left out: %s", p, m[1], css)
			}
		}
	}
}

// One brand colour, not two: Primary is the site style's brand colour on the pages and on
// the canvas while it has no value of its own; what is stored, and shown in its field, stays empty.
func TestWBTokenPrimaryIsBrand(t *testing.T) {
	srv, base, admin := wbrStart(t)
	doc := `{"site":{"brand":"#4058e3","fontPair":"modern","corners":"soft"},"sections":[]}`
	wbtfPage(t, srv, "page", "Brand", `<section>x</section>`, doc, `{"layout":"site"}`)
	page := func() string {
		t.Helper()
		_, out, _ := get(t, gooFrontClient(), base+"/brand/")
		return out
	}
	if strings.Contains(page(), "--wb-color-primary:") {
		t.Fatal("a primary colour without a site style")
	}
	put := func(body map[string]any) map[string]any {
		t.Helper()
		code, v, _ := admin.do(http.MethodPut, "/web-builder/v2/site-settings", body, nil)
		if code != http.StatusOK {
			t.Fatalf("put: %d %v", code, v)
		}
		return wbrObj(v)
	}
	v := put(map[string]any{"site_style": map[string]any{"brand": "#aa2255", "fontPair": "modern", "corners": "soft"}})
	if css := wbrObj(v["tokens_view"])["css"].(string); !strings.Contains(css, "--wb-color-primary:#aa2255") || srv.wbSiteTokens().Colors["primary"] != "" {
		t.Errorf("canvas: %s, stored %v", css, srv.wbSiteTokens().Colors)
	}
	if !strings.Contains(page(), "--wb-color-primary:#aa2255") {
		t.Error("the page does not have the brand colour as primary")
	}
	if _, body, _ := get(t, admin.c, base+wbSettingsURL); !strings.Contains(body, "Primary is the brand color, <code>#aa2255</code>") {
		t.Error("the settings screen does not say what Primary is")
	}
	put(map[string]any{"tokens": map[string]any{"colors": map[string]string{"primary": "#112233"}}})
	if out := page(); !strings.Contains(out, "--wb-color-primary:#112233") || strings.Contains(out, "--wb-color-primary:#aa2255") {
		t.Error("an own primary colour does not win")
	}
}

// What the publish took out for safety is named; a link without an address is no such thing.
func TestWBPublishNamesRemoved(t *testing.T) {
	srv, _, admin := wbrStart(t)
	p := wbrPost(t, srv, "page", "Removed", "draft", 1)
	doc, render := wbrFixture(t, "initial")
	send := func(rev int, extra string) map[string]any {
		t.Helper()
		r := map[string]any{}
		for k, v := range wbrObj(render) {
			r[k] = v
		}
		h := r["html"].(string)
		r["html"] = h[:strings.LastIndex(h, "</div>")] + extra + "</div>"
		code, v, _ := admin.do(http.MethodPost, wbrDocPath(p.ID, "/publish"), wbrPublishBody(doc, r, rev, "publish", map[string]any{}), nil)
		if code != http.StatusOK {
			t.Fatalf("publish: %d %v", code, v)
		}
		return wbrObj(v)
	}
	v := send(0, `<a href="#">Start</a>`)
	if l, _ := v["stripped"].([]any); len(l) != 0 || v["removed"] != nil {
		t.Errorf("an empty link is reported: %v %v", v["stripped"], v["removed"])
	}
	v = send(int(v["rev"].(float64)), `<b onclick="x()">x</b><script>1</script>`)
	if got, _ := json.Marshal(v["removed"]); !strings.Contains(string(got), "onclick") || !strings.Contains(string(got), "script") {
		t.Errorf("removed = %s, stripped %v", got, v["stripped"])
	}
}
