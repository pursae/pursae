package webbuilder

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

func readSample(t testing.TB) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/doc-sample.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustParse(t testing.TB, raw string, opts DocOptions) *DocResult {
	t.Helper()
	r, err := ParseDoc([]byte(raw), opts)
	if err != nil {
		t.Fatalf("ParseDoc: %v", err)
	}
	return r
}

func TestParseDocSampleStrip(t *testing.T) {
	raw := readSample(t)
	r := mustParse(t, string(raw), DocOptions{})
	if !r.Valid() {
		t.Fatalf("sample invalid: %+v", r.Errors)
	}
	if strings.Join(r.Stripped, ",") != StrippedCustomCSS+","+StrippedHTMLSections {
		t.Fatalf("stripped=%v", r.Stripped)
	}
	for _, s := range r.Doc.Sections {
		if s.Kind == KindHTML {
			t.Fatal("html section kept without unfiltered_html")
		}
		if s.Style.CSS != "" {
			t.Fatal("custom css kept without unfiltered_html")
		}
	}
	js := string(r.JSON)
	for _, bad := range []string{"onload", "javascript:", `"html":`} {
		if strings.Contains(js, bad) {
			t.Errorf("normalized doc still contains %q", bad)
		}
	}
	// Unknown fields survive at every level.
	var m map[string]any
	_ = json.Unmarshal(r.JSON, &m)
	if m["clientExtra"] != true {
		t.Error("top-level unknown field lost")
	}
	secs := m["sections"].([]any)
	hero := secs[1].(map[string]any)
	if hero["unknownTopLevel"] == nil || hero["content"].(map[string]any)["futureField"] != "kept" {
		t.Error("section unknown fields lost")
	}

	priv := mustParse(t, string(raw), DocOptions{UnfilteredHTML: true})
	if !priv.Valid() || len(priv.Stripped) != 0 {
		t.Fatalf("privileged: errors=%v stripped=%v", priv.Errors, priv.Stripped)
	}
	found := false
	for _, s := range priv.Doc.Sections {
		if s.Kind == KindHTML && s.Content["html"] != "" {
			found = true
		}
		if s.ID == "text" && s.Style.CSS == "" {
			t.Error("custom css lost for unfiltered_html")
		}
	}
	if !found {
		t.Error("html section lost for unfiltered_html")
	}
}

func TestParseDocRichAndSVG(t *testing.T) {
	r := mustParse(t, string(readSample(t)), DocOptions{UnfilteredHTML: true})
	var hero, features *Section
	for i := range r.Doc.Sections {
		switch r.Doc.Sections[i].ID {
		case "hero":
			hero = &r.Doc.Sections[i]
		case "features":
			features = &r.Doc.Sections[i]
		}
	}
	if got := hero.Bg.DecorSVG; strings.Contains(got, "script") || strings.Contains(got, "onload") || !strings.Contains(got, "<circle") {
		t.Errorf("decorSvg=%q", got)
	}
	if got := features.Items[1].Text; got != "Sanitized twice." {
		t.Errorf("rich item text=%q", got)
	}
	if got := hero.Content["title"]; got != "Build pages <b>faster</b>" {
		t.Errorf("rich title=%q", got)
	}
	// Plain text is not rich: stored as typed, escaped by every renderer.
	if got := hero.Content["body"]; !strings.Contains(got, "& more") {
		t.Errorf("plain body changed: %q", got)
	}
}

func TestParseDocCaseVariants(t *testing.T) {
	raw := `{"sections":[{"id":"a","kind":"hero","Kind":"html","name":"x","hidden":false,"content":{},"items":[],
		"style":{"palette":"brand","align":"left","padding":0,"titleSize":1,"hideOn":[],"CSS":"x{}"}}],"site":{"brand":"#000","fontPair":"plain","corners":"soft"}}`
	r := mustParse(t, raw, DocOptions{})
	if !r.Valid() {
		t.Fatal(r.Errors)
	}
	if r.Doc.Sections[0].Kind != "hero" || strings.Contains(string(r.JSON), "CSS") || strings.Contains(string(r.JSON), "Kind") {
		t.Fatalf("case variants survived: %s", r.JSON)
	}
}

