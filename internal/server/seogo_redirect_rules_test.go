package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// redirectSave sends the form of Pursae SEO › Redirections and returns the page after it.
func redirectSave(t *testing.T, c *http.Client, base string, set url.Values) string {
	t.Helper()
	edit := ""
	if id := set.Get("id"); id != "" {
		edit = "&edit=" + id
	}
	_, body, _ := get(t, c, base+"/wp-admin/seogo?page=redirections"+edit)
	form := url.Values{"_wpnonce": {formNonce(t, body)}, "action": {"save"}, "id": {"0"}, "code": {"301"}, "match_type": {"exact"}, "status": {"active"}, "keep_query": {"1"}}
	for k, v := range set {
		form[k] = v
	}
	code, out, loc := post(t, c, base+"/wp-admin/seogo?page=redirections", form)
	if code == http.StatusFound || code == http.StatusSeeOther {
		_, out, _ = get(t, c, base+strings.TrimPrefix(loc, base))
	}
	return out
}

func redirectTo(t *testing.T, base, from string) (int, string) {
	t.Helper()
	r := anonGet(t, base+from)
	return r.StatusCode, strings.TrimPrefix(r.Header.Get("Location"), base)
}

// Campaign parameters travel along with a redirect; a rule can leave them out.
func TestSEORedirectKeepsQuery(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	redirectSave(t, c, base, url.Values{"source": {"/eski"}, "target": {"/yeni/?renk=mavi"}})
	redirectSave(t, c, base, url.Values{"source": {"/sade"}, "target": {"/yeni/"}, "keep_query": {}})
	redirectSave(t, c, base, url.Values{"source": {`^urun\?id=(\d+)$`}, "target": {"/urunler/$1/"}, "match_type": {"regex"}})
	for from, want := range map[string]string{
		"/eski/?utm_source=bulten&renk=kirmizi": "/yeni/?renk=mavi&utm_source=bulten",
		"/eski/":                                "/yeni/?renk=mavi",
		"/sade/?utm_source=bulten":              "/yeni/",
		"/urun?id=12":                           "/urunler/12/",
	} {
		if code, loc := redirectTo(t, base, from); code != http.StatusMovedPermanently || loc != want {
			t.Errorf("%s: %d %s, want %s", from, code, loc, want)
		}
	}
	// The choice comes back in the form, over REST and in the export.
	rows, err := srv.seogoRedirectRows(t.Context(), false)
	if err != nil || len(rows) != 3 || rows[0].DropQuery || !rows[1].DropQuery {
		t.Fatalf("rows: %v %v", rows, err)
	}
	if _, body, _ := get(t, c, base+"/wp-admin/seogo?page=redirections&edit="+itoa64(rows[1].ID)); strings.Contains(body, `name="keep_query" value="1" checked`) {
		t.Error("the form shows the parameters as kept")
	}
	code, out := restSend(t, c, base, http.MethodPost, "/wp-json/pursae/v1/seo/redirects", `{"source":"/rest","target":"/yeni/","keep_query":false}`)
	if code >= 300 || !strings.Contains(out, `"keep_query":false`) {
		t.Errorf("REST: %d %s", code, out)
	}
	if code, loc := redirectTo(t, base, "/rest?a=1"); code != http.StatusMovedPermanently || loc != "/yeni/" {
		t.Errorf("REST rule: %d %s", code, loc)
	}
}

