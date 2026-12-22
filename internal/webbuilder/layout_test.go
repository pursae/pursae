package webbuilder

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSplitLayout(t *testing.T) {
	root := `<div class="wb-page cv" data-wb-root="" style="--brand:#123">`
	for _, tc := range []struct {
		name, in, head, foot string
		ok                   bool
	}{
		{"both", root + `<nav>N</nav>` + LayoutSlotMarkup + `<footer>F</footer></div>`, root + `<nav>N</nav></div>`, root + `<footer>F</footer></div>`, true},
		{"sections", root + `<section id="a">A</section><section id="b">B</section>` + LayoutSlotMarkup + `<section id="c">C</section></div>`,
			root + `<section id="a">A</section><section id="b">B</section></div>`, root + `<section id="c">C</section></div>`, true},
		{"header only", root + `<nav>N</nav>` + LayoutSlotMarkup + `</div>`, root + `<nav>N</nav></div>`, "", true},
		{"footer only", root + LayoutSlotMarkup + `<footer>F</footer></div>`, "", root + `<footer>F</footer></div>`, true},
		{"slot only", root + LayoutSlotMarkup + `</div>`, "", "", true},
		{"no slot", root + `<nav>N</nav></div>`, "", "", false},
		{"two slots", root + LayoutSlotMarkup + `<nav>N</nav>` + LayoutSlotMarkup + `</div>`, "", "", false},
		{"code header ending in a script", root + `<header>H</header><script>a()</script>` + LayoutSlotMarkup + `<footer>F</footer></div>`,
			root + `<header>H</header><script>a()</script></div>`, root + `<footer>F</footer></div>`, true},
		{"code header ending in a comment", root + `<style>a{}</style><!-- end -->` + LayoutSlotMarkup + `</div>`, root + `<style>a{}</style><!-- end --></div>`, "", true},
		{"not a div", `<section>` + LayoutSlotMarkup + `</section>`, "", "", false},
	} {
		head, foot, ok := SplitLayout(tc.in)
		if ok != tc.ok || head != tc.head || foot != tc.foot {
			t.Errorf("%s: got (%q, %q, %v), want (%q, %q, %v)", tc.name, head, foot, ok, tc.head, tc.foot, tc.ok)
		}
	}
}

func TestSlotValidation(t *testing.T) {
	base, err := os.ReadFile("testdata/render/initial.doc.json")
	if err != nil {
		t.Fatal(err)
	}
	with := func(slots ...map[string]any) []byte {
		var d map[string]any
		if err := json.Unmarshal(base, &d); err != nil {
			t.Fatal(err)
		}
		secs := d["sections"].([]any)
		for _, s := range slots {
			secs = append(secs, s)
		}
		d["sections"] = secs
		raw, _ := json.Marshal(d)
		return raw
	}
	slot := func(id string) map[string]any { return map[string]any{"id": id, "kind": KindSlot} }
	for _, tc := range []struct {
		name string
		raw  []byte
		ok   bool
	}{
		{"none", with(), true},
		{"one", with(slot("s_slot1")), true},
		{"two", with(slot("s_slot1"), slot("s_slot2")), false},
		{"nested", with(map[string]any{"id": "s_lay1", "kind": KindLayout, "content": map[string]any{}, "items": []any{
			map[string]any{"id": "c_cell1", "title": "layout", "text": "", "sub": slot("s_slot1")}}}), false},
	} {
		res, err := ParseDoc(tc.raw, DocOptions{})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if res.Valid() != tc.ok {
			t.Errorf("%s: valid %v, want %v: %v", tc.name, res.Valid(), tc.ok, res.Errors)
		}
	}
}

func TestLayoutSettings(t *testing.T) {
	doc := `{"sections":[{"id":"s_a","kind":"nav","content":{"sticky":"1"}},{"id":"s_b","kind":"slot","content":{"sticky":"1","overlay":"","stretch":"1"}}]}`
	if got := LayoutSettings([]byte(doc)); got != (LayoutRegions{Sticky: true, Stretch: true}) {
		t.Errorf("got %+v", got)
	}
	if got := LayoutSettings([]byte(`{"sections":[{"id":"s_a","kind":"nav","content":{"sticky":"1"}}]}`)); got != (LayoutRegions{}) {
		t.Errorf("no slot: %+v", got)
	}
	if got := LayoutSettings([]byte(`not json`)); got != (LayoutRegions{}) {
		t.Errorf("bad doc: %+v", got)
	}
}
