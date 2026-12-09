package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// The Add New dialog's "Where should it show?" step (Round B): a header, footer or popup is
// created with the rules of the chosen place; other types and unknown places are refused.
func TestWBCreateWhere(t *testing.T) {
	srv, base, admin := wbrStart(t)
	ctx := context.Background()
	create := func(body map[string]any) (int, int64) {
		t.Helper()
		code, v, _ := admin.do(http.MethodPost, "/web-builder/v2/templates", body, nil)
		if code != http.StatusCreated {
			return code, 0
		}
		return code, int64(wbrObj(v)["id"].(float64))
	}
	rules := func(id int64) []string {
		t.Helper()
		tp, err := srv.store.WebBuilder().Template(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return tp.Conditions
	}

	code, id := create(map[string]any{"type": "header", "where": "not-front"})
	if code != http.StatusCreated || !slices.Equal(rules(id), []string{"include/general", "exclude/singular/front_page"}) {
		t.Errorf("header not-front: %d %v", code, rules(id))
	}
	code, id = create(map[string]any{"type": "footer", "where": "pages"})
	if code != http.StatusCreated || !slices.Equal(rules(id), []string{"include/singular/page"}) {
		t.Errorf("footer pages: %d", code)
	}
	code, id = create(map[string]any{"type": "popup"})
	if code != http.StatusCreated || !slices.Equal(rules(id), []string{"include/general"}) {
		t.Errorf("popup default: %d %v", code, rules(id))
	}
	if code, _ = create(map[string]any{"type": "archive", "where": "front"}); code != http.StatusUnprocessableEntity {
		t.Errorf("archive with a place: %d, want 422", code)
	}
	if code, _ = create(map[string]any{"type": "header", "where": "mars"}); code != http.StatusUnprocessableEntity {
		t.Errorf("unknown place: %d, want 422", code)
	}

	// The dialog draws the step with one card per place.
	_ = srv.settings.Set(ctx, map[string]any{wbStartOption: "done"})
	_, body, _ := get(t, admin.c, base+wbThemeBuilderURL())
	for p := range webbuilder.WherePlaces {
		if !strings.Contains(body, `name="where" value="`+p+`"`) {
			t.Errorf("Add New lacks place %q", p)
		}
	}
}