// Rules that lead visitors in a circle are refused, and never followed when they exist already.
func TestSEORedirectCircles(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	const circle = "This redirect would send visitors in a circle"
	redirectSave(t, c, base, url.Values{"source": {"/bir"}, "target": {"/iki/"}})
	redirectSave(t, c, base, url.Values{"source": {"/iki"}, "target": {"/uc/"}})
	if out := redirectSave(t, c, base, url.Values{"source": {"/uc"}, "target": {"/bir/"}}); !strings.Contains(out, circle) {
		t.Errorf("a circle of three rules was accepted")
	}
	if out := redirectSave(t, c, base, url.Values{"source": {"/ayni"}, "target": {base + "/ayni/"}}); !strings.Contains(out, "The destination is the source itself.") {
		t.Errorf("a rule that leads to itself was accepted")
	}
	for _, target := range []string{"javascript:alert(1)", "data:text/html,x", "ftp://example.com/x"} {
		if out := redirectSave(t, c, base, url.Values{"source": {"/kotu"}, "target": {target}}); !strings.Contains(out, "The destination must be a path on this site") {
			t.Errorf("%s was accepted", target)
		}
	}
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/pursae/v1/seo/redirects", `{"source":"/uc","target":"/bir/"}`); code != http.StatusBadRequest || !strings.Contains(out, circle) {
		t.Errorf("REST: %d %s", code, out)
	}
	rows, _ := srv.seogoRedirectRows(t.Context(), false)
	if len(rows) != 2 {
		t.Fatalf("%d rules stored, want 2", len(rows))
	}
	// Changing a rule to its own opposite is judged without the old version of it.
	if out := redirectSave(t, c, base, url.Values{"id": {itoa64(rows[1].ID)}, "source": {"/iki"}, "target": {"/bir/"}}); !strings.Contains(out, circle) {
		t.Errorf("an edit that makes a circle was accepted")
	}
	// Made before this check, or by an import: the visitor gets the site's own answer, not an error of the browser.
	if err := srv.seogoAddRedirect(t.Context(), &seogoRedirectRow{Source: "/uc", Target: "/bir/"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/bir/", "/iki/", "/uc/"} {
		if code, loc := redirectTo(t, base, p); code != http.StatusNotFound {
			t.Errorf("%s: %d %s, want 404", p, code, loc)
		}
	}
}

// Renaming a page there and back leaves one working redirect, not two that point at each other.
func TestSEORenameThereAndBack(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	id, _ := guessCreate(t, c, base, "pages", map[string]any{"title": "Hakkında", "slug": "hakkinda"})
	for _, slug := range []string{"biz", "hakkinda", "biz", "hakkinda"} {
		if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/pages/"+strconv.FormatInt(id, 10), `{"slug":"`+slug+`"}`); code != http.StatusOK {
			t.Fatalf("rename to %s: %d %s", slug, code, out)
		}
		if r := anonGet(t, base+"/"+slug+"/"); r.StatusCode != http.StatusOK {
			t.Fatalf("/%s/ after the rename: %d %s", slug, r.StatusCode, r.Header.Get("Location"))
		}
	}
	guessWant(t, base, "/biz/", "/hakkinda/")
	rows, _ := srv.seogoRedirectRows(t.Context(), false)
	if len(rows) != 1 {
		t.Errorf("%d redirects after renaming back, want 1", len(rows))
	}
}

// Quick Edit, REST and the full screen all leave a redirect behind when a category's address changes.
func TestSEOTermRedirectEveryWay(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/categories", `{"name":"Haber","slug":"haber"}`)
	if code != http.StatusCreated {
		t.Fatalf("category: %d %s", code, out)
	}
	id := jsonID(t, out)
	guessCreate(t, c, base, "posts", map[string]any{"title": "Bir haber", "categories": []int64{id}})
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/categories/"+itoa64(id), `{"slug":"haberler"}`); code != http.StatusOK {
		t.Fatalf("REST rename: %d %s", code, out)
	}
	guessWant(t, base, "/category/haber/", "/category/haberler/")
	_, body, _ := get(t, c, base+"/wp-admin/edit-tags?taxonomy=category")
	nonce := attr(t, body, `id="_inline_edit" name="_inline_edit" value="([^"]+)"`)
	post(t, c, base+"/wp-admin/admin-ajax", url.Values{"action": {"inline-save-tax"}, "_inline_edit": {nonce}, "tax_type": {"tag"}, "tax_ID": {itoa64(id)},
		"taxonomy": {"category"}, "post_type": {"post"}, "name": {"Haber"}, "slug": {"son-haberler"}})
	guessWant(t, base, "/category/haberler/", "/category/son-haberler/")
}

// The links below a redirect work without the bulk menu, and only with the form's nonce.
func TestSEORedirectRowActions(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	redirectSave(t, c, base, url.Values{"source": {"/eski"}, "target": {"/yeni/"}})
	rows, _ := srv.seogoRedirectRows(t.Context(), false)
	id := itoa64(rows[0].ID)
	press := func(action, nonce string) string {
		_, body, _ := get(t, c, base+"/wp-admin/seogo?page=redirections")
		if !strings.Contains(body, `name="row" value="`+action+`:`+id+`"`) {
			t.Errorf("no %q below the redirect", action)
		}
		if nonce == "" {
			nonce = formNonce(t, body)
		}
		// As the browser sends it: the bulk menu is part of the same form.
		post(t, c, base+"/wp-admin/seogo?page=redirections", url.Values{"_wpnonce": {nonce}, "action": {""}, "row": {action + ":" + id}})
		rows, _ := srv.seogoRedirectRows(t.Context(), false)
		if len(rows) == 0 {
			return ""
		}
		return rows[0].Status
	}
	if st := press("deactivate", "wrong"); st != "active" {
		t.Errorf("a wrong nonce was accepted: %s", st)
	}
	if st := press("deactivate", ""); st != "inactive" {
		t.Errorf("after Deactivate: %s", st)
	}
	if st := press("activate", ""); st != "active" {
		t.Errorf("after Activate: %s", st)
	}
	if st := press("delete", ""); st != "" {
		t.Errorf("after Delete: %s", st)
	}
}