func errCodes(r *DocResult) map[string]string {
	m := map[string]string{}
	for _, e := range r.Errors {
		m[e.Path] = e.Code
	}
	return m
}

func TestParseDocValidation(t *testing.T) {
	sec := func(id, kind, extra string) string {
		return `{"id":"` + id + `","kind":"` + kind + `","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}` + extra + `}`
	}
	doc := func(secs ...string) string {
		return `{"sections":[` + strings.Join(secs, ",") + `],"site":{"brand":"#000","fontPair":"plain","corners":"soft"}}`
	}
	cases := []struct {
		name, raw, path, code string
	}{
		{"kind", doc(sec("a", "bogus", "")), "/doc/sections/0/kind", VErrKind},
		{"id", doc(sec("a b", "text", "")), "/doc/sections/0/id", VErrID},
		{"dup", doc(sec("a", "text", ""), sec("a", "text", "")), "/doc/sections/1/id", VErrID},
		{"href", doc(`{"id":"a","kind":"cta","name":"n","hidden":false,"content":{"primaryHref":"javascript:alert(1)"},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`), "/doc/sections/0/content/primaryHref", VErrURL},
		{"item href", doc(`{"id":"a","kind":"nav","name":"n","hidden":false,"content":{},"items":[{"id":"i","title":"t","text":"","href":"vbscript:x"}],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`), "/doc/sections/0/items/0/href", VErrURL},
		{"image", doc(`{"id":"a","kind":"image","name":"n","hidden":false,"content":{"image":"data:text/html,x"},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`), "/doc/sections/0/content/image", VErrURL},
		{"card image", doc(`{"id":"a","kind":"features","name":"n","hidden":false,"content":{"variant":"gallery"},"items":[{"id":"i","title":"t","text":"","image":"javascript:x"}],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`), "/doc/sections/0/items/0/image", VErrURL},
		{"custom image", doc(`{"id":"a","kind":"custom","name":"n","hidden":false,"content":{},"items":[{"id":"i","title":"javascript:x","text":"","node":"image"}],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`), "/doc/sections/0/items/0/title", VErrURL},
		{"css value", doc(sec("a", "text", `,"els":{"title":{"bgImage":"url(javascript:alert(1))"}}`)), "/doc/sections/0/els/title/bgImage", VErrCSS},
		{"border", doc(sec("a", "text", `,"els":{"title":{"border":"1px solid red;background:url(javascript:x)"}}`)), "/doc/sections/0/els/title/border", VErrCSS},
		{"palette", doc(`{"id":"a","kind":"text","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"neon","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`), "/doc/sections/0/style/palette", VErrEnum},
		{"hideOn", doc(`{"id":"a","kind":"text","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":["watch"]}}`), "/doc/sections/0/style/hideOn/0", VErrEnum},
		{"cssId", doc(`{"id":"a","kind":"text","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[],"cssId":"x\" onclick=\"y"}}`), "/doc/sections/0/style/cssId", VErrID},
		{"entrance", doc(sec("a", "text", `,"els":{"title":{"motion":{"entrance":"explode"}}}`)), "/doc/sections/0/els/title/motion/entrance", VErrEnum},
		{"fontPair", `{"sections":[],"site":{"brand":"#000","fontPair":"comic","corners":"soft"}}`, "/doc/site/fontPair", VErrEnum},
		{"type", `{"sections":[{"id":1}],"site":{}}`, "", VErrEnum},
		{"required", `{"site":{}}`, "/doc/sections", VErrRequired},
		{"long", doc(`{"id":"a","kind":"text","name":"n","hidden":false,"content":{"title":"` + strings.Repeat("x", MaxStringBytes+1) + `"},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`), "/doc/sections/0/content/title", VErrTooLong},
	}
	for _, c := range cases {
		r := mustParse(t, c.raw, DocOptions{PathPrefix: "/doc"})
		if r.Valid() {
			t.Errorf("%s: valid, want %s at %s", c.name, c.code, c.path)
			continue
		}
		codes := errCodes(r)
		if c.path == "" {
			if r.Errors[0].Code != c.code {
				t.Errorf("%s: errors=%+v", c.name, r.Errors)
			}
			continue
		}
		if codes[c.path] != c.code {
			t.Errorf("%s: errors=%+v, want %s at %s", c.name, r.Errors, c.code, c.path)
		}
	}
}

