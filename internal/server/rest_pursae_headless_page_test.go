package server

import (
	"net/http"
	"strconv"
	"testing"
)

// The entries list of the Pursae Headless REST API takes the same page bounds as the delivery API's
// pagination[page] (1..hgMaxPage, else 400); it used to answer page 1 for page=hgMaxPage, above it,
// zero or negative instead.
func TestPursaeHeadlessRESTEntriesPageBounds(t *testing.T) {
	base, c, _ := hgSite(t)
	api := newRESTClient(t, c, base)
	if code, sc, _, _ := api.do("POST", "/pursae/v1/headless/types", map[string]any{"schema": map[string]any{
		"kind": "collectionType", "displayName": "Blog", "singularName": "blog", "pluralName": "blogs", "draftAndPublish": false,
		"attributes": []any{map[string]any{"name": "title", "type": "text"}}}}); code != http.StatusCreated {
		t.Fatalf("create type: %d %v", code, sc)
	}
	for i := 1; i <= 2; i++ {
		if code, e, _, _ := api.do("POST", "/pursae/v1/headless/entries/blog", map[string]any{"data": map[string]any{"title": "t" + strconv.Itoa(i)}}); code != http.StatusCreated {
			t.Fatalf("create entry: %d %v", code, e)
		}
	}
	list := func(page string) (int, []any) {
		code, _, l, _ := api.do("GET", "/pursae/v1/headless/entries/blog?per_page=1&page="+page, nil)
		return code, l
	}
	_, p1 := list("1")
	_, p2 := list("2")
	if len(p1) != 1 || len(p2) != 1 || p1[0].(map[string]any)["documentId"] == p2[0].(map[string]any)["documentId"] {
		t.Fatalf("pages 1 and 2 must hold different entries: %v %v", p1, p2)
	}
	if code, l := list(strconv.Itoa(hgMaxPage)); code != http.StatusOK || len(l) != 0 {
		t.Errorf("page=%d: %d with %d entries, want 200 and an empty page", hgMaxPage, code, len(l))
	}
	for _, page := range []string{strconv.Itoa(hgMaxPage + 1), "0", "-3", "abc", ""} {
		if code, _ := list(page); code != http.StatusBadRequest {
			t.Errorf("page=%q: %d, want 400", page, code)
		}
	}
}
