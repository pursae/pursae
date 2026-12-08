package blocks

import (
	"math/rand"
	"strings"
	"testing"
	"time"
)

// naiveAttrsEnd is the attrs scan as it was before attrScan: from i to the end of the document.
func naiveAttrsEnd(doc string, i int) (int, int, bool) {
	search := i
	for {
		k := strings.Index(doc[search:], "-->")
		if k < 0 {
			return 0, 0, false
		}
		end := search + k
		e := end
		if e > i && doc[e-1] == '/' {
			e--
		}
		w := e
		for w > i && isSpace(doc[w-1]) {
			w--
		}
		if w < e && w-1 >= i && doc[w-1] == '}' {
			return end, w, true
		}
		search = end + 3
	}
}

// attrScan answers exactly what the full rescan did, for increasing offsets on random documents.
func TestAttrScanMatchesRescan(t *testing.T) {
	parts := []string{"<!-- wp:a {", "} -->", "}-->", " /-->", "-->", "}", " ", "x", "{", "/", "<!-- /wp:a -->"}
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 2000; n++ {
		var sb strings.Builder
		for k := rng.Intn(20); k >= 0; k-- {
			sb.WriteString(parts[rng.Intn(len(parts))])
		}
		doc := sb.String()
		var as attrScan
		for i := 0; i < len(doc); i++ {
			if doc[i] != '{' {
				continue
			}
			e1, w1, ok1 := naiveAttrsEnd(doc, i)
			e2, w2, ok2 := as.find(doc, i)
			if ok1 != ok2 || (ok1 && (e1 != e2 || w1 != w2)) {
				t.Fatalf("%q at %d: rescan %d,%d,%v attrScan %d,%d,%v", doc, i, e1, w1, ok1, e2, w2, ok2)
			}
		}
	}
}

// Many unclosed "<!-- wp:x {" openers and a long InnerHTML parse in linear time.
func TestParseHostileInputLinear(t *testing.T) {
	doc := strings.Repeat("<!-- wp:x {", 200000) + "-->"
	start := time.Now()
	_ = Parse(doc)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("unclosed openers took %v", d)
	}
	doc = "<!-- wp:g -->" + strings.Repeat("<p>x</p><!-- wp:p /-->", 100000) + "<!-- /wp:g -->"
	start = time.Now()
	out := Parse(doc)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("many inner blocks took %v", d)
	}
	if len(out) != 1 || len(out[0].InnerBlocks) != 100000 || out[0].InnerHTML != strings.Repeat("<p>x</p>", 100000) {
		t.Fatalf("inner blocks parsed wrong: %d", len(out))
	}
}

func BenchmarkParseHostile(b *testing.B) {
	doc := strings.Repeat("<!-- wp:x {", 20000)
	for i := 0; i < b.N; i++ {
		_ = Parse(doc)
	}
}
