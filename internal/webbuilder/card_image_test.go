package webbuilder

import (
	"strings"
	"testing"
)

// Patch 0036: a gallery card keeps its photo through validation and normalization.
func TestCardImageKept(t *testing.T) {
	raw := `{"sections":[{"id":"a","kind":"features","name":"n","hidden":false,"content":{"variant":"gallery"},"items":[{"id":"i","title":"t","text":"","image":"https://x.test/a.jpg"}],"style":{"palette":"light","align":"left","padding":0,"titleSize":1,"hideOn":[]}}],"site":{"brand":"#000","fontPair":"plain","corners":"soft"}}`
	r, err := ParseDoc([]byte(raw), DocOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Valid() {
		t.Fatalf("errors: %v", r.Errors)
	}
	if !strings.Contains(string(r.JSON), `"image":"https://x.test/a.jpg"`) {
		t.Fatalf("card image dropped: %s", r.JSON)
	}
}
