package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// guessSave sends Settings › Permalinks as the browser does.
func guessSave(t *testing.T, c *http.Client, base string, set url.Values) {
	t.Helper()
	_, body, _ := get(t, c, base+"/wp-admin/options-permalink")
	form := url.Values{"option_page": {"permalink"}, "selection": {"custom"}, "_wpnonce": {formNonce(t, body)}, "category_base": {""}, "tag_base": {""}, "redirect_guess_404": {"1"}}
	for k, v := range set {
		form[k] = v
	}
	if code, out, _ := post(t, c, base+"/wp-admin/options", form); code != http.StatusFound {
		t.Fatalf("saving the permalinks: %d %s", code, out)
	}
}

// guessCreate publishes an item over REST and returns its id and path.
func guessCreate(t *testing.T, c *http.Client, base, route string, fields map[string]any) (int64, string) {
	t.Helper()
	fields["status"] = "publish"
	raw, _ := json.Marshal(fields)
	code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/"+route, string(raw))
	if code != http.StatusCreated {
		t.Fatalf("create %v: %d %s", fields, code, out)
	}
	var p struct {
		ID   int64  `json:"id"`
		Link string `json:"link"`
	}
	_ = json.Unmarshal([]byte(out), &p)
	return p.ID, guessPath(t, p.Link)
}

func guessPath(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.RequestURI()
}

// guessWant checks where a visitor of an old address ends up: "" is a plain 404.
func guessWant(t *testing.T, base, from, to string) {
	t.Helper()
	r := anonGet(t, base+from)
	loc := r.Header.Get("Location")
	if to == "" {
		if r.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d %s, want 404", from, r.StatusCode, loc)
		}
		return
	}
	if r.StatusCode != http.StatusMovedPermanently || guessPath(t, loc) != to {
		t.Errorf("%s: %d %s, want 301 to %s", from, r.StatusCode, loc, to)
		return
	}
	if r := anonGet(t, base+to); r.StatusCode != http.StatusOK {
		t.Errorf("%s leads to %s, which answers %d", from, to, r.StatusCode)
	}
}

// After the permalink structure or a category base changed, old links lead to the new address in one step.
func TestOldAddressesFollowPermalinkChange(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	_, dated := guessCreate(t, c, base, "posts", map[string]any{"title": "Kalıcı bağlantı", "slug": "kalici-baglanti", "date": "2026-03-04T10:00:00"})
	if dated != "/2026/03/04/kalici-baglanti/" {
		t.Fatalf("dated address: %s", dated)
	}
	code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/categories", `{"name":"Haberler","slug":"haberler"}`)
	if code != http.StatusCreated {
		t.Fatalf("category: %d %s", code, out)
	}
	guessCreate(t, c, base, "posts", map[string]any{"title": "Haber", "slug": "haber-bir", "categories": []int64{jsonID(t, out)}})
	guessWant(t, base, "/kalici-baglanti/", dated) // the visitor left the date out

	guessSave(t, c, base, url.Values{"permalink_structure": {"/%postname%/"}, "category_base": {"konu"}})
	guessWant(t, base, dated, "/kalici-baglanti/")
	guessWant(t, base, dated+"?utm_source=bulten", "/kalici-baglanti/?utm_source=bulten")
	guessWant(t, base, dated+"feed/", "/kalici-baglanti/feed/")
	guessWant(t, base, "/2025/03/04/kalici-baglanti/", "") // the date of another post
	guessWant(t, base, "/category/haberler/", "/konu/haberler/")
	guessWant(t, base, "/kalici-baglant/", "") // half a slug is no match
	guessWant(t, base, "/boyle-bir-sey-yok/", "")

	guessSave(t, c, base, url.Values{"permalink_structure": {"/archives/%post_id%"}, "category_base": {"baslik"}})
	guessWant(t, base, "/konu/haberler/", "/baslik/haberler")
	guessSave(t, c, base, url.Values{"permalink_structure": {"/%postname%/"}, "category_base": {"baslik"}})
	r := anonGet(t, base+"/kalici-baglanti/")
	if r.StatusCode != http.StatusOK {
		t.Fatalf("the post's own address: %d", r.StatusCode)
	}

	// Two posts of different types share the slug: nobody can know which one was meant.
	guessCreate(t, c, base, "pages", map[string]any{"title": "Hakkında", "slug": "hakkinda"})
	parent, _ := guessCreate(t, c, base, "pages", map[string]any{"title": "Ekip", "slug": "ekip"})
	guessCreate(t, c, base, "pages", map[string]any{"title": "Ekip hakkında", "slug": "hakkinda", "parent": parent})
	guessWant(t, base, "/baska/hakkinda/", "")

	// The checkbox turns the guess off.
	guessSave(t, c, base, url.Values{"permalink_structure": {"/%postname%/"}, "category_base": {"baslik"}, "redirect_guess_404": {"0"}})
	guessWant(t, base, dated, "")
}

