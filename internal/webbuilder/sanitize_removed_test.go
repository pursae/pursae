package webbuilder

import (
	"strings"
	"testing"
)

// A link without an address ("#", what a new button started with) is not a safety matter; what is
// taken out for safety is named.
func TestSnapshotRemovedNames(t *testing.T) {
	run := func(body string) (string, bool, []string) {
		t.Helper()
		var removed []string
		out, changed, err := SanitizeSnapshot(`<div class="wb-page" data-wb-root="1">`+body+`</div>`, SnapshotOptions{Removed: &removed})
		if err != nil {
			t.Fatal(err)
		}
		return out, changed, removed
	}
	out, changed, removed := run(`<a href="#">Start</a><a href="">More</a><a href="#top">Up</a>`)
	if changed || len(removed) != 0 || !strings.Contains(out, "<a>Start</a>") || !strings.Contains(out, `href="#top"`) {
		t.Fatalf("empty links: changed %v, removed %v, %s", changed, removed, out)
	}
	_, changed, removed = run(`<p onclick="x()">a</p><script>1</script><script>2</script><a href="javascript:alert(1)">x</a>`)
	if got := strings.Join(removed, " | "); !changed || got != "onclick | <script> | href=javascript:alert(1)" {
		t.Fatalf("removed = %q, changed %v", got, changed)
	}
	_, _, removed = run(strings.Repeat(`<a href="javascript:`+strings.Repeat("a", 200)+`">x</a>`, 3) + `<x-a></x-a><x-b></x-b><x-c></x-c><x-d></x-d><x-e></x-e><x-f></x-f><x-g></x-g><x-h></x-h>`)
	if len(removed) != maxRemovedNames || len([]rune(removed[0])) != 61 {
		t.Fatalf("limits: %d names, first %q", len(removed), removed[0])
	}
}