// 410 shows the theme's "not found" page in the site's language with the right status; 451 a page of its own.
func TestSEOGonePages(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	gooTRSetup(t, srv)
	redirectSave(t, c, base, url.Values{"source": {"/bitti"}, "target": {""}, "code": {"410"}})
	redirectSave(t, c, base, url.Values{"source": {"/yasak"}, "target": {""}, "code": {"451"}})
	missing := bodyOf(anonGet(t, base+"/hic-yok/"))
	gone := anonGet(t, base+"/bitti/")
	body := bodyOf(gone)
	if gone.StatusCode != http.StatusGone || !strings.Contains(body, `<html lang="tr`) || !strings.Contains(missing, "error404") || !strings.Contains(body, "error404") {
		t.Errorf("410: %d %.300s", gone.StatusCode, body)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/yasak/", nil)
	req.Header.Set("Accept", "text/html,*/*")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body := bodyOf(resp); resp.StatusCode != http.StatusUnavailableForLegalReasons || !strings.Contains(body, `<html lang="tr-TR"`) || strings.Contains(body, "This content is unavailable") {
		t.Errorf("451: %d %s", resp.StatusCode, body)
	}
	var n int
	if err := srv.store.Pool.QueryRow(t.Context(), `SELECT count(*) FROM seogo_404 WHERE uri LIKE '%bitti%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("410 counted as a missing page: %d %v", n, err)
	}
}

// The 404 Monitor counts every visit, also those the page cache answers.
func TestSEO404CountsCachedHits(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	o := srv.seogoOpts().clone()
	o.Modules["monitor"] = true
	if err := srv.seogoSave(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(t.Context(), map[string]any{"wpgo_cache_enabled": true}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	hits := 0
	for range 12 {
		if r := anonGet(t, base+"/kirik-link/"); r.Header.Get("X-WPGo-Cache") == "hit" {
			hits++
		}
	}
	if hits == 0 {
		t.Fatal("the 404 page was never served from the cache")
	}
	body := ""
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) { // the first visit is written in the background
		if _, body, _ = get(t, c, base+"/wp-admin/seogo?page=404"); strings.Contains(body, "<td>12</td>") {
			return
		}
	}
	t.Errorf("12 visits are not counted: %.600s", body[max(strings.Index(body, "kirik-link"), 0):])
}

// noindex set over REST (and so by an AI assistant) takes the page out of the cached site map at once.
func TestSEONoindexOverRESTLeavesSitemap(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	seogoToggle(t, c, base, "activate")
	if err := srv.settings.Set(t.Context(), map[string]any{"wpgo_cache_enabled": true, "blog_public": true}); err != nil {
		t.Fatal(err)
	}
	srv.configureCache()
	id, path := guessCreate(t, c, base, "pages", map[string]any{"title": "Gizli kampanya", "slug": "gizli-kampanya"})
	find := func() string {
		r := anonGet(t, base+"/page-sitemap.xml")
		if r.StatusCode != http.StatusOK {
			t.Fatalf("the site map of the pages: %d", r.StatusCode)
		}
		return bodyOf(r)
	}
	find()
	if !strings.Contains(find(), path) {
		t.Fatal("the page is not in the site map")
	}
	raw, _ := json.Marshal(map[string]any{"fields": map[string]any{"noindex": "1"}})
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/seogo/v1/meta/"+itoa64(id), string(raw)); code != http.StatusOK {
		t.Fatalf("meta: %d %s", code, out)
	}
	if body := bodyOf(anonGet(t, base+path)); !strings.Contains(body, "noindex") {
		t.Fatal("the page is not noindex; the test sends the wrong field")
	}
	if strings.Contains(find(), path) {
		t.Error("the page is still in the cached site map")
	}
}
