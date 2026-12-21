package themejson

import (
	"encoding/json"
	"testing"
)

// sanitize builds the schemas of only the blocks the input names; the result must be the one the
// schemas of every registered block give, and generating CSS must leave the tree as it was.
func TestSanitizeUsedBlocksOnly(t *testing.T) {
	blocks, err := CoreBlocks()
	if err != nil {
		t.Fatal(err)
	}
	names := blocks.Names()
	if len(names) < 50 {
		t.Fatalf("only %d core blocks", len(names))
	}
	inputs := []string{
		`{}`,
		`{"version":3,"styles":{"blocks":{}},"settings":{"blocks":{}}}`,
		`{"version":3,"styles":{"blocks":[]},"settings":{"blocks":[1]}}`,
		`{"version":3,"styles":{"color":{"text":"red","nope":1},"blocks":{"core/button":{"color":{"text":"red"},"nope":1,":hover":{"color":{"text":"blue"}},"elements":{"link":{"color":{"text":"red"},"x":1}}},"not/registered":{"color":{"text":"red"}}}}}`,
		`{"version":3,"styles":{"blocks":{"core/group":{"variations":{"section-1":{"color":{"text":"red"},"blocks":{"core/quote":{"color":{"text":"red","x":2}},"no/pe":{}},"elements":{"h1":{"color":{"text":"red"}}}},"unknown":{"color":{"text":"red"}}}}}}}`,
		`{"version":3,"settings":{"custom":{"blocks":{"core/list":{"a":1}}},"blocks":{"core/paragraph":{"color":{"text":true,"x":1},"viewport":{"mobile":"1px"}},"no/pe":{"color":{"text":true}}}}}`,
	}
	valid := map[string][]string{"core/group": {"section-1"}}
	for _, in := range inputs {
		o, err := DecodeObj([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		got := dump(t, sanitize(o.Clone(), blocks, valid))
		want := dump(t, sanitizeWith(o.Clone(), valid, names))
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
		tree := New(o, "theme", blocks)
		before := dump(t, tree.data)
		first := tree.Stylesheet([]string{"variables", "styles", "presets"}, nil, StylesheetOptions{IncludeBlockStyleVariations: true})
		if after := dump(t, tree.data); after != before {
			t.Errorf("Stylesheet changed the tree of %s:\n got %s\nwant %s", in, after, before)
		}
		if again := tree.Stylesheet([]string{"variables", "styles", "presets"}, nil, StylesheetOptions{IncludeBlockStyleVariations: true}); again != first {
			t.Errorf("the second stylesheet of %s differs", in)
		}
	}
}

func dump(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
