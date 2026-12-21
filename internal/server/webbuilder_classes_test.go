package server

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"wpgo/internal/webbuilder"
)

// Global classes: PUT / GET web-builder/v2/classes (validation, rights), the class stylesheet on a
// page whose markup uses a class (Hello Pursae parts and a page's own doc), none elsewhere, and the
// editor boot.
func TestWBGlobalClasses(t *testing.T) {
	srv, base, admin := wbtfStart(t)
	rc := newWBRClient(t, admin, base)
	const path = "/web-builder/v2/classes"

	if code, v, _ := rc.do(http.MethodGet, path, nil, nil); code != http.StatusOK || len(wbrObj(wbrObj(v)["classes"])) != 0 {
		t.Fatalf("get empty: %d %v", code, v)
	}
	good := map[string]any{"classes": map[string]any{
		"c_btn01": map[string]any{"label": " Button ", "v": []any{
			map[string]any{"bp": "", "st": "", "p": map[string]any{"border-radius": "99px"}},
			map[string]any{"bp": "", "st": "hover", "p": map[string]any{"color": "red"}}}},
	}}
	code, v, _ := rc.do(http.MethodPut, path, good, nil)
	if code != http.StatusOK || wbrObj(wbrObj(wbrObj(v)["classes"])["c_btn01"])["label"] != "Button" {
		t.Fatalf("put: %d %v", code, v)
	}
	if got := srv.wbSiteClasses(); got["c_btn01"].Label != "Button" || len(got["c_btn01"].V) != 2 {
		t.Fatalf("stored: %+v", got)
	}

	// Invalid classes are refused and nothing changes.
	for name, body := range map[string]map[string]any{
		"bad id":  {"classes": map[string]any{"Button": map[string]any{"label": "x", "v": []any{}}}},
		"no name": {"classes": map[string]any{"c_btn02": map[string]any{"label": "", "v": []any{}}}},
		"bad css": {"classes": map[string]any{"c_btn02": map[string]any{"label": "x", "v": []any{map[string]any{"bp": "", "st": "", "p": map[string]any{"background": "url(javascript:alert(1))"}}}}}},
		"breaks":  {"classes": map[string]any{"c_btn02": map[string]any{"label": "x", "v": []any{map[string]any{"bp": "", "st": "", "p": map[string]any{"color": "red}body{color:blue"}}}}}},
	} {
		if code, v, _ := rc.do(http.MethodPut, path, body, nil); code != http.StatusUnprocessableEntity && code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", name, code, v)
		}
	}
	if len(srv.wbSiteClasses()) != 1 {
		t.Fatal("a refused PUT changed the classes")
	}
	// An author reads them but may not change them.
	author := wbrUser(t, srv, base, "classauthor", "author")
	if code, _, _ := author.do(http.MethodGet, path, nil, nil); code != http.StatusOK {
		t.Errorf("author get: %d", code)
	}
	if code, _, _ := author.do(http.MethodPut, path, map[string]any{"classes": map[string]any{}}, nil); code != http.StatusForbidden {
		t.Errorf("author put: %d", code)
	}

	// A page that uses the class gets the class stylesheet before its own CSS; one that does not, none.
	wbtfPage(t, srv, "page", "Classy Page", `<section><h2 data-wb-cls="c_btn01">CLASSY</h2></section>`, "", `{"layout":"site"}`)
	wbtfPage(t, srv, "page", "Plain Classless", `<section><h2>PLAIN</h2></section>`, "", `{"layout":"site"}`)
	_, body := wbtfGet(t, base+"/classy-page/")
	wbtfWant(t, "classy", body, "CLASSY", `<style id="wb-classes">`, `[data-wb-cls~="c_btn01"]:not(#_):not(#_){border-radius:99px !important;}`)
	_, body = wbtfGet(t, base+"/plain-classless/")
	wbtfBad(t, "plain", body, `id="wb-classes"`)

	// A class edit shows at once, without publishing the page again.
	good["classes"].(map[string]any)["c_btn01"].(map[string]any)["v"] = []any{map[string]any{"bp": "", "st": "", "p": map[string]any{"border-radius": "4px"}}}
	if code, v, _ := rc.do(http.MethodPut, path, good, nil); code != http.StatusOK {
		t.Fatalf("put 2: %d %v", code, v)
	}
	_, body = wbtfGet(t, base+"/classy-page/")
	wbtfWant(t, "edited", body, "border-radius:4px !important")
	wbtfBad(t, "edited", body, "border-radius:99px !important")
	if !strings.Contains(srv.wbClassesStyle(`x data-wb-cls="c_btn01"`), "4px") || srv.wbClassesStyle("<p>no class</p>") != "" {
		t.Error("wbClassesStyle")
	}

	// The editor boot: the classes for every editor, editable for administrators only.
	var boot webbuilder.SiteBoot
	srv.wbBootClasses(&boot, nil)
	if boot.Classes["c_btn01"].Label != "Button" || boot.ClassesEditable {
		t.Errorf("boot: %+v", boot)
	}

	// Deleting every class clears the option.
	if code, _, _ := rc.do(http.MethodPut, path, map[string]any{"classes": map[string]any{}}, nil); code != http.StatusOK || srv.settings.String(wbClassesOption) != "" {
		t.Errorf("clear: %d %q", code, srv.settings.String(wbClassesOption))
	}
	_, body = wbtfGet(t, base+"/classy-page/")
	wbtfBad(t, "cleared", body, `id="wb-classes"`)
}

// Two open editors: each save applies that editor's own changes, so neither undoes the other's.
func TestWBClassesMerge(t *testing.T) {
	srv, base, admin := wbtfStart(t)
	rc := newWBRClient(t, admin, base)
	cls := func(m map[string]string) map[string]any {
		out := map[string]any{}
		for id, label := range m {
			out[id] = map[string]any{"label": label, "v": []any{}}
		}
		return out
	}
	save := func(base, next map[string]string) {
		t.Helper()
		body := map[string]any{"classes": cls(next)}
		if base != nil {
			body["base"] = cls(base)
		}
		if code, v, _ := rc.do(http.MethodPut, "/web-builder/v2/classes", body, nil); code != http.StatusOK {
			t.Fatalf("put: %d %v", code, v)
		}
	}
	start := map[string]string{"c_aaaa1": "A", "c_bbbb1": "B", "c_cccc1": "C"}
	save(nil, start)
	save(start, map[string]string{"c_aaaa1": "A2", "c_bbbb1": "B", "c_cccc1": "C", "c_dddd1": "D"}) // editor 1: edits A, adds D
	save(start, map[string]string{"c_aaaa1": "A", "c_bbbb1": "B2", "c_eeee1": "E"})                 // editor 2: edits B, deletes C, adds E
	got := map[string]string{}
	for id, e := range srv.wbSiteClasses() {
		got[id] = e.Label
	}
	if want := map[string]string{"c_aaaa1": "A2", "c_bbbb1": "B2", "c_dddd1": "D", "c_eeee1": "E"}; !maps.Equal(got, want) {
		t.Errorf("merged %v, want %v", got, want)
	}
	save(nil, map[string]string{"c_aaaa1": "A"}) // without base: replaced
	if n := len(srv.wbSiteClasses()); n != 1 {
		t.Errorf("replace left %d classes", n)
	}
}