func jsonID(t *testing.T, raw string) int64 {
	t.Helper()
	var v struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil || v.ID == 0 {
		t.Fatalf("no id in %s", raw)
	}
	return v.ID
}

// A page below a renamed or moved parent is found at its new address.
func TestOldAddressesFollowParentPage(t *testing.T) {
	ts, c, _ := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	parent, _ := guessCreate(t, c, base, "pages", map[string]any{"title": "Hizmetler", "slug": "hizmetler"})
	child, _ := guessCreate(t, c, base, "pages", map[string]any{"title": "SEO", "slug": "seo", "parent": parent})
	guessCreate(t, c, base, "pages", map[string]any{"title": "Yerel", "slug": "yerel", "parent": child})
	// The same last part elsewhere must not confuse the walk.
	other, _ := guessCreate(t, c, base, "pages", map[string]any{"title": "Blog arşivi", "slug": "arsiv"})
	guessCreate(t, c, base, "pages", map[string]any{"title": "SEO yazıları", "slug": "seo", "parent": other})

	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/pages/"+strconv.FormatInt(parent, 10), `{"slug":"neler-yapiyoruz"}`); code != http.StatusOK {
		t.Fatalf("rename: %d %s", code, out)
	}
	guessWant(t, base, "/hizmetler/", "/neler-yapiyoruz/")
	guessWant(t, base, "/hizmetler/seo/", "/neler-yapiyoruz/seo/")
	guessWant(t, base, "/hizmetler/seo/yerel/", "/neler-yapiyoruz/seo/yerel/")

	// The child moves out of the parent: only one page is called "yerel".
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/pages/"+strconv.FormatInt(child, 10), `{"parent":0,"slug":"seo-hizmeti"}`); code != http.StatusOK {
		t.Fatalf("move: %d %s", code, out)
	}
	guessWant(t, base, "/hizmetler/seo/yerel/", "/seo-hizmeti/yerel/")

	// A draft is never given away.
	if code, out := restSend(t, c, base, http.MethodPost, "/wp-json/wp/v2/pages/"+strconv.FormatInt(child, 10), `{"status":"draft"}`); code != http.StatusOK {
		t.Fatalf("draft: %d %s", code, out)
	}
	guessWant(t, base, "/baska/seo-hizmeti/", "")
}

// A post called "2025" does not take the address of that year's archive, whatever way it is saved.
func TestNumericSlugLeavesDateArchive(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	base := ts.URL
	installAndLogin(t, ts, c)
	guessSave(t, c, base, url.Values{"permalink_structure": {"/%postname%/"}})
	id, path := guessCreate(t, c, base, "posts", map[string]any{"title": "2025", "date": "2025-05-05T10:00:00"})
	if path != "/2025-2/" {
		t.Fatalf("address of a post called 2025: %s", path)
	}
	if code, body, _ := get(t, c, base+"/2025/"); code != http.StatusOK || !strings.Contains(body, "/2025-2/") || !strings.Contains(body, "archive") {
		t.Errorf("/2025/ is not the archive of the year: %d", code)
	}
	if _, path := guessCreate(t, c, base, "pages", map[string]any{"title": "2024"}); path != "/2024/" {
		t.Errorf("a page keeps its number: %s", path)
	}
	guessSave(t, c, base, url.Values{"permalink_structure": {"/%year%/%monthnum%/%postname%/"}})
	if _, path := guessCreate(t, c, base, "posts", map[string]any{"title": "31", "date": "2025-05-05T10:00:00"}); path != "/2025/05/31-2/" {
		t.Errorf("a post called 31 below a month: %s", path)
	}
	if _, path := guessCreate(t, c, base, "posts", map[string]any{"title": "32", "date": "2025-05-05T10:00:00"}); path != "/2025/05/32/" {
		t.Errorf("32 is no day: %s", path)
	}
	// A post that has such a slug already (an import, an earlier version) keeps it.
	if _, err := srv.store.Pool.Exec(context.Background(), `UPDATE posts SET slug = '7' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	p := mustPost(t, srv, id)
	p.Title = "Yedi"
	if err := srv.store.UpdatePost(context.Background(), p, 1); err != nil {
		t.Fatal(err)
	}
	if got := mustPost(t, srv, id).Slug; got != "7" {
		t.Errorf("an existing numeric slug became %q", got)
	}
}