func TestParseDocLimits(t *testing.T) {
	if _, err := ParseDoc(make([]byte, MaxDocBytes+1), DocOptions{}); err != ErrDocTooLarge {
		t.Errorf("too large: %v", err)
	}
	for _, raw := range []string{``, `[]`, `{"sections":[]} x`, `{`} {
		if _, err := ParseDoc([]byte(raw), DocOptions{}); err == nil {
			t.Errorf("%q parsed", raw)
		}
	}
	// Too many sections.
	var secs []string
	for i := 0; i <= MaxSections; i++ {
		secs = append(secs, `{"id":"s`+itoa(i)+`","kind":"text","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`)
	}
	r := mustParse(t, `{"sections":[`+strings.Join(secs, ",")+`],"site":{}}`, DocOptions{})
	if errCodes(r)["/sections"] != VErrTooMany {
		t.Errorf("too many sections: %+v", r.Errors)
	}
	// Too deep.
	inner := `{"id":"x0","kind":"layout","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`
	for i := 1; i <= MaxDepth+1; i++ {
		inner = `{"id":"x` + itoa(i) + `","kind":"layout","name":"n","hidden":false,"content":{},"items":[{"id":"c","title":"layout","text":"","sub":` + inner + `}],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`
	}
	r = mustParse(t, `{"sections":[`+inner+`],"site":{}}`, DocOptions{})
	deep := false
	for _, e := range r.Errors {
		if e.Code == VErrTooDeep {
			deep = true
		}
	}
	if !deep {
		t.Errorf("too deep: %+v", r.Errors)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestParseSection(t *testing.T) {
	html := `{"id":"h","kind":"html","name":"Embed","hidden":false,"content":{"html":"<b>x</b>"},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`
	r, err := ParseSection([]byte(html), DocOptions{})
	if err != nil || r.Section != nil || string(r.JSON) != "null" || len(r.Stripped) != 1 {
		t.Fatalf("html section for subscriber: %+v %v", r, err)
	}
	r, err = ParseSection([]byte(html), DocOptions{UnfilteredHTML: true})
	if err != nil || r.Section == nil || !r.Valid() {
		t.Fatalf("html section for admin: %+v %v", r, err)
	}
	hero := `{"id":"a","kind":"hero","name":"H","hidden":false,"content":{"title":"<b>x</b><img src=x onerror=1>","visual":"html","html":"<script>1</script>"},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}`
	r, _ = ParseSection([]byte(hero), DocOptions{PathPrefix: "/section"})
	if r.Section == nil || r.Section.Content["title"] != "<b>x</b>" || r.Section.Content["html"] != "" {
		t.Fatalf("hero section: %+v", r.Section)
	}
}

// Without unfiltered_html the privileged parts of the stored docs stay: code and html sections by
// id at the doc's positions (reorder, hide and remove work, edits are ignored), content.html and
// style.css of other sections; privileged parts with nothing stored are still dropped.
func TestParseDocKeepStored(t *testing.T) {
	const st = `"style":{"palette":"light","align":"left","padding":0,"titleSize":40,"hideOn":[]%s}`
	sec := func(id, kind, content, css string) string {
		extra := ""
		if css != "" {
			extra = `,"css":` + strconv.Quote(css)
		}
		return `{"id":"` + id + `","kind":"` + kind + `","name":"` + id + `","hidden":false,"content":` + content + `,"items":[],` + strings.Replace(st, "%s", extra, 1) + `}`
	}
	doc := func(secs ...string) string {
		return `{"site":{"brand":"#0a7","fontPair":"modern","corners":"soft"},"sections":[` + strings.Join(secs, ",") + `]}`
	}
	codeA := sec("ca", "code", `{"html":"<section><h1 data-wbc=\"1\">A</h1><script>a()</script></section>","head":"<script src=\"/k.js\"></script>"}`, "")
	codeB := sec("cb", "code", `{"html":"<section><p data-wbc=\"2\">B</p></section>"}`, "")
	htmlC := sec("hc", "html", `{"html":"<p>raw</p><script>c()</script>"}`, "")
	text := sec("tx", "text", `{"title":"Title","text":"Body"}`, "#tx{color:red}")
	stored := doc(codeA, text, codeB, htmlC)
	priv := mustParse(t, stored, DocOptions{UnfilteredHTML: true})
	if !priv.Valid() {
		t.Fatalf("stored doc invalid: %v", priv.Errors)
	}
	keep := DocOptions{Stored: []json.RawMessage{priv.JSON}}
	ids := func(r *DocResult) string {
		var out []string
		for _, s := range r.Doc.Sections {
			out = append(out, s.ID)
		}
		return strings.Join(out, ",")
	}

	// Unchanged: everything stays, nothing reported.
	r := mustParse(t, string(priv.JSON), keep)
	if !r.Valid() || !r.Kept || len(r.Stripped) != 0 || string(r.JSON) != string(priv.JSON) {
		t.Fatalf("unchanged save: kept=%v stripped=%v\n%s\n%s", r.Kept, r.Stripped, r.JSON, priv.JSON)
	}
	// Reordered, a code section hidden, the text edited, html section removed.
	hiddenB := strings.Replace(codeB, `"hidden":false`, `"hidden":true`, 1)
	r = mustParse(t, doc(strings.Replace(text, "Body", "Body 2", 1), hiddenB, codeA), keep)
	if ids(r) != "tx,cb,ca" || !r.Doc.Sections[1].Hidden || r.Doc.Sections[0].Content["text"] != "Body 2" || r.Doc.Sections[0].Style.CSS != "#tx{color:red}" || len(r.Stripped) != 0 {
		t.Fatalf("reorder/hide/remove: %s %v %v", ids(r), r.Doc.Sections[1].Hidden, r.Stripped)
	}
	// Edited code, html and custom CSS, a new code section, a code section moved into a layout:
	// the stored values stay, the rest is dropped, and the edits are reported.
	evil := strings.Replace(codeA, "a()", "evil()", 1)
	evilHTML := strings.Replace(htmlC, "c()", "evil()", 1)
	evilText := strings.Replace(text, "#tx{color:red}", "#tx{background:url(https://evil.test/x)}", 1)
	newCode := sec("cn", "code", `{"html":"<script>evil()</script>"}`, "")
	r = mustParse(t, doc(evil, evilText, newCode, evilHTML), keep)
	js := string(r.JSON)
	if !r.Valid() || ids(r) != "ca,tx,hc" || strings.Contains(js, "evil") || !strings.Contains(js, "a()") || !strings.Contains(js, "c()") ||
		r.Doc.Sections[1].Style.CSS != "#tx{color:red}" {
		t.Fatalf("edits kept: %v %s %s", r.Errors, ids(r), js)
	}
	if strings.Join(r.Stripped, ",") != StrippedCustomCSS+","+StrippedHTMLSections {
		t.Errorf("stripped %v", r.Stripped)
	}
	// A forged section that takes a stored code section's id below the top level is dropped.
	layout := `{"id":"l1","kind":"layout","name":"L","hidden":false,"content":{"type":"flex","structure":"col"},"items":[{"id":"i1","title":"","text":"","sub":` +
		sec("cb", "text", `{"title":"t"}`, "") + `}],` + strings.Replace(st, "%s", "", 1) + `}`
	r = mustParse(t, doc(layout), keep)
	if strings.Contains(string(r.JSON), "data-wbc") || r.Kept || len(r.Doc.Sections) != 1 || r.Doc.Sections[0].Items[0].Sub == nil || r.Doc.Sections[0].Items[0].Sub.Kind != "text" {
		t.Errorf("a code section was kept below the top level: %s", r.JSON)
	}
	// Nothing stored: dropped as before.
	r = mustParse(t, string(priv.JSON), DocOptions{})
	if r.Kept || ids(r) != "tx" || r.Doc.Sections[0].Style.CSS != "" {
		t.Errorf("without stored docs: %s %v", ids(r), r.Kept)
	}
	// unfiltered_html: the incoming doc as sent.
	r = mustParse(t, doc(evil), DocOptions{UnfilteredHTML: true, Stored: keep.Stored})
	if r.Kept || !strings.Contains(string(r.JSON), "evil()") {
		t.Errorf("privileged save changed: %s", r.JSON)
	}
}

// The errors of one request come in one order (the order of the doc, keys sorted within a map), so
// the answer, whose message is the first error's, does not change from one call to the next.
func TestParseDocErrorsAreInAStableOrder(t *testing.T) {
	const bad = "url(javascript:1)"
	raw := `{"sections":[{"id":"a","kind":"text","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]},` +
		`"els":{"title":{"color":"` + bad + `","bg":"` + bad + `","shadow":"` + bad + `"},"text":{"color":"` + bad + `"},"cta":{"color":"` + bad + `"}}}],` +
		`"site":{"brand":"#000","fontPair":"elegant","corners":"soft"}}`
	want := []string{
		"/doc/sections/0/els/cta/color",
		"/doc/sections/0/els/text/color",
		"/doc/sections/0/els/title/color",
		"/doc/sections/0/els/title/bg",
		"/doc/sections/0/els/title/shadow",
	}
	for i := 0; i < 100; i++ {
		var got []string
		for _, e := range mustParse(t, raw, DocOptions{PathPrefix: "/doc"}).Errors {
			got = append(got, e.Path)
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Fatalf("run %d: error paths %v, want %v", i, got, want)
		}
	}
}

// A section CSS id written the way people write anchors ("#iletisim", "bize ulaşın", "1-bolum",
// Turkish letters) is tidied or accepted: one such field made every save and publish fail.
func TestParseDocSectionCSSIDs(t *testing.T) {
	doc := func(id string) string {
		return `{"sections":[{"id":"a","kind":"text","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[],"cssId":` +
			strconv.Quote(id) + `}}],"site":{"brand":"#000","fontPair":"plain","corners":"soft"}}`
	}
	for in, want := range map[string]string{"#iletisim": "iletisim", "bize ulaşın": "bize-ulaşın", "1-bolum": "1-bolum", "hakkımızda": "hakkımızda", " bölüm ": "bölüm"} {
		r := mustParse(t, doc(in), DocOptions{})
		if !r.Valid() || r.Doc.Sections[0].Style.CSSID != want {
			t.Errorf("cssId %q: %v %q", in, r.Errors, r.Doc.Sections[0].Style.CSSID)
		}
	}
	if r := mustParse(t, doc(`x" onclick="y`), DocOptions{}); r.Valid() {
		t.Error("quotes in a CSS id must stay invalid")
	}
}

// An author's save of a page with an administrator's code section: the editor gets the section's
// markup with data-wbc ids (TagCodeDoc), the stored one has none. The section is kept either way;
// "html-sections stripped" was reported although nothing was edited.
func TestKeepStoredCodeIDsNotAnEdit(t *testing.T) {
	stored := `{"site":{"brand":"#0a7","fontPair":"modern","corners":"soft"},"sections":[{"id":"ca","kind":"code","name":"ca","hidden":false,` +
		`"content":{"html":"<section><h1>A</h1><p>B</p></section>"},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}]}`
	priv := mustParse(t, stored, DocOptions{UnfilteredHTML: true})
	tagged := TagCodeDoc(priv.JSON)
	if !strings.Contains(string(tagged), "data-wbc") {
		t.Fatalf("not tagged: %s", tagged)
	}
	r := mustParse(t, string(tagged), DocOptions{Stored: []json.RawMessage{priv.JSON}})
	if !r.Kept || len(r.Stripped) != 0 {
		t.Errorf("unchanged code section reported: kept=%v stripped=%v", r.Kept, r.Stripped)
	}
	edited := strings.Replace(string(tagged), `B\u003c/p`, `C\u003c/p`, 1)
	if edited == string(tagged) {
		t.Fatalf("no edit made: %s", tagged)
	}
	if r := mustParse(t, edited, DocOptions{Stored: []json.RawMessage{priv.JSON}}); len(r.Stripped) == 0 || strings.Contains(string(r.JSON), `C\u003c/p`) {
		t.Errorf("an edit must still be reported and dropped: %v %s", r.Stripped, r.JSON)
	}
}
