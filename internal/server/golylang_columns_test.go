package server

import (
	"fmt"
	"strings"
	"testing"
)

// Up to pllCompactAfter languages get a column each; past it they fold into one Translations column so
// the Title column keeps its width.
func TestPllColumnsFoldPastLimit(t *testing.T) {
	mk := func(n int) ([]*pllLanguage, []pllCell) {
		var langs []*pllLanguage
		var cells []pllCell
		for i := 0; i < n; i++ {
			l := &pllLanguage{Slug: fmt.Sprintf("l%d", i), Name: fmt.Sprintf("Lang %d", i), Flag: "de"}
			if i == 1 {
				l.Flag = "" // no flag: the chip shows the code
			}
			langs = append(langs, l)
			c := pllCell{l: l, class: "pll_icon_add", href: "/wp-admin/post-new?new_lang=" + l.Slug, icon: "plus", title: "Add a translation in " + l.Name}
			if i == 0 {
				c = pllCell{l: l, class: "pll_icon_tick", href: "/wp-admin/post?post=1&amp;action=edit", icon: "yes", title: "Edit this item"}
			}
			cells = append(cells, c)
		}
		return langs, cells
	}

	langs, cells := mk(pllCompactAfter)
	if heads := pllColumnHeads(langs); len(heads) != pllCompactAfter || !strings.Contains(string(heads[0]), "column-language_l0") {
		t.Fatalf("%d languages: heads = %v", pllCompactAfter, heads)
	}
	if row := pllRowCells(cells); len(row) != pllCompactAfter || !strings.Contains(string(row[0]), `class="pll_icon_tick"`) {
		t.Fatalf("%d languages: cells = %v", pllCompactAfter, row)
	}

	langs, cells = mk(15)
	heads := pllColumnHeads(langs)
	if len(heads) != 1 || !strings.Contains(string(heads[0]), "column-translations") {
		t.Fatalf("15 languages: heads = %v", heads)
	}
	row := pllRowCells(cells)
	if len(row) != 1 {
		t.Fatalf("15 languages: %d cells", len(row))
	}
	got := string(row[0])
	for _, want := range []string{`<td class="column-translations" data-colname="Translations">`, `class="pll-chip pll_icon_tick"`,
		`href="/wp-admin/post-new?new_lang=l14"`, `title="Add a translation in Lang 14"`, `<span class="pll-chip-code" aria-hidden="true">L1</span>`,
		"\U0001F1E9\U0001F1EA"} {
		if !strings.Contains(got, want) {
			t.Errorf("Translations cell lacks %q", want)
		}
	}
	if strings.Contains(got, "column-language_") || strings.Contains(got, "pll-chip-state") || strings.Count(got, "pll-chip ") != 15 {
		t.Errorf("Translations cell: %s", got)
	}
}
