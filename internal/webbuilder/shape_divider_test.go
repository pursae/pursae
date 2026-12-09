package webbuilder

import (
	"strings"
	"testing"
)

// Patch 0038: shape divider fields survive validation and normalization; bad values are rejected.
func TestShapeDividerKept(t *testing.T) {
	doc := func(bg string) string {
		return `{"sections":[{"id":"a","kind":"text","name":"n","hidden":false,"content":{},"items":[],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]},"bg":` + bg + `}],"site":{"brand":"#000","fontPair":"plain","corners":"soft"}}`
	}
	r, err := ParseDoc([]byte(doc(`{"shapeTop":"curve","shapeBottom":"wave","shapeColor":"#f5f5f5","shapeHeight":90,"shapeFlip":true}`)), DocOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Valid() {
		t.Fatalf("errors: %v", r.Errors)
	}
	for _, want := range []string{`"shapeTop":"curve"`, `"shapeBottom":"wave"`, `"shapeColor":"#f5f5f5"`, `"shapeHeight":90`, `"shapeFlip":true`} {
		if !strings.Contains(string(r.JSON), want) {
			t.Errorf("%s dropped: %s", want, r.JSON)
		}
	}
	bg := r.Doc.Sections[0].Bg
	if bg == nil || bg.ShapeBottom != "wave" || bg.ShapeTop != "curve" || bg.ShapeHeight == nil || *bg.ShapeHeight != 90 || !bg.ShapeFlip {
		t.Fatalf("typed bg: %+v", bg)
	}

	bad := []struct{ name, bg, path, code string }{
		{"top enum", `{"shapeTop":"spiral"}`, "/sections/0/bg/shapeTop", VErrEnum},
		{"bottom enum", `{"shapeBottom":"x"}`, "/sections/0/bg/shapeBottom", VErrEnum},
		{"color css", `{"shapeColor":"red;background:url(javascript:x)"}`, "/sections/0/bg/shapeColor", VErrCSS},
		{"height", `{"shapeHeight":5000}`, "/sections/0/bg/shapeHeight", VErrEnum},
	}
	for _, c := range bad {
		r, err := ParseDoc([]byte(doc(c.bg)), DocOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if got := errCodes(r)[c.path]; got != c.code {
			t.Errorf("%s: code at %s = %q, want %q (errors %v)", c.name, c.path, got, c.code, r.Errors)
		}
	}
}
