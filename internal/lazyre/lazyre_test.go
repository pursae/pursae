package lazyre

import "testing"

// Every pattern declared by any package linked into this test binary compiles. The server package's
// own test (TestAllLazyRegexpsCompile) runs the same check with all of Pursae linked in.
func TestAllCompile(t *testing.T) {
	r := MustCompile(`^a(b+)c$`)
	if !r.MatchString("abbc") || r.FindStringSubmatch("abbc")[1] != "bb" {
		t.Fatal("pattern does not behave like regexp")
	}
	first, second := r.Regexp(), r.Regexp()
	if first != second {
		t.Fatal("not compiled once")
	}
	for _, re := range All() {
		_ = re.Regexp()
	}
}

func TestBadPatternPanicsOnUse(t *testing.T) {
	r := &Regexp{expr: "("} // not registered, so TestAllCompile is unaffected
	defer func() {
		if recover() == nil {
			t.Fatal("a bad pattern must panic when first used")
		}
	}()
	r.MatchString("x")
}
